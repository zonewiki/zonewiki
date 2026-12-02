// Version history and uncommitted changes: a page's
// history, revisions, diffs, restore, deleted pages, committing.
package main

import (
	"html/template"
	"net/http"
	"path/filepath"
	"strings"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
)

func (sv *server) historyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /page/_deleted", sv.deletedPagesView)
	mux.HandleFunc("GET /changes", sv.changesView)
	mux.HandleFunc("POST /changes/undo", sv.writesPages(sv.undoChangesRoute))
	mux.HandleFunc("POST /watch", sv.watchRoute)
	mux.HandleFunc("POST /watch/read", sv.watchReadRoute)
	mux.HandleFunc("GET /history/{slug...}", sv.historyView)
	mux.HandleFunc("GET /revision/{rest...}", sv.revisionView)
	mux.HandleFunc("GET /diff/{rest...}", sv.diffView)
	mux.HandleFunc("POST /restore/{rest...}", sv.writesPages(sv.restoreRevision))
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

func (sv *server) deletedPagesView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.cfg.GitEnabled {
		http.NotFound(w, r)
		return
	}
	// Sharing mode: a deleted page's tags are gone with it; its folder still counts.
	var pages []DeletedPage
	for _, p := range sv.wk.listDeletedPages() {
		if !sv.wk.hiddenPage(rq, p.Slug) {
			pages = append(pages, p)
		}
	}
	sv.page(w, rq, http.StatusOK, "history/deleted.html", "Deleted Pages", shell{}, &deletedListView{Pages: pages,
		BreadcrumbHTML: sv.buildBreadcrumb(rq, "_deleted", "Deleted Pages", "", "")})
}

// deletedListView: the pages deleted in git history (history/deleted.html).
type deletedListView struct {
	view
	Pages          []DeletedPage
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
	E       GitEntry
	Label   string
	Current bool
	Href    string
}

// revisionPageView: a page as it was at Sha (history/revision.html).
type revisionPageView struct {
	view
	Slug, Sha, RestoreSha, PageTitle, When string // RestoreSha: Sha's parent for a deletion
	PageExists, Current                    bool
	Entries                                []GitEntry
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
	Entries                          []GitEntry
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
	Files          []UncommittedFile
	BreadcrumbHTML template.HTML
}

// uncommittedDiffView: a file's changes since its commit (history/diff_uncommitted.html).
type uncommittedDiffView struct {
	view
	PageTitle, Filepath string
	DiffLines           []diffLine
	BreadcrumbHTML      template.HTML
}

func (sv *server) historyView(w http.ResponseWriter, r *http.Request) {
	rq, slug := sv.newReq(r), r.PathValue("slug")
	if sv.refusePage(w, r, rq, slug) {
		return
	}
	if !sv.wk.cfg.GitEnabled {
		http.NotFound(w, r)
		return
	}
	path := sv.wk.safePath(slug)
	if path == "" {
		badRequestPage(w)
		return
	}
	pageExists := exists(path)
	title := mdtext.SlugDisplayName(slug)
	if pageExists {
		text, _ := readText(path)
		title = mdtext.PageTitle(text, slug)
	}
	entries := sv.wk.pageLog(rq.user, path)
	if len(entries) == 0 && !pageExists {
		http.NotFound(w, r)
		return
	}
	current := sv.wk.isCurrent(path, entries)
	var rows []historyRow
	for i, e := range entries {
		href := mdtext.PathURL("revision", slug) + "/" + e.Sha
		if current && i == 0 {
			href = mdtext.PathURL("page", slug)
		}
		rows = append(rows, historyRow{E: e, Label: versionLabel(e, entries), Current: current && i == 0, Href: href})
	}
	bc := sv.buildBreadcrumb(rq, "_deleted", "Deleted Pages", "", "", crumb{title, ""})
	if pageExists {
		bc = sv.buildBreadcrumb(rq, slug, title, "", "", crumb{"History", ""})
	}
	sv.page(w, rq, http.StatusOK, "history/history.html", "History — "+title, shell{}, &historyListView{Slug: slug,
		PageTitle: title, PageExists: pageExists, Rows: rows, Uncommitted: pageExists && !current,
		BreadcrumbHTML: bc})
}

// versionArg: the page and the version a /revision/ or /diff/ URL names,
// and the page's file; answered (404, 400, the hidden page) when there are none.
func (sv *server) versionArg(w http.ResponseWriter, r *http.Request, rq *Req) (slug, sha, path string, ok bool) {
	slug, sha, ok = slugAndSha(r.PathValue("rest"))
	switch {
	case !ok:
		http.NotFound(w, r)
	case sv.refusePage(w, r, rq, slug):
	case !sv.wk.cfg.GitEnabled:
		http.NotFound(w, r)
	default:
		if path = sv.wk.safePath(slug); !shaRE.MatchString(sha) || path == "" {
			badRequestPage(w)
			return "", "", "", false
		}
		return slug, sha, path, true
	}
	return "", "", "", false
}

