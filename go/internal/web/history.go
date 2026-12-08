// Version history and uncommitted changes: a page's
// history, revisions, diffs, restore, deleted pages, committing.

package web

import (
	"html/template"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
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
	mux.HandleFunc("POST /api/commit-file", sv.writesPages(sv.apiCommitFile))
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
	if !sv.wk.Cfg.GitEnabled {
		http.NotFound(w, r)
		return
	}
	pages := sv.wk.DeletedPagesFor(rq)
	sv.page(w, rq, http.StatusOK, "history/deleted.html", "Deleted Pages", shell{}, &deletedListView{Pages: pages,
		BreadcrumbHTML: sv.builtInBreadcrumb(rq, "_deleted", "Deleted Pages", "/page/_deleted", "")})
}

// deletedListView: the pages deleted in git history (history/deleted.html).
type deletedListView struct {
	view
	Pages          []wiki.DeletedPageShown
	BreadcrumbHTML template.HTML
}

// historyListView: a page's versions (history/history.html).
type historyListView struct {
	view
	Slug, PageTitle         string
	PageExists, Uncommitted bool // Uncommitted: the file differs from its last commit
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
}

// revisionPageView: a page as it was at Sha (history/revision.html).
type revisionPageView struct {
	view
	Slug, Sha, RestoreSha, PageTitle, When string // RestoreSha: Sha's parent for a deletion
	PageExists, Current                    bool
	Past                                   bool   // only its past is the user's (SeesPast): no Restore
	NoRestore                              string // why Restore isn't theirs (NoRestoreWhy): no Restore
	Gone                                   bool   // Sha took the page away, its log doesn't reach it: Restore is Deleted Pages' (DeletedVersion)
	Entries                                []wiki.GitEntry
	I                                      int  // Sha's place in Entries, 0 if HasI is false
	HasI                                   bool // Sha is in the page's log
	Back                                   int  // versions back from the page as it is
	ArticleHTML, BreadcrumbHTML            template.HTML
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
	CommitAll      bool // one of Files is the user's to commit (mayCommit): Commit All
	BreadcrumbHTML template.HTML
}

// uncommittedDiffView: a file's changes since its commit (history/diff_uncommitted.html).
type uncommittedDiffView struct {
	view
	PageTitle, Filepath string
	Commits             bool // the file is the user's to commit (mayCommit): Commit
	DiffLines           []diffLine
	BreadcrumbHTML      template.HTML
}

// refusePast: refusePage for the doors that read a page's past alone (its
// versions, a version, a diff): past when only its past is the user's
// (SeesPast: a page of theirs in private/ or groups/ from before spaces/),
// read then as a page that isn't there, so nothing of a file at its path
// is read. Refused: answered (404, the hidden page).
func (sv *Server) refusePast(w http.ResponseWriter, r *http.Request, rq *wiki.Req, slug string) (past, refused bool) {
	shown, past := sv.wk.SeesPast(rq, slug)
	if !shown {
		return false, sv.refuseFound(w, r, rq, slug)
	}
	return past, false
}

func (sv *Server) historyView(w http.ResponseWriter, r *http.Request) {
	rq, slug := sv.newReq(r), r.PathValue("slug")
	if refuseName(w, slug) {
		return
	}
	past, refused := sv.refusePast(w, r, rq, slug)
	if refused {
		return
	}
	if !sv.wk.Cfg.GitEnabled {
		http.NotFound(w, r)
		return
	}
	path := sv.wk.SafePath(slug)
	if path == "" {
		badRequestPage(w)
		return
	}
	pageExists := !past && pagefiles.Exists(path)
	title := mdtext.SlugDisplayName(slug)
	if pageExists {
		text, _ := pagefiles.ReadText(path)
		title = mdtext.PageTitle(text, slug)
	}
	entries, ok := sv.historyOf(w, r, rq.User, path, pageExists)
	if !ok {
		return
	}
	current := pageExists && sv.wk.IsCurrent(path, entries)
	var rows []historyRow
	for i, e := range entries {
		href := mdtext.PathURL("revision", slug) + "/" + e.Sha
		if current && i == 0 {
			href = mdtext.PathURL("page", slug)
		}
		rows = append(rows, historyRow{E: e, Label: history.VersionLabel(e, entries), Current: current && i == 0, Href: href})
	}
	bc := sv.builtInBreadcrumb(rq, "_deleted", "Deleted Pages", "/page/_deleted", "", wiki.Crumb{Label: title, Href: ""})
	if pageExists {
		bc = sv.buildBreadcrumb(rq, slug, title, "", "", wiki.Crumb{Label: "History", Href: ""})
	}
	sv.page(w, rq, http.StatusOK, "history/history.html", "History — "+title, shell{}, &historyListView{Slug: slug,
		PageTitle: title, PageExists: pageExists, Rows: rows, Uncommitted: pageExists && !current,
		BreadcrumbHTML: bc})
}

