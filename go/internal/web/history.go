// Version history and uncommitted changes: a page's
// history, revisions, diffs, restore, deleted pages, committing.

package web

import (
	"html/template"
	"net/http"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/wiki"
)

func (sv *Server) historyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /page/_deleted", sv.deletedPagesView)
	mux.HandleFunc("GET /changes", sv.changesView)
	mux.HandleFunc("POST /changes/undo", sv.writesPages(sv.undoChangesRoute))
	mux.HandleFunc("POST /watch", sv.watchRoute)
	mux.HandleFunc("POST /watch/read", sv.watchReadRoute)
	mux.HandleFunc("GET /history/{slug...}", sv.historyView)
	mux.HandleFunc("GET /revision/{rest...}", sv.revisionView)
	mux.HandleFunc("GET /diff/{rest...}", sv.diffView)
	mux.HandleFunc("POST /restore/{rest...}", sv.writesPages(sv.restoreRevision))
	mux.HandleFunc("POST /restore-deleted/{rest...}", sv.writesPages(sv.restoreDeleted))
	mux.HandleFunc("GET /uncommitted", sv.uncommittedView)
	mux.HandleFunc("GET /diff-uncommitted/{slug...}", sv.diffUncommitted)
	mux.HandleFunc("GET /api/uncommitted", sv.apiUncommitted)
	mux.HandleFunc("POST /api/commit-all", sv.writesPages(sv.apiCommitAll))
	mux.HandleFunc("POST /api/commit-file", sv.writesPagesJSON(sv.apiCommitFile))
}

// slugAndSha splits "<slug>/<sha>": a slug may hold "/", the sha is the last part.
func slugAndSha(rest string) (string, string, bool) {
	i := strings.LastIndex(rest, "/")
	if i <= 0 || i == len(rest)-1 {
		return "", "", false
	}
	return rest[:i], rest[i+1:], true
}

func (sv *Server) deletedPagesView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.Store.Cfg.Caps.History {
		http.NotFound(w, r)
		return
	}
	pages, err := sv.wk.Pages.DeletedPagesFor(rq)
	if err != nil {
		partUnread(w, r, err, "")
		return
	}
	sv.page(w, rq, http.StatusOK, "history/deleted.html", "Deleted Pages", shell{}, &deletedListView{Pages: sv.deletedRows(rq, pages),
		BreadcrumbHTML: sv.builtInBreadcrumb(rq, "_deleted", "Deleted Pages", "/page/_deleted", "")})
}

// deletedListView: the pages deleted in git history (history/deleted.html).
type deletedListView struct {
	view
	Pages          []deletedRow
	BreadcrumbHTML template.HTML
}

// sharesOnceBack: sharesOf a page that is gone, for the Restore that brings
// it back with text; nil for one that is there, whose own view says it, and
// where a noshare tag of text will hide it.
func (sv *Server) sharesOnceBack(rq *shared.Req, slug, text string, there bool) *sharesView {
	if there || sv.wk.Pages.HidesItself(text) {
		return nil
	}
	shares := sv.sharesOf(rq, slug)
	if shares != nil {
		shares.Asked = true
	}
	return shares
}

// deletedRow: a line of Deleted Pages, with the share links that will show
// its page once it is restored; nil for none, and without Restore.
type deletedRow struct {
	pages.DeletedPageShown
	Shares *sharesView
}

// deletedRows: gone as Deleted Pages lists them to rq's user. Why the links
// can't be told is logged once.
func (sv *Server) deletedRows(rq *shared.Req, gone []pages.DeletedPageShown) []deletedRow {
	rows := make([]deletedRow, len(gone))
	var untold error
	for i, p := range gone {
		rows[i].DeletedPageShown = p
		if p.NoRestore != "" {
			continue
		}
		shares, err := sv.sharesTold(rq, p.Slug)
		if rows[i].Shares = shares; err != nil && untold == nil {
			untold = err
			logSharesUntold(p.Slug, err)
		}
	}
	return rows
}

