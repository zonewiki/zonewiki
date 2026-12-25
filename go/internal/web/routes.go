// The wiki's routes: the route table (pageRoutes), the answers the
// package shares, notes, the page view, previews, the checkbox toggle and
// search. The editor is in editweb.go, the page menu in pagemenuweb.go,
// the Tasks page in taskspageweb.go, a list's routes in listsweb.go.

package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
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
	mux.HandleFunc("POST /link-new", sv.writesPages(sv.linkNew))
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
	// A pin and the pins' order are the user's own registry, written
	// under the task files' lock alone, as a list's rename re-points pins
	// under it; a follow is their watch file's (ChangeWatches). None of
	// them writes a page: no page lock.
	mux.HandleFunc("POST /tasks/pin-list", sv.pinListRoute)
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

func badRequestPage(w http.ResponseWriter) { http.Error(w, "Bad Request", http.StatusBadRequest) }

// typedSlug: the slug a page's typed name says (place.Slug); "" too
// for a space's key followed by nothing a slug keeps ("dev/!!!"), which
// Slug gives as the key alone: a space's folder, no page's name.
func (sv *Server) typedSlug(typed string) string {
	typed = strings.TrimRight(strings.TrimSpace(typed), "/")
	slug := place.Slug(typed)
	if key, _, ok := place.StoreOf(typed + "/."); ok && slug == key && typed != key {
		return ""
	}
	return slug
}

// typedNewSlug: the slug the name typed into the rename dialog of the page
// slug says: a name alone, without a slash, is one in the page's own
// folder, so it leads to no other space, and a note keeps its stamp before
// it (noteStamp), so it stays a note; any other is a full address as typed
// (typedSlug, "" too for what it can't name).
func (sv *Server) typedNewSlug(slug, typed string) string {
	name := sv.typedSlug(typed)
	if name == "" || strings.Contains(typed, "/") {
		return name
	}
	folder := slug[:strings.LastIndex(slug, "/")+1]
	return folder + sv.noteStamp(slug, folder+name) + name
}

// noteStamp: what a name typed alone lacks of the note slug's own: its
// stamp and "_"; "" where slug is no note, or typed (the name, in the
// note's folder) begins with a stamp itself.
func (sv *Server) noteStamp(slug, typed string) string {
	if !sv.wk.Access.IsQuicknote(slug) || place.QuicknoteRE().MatchString(typed+"_x") {
		return ""
	}
	return place.QuicknoteRE().FindStringSubmatch(slug)[1] + "_"
}

// refusedName: the name a refused rename to newSlug goes back to its
// dialog with: as typed where the slug lost the slash ("/x", "main/") that
// told it from a name alone, so the dialog refuses the same name again.
func refusedName(newSlug, typed string) string {
	if strings.Contains(newSlug, "/") {
		return newSlug
	}
	return typed
}

// nameUnusablePage: 400 for a typed name the layout slugs to nothing (a
// climb, "!!!"), saying so quoting it (pages.NameUnusable), never slugged
// into another name; a bare Bad Request where nothing was typed.
func (sv *Server) nameUnusablePage(w http.ResponseWriter, typed string) {
	if strings.TrimSpace(typed) == "" {
		badRequestPage(w)
		return
	}
	http.Error(w, pages.NameUnusable(typed).Error(), http.StatusBadRequest)
}

// badPageName: 400 for a slug SafePath refuses, with the reason where it
// is a name a person may have typed (NameRefusedIn).
func (sv *Server) badPageName(w http.ResponseWriter, slug string) {
	why, _ := pagefiles.NameRefusedIn(slug)
	http.Error(w, cmp.Or(why.String(), "Bad Request"), http.StatusBadRequest)
}

// refuseUnsafeName: badPageName for a name NameRefused refuses, answered before
// whose the page is is asked (the doors that read a page's past ask that
// first): it depends on the name alone, so every door says it alike.
// False: go ahead.
func (sv *Server) refuseUnsafeName(w http.ResponseWriter, slug string) bool {
	_, refused := pagefiles.NameRefusedIn(slug)
	if refused {
		sv.badPageName(w, slug)
	}
	return refused
}

func serverError(w http.ResponseWriter, r *http.Request, err error) {
	oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}

// searchRefused answers a search that can't be made (Search.PagesListed).
func searchRefused(w http.ResponseWriter, r *http.Request, err error) {
	if !errors.Is(err, search.ErrPartUnread) {
		serverError(w, r, err)
		return
	}
	http.Error(w, wiki.MsgPartUnread.With().String(), http.StatusInternalServerError) // the log has why, once per cause
}

// searched: doSearch, or why it can't be answered (Search.PagesListed),
// never "no results": asked before it, and after it for a part that failed
// since.
func (sv *Server) searched(rq *shared.Req, q string, unlinked bool, limit int, quicknote bool) ([]M, error) {
	if err := sv.wk.Search.PagesListed(rq); err != nil {
		return nil, err
	}
	results := sv.doSearch(rq, q, unlinked, limit, quicknote)
	return results, sv.wk.Search.PagesListed(rq)
}