func (sv *server) revisionView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	slug, sha, path, ok := sv.versionArg(w, r, rq)
	if !ok {
		return
	}
	entries := sv.wk.pageLog(rq.user, path)
	i := versionIndex(entries, sha)
	content, found := sv.wk.gitShow(sha, sv.wk.versionPath(path, entries, sha))
	restoreSha := sha
	if !found {
		// A deletion commit: the file isn't at this sha; its parent has it.
		if par := sv.wk.runGit("rev-parse", "--verify", sha+"^"); par.Code == 0 {
			restoreSha = strings.TrimSpace(par.Stdout)
			content, found = sv.wk.gitShow(restoreSha, sv.wk.versionPath(path, entries, sha))
		}
		if !found {
			http.NotFound(w, r)
			return
		}
	}
	title := mdtext.PageTitle(content, slug)
	pageExists := exists(path)
	current := sv.wk.isCurrent(path, entries)
	when := mdtext.RunePrefix(sha, 7)
	if i >= 0 {
		when = entries[i].Time
	}
	bc := sv.buildBreadcrumb(rq, "_deleted", "Deleted Pages", "", "", crumb{title, ""})
	if pageExists {
		bc = sv.buildBreadcrumb(rq, slug, title, "", "", crumb{"History", mdtext.PathURL("history", slug)}, crumb{when, ""})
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
		RestoreSha: restoreSha, PageTitle: title, PageExists: pageExists, Entries: entries,
		I: max(i, 0), HasI: i >= 0, Current: current, When: when, Back: back,
		ArticleHTML: htmlOf(sv.renderMd(rq, mdtext.StripH1(content), RenderOpts{})), BreadcrumbHTML: bc})
}

func (sv *server) diffView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	slug, sha, path, ok := sv.versionArg(w, r, rq)
	if !ok {
		return
	}
	entries := sv.wk.pageLog(rq.user, path)
	i := versionIndex(entries, sha)
	diff, found := sv.wk.versionDiff(path, entries, sha)
	// ?since=<sha>: everything from that version of the page to this one
	// (Updates: what changed on a watched page since the user looked). A
	// version that is none of the page's before this one: the one save.
	saves, since := 0, ""
	if base := r.URL.Query().Get("since"); base != "" && shaRE.MatchString(base) && i >= 0 {
		if j := versionIndex(entries, base); j > i+1 {
			if d, ok := sv.wk.gitDiffRange(entries[j].Sha, entries[i].Sha, sv.wk.versionPath(path, entries, base), sv.wk.versionPath(path, entries, sha)); ok {
				diff, found, saves, since = d, true, j-i, entries[j].Time
			}
		}
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	title := mdtext.SlugDisplayName(slug)
	pageExists := exists(path)
	// What the page's last change did is a look at the page as it is.
	if sv.wk.lastCommitIs(slug, sha) {
		sv.wk.lookedAt(rq, slug)
	}
	when, what := mdtext.RunePrefix(sha, 7), ""
	if i >= 0 {
		when, what = entries[i].Time, versionLabel(entries[i], entries)
	}
	bc := sv.buildBreadcrumb(rq, "_deleted", "Deleted Pages", "", "", crumb{title, mdtext.PathURL("history", slug)}, crumb{"Changes", ""})
	if pageExists {
		bc = sv.buildBreadcrumb(rq, slug, title, "", "", crumb{"History", mdtext.PathURL("history", slug)}, crumb{"Changes", ""})
	}
	sv.page(w, rq, http.StatusOK, "history/diff.html", "Changes "+when+" — "+title, shell{}, &diffPageView{Slug: slug, Sha: sha,
		PageTitle: title, PageExists: pageExists, Entries: entries, I: max(i, 0), HasI: i >= 0,
		When: when, What: what, DiffLines: diffLines(diff), BreadcrumbHTML: bc, Saves: saves, Since: since})
}