// historyListView: a page's versions (history/history.html).
type historyListView struct {
	view
	Slug, PageTitle         string
	PageExists, Uncommitted bool   // Uncommitted: the file differs from its last commit
	Unkept                  string // that no versions are kept of it, or that git couldn't say (unkeptSaid); "" where they are
	Untold                  string // that whether the newest version is the page as it is now couldn't be read (newestIsNow); "" where it was
	Rows                    []historyRow
	BreadcrumbHTML          template.HTML
}

// historyRow: a version in the history, Href its revision (the page itself
// for the current one).
type historyRow struct {
	E       wiki.GitEntry
	Label   string
	Current bool
	Href    string
	Across  history.ChangeItem // the other side of a page's move across stores (Content.AcrossItem)
}

// revisionPageView: a page as it was at Sha (history/revision.html).
type revisionPageView struct {
	view
	Slug, Sha, RestoreSha, PageTitle, When string // RestoreSha: Sha's parent for a deletion
	PageExists, Current                    bool
	NoRestore                              string // why Restore isn't theirs (NoRestoreWhy): no Restore
	Unkept                                 string // historyListView's, which Restore's question then says
	Untold                                 string // historyListView's
	Gone                                   bool   // Sha took the page away, its log doesn't reach it: Restore is Deleted Pages' (DeletedVersion)
	Entries                                []wiki.GitEntry
	I                                      int  // Sha's place in Entries, 0 if HasI is false
	HasI                                   bool // Sha is in the page's log
	Back                                   int  // versions back from the page as it is, 0 where Untold
	ArticleHTML, BreadcrumbHTML            template.HTML
	Shares                                 *sharesView // where the page is gone, the share links that will show it once restored; nil for none
}

// diffPageView: what a version changed (history/diff.html).
type diffPageView struct {
	view
	Slug, Sha, PageTitle, When, What string
	PageExists                       bool
	Entries                          []wiki.GitEntry
	I                                int
	HasI                             bool
	// Saves, Since: with ?since=, how many saves the diff is of, and when
	// the version they started from was saved (0: one save's diff).
	Saves          int
	Since          string
	DiffLines      []diffLine
	BreadcrumbHTML template.HTML
}

// uncommittedListView: the files changed since their commit (history/uncommitted.html).
type uncommittedListView struct {
	view
	Files          []wiki.UncommittedFile
	NotShared      int  // files left out in sharing mode, told by their number alone
	CommitAll      bool // one of Files or NotShared is the user's to commit (Pages.MayCommit): Commit All
	AlsoCommits    int  // how many of NotShared Commit All commits
	Unopened       bool // a folder or file couldn't be opened: what isn't committed there isn't in the list
	BreadcrumbHTML template.HTML
}

// uncommittedDiffView: a file's changes since its commit (history/diff_uncommitted.html).
type uncommittedDiffView struct {
	view
	PageTitle, Filepath string
	Commits             bool // the file is the user's to commit (Pages.MayCommit): Commit
	DiffLines           []diffLine
	BreadcrumbHTML      template.HTML
}

// refusePast: refusePage for the doors that read a page's past alone (its
// versions, a version, a diff), those SeesPast refuses. True: answered
// (404, the hidden page).
func (sv *Server) refusePast(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) bool {
	return !sv.wk.Pages.SeesPast(rq, slug) && sv.refuseFound(w, r, rq, slug)
}

// answerUnseenPast answers the history of a page the asker finds none of:
// a name no page may have, a past they may not read (refusePast). False:
// go ahead.
func (sv *Server) answerUnseenPast(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) bool {
	return sv.refuseUnsafeName(w, slug) || sv.refusePast(w, r, rq, slug)
}