// partUnread answers a list that can't be shown as a part of the wiki its
// asker sees couldn't be read (err, for the log alone): 500, in words
// that name no part (MsgPartUnread), after said where it isn't "".
func partUnread(w http.ResponseWriter, r *http.Request, err error, said string) {
	oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, strings.TrimSpace(said+" "+wiki.MsgPartUnread.With().String()), http.StatusInternalServerError)
}

// withoutDataPath: err as a page says it to whoever sent the request (an
// admin, a group's owner, a user changing their own settings, someone
// with a link, not signed in): each path into the wiki's folder as the
// file's name in it (.zone/config, .zone/links), the folder itself (gone
// with its disk, say) in words, and what a file's error names outside it by
// its name alone, never the server's path; the log has the whole error
// where one was taken out.
func (sv *Server) withoutDataPath(err error) string {
	said, data := err.Error(), sv.wk.Store.Cfg.Data
	if data != "" {
		data = filepath.Clean(data)
		said = filesSaid(data, said, err)
		// In other words (git's, an error told with %v): the folder itself,
		// where its path ends there, then what lies in it.
		itself := regexp.MustCompile(regexp.QuoteMeta(data) + `/*(\.*(?:[\s'"` + "`" + `:,;)\]>]|$))`)
		said = itself.ReplaceAllString(said, wikiFolderSaid+"$1")
		said = strings.ReplaceAll(said, data+string(filepath.Separator), "")
	}
	if said != err.Error() {
		oplog.Logf("refused, said without the server's path: %v", err)
	}
	return said
}

// wikiFolderSaid: the wiki's folder itself, as withoutDataPath names it.
const wikiFolderSaid = "the wiki's folder"

// filesSaid: said, a text that holds err's, with the paths of each file's
// and link's error in err (joined ones too) as fileSaid names them.
func filesSaid(data, said string, err error) string {
	switch e := err.(type) {
	case *fs.PathError:
		short := fs.PathError{Op: e.Op, Path: fileSaid(data, e.Path), Err: e.Err}
		said = strings.ReplaceAll(said, e.Error(), short.Error())
	case *os.LinkError:
		short := os.LinkError{Op: e.Op, Old: fileSaid(data, e.Old), New: fileSaid(data, e.New), Err: e.Err}
		said = strings.ReplaceAll(said, e.Error(), short.Error())
	case interface{ Unwrap() []error }:
		for _, one := range e.Unwrap() {
			said = filesSaid(data, said, one)
		}
		return said
	}
	if in := errors.Unwrap(err); in != nil {
		return filesSaid(data, said, in)
	}
	return said
}

// fileSaid: the file at path as withoutDataPath names it, the wiki's
// folder being data.
func fileSaid(data, path string) string {
	switch rel, err := filepath.Rel(data, path); {
	case !filepath.IsAbs(path):
		return path
	case err == nil && rel == ".":
		return wikiFolderSaid
	case err == nil && filepath.IsLocal(rel):
		return filepath.ToSlash(rel)
	}
	return filepath.Base(path)
}

func htmlOf(s string) template.HTML { return template.HTML(s) }

// quote percent-encodes s for a URL: letters, digits, _.-~ and / stay.
func quote(s string) string { return mdtext.PathURL(s)[1:] }

// apiNewNote: a new note titled by the form's title; answers its slug.
func (sv *Server) apiNewNote(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	slug, err := sv.wk.Pages.CreateQuicknote(ph, userOf(r), r.PostFormValue("title"), nil, "")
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

// apiPagePreview: a page for the search modal's preview pane, {title, html}:
// heading ids become data-pid (the page underneath has its own), tasks
// embeds are left out. With ?card=1, and &section=<a heading's id>, a link's
// preview card instead (noCard, pageCard).
func (sv *Server) apiPagePreview(w http.ResponseWriter, r *http.Request) {
	rq, slug, card := sv.newReq(r), r.PathValue("slug"), r.URL.Query().Get("card") == "1"
	if card && noCard(w, r, rq) {
		return
	}
	named, hidden := sv.wk.Access.NameFor(rq.User, slug), sv.wk.Pages.HiddenPage(rq, slug)
	if named == access.NameUnjudged && !hidden {
		sv.nameUnread(w, r, slug)
		return
	}
	if named != access.NameKept || hidden {
		http.NotFound(w, r)
		return
	}
	content, err := sv.wk.Pages.PageText(rq, slug)
	switch {
	case pages.IsNoPage(err):
		http.NotFound(w, r)
		return
	case err != nil:
		partUnread(w, r, err, "")
		return
	}
	if card {
		writeJSON(w, http.StatusOK, sv.pageCard(rq, slug, content, r.URL.Query().Get("section")))
		return
	}
	masked, stash := mdtext.MaskCode(content)
	masked = tasksyntax.TasksRE.ReplaceAllString(masked, "*(tasks)*")
	out := sv.renderMd(rq, mdtext.StripH1(mdtext.UnmaskCode(masked, stash)), RenderOpts{HeadingIDs: render.HeadingPID, Rel: slug + ".md"})
	writeJSON(w, http.StatusOK, M{"title": mdtext.PageTitle(content, slug), "html": out})
}

func (sv *Server) viewPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	slug := strings.TrimSuffix(r.PathValue("slug"), ".md")
	if sv.refuseNamed(w, r, slug) {
		return
	}
	path := sv.wk.Access.PagePathKey(slug) // the history's name for it, a file or not
	if sv.refusePage(w, r, rq, slug) {
		return
	}
	content, err := sv.wk.Pages.PageText(rq, slug)
	switch {
	case pages.IsNoPage(err):
		sv.pageNotThere(w, r, rq, slug)
		return
	case err != nil:
		partUnread(w, r, err, "")
		return
	}
	sv.rememberSpace(w, r, rq.Who(), sv.wk.Access.PlaceOf(slug))
	v, err := sv.pageViewOf(rq, r.URL, slug, path, content)
	if err != nil {
		serverError(w, r, err)
		return
	}
	sv.page(w, rq, http.StatusOK, "view.html", v.Title, shell{wide: true}, v)
}

