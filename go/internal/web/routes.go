// The wiki's routes: pages, the editor, notes, the
// tasks page, previews, page lists.

package web

import (
	"cmp"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

func (sv *Server) pageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /private", sv.privateRoute)         // PagesMu only to make the home (privateRoute)
	mux.HandleFunc("GET /private/{space}", sv.privateRoute) // a private space's home, made as /private's
	sv.groupsRoutes(mux)
	sv.spacesRoutes(mux)
	mux.HandleFunc("GET /groups/{group}", sv.groupRoute) // PagesMu only to make the home (groupRoute)
	mux.HandleFunc("GET /notes", sv.notesPage)
	mux.HandleFunc("GET /page/{slug...}", sv.viewPage)
	mux.HandleFunc("GET /api/page-preview/{slug...}", sv.apiPagePreview)
	mux.HandleFunc("POST /api/notes", sv.writesPages(sv.apiNewNote))
	mux.HandleFunc("GET /edit/{slug...}", sv.editPage)
	mux.HandleFunc("POST /edit/{slug...}", sv.writesPages(sv.savePage))
	mux.HandleFunc("POST /api/save/{slug...}", sv.writesPages(sv.apiSave))
	mux.HandleFunc("GET /new", func(w http.ResponseWriter, r *http.Request) {
		// The spaces the page can go into: those the user writes in (a
		// viewer makes no page).
		main, groups := sv.wk.SpacesWritten(userOf(r))
		// for: where the page starts (for=private, for=group:<name>).
		who := r.URL.Query().Get("for")
		if g, ok := strings.CutPrefix(who, "group:"); who != "private" && !(ok && slices.Contains(groups, g)) {
			who = ""
		}
		// in: the folder the folder view's New page here makes it in.
		rq := sv.newReq(r)
		sv.page(w, rq, http.StatusOK, "new.html", "New Page", shell{}, &newPageView{Main: main, Groups: groups, For: who,
			In: sv.newPageFolder(rq, r.URL.Query().Get("in"))})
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
	mux.HandleFunc("POST /tasks/pin-list", sv.writesPages(sv.pinListRoute))
	mux.HandleFunc("POST /tasks/follow-list", sv.followListRoute)
	mux.HandleFunc("POST /tasks/pin-order", sv.writesPages(sv.pinOrderRoute))
	mux.HandleFunc("GET /api/search", sv.apiSearch)
	mux.HandleFunc("GET /search", sv.searchPage)
	mux.HandleFunc("POST /api/toggle-checkbox/{slug...}", sv.writesPages(sv.apiToggleCheckbox))
	mux.HandleFunc("POST /api/preview", sv.apiPreview)
	mux.HandleFunc("POST /api/render-notes", sv.apiRenderNotes)
	mux.HandleFunc("GET /api/pages", func(w http.ResponseWriter, r *http.Request) {
		rq := sv.newReq(r)
		out := []string{}
		for _, s := range sv.wk.AllSlugs() {
			if !sv.wk.HiddenPage(rq, s) {
				out = append(out, s)
			}
		}
		writeJSON(w, http.StatusOK, out)
	})
}

func badRequestPage(w http.ResponseWriter) { http.Error(w, "Bad Request", http.StatusBadRequest) }

// badPageName: 400 for a slug SafePath refuses, with the reason where it
// is a name a person may have typed (NameRefused).
func badPageName(w http.ResponseWriter, slug string) {
	why, _ := pagefiles.NameRefused(slug)
	http.Error(w, cmp.Or(why.String(), "Bad Request"), http.StatusBadRequest)
}

// refuseName: badPageName for a name NameRefused refuses, answered before
// whose the page is is asked (the doors that read a page's past ask that
// first): it depends on the name alone, so every door says it alike.
// False: go ahead.
func refuseName(w http.ResponseWriter, slug string) bool {
	_, refused := pagefiles.NameRefused(slug)
	if refused {
		badPageName(w, slug)
	}
	return refused
}

func serverError(w http.ResponseWriter, r *http.Request, err error) {
	oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}

func htmlOf(s string) template.HTML { return template.HTML(s) }

// quote percent-encodes s for a URL: letters, digits, _.-~ and / stay.
func quote(s string) string { return mdtext.PathURL(s)[1:] }

// apiNewNote: a new note titled by the form's title; answers its slug.
func (sv *Server) apiNewNote(w http.ResponseWriter, r *http.Request) {
	slug, err := sv.wk.CreateQuicknote(userOf(r), r.PostFormValue("title"), nil, "")
	if pe, ok := refusal.RefusalOf(err); ok {
		http.Error(w, pe.Text(), refusalStatus(pe.Kind))
		return
	}
	if err != nil {
		serverError(w, r, err) // not a refusal: a write or its commit that failed
		return
	}
	writeJSON(w, http.StatusOK, M{"slug": slug})
}

// notesPage: the notes. Its filter runs the search over them
// (js/search.js initNotesFilter); ?q= keeps the query.
func (sv *Server) notesPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	sv.page(w, rq, http.StatusOK, "notes.html", "Notes", shell{}, &notesView{Notes: sv.wk.ListQuicknote(rq),
		Private: sv.wk.PrivateFolder(rq.User) != "", Q: r.URL.Query().Get("q"), BreadcrumbHTML: sv.breadcrumb(rq, []wiki.Crumb{{Label: "Notes", Href: ""}}, "/notes", true, "Notes", "")})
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
// embeds are left out.
func (sv *Server) apiPagePreview(w http.ResponseWriter, r *http.Request) {
	rq, slug := sv.newReq(r), r.PathValue("slug")
	path := sv.wk.SafePath(slug)
	if path == "" || !pagefiles.Exists(path) || sv.wk.HiddenPage(rq, slug) {
		http.NotFound(w, r)
		return
	}
	content, err := pagefiles.ReadText(path)
	if err != nil {
		serverError(w, r, err)
		return
	}
	masked, stash := mdtext.MaskCode(content)
	masked = tasksyntax.TasksRE.ReplaceAllString(masked, "*(tasks)*")
	out := sv.renderMd(rq, mdtext.StripH1(mdtext.UnmaskCode(masked, stash)), RenderOpts{HeadingIDs: render.HeadingPID})
	writeJSON(w, http.StatusOK, M{"title": mdtext.PageTitle(content, slug), "html": out})
}

func (sv *Server) viewPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	slug := strings.TrimSuffix(r.PathValue("slug"), ".md")
	path := sv.wk.SafePath(slug)
	if path == "" {
		badPageName(w, slug)
		return
	}
	if sv.refusePage(w, r, rq, slug) {
		return
	}
	if !pagefiles.Exists(path) {
		sv.pageNotThere(w, r, rq, slug)
		return
	}
	content, err := pagefiles.ReadText(path)
	if err != nil {
		serverError(w, r, err)
		return
	}
	sv.rememberSpace(w, r, rq.Who(), sv.wk.PlaceOf(slug))
	v := sv.pageViewOf(rq, r.URL, slug, path, content)
	sv.page(w, rq, http.StatusOK, "view.html", v.Title, shell{wide: true}, v)
}

// pageNotThere answers the view of a page with no file: one deleted in
// git history offers to come back; any other opens its editor, which makes
// it.
func (sv *Server) pageNotThere(w http.ResponseWriter, r *http.Request, rq *wiki.Req, slug string) {
	if sha, parent, date, ok := sv.wk.LastDeletion(rq.User, slug); ok {
		title := sv.wk.DeletedTitle(rq.User, parent, slug)
		sv.page(w, rq, http.StatusOK, "deleted_page.html", title, shell{}, &deletedPageView{Slug: slug, Sha: sha,
			Date: date, NoRestore: sv.wk.NoRestoreWhy(rq.User, slug), BreadcrumbHTML: sv.buildBreadcrumb(rq, slug, title, "", "")})
		return
	}
	// The page the link was on (wikilinker): its editor offers pages of the
	// name elsewhere, and if it was private or a group's, to make it there.
	var query []string
	if from := r.URL.Query().Get("from"); wiki.NewFromRE.MatchString(from) {
		query = append(query, "from="+from)
	}
	if on := r.URL.Query().Get("on"); on != "" && on == mdtext.ToSlug(on) {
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
// (LookedAt), unless it is opened from the uncommitted-changes list.
func (sv *Server) pageViewOf(rq *wiki.Req, u *url.URL, slug, path, content string) *pageView {
	title := mdtext.PageTitle(content, slug)
	backlinks := sv.visibleBacklinks(rq, slug)
	headings := render.PageHeadings(content)
	tasks := sv.pageLinkedTasks(rq, slug, content, headings)
	sections := sv.linkSections(rq, backlinks, tasks)
	if rel := sv.relatedSection(rq, slug, path, backlinks); rel != nil {
		sections = append(sections, *rel)
	}
	chip := macro("backlinks_chip", pageLinks(backlinks))

	// Viewing a page from the uncommitted-changes list: Commit instead of Edit.
	fromUncommitted := u.Query().Get("from") == "uncommitted" && sv.wk.Cfg.GitEnabled && rq.User.Name != wiki.Visitor
	var bc, metaRow, article template.HTML
	var menu *pageMenuView
	var start *gettingStartedView
	var toc []render.TOCEntry
	var links []string
	if fromUncommitted {
		bc = sv.builtInBreadcrumb(rq, "/uncommitted", "Uncommitted Changes", "/uncommitted", chip, wiki.Crumb{Label: title, Href: ""})
		article = htmlOf(sv.renderMd(rq, mdtext.StripH1(content), RenderOpts{Page: slug, TOC: &toc, Links: &links}))
	} else {
		qs := ""
		if u.RawQuery != "" {
			qs = "?" + u.RawQuery
		}
		bc = sv.buildBreadcrumb(rq, slug, title, chip, qs)
		q := u.Query()
		// The page is before them: its news is read (before the menu and
		// the shell count it).
		sv.wk.LookedAt(rq, slug)
		start = sv.gettingStarted(rq, slug, content)
		menu = sv.pageMenu(rq, slug, title, q)
		changed, commit := sv.lastChanged(slug, path, title)
		if !sv.mayCommit(rq.User, wiki.UncommittedFile{Filepath: slug + ".md"}) {
			commit = nil // who may not write the page commits nothing of it (a visitor, a viewer, who reads its space alone)
		}
		meta, _ := mdtext.ParseFrontmatter(content)
		metaRow = macro("meta_row", metaRowView{TagsHTML: htmlOf(renderTagsPillsHTML(meta.Tags)), Tldr: meta.Tldr,
			Changed: changed, Commit: commit})
		article = htmlOf(sv.renderMd(rq, mdtext.StripH1(content), RenderOpts{Page: slug, HideTags: true, HideTldr: true,
			EditSlug: slug, SectionKeys: render.SectionKeys(content, headings), SectionTasks: tasks, TOC: &toc, Links: &links}))
	}
	private, _, _ := wiki.MarkedAs(sv.wk.PlaceOf(slug))
	var deleteDialog template.HTML
	if menu != nil && menu.Renamable {
		deleteDialog = sv.buildDeleteDialog(slug, title) // Delete…'s, and Ctrl+Delete's
	}
	readOnly, readsAlone := sv.wk.ReadOnly(rq.User, slug), ""
	if readOnly {
		readsAlone = sv.wk.ReadOnlyWhy(rq.User, slug).String()
	}
	return &pageView{Title: title, Slug: slug,
		FromUncommitted: fromUncommitted, Private: private, Mark: sv.wk.PageMark(slug, rq.Who()), ReadOnly: readOnly, ReadsAlone: readsAlone,
		Commits: sv.mayCommit(rq.User, wiki.UncommittedFile{Filepath: slug + ".md"}), TaskKeys: strings.Join(render.TaskLineKeys(content, oplog.Logf), ","),
		BreadcrumbHTML: bc, DeleteDialogHTML: deleteDialog, RailTocHTML: railToc(toc),
		MetaRowHTML: metaRow, ArticleHTML: article, LinkSections: sections, Outlinks: sv.outlinks(rq, slug, path), Files: sv.pageFiles(rq, links), Menu: menu, Start: start}
}

// visibleBacklinks: the pages that link to slug, those the user sees.
func (sv *Server) visibleBacklinks(rq *wiki.Req, slug string) []wiki.PageRef {
	var backlinks []wiki.PageRef
	for _, b := range sv.wk.FindBacklinksIn(rq.PageFiles(sv.wk.Content), slug) {
		if !sv.wk.HiddenPage(rq, b.Slug) {
			backlinks = append(backlinks, b)
		}
	}
	return backlinks
}

// pageLinkedTasks: the open tasks that link to the page slug (its text
// content, its headings), for Linked tasks and its sections' tasks.
func (sv *Server) pageLinkedTasks(rq *wiki.Req, slug, content string, headings []render.PageHeading) []wiki.TaskLink {
	// Tasks the page shows inline already aren't repeated under Linked tasks.
	inline := sv.wk.PageTaskRefs(rq.User, content)
	// A section a task links to is named as the page's heading says it.
	headingNames := map[string]string{}
	for _, h := range headings {
		if h.StartsSection() {
			headingNames[render.SectionAnchor(h.Text)] = mdtext.PlainHeading(h.Text)
		}
	}
	var tasks []wiki.TaskLink
	for _, t := range tasklogic.FindTaskBacklinks(rq.OpenTasks(sv.wk.Content), slug) {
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

// pageView: a page's view (view.html).
type pageView struct {
	view
	Title, Slug                                                             string
	FromUncommitted                                                         bool      // opened from the uncommitted list: Commit instead of Edit
	Private                                                                 bool      // in a private folder (the lock)
	Mark                                                                    wiki.Mark // in a space not everyone is in: the 👥, its space's title and what it says (PageMark)
	ReadOnly                                                                bool      // a page the user sees but may not change (ReadOnly): no Edit, ✎ or ticks
	ReadsAlone                                                              string    // and why (ReadOnlyWhy: they read its space alone, it is an ended space's, a guide that is its owners'), said once below the title but to a viewer or a visitor, whose account changes nothing anywhere
	Commits                                                                 bool      // the page is the user's to commit (mayCommit): Commit from the uncommitted list
	TaskKeys                                                                string    // a key per checkbox (render.TaskLineKeys), comma-separated
	BreadcrumbHTML, DeleteDialogHTML, RailTocHTML, MetaRowHTML, ArticleHTML template.HTML
	LinkSections                                                            []linkSection       // Backlinks, Linked tasks, Related (linkSections)
	Outlinks                                                                []pageLink          // the right column's Links to
	Files                                                                   []shownFile         // Files: the uploads the page links to or shows (pageFiles)
	Menu                                                                    *pageMenuView       // the ⋯ menu (pageMenu); nil from the uncommitted list
	Start                                                                   *gettingStartedView // the Getting started panel of an empty home page (gettingStarted); nil elsewhere
}

// deletedPageView: a page deleted in git history, Sha the commit that
// deleted it, which Deleted Pages' Restore takes (deleted_page.html);
// NoRestore why it can't come back yet (NoRestoreWhy).
type deletedPageView struct {
	view
	Slug, Sha, Date, NoRestore string
	BreadcrumbHTML             template.HTML
}

// editView: the editor (edit.html).
type editView struct {
	view
	Slug, PageTitle, Content    string
	OnlyTitle                   bool   // nothing but the title yet: the cursor starts after it
	Folder                      string // its place's folder where that is a user's or a group's ("spaces/~/alice/journal"), "" elsewhere: where `[[` offers a new page (completion.js)
	HasSection                  bool   // one section (Section, its heading line, its range StartChar–EndChar)
	Section, StartChar, EndChar int
	SectionHeading              string
	FileHash                    string // the file's hash for conflict detection, whole page or section
	CanRename, CanDelete        bool
	CanAssign                   bool // the Task list dialog's Filter by person (canAssign)
	Git                         bool
	RenameError, RenameName     string
	RenameAsk                   string   // a rename to another space, asked first: what it would do, put again of RenameName (renameAsk)
	RenameConfirm               string   // and the yes to it the form sends (wiki.AskError.Confirm)
	PrivateOffer                string   // a new shared page from a private one, or a group's: the slug in that folder to link instead
	OfferGroup                  string   // the group whose folder PrivateOffer is in ("": the user's own)
	OfferOn                     string   // the page whose link led here, when Make it … can point that link at PrivateOffer ("": the note only says how)
	SameName                    []string // a new page opened from a link on LinkOn: the pages of its name elsewhere it may have meant (Did you mean)
	LinkOn                      string   // the page whose link to this missing one SameName's buttons re-point
	LeftDraft                   *leftDraftView
	Paste                       *pasteHintView // after Move to wiki (pasteHint)
	TaskLists                   []string       // the lists there are as this page names them, for the Task list dialog
	BreadcrumbHTML, TasksHTML   template.HTML
}

// leftDraftView: changes the user left here in conflict, offered again.
type leftDraftView struct{ Content, At, Conflict string }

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

var onlyTitleRE = regexp.MustCompile(`^# [^\n]*\n*$`)

func (sv *Server) editPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	a, ok := sv.readEditAsked(w, r, rq)
	if !ok {
		return
	}
	if !a.isNew {
		sv.wk.KeepGivenBase(a.content) // what a later save from this editor is merged from
	}
	// Changes the user left here in conflict: offered on the whole page.
	var left *leftDraftView
	if d, ok := sv.wk.DraftLeft(rq.User.Name, a.path); ok && !a.isNew && d.Content == a.content {
		sv.wk.DropDraft(rq.User.Name, a.path) // the page holds it now: nothing to offer
	} else if ok && !a.isNew {
		if a.hasSection {
			http.Redirect(w, r, mdtext.PathURL("edit", a.slug), http.StatusFound)
			return
		}
		left = &leftDraftView{Content: d.Content, At: d.At.Format("2006-01-02 15:04")}
		if d.Base != "" {
			if merged, _, err := sv.wk.MergeText(d.Base, a.content, d.Content, "theirs"); err == nil {
				left.Conflict = merged
			}
		}
	}
	sv.page(w, rq, http.StatusOK, "edit.html", "Edit — "+a.title, shell{editor: true}, sv.editViewOf(rq, a, left))
}

// editAsked: what the editor is opened on: the page (slug, its file at
// path), its text and title now or, a new page, its first line; the
// section asked for (?section=, ?h=) and the rest of the query.
type editAsked struct {
	slug, path, title, content string
	isNew                      bool
	section                    int
	hasSection                 bool
	q                          url.Values
}

// readEditAsked reads what the editor is opened on, or answers it (a bad
// name, a page the user doesn't see or may not change, a full wiki, an
// error).
func (sv *Server) readEditAsked(w http.ResponseWriter, r *http.Request, rq *wiki.Req) (*editAsked, bool) {
	a := &editAsked{slug: r.PathValue("slug")}
	if a.path = sv.wk.SafePath(a.slug); a.path == "" {
		badPageName(w, a.slug)
		return nil, false
	}
	if sv.refusePage(w, r, rq, a.slug) || sv.refuseWrite(w, r, a.slug) {
		return nil, false // a viewer's editor on a shared page: 403 before anything is typed
	}
	if a.isNew = !pagefiles.Exists(a.path); a.isNew {
		a.title = mdtext.SlugDisplayName(a.slug)
		a.content = "# " + a.title + "\n\n"
		// Full: refused before anything is typed, not at its first save.
		if err := sv.wk.CheckRoom(int64(len(a.content))); err != nil {
			pageFailed(w, r, err)
			return nil, false
		}
	} else {
		var err error
		if a.content, err = pagefiles.ReadText(a.path); err != nil {
			serverError(w, r, err)
			return nil, false
		}
		a.title = mdtext.PageTitle(a.content, a.slug)
	}
	a.q = r.URL.Query()
	a.section, a.hasSection = intArg(a.q.Get("section"), a.q.Has("section"))
	return a, true
}

// editViewOf: the editor's data for what a asks, left the changes the user
// left here in conflict (nil: none).
func (sv *Server) editViewOf(rq *wiki.Req, a *editAsked, left *leftDraftView) *editView {
	slug, q, isNew := a.slug, a.q, a.isNew
	content, section, hasSection := a.content, a.section, a.hasSection
	fileHash, start, end, heading := "", 0, 0, ""
	if hasSection && !isNew {
		s, e, ok := 0, 0, false
		if key := q.Get("h"); key != "" {
			// A ✎ from a page view older than the page: the section it was
			// on, wherever that is by now.
			section, s, e, ok = render.FindSection(content, section, key)
		} else {
			s, e, ok = render.SectionRange(content, section)
		}
		if ok {
			fileHash, start, end = mdtext.ContentHash(content), s, e
			content = strings.TrimRight(mdtext.RuneSlice(content, s, e), "\r\n")
			heading = mdtext.FirstLine(content)
		} else {
			hasSection = false // no such section: the whole page
		}
	}
	editable := !isNew && !hasSection // a whole existing page
	// Nothing but the title yet (a new page, a new note): the cursor
	// starts after it, ready for the body.
	onlyTitle := !hasSection && onlyTitleRE.MatchString(content)
	if !isNew && !hasSection {
		fileHash = mdtext.ContentHash(content)
	}
	var offer newPageOffer
	if isNew && !hasSection {
		offer = sv.newPageOfferOf(rq, slug, q)
	}
	extra := wiki.Crumb{Label: "Edit", Href: ""}
	if hasSection {
		extra = wiki.Crumb{Label: "§ " + strconv.Itoa(section), Href: ""}
	}
	v := &editView{Slug: slug,
		PageTitle: a.title, Content: content, OnlyTitle: onlyTitle, Folder: linkedFolder(sv.wk.PlaceOf(slug)),
		HasSection: hasSection, Section: section, SectionHeading: heading, StartChar: start, EndChar: end, FileHash: fileHash,
		// A visitor (a public wiki) edits and makes pages, and moves none.
		CanRename: editable && !sv.wk.IsProtected(slug) && rq.User.Name != wiki.Visitor, CanDelete: editable && !sv.wk.IsProtected(slug) && rq.User.Name != wiki.Visitor,
		Git: sv.wk.Cfg.GitEnabled, LeftDraft: left,
		PrivateOffer: offer.private, OfferGroup: offer.group, OfferOn: offer.on, SameName: offer.sameName, LinkOn: q.Get("on"), Paste: sv.pasteHint(rq, q.Get("paste"), q.Get("copied") == "1"),
		TaskLists:      sv.wk.ListRefsOn(slug, rq.TaskLists(sv.wk.Content)),
		BreadcrumbHTML: sv.buildBreadcrumb(rq, slug, a.title, "", "", extra),
		CanAssign:      sv.canAssign(rq.Who().Name),
		TasksHTML:      sv.editorTasksHTML(rq, slug)}
	if v.CanRename {
		v.RenameName, v.RenameAsk, v.RenameConfirm, v.RenameError = sv.renameAsk(rq.Who(), slug, q.Get("rename_name"))
	}
	return v
}

// linkedFolder: the folder of p where p is a user's or a group's, the folder
// a new page from a page there is offered in ("spaces/~/alice", a private
// space's "spaces/~/alice/journal", "spaces/dev"); "" for any other place.
func linkedFolder(p wiki.Place) string {
	if p.Personal() || p.ForMembers() {
		return p.Folder()
	}
	return ""
}

// newPageOffer: what the editor of a new page offers besides making it
// where its name says (editView's PrivateOffer, OfferGroup, OfferOn and
// SameName).
type newPageOffer struct {
	private, group, on string
	sameName           []string
}

// newPageOfferOf: the offers of the editor of the new page slug, opened
// from a link (q: from, the link's page's folder; on, the link's page).
func (sv *Server) newPageOfferOf(rq *wiki.Req, slug string, q url.Values) newPageOffer {
	var o newPageOffer
	// A new page from a link on a private page, or a group's: shared, unless
	// it is made in that folder.
	o.private, o.group = sv.wk.SharedNewOffer(rq.User, slug, q.Get("from"))
	// The page the link is on, when it is one of that folder they may
	// change: one click makes the new page there and points the link at it.
	if on := q.Get("on"); o.private != "" && on == mdtext.ToSlug(on) && wiki.NewFrom(sv.wk.PlaceOf(on)) == q.Get("from") &&
		!sv.wk.PlaceOf(on).Shared() && sv.wk.CanWrite(rq.User, on) && sv.wk.SafePath(on) != "" && pagefiles.Exists(sv.wk.SafePath(on)) {
		o.on = on
	}
	// A new page from a link on a page they may change: pages of its name
	// elsewhere, one of which the link may have meant (Did you mean).
	if linkOn := q.Get("on"); linkOn != "" && linkOn == mdtext.ToSlug(linkOn) && sv.wk.CanWrite(rq.User, linkOn) {
		if p := sv.wk.SafePath(linkOn); p != "" {
			if text, err := pagefiles.ReadText(p); err == nil && pagefiles.PageLinkTargets(text, linkOn)[slug] {
				o.sameName = sv.wk.SameNamePages(rq, slug, wiki.MaxSameName)
			}
		}
	}
	return o
}

// editorTasksHTML: the editor's hidden task app, for Make task; none for a
// public wiki's visitor, who makes no tasks.
func (sv *Server) editorTasksHTML(rq *wiki.Req, slug string) template.HTML {
	if rq.User.Name == wiki.Visitor {
		return ""
	}
	return htmlOf(sv.buildTasksEmbed(rq, wiki.TasksParams{}, 0, true, "", "", ""))
}

// postedContent: the editor's text, the browser's CRLF line ends as LF.
func postedContent(r *http.Request) string {
	return pagefiles.Newlines(r.PostFormValue("content"))
}

// readEditorSave reads the editor's post, or answers it (bad slug, error).
func (sv *Server) readEditorSave(w http.ResponseWriter, r *http.Request) (*wiki.EditorSave, bool) {
	s := &wiki.EditorSave{Slug: r.PathValue("slug")}
	if s.Path = sv.wk.SafePath(s.Slug); s.Path == "" {
		badPageName(w, s.Slug)
		return nil, false
	}
	if sv.refuseWrite(w, r, s.Slug) {
		return nil, false
	}
	s.Text, s.FileHash = postedContent(r), r.PostFormValue("file_hash")
	start, okS := formInt(r, "start_char")
	end, okE := formInt(r, "end_char")
	s.Start, s.End, s.Section = start, end, s.FileHash != "" && okS && okE
	current, err := pagefiles.CurrentText(s.Path)
	if err != nil {
		serverError(w, r, err)
		return nil, false
	}
	s.Current = current
	return s, true
}

// linkNew: POST /link-new: the new page slug, opened from a link on the
// page on (one of the user's private pages, or a group's), is made in on's
// folder instead of shared: the link on on points there, and the editor
// opens for the page in that folder (LinkNewOp).
func (sv *Server) linkNew(w http.ResponseWriter, r *http.Request) {
	target, err := sv.wk.LinkNewOp(userOf(r), r.PostFormValue("on"), r.PostFormValue("slug"))
	if err != nil && !pagefiles.WrittenAnyway(err) {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("edit", target), http.StatusSeeOther)
}

// relink: POST /relink: the editor of the missing page slug, opened from a
// link on the page on, offered target, a page of that name elsewhere (Did
// you mean): the link on on points there (RelinkOp), and target is shown.
func (sv *Server) relink(w http.ResponseWriter, r *http.Request) {
	target := r.PostFormValue("target")
	if err := sv.wk.RelinkOp(sv.newReq(r), r.PostFormValue("on"), r.PostFormValue("slug"), target); err != nil && !pagefiles.WrittenAnyway(err) {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", mdtext.ToSlug(target)), http.StatusSeeOther)
}

func (sv *Server) savePage(w http.ResponseWriter, r *http.Request) {
	s, ok := sv.readEditorSave(w, r)
	if !ok {
		return
	}
	content := s.Text
	conflict := mdtext.PathURL("edit", s.Slug) + "?conflict=1"
	var changed bool
	if s.Section {
		var spliced string
		if spliced, _, _, _, ok = mdtext.SpliceSection(s.Current, s.FileHash, s.Start, s.End, content); ok {
			content = spliced
		}
		changed = !ok
	} else {
		changed = s.ChangedSince()
	}
	if changed {
		// Changed since the editor loaded it: merged, if it merges cleanly.
		m, ok := sv.wk.MergeSave(s, userOf(r))
		if !ok || !m.Clean {
			http.Redirect(w, r, conflict, http.StatusFound)
			return
		}
		content = m.Content
	}
	if err := sv.wk.WriteDraft(userOf(r), s.Slug, s.Path, s.Current, content, true); err != nil {
		pageFailed(w, r, err)
		return
	}
	sv.wk.KeepBase(content)
	sv.wk.DropDraft(userOf(r).Name, s.Path)
	http.Redirect(w, r, mdtext.PathURL("page", s.Slug), http.StatusFound)
}

// apiSave: the editor's auto-save (no commit): a whole page, a section
// (guarded by the file's hash), or force_section (spliced where the section
// with section_heading is now, refused if that can't be told). A
// save onto a file that changed since is merged when the editor takes a
// merged answer (merge=1: it puts the merged text into its textarea) and
// the lines don't clash; else 409.
func (sv *Server) apiSave(w http.ResponseWriter, r *http.Request) {
	s, ok := sv.readEditorSave(w, r)
	if !ok {
		return
	}
	force, okF := formInt(r, "force_section")
	isForce := okF && force >= 1
	if r.PostFormValue("set_aside") == "1" {
		sv.setAside(w, r, s, force)
		return
	}
	if r.PostFormValue("keep_left") == "1" {
		// Leaving the page with the banner up or markers left: kept for the
		// next visit, the page left as it is.
		sv.keepLeftDraft(r, s)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	t, ok := sv.checkSave(w, r, s, force, isForce)
	if !ok {
		return
	}
	write := sv.wk.WriteDraft
	if isForce || r.PostFormValue("overwrite") == "1" {
		// Keep mine: whatever the page holds, but never what was never in git.
		write = func(user asker.Asker, slug, path string, current *string, text string, _ bool) error {
			return sv.wk.KeepMineOp(user, slug, path, current, text)
		}
	}
	if err := write(userOf(r), s.Slug, s.Path, s.Current, t.content, false); err != nil {
		pageFailed(w, r, err)
		return
	}
	sv.wk.DropDraft(userOf(r).Name, s.Path)
	sv.wk.KeepBase(t.content)
	writeJSON(w, http.StatusOK, t.answer(s, isForce))
}

// savedText: what an auto-save writes: the page's whole text, its hash
// and, for a section, the section's range in it; merged when the save was
// merged with a change made since (saveConflict).
type savedText struct {
	content, hash string
	start, end    int
	merged        *wiki.MergeOutcome
}

// checkSave: what the auto-save s writes, after its checks: force (>= 1:
// isForce) into the section found by its heading, a section guarded by
// the file's hash, or the whole page; a change made since merged when it
// can be. ok false when it was answered (the file or section gone, a
// conflict).
func (sv *Server) checkSave(w http.ResponseWriter, r *http.Request, s *wiki.EditorSave, force int, isForce bool) (*savedText, bool) {
	t := &savedText{}
	switch {
	case isForce:
		// Into the file as it is now, without the hash guard: the section
		// the editor was on, found by its heading, or nothing is written.
		if s.Current == nil {
			http.NotFound(w, r)
			return nil, false
		}
		_, start, end, ok := render.FindSection(*s.Current, force, render.HeadingKey(r.PostFormValue("section_heading")))
		if !ok {
			writeJSON(w, http.StatusConflict, M{"error": "section_gone", "file_hash": sv.wk.KeepGivenBase(*s.Current)})
			return nil, false
		}
		t.content, t.hash, t.start, t.end, _ = mdtext.SpliceSection(s.Current, mdtext.ContentHash(*s.Current), start, end, s.Text)
	case s.Section:
		var ok bool
		if t.content, t.hash, t.start, t.end, ok = mdtext.SpliceSection(s.Current, s.FileHash, s.Start, s.End, s.Text); !ok && sv.saveConflict(w, r, s, t) {
			return nil, false
		}
	default:
		// The whole page: a hash checks for a conflict.
		t.content = s.Text
		if s.ChangedSince() && sv.saveConflict(w, r, s, t) {
			return nil, false
		}
	}
	return t, true
}

// saveConflict: the file changed since the editor loaded it. Merged into
// t if it can be and the editor takes a merged answer (false), else a 409
// (true).
func (sv *Server) saveConflict(w http.ResponseWriter, r *http.Request, s *wiki.EditorSave, t *savedText) bool {
	m, ok := sv.wk.MergeSave(s, userOf(r))
	if ok && m.Clean && r.PostFormValue("merge") == "1" {
		t.merged, t.content = &m, m.Content
		t.hash, t.start, t.end = mdtext.ContentHash(t.content), m.Start, m.End
		return false
	}
	answer := M{"error": "file_changed"}
	if s.Current != nil {
		answer["file_hash"] = sv.wk.KeepGivenBase(*s.Current) // Merge by hand saves from it
	}
	if ok {
		answer["by"] = m.By
		if !m.Clean && !s.Section {
			// The lines that clash, with git's markers, for Merge by hand.
			answer["conflict"] = m.Content
		}
	}
	if r.PostFormValue("leaving") == "1" {
		sv.keepLeftDraft(r, s)
	}
	writeJSON(w, http.StatusConflict, answer)
	return true
}

// answer: the auto-save's answer once t is written (s the save, isForce
// a force_section).
func (t *savedText) answer(s *wiki.EditorSave, isForce bool) M {
	switch {
	case t.merged != nil:
		// The merged text, for the editor's textarea: the section's, as /edit
		// gives it; and the save's own, which an editor typed on meanwhile
		// saves from next.
		text := t.content
		answer := M{"file_hash": t.hash, "merged": true, "by": t.merged.By, "sent_hash": t.merged.SentHash}
		if s.Section {
			text = strings.TrimRight(mdtext.RuneSlice(t.content, t.start, t.end), "\n")
			answer["start_char"], answer["end_char"] = t.start, t.end
			answer["sent_start"], answer["sent_end"] = t.merged.SentStart, t.merged.SentEnd
		}
		answer["content"] = text
		return answer
	case s.Section || isForce:
		return M{"file_hash": t.hash, "start_char": t.start, "end_char": t.end}
	default:
		// Also for a save without a hash (a new page's first, Keep mine):
		// the editor's next save then goes from what this one wrote.
		return M{"file_hash": mdtext.ContentHash(t.content)}
	}
}

// setAside: Reload theirs after a conflict, the editor's text (a whole
// page, or a section by index) committed as the user's first, then the
// page back as it is now, so what was typed is in the page's history, not
// lost. {set_aside: false}: without git there is no history to keep it in.
func (sv *Server) setAside(w http.ResponseWriter, r *http.Request, s *wiki.EditorSave, section int) {
	if s.Current == nil {
		http.NotFound(w, r)
		return
	}
	theirs, mine := *s.Current, s.Text
	if section >= 1 {
		// Only for the page's history, so a section that can't be told loses
		// nothing: the text is added at the end there.
		mine, _ = render.SpliceIntoPage(theirs, section, r.PostFormValue("section_heading"), s.Text)
	}
	if !sv.wk.Cfg.GitEnabled || mine == theirs {
		writeJSON(w, http.StatusOK, M{"set_aside": false})
		return
	}
	if err := sv.wk.SetAsideOp(userOf(r), s.Slug, mine, theirs); err != nil {
		pageFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, M{"set_aside": true})
}

// keepLeftDraft: the editor's save on leaving the page (leaving=1) was
// refused: its text, as a whole page, is kept for its user (LeaveDraft).
// A section goes into the text it came from, or, that not kept, into the
// page as it is now at its index (section_idx).
func (sv *Server) keepLeftDraft(r *http.Request, s *wiki.EditorSave) {
	base, _ := sv.wk.BaseText(s.FileHash)
	whole := s.Text
	if s.Section {
		var ok bool
		switch idx, hasIdx := formInt(r, "section_idx"); {
		case base != "":
			whole, _, _, _, ok = mdtext.SpliceSection(&base, s.FileHash, s.Start, s.End, s.Text)
		case hasIdx && s.Current != nil:
			// A section that can't be told: at the end, for the banner's choices.
			whole, _ = render.SpliceIntoPage(*s.Current, idx, r.PostFormValue("section_heading"), s.Text)
			ok = true
		}
		if !ok {
			return
		}
	}
	sv.wk.LeaveDraft(userOf(r).Name, s.Path, whole, base)
}

// newPageView: /new (new.html): the groups the user is in, whose folders a
// new page can be made in.
type newPageView struct {
	view
	Main   bool // the user writes in the main space
	Groups []string
	For    string // what For starts at: "", "private", "group:<name>"
	In     string // the folder it is made in (newPageFolder), which then decides its space; "" none
}

// createPage: /new, the form for a new page's name (pages are made from
// links to them; this is its form without JavaScript); private=1 (or
// for=private) puts the page in the user's private folder, for=group:<name>
// in the folder of a group they are in, in=<folder> in that folder (the
// folder view's New page here).
func (sv *Server) createPage(w http.ResponseWriter, r *http.Request) {
	raw := r.PostFormValue("slug")
	if err := pagefiles.TitleRefused(raw); err != nil { // the new page's title: one line
		pageFailed(w, r, err)
		return
	}
	slug := mdtext.ToSlug(raw)
	who := r.PostFormValue("for")
	// in: the folder named by New page here; the write asks who may write there.
	if in := r.PostFormValue("in"); in != "" && slug != "" {
		slug, who = mdtext.ToSlug(in+"/"+raw), ""
	} else if own := sv.wk.PrivateFolder(userOf(r)); own != "" && slug != "" && (r.PostFormValue("private") == "1" || who == "private") &&
		!strings.HasPrefix(slug, own+"/") {
		slug = own + "/" + slug
	}
	if _, folder, ok := sv.wk.GroupOffered(userOf(r), who); ok && slug != "" && !strings.HasPrefix(slug, folder+"/") {
		slug = folder + "/" + slug
	}
	if slug == "" {
		badRequestPage(w)
		return
	}
	// A page by that name is there already: it opens in the editor.
	if err := sv.wk.CreatePageOp(userOf(r), slug, "# "+mdtext.TitleWords(strings.TrimSpace(raw))+"\n\n", ""); err != nil {
		if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedExists {
			pageFailed(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("edit", slug), http.StatusFound)
}

func (sv *Server) renamePage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	// Back to where the rename was asked for: the editor, or the page view's
	// ⋯ menu (which reopens its dialog with the error).
	back := mdtext.PathURL("edit", slug)
	if r.PostFormValue("from") == "page" {
		back = mdtext.PathURL("page", slug)
	}
	// share_to: a space Share… or Make shared… showed with the move's
	// question (ShareTargets), sent as the yes to it (wiki.AskError.Confirm): the name
	// and the yes at once, while it is one of the spaces offered.
	raw, shared := r.PostFormValue("new_name"), r.PostFormValue("share_to")
	if shared != "" {
		raw, _ = wiki.SplitConfirm(shared)
	}
	// mdtext.ToSlug keeps underscores, so note timestamps survive a rename.
	newSlug := mdtext.ToSlug(strings.TrimSpace(raw))
	if newSlug == "" {
		newSlug = slug
	}
	// confirmed: the yes to the question of a move to another space the
	// rename dialog put of that name (renameAsk), its digest with it: a yes
	// to one name is none to another, and one to a question changed since
	// (a member list, say) asks again.
	confirm := r.PostFormValue("confirmed")
	if shared != "" {
		confirm = ""
		if slices.ContainsFunc(sv.wk.ShareTargets(userOf(r), slug), func(t wiki.ShareTarget) bool { return t.Slug == newSlug }) {
			confirm = shared
		}
	}
	_, _, err := sv.wk.RenamePageOp(userOf(r), slug, newSlug, "", wiki.ConfirmedDigest(confirm, newSlug))
	if ask := (*wiki.AskError)(nil); errors.As(err, &ask) {
		// The name alone: the dialog puts the question again (renameAsk).
		http.Redirect(w, r, back+"?rename_name="+quote(newSlug), http.StatusFound)
		return
	}
	if _, err = wiki.Partly(err); err != nil {
		switch pe, ok := refusal.RefusalOf(err); {
		case !ok || pe.Kind == refusal.RefusedNotFound || pe.Kind == refusal.RefusedProtected || pe.Kind == refusal.RefusedReadOnly:
			pageFailed(w, r, err)
		case pe.Kind == refusal.RefusedUnchanged:
			http.Redirect(w, r, back, http.StatusFound)
		default:
			// The name alone here too: the dialog says the refusal again
			// from it (renameAsk), so no words of a request are shown.
			http.Redirect(w, r, back+"?rename_name="+quote(newSlug), http.StatusFound)
		}
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", newSlug), http.StatusFound)
}

// quicknoteArg: the note a Move to wiki or Append route acts on
// (400 for another page, 404 for none).
func (sv *Server) quicknoteArg(w http.ResponseWriter, r *http.Request) (string, bool) {
	slug := r.PathValue("slug")
	if _, err := sv.wk.NotePath(userOf(r), slug); err != nil {
		pageFailed(w, r, err)
		return "", false
	}
	return slug, true
}

// promotePage moves a note into the wiki (the Move to wiki dialog),
// links to it following, with its own commit message.
func (sv *Server) promotePage(w http.ResponseWriter, r *http.Request) {
	slug, ok := sv.quicknoteArg(w, r)
	if !ok {
		return
	}
	rawLink := strings.TrimSpace(r.PostFormValue("link_from"))
	folder, name, keepDate := r.PostFormValue("folder"), r.PostFormValue("name"), r.PostFormValue("keep_date") != ""
	date := ""
	if keepDate {
		date = wiki.NoteDate(slug)
	}
	to := mdtext.PromotedSlug(folder, name, date)
	// A refusal and a question both go back with the name alone (and the
	// page to link from typed): the page view says them again from it
	// (promoteAsk), so no words of a request are shown in the dialog.
	back := mdtext.PathURL("page", slug) + "?promote_to=" + url.QueryEscape(to) + "&promote_link=" + url.QueryEscape(rawLink)
	linkSlug, linkPath, ok := sv.linkFrom(userOf(r), slug, rawLink)
	if !ok {
		http.Redirect(w, r, back, http.StatusFound)
		return
	}
	// confirmed: the yes to the question the dialog put of that name, its
	// digest with it (asked again below, the dialog filled in with it).
	newSlug, _, err := sv.wk.MoveQuicknote(userOf(r), slug, folder, name, keepDate, "", wiki.ConfirmedDigest(r.PostFormValue("confirmed"), to))
	if _, err = wiki.Partly(err); err != nil {
		if _, refused := refusal.RefusalOf(err); refused || errors.As(err, new(*wiki.AskError)) {
			http.Redirect(w, r, back, http.StatusFound)
			return
		}
		serverError(w, r, err)
		return
	}
	// The page to link it from opens in the editor, the link to paste where
	// it belongs (js/pagemenu.js copied it on Move); a page linking to the
	// note already links here now: nothing to paste.
	if linkPath != "" {
		text, _ := pagefiles.ReadText(linkPath)
		if !pagefiles.PageLinkTargets(text, linkSlug)[newSlug] {
			copied := ""
			if r.PostFormValue("copied") == "1" {
				copied = "&copied=1"
			}
			http.Redirect(w, r, mdtext.PathURL("edit", linkSlug)+"?paste="+quote(newSlug)+copied, http.StatusFound)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("page", newSlug), http.StatusFound)
}

// linkFrom: the page a note's Move to wiki is to be linked from, as typed
// in its dialog (raw; "" for none): its slug and file. ok false where there
// is no such page user may change, or it is the note itself.
func (sv *Server) linkFrom(user wiki.Asker, slug, raw string) (linkSlug, linkPath string, ok bool) {
	if raw == "" {
		return "", "", true
	}
	linkSlug = sv.wk.PageFromInput(raw)
	if linkSlug != "" && sv.wk.CanWrite(user, linkSlug) {
		linkPath = sv.wk.SafePath(linkSlug)
	}
	if linkPath == "" || !pagefiles.Exists(linkPath) || linkSlug == slug {
		return linkSlug, "", false
	}
	return linkSlug, linkPath, true
}

// appendPage appends a note to a page as a section and deletes the
// note; links to the note point at that section, all in one commit.
func (sv *Server) appendPage(w http.ResponseWriter, r *http.Request) {
	slug, ok := sv.quicknoteArg(w, r)
	if !ok {
		return
	}
	raw, heading := strings.TrimSpace(r.PostFormValue("page")), r.PostFormValue("heading")
	// A refusal goes back with the page and the heading typed alone: the
	// page view says it again from them (appendAsk), so no words of a
	// request are shown in the dialog.
	back := mdtext.PathURL("page", slug) + "?append_page=" + url.QueryEscape(raw) + "&append_heading=" + url.QueryEscape(heading)
	target := sv.wk.PageFromInput(raw)
	if sv.appendAsk(userOf(r), slug, raw, heading) != "" {
		http.Redirect(w, r, back, http.StatusFound)
		return
	}
	anchor, _, _, err := sv.wk.AppendQuicknote(userOf(r), slug, target, heading, "")
	if _, err = wiki.Partly(err); err != nil {
		if _, refused := refusal.RefusalOf(err); refused {
			http.Redirect(w, r, back, http.StatusFound)
			return
		}
		serverError(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", target)+"#"+anchor, http.StatusFound)
}

// appendAsk: why Append to page's dialog can't append the note slug to the
// page typed (raw) under heading, said; "" when it can. The page typed is
// in no sentence: it stays in its field.
func (sv *Server) appendAsk(user wiki.Asker, slug, raw, heading string) string {
	target := sv.wk.PageFromInput(raw)
	if target != "" && sv.wk.ReadOnly(user, target) {
		return sv.wk.ReadOnlyWhy(user, target).String()
	}
	if raw != "" && (target == "" || !sv.wk.CanWrite(user, target) || sv.wk.SafePath(target) == "" || !pagefiles.Exists(sv.wk.SafePath(target))) {
		return "There is no page of that name"
	}
	if pe, ok := refusal.RefusalOf(sv.wk.CheckAppend(user, slug, target, heading)); ok {
		return pe.Text()
	}
	return ""
}

func (sv *Server) deletePage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if _, err := sv.wk.DeletePageOp(userOf(r), slug, ""); err != nil {
		pageFailed(w, r, err)
		return
	}
	next := r.PostFormValue("next")
	if !isLocalPath(next) || strings.Contains(next, "/page/"+slug) || strings.Contains(next, "/edit/"+slug) {
		next = "/page/index"
	}
	http.Redirect(w, r, next, http.StatusFound)
}

// apiPagesList: every page for the search modal's list, and the built-in
// ones: Tasks and Notes are modules (typing finds them); Changes and
// Deleted Pages are pinned to the top of the empty query's list (special).
func (sv *Server) apiPagesList(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	counts := sv.wk.AllBacklinkCounts(rq)
	pages := []M{}
	for _, p := range rq.PageFiles(sv.wk.Content) {
		if sv.wk.HiddenPage(rq, p.Slug) {
			continue
		}
		title, _ := sv.wk.PageMeta(p.Path, p.Slug)
		st, err := os.Stat(p.Path)
		if err != nil {
			continue
		}
		// Not hidden above: a private page is the user's own, a group's page one of the user's groups'.
		private, group, in := wiki.MarkedAs(sv.wk.PlaceOf(p.Slug))
		space := ""
		if group != "" {
			space = sv.wk.SpaceTitle(sv.wk.PlaceOf(p.Slug)) // the 👥's tooltip names it by its title
		}
		pages = append(pages, M{"slug": p.Slug, "title": title, "links": counts[p.Slug], "private": private,
			"group": group, "space": space, "in": in, // the search modal's Where
			"note":  sv.wk.IsQuicknote(p.Slug), // the search modal's Notes filter
			"mtime": st.ModTime().Unix(), "created": sv.wk.FmtDate(wiki.ChangeTime(st)), "edited": sv.wk.FmtDate(st.ModTime())})
	}
	sort.SliceStable(pages, func(i, j int) bool {
		return strings.ToLower(pages[i]["title"].(string)) < strings.ToLower(pages[j]["title"].(string))
	})
	if rq.User.Name == wiki.Visitor {
		// A public wiki's visitor: the pages, not the views that need an account.
		writeJSON(w, http.StatusOK, pages)
		return
	}
	out := []M{}
	if sv.wk.Cfg.GitEnabled {
		out = append(out,
			M{"slug": "/changes", "title": "Changes", "href": "/changes", "links": 0, "mtime": 0, "builtin": true, "special": true},
			M{"slug": "_deleted", "title": "Deleted Pages", "links": 0, "mtime": 0, "builtin": true, "special": true})
	}
	out = append(out, pages...)
	out = append(out,
		M{"slug": "/tasks", "title": "Tasks", "href": "/tasks", "links": 0, "mtime": 0, "builtin": true},
		M{"slug": "/notes", "title": "Notes", "href": "/notes", "links": 0, "mtime": 0, "builtin": true},
		M{"slug": "/help", "title": "Help", "href": "/help", "links": 0, "mtime": 0, "builtin": true})
	if !sv.wk.ChangesNothing(rq.User) {
		// Found by typing, as Help is: the one way to Import pages.
		out = append(out, M{"slug": "/import", "title": "Import pages", "href": "/import", "links": 0, "mtime": 0, "builtin": true})
	}
	writeJSON(w, http.StatusOK, out)
}

// tasksPage: /tasks, every task; with ?list= that list (by its ref), with
// its settings, ?list=none the tasks in no list; with ?mine=1 My tasks,
// the user's home view (mineFilter); with ?tag= every task, filtered by the tag (tasks.js
// reads it). Every link to "the tasks" goes here; [[tasks: …]] embeds are
// for views on ordinary pages.
func (sv *Server) tasksPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	q := r.URL.Query()
	var c tasksCase
	switch ref := tasksyntax.CleanList(q.Get("list")); {
	case ref != "":
		c = sv.listTasksCase(rq, ref)
	case q.Get("mine") != "":
		// ?mine=1: My tasks, one task app; with no list in the wiki that is
		// every task, at /tasks.
		if len(rq.TaskLists(sv.wk.Content)) == 0 {
			http.Redirect(w, r, "/tasks", http.StatusFound)
			return
		}
		c = sv.mineTasksCase(rq)
	case q.Get("updates") != "":
		// ?updates=1: where Updates was, a view of the tasks until it became
		// a page of its own (updates.go), which sends who has none on.
		http.Redirect(w, r, tasklogic.UpdatesHref, http.StatusFound)
		return
	default:
		c = sv.allTasksCase(rq.Who())
	}
	if c.place != "" {
		rq.TasksPlace = c.place
		rememberTasksPlace(w, r, c.place)
	}
	// Wide: the side columns on big screens, the lists on the left.
	sv.page(w, rq, http.StatusOK, "tasks_page.html", c.title, shell{wide: true}, sv.tasksPageViewOf(rq, q, c))
}

// tasksCase: which view /tasks shows (All tasks, a list, the Inbox, My
// tasks, or a list that isn't there) and what it is called. place is the
// view's key in the list switcher ("all", "list:<ref>", the Inbox's,
// "mine"; "" for a missing list: nothing in the switcher is current); key
// names the view for the navigation trail (the breadcrumb's; no page has
// it); sections and chip: a list's Backlinks.
type tasksCase struct {
	params         wiki.TasksParams
	title, heading string
	list           *wiki.ListInfo
	missing        string // the name ?list= gave when no list has it
	mine, inbox    bool
	sections       []linkSection
	chip           template.HTML
	crumbs         []wiki.Crumb
	key, place     string
}

// allTasksCase: /tasks, every task.
func (sv *Server) allTasksCase(user asker.Asker) tasksCase {
	return tasksCase{params: sv.allTasksParams(user), title: "Tasks", heading: "All tasks",
		crumbs: []wiki.Crumb{{Label: "Tasks", Href: ""}}, key: "/tasks", place: "all"}
}

// mineTasksCase: ?mine=1, My tasks.
func (sv *Server) mineTasksCase(rq *wiki.Req) tasksCase {
	return tasksCase{params: sv.wk.MineParams(rq.Who()), title: "My tasks", heading: "My tasks", mine: true,
		crumbs: []wiki.Crumb{{Label: "Tasks", Href: "/tasks"}, {Label: "My tasks", Href: ""}}, key: tasklogic.MineHref, place: "mine"}
}

// listTasksCase: ?list=<ref>: the list of that ref, the Inbox (?list=inbox,
// the tasks in no list), or, when there is neither, the name it gave.
func (sv *Server) listTasksCase(rq *wiki.Req, ref string) tasksCase {
	c := tasksCase{key: "/tasks?list=" + ref}
	name := ref
	if l, ok := tasksyntax.ResolveList(ref, rq.TaskLists(sv.wk.Content)); ok {
		c.list, c.params, name, c.place = &l, l.Params, sv.listLabel(l), "list:"+l.Ref // the name as the list has it, with its space
		// Backlinks: the pages that embed the list, as a page's are.
		if pages := rq.ListPages(sv.wk.Content, l.Ref); len(pages) > 0 {
			c.sections = []linkSection{{ID: "backlinks", Heading: "Backlinks", Links: pageLinks(pages)}}
			c.chip = macro("backlinks_chip", pageLinks(pages))
		}
		c.title, c.heading = "List: "+name, "List: "+name
	} else if tasksyntax.IsInbox(ref, rq.TaskLists(sv.wk.Content)) && rq.HasInbox(sv.wk.Content) {
		c.params, name, c.place, c.title, c.heading = sv.inboxParams(rq.Who()), "Inbox", tasksyntax.InboxRef, "Inbox", "Inbox"
		c.inbox = true
	} else {
		c.missing, c.title, c.heading = ref, "List: "+name, "List: "+name
	}
	c.crumbs = []wiki.Crumb{{Label: "Tasks", Href: "/tasks"}, {Label: name, Href: ""}}
	return c
}

// tasksPageViewOf: the data of /tasks for the view c: its tasks, the list
// switcher, the ⋯ menu and its dialogs (q: a dialog back from a refusal).
func (sv *Server) tasksPageViewOf(rq *wiki.Req, q url.Values, c tasksCase) *tasksPageView {
	var tasksHTML string
	if c.missing != "" {
		tasksHTML = sv.noListHTML(rq, c.missing, "", 0)
	} else {
		tasksHTML = sv.buildTasksEmbed(rq, c.params, 0, false, "", "", sv.tasksInitial(rq, paramsScope(c.params)))
	}
	more, places := sv.taskSwitcher(rq, c.place)
	v := &tasksPageView{Heading: c.heading, Missing: c.missing,
		Menu: !rq.Sharing && (c.missing == "" || sv.wk.MayWriteTasks(rq.Who()) == nil), Write: sv.wk.MayWriteTasks(rq.Who()) == nil, Users: sv.wk.PrivateFolder(rq.User) != "",
		Mine: c.mine, MineAssigns: c.mine && sv.wk.MineAssigns(rq.Who()), Inbox: c.inbox, InboxPrivate: c.inbox && !sv.wk.InboxOwner(rq.Who()).Shared(),
		NewListName: q.Get("newlist_name"), Places: places, More: more, TasksHTML: htmlOf(tasksHTML), LinkSections: c.sections,
		BreadcrumbHTML: sv.breadcrumb(rq, c.crumbs, c.key, true, c.title, c.chip)}
	v.NewListPlaces = sv.newListPlaces(rq.Who())
	v.Main, v.Groups = sv.wk.SpacesWritten(rq.Who())
	sv.newListDialog(rq, q, v, c.list)
	if c.mine {
		v.LeftOutLists = sv.leftOutLinks(rq)
		if v.MineAssigns {
			v.Given, v.GivenHref = tasklogic.GivenToOthers(rq.Who(), rq.OpenTasks(sv.wk.Content)), tasklogic.GivenHref
		}
	}
	if c.list != nil {
		sv.listMenuOf(rq, q, v, c.list)
	} else {
		sv.tagMenuOf(rq, q, v, c.place)
	}
	return v
}

// taskSwitcher: the list switcher: the pills, the view at place the current
// one; a view that has no pill is under More, which then names it.
func (sv *Server) taskSwitcher(rq *wiki.Req, place string) (*TasksMore, []TaskPlace) {
	more := sv.taskMore(rq, place)
	var places []TaskPlace
	if more != nil {
		places = sv.taskPlaces(rq)
		for i := range places {
			places[i].Current = places[i].Key == place
		}
	}
	return more, places
}

// newListDialog: New list…'s For, of the spaces the user may make a list
// in (v.NewListPlaces), starting with the view's (a list's space, list;
// else the main space).
// Back from a refusal, with the name and the place alone, what they are
// refused for is said again here, of a place its select offers (and then
// has chosen), read as CreateListOp takes it (newListPlace: private:<space>
// one of the user's private spaces, never the main space); a link may open
// it on a space (?newlist_for=@dev).
func (sv *Server) newListDialog(rq *wiki.Req, q url.Values, v *tasksPageView, list *wiki.ListInfo) {
	view := ""
	if list != nil {
		view = listFor(*list)
	}
	v.NewListFor = newListFor(v.NewListPlaces, view)
	if q.Has("newlist_for") || q.Has("newlist_name") {
		v.NewListOpen = true
		_, _, known := newListPlace(q.Get("newlist_for"))
		if place := forValue(q.Get("newlist_for")); !known || !newListOffers(v.NewListPlaces, place) && v.Users {
			v.NewListError = msgPlaceNotOffered
		} else {
			v.NewListFor = place
			if q.Has("newlist_name") {
				private, group, _ := newListPlace(place)
				v.NewListError, _ = listAsk(sv.wk.CheckNewList(rq.Who(), v.NewListName, private, group), "")
			}
		}
	}
}

// tagMenuOf: of the view of every place (all) filtered by one tag
// (?tag=<one tag>), the tag's Rename… in the menu.
func (sv *Server) tagMenuOf(rq *wiki.Req, q url.Values, v *tasksPageView, place string) {
	if tags := taskmodel.CleanTags([]string{q.Get("tag")}); place == "all" && len(tags) == 1 && !strings.ContainsAny(tags[0], ",|") {
		v.Tag = tags[0]
		v.RenameName = tasklogic.FirstNonEmpty(q.Get("rename_name"), v.Tag)
		if q.Has("rename_name") {
			v.RenameError, v.RenameMerge = sv.tagRenameAsk(rq.Who(), v.Tag, q.Get("rename_name"))
		}
	}
}

// listReadsWhy: why user, who sees the list l, writes nothing in it, in
// the words a page of its place says (MayWriteTasksAt: WriteRefused, as
// ReadOnlyWhy): its space is archived or ended, they read it alone; ""
// where they write there.
func (sv *Server) listReadsWhy(user asker.Asker, l wiki.ListInfo) string {
	if err := sv.wk.MayWriteTasksAt(user, sv.wk.OwnerPlace(l.Owner)); err != nil {
		return err.Error()
	}
	return ""
}

// listMenuOf: the part of v that a list's view has: the list, what its ⋯
// menu offers the user and its dialogs (q: one back from a refusal or a
// question, with the names it was of alone: what they are refused for or
// ask is said again here, so no words of a request are shown, and a yes is
// to the question shown, wiki.ConfirmValue). A dialog opens on a place or
// a list its select offers, chosen there as the yes names it, so what it
// says is of what its button sends; on any other it says so alone.
func (sv *Server) listMenuOf(rq *wiki.Req, q url.Values, v *tasksPageView, list *wiki.ListInfo) {
	v.List = list
	v.Manage = sv.wk.CanManageList(rq.Who(), *list)
	v.WritesList, v.ReadsAlone = sv.wk.CanWriteList(rq.Who(), *list), sv.listReadsWhy(rq.Who(), *list)
	v.Members = sv.wk.ListMembers(*list)
	sv.listPlaceDialogs(rq, q, v, list)
	sv.listFollowAndPin(rq, v, list)
	sv.listOpenCounts(rq, v, list)
	v.LeftOut = list.LeftOut() && (list.Private() || !sv.wk.MineAssigns(rq.Who()))
	sv.listDeleteChoices(rq, v, list)
	if q.Has("delete_to") {
		sv.listDeleteBack(rq, q, v, list)
	}
}

// listPlaceDialogs: Who sees…, Rename… and Share… of a list's menu, back
// from a refusal or a question as q says.
func (sv *Server) listPlaceDialogs(rq *wiki.Req, q url.Values, v *tasksPageView, list *wiki.ListInfo) {
	v.ForValue = "group:" + list.Group()
	if place, ok := offeredFor(q.Get("for_to"), v.Groups, false); !ok {
		v.ForError = msgPlaceNotOffered
	} else if q.Has("for_to") {
		v.ForValue = place
		_, group := placeField(place)
		v.ForError, v.ForConfirm = listAsk(sv.wk.CheckListPlace(rq.Who(), list.Ref, group), placeName(group))
	}
	v.ListRenameName = tasklogic.FirstNonEmpty(q.Get("rename_name"), list.Name)
	if q.Has("rename_name") {
		v.ListRenameError, _ = listAsk(sv.wk.CheckListRename(rq.Who(), list.Ref, q.Get("rename_name")), "")
	}
	if place, ok := offeredFor(q.Get("share_for"), v.Groups, false); !ok {
		v.ShareError = msgPlaceNotOffered
	} else if q.Has("share_for") {
		v.ShareFor = place
		_, group := placeField(place)
		v.ShareError, v.ShareConfirm = listAsk(sv.wk.CheckShareList(rq.Who(), list.Ref, group), placeName(group))
	}
}

// listFollowAndPin: whether the user follows the list (in a team, of a
// list not private) and where it is pinned.
func (sv *Server) listFollowAndPin(rq *wiki.Req, v *tasksPageView, list *wiki.ListInfo) {
	if !list.Private() && sv.team(sv.wk.Settings(), rq.Who().Name) {
		v.Follow = -1
		if sv.wk.WatchesOf(rq.Who().Name).Lists[wiki.ListFollowKey(list.Owner, list.Name)] != "" {
			v.Follow = 1
		}
	}
	for i, p := range rq.PinnedLists(sv.wk.Content) {
		if p.Ref == list.Ref {
			v.Pin = map[bool]string{true: "first", false: "1"}[i == 0]
		}
	}
}

// listOpenCounts: how many open tasks the list has: Delete… offers to close
// them; and of a shared list's, in a team, how many no one has: its backlog.
func (sv *Server) listOpenCounts(rq *wiki.Req, v *tasksPageView, list *wiki.ListInfo) {
	assigns := !list.Private() && sv.team(sv.wk.Settings(), rq.Who().Name)
	for _, t := range rq.OpenTasks(sv.wk.Content) {
		if t.List == list.Name && t.Owner == list.Owner {
			v.OpenInList++
			if assigns && (t.Assignee == "" || sv.wk.AssigneeGone(t)) {
				v.Unassigned++
			}
		}
	}
}

// listDeleteChoices: where the list's tasks can go when it is deleted.
func (sv *Server) listDeleteChoices(rq *wiki.Req, v *tasksPageView, list *wiki.ListInfo) {
	// Where a deleted list's tasks go when no list is named: a private
	// list's to the Inbox, a shared one's to the #general of its own
	// place, where that can be (GeneralFor): none when it is that list.
	var general wiki.ListInfo
	if !list.Private() {
		general, v.DeleteToGeneral = sv.wk.GeneralFor(list.Owner)
		v.DeleteToGeneral = v.DeleteToGeneral && general.Ref != list.Ref
		v.DeleteGeneral = general.Ref
	}
	// Where its tasks can go when it is deleted: the other lists the user
	// writes, a private list's own kind first, then those of its own place.
	for _, ref := range tasksyntax.SortedKeys(rq.TaskLists(sv.wk.Content)) {
		if o := rq.TaskLists(sv.wk.Content)[ref]; o.Ref != list.Ref && (list.Private() || !o.Private()) && sv.wk.CanWriteList(rq.Who(), o) &&
			!(v.DeleteToGeneral && o.Ref == general.Ref) {
			v.MoveTo = append(v.MoveTo, o)
		}
	}
	slices.SortStableFunc(v.MoveTo, func(a, b wiki.ListInfo) int {
		return cmp.Or(cmp.Compare(btoi(a.Private() != list.Private()), btoi(b.Private() != list.Private())),
			cmp.Compare(btoi(a.Owner != list.Owner), btoi(b.Owner != list.Owner)))
	})
}

// listDeleteBack: Delete… back with the list its tasks were to go to, as
// the select names it (its ref; "": the option of no list, which the
// select has as the template says).
func (sv *Server) listDeleteBack(rq *wiki.Req, q url.Values, v *tasksPageView, list *wiki.ListInfo) {
	to, ok := "", list.Private() || !v.Users || v.DeleteToGeneral || len(v.MoveTo) == 0
	if tasksyntax.CleanList(q.Get("delete_to")) != "" {
		l, found := tasksyntax.ResolveList(q.Get("delete_to"), rq.TaskLists(sv.wk.Content))
		to, ok = l.Ref, found && slices.ContainsFunc(v.MoveTo, func(o wiki.ListInfo) bool { return o.Ref == l.Ref })
	}
	if !ok {
		v.DeleteError = msgListNotOffered
	} else {
		v.DeleteTo, v.DeleteClose = to, q.Get("delete_close") != ""
		v.DeleteError, v.DeleteConfirm = listAsk(sv.wk.CheckListDelete(rq.Who(), list.Ref, to, v.DeleteClose), to)
	}
}

// listAsk: what a list dialog back from a refusal or a question says
// again, from err, what its operation's check answers of the names the
// redirect carried: the refusal or the question, and the yes to a question
// the form sends (AskError.Confirm of name, what it is a yes to, and the
// question). A change that changes nothing, a list that isn't there or
// isn't theirs (never sent back to the dialog) say nothing.
func listAsk(err error, name string) (said, confirm string) {
	if a := (*wiki.AskError)(nil); errors.As(err, &a) {
		return a.Text(), a.Confirm(name)
	}
	if pe, ok := refusal.RefusalOf(err); ok && pe.Kind != refusal.RefusedUnchanged && pe.Kind != refusal.RefusedNotFound && pe.Kind != refusal.RefusedReadOnly {
		return pe.Text(), ""
	}
	return "", ""
}

// What a dialog back with a place or a list its select doesn't offer says,
// beside the select as it is unasked: of no place or list in particular,
// so it says nothing of the one the select has chosen.
const (
	msgPlaceNotOffered = "That is none of the places to choose from: choose one of these"
	msgListNotOffered  = "Its tasks can't go there: choose one of these"
)

// offeredFor: the For a dialog (New list…, Who sees…, Make shared…) came
// back with, as its select names it (forValue), and whether the select
// offers it: everyone, one of groups, "private" where private is offered.
// The dialog says its refusal or its question of one it offers alone,
// chosen there, so what it says is of the place its button sends.
func offeredFor(v string, groups []string, private bool) (string, bool) {
	switch place := forValue(v); place {
	case "":
		return place, true
	case "private":
		return place, private
	default:
		return place, slices.Contains(groups, strings.TrimPrefix(place, "group:"))
	}
}

// listPlace: a space New list… offers to make the list in, as its For
// names it (For: "" the main space, "group:<space>", "private") and says it
// (Label).
type listPlace struct {
	For   string `json:"for"`
	Label string `json:"label"`
}

// newListPlaces: the spaces user may make a list in, New list…'s For, each
// asked of its place (MayPutAt: they see its tasks and write there), never
// of the account's role: the main space, the made spaces they are in (by
// their titles), their own. A space they aren't in is never among them.
func (sv *Server) newListPlaces(user asker.Asker) []listPlace {
	var out []listPlace
	if sv.wk.MayPutAt(user, taskmodel.SharedOwner) == nil {
		out = append(out, listPlace{"", sv.wk.MainLabel(user) + ": its members see it"})
	}
	groups := sv.wk.NewListSpaces(user)
	labels := sv.spaceLabels(groups)
	for _, g := range groups {
		out = append(out, listPlace{"group:" + g, labels[g] + ": its members see it"})
	}
	if sv.wk.PrivateFolder(user) != "" && !sv.wk.LacksPrivate(user) && sv.wk.MayPutAt(user, sv.wk.InboxOwner(user)) == nil {
		out = append(out, listPlace{"private", "Only you"})
	}
	return append(out, sv.privateListPlaces(user)...)
}

// privateListPlaces: user's private spaces besides the personal one where
// they may make a list (NewListPrivateSpaces), as New list…'s For names
// them (private:<space>) and says them, as the Private menu does
// ("🔒 Journal: only you").
func (sv *Server) privateListPlaces(user asker.Asker) []listPlace {
	var out []listPlace
	for _, sp := range sv.wk.NewListPrivateSpaces(user) {
		out = append(out, listPlace{privateFor + sp.Value, "🔒 " + sp.Label + ": only you"})
	}
	return out
}

// newListFor: what New list…'s For starts with, of places: the space of the
// view it was opened from (view, a For: the Tasks page of a space's list,
// the page of an embed) where the user may make a list there, else the
// main space, else their own, else the first space offered.
func newListFor(places []listPlace, view string) string {
	for _, want := range []string{view, "", "private"} {
		if newListOffers(places, want) {
			return want
		}
	}
	if len(places) > 0 {
		return places[0].For
	}
	return ""
}

// newListOffers: places offers the For place.
func newListOffers(places []listPlace, place string) bool {
	return slices.ContainsFunc(places, func(p listPlace) bool { return p.For == place })
}

// listFor: the For of the space the list l is in (private:<space> for a
// private space's).
func listFor(l wiki.ListInfo) string {
	if private, space := tasksyntax.NewListPlace(l.Owner); private && space != "" {
		return privateFor + space
	}
	if l.Private() {
		return "private"
	}
	if g := l.Group(); g != "" {
		return "group:" + g
	}
	return ""
}

// homeFor: the For of the space home names as an address does (ListSpace:
// main, private, private/<space> one of the user's private spaces, a
// space's name; "" where there is no page: the main space).
func homeFor(home string) string {
	switch home {
	case "", "main":
		return ""
	case "private":
		return "private"
	}
	if word, space, ok := strings.Cut(home, "/"); ok && word == "private" {
		return privateFor + space
	}
	return "group:" + home
}

// placeName: what Who sees…'s yes names of the place group says: the group
// ("group:dev"), or everyone.
func placeName(group string) string {
	if g := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(group)), "@"); g != "" {
		return "group:" + g
	}
	return "everyone"
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// listBack: where a list's dialog goes back to with its refusal: the
// list's view with the dialog's params (name → value).
func listBack(w http.ResponseWriter, r *http.Request, ref string, params ...string) {
	back := tasksyntax.ListHref(ref)
	for i := 0; i+1 < len(params); i += 2 {
		back += "&" + params[i] + "=" + url.QueryEscape(params[i+1])
	}
	http.Redirect(w, r, back, http.StatusFound)
}

// renameTagRoute: the Rename tag… dialog of /tasks?tag=<tag>. A refusal
// goes back to the dialog with the name alone, and a new name in use there
// with the offer to merge, both said again from it (tagRenameAsk). merge:
// the yes to that offer, of that name (wiki.ConfirmValue).
func (sv *Server) renameTagRoute(w http.ResponseWriter, r *http.Request) {
	tag, name := r.PostFormValue("tag"), strings.TrimSpace(r.PostFormValue("new_name"))
	back := "/tasks?tag=" + url.QueryEscape(strings.TrimLeft(strings.TrimSpace(tag), "#"))
	merge := false
	if yes := r.PostFormValue("merge"); yes != "" {
		_, offer := sv.tagRenameAsk(userOf(r), tag, name)
		merge = offer != "" && yes == offer
	}
	_, err := sv.wk.RenameTagOp(userOf(r), tag, name, merge, "")
	if err != nil {
		pe, ok := refusal.RefusalOf(err)
		switch {
		case !ok:
			serverError(w, r, err)
		case pe.Kind == refusal.RefusedUnchanged:
			http.Redirect(w, r, back, http.StatusFound)
		default:
			http.Redirect(w, r, back+"&rename_name="+url.QueryEscape(name), http.StatusFound)
		}
		return
	}
	http.Redirect(w, r, "/tasks?tag="+url.QueryEscape(strings.TrimLeft(name, "#")), http.StatusFound)
}

// tagRenameAsk: the tag's rename dialog's refusal of the name it came back
// with, said again (renameTagRoute sends the name alone); a name in use
// with the offer to merge, and merge the yes to it the form sends
// (wiki.ConfirmValue of the name and the offer), which renameTagRoute asks
// again before it merges.
func (sv *Server) tagRenameAsk(user wiki.Asker, tag, name string) (refused, merge string) {
	_, err := sv.wk.CheckTagRename(user, tag, name, false)
	pe, ok := refusal.RefusalOf(err)
	switch {
	case !ok || pe.Kind == refusal.RefusedUnchanged:
		return "", ""
	case pe.Kind == refusal.RefusedExists:
		return pe.Text(), wiki.ConfirmValue(name, pe.Text())
	}
	return pe.Text(), ""
}

// listRefused answers a list operation's refusal or question: one the
// dialog can say goes back to the list's view with what it was of (params:
// the dialog's names and values; never the message, which the view says
// again from them, listMenuOf), a list that isn't there is a 404, a
// viewer's a 403; anything else failed.
func listRefused(w http.ResponseWriter, r *http.Request, err error, ref string, params ...string) {
	pe, ok := refusal.RefusalOf(err)
	switch {
	case errors.As(err, new(*wiki.AskError)):
		listBack(w, r, ref, params...)
	case !ok:
		serverError(w, r, err)
	case pe.Kind == refusal.RefusedUnchanged:
		listBack(w, r, ref)
	case pe.Kind == refusal.RefusedNotFound, pe.Kind == refusal.RefusedReadOnly:
		pageFailed(w, r, err)
	default:
		listBack(w, r, ref, params...)
	}
}

// newListRoute: the New list… dialog of /tasks (its ⋯ menu), and Create it
// under an embed of a list that isn't there. The new list is pinned for who
// made it (pin=0: not; no dialog sends that) and opens; a refusal
// that another name would mend goes back to the dialog with the name and
// the place alone, which the page says the refusal again from.
func (sv *Server) newListRoute(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	user := userOf(r)
	place := r.PostFormValue("for")
	if r.PostFormValue("private") != "" {
		place = "private"
	}
	private, group, known := newListPlace(place)
	ref, err := sv.wk.CreateListOp(user, name, private, r.PostFormValue("pin") != "0", group, "")
	if err != nil {
		if pe, ok := refusal.RefusalOf(err); ok && (pe.Kind == refusal.RefusedInvalid || pe.Kind == refusal.RefusedExists) {
			if known {
				place = forValue(place)
			}
			http.Redirect(w, r, "/tasks?newlist_name="+url.QueryEscape(name)+"&newlist_for="+url.QueryEscape(place), http.StatusFound)
			return
		}
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, tasksyntax.ListHref(ref), http.StatusFound)
}

// pinOrderRoute: the pinned lists in a new order (the row's pills, dragged:
// js/listsrow.js): every list field a ref, in the order wanted.
func (sv *Server) pinOrderRoute(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		badRequestPage(w)
		return
	}
	if err := sv.wk.PinOrderOp(userOf(r), r.PostForm["list"]); err != nil {
		pageFailed(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// renameListRoute: a list's Rename… dialog (/tasks?list=<ref>).
func (sv *Server) renameListRoute(w http.ResponseWriter, r *http.Request) {
	ref, name := tasksyntax.CleanList(r.PostFormValue("list")), strings.TrimSpace(r.PostFormValue("new_name"))
	done, err := sv.wk.RenameListOp(userOf(r), ref, name, "")
	if err != nil {
		listRefused(w, r, err, ref, "rename_name", name)
		return
	}
	http.Redirect(w, r, tasksyntax.ListHref(done.Ref), http.StatusFound)
}

// deleteListRoute: a list's Delete… dialog: its tasks go to another list
// (to) or to none; share: a private list's tasks may become shared so;
// close: its open tasks are closed as won't do.
func (sv *Server) deleteListRoute(w http.ResponseWriter, r *http.Request) {
	ref, to := tasksyntax.CleanList(r.PostFormValue("list")), tasksyntax.CleanList(r.PostFormValue("to"))
	wontDo := r.PostFormValue("close") != ""
	// confirm: the yes to the question the dialog put of that list (its
	// tasks to another space: who will see them, who no longer will), its
	// digest with it: a yes to another list is none, and one to a question
	// changed since asks again. With no list named nothing is asked.
	yes := wiki.ConfirmedDigest(r.PostFormValue("confirm"), to)
	_, err := sv.wk.DeleteListOp(userOf(r), ref, to, wontDo, yes, "")
	if err != nil {
		// Back with the list chosen and the boxes alone: the dialog says the
		// refusal or the question again from them (listMenuOf).
		params := []string{"delete_to", to}
		if wontDo {
			params = append(params, "delete_close", "1")
		}
		listRefused(w, r, err, ref, params...)
		return
	}
	if to != "" {
		http.Redirect(w, r, tasksyntax.ListHref(to), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/tasks", http.StatusFound)
}

// placeField: a list's place as a dialog's For says it, as the New page's
// does: "private" (only you), "group:<g>" (a group's members; "@<g>" too),
// anything else everyone.
func placeField(v string) (private bool, group string) {
	switch v = strings.TrimSpace(v); {
	case v == "private":
		return true, ""
	case strings.HasPrefix(v, "group:"):
		return false, strings.TrimPrefix(v, "group:")
	case strings.HasPrefix(v, "@"):
		return false, strings.TrimPrefix(v, "@")
	}
	return false, ""
}

// newListPlace: New list…'s For (placeField's words, "main" for the
// main space as an address names it, and "private:<space>" for a private
// space of the asker's) as CreateListOp takes it, and whether it is one:
// any other, a group: or @ of no space's name among them, names no space
// (wiki.NoSpace), and is refused as a space one isn't in is, never made a
// list of the main space. Whether a private space is the asker's is
// CreateListOp's to say (a name of none is refused, never their own list).
func newListPlace(v string) (private bool, group string, known bool) {
	t := strings.TrimSpace(v)
	switch {
	case t == "" || t == "main":
		return false, "", true
	case t == "private":
		return true, "", true
	case strings.HasPrefix(t, privateFor) && strings.TrimSpace(t[len(privateFor):]) != "":
		return true, strings.TrimSpace(t[len(privateFor):]), true
	case strings.HasPrefix(t, "group:"), strings.HasPrefix(t, "@"):
		// A space's name, never none or everyone (the main space's is
		// "" or main alone).
		if _, group = placeField(t); !tasksyntax.NoSpaceName(group) {
			return false, group, true
		}
	}
	return false, tasksyntax.NoSpace(t), false
}

// privateFor starts New list…'s For of a private space ("private:journal").
const privateFor = "private:"

// forValue: a For as the dialog's select names it ("group:dev"), from a
// link's (?newlist_for=@dev: New list on a group's entry of Groups, or
// group:Dev).
func forValue(v string) string {
	if t := strings.TrimSpace(v); strings.HasPrefix(t, privateFor) {
		return strings.ToLower(t)
	}
	if private, g := placeField(v); private {
		return "private"
	} else if g = strings.ToLower(strings.TrimSpace(g)); g != "" {
		return "group:" + g
	}
	return ""
}

// listForRoute: a shared or group's list's Who sees it… dialog (its
// owners'): for everyone, or for a group of theirs (for: "group:<g>").
func (sv *Server) listForRoute(w http.ResponseWriter, r *http.Request) {
	ref := tasksyntax.CleanList(r.PostFormValue("list"))
	_, group := placeField(r.PostFormValue("for"))
	// confirm: the yes to the question the dialog put of that place (what
	// it would take out of others' sight), its digest with it.
	moved, err := sv.wk.SetListPlaceOp(userOf(r), ref, group, wiki.ConfirmedDigest(r.PostFormValue("confirm"), placeName(group)), "")
	if err != nil {
		// Back with the place alone: the dialog says the refusal or the
		// question again from it (listMenuOf).
		listRefused(w, r, err, ref, "for_to", forValue(r.PostFormValue("for")))
		return
	}
	http.Redirect(w, r, tasksyntax.ListHref(moved), http.StatusFound)
}

// shareListRoute: a private list's Make shared… dialog: for everyone, or for
// a group of theirs (for: "group:<g>").
func (sv *Server) shareListRoute(w http.ResponseWriter, r *http.Request) {
	ref := tasksyntax.CleanList(r.PostFormValue("list"))
	_, group := placeField(r.PostFormValue("for"))
	// confirm: the yes to the question the dialog put of that place (who
	// will see the list, who no longer will), its digest with it.
	name, err := sv.wk.ShareListOp(userOf(r), ref, group, wiki.ConfirmedDigest(r.PostFormValue("confirm"), placeName(group)), "")
	if err != nil {
		listRefused(w, r, err, ref, "share_for", forValue(r.PostFormValue("for")))
		return
	}
	http.Redirect(w, r, tasksyntax.ListHref(name), http.StatusFound)
}

// pinListRoute: a list's Pin and Unpin, in its ⋯ menu: pin is 1, first
// (its pill first) or 0. Back to the list.
// followListRoute: POST /tasks/follow-list: who asks follows the list
// (list), or with follow=0 no longer (FollowListOp); back to the list.
func (sv *Server) followListRoute(w http.ResponseWriter, r *http.Request) {
	ref := tasksyntax.CleanList(r.PostFormValue("list"))
	if _, err := sv.wk.FollowListOp(userOf(r), ref, r.PostFormValue("follow") != "0"); err != nil {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, tasksyntax.ListHref(ref), http.StatusFound)
}

func (sv *Server) pinListRoute(w http.ResponseWriter, r *http.Request) {
	ref := tasksyntax.CleanList(r.PostFormValue("list"))
	if err := sv.wk.PinListOp(userOf(r), ref, r.PostFormValue("pin")); err != nil {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, tasksyntax.ListHref(ref), http.StatusFound)
}

// tasksPageView: /tasks (tasks_page.html). List: the list shown, nil for
// all tasks and My tasks; Missing: the name ?list= gave when no
// list has it; Tag: the one tag ?tag= names; Places: the list switcher's
// pills and More its last one (nil: no switcher);
// Mine: the view is My tasks (MineAssigns: assignment counts in it for
// this user, MineAssigns), LeftOutLists: the lists left out of it; Inbox:
// the view is the Inbox (InboxPrivate: the user's own);
// Unassigned: a shared list's open tasks that no one has (in a team);
// LeftOut: the list is left out of the user's My tasks; DeleteToGeneral: a
// deleted shared list's tasks go to the #general of its place when no list
// is named, DeleteGeneral (its ref: a space's is named with its space);
// LinkSections: a list's Backlinks (with them the page has a page view's
// columns). Menu: the ⋯ menu (Export tasks; with Write, for who may change
// tasks, New list…, a list's pin, Make shared…, a tag's Rename tag…, the
// pills' order; with Manage a list's Rename…, Delete…); Users: the user has a private folder (not a viewer), so New list… has its For. Pin: how the
// user pinned List ("", "1", "first": their first pinned list); Follow: whether they follow it; MoveTo: where its tasks can go
// when it is deleted. The …Name and …Error fields: a dialog back from a
// refusal.
type tasksPageView struct {
	view
	Heading, Missing, Tag           string
	List                            *wiki.ListInfo
	Pin                             string
	Follow                          int // in a team, a shared or group's list: 1 the user follows it, -1 not; 0 no Follow in the menu
	MoveTo                          []wiki.ListInfo
	OpenInList                      int // the list's open tasks (Delete…'s "Close its open tasks")
	RenameName, RenameError         string
	RenameMerge                     string // a name in use: the yes to merging into it the form sends (tagRenameAsk)
	ListRenameName, ListRenameError string
	DeleteError, ShareError         string // a refusal or question said again (listMenuOf)
	DeleteTo                        string // the list Delete… came back with (its tasks to go there)
	DeleteConfirm                   string // and the yes to its question the form sends (wiki.ConfirmValue)
	DeleteClose                     bool   // the box it came back with
	ShareFor                        string // the For Make shared… came back with
	ShareConfirm                    string // and the yes to its question the form sends (wiki.ConfirmValue)
	Menu, Write, Users              bool
	Manage                          bool   // the list is the user's to rename, delete and set (CanManageList)
	WritesList                      bool   // the user writes its tasks (CanWriteList): its unassigned ones are theirs to take
	ReadsAlone                      string // and where not, why (listReadsWhy), said below the heading as a page says it
	// Who sees it… (a shared or group's list's, for its owners): why the
	// dialog came back; Members: a group's list's members by name; Main
	// and Groups: whether the main space and which made spaces a For
	// offers, those the user writes in (SpacesWritten).
	ForError                  string
	ForValue                  string // what its For starts with: the list's place, or the one the dialog came back with
	ForConfirm                string // the yes to its question the form sends (wiki.ConfirmValue): Save again goes on
	Members, Groups           []string
	Main                      bool
	Mine, MineAssigns         bool
	NewListName, NewListError string
	NewListFor                string      // what New list…'s For starts with ("group:dev"): the view's space, or what the dialog came back with
	NewListOpen               bool        // New list… opens with the page: back from a refusal, or a link's ?newlist_for=@dev (New list on a group's entry of Groups)
	NewListPlaces             []listPlace // the spaces New list… offers (newListPlaces)
	Places                    []TaskPlace
	More                      *TasksMore
	Inbox, InboxPrivate       bool
	LeftOutLists              []listLink
	Unassigned                int
	GivenHref                 string
	Given                     int // My tasks: the open tasks the user made that someone else has (tasklogic.GivenToOthers)
	LeftOut, DeleteToGeneral  bool
	DeleteGeneral             string
	LinkSections              []linkSection
	TasksHTML, BreadcrumbHTML template.HTML
}

// HasPins: a pinned list is among the places (the left column's pins).
func (v *tasksPageView) HasPins() bool {
	for _, p := range v.Places {
		if p.Pinned {
			return true
		}
	}
	return false
}

func (sv *Server) apiToggleCheckbox(w http.ResponseWriter, r *http.Request) {
	path := sv.wk.SafePath(r.PathValue("slug"))
	if path == "" || !pagefiles.Exists(path) || sv.refuseWrite(w, r, r.PathValue("slug")) {
		if path == "" || !pagefiles.Exists(path) {
			http.NotFound(w, r)
		}
		return
	}
	idx, ok := formInt(r, "idx")
	if !ok || idx < 0 {
		badRequestPage(w)
		return
	}
	content, err := pagefiles.ReadText(path)
	if err != nil {
		serverError(w, r, err)
		return
	}
	// The item is the one whose line the page view had (key): at idx, or,
	// the page changed since the view loaded, wherever it is now, if it is
	// there once. Checked on every tick: a view that ticked an item found
	// elsewhere still counts its items as it did.
	if key := r.PostFormValue("key"); key != "" {
		keys := render.TaskLineKeys(content, oplog.Logf)
		if idx >= len(keys) || keys[idx] != key {
			idx = -1
			for i, k := range keys {
				if k == key {
					if idx >= 0 {
						idx = -1
						break
					}
					idx = i
				}
			}
		}
		if idx < 0 {
			writeJSON(w, http.StatusConflict, M{"error": "page_changed"})
			return
		}
	}
	toggled := render.ToggleNthCheckbox(content, idx, true, sv.wk.Now(), oplog.Logf)
	if err := sv.wk.WriteDraft(userOf(r), r.PathValue("slug"), path, &content, toggled, false); err != nil {
		pageFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, M{"file_hash": mdtext.ContentHash(toggled)})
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
	page := r.URL.Query().Get("page")
	if sv.wk.SafePath(page) == "" || !sv.wk.CanSee(rq.Who(), page) {
		page = ""
	}
	_, _ = io.WriteString(w, sv.renderMd(rq, string(body), RenderOpts{Page: page}))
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
// keeps its lines: a line's end is a line break.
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
		out[key] = sv.renderNotes(rq, texts, key == "comments")
		if key == "notes" {
			// Where each one's boxes are in its text: the dialog ticks there.
			marks := make([][]int, len(texts))
			for i, text := range texts {
				marks[i] = render.TaskMarkOffsets(text, false, oplog.Logf)
			}
			out["marks"] = marks
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// apiSearch: the search modal's results (?limit=, ?unlinked=1; ?notes=1:
// notes only, for the Notes page's filter).
func (sv *Server) apiSearch(w http.ResponseWriter, r *http.Request) {
	args := r.URL.Query()
	q := strings.TrimSpace(args.Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, []M{})
		return
	}
	quicknote := args.Get("notes") == "1"
	limit, ok := intArg(args.Get("limit"), args.Has("limit"))
	if !ok {
		limit = wiki.SearchLimit
	}
	most := wiki.SearchMaxLimit
	if quicknote {
		most = wiki.NotesFilterLimit
	}
	results := sv.doSearch(sv.newReq(r), q, args.Get("unlinked") == "1", max(1, min(limit, most)), quicknote)
	// The search dialog's indicator (js/search.js) follows it: indexing → on.
	w.Header().Set("X-Zone-Semantic", sv.wk.SemanticStatus())
	writeJSON(w, http.StatusOK, results)
}

// searchPage: /search, up to SearchPageLimit results (the modal's "All
// results").
func (sv *Server) searchPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	unlinked := r.URL.Query().Get("unlinked") == "1"
	var results []M
	if q != "" {
		results = sv.doSearch(rq, q, unlinked, wiki.SearchPageLimit, false)
	}
	sv.page(w, rq, http.StatusOK, "search.html", "Search: "+q, shell{}, &searchView{Q: q, Results: results,
		Unlinked: unlinked, Limit: wiki.SearchPageLimit})
}

// searchView: /search (search.html); Results as /api/search answers them.
type searchView struct {
	view
	Q        string
	Results  []M
	Unlinked bool
	Limit    int
}