func (sv *Server) historyView(w http.ResponseWriter, r *http.Request) {
	rq, slug := sv.newReq(r), r.PathValue("slug")
	if sv.answerUnseenPast(w, r, rq, slug) {
		return
	}
	if !sv.wk.Store.Cfg.Caps.History {
		sv.noSuchPage(w, r)
		return
	}
	path := sv.wk.Access.PagePathKey(slug)
	if path == "" {
		if !sv.refuseUnread(w, r, slug) {
			badRequestPage(w)
		}
		return
	}
	title, pageExists, ok := sv.historyTitle(w, r, rq, slug)
	if !ok {
		return
	}
	entries, ok := sv.historyOf(w, r, rq, path, pageExists)
	if !ok {
		return
	}
	current, untold := sv.newestIsNow(r, slug, entries, pageExists)
	var rows []historyRow
	for i, e := range entries {
		href := mdtext.PathURL("revision", slug) + "/" + string(e.Sha.ID)
		if current && i == 0 {
			href = mdtext.PathURL("page", slug)
		}
		rows = append(rows, historyRow{E: e, Label: history.VersionLabel(e, entries), Current: current && i == 0, Href: href, Across: sv.wk.Content.AcrossItem(e.Across)})
	}
	bc := sv.builtInBreadcrumb(rq, "_deleted", "Deleted Pages", "/page/_deleted", "", access.Crumb{Label: title, Href: ""})
	if pageExists {
		bc = sv.buildBreadcrumb(rq, slug, title, "", "", access.Crumb{Label: "History", Href: ""})
	}
	sv.page(w, rq, http.StatusOK, "history/history.html", "History — "+title, shell{}, &historyListView{Slug: slug,
		PageTitle: title, PageExists: pageExists, Rows: rows, Uncommitted: pageExists && !current && untold == "", Unkept: sv.unkeptSaid(slug, pageExists), Untold: untold,
		BreadcrumbHTML: bc})
}

// ignoredSaid: what a page's view and its History say where git ignores its
// file: the exception to "every save is a version".
const ignoredSaid = "Git ignores this page (.gitignore), so Zonewiki keeps no new versions of it: text overwritten or deleted is gone."

// unkeptSaid: ignoredSaid for a page git ignores, "" for one whose
// versions are kept or that isn't there; where git couldn't say, that,
// never "" as if they were kept.
func (sv *Server) unkeptSaid(slug string, there bool) string {
	if !there {
		return ""
	}
	ignored, err := sv.wk.Shared.GitIgnored(slug + ".md")
	switch {
	case err != nil:
		oplog.Logf("whether git ignores %s: %v", slug, err)
		return "Whether Zonewiki keeps versions of this page couldn't be read (see Zonewiki's log)."
	case len(ignored) > 0:
		return ignoredSaid
	}
	return ""
}

// historyTitle: the page's title as the store has its text, and whether
// it is there: not there, its name's; answered (500) where it couldn't be
// read, never taken for a page deleted.
func (sv *Server) historyTitle(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) (title string, there, ok bool) {
	text, err := sv.wk.Pages.PageText(rq, slug)
	switch {
	case pages.IsNoPage(err):
		return mdtext.SlugDisplayName(slug), false, true
	case err != nil:
		partUnread(w, r, err, "")
		return "", false, false
	}
	return mdtext.PageTitle(text, slug), true, true
}

// historyOf: the page's versions as rq's user sees them, in its mode
// (PageLog); answered (500 where git couldn't give them, 404 for none
// of a page not there).
func (sv *Server) historyOf(w http.ResponseWriter, r *http.Request, rq *shared.Req, path string, pageExists bool) ([]wiki.GitEntry, bool) {
	entries, err := sv.wk.Pages.PageLog(rq.User, rq.Sharing, path)
	switch {
	case err != nil:
		serverError(w, r, err)
	case len(entries) == 0 && !pageExists:
		sv.noSuchPage(w, r)
	default:
		return entries, true
	}
	return nil, false
}