// pageNotThere answers the view of a page with no file: one deleted in
// git history offers to come back; any other opens its editor, which makes
// it.
func (sv *Server) pageNotThere(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) {
	if sha, parent, date, ok := sv.wk.Pages.LastDeletion(rq.User, slug); ok {
		title := sv.wk.Pages.DeletedTitle(rq.User, parent, slug)
		sv.page(w, rq, http.StatusOK, "deleted_page.html", title, shell{}, &deletedPageView{Slug: slug, Sha: sha,
			Date: date, NoRestore: sv.wk.Pages.NoRestoreWhy(rq.User, slug), BreadcrumbHTML: sv.buildBreadcrumb(rq, slug, title, "", "")})
		return
	}
	// The page the link was on (wikilinker): its editor offers pages of the
	// name elsewhere, and if it was private or a group's, to make it there.
	// From a page of a space they make pages in: the page in that space,
	// the link pointed there only when it is saved (pointMadeLink).
	if on := r.URL.Query().Get("on"); on != "" {
		if target, _ := sv.spaceNewOf(rq, slug, on); target != "" {
			http.Redirect(w, r, mdtext.PathURL("edit", target)+"?on="+url.QueryEscape(on)+"&link="+url.QueryEscape(slug), http.StatusFound)
			return
		}
	}
	var query []string
	if from := r.URL.Query().Get("from"); access.NewFromRE.MatchString(from) {
		query = append(query, "from="+from)
	}
	if on := r.URL.Query().Get("on"); on != "" && on == place.Slug(on) {
		query = append(query, "on="+url.QueryEscape(on))
	}
	to := mdtext.PathURL("edit", slug)
	if len(query) > 0 {
		to += "?" + strings.Join(query, "&")
	}
	http.Redirect(w, r, to, http.StatusFound)
}

// pageViewOf: the data of the view of the page slug (its file at path, its
// text content) as u asks for it. Building it marks the page's news read
// (LookedAt), unless it is opened from the uncommitted-changes list. The
// error of a request that ended (frameLinked).
func (sv *Server) pageViewOf(rq *shared.Req, u *url.URL, slug, path, content string) (*pageView, error) {
	// Viewing a page from the uncommitted-changes list: Commit instead of Edit.
	fromUncommitted := u.Query().Get("from") == "uncommitted" && sv.wk.Store.Cfg.Caps.History && rq.User.Name != store.Visitor
	var article template.HTML
	var toc []render.TOCEntry
	f, chip, err := sv.frameLinked(rq, slug, path, content, func(tasks []wiki.TaskLink, headings []render.PageHeading) []string {
		var links []string
		o := RenderOpts{Page: slug, Rel: slug + ".md", TOC: &toc, Links: &links, Frames: true}
		if !fromUncommitted {
			o.HideTags, o.HideTldr, o.EditSlug = true, true, slug
			o.SectionKeys, o.SectionTasks = render.SectionKeys(content, headings), tasks
		}
		article = htmlOf(sv.renderMd(rq, mdtext.StripH1(content), o))
		return links
	})
	if err != nil {
		return nil, err
	}
	title := f.Title
	var metaRow template.HTML
	var facts wiki.ChangeFacts
	var start *gettingStartedView
	var spaceImport string
	if fromUncommitted {
		f.FileRowHTML = seenRow(f)
		f.BreadcrumbHTML = sv.builtInBreadcrumb(rq, "/uncommitted", "Uncommitted Changes", "/uncommitted", chip, access.Crumb{Label: title, Href: ""})
	} else {
		qs := ""
		if u.RawQuery != "" {
			qs = "?" + u.RawQuery
		}
		f.BreadcrumbHTML = sv.buildBreadcrumb(rq, slug, title, chip, qs)
		// The page is before them: its news is read (before the menu and
		// the shell count it).
		sv.wk.News.LookedAt(rq, slug)
		start = sv.gettingStarted(rq, slug, content)
		spaceImport = sv.wk.SpaceImport(rq, slug)
		f.Menu = sv.pageMenu(rq, slug, title, u.Query())
		f.Menu.Contents = len(toc) >= railTocMinHeadings
		row := sv.fileRow(rq, f, path, content, true)
		f.FileRowHTML, metaRow = macro("file_row", row), metaRowOf(content, row)
		facts = row.Facts
	}
	if f.Menu != nil && f.Menu.Renamable {
		f.DeleteDialogHTML = sv.buildDeleteDialog(rq, slug, title, facts) // Delete…'s, and Ctrl+Delete's
	}
	readsAlone := ""
	if f.ReadOnly {
		readsAlone = sv.wk.Access.ReadOnlyWhy(rq.User, slug).String()
	}
	f.RailTocHTML = railToc(toc)
	return &pageView{pageFrame: f, FromUncommitted: fromUncommitted, ReadsAlone: readsAlone, OldCopy: sv.oldCopyNote(rq, u.Query()),
		Commits: sv.wk.Pages.MayCommit(rq.User, slug+".md"), TaskKeys: strings.Join(render.TaskLineKeys(content, true, oplog.Logf), ","),
		MetaRowHTML: metaRow, ArticleHTML: article, Start: start, SpaceImport: spaceImport}, nil
}