// historyOf: the page's versions as user sees them (PageLog); answered
// (500 where git couldn't give them, 404 for none of a page not there).
func (sv *Server) historyOf(w http.ResponseWriter, r *http.Request, user wiki.Asker, path string, pageExists bool) ([]wiki.GitEntry, bool) {
	entries, err := sv.wk.PageLog(user, path)
	switch {
	case err != nil:
		serverError(w, r, err)
	case len(entries) == 0 && !pageExists:
		http.NotFound(w, r)
	default:
		return entries, true
	}
	return nil, false
}

// versionArg: the page and the version a /revision/ or /diff/ URL names,
// the page's file and its versions as the asker sees them (PageLog: only
// a version of them is read); answered (404, 400, the hidden page, 500
// where git couldn't give them) when there are none.
// past: only its past is the user's (refusePast), so the page is read as
// one that isn't there.
func (sv *Server) versionArg(w http.ResponseWriter, r *http.Request, rq *wiki.Req) (slug, sha, path string, entries []wiki.GitEntry, past, ok bool) {
	slug, sha, ok = slugAndSha(r.PathValue("rest"))
	if !ok {
		http.NotFound(w, r)
		return "", "", "", nil, false, false
	}
	if refuseName(w, slug) {
		return "", "", "", nil, false, false
	}
	past, refused := sv.refusePast(w, r, rq, slug)
	switch {
	case refused:
	case !sv.wk.Cfg.GitEnabled:
		http.NotFound(w, r)
	default:
		if path = sv.wk.SafePath(slug); !history.ShaRE.MatchString(sha) || path == "" {
			badRequestPage(w)
			return "", "", "", nil, false, false
		}
		entries, err := sv.wk.PageLog(rq.User, path)
		if err == nil {
			return slug, sha, path, entries, past, true
		}
		serverError(w, r, err)
	}
	return "", "", "", nil, false, false
}

func (sv *Server) revisionView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	// Only a version of the page's log is read (VersionText): one from
	// before it came into its space answers as one it never had.
	slug, sha, path, entries, past, ok := sv.versionArg(w, r, rq)
	if !ok {
		return
	}
	i := history.VersionIndex(entries, sha)
	content, deleted, found := sv.wk.VersionText(path, entries, sha)
	gone := false
	if !found && (past || !pagefiles.Exists(path)) {
		// Deleted Pages' line of a page gone that the history of its name no
		// longer reaches (a page renamed to the name since follows its own
		// past): the page as it was last, which its Restore brings back.
		_, content, gone = sv.wk.DeletedVersion(rq.User, slug, sha)
		found = gone
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	restoreSha := sha
	if deleted && i+1 < len(entries) {
		// A deletion commit: what it deleted is the version before it.
		restoreSha = entries[i+1].Sha
	}
	title := mdtext.PageTitle(content, slug)
	pageExists := !past && pagefiles.Exists(path)
	current := pageExists && sv.wk.IsCurrent(path, entries)
	when := mdtext.RunePrefix(sha, 7)
	if i >= 0 {
		when = entries[i].Time
	}
	bc := sv.builtInBreadcrumb(rq, "_deleted", "Deleted Pages", "/page/_deleted", "", wiki.Crumb{Label: title, Href: ""})
	if pageExists {
		bc = sv.buildBreadcrumb(rq, slug, title, "", "", wiki.Crumb{Label: "History", Href: mdtext.PathURL("history", slug)}, wiki.Crumb{Label: when, Href: ""})
	}
	// How many versions back (the newest is 0 while it is the page as it is now).
	back := 0
	if i >= 0 {
		back = i
		if pageExists && !current {
			back = i + 1
		}
	}
	sv.page(w, rq, http.StatusOK, "history/revision.html", when+" — "+title, shell{}, &revisionPageView{Slug: slug, Sha: sha,
		RestoreSha: restoreSha, Gone: gone, PageTitle: title, PageExists: pageExists, Past: past, NoRestore: sv.wk.NoRestoreWhy(rq.User, slug), Entries: entries,
		I: max(i, 0), HasI: i >= 0, Current: current, When: when, Back: back,
		ArticleHTML: htmlOf(sv.renderMd(rq, mdtext.StripH1(content), RenderOpts{})), BreadcrumbHTML: bc})
}