// newestIsNow: whether the newest of the page's versions is the page as it
// is now (IsCurrent; there: the page is); untold: what the page says where
// that couldn't be read, "" else: then nothing on it may go by current,
// which is false, and an older version can still be opened and restored.
func (sv *Server) newestIsNow(r *http.Request, slug string, entries []wiki.GitEntry, there bool) (current bool, untold string) {
	if !there {
		return false, ""
	}
	current, err := sv.wk.Pages.IsCurrent(r.Context(), slug, entries)
	if err != nil {
		oplog.Logf("whether %s is its newest version: %v", slug, err)
		return false, "Whether the page as it is now is its newest version couldn't be read just now (see Zonewiki's log)."
	}
	return current, ""
}

// versionArg: the page and the version a /revision/ or /diff/ URL names,
// the page's file and its versions as the asker sees them (PageLog: only
// a version of them is read); answered (404, 400, the hidden page, 500
// where git couldn't give them) when there are none.
func (sv *Server) versionArg(w http.ResponseWriter, r *http.Request, rq *shared.Req) (slug, sha, path string, entries []wiki.GitEntry, ok bool) {
	slug, sha, ok = slugAndSha(r.PathValue("rest"))
	if !ok {
		sv.noSuchPage(w, r)
		return "", "", "", nil, false
	}
	if sv.refuseUnsafeName(w, slug) {
		return "", "", "", nil, false
	}
	switch {
	case sv.refusePast(w, r, rq, slug):
	case !sv.wk.Store.Cfg.Caps.History:
		sv.noSuchPage(w, r)
	default:
		id, isVersion := sv.wk.Shared.PageVersion(slug, sha)
		if path = sv.wk.Access.PagePathKey(slug); !isVersion || path == "" {
			if !sv.refuseUnread(w, r, slug) {
				badRequestPage(w)
			}
			return "", "", "", nil, false
		}
		sha = id // as the page's log is looked in for it
		entries, err := sv.wk.Pages.PageLog(rq.User, rq.Sharing, path)
		if err == nil {
			return slug, sha, path, entries, true
		}
		serverError(w, r, err)
	}
	return "", "", "", nil, false
}

func (sv *Server) revisionView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	// Only a version of the page's log is read (VersionText): one from
	// before it came into its space answers as one it never had.
	slug, sha, path, entries, ok := sv.versionArg(w, r, rq)
	if !ok {
		return
	}
	i := history.VersionIndex(entries, sha)
	content, deleted, found, err := sv.wk.Pages.VersionText(r.Context(), path, entries, sha)
	if err != nil {
		serverError(w, r, err)
		return
	}
	pageExists, ok := sv.pageThere(w, r, rq, slug)
	if !ok {
		return
	}
	gone := false
	if !found && !pageExists {
		// Deleted Pages' line of a page gone that the history of its name no
		// longer reaches (a page renamed to the name since follows its own
		// past): the page as it was last, which its Restore brings back.
		_, content, gone = sv.wk.Pages.DeletedVersion(rq.User, slug, sha)
		found = gone
	}
	if !found {
		sv.noSuchPage(w, r)
		return
	}
	restoreSha := sha
	if deleted && i+1 < len(entries) {
		// A deletion commit: what it deleted is the version before it.
		restoreSha = string(entries[i+1].Sha.ID)
	}
	title := mdtext.PageTitle(content, slug)
	current, untold := sv.newestIsNow(r, slug, entries, pageExists)
	// The rel the text had at that version, which its relative upload
	// links resolve from: a deleted page's read at its name (DeletedVersion).
	when, rel := history.ShortID(sha), slug+".md"
	if i >= 0 {
		when, rel = entries[i].Time, entries[i].Path
	}
	bc := sv.builtInBreadcrumb(rq, "_deleted", "Deleted Pages", "/page/_deleted", "", access.Crumb{Label: title, Href: ""})
	if pageExists {
		bc = sv.buildBreadcrumb(rq, slug, title, "", "", access.Crumb{Label: "History", Href: mdtext.PathURL("history", slug)}, access.Crumb{Label: when, Href: ""})
	}
	// How many versions back (the newest is 0 while it is the page as it is
	// now; 0, unsaid, while that is untold).
	back := 0
	if i >= 0 && untold == "" {
		back = i
		if pageExists && !current {
			back = i + 1
		}
	}
	sv.page(w, rq, http.StatusOK, "history/revision.html", when+" — "+title, shell{}, &revisionPageView{Shares: sv.sharesOnceBack(rq, slug, content, pageExists), Slug: slug, Sha: sha,
		RestoreSha: restoreSha, Gone: gone, PageTitle: title, PageExists: pageExists, NoRestore: sv.wk.Pages.NoRestoreWhy(rq.User, slug), Unkept: sv.unkeptSaid(slug, pageExists), Untold: untold, Entries: entries,
		I: max(i, 0), HasI: i >= 0, Current: current, When: when, Back: back,
		ArticleHTML: htmlOf(sv.renderMd(rq, mdtext.StripH1(content), RenderOpts{Rel: rel})), BreadcrumbHTML: bc})
}