// frameLinked: the frame of the page slug (frameOf), its file at path, its
// saved text content, with what links to it and what it links to, as the
// asker of rq sees them: the link sections (Backlinks, Linked tasks,
// Related), Links to, and Files. draw renders the text, given the open
// tasks that link to it and its headings (its sections' tasks), and gives
// the links the render found (Files). chip: the breadcrumb's of the
// backlinks. The view and the editor both frame a page with it; the
// breadcrumb, the contents and the menu are theirs. Where the listing of
// what they see failed (Pages.Backlinks), the frame without Backlinks, their
// chip and Related, and LinksUnread, never a page nothing links to; where
// one page of it couldn't be read, all of it with LinksUnread; the
// error only of a request that ended.
func (sv *Server) frameLinked(rq *shared.Req, slug, path, content string, draw func([]wiki.TaskLink, []render.PageHeading) []string) (pageFrame, template.HTML, error) {
	f := sv.frameOf(rq, slug, content)
	// The backlinks and the related pages go by the request's listing: one
	// that failed is said in their place (LinksUnread), not a page nothing
	// links to, and stops nobody from reading the page itself.
	backlinks, unread, err := sv.wk.Pages.Backlinks(rq, slug)
	f.LinksUnread = err != nil || unread != nil
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return f, "", err
	case err != nil:
		oplog.Logf("page %s: shown without the pages linked with it: %v", slug, err)
	}
	headings := render.PageHeadings(content)
	tasks := sv.pageLinkedTasks(rq, slug, content, headings)
	f.LinkSections = sv.linkSections(rq, backlinks, tasks)
	if err == nil {
		if rel := sv.relatedSection(rq, slug, backlinks); rel != nil {
			f.LinkSections = append(f.LinkSections, *rel)
		}
	}
	links := draw(tasks, headings)
	f.Outlinks, f.Files = sv.outlinks(rq, slug, path), sv.pageFiles(rq, links)
	return f, macro("backlinks_chip", pageLinks(backlinks)), nil
}

// fileRow: what holds of a page's file: who sees it (file_row, above the
// title) and when it last changed (page_changed: in the view beside the
// tags, in the editor at the file row's end), with Commit where it is
// uncommitted and commits is set (and the user may commit it), and there
// whose edits it is (draftOf); where git ignores it, that instead, to the
// same people.
func (sv *Server) fileRow(rq *shared.Req, f pageFrame, path, content string, commits bool) fileRowView {
	slug := f.Slug
	changed, commit, facts := sv.lastChanged(slug, path, mdtext.PageTitle(content, slug))
	var draft *draftView
	if commits && commit != nil && !commit.OnlyTicks {
		draft = sv.draftOf(rq, slug)
	}
	unkept := ""
	if facts.Ignored {
		unkept = ignoredSaid
	}
	if !commits || !sv.wk.Pages.MayCommit(rq.User, slug+".md") {
		commit, unkept = nil, "" // who may not write the page commits nothing of it (a visitor, a viewer, who reads its space alone)
	}
	return fileRowView{Private: f.Private, Mark: f.Mark, Changed: changed, Commit: commit, Ignored: unkept, Facts: facts, Draft: draft, Editing: f.Editing, Watch: watchMarkOf(f)}
}

