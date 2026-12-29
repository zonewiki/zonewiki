// The route table of the wiki's pages, notes, Tasks page and search
// (pageRoutes), and the Notes page with a new note. The page view is in
// viewpage.go, previews in previewweb.go, search in retrievalweb.go, the
// editor in editweb.go, the page menu in pagemenuweb.go, the Tasks page in
// taskspageweb.go, a list's routes in listsweb.go.

package web

import (
	"html/template"
	"net/http"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
)

func (sv *Server) pageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /private", sv.privateRoute)         // the page lock only to make the home (privateRoute)
	mux.HandleFunc("GET /private/{space}", sv.privateRoute) // a private space's home, made as /private's
	sv.groupsRoutes(mux)
	sv.spacesRoutes(mux)
	mux.HandleFunc("GET /groups/{group}", sv.groupRoute) // the page lock only to make the home (groupRoute)
	mux.HandleFunc("GET /notes", sv.notesPage)
	mux.HandleFunc("GET /page/{slug...}", sv.viewPage)
	mux.HandleFunc("GET /api/page-preview/{slug...}", sv.apiPagePreview)
	mux.HandleFunc("POST /api/notes", sv.writesPages(sv.apiNewNote))
	mux.HandleFunc("GET /edit/{slug...}", sv.editPage)
	mux.HandleFunc("POST /edit/{slug...}", sv.writesPages(sv.savePage))
	mux.HandleFunc("POST /api/save/{slug...}", sv.writesPages(sv.apiSave))
	mux.HandleFunc("POST /api/page-hash/{slug...}", sv.apiPageHash) // a POST: it notes who edits, behind the Origin check
	mux.HandleFunc("POST /api/editor-choice", sv.editorChoiceRoute)
	mux.HandleFunc("POST /api/pin-space", sv.pinSpaceRoute)
	mux.HandleFunc("GET /new", func(w http.ResponseWriter, r *http.Request) {
		// The spaces the page can go into: those the user writes in (a
		// viewer makes no page).
		main, groups := sv.wk.Access.SpacesWritten(userOf(r))
		// for: where the page starts (for=private, for=group:<name>).
		who := r.URL.Query().Get("for")
		if g, ok := strings.CutPrefix(who, "group:"); who != "private" && !(ok && slices.Contains(groups, g)) {
			who = ""
		}
		// in: the folder the folder view's New page here makes it in.
		rq := sv.newReq(r)
		sv.page(w, rq, http.StatusOK, "new.html", "New Page", shell{}, &newPageView{Main: main, Groups: groups, For: who,
			Folders: wikiFolders{rq.User.Name},
			In:      sv.newPageFolder(rq, r.URL.Query().Get("in"))})
	})
	mux.HandleFunc("POST /new", sv.writesPages(sv.createPage))
	mux.HandleFunc("POST /relink", sv.writesPages(sv.relink))
	mux.HandleFunc("POST /rename/{slug...}", sv.writesPages(sv.renamePage))
	mux.HandleFunc("POST /promote/{slug...}", sv.writesPages(sv.promotePage))
	mux.HandleFunc("POST /append/{slug...}", sv.writesPages(sv.appendPage))
	mux.HandleFunc("POST /delete/{slug...}", sv.writesPages(sv.deletePage))
	mux.HandleFunc("GET /pages", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/", http.StatusFound)
	})
	mux.HandleFunc("GET /api/pages-list", sv.apiPagesList)
	mux.HandleFunc("GET /folder/{path...}", sv.folderPage)
	mux.HandleFunc("POST /move-folder/{path...}", sv.writesPages(sv.moveFolderRoute))
	mux.HandleFunc("GET /tasks", sv.tasksPage)
	mux.HandleFunc("POST /tasks/rename", sv.writesPages(sv.renameTagRoute))
	mux.HandleFunc("POST /tasks/new-list", sv.writesPages(sv.newListRoute))
	mux.HandleFunc("POST /tasks/rename-list", sv.writesPages(sv.renameListRoute))
	mux.HandleFunc("POST /tasks/delete-list", sv.writesPages(sv.deleteListRoute))
	mux.HandleFunc("POST /tasks/share-list", sv.writesPages(sv.shareListRoute))
	mux.HandleFunc("POST /tasks/list-for", sv.writesPages(sv.listForRoute))
	// A pin, the pins' order and a list's unassigned tasks in My tasks are
	// the user's own registry, written
	// under the task files' lock alone, as a list's rename re-points pins
	// under it; a follow is their watch file's (ChangeWatches). None of
	// them writes a page: no page lock.
	mux.HandleFunc("POST /tasks/pin-list", sv.pinListRoute)
	mux.HandleFunc("POST /tasks/mine-unassigned", sv.mineUnassignedRoute)
	mux.HandleFunc("POST /tasks/follow-list", sv.followListRoute)
	mux.HandleFunc("POST /tasks/pin-order", sv.pinOrderRoute)
	mux.HandleFunc("GET /api/search", sv.apiSearch)
	mux.HandleFunc("GET /search", sv.searchPage)
	mux.HandleFunc("POST /api/toggle-checkbox/{slug...}", sv.writesPages(sv.apiToggleCheckbox))
	mux.HandleFunc("POST /api/preview", sv.apiPreview)
	mux.HandleFunc("POST /api/render-notes", sv.apiRenderNotes)
	mux.HandleFunc("GET /api/pages", func(w http.ResponseWriter, r *http.Request) {
		rq := sv.newReq(r)
		slugs, err := sv.wk.Pages.AllSlugs(rq)
		if err != nil {
			serverError(w, r, err)
			return
		}
		out := []string{}
		for _, s := range slugs {
			if !sv.wk.Pages.HiddenPage(rq, s) {
				out = append(out, s)
			}
		}
		writeJSON(w, http.StatusOK, out)
	})
}

// apiNewNote: a new note titled by the form's title; answers its slug. One
// saved and not committed says so as {"error": …}, which its script shows (a
// 500's plain text it doesn't: whyNot in js/pagewrite.js).
func (sv *Server) apiNewNote(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	slug, err := sv.wk.Pages.CreateQuicknote(ph, userOf(r), r.PostFormValue("title"), nil, "")
	if said, ok := landingSaid(err); ok {
		oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
		writeJSON(w, http.StatusInternalServerError, M{"error": said})
		return
	}
	if pe, ok := refusal.RefusalOf(err); ok {
		http.Error(w, pe.Text(), refusalStatus(pe.Kind))
		return
	}
	if err != nil {
		writeFailed(w, r, err) // not a refusal: a write or its commit that failed
		return
	}
	writeJSON(w, http.StatusOK, M{"slug": slug})
}

// notesPage: the notes. Its filter runs the search over them
// (js/search.js initNotesFilter); ?q= keeps the query.
func (sv *Server) notesPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	sv.page(w, rq, http.StatusOK, "notes.html", "Notes", shell{}, &notesView{Notes: sv.wk.Pages.ListQuicknote(rq),
		Private: sv.wk.Access.PrivateFolder(rq.User) != "", Q: r.URL.Query().Get("q"), BreadcrumbHTML: sv.breadcrumb(rq, []access.Crumb{{Label: "Notes", Href: ""}}, "/notes", true, "Notes", "")})
}

// notesView: the notes (notes.html); Private: they are in the user's folder.
type notesView struct {
	view
	Notes          []wiki.Quicknote
	Private        bool
	Q              string
	BreadcrumbHTML template.HTML
}