func (sv *Server) diffView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	slug, sha, path, entries, ok := sv.versionArg(w, r, rq)
	if !ok {
		return
	}
	i := history.VersionIndex(entries, sha)
	if i < 0 { // no version of the page's log (as revisionView)
		sv.noSuchPage(w, r)
		return
	}
	// ?since=<sha>: everything from that version of the page to this one
	// (Updates: what changed on a watched page since the user looked). A
	// version that is none of the page's before this one: the one save.
	from := -1
	if id, ok := sv.wk.Shared.PageVersion(slug, r.URL.Query().Get("since")); ok {
		from = history.VersionIndex(entries, id)
	}
	var diff, since string
	var err error
	saves := 0
	if from > i+1 {
		saves, since = from-i, entries[from].Time
		base := string(entries[from].Sha.ID)
		diff, err = sv.wk.Pages.DiffRange(r.Context(), base, string(entries[i].Sha.ID), sv.wk.Pages.VersionPath(path, entries, base), sv.wk.Pages.VersionPath(path, entries, sha))
	} else {
		diff, err = sv.wk.Pages.VersionDiff(r.Context(), path, entries, sha)
	}
	if err != nil { // neither "no such page" nor the one save for the range
		serverError(w, r, err)
		return
	}
	title := mdtext.SlugDisplayName(slug)
	pageExists, ok := sv.pageThere(w, r, rq, slug)
	if !ok {
		return
	}
	// What the page's last change did is a look at the page as it is.
	if sv.wk.News.LastCommitIs(slug, sha) {
		sv.wk.News.LookedAt(rq, slug)
	}
	when, what := history.ShortID(sha), ""
	if i >= 0 {
		when, what = entries[i].Time, history.VersionLabel(entries[i], entries)
	}
	bc := sv.builtInBreadcrumb(rq, "_deleted", "Deleted Pages", "/page/_deleted", "", access.Crumb{Label: title, Href: mdtext.PathURL("history", slug)}, access.Crumb{Label: "Changes", Href: ""})
	if pageExists {
		bc = sv.buildBreadcrumb(rq, slug, title, "", "", access.Crumb{Label: "History", Href: mdtext.PathURL("history", slug)}, access.Crumb{Label: "Changes", Href: ""})
	}
	sv.page(w, rq, http.StatusOK, "history/diff.html", "Changes "+when+" — "+title, shell{}, &diffPageView{Slug: slug, Sha: sha,
		PageTitle: title, PageExists: pageExists, Entries: entries, I: max(i, 0), HasI: i >= 0,
		When: when, What: what, DiffLines: diffLines(diff), BreadcrumbHTML: bc, Saves: saves, Since: since})
}

func (sv *Server) restoreRevision(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if slug, sha, ok := sv.restoreArg(w, r); ok {
		sv.restoreTo(ph, w, r, slug, sha)
	}
}