// watchMarkOf: the 👁 after "Changed …" of the page in f, where its reader
// watches it, from its menu (menuWatches); none in the editor, whose row
// is about the editing.
func watchMarkOf(f pageFrame) *watchMark {
	m := f.Menu
	switch {
	case f.Editing || m == nil || !m.Watches:
		return nil
	case m.Watching:
		return &watchMark{Slug: f.Slug}
	case m.WatchedBy != "":
		return &watchMark{Slug: f.Slug, Folder: m.WatchedBy}
	}
	return nil
}

// draftOf: whose edits slug's text not yet in a version is, as rq's user
// is told it (Pages.DraftWriters: who sees the page, not a visitor, not
// in sharing mode), and which other writers of it have its editor open
// now (Pages.IsEditingNow, told under the same rule, asked per writer).
// Nil, and the row says "uncommitted" as it did, where nothing is told.
func (sv *Server) draftOf(rq *shared.Req, slug string) *draftView {
	now := sv.wk.Store.Now()
	d := draftBy(rq.Who().Name, sv.wk.Pages.DraftWriters(rq, slug), func(name string) bool {
		return sv.wk.Pages.IsEditingNow(rq, slug, name, now)
	})
	if d != nil {
		d.Slug, d.Edit = slug, d.Own && sv.wk.Access.CanWrite(rq.User, slug)
	}
	return d
}

// draftBy: draftOf's words for a draft of writers (the last writer last)
// read by reader: nil for none told. Own where the reader is among them:
// "Your edits", "Your and bob's edits"; else "bob's edits", "alice's and
// bob's edits", "alice's, bob's and carol's edits", a public wiki's
// visitor "a visitor" (no name). Now names the other writers editing
// (who editing says has the page's editor open; never a visitor): "bob
// is editing now", in place of the edits' words where it names every
// writer and the reader isn't one (as the row said for one writer), else
// after them.
func draftBy(reader string, writers []string, editing func(name string) bool) *draftView {
	if len(writers) == 0 {
		return nil
	}
	own := slices.Contains(writers, reader)
	var whose, busy []string
	if own {
		whose = append(whose, "Your")
	}
	for _, w := range writers {
		switch {
		case w == reader:
		case w == store.Visitor && len(whose) == 0:
			whose = append(whose, "A visitor's")
		case w == store.Visitor:
			whose = append(whose, "a visitor's")
		default:
			whose = append(whose, w+"'s")
			if editing(w) {
				busy = append(busy, w)
			}
		}
	}
	d := &draftView{Own: own, Words: history.WrittenBy("", "", whose) + " edits, not saved yet"}
	switch {
	case len(busy) == 1:
		d.Now = busy[0] + " is editing now"
	case len(busy) > 1:
		d.Now = history.WrittenBy("", "", busy) + " are editing now"
	}
	if !own && len(busy) == len(writers) {
		d.Words, d.Now = d.Now, ""
	}
	return d
}

// seenRow: the file row with who sees the page alone, where the rest of
// the row isn't shown (a page from the uncommitted list, a section's or a
// new page's editor); empty for a page everyone sees, but in the editor,
// where the row holds who else is editing.
func seenRow(f pageFrame) template.HTML {
	return macro("file_row", fileRowView{Private: f.Private, Mark: f.Mark, Editing: f.Editing})
}

// metaRowOf: the meta row under a page's title (meta_row): the tags and the
// tldr of its frontmatter, then when its file changed (file).
func metaRowOf(content string, file fileRowView) template.HTML {
	meta, _ := mdtext.ParseFrontmatter(content)
	return macro("meta_row", metaRowView{TagsHTML: htmlOf(renderTagsPillsHTML(meta.Tags)), Tldr: meta.Tldr, File: file})
}

// pageLinkedTasks: the open tasks that link to the page slug (its text
// content, its headings), for Linked tasks and its sections' tasks.
func (sv *Server) pageLinkedTasks(rq *shared.Req, slug, content string, headings []render.PageHeading) []wiki.TaskLink {
	// Tasks the page shows inline already aren't repeated under Linked tasks.
	inline := sv.wk.Tasks.PageTaskRefs(rq.User, content)
	// A section a task links to is named as the page's heading says it.
	headingNames := map[string]string{}
	for _, h := range headings {
		if h.StartsSection() {
			headingNames[render.SectionAnchor(h.Text)] = mdtext.PlainHeading(h.Text)
		}
	}
	var tasks []wiki.TaskLink
	ownerFrom := func(t *access.Task) place.From { return place.FromOwner(t.Owner) }
	for _, t := range tasklogic.FindTaskBacklinks(sv.wk.Tasks.OpenTasksFor(rq), slug, ownerFrom, func(l string) bool { return sv.wk.Pages.Kinds.IsEmbed(l, true) }) {
		if inline[t.ID] {
			continue
		}
		if name, ok := headingNames[t.Anchor]; ok && t.Anchor != "" {
			t.Section = name
		}
		tasks = append(tasks, t)
	}
	return tasks
}