func (sv *Server) diffView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	slug, sha, path, entries, past, ok := sv.versionArg(w, r, rq)
	if !ok {
		return
	}
	i := history.VersionIndex(entries, sha)
	if i < 0 { // no version of the page's log (as revisionView)
		http.NotFound(w, r)
		return
	}
	diff, found := sv.wk.VersionDiff(path, entries, sha)
	// ?since=<sha>: everything from that version of the page to this one
	// (Updates: what changed on a watched page since the user looked). A
	// version that is none of the page's before this one: the one save.
	saves, since := 0, ""
	if base := r.URL.Query().Get("since"); base != "" && history.ShaRE.MatchString(base) && i >= 0 {
		if j := history.VersionIndex(entries, base); j > i+1 {
			if d, ok := sv.wk.GitDiffRange(entries[j].Sha, entries[i].Sha, sv.wk.VersionPath(path, entries, base), sv.wk.VersionPath(path, entries, sha)); ok {
				diff, found, saves, since = d, true, j-i, entries[j].Time
			}
		}
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	title := mdtext.SlugDisplayName(slug)
	pageExists := !past && pagefiles.Exists(path)
	// What the page's last change did is a look at the page as it is.
	if !past && sv.wk.LastCommitIs(slug, sha) {
		sv.wk.LookedAt(rq, slug)
	}
	when, what := mdtext.RunePrefix(sha, 7), ""
	if i >= 0 {
		when, what = entries[i].Time, history.VersionLabel(entries[i], entries)
	}
	bc := sv.builtInBreadcrumb(rq, "_deleted", "Deleted Pages", "/page/_deleted", "", wiki.Crumb{Label: title, Href: mdtext.PathURL("history", slug)}, wiki.Crumb{Label: "Changes", Href: ""})
	if pageExists {
		bc = sv.buildBreadcrumb(rq, slug, title, "", "", wiki.Crumb{Label: "History", Href: mdtext.PathURL("history", slug)}, wiki.Crumb{Label: "Changes", Href: ""})
	}
	sv.page(w, rq, http.StatusOK, "history/diff.html", "Changes "+when+" — "+title, shell{}, &diffPageView{Slug: slug, Sha: sha,
		PageTitle: title, PageExists: pageExists, Entries: entries, I: max(i, 0), HasI: i >= 0,
		When: when, What: what, DiffLines: diffLines(diff), BreadcrumbHTML: bc, Saves: saves, Since: since})
}

func (sv *Server) restoreRevision(w http.ResponseWriter, r *http.Request) {
	if slug, sha, ok := sv.restoreArg(w, r); ok {
		sv.restoreTo(w, r, slug, sha)
	}
}