// restoreDeleted: Deleted Pages' Restore (and a deleted page's prompt), by
// the commit that took the page out of its place: the page as it was last
// comes back (RestoreDeletedOp), for a page that is gone.
func (sv *Server) restoreDeleted(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	slug, sha, ok := sv.restoreArg(w, r)
	if !ok {
		return
	}
	if _, err := sv.wk.Pages.RestoreDeletedOp(ph, userOf(r), slug, sha, ""); err != nil {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", slug), http.StatusFound)
}

// restoreArg: the page and the version a restore's URL names; answered
// (404, 400) when there are none.
func (sv *Server) restoreArg(w http.ResponseWriter, r *http.Request) (slug, sha string, ok bool) {
	slug, sha, ok = slugAndSha(r.PathValue("rest"))
	if !ok || !sv.wk.Store.Cfg.Caps.History {
		http.NotFound(w, r)
		return "", "", false
	}
	if sv.refuseNamed(w, r, slug) { // before the store's history is asked of it
		return "", "", false
	}
	id, isVersion := sv.wk.Shared.PageVersion(slug, sha)
	if !isVersion {
		badRequestPage(w)
		return "", "", false
	}
	return slug, id, true
}

// restoreTo restores the page slug to the version sha and shows it.
func (sv *Server) restoreTo(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request, slug, sha string) {
	// A page that already reads as the version: nothing to do but show it.
	if _, _, err := sv.wk.Pages.RestorePageOp(ph, userOf(r), slug, sha, ""); err != nil {
		if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedUnchanged {
			pageFailed(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("page", slug), http.StatusFound)
}

func (sv *Server) uncommittedView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.Store.Cfg.Caps.History {
		http.NotFound(w, r)
		return
	}
	entries, err := sv.wk.Content.UncommittedEntries(rq.User)
	if err != nil && !storage.OnlySkipped(err) {
		partUnread(w, r, err, "")
		return
	}
	if err != nil { // the list says it by no name
		oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
	}
	files, notShared := sv.visibleUncommitted(rq, entries)
	also := len(sv.committable(rq, notShared))
	sv.page(w, rq, http.StatusOK, "history/uncommitted.html", "Uncommitted Changes", shell{}, &uncommittedListView{Files: files, NotShared: len(notShared), Unopened: err != nil,
		CommitAll: also > 0 || len(sv.committable(rq, files)) > 0, AlsoCommits: also,
		BreadcrumbHTML: sv.builtInBreadcrumb(rq, "/uncommitted", "Uncommitted Changes", "/uncommitted", "")})
}

func (sv *Server) diffUncommitted(w http.ResponseWriter, r *http.Request) {
	rq, slug := sv.newReq(r), r.PathValue("slug")
	if sv.refuseFound(w, r, rq, slug) {
		return
	}
	if !sv.wk.Store.Cfg.Caps.History {
		sv.noSuchPage(w, r)
		return
	}
	// The page's key (PagePathKey: its file on git, the path its name has
	// on a store that keeps no file), asked of the store; "" for no page's
	// name (404).
	path := sv.wk.Access.PagePathKey(slug)
	if path == "" {
		if !sv.refuseUnread(w, r, slug) {
			sv.noSuchPage(w, r)
		}
		return
	}
	content, err := sv.wk.Pages.PageText(rq, slug)
	switch {
	case pages.IsNoPage(err):
		sv.noSuchPage(w, r)
		return
	case err != nil:
		partUnread(w, r, err, "")
		return
	}
	rel, _ := sv.wk.Store.WikiRel(path)
	text, err := sv.wk.Shared.UncommittedDiff(r.Context(), path)
	if err != nil {
		serverError(w, r, err)
		return
	}
	if text == "" {
		text = "(no changes)"
	}
	title := mdtext.PageTitle(content, slug)
	sv.page(w, rq, http.StatusOK, "history/diff_uncommitted.html", "Diff — "+title, shell{}, &uncommittedDiffView{PageTitle: title,
		Filepath: rel, Commits: sv.wk.Pages.MayCommit(rq.User, rel), DiffLines: diffLines(text),
		BreadcrumbHTML: sv.builtInBreadcrumb(rq, "/uncommitted", "Uncommitted Changes", "/uncommitted", "",
			access.Crumb{Label: title, Href: "/uncommitted"}, access.Crumb{Label: "Diff", Href: ""})})
}

func (sv *Server) apiUncommitted(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	entries, err := sv.wk.Content.UncommittedEntries(rq.User)
	if err != nil && !storage.OnlySkipped(err) { // the badge counts what is known
		writeJSON(w, http.StatusInternalServerError, M{"error": uncommittedUnknown(r, err)})
		return
	}
	out := []M{}
	files, _ := sv.visibleUncommitted(rq, entries)
	for _, f := range files {
		var slug any
		if f.Slug != "" {
			slug = f.Slug
		}
		out = append(out, M{"slug": slug, "title": f.Title, "filepath": f.Filepath})
	}
	writeJSON(w, http.StatusOK, out)
}

// uncommittedUnknown: the answer where git couldn't say which files aren't
// committed; git's words (git status reads the whole wiki: they may name
// any file) go to the log alone, as serverError's.
func uncommittedUnknown(r *http.Request, err error) string {
	oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
	return "Which files aren't committed couldn't be read (see Zonewiki's log)"
}

// visibleUncommitted: the uncommitted files the request may see, and apart
// those sharing mode hides (Content.UncommittedShown), for a list: one that
// can't be told is in neither.
func (sv *Server) visibleUncommitted(rq *shared.Req, files []wiki.UncommittedFile) (shown, notShared []wiki.UncommittedFile) {
	shown, notShared, _ = sv.wk.Content.UncommittedShown(rq, files)
	return shown, notShared
}

// committable: those of files rq's user may commit (Pages.MayCommit).
func (sv *Server) committable(rq *shared.Req, files []wiki.UncommittedFile) (out []wiki.UncommittedFile) {
	for _, f := range files {
		if sv.wk.Pages.MayCommit(rq.User, f.Filepath) {
			out = append(out, f)
		}
	}
	return out
}

// apiCommitAll commits every file the uncommitted list shows or counts
// (uncommittedView: in sharing mode no page not for sharing) that the user
// may commit (MayCommit), one commit each. The files not for sharing
// come last, so that one that fails holds up none the list names, and are
// in committed alone, never named. Where one of the user's spaces can't be
// looked at (Content.CommitAllFiles): 500 and its error in fixed words, nothing
// committed (never "committed 0", nor the other spaces' files alone).
func (sv *Server) apiCommitAll(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if !sv.wk.Store.Cfg.Caps.History {
		writeJSON(w, http.StatusBadRequest, M{"error": "Git not enabled"})
		return
	}
	rq := sv.newReq(r)
	shown, notShared, err := sv.wk.Content.CommitAllFiles(rq)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, M{"error": uncommittedUnknown(r, err), "committed": 0, "files": []string{}})
		return
	}
	committed := []string{}
	for _, f := range shown {
		if err := sv.wk.Pages.CommitFile(ph, rq.User, f.Filepath); err != nil {
			writeJSON(w, http.StatusInternalServerError, M{"error": sv.withoutDataPath(err), "committed": len(committed), "files": committed})
			return
		}
		committed = append(committed, f.Filepath)
	}
	n := len(committed)
	for _, f := range notShared {
		if err := sv.wk.Pages.CommitFile(ph, rq.User, f.Filepath); err != nil {
			oplog.Logf("%s %s: %s: %v", r.Method, r.URL.Path, f.Filepath, err)
			writeJSON(w, http.StatusInternalServerError, M{"error": "A file not for sharing couldn't be committed (see Zonewiki's log)", "committed": n, "files": committed})
			return
		}
		n++
	}
	writeJSON(w, http.StatusOK, M{"committed": n, "files": committed})
}