// pageFrame: what a page shows around it, in its view and its editor
// (page_frame in partials/page.html): the title and the marks of
// who sees it, the breadcrumb, the contents in the right column, what links
// to it and its files there and at its end, and the ⋯ menu with its
// dialogs. Built by frameOf, and frameLinked of the saved page; a new
// page's editor has only frameOf's.
type pageFrame struct {
	Title, Slug                                   string
	Private                                       bool        // in a private folder (the lock)
	Mark                                          access.Mark // in a space not everyone is in: the 👥, its space's title and what it says (PageMark)
	ReadOnly                                      bool        // a page the user sees but may not change (ReadOnly): no Edit, ✎ or ticks
	BreadcrumbHTML, DeleteDialogHTML, RailTocHTML template.HTML
	FileRowHTML                                   template.HTML // the row above the title: who sees the page, in the editor when it changed too (fileRow, seenRow)
	LinkSections                                  []linkSection // Backlinks, Linked tasks, Related (linkSections)
	LinksUnread                                   bool          // a page the reader sees couldn't be read for its links, or the listing Backlinks and Related go by failed: said above or in place of them (links_unread)
	Outlinks                                      []pageLink    // the right column's Links to
	Files                                         []shownFile   // Files: the uploads the page links to or shows (pageFiles)
	Menu                                          *pageMenuView // the ⋯ menu (pageMenu; the editor's frameEditor); nil from the uncommitted list
	Editing                                       bool          // in the editor (edit.html): its own header, the preview beside it
	TitleInText                                   bool          // in the editor, a whole page whose text starts with its # title (titleFirst): the text's first line is the title, the frame has no h1
}

// frameOf: the frame of the page slug, its text content, as the asker of
// rq sees it: its title, who sees it and whether they may change it.
func (sv *Server) frameOf(rq *shared.Req, slug, content string) pageFrame {
	private, _, _ := access.MarkedAs(sv.wk.Access.PlaceOf(slug))
	return pageFrame{Title: mdtext.PageTitle(content, slug), Slug: slug, Private: private,
		Mark: sv.wk.Access.PageMark(slug, rq.Who()), ReadOnly: sv.wk.Access.ReadOnly(rq.User, slug)}
}

// pageView: a page's view (view.html), in its frame.
type pageView struct {
	view
	pageFrame
	FromUncommitted          bool   // opened from the uncommitted list: Commit instead of Edit
	OldCopy                  string // after a move across stores that kept the old copy (oldCopyNote); "" else
	ReadsAlone               string // why it is ReadOnly (ReadOnlyWhy: they read its space alone, it is an ended space's, a guide that is its owners'), said once below the title but to a viewer or a visitor, whose account changes nothing anywhere
	Commits                  bool   // the page is the user's to commit (Pages.MayCommit): Commit from the uncommitted list
	TaskKeys                 string // a key per checkbox (render.TaskLineKeys), comma-separated
	MetaRowHTML, ArticleHTML template.HTML
	Start                    *gettingStartedView // the Getting started panel of an empty home page (gettingStarted); nil elsewhere
	SpaceImport              string              // a new space's home: the import form for that space (wiki.SpaceImport); "" elsewhere
}

// deletedPageView: a page deleted in git history, Sha the commit that
// deleted it, which Deleted Pages' Restore takes (deleted_page.html);
// NoRestore why it can't come back yet (NoRestoreWhy).
type deletedPageView struct {
	view
	Slug, Sha, Date, NoRestore string
	BreadcrumbHTML             template.HTML
}