// restoreDeleted: Deleted Pages' Restore (and a deleted page's prompt), by
// the commit that took the page out of its place: the page as it was last
// comes back (RestoreDeletedOp), for a page that is gone.
func (sv *Server) restoreDeleted(w http.ResponseWriter, r *http.Request) {
	slug, sha, ok := sv.restoreArg(w, r)
	if !ok {
		return
	}
	if _, err := sv.wk.RestoreDeletedOp(userOf(r), slug, sha, ""); err != nil {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", slug), http.StatusFound)
}

// restoreArg: the page and the version a restore's URL names; answered
// (404, 400) when there are none.
func (sv *Server) restoreArg(w http.ResponseWriter, r *http.Request) (slug, sha string, ok bool) {
	slug, sha, ok = slugAndSha(r.PathValue("rest"))
	if !ok || !sv.wk.Cfg.GitEnabled {
		http.NotFound(w, r)
		return "", "", false
	}
	if !history.ShaRE.MatchString(sha) || sv.wk.SafePath(slug) == "" {
		badRequestPage(w)
		return "", "", false
	}
	return slug, sha, true
}

// restoreTo restores the page slug to the version sha and shows it.
func (sv *Server) restoreTo(w http.ResponseWriter, r *http.Request, slug, sha string) {
	// A page that already reads as the version: nothing to do but show it.
	if _, _, err := sv.wk.RestorePageOp(userOf(r), slug, sha, ""); err != nil {
		if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedUnchanged {
			pageFailed(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("page", slug), http.StatusFound)
}

func (sv *Server) uncommittedView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.Cfg.GitEnabled {
		http.NotFound(w, r)
		return
	}
	files := sv.visibleUncommitted(rq, sv.wk.UncommittedEntries())
	commitAll := slices.ContainsFunc(files, func(f wiki.UncommittedFile) bool { return sv.mayCommit(rq.User, f) })
	sv.page(w, rq, http.StatusOK, "history/uncommitted.html", "Uncommitted Changes", shell{}, &uncommittedListView{Files: files, CommitAll: commitAll,
		BreadcrumbHTML: sv.builtInBreadcrumb(rq, "uncommitted", "Uncommitted Changes", "/uncommitted", "")})
}

func (sv *Server) diffUncommitted(w http.ResponseWriter, r *http.Request) {
	rq, slug := sv.newReq(r), r.PathValue("slug")
	if sv.refuseFound(w, r, rq, slug) {
		return
	}
	if !sv.wk.Cfg.GitEnabled {
		http.NotFound(w, r)
		return
	}
	path := sv.wk.SafePath(slug)
	if path == "" || !pagefiles.Exists(path) {
		http.NotFound(w, r)
		return
	}
	rel, _ := sv.wk.WikiRel(path)
	var diff wiki.GitResult
	if strings.HasPrefix(sv.wk.RunGit("status", "--porcelain", "--", rel).Stdout, "??") {
		diff = sv.wk.RunGit("diff", "--no-index", "--", "/dev/null", rel)
	} else {
		// diff-files, not diff: git diff writes back the index it has
		// refreshed, GIT_OPTIONAL_LOCKS or not, and a commit beside it fails.
		diff = sv.wk.RunGit("diff-files", "-p", "--", rel)
	}
	text := diff.Stdout
	if text == "" {
		text = "(no changes)"
	}
	content, _ := pagefiles.ReadText(path)
	title := mdtext.PageTitle(content, slug)
	sv.page(w, rq, http.StatusOK, "history/diff_uncommitted.html", "Diff — "+title, shell{}, &uncommittedDiffView{PageTitle: title,
		Filepath: rel, Commits: sv.mayCommit(rq.User, wiki.UncommittedFile{Filepath: rel}), DiffLines: diffLines(text),
		BreadcrumbHTML: sv.builtInBreadcrumb(rq, "uncommitted", "Uncommitted Changes", "/uncommitted", "",
			wiki.Crumb{Label: title, Href: "/uncommitted"}, wiki.Crumb{Label: "Diff", Href: ""})})
}

func (sv *Server) apiUncommitted(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	out := []M{}
	for _, f := range sv.visibleUncommitted(rq, sv.wk.UncommittedEntries()) {
		var slug any
		if f.Slug != "" {
			slug = f.Slug
		}
		out = append(out, M{"slug": slug, "title": f.Title, "filepath": f.Filepath})
	}
	writeJSON(w, http.StatusOK, out)
}

// visibleUncommitted: the uncommitted files the request may see: pages
// as HiddenPage says, other files (uploads, tasks files) as CanSeePath.
func (sv *Server) visibleUncommitted(rq *wiki.Req, files []wiki.UncommittedFile) []wiki.UncommittedFile {
	var out []wiki.UncommittedFile
	for _, f := range files {
		if sv.wk.CanSeePath(rq.User, f.Filepath) && (f.Slug == "" || !sv.wk.HiddenPage(rq, f.Slug)) {
			out = append(out, f)
		}
	}
	return out
}

// mayCommit: user may commit the uncommitted file f: a page they may write
// (a commit puts its text in the history under a name, so it is a write:
// not a guide's by an editor, CanWrite), any other file (uploads, task
// files) one of a place they write (Writes): who sees it there
// (visibleUncommitted) may read it alone.
func (sv *Server) mayCommit(user asker.Asker, f wiki.UncommittedFile) bool {
	if slug, page := strings.CutSuffix(f.Filepath, ".md"); page && sv.wk.SafePath(slug) != "" {
		return sv.wk.CanWrite(user, slug)
	}
	return sv.wk.Writes(sv.wk.PlaceOf(f.Filepath), user)
}

// apiCommitAll commits every uncommitted file the user may see and, a page,
// may write (mayCommit), one commit each.
func (sv *Server) apiCommitAll(w http.ResponseWriter, r *http.Request) {
	if !sv.wk.Cfg.GitEnabled {
		writeJSON(w, http.StatusBadRequest, M{"error": "Git not enabled"})
		return
	}
	committed := []string{}
	for _, f := range sv.visibleUncommitted(&wiki.Req{User: userOf(r)}, sv.wk.GitUncommittedFiles()) {
		if !sv.mayCommit(userOf(r), f) {
			continue
		}
		path := filepath.Join(sv.wk.Cfg.Data, f.Filepath)
		if err := sv.wk.GitCommit(sv.wk.CommitAuthorOf(path, userOf(r).Name), history.CommitMessage(f.Filepath), path); err != nil {
			writeJSON(w, http.StatusInternalServerError, M{"error": err.Error(), "committed": len(committed), "files": committed})
			return
		}
		committed = append(committed, f.Filepath)
	}
	writeJSON(w, http.StatusOK, M{"committed": len(committed), "files": committed})
}

// apiCommitFile commits one file of the uncommitted list (the message is
// the server's; the client sends only the path).
func (sv *Server) apiCommitFile(w http.ResponseWriter, r *http.Request) {
	if !sv.wk.Cfg.GitEnabled {
		writeJSON(w, http.StatusBadRequest, M{"error": "Git not enabled"})
		return
	}
	data, _ := jsonObject(r)
	fp, _ := jsonobj.As[string](data["filepath"])
	if fp == "" {
		writeJSON(w, http.StatusBadRequest, M{"error": "No filepath provided"})
		return
	}
	found := false
	for _, f := range sv.visibleUncommitted(&wiki.Req{User: userOf(r)}, sv.wk.GitUncommittedFiles()) {
		if f.Filepath == fp {
			if !sv.mayCommit(userOf(r), f) {
				writeJSON(w, http.StatusForbidden, M{"error": sv.wk.ReadOnlyWhy(userOf(r), strings.TrimSuffix(f.Filepath, ".md")).String()})
				return
			}
			found = true
		}
	}
	if !found {
		writeJSON(w, http.StatusBadRequest, M{"error": "File is not uncommitted"})
		return
	}
	path := filepath.Join(sv.wk.Cfg.Data, fp)
	if err := sv.wk.GitCommit(sv.wk.CommitAuthorOf(path, userOf(r).Name), history.CommitMessage(fp), path); err != nil {
		writeJSON(w, http.StatusInternalServerError, M{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, M{"success": true})
}