// apiCommitFile commits one file of the uncommitted list (the message is
// the server's; the client sends only the path). Only the part of the wiki
// the file lies in is asked: another that can't be read stops nothing.
func (sv *Server) apiCommitFile(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if !sv.wk.Store.Cfg.Caps.History {
		writeJSON(w, http.StatusBadRequest, M{"error": "Git not enabled"})
		return
	}
	data, _ := jsonObject(r)
	fp, _ := jsonobj.As[string](data["filepath"])
	if fp == "" {
		writeJSON(w, http.StatusBadRequest, M{"error": "No filepath provided"})
		return
	}
	entries, err := sv.wk.Shared.UncommittedSeen(userOf(r), fp)
	if err != nil && !storage.OnlySkipped(err) {
		writeJSON(w, http.StatusInternalServerError, M{"error": uncommittedUnknown(r, err)})
		return
	}
	found := false
	files, _ := sv.visibleUncommitted(&shared.Req{User: userOf(r)}, entries)
	for _, f := range files {
		if f.Filepath == fp {
			if !sv.wk.Pages.MayCommit(userOf(r), f.Filepath) {
				why := refusal.RefuseSaid(refusal.RefusedReadOnly, sv.wk.Access.ReadOnlyWhy(userOf(r), strings.TrimSuffix(f.Filepath, ".md")))
				writeJSON(w, http.StatusForbidden, M{"error": why.Error()})
				return
			}
			found = true
		}
	}
	if !found && err != nil { // it may lie where git couldn't look
		writeJSON(w, http.StatusInternalServerError, M{"error": uncommittedUnknown(r, err)})
		return
	}
	if !found {
		sv.notUncommitted(ph, w, r, fp)
		return
	}
	if err := sv.wk.Pages.CommitFile(ph, userOf(r), fp); err != nil {
		writeJSON(w, http.StatusInternalServerError, M{"error": sv.withoutDataPath(err)})
		return
	}
	writeJSON(w, http.StatusOK, M{"success": true})
}