// intArg: a query or form value as an int; ok false when missing or not an int.
func intArg(v string, present bool) (int, bool) {
	if !present {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	return n, err == nil
}

// formInt: a posted field as an int (intArg), urlencoded or multipart.
func formInt(r *http.Request, name string) (int, bool) {
	_ = r.ParseMultipartForm(32 << 20)
	_, present := r.PostForm[name]
	return intArg(r.PostForm.Get(name), present)
}

// apiToggleCheckbox answers POST /api/toggle-checkbox/{slug}: the page's
// checkbox the view shows at idx (its key: render.TaskOfView) made as the
// view wants it (on), so a tick sent again after
// its answer was lost doesn't take it back. A box that is so already is
// answered as saved, nothing written. Without on (a view from before it was
// sent) the box is flipped.
func (sv *Server) apiToggleCheckbox(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if !sv.tickedThere(w, r, r.PathValue("slug")) || sv.refuseWrite(w, r, r.PathValue("slug")) {
		return
	}
	idx, ok := formInt(r, "idx")
	if !ok || idx < 0 {
		badRequestPage(w)
		return
	}
	var on *bool
	if r.PostForm.Has("on") {
		said := r.PostForm.Get("on")
		if said != "true" && said != "false" {
			badRequestPage(w)
			return
		}
		want := said == "true"
		on = &want
	}
	var key *string
	if r.PostForm.Has("key") {
		said := r.PostForm.Get("key")
		key = &said
	}
	s, ok := sv.readToTick(w, r)
	if !ok {
		return
	}
	content := *s.Current
	if idx = render.TaskOfView(content, idx, key, true, oplog.Logf); idx < 0 {
		writeJSON(w, http.StatusConflict, M{"error": "page_changed"})
		return
	}
	toggled := render.ToggleNthCheckbox(content, idx, on, true, sv.wk.Store.Now(), userOf(r).Name, oplog.Logf)
	if toggled != content {
		if err := sv.wk.Pages.WriteDraft(ph, userOf(r), s, toggled, false); err != nil {
			sv.tickFailed(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, M{"file_hash": mdtext.ContentHash(toggled)})
}

// tickedThere: the page a box is ticked on is there (PageThere); answered
// where not (404, a name no page may have too) or where the store couldn't
// tell (500, nameUnread where it couldn't be asked of the name).
func (sv *Server) tickedThere(w http.ResponseWriter, r *http.Request, slug string) bool {
	if sv.wk.Access.NameFor(userOf(r), slug) != access.NameKept {
		if !sv.refuseUnread(w, r, slug) {
			http.NotFound(w, r)
		}
		return false
	}
	there, ok := sv.pageThere(w, r, nil, slug)
	if ok && !there {
		http.NotFound(w, r)
	}
	return ok && there
}

// tickFailed: the answer to a tick not written: the page changed since
// it was read (by hand, before the write) as one changed since the view
// (409 page_changed, the answer the page handles), else pageFailed's.
func (sv *Server) tickFailed(w http.ResponseWriter, r *http.Request, err error) {
	if sv.wk.Pages.ChangedMeanwhile(err) {
		writeJSON(w, http.StatusConflict, M{"error": "page_changed"})
		return
	}
	pageFailed(w, r, err)
}

// readToTick: the page a checkbox is ticked on, its text and the stamp
// the tick rests on (TickRead: a draft there is joined); ok false where
// it was answered (it couldn't be read, or went away since the look
// before).
func (sv *Server) readToTick(w http.ResponseWriter, r *http.Request) (*pages.EditorSave, bool) {
	s, err := sv.wk.Pages.TickRead(r.PathValue("slug"))
	if err == nil && s.Current == nil {
		err = errors.New("the page went away while it was read")
	}
	if err != nil {
		serverError(w, r, err)
		return nil, false
	}
	return s, true
}

// apiPreview renders posted markdown (the editor's live preview, a task
// chip re-rendered alone: js/page.js rerenderTaskRef).
func (sv *Server) apiPreview(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if tooLarge(err) {
		tooLargeError(w, bodyMax)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Where the boxes it shows are in the text: the editor ticks there.
	w.Header().Set("Zone-Task-Marks", joinInts(render.TaskMarkOffsets(string(body), true, oplog.Logf)))
	// ?page=: the page being edited, for what depends on where the text is
	// (a private folder, or shared); only pages the user may see count.
	rq := sv.newReq(r)
	page, rel := r.URL.Query().Get("page"), ""
	if sv.wk.Access.NameFor(rq.Who(), page) != access.NameKept {
		page = ""
	} else {
		rel = page + ".md" // its relative upload links resolve as on the page
	}
	_, _ = io.WriteString(w, sv.renderMd(rq, string(body), RenderOpts{Page: page, Rel: rel}))
}

// joinInts: numbers as "1,2,3", for a header.
func joinInts(ns []int) string {
	parts := make([]string, len(ns))
	for i, n := range ns {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

// apiRenderNotes: task notes and comments as HTML, as pages render:
// {"notes": [text…], "comments": [text…]} → the same with HTML. A comment
// keeps its lines: a line's end is a line break. "note_tasks" and
// "comment_tasks" ([id…], as long as their texts) name the task of each
// text, whose owner's space its links resolve from (noteTasks); a text
// of no task the user sees ("", or none given), from no space.
// "note_lists" ([ref or null…], as long as the notes) names the list a
// note's task is going to (a new task's, one whose list the dialog
// changes): a note with a ref resolves from that list's owner's space
// instead (noteLists).
func (sv *Server) apiRenderNotes(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	data, err := jsonObject(r)
	if err != nil {
		badRequestPage(w)
		return
	}
	out := M{}
	for _, key := range []string{"notes", "comments"} {
		var texts []string
		if !data.Null(key) {
			var ok bool
			if texts, ok = jsonobj.As[[]string](data[key]); !ok {
				badRequestPage(w)
				return
			}
		}
		tasks, ok := sv.noteTasks(rq, len(texts), data[strings.TrimSuffix(key, "s")+"_tasks"])
		if !ok {
			badRequestPage(w)
			return
		}
		var lists []*place.From
		if key == "notes" {
			if lists, ok = sv.noteLists(rq, tasks, data["note_lists"]); !ok {
				badRequestPage(w)
				return
			}
		}
		out[key] = sv.renderNotes(rq, notesOf(texts, tasks, lists), key == "comments")
		if key == "notes" {
			// Where each one's boxes are in its text: the dialog ticks there.
			marks := make([][]int, len(texts))
			for i, text := range texts {
				marks[i] = render.TaskMarkOffsets(text, false, oplog.Logf)
			}
			out["marks"], out["keys"] = marks, noteKeys(texts)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// noteKeys: each of a list of notes' checkboxes' keys (render.TaskLineKeys),
// which a tick in the notes shown sends.
func noteKeys(texts []string) [][]string {
	keys := make([][]string, len(texts))
	for i, text := range texts {
		keys[i] = render.TaskLineKeys(text, false, oplog.Logf)
	}
	return keys
}

// noteTasks: the task of each of n texts that ids names (a JSON list of
// n task ids, or null or nothing: none), the one with exactly that id
// among the tasks the user sees (TasksByID: no prefix match, no
// recurring task's successor); nil for "" and an id of no such task.
// False where ids is not such a list.
func (sv *Server) noteTasks(rq *shared.Req, n int, ids json.RawMessage) ([]*access.Task, bool) {
	out := make([]*access.Task, n)
	if jsonobj.IsNull(ids) {
		return out, true
	}
	refs, ok := jsonobj.As[[]string](ids)
	if !ok || len(refs) != n {
		return nil, false
	}
	tasks := sv.wk.Tasks.TasksByID(rq.Who(), refs)
	for i, id := range refs {
		out[i] = tasks[strings.ToLower(id)]
	}
	return out, true
}

// noteLists: where each text's task (tasks, noteTasks: nil for a new
// one) is going that refs names (a JSON list of a list ref or null per
// text, or null or nothing: none): for a ref, the From of the owner the
// task put in that list by the user would have (Tasks.ListOwner, as Save
// reads it, a new task's general not made yet too),
// from no space where it names no list they see; nil for null. False
// where refs is not such a list.
func (sv *Server) noteLists(rq *shared.Req, tasks []*access.Task, refs json.RawMessage) ([]*place.From, bool) {
	out := make([]*place.From, len(tasks))
	if jsonobj.IsNull(refs) {
		return out, true
	}
	given, ok := jsonobj.As[[]*string](refs)
	if !ok || len(given) != len(tasks) {
		return nil, false
	}
	for i, ref := range given {
		if ref == nil {
			continue
		}
		f := place.FromNowhere()
		if owner, ok := sv.wk.Tasks.ListOwner(rq.Who(), *ref, tasks[i] == nil); ok {
			f = place.FromOwner(owner)
		}
		out[i] = &f
	}
	return out, true
}

// notesOf: texts as renderNotes takes them, each from the From its list
// gives (lists, noteLists; nil or none: not given), else from the owner's
// space of its task (place.FromOwner), from no space
// where it has none (nil).
func notesOf(texts []string, tasks []*access.Task, lists []*place.From) []noteText {
	out := make([]noteText, len(texts))
	for i, text := range texts {
		out[i] = noteText{text, place.FromNowhere()}
		switch {
		case i < len(lists) && lists[i] != nil:
			out[i].From = *lists[i]
		case tasks[i] != nil:
			out[i].From = place.FromOwner(tasks[i].Owner)
		}
	}
	return out
}

// apiSearch: the search modal's results (?limit=, ?unlinked=1; ?notes=1:
// notes only, for the Notes page's filter).
func (sv *Server) apiSearch(w http.ResponseWriter, r *http.Request) {
	if !formRead(w, r) {
		return
	}
	args := r.URL.Query()
	q := strings.TrimSpace(args.Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, []M{})
		return
	}
	quicknote := args.Get("notes") == "1"
	limit, ok := intArg(args.Get("limit"), args.Has("limit"))
	if !ok {
		limit = search.SearchLimit
	}
	most := search.SearchMaxLimit
	if quicknote {
		most = search.NotesFilterLimit
	}
	rq := sv.newReq(r)
	results, err := sv.searched(rq, q, args.Get("unlinked") == "1", max(1, min(limit, most)), quicknote)
	if err != nil {
		searchRefused(w, r, err)
		return
	}
	// The search dialog's indicator (js/search.js) follows it: indexing → on.
	w.Header().Set("X-Zone-Semantic", sv.wk.Search.SemanticStatus())
	writeJSON(w, http.StatusOK, results)
}

// searchPage: /search, up to SearchPageLimit results (the modal's "All
// results").
func (sv *Server) searchPage(w http.ResponseWriter, r *http.Request) {
	if !formRead(w, r) {
		return
	}
	rq := sv.newReq(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	unlinked := r.URL.Query().Get("unlinked") == "1"
	var results []M
	if q != "" {
		var err error
		if results, err = sv.searched(rq, q, unlinked, search.SearchPageLimit, false); err != nil {
			searchRefused(w, r, err)
			return
		}
	}
	sv.page(w, rq, http.StatusOK, "search.html", "Search: "+q, shell{}, &searchView{Q: q, Results: results,
		Unlinked: unlinked, Limit: search.SearchPageLimit})
}

// searchView: /search (search.html); Results as /api/search answers them.
type searchView struct {
	view
	Q        string
	Results  []M
	Unlinked bool
	Limit    int
}