func (sv *server) restoreRevision(w http.ResponseWriter, r *http.Request) {
	slug, sha, ok := slugAndSha(r.PathValue("rest"))
	if !ok || !sv.wk.cfg.GitEnabled {
		http.NotFound(w, r)
		return
	}
	if !shaRE.MatchString(sha) || sv.wk.safePath(slug) == "" {
		badRequestPage(w)
		return
	}
	// A page that already reads as the version: nothing to do but show it.
	if _, _, err := sv.wk.restorePageOp(userOf(r), slug, sha, ""); err != nil {
		if pe, ok := refusalOf(err); !ok || pe.kind != refusedUnchanged {
			pageFailed(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("page", slug), http.StatusFound)
}

func (sv *server) uncommittedView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.cfg.GitEnabled {
		http.NotFound(w, r)
		return
	}
	files := sv.visibleUncommitted(rq, sv.wk.uncommittedEntries())
	sv.page(w, rq, http.StatusOK, "history/uncommitted.html", "Uncommitted Changes", shell{}, &uncommittedListView{Files: files,
		BreadcrumbHTML: sv.buildBreadcrumb(rq, "uncommitted", "Uncommitted Changes", "", "")})
}

func (sv *server) diffUncommitted(w http.ResponseWriter, r *http.Request) {
	rq, slug := sv.newReq(r), r.PathValue("slug")
	if sv.refusePage(w, r, rq, slug) {
		return
	}
	if !sv.wk.cfg.GitEnabled {
		http.NotFound(w, r)
		return
	}
	path := sv.wk.safePath(slug)
	if path == "" || !exists(path) {
		http.NotFound(w, r)
		return
	}
	rel, _ := sv.wk.wikiRel(path)
	var diff gitResult
	if strings.HasPrefix(sv.wk.runGit("status", "--porcelain", "--", rel).Stdout, "??") {
		diff = sv.wk.runGit("diff", "--no-index", "--", "/dev/null", rel)
	} else {
		diff = sv.wk.runGit("diff", "--", rel)
	}
	text := diff.Stdout
	if text == "" {
		text = "(no changes)"
	}
	content, _ := readText(path)
	title := mdtext.PageTitle(content, slug)
	sv.page(w, rq, http.StatusOK, "history/diff_uncommitted.html", "Diff — "+title, shell{}, &uncommittedDiffView{PageTitle: title,
		Filepath: rel, DiffLines: diffLines(text),
		BreadcrumbHTML: sv.buildBreadcrumb(rq, "uncommitted", "Uncommitted Changes", "", "",
			crumb{title, "/uncommitted"}, crumb{"Diff", ""})})
}

func (sv *server) apiUncommitted(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	out := []M{}
	for _, f := range sv.visibleUncommitted(rq, sv.wk.uncommittedEntries()) {
		var slug any
		if f.Slug != "" {
			slug = f.Slug
		}
		out = append(out, M{"slug": slug, "title": f.Title, "filepath": f.Filepath})
	}
	writeJSON(w, http.StatusOK, out)
}

// visibleUncommitted: the uncommitted files the request may see: pages
// as hiddenPage says, other files (uploads, tasks files) as canSeePath.
func (sv *server) visibleUncommitted(rq *Req, files []UncommittedFile) []UncommittedFile {
	var out []UncommittedFile
	for _, f := range files {
		if sv.wk.canSeePath(rq.user, f.Filepath) && (f.Slug == "" || !sv.wk.hiddenPage(rq, f.Slug)) {
			out = append(out, f)
		}
	}
	return out
}

// mayCommit: user may commit the uncommitted file f: a page they may write
// (a commit puts its text in the history under a name, so it is a write:
// not a guide's by an editor, canWrite), any other file they see (uploads,
// task files: canSeePath, which visibleUncommitted asked).
func (sv *server) mayCommit(user asker, f UncommittedFile) bool {
	slug, page := strings.CutSuffix(f.Filepath, ".md")
	return !page || sv.wk.safePath(slug) == "" || sv.wk.canWrite(user, slug)
}

// apiCommitAll commits every uncommitted file the user may see and, a page,
// may write (mayCommit), one commit each.
func (sv *server) apiCommitAll(w http.ResponseWriter, r *http.Request) {
	if !sv.wk.cfg.GitEnabled {
		writeJSON(w, http.StatusBadRequest, M{"error": "Git not enabled"})
		return
	}
	committed := []string{}
	for _, f := range sv.visibleUncommitted(&Req{user: userOf(r)}, sv.wk.gitUncommittedFiles()) {
		if !sv.mayCommit(userOf(r), f) {
			continue
		}
		path := filepath.Join(sv.wk.cfg.Data, f.Filepath)
		if err := sv.wk.gitCommit(sv.wk.commitAuthorOf(path, userOf(r).Name), commitMessage(f.Filepath), path); err != nil {
			writeJSON(w, http.StatusInternalServerError, M{"error": err.Error(), "committed": len(committed), "files": committed})
			return
		}
		committed = append(committed, f.Filepath)
	}
	writeJSON(w, http.StatusOK, M{"committed": len(committed), "files": committed})
}

// apiCommitFile commits one file of the uncommitted list (the message is
// the server's; the client sends only the path).
func (sv *server) apiCommitFile(w http.ResponseWriter, r *http.Request) {
	if !sv.wk.cfg.GitEnabled {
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
	for _, f := range sv.visibleUncommitted(&Req{user: userOf(r)}, sv.wk.gitUncommittedFiles()) {
		if f.Filepath == fp {
			if !sv.mayCommit(userOf(r), f) {
				writeJSON(w, http.StatusForbidden, M{"error": sv.wk.readOnlyWhy(userOf(r), strings.TrimSuffix(f.Filepath, ".md")).String()})
				return
			}
			found = true
		}
	}
	if !found {
		writeJSON(w, http.StatusBadRequest, M{"error": "File is not uncommitted"})
		return
	}
	path := filepath.Join(sv.wk.cfg.Data, fp)
	if err := sv.wk.gitCommit(sv.wk.commitAuthorOf(path, userOf(r).Name), commitMessage(fp), path); err != nil {
		writeJSON(w, http.StatusInternalServerError, M{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, M{"success": true})
}