// notUncommitted answers a commit of fp, no uncommitted file the user
// sees: that git ignores it, where it does and they see it (the check the
// list's files pass, visibleUncommitted) and could commit it, as the page's
// row says it, or why a commit of it fails, as of a file git was told not to
// look at, which its status doesn't name: to another reader the answer would
// tell of any file of a guessed name. Seen first: MayCommit asks the store of the name.
func (sv *Server) notUncommitted(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request, fp string) {
	asked := wiki.UncommittedFile{Filepath: fp}
	if slug, is := strings.CutSuffix(fp, ".md"); is {
		asked.Slug = slug
	}
	seen, _ := sv.visibleUncommitted(&shared.Req{User: userOf(r)}, []wiki.UncommittedFile{asked})
	if storage.CleanRel(fp) && len(seen) > 0 && sv.wk.Pages.MayCommit(userOf(r), fp) {
		ignored, err := sv.wk.Shared.GitIgnored(fp)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, M{"error": uncommittedUnknown(r, err)})
			return
		} else if len(ignored) > 0 {
			writeJSON(w, http.StatusBadRequest, M{"error": "Not committed: git ignores this file (.gitignore), so Zonewiki keeps no versions of it"})
			return
		} else if err := sv.wk.Pages.CommitFile(ph, userOf(r), fp); err != nil {
			writeJSON(w, http.StatusInternalServerError, M{"error": sv.withoutDataPath(err)})
			return
		}
	}
	writeJSON(w, http.StatusBadRequest, M{"error": "File is not uncommitted"})
}

// pageThere: whether the page slug is there for rq (PageThere); answered
// (500) where the store couldn't tell, which is neither answer.
func (sv *Server) pageThere(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) (there, ok bool) {
	there, err := sv.wk.Pages.PageThere(rq, slug)
	if err != nil {
		serverError(w, r, err)
		return false, false
	}
	return there, true
}
