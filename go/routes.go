// The wiki's routes: pages, the editor, notes, the
// tasks page, previews, page lists.
package main

import (
	"cmp"
	"errors"
	"html/template"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/render"
	"zonewiki/internal/taskmodel"
)

func (sv *server) pageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /private", sv.privateRoute) // pagesMu only to make the home (privateRoute)
	sv.groupsRoutes(mux)
	mux.HandleFunc("GET /groups/{group}", sv.groupRoute) // pagesMu only to make the home (groupRoute)
	mux.HandleFunc("GET /notes", sv.notesPage)
	mux.HandleFunc("GET /page/{slug...}", sv.viewPage)
	mux.HandleFunc("GET /api/page-preview/{slug...}", sv.apiPagePreview)
	mux.HandleFunc("POST /api/notes", sv.writesPages(sv.apiNewNote))
	mux.HandleFunc("GET /edit/{slug...}", sv.editPage)
	mux.HandleFunc("POST /edit/{slug...}", sv.writesPages(sv.savePage))
	mux.HandleFunc("POST /api/save/{slug...}", sv.writesPages(sv.apiSave))
	mux.HandleFunc("GET /new", func(w http.ResponseWriter, r *http.Request) {
		// The groups whose folder the page can go into: those the user
		// writes in (a viewer makes no page).
		user := userOf(r)
		groups := slices.DeleteFunc(sv.wk.groupsFor(user), func(g string) bool { return !sv.wk.placeOf(groupHomeSlug(g)).writes(sv.wk, user) })
		// for: where the page starts (for=private, for=group:<name>).
		who := r.URL.Query().Get("for")
		if g, ok := strings.CutPrefix(who, "group:"); who != "private" && !(ok && slices.Contains(groups, g)) {
			who = ""
		}
		sv.page(w, sv.newReq(r), http.StatusOK, "new.html", "New Page", shell{}, &newPageView{Groups: groups, For: who})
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
	mux.HandleFunc("GET /tasks", sv.tasksPage)
	mux.HandleFunc("POST /tasks/rename", sv.writesPages(sv.renameTagRoute))
	mux.HandleFunc("POST /tasks/new-list", sv.writesPages(sv.newListRoute))
	mux.HandleFunc("POST /tasks/rename-list", sv.writesPages(sv.renameListRoute))
	mux.HandleFunc("POST /tasks/delete-list", sv.writesPages(sv.deleteListRoute))
	mux.HandleFunc("POST /tasks/share-list", sv.writesPages(sv.shareListRoute))
	mux.HandleFunc("POST /tasks/list-for", sv.listForRoute)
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
		for _, s := range sv.wk.allSlugs() {
			if !sv.wk.hiddenPage(rq, s) {
				out = append(out, s)
			}
		}
		writeJSON(w, http.StatusOK, out)
	})
}

func badRequestPage(w http.ResponseWriter) { http.Error(w, "Bad Request", http.StatusBadRequest) }

// badPageName: 400 for a slug safePath refuses, with the reason where it
// is a name a person may have typed (nameRefused).
func badPageName(w http.ResponseWriter, slug string) {
	why, _ := nameRefused(slug)
	http.Error(w, cmp.Or(why.String(), "Bad Request"), http.StatusBadRequest)
}

func serverError(w http.ResponseWriter, r *http.Request, err error) {
	logf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}

func htmlOf(s string) template.HTML { return template.HTML(s) }

// quote percent-encodes s for a URL: letters, digits, _.-~ and / stay.
func quote(s string) string { return mdtext.PathURL(s)[1:] }

// apiNewNote: a new note titled by the form's title; answers its slug.
func (sv *server) apiNewNote(w http.ResponseWriter, r *http.Request) {
	slug, err := sv.wk.createQuicknote(userOf(r), r.PostFormValue("title"), nil, "")
	if pe, ok := refusalOf(err); ok {
		http.Error(w, pe.text(), pe.kind.status())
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
func (sv *server) notesPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	sv.page(w, rq, http.StatusOK, "notes.html", "Notes", shell{}, &notesView{Notes: sv.wk.listQuicknote(rq),
		Private: sv.wk.privateFolder(rq.user) != "", Q: r.URL.Query().Get("q"), BreadcrumbHTML: sv.breadcrumb(rq, []crumb{{"Notes", ""}}, "/notes", true, "Notes", "")})
}

// notesView: the notes (notes.html); Private: they are in the user's folder.
type notesView struct {
	view
	Notes          []Quicknote
	Private        bool
	Q              string
	BreadcrumbHTML template.HTML
}

// apiPagePreview: a page for the search modal's preview pane, {title, html}:
// heading ids become data-pid (the page underneath has its own), tasks
// embeds are left out.
func (sv *server) apiPagePreview(w http.ResponseWriter, r *http.Request) {
	rq, slug := sv.newReq(r), r.PathValue("slug")
	path := sv.wk.safePath(slug)
	if path == "" || !exists(path) || sv.wk.hiddenPage(rq, slug) {
		http.NotFound(w, r)
		return
	}
	content, err := readText(path)
	if err != nil {
		serverError(w, r, err)
		return
	}
	masked, stash := mdtext.MaskCode(content)
	masked = tasksRE.ReplaceAllString(masked, "*(tasks)*")
	out := sv.renderMd(rq, mdtext.StripH1(mdtext.UnmaskCode(masked, stash)), RenderOpts{HeadingIDs: render.HeadingPID})
	writeJSON(w, http.StatusOK, M{"title": mdtext.PageTitle(content, slug), "html": out})
}

func (sv *server) viewPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	slug := strings.TrimSuffix(r.PathValue("slug"), ".md")
	path := sv.wk.safePath(slug)
	if path == "" {
		badPageName(w, slug)
		return
	}
	if sv.refusePage(w, r, rq, slug) {
		return
	}
	if !exists(path) {
		sv.pageNotThere(w, r, rq, slug)
		return
	}
	content, err := readText(path)
	if err != nil {
		serverError(w, r, err)
		return
	}
	v := sv.pageViewOf(rq, r.URL, slug, path, content)
	sv.page(w, rq, http.StatusOK, "view.html", v.Title, shell{wide: true}, v)
}

// pageNotThere answers the view of a page with no file: one deleted in
// git history offers to come back; any other opens its editor, which makes
// it.
func (sv *server) pageNotThere(w http.ResponseWriter, r *http.Request, rq *Req, slug string) {
	if parent, date, ok := sv.wk.lastDeletion(slug); ok {
		title := sv.wk.deletedTitle(parent, slug)
		sv.page(w, rq, http.StatusOK, "deleted_page.html", title, shell{}, &deletedPageView{Slug: slug, Sha: parent,
			Date: date, BreadcrumbHTML: sv.buildBreadcrumb(rq, slug, title, "", "")})
		return
	}
	// The page the link was on (wikilinker): its editor offers pages of the
	// name elsewhere, and if it was private or a group's, to make it there.
	var query []string
	if from := r.URL.Query().Get("from"); newFromRE.MatchString(from) {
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
// (lookedAt), unless it is opened from the uncommitted-changes list.
func (sv *server) pageViewOf(rq *Req, u *url.URL, slug, path, content string) *pageView {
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
	fromUncommitted := u.Query().Get("from") == "uncommitted" && sv.wk.cfg.GitEnabled && rq.user.Name != visitor
	var bc, metaRow, article template.HTML
	var menu *pageMenuView
	var start *gettingStartedView
	var toc []render.TOCEntry
	var links []string
	if fromUncommitted {
		bc = sv.buildBreadcrumb(rq, "uncommitted", "Uncommitted Changes", chip, "", crumb{title, ""})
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
		sv.wk.lookedAt(rq, slug)
		start = sv.gettingStarted(rq, slug, content)
		menu = sv.pageMenu(rq, slug, title, q.Get("rename_error"), q.Get("promote_error"), q.Get("append_error"), q.Get("rename_name"), q.Get("rename_ask"))
		changed, commit := sv.lastChanged(slug, path, title)
		if rq.user.Name == visitor {
			commit = nil // a visitor commits nothing
		}
		meta, _ := mdtext.ParseFrontmatter(content)
		metaRow = macro("meta_row", metaRowView{TagsHTML: htmlOf(renderTagsPillsHTML(meta.Tags)), Tldr: meta.Tldr,
			Changed: changed, Commit: commit})
		article = htmlOf(sv.renderMd(rq, mdtext.StripH1(content), RenderOpts{Page: slug, HideTags: true, HideTldr: true,
			EditSlug: slug, SectionKeys: render.SectionKeys(content, headings), SectionTasks: tasks, TOC: &toc, Links: &links}))
	}
	private, group := markedAs(sv.wk.placeOf(slug))
	return &pageView{Title: title, Slug: slug,
		FromUncommitted: fromUncommitted, Private: private, Group: group, GroupTitle: sv.wk.groupTitle(slug), ReadOnly: sv.wk.readOnly(rq.user, slug), TaskKeys: strings.Join(render.TaskLineKeys(content, logf), ","),
		BreadcrumbHTML: bc, DeleteDialogHTML: sv.buildDeleteDialog(slug, title), RailTocHTML: railToc(toc),
		MetaRowHTML: metaRow, ArticleHTML: article, LinkSections: sections, Outlinks: sv.outlinks(rq, slug, path), Files: sv.pageFiles(rq, links), Menu: menu, Start: start}
}

// visibleBacklinks: the pages that link to slug, those the user sees.
func (sv *server) visibleBacklinks(rq *Req, slug string) []PageRef {
	var backlinks []PageRef
	for _, b := range sv.wk.findBacklinksIn(rq.pageFiles(sv.wk), slug) {
		if !sv.wk.hiddenPage(rq, b.Slug) {
			backlinks = append(backlinks, b)
		}
	}
	return backlinks
}

// pageLinkedTasks: the open tasks that link to the page slug (its text
// content, its headings), for Linked tasks and its sections' tasks.
func (sv *server) pageLinkedTasks(rq *Req, slug, content string, headings []render.PageHeading) []TaskLink {
	// Tasks the page shows inline already aren't repeated under Linked tasks.
	inline := sv.wk.pageTaskRefs(rq.user, content)
	// A section a task links to is named as the page's heading says it.
	headingNames := map[string]string{}
	for _, h := range headings {
		if h.StartsSection() {
			headingNames[render.SectionAnchor(h.Text)] = mdtext.PlainHeading(h.Text)
		}
	}
	var tasks []TaskLink
	for _, t := range findTaskBacklinks(rq.openTasks(sv.wk), slug) {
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
	FromUncommitted                                                         bool   // opened from the uncommitted list: Commit instead of Edit
	Private                                                                 bool   // in a private folder (the lock)
	Group, GroupTitle                                                       string // in a group's folder: the group, and what its mark says (who sees the page)
	ReadOnly                                                                bool   // a viewer's view of a shared page: no Edit, ✎ or ticks
	TaskKeys                                                                string // a key per checkbox (render.TaskLineKeys), comma-separated
	BreadcrumbHTML, DeleteDialogHTML, RailTocHTML, MetaRowHTML, ArticleHTML template.HTML
	LinkSections                                                            []linkSection       // Backlinks, Linked tasks, Related (linkSections)
	Outlinks                                                                []pageLink          // the right column's Links to
	Files                                                                   []shownFile         // Files: the uploads the page links to or shows (pageFiles)
	Menu                                                                    *pageMenuView       // the ⋯ menu (pageMenu); nil from the uncommitted list
	Start                                                                   *gettingStartedView // the Getting started panel of an empty home page (gettingStarted); nil elsewhere
}

// deletedPageView: a page deleted in git history, Sha the commit before
// (deleted_page.html).
type deletedPageView struct {
	view
	Slug, Sha, Date string
	BreadcrumbHTML  template.HTML
}

// editView: the editor (edit.html).
type editView struct {
	view
	Slug, PageTitle, Content    string
	OnlyTitle                   bool // nothing but the title yet: the cursor starts after it
	HasSection                  bool // one section (Section, its heading line, its range StartChar–EndChar)
	Section, StartChar, EndChar int
	SectionHeading              string
	FileHash                    string // the file's hash for conflict detection, whole page or section
	CanRename, CanDelete        bool
	Git                         bool
	RenameError, RenameName     string
	RenameAsk                   string   // a rename to other readers, asked first: what it would do (the form then confirms that name)
	PrivateOffer                string   // a new shared page from a private one, or a group's: the slug in that folder to link instead
	OfferGroup                  string   // the group whose folder PrivateOffer is in ("": the user's own)
	OfferOn                     string   // the page whose link led here, when Make it … can point that link at PrivateOffer ("": the note only says how)
	SameName                    []string // a new page opened from a link on LinkOn: the pages of its name elsewhere it may have meant (Did you mean)
	LinkOn                      string   // the page whose link to this missing one SameName's buttons re-point
	LeftDraft                   *leftDraftView
	Paste                       *pasteHintView // after Move to wiki (pasteHint)
	TaskLists                   []string       // the lists there are, for the Task list dialog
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

func (sv *server) editPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	a, ok := sv.readEditAsked(w, r, rq)
	if !ok {
		return
	}
	if !a.isNew {
		sv.wk.keepGivenBase(a.content) // what a later save from this editor is merged from
	}
	// Changes the user left here in conflict: offered on the whole page.
	var left *leftDraftView
	if d, ok := sv.wk.draftLeft(rq.user.Name, a.path); ok && !a.isNew && d.Content == a.content {
		sv.wk.dropDraft(rq.user.Name, a.path) // the page holds it now: nothing to offer
	} else if ok && !a.isNew {
		if a.hasSection {
			http.Redirect(w, r, mdtext.PathURL("edit", a.slug), http.StatusFound)
			return
		}
		left = &leftDraftView{Content: d.Content, At: d.At.Format("2006-01-02 15:04")}
		if d.Base != "" {
			if merged, _, err := sv.wk.mergeText(d.Base, a.content, d.Content, "theirs"); err == nil {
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
func (sv *server) readEditAsked(w http.ResponseWriter, r *http.Request, rq *Req) (*editAsked, bool) {
	a := &editAsked{slug: r.PathValue("slug")}
	if a.path = sv.wk.safePath(a.slug); a.path == "" {
		badPageName(w, a.slug)
		return nil, false
	}
	if sv.refusePage(w, r, rq, a.slug) || sv.refuseWrite(w, r, a.slug) {
		return nil, false // a viewer's editor on a shared page: 403 before anything is typed
	}
	if a.isNew = !exists(a.path); a.isNew {
		a.title = mdtext.SlugDisplayName(a.slug)
		a.content = "# " + a.title + "\n\n"
		// Full: refused before anything is typed, not at its first save.
		if err := sv.wk.checkRoom(int64(len(a.content))); err != nil {
			pageFailed(w, r, err)
			return nil, false
		}
	} else {
		var err error
		if a.content, err = readText(a.path); err != nil {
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
func (sv *server) editViewOf(rq *Req, a *editAsked, left *leftDraftView) *editView {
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
	extra := crumb{"Edit", ""}
	if hasSection {
		extra = crumb{"§ " + strconv.Itoa(section), ""}
	}
	return &editView{Slug: slug,
		PageTitle: a.title, Content: content, OnlyTitle: onlyTitle,
		HasSection: hasSection, Section: section, SectionHeading: heading, StartChar: start, EndChar: end, FileHash: fileHash,
		// A visitor (a public wiki) edits and makes pages, and moves none.
		CanRename: editable && !sv.wk.isProtected(slug) && rq.user.Name != visitor, CanDelete: editable && !sv.wk.isProtected(slug) && rq.user.Name != visitor,
		Git: sv.wk.cfg.GitEnabled, RenameError: q.Get("rename_error"), RenameName: q.Get("rename_name"), RenameAsk: q.Get("rename_ask"), LeftDraft: left,
		PrivateOffer: offer.private, OfferGroup: offer.group, OfferOn: offer.on, SameName: offer.sameName, LinkOn: q.Get("on"), Paste: sv.pasteHint(rq, q.Get("paste"), q.Get("copied") == "1"),
		TaskLists:      slices.Sorted(maps.Keys(rq.taskLists(sv.wk))),
		BreadcrumbHTML: sv.buildBreadcrumb(rq, slug, a.title, "", "", extra),
		TasksHTML:      sv.editorTasksHTML(rq, slug)}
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
func (sv *server) newPageOfferOf(rq *Req, slug string, q url.Values) newPageOffer {
	var o newPageOffer
	// A new page from a link on a private page, or a group's: shared, unless
	// it is made in that folder.
	o.private, o.group = sv.wk.sharedNewOffer(rq.user, slug, q.Get("from"))
	// The page the link is on, when it is one of that folder they may
	// change: one click makes the new page there and points the link at it.
	if on := q.Get("on"); o.private != "" && on == mdtext.ToSlug(on) && newFrom(sv.wk.placeOf(on)) == q.Get("from") &&
		!sv.wk.placeOf(on).shared() && sv.wk.canWrite(rq.user, on) && sv.wk.safePath(on) != "" && exists(sv.wk.safePath(on)) {
		o.on = on
	}
	// A new page from a link on a page they may change: pages of its name
	// elsewhere, one of which the link may have meant (Did you mean).
	if linkOn := q.Get("on"); linkOn != "" && linkOn == mdtext.ToSlug(linkOn) && sv.wk.canWrite(rq.user, linkOn) {
		if p := sv.wk.safePath(linkOn); p != "" {
			if text, err := readText(p); err == nil && pageLinkTargets(text, linkOn)[slug] {
				o.sameName = sv.wk.sameNamePages(rq, slug, maxSameName)
			}
		}
	}
	return o
}

// editorTasksHTML: the editor's hidden task app, for Make task; none for a
// public wiki's visitor, who makes no tasks.
func (sv *server) editorTasksHTML(rq *Req, slug string) template.HTML {
	if rq.user.Name == visitor {
		return ""
	}
	return htmlOf(sv.buildTasksEmbed(rq, TasksParams{}, 0, true, "", ""))
}

// postedContent: the editor's text, the browser's CRLF line ends as LF.
func postedContent(r *http.Request) string {
	return newlines(r.PostFormValue("content"))
}

// readEditorSave reads the editor's post, or answers it (bad slug, error).
func (sv *server) readEditorSave(w http.ResponseWriter, r *http.Request) (*editorSave, bool) {
	s := &editorSave{slug: r.PathValue("slug")}
	if s.path = sv.wk.safePath(s.slug); s.path == "" {
		badPageName(w, s.slug)
		return nil, false
	}
	if sv.refuseWrite(w, r, s.slug) {
		return nil, false
	}
	s.text, s.fileHash = postedContent(r), r.PostFormValue("file_hash")
	start, okS := formInt(r, "start_char")
	end, okE := formInt(r, "end_char")
	s.start, s.end, s.section = start, end, s.fileHash != "" && okS && okE
	current, err := currentText(s.path)
	if err != nil {
		serverError(w, r, err)
		return nil, false
	}
	s.current = current
	return s, true
}

// changedSince: the page changed since the editor loaded it (whole-page edits).
func (s *editorSave) changedSince() bool {
	return s.fileHash != "" && s.current != nil && mdtext.ContentHash(*s.current) != s.fileHash
}

// linkNew: POST /link-new: the new page slug, opened from a link on the
// page on (one of the user's private pages, or a group's), is made in on's
// folder instead of shared: the link on on points there, and the editor
// opens for the page in that folder (linkNewOp).
func (sv *server) linkNew(w http.ResponseWriter, r *http.Request) {
	target, err := sv.wk.linkNewOp(userOf(r), r.PostFormValue("on"), r.PostFormValue("slug"))
	if err != nil && !writtenAnyway(err) {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("edit", target), http.StatusSeeOther)
}

// relink: POST /relink: the editor of the missing page slug, opened from a
// link on the page on, offered target, a page of that name elsewhere (Did
// you mean): the link on on points there (relinkOp), and target is shown.
func (sv *server) relink(w http.ResponseWriter, r *http.Request) {
	target := r.PostFormValue("target")
	if err := sv.wk.relinkOp(sv.newReq(r), r.PostFormValue("on"), r.PostFormValue("slug"), target); err != nil && !writtenAnyway(err) {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", mdtext.ToSlug(target)), http.StatusSeeOther)
}

func (sv *server) savePage(w http.ResponseWriter, r *http.Request) {
	s, ok := sv.readEditorSave(w, r)
	if !ok {
		return
	}
	content := s.text
	conflict := mdtext.PathURL("edit", s.slug) + "?conflict=1"
	var changed bool
	if s.section {
		var spliced string
		if spliced, _, _, _, ok = mdtext.SpliceSection(s.current, s.fileHash, s.start, s.end, content); ok {
			content = spliced
		}
		changed = !ok
	} else {
		changed = s.changedSince()
	}
	if changed {
		// Changed since the editor loaded it: merged, if it merges cleanly.
		m, ok := sv.wk.mergeSave(s, userOf(r))
		if !ok || !m.clean {
			http.Redirect(w, r, conflict, http.StatusFound)
			return
		}
		content = m.content
	}
	if err := sv.wk.writeDraft(userOf(r), s.slug, s.path, s.current, content, true); err != nil {
		pageFailed(w, r, err)
		return
	}
	sv.wk.keepBase(content)
	sv.wk.dropDraft(userOf(r).Name, s.path)
	http.Redirect(w, r, mdtext.PathURL("page", s.slug), http.StatusFound)
}

// apiSave: the editor's auto-save (no commit): a whole page, a section
// (guarded by the file's hash), or force_section (spliced where the section
// with section_heading is now, refused if that can't be told). A
// save onto a file that changed since is merged when the editor takes a
// merged answer (merge=1: it puts the merged text into its textarea) and
// the lines don't clash; else 409.
func (sv *server) apiSave(w http.ResponseWriter, r *http.Request) {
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
	write := sv.wk.writeDraft
	if isForce || r.PostFormValue("overwrite") == "1" {
		// Keep mine: whatever the page holds, but never what was never in git.
		write = func(user asker, slug, path string, current *string, text string, _ bool) error {
			return sv.wk.keepMineOp(user, slug, path, current, text)
		}
	}
	if err := write(userOf(r), s.slug, s.path, s.current, t.content, false); err != nil {
		pageFailed(w, r, err)
		return
	}
	sv.wk.dropDraft(userOf(r).Name, s.path)
	sv.wk.keepBase(t.content)
	writeJSON(w, http.StatusOK, t.answer(s, isForce))
}

// savedText: what an auto-save writes: the page's whole text, its hash
// and, for a section, the section's range in it; merged when the save was
// merged with a change made since (saveConflict).
type savedText struct {
	content, hash string
	start, end    int
	merged        *mergeOutcome
}

// checkSave: what the auto-save s writes, after its checks: force (>= 1:
// isForce) into the section found by its heading, a section guarded by
// the file's hash, or the whole page; a change made since merged when it
// can be. ok false when it was answered (the file or section gone, a
// conflict).
func (sv *server) checkSave(w http.ResponseWriter, r *http.Request, s *editorSave, force int, isForce bool) (*savedText, bool) {
	t := &savedText{}
	switch {
	case isForce:
		// Into the file as it is now, without the hash guard: the section
		// the editor was on, found by its heading, or nothing is written.
		if s.current == nil {
			http.NotFound(w, r)
			return nil, false
		}
		_, start, end, ok := render.FindSection(*s.current, force, render.HeadingKey(r.PostFormValue("section_heading")))
		if !ok {
			writeJSON(w, http.StatusConflict, M{"error": "section_gone", "file_hash": sv.wk.keepGivenBase(*s.current)})
			return nil, false
		}
		t.content, t.hash, t.start, t.end, _ = mdtext.SpliceSection(s.current, mdtext.ContentHash(*s.current), start, end, s.text)
	case s.section:
		var ok bool
		if t.content, t.hash, t.start, t.end, ok = mdtext.SpliceSection(s.current, s.fileHash, s.start, s.end, s.text); !ok && sv.saveConflict(w, r, s, t) {
			return nil, false
		}
	default:
		// The whole page: a hash checks for a conflict.
		t.content = s.text
		if s.changedSince() && sv.saveConflict(w, r, s, t) {
			return nil, false
		}
	}
	return t, true
}

// saveConflict: the file changed since the editor loaded it. Merged into
// t if it can be and the editor takes a merged answer (false), else a 409
// (true).
func (sv *server) saveConflict(w http.ResponseWriter, r *http.Request, s *editorSave, t *savedText) bool {
	m, ok := sv.wk.mergeSave(s, userOf(r))
	if ok && m.clean && r.PostFormValue("merge") == "1" {
		t.merged, t.content = &m, m.content
		t.hash, t.start, t.end = mdtext.ContentHash(t.content), m.start, m.end
		return false
	}
	answer := M{"error": "file_changed"}
	if s.current != nil {
		answer["file_hash"] = sv.wk.keepGivenBase(*s.current) // Merge by hand saves from it
	}
	if ok {
		answer["by"] = m.by
		if !m.clean && !s.section {
			// The lines that clash, with git's markers, for Merge by hand.
			answer["conflict"] = m.content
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
func (t *savedText) answer(s *editorSave, isForce bool) M {
	switch {
	case t.merged != nil:
		// The merged text, for the editor's textarea: the section's, as /edit
		// gives it; and the save's own, which an editor typed on meanwhile
		// saves from next.
		text := t.content
		answer := M{"file_hash": t.hash, "merged": true, "by": t.merged.by, "sent_hash": t.merged.sentHash}
		if s.section {
			text = strings.TrimRight(mdtext.RuneSlice(t.content, t.start, t.end), "\n")
			answer["start_char"], answer["end_char"] = t.start, t.end
			answer["sent_start"], answer["sent_end"] = t.merged.sentStart, t.merged.sentEnd
		}
		answer["content"] = text
		return answer
	case s.section || isForce:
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
func (sv *server) setAside(w http.ResponseWriter, r *http.Request, s *editorSave, section int) {
	if s.current == nil {
		http.NotFound(w, r)
		return
	}
	theirs, mine := *s.current, s.text
	if section >= 1 {
		// Only for the page's history, so a section that can't be told loses
		// nothing: the text is added at the end there.
		mine, _ = render.SpliceIntoPage(theirs, section, r.PostFormValue("section_heading"), s.text)
	}
	if !sv.wk.cfg.GitEnabled || mine == theirs {
		writeJSON(w, http.StatusOK, M{"set_aside": false})
		return
	}
	if err := sv.wk.setAsideOp(userOf(r), s.slug, mine, theirs); err != nil {
		pageFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, M{"set_aside": true})
}

// keepLeftDraft: the editor's save on leaving the page (leaving=1) was
// refused: its text, as a whole page, is kept for its user (leaveDraft).
// A section goes into the text it came from, or, that not kept, into the
// page as it is now at its index (section_idx).
func (sv *server) keepLeftDraft(r *http.Request, s *editorSave) {
	base, _ := sv.wk.baseText(s.fileHash)
	whole := s.text
	if s.section {
		var ok bool
		switch idx, hasIdx := formInt(r, "section_idx"); {
		case base != "":
			whole, _, _, _, ok = mdtext.SpliceSection(&base, s.fileHash, s.start, s.end, s.text)
		case hasIdx && s.current != nil:
			// A section that can't be told: at the end, for the banner's choices.
			whole, _ = render.SpliceIntoPage(*s.current, idx, r.PostFormValue("section_heading"), s.text)
			ok = true
		}
		if !ok {
			return
		}
	}
	sv.wk.leaveDraft(userOf(r).Name, s.path, whole, base)
}

// newPageView: /new (new.html): the groups the user is in, whose folders a
// new page can be made in.
type newPageView struct {
	view
	Groups []string
	For    string // what For starts at: "", "private", "group:<name>"
}

// createPage: /new, the form for a new page's name (pages are made from
// links to them; this is its form without JavaScript); private=1 (or
// for=private) puts the page in the user's private folder, for=group:<name>
// in the folder of a group they are in.
func (sv *server) createPage(w http.ResponseWriter, r *http.Request) {
	raw := r.PostFormValue("slug")
	slug := mdtext.ToSlug(raw)
	who := r.PostFormValue("for")
	if own := sv.wk.privateFolder(userOf(r)); own != "" && slug != "" && (r.PostFormValue("private") == "1" || who == "private") &&
		!strings.HasPrefix(slug, own+"/") {
		slug = own + "/" + slug
	}
	if _, folder, ok := sv.wk.groupOffered(userOf(r), who); ok && slug != "" && !strings.HasPrefix(slug, folder+"/") {
		slug = folder + "/" + slug
	}
	if slug == "" {
		badRequestPage(w)
		return
	}
	// A page by that name is there already: it opens in the editor.
	if err := sv.wk.createPageOp(userOf(r), slug, "# "+mdtext.TitleWords(strings.TrimSpace(raw))+"\n\n", ""); err != nil {
		if pe, ok := refusalOf(err); !ok || pe.kind != refusedExists {
			pageFailed(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("edit", slug), http.StatusFound)
}

func (sv *server) renamePage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	// Back to where the rename was asked for: the editor, or the page view's
	// ⋯ menu (which reopens its dialog with the error).
	back := mdtext.PathURL("edit", slug)
	if r.PostFormValue("from") == "page" {
		back = mdtext.PathURL("page", slug)
	}
	// mdtext.ToSlug keeps underscores, so note timestamps survive a rename.
	newSlug := mdtext.ToSlug(strings.TrimSpace(r.PostFormValue("new_name")))
	if newSlug == "" {
		newSlug = slug
	}
	// confirmed: a move to other readers was asked about and answered: the
	// name the question was about (the rename dialog, asked again below), or
	// "share" from Share… and Make shared…, which say who will see the page
	// (to more people only).
	confirmed := r.PostFormValue("confirmed")
	asked := moveSure{wider: confirmed == newSlug || confirmed == "share", narrower: confirmed == newSlug}
	_, _, err := sv.wk.renamePageOp(userOf(r), slug, newSlug, "", asked)
	if ask := (*askError)(nil); errors.As(err, &ask) {
		http.Redirect(w, r, back+"?rename_name="+quote(newSlug)+"&rename_ask="+url.QueryEscape(ask.text()), http.StatusFound)
		return
	}
	if _, err = partly(err); err != nil {
		switch pe, ok := refusalOf(err); {
		case !ok || pe.kind == refusedNotFound || pe.kind == refusedProtected || pe.kind == refusedReadOnly:
			pageFailed(w, r, err)
		case pe.kind == refusedUnchanged:
			http.Redirect(w, r, back, http.StatusFound)
		default:
			http.Redirect(w, r, back+"?rename_name="+quote(newSlug)+"&rename_error="+url.QueryEscape(pe.text()), http.StatusFound)
		}
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", newSlug), http.StatusFound)
}

// quicknoteArg: the note a Move to wiki or Append route acts on
// (400 for another page, 404 for none).
func (sv *server) quicknoteArg(w http.ResponseWriter, r *http.Request) (string, bool) {
	slug := r.PathValue("slug")
	if _, err := sv.wk.notePath(userOf(r), slug); err != nil {
		pageFailed(w, r, err)
		return "", false
	}
	return slug, true
}

// quicknoteFailed answers a failed move or append: a refusal goes back to
// the page's dialog (back, the message appended), anything else is a 500.
func quicknoteFailed(w http.ResponseWriter, r *http.Request, back string, err error) {
	if pe, ok := refusalOf(err); ok {
		http.Redirect(w, r, back+quote(pe.text()), http.StatusFound)
		return
	}
	serverError(w, r, err)
}

// promotePage moves a note into the wiki (the Move to wiki dialog),
// links to it following, with its own commit message.
func (sv *server) promotePage(w http.ResponseWriter, r *http.Request) {
	slug, ok := sv.quicknoteArg(w, r)
	if !ok {
		return
	}
	back := mdtext.PathURL("page", slug) + "?promote_error="
	rawLink := strings.TrimSpace(r.PostFormValue("link_from"))
	linkSlug, linkPath := "", ""
	if rawLink != "" {
		linkSlug = sv.wk.pageFromInput(rawLink)
		if linkSlug != "" && sv.wk.canWrite(userOf(r), linkSlug) {
			linkPath = sv.wk.safePath(linkSlug)
		}
		if linkPath == "" || !exists(linkPath) || linkSlug == slug {
			http.Redirect(w, r, back+quote("There is no page “"+rawLink+"” to link from"), http.StatusFound)
			return
		}
	}
	newSlug, _, err := sv.wk.moveQuicknote(userOf(r), slug, r.PostFormValue("folder"), r.PostFormValue("name"), r.PostFormValue("keep_date") != "", "")
	_, err = partly(err)
	if err != nil {
		quicknoteFailed(w, r, back, err)
		return
	}
	// The page to link it from opens in the editor, the link to paste where
	// it belongs (js/pagemenu.js copied it on Move); a page linking to the
	// note already links here now: nothing to paste.
	if linkPath != "" {
		text, _ := readText(linkPath)
		if !pageLinkTargets(text, linkSlug)[newSlug] {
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

// appendPage appends a note to a page as a section and deletes the
// note; links to the note point at that section, all in one commit.
func (sv *server) appendPage(w http.ResponseWriter, r *http.Request) {
	slug, ok := sv.quicknoteArg(w, r)
	if !ok {
		return
	}
	back := mdtext.PathURL("page", slug) + "?append_error="
	raw := strings.TrimSpace(r.PostFormValue("page"))
	target := sv.wk.pageFromInput(raw)
	// The error names the page as typed.
	targetPath := ""
	if target != "" && sv.wk.canWrite(userOf(r), target) {
		targetPath = sv.wk.safePath(target)
	}
	if target != "" && sv.wk.readOnly(userOf(r), target) {
		http.Redirect(w, r, back+quote(sv.wk.readOnlyWhy(userOf(r), target).String()), http.StatusFound)
		return
	}
	if raw != "" && (targetPath == "" || !exists(targetPath)) {
		http.Redirect(w, r, back+quote("There is no page “"+raw+"”"), http.StatusFound)
		return
	}
	anchor, _, _, err := sv.wk.appendQuicknote(userOf(r), slug, target, r.PostFormValue("heading"), "")
	if _, err = partly(err); err != nil {
		quicknoteFailed(w, r, back, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", target)+"#"+anchor, http.StatusFound)
}

func (sv *server) deletePage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if _, err := sv.wk.deletePageOp(userOf(r), slug, ""); err != nil {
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
func (sv *server) apiPagesList(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	counts := sv.wk.allBacklinkCounts(rq)
	pages := []M{}
	for _, p := range rq.pageFiles(sv.wk) {
		if sv.wk.hiddenPage(rq, p.Slug) {
			continue
		}
		title, _ := sv.wk.pageMeta(p.Path, p.Slug)
		st, err := os.Stat(p.Path)
		if err != nil {
			continue
		}
		// Not hidden above: a private page is the user's own, a group's page one of the user's groups'.
		private, group := markedAs(sv.wk.placeOf(p.Slug))
		pages = append(pages, M{"slug": p.Slug, "title": title, "links": counts[p.Slug], "private": private,
			"group": group,
			"note":  sv.wk.isQuicknote(p.Slug), // the search modal's Notes filter
			"mtime": st.ModTime().Unix(), "created": sv.wk.fmtDate(changeTime(st)), "edited": sv.wk.fmtDate(st.ModTime())})
	}
	sort.SliceStable(pages, func(i, j int) bool {
		return strings.ToLower(pages[i]["title"].(string)) < strings.ToLower(pages[j]["title"].(string))
	})
	if rq.user.Name == visitor {
		// A public wiki's visitor: the pages, not the views that need an account.
		writeJSON(w, http.StatusOK, pages)
		return
	}
	out := []M{}
	if sv.wk.cfg.GitEnabled {
		out = append(out,
			M{"slug": "/changes", "title": "Changes", "href": "/changes", "links": 0, "mtime": 0, "builtin": true, "special": true},
			M{"slug": "_deleted", "title": "Deleted Pages", "links": 0, "mtime": 0, "builtin": true, "special": true})
	}
	out = append(out, pages...)
	out = append(out,
		M{"slug": "/tasks", "title": "Tasks", "href": "/tasks", "links": 0, "mtime": 0, "builtin": true},
		M{"slug": "/notes", "title": "Notes", "href": "/notes", "links": 0, "mtime": 0, "builtin": true},
		M{"slug": "/help", "title": "Help", "href": "/help", "links": 0, "mtime": 0, "builtin": true})
	if !sv.wk.changesNothing(rq.user) {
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
func (sv *server) tasksPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	q := r.URL.Query()
	var c tasksCase
	switch ref := cleanList(q.Get("list")); {
	case ref != "":
		c = sv.listTasksCase(rq, ref)
	case q.Get("mine") != "":
		// ?mine=1: My tasks, one task app; with no list in the wiki that is
		// every task, at /tasks.
		if len(rq.taskLists(sv.wk)) == 0 {
			http.Redirect(w, r, "/tasks", http.StatusFound)
			return
		}
		c = sv.mineTasksCase(rq)
	case q.Get("updates") != "":
		// ?updates=1: where Updates was, a view of the tasks until it became
		// a page of its own (updates.go), which sends who has none on.
		http.Redirect(w, r, updatesHref, http.StatusFound)
		return
	default:
		c = sv.allTasksCase()
	}
	if c.place != "" {
		rq.tasksPlace = c.place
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
	params         TasksParams
	title, heading string
	list           *ListInfo
	missing        string // the name ?list= gave when no list has it
	mine, inbox    bool
	sections       []linkSection
	chip           template.HTML
	crumbs         []crumb
	key, place     string
}

// allTasksCase: /tasks, every task.
func (sv *server) allTasksCase() tasksCase {
	return tasksCase{params: sv.allTasksParams(), title: "Tasks", heading: "All tasks",
		crumbs: []crumb{{"Tasks", ""}}, key: "/tasks", place: "all"}
}

// mineTasksCase: ?mine=1, My tasks.
func (sv *server) mineTasksCase(rq *Req) tasksCase {
	return tasksCase{params: sv.wk.mineParams(rq.who()), title: "My tasks", heading: "My tasks", mine: true,
		crumbs: []crumb{{"Tasks", "/tasks"}, {"My tasks", ""}}, key: mineHref, place: "mine"}
}

// listTasksCase: ?list=<ref>: the list of that ref, the Inbox (?list=inbox,
// the tasks in no list), or, when there is neither, the name it gave.
func (sv *server) listTasksCase(rq *Req, ref string) tasksCase {
	c := tasksCase{key: "/tasks?list=" + ref}
	name := ref
	if l, ok := resolveList(ref, rq.taskLists(sv.wk)); ok {
		c.list, c.params, name, c.place = &l, l.Params, l.Name, "list:"+l.Ref // the name as the list has it
		// Backlinks: the pages that embed the list, as a page's are.
		if pages := rq.listPages(sv.wk, l.Ref); len(pages) > 0 {
			c.sections = []linkSection{{ID: "backlinks", Heading: "Backlinks", Links: pageLinks(pages)}}
			c.chip = macro("backlinks_chip", pageLinks(pages))
		}
		c.title, c.heading = "List: "+name, "List: "+name
	} else if isInbox(ref, rq.taskLists(sv.wk)) && rq.hasInbox(sv.wk) {
		c.params, name, c.place, c.title, c.heading = sv.inboxParams(), "Inbox", inboxRef, "Inbox", "Inbox"
		c.inbox = true
	} else {
		c.missing, c.title, c.heading = ref, "List: "+name, "List: "+name
	}
	c.crumbs = []crumb{{"Tasks", "/tasks"}, {name, ""}}
	return c
}

// tasksPageViewOf: the data of /tasks for the view c: its tasks, the list
// switcher, the ⋯ menu and its dialogs (q: a dialog back from a refusal).
func (sv *server) tasksPageViewOf(rq *Req, q url.Values, c tasksCase) *tasksPageView {
	var tasksHTML string
	if c.missing != "" {
		tasksHTML = sv.noListHTML(rq, c.missing, 0)
	} else {
		tasksHTML = sv.buildTasksEmbed(rq, c.params, 0, false, "", sv.tasksInitial(rq, paramsScope(c.params)))
	}
	// The list switcher: the pills, this view's the current one; a view
	// that has no pill is under More, which then names it.
	more := rq.taskMore(sv.wk, c.place)
	var places []TaskPlace
	if more != nil {
		places = rq.taskPlaces(sv)
		for i := range places {
			places[i].Current = places[i].Key == c.place
		}
	}
	v := &tasksPageView{Heading: c.heading, Missing: c.missing,
		Menu: !rq.sharing && (c.missing == "" || sv.wk.mayWriteTasks(rq.who()) == nil), Write: sv.wk.mayWriteTasks(rq.who()) == nil, Users: sv.wk.privateFolder(rq.user) != "",
		Mine: c.mine, MineAssigns: c.mine && sv.wk.mineAssigns(rq.who()), Inbox: c.inbox, InboxPrivate: c.inbox && !sv.wk.inboxOwner(rq.who()).Shared(),
		Groups: sv.wk.groupsFor(rq.who()), NewListName: q.Get("newlist_name"), NewListError: q.Get("newlist_error"), NewListFor: forValue(q.Get("newlist_for")),
		Places: places, More: more, TasksHTML: htmlOf(tasksHTML), LinkSections: c.sections,
		BreadcrumbHTML: sv.breadcrumb(rq, c.crumbs, c.key, true, c.title, c.chip)}
	if c.mine {
		v.LeftOutLists = rq.leftOutLinks(sv.wk)
		if v.MineAssigns {
			v.Given, v.GivenHref = givenToOthers(rq.who(), rq.openTasks(sv.wk)), givenHref
		}
	}
	if c.list != nil {
		sv.listMenuOf(rq, q, v, c.list)
	} else if tags := taskmodel.CleanTags([]string{q.Get("tag")}); c.place == "all" && len(tags) == 1 && !strings.ContainsAny(tags[0], ",|") {
		// ?tag=<one tag>: its Rename… is in the menu.
		v.Tag = tags[0]
		v.RenameName, v.RenameError, v.RenameMerge = firstNonEmpty(q.Get("rename_name"), v.Tag), q.Get("rename_error"), q.Get("rename_merge") != ""
	}
	return v
}

// listMenuOf: the part of v that a list's view has: the list, what its ⋯
// menu offers the user and its dialogs (q: one back from a refusal).
func (sv *server) listMenuOf(rq *Req, q url.Values, v *tasksPageView, list *ListInfo) {
	v.List = list
	v.Manage = sv.wk.canManageList(rq.who(), *list)
	v.ForError, v.Members = q.Get("for_error"), sv.wk.listMembers(*list)
	v.ForConfirm = q.Get("for_confirm") != "" && v.ForError != ""
	v.ListRenameName, v.ListRenameError = firstNonEmpty(q.Get("rename_name"), list.Name), q.Get("rename_error")
	v.DeleteError, v.ShareError = q.Get("delete_error"), q.Get("share_error")
	if v.DeleteError != "" {
		v.DeleteTo = q.Get("delete_to") // the list the dialog asks about: Delete again goes on
	}
	if sv.wk.settings().Users != nil && !list.Private() && rq.who().Name != "" && rq.who().Name != visitor {
		v.Follow = -1
		if sv.wk.watchesOf(rq.who().Name).Lists[listFollowKey(list.Owner, list.Name)] != "" {
			v.Follow = 1
		}
	}
	for i, p := range rq.pinnedLists(sv.wk) {
		if p.Ref == list.Ref {
			v.Pin = map[bool]string{true: "first", false: "1"}[i == 0]
		}
	}
	// How many open tasks it has: Delete… offers to close them; and of a
	// shared list's, with users, how many no one has: its backlog.
	assigns := sv.wk.settings().Users != nil && !list.Private()
	for _, t := range rq.openTasks(sv.wk) {
		if t.List == list.Name && t.Owner == list.Owner {
			v.OpenInList++
			if assigns && (t.Assignee == "" || sv.wk.assigneeGone(t)) {
				v.Unassigned++
			}
		}
	}
	v.LeftOut = list.LeftOut() && (list.Private() || !sv.wk.mineAssigns(rq.who()))
	// Where a deleted list's tasks go when no list is named: a private
	// list's to the Inbox, a shared one's with users to #general.
	v.DeleteToGeneral = sv.wk.settings().Users != nil && !list.Private() && list.Name != generalListName
	// Where its tasks can go when it is deleted: the other lists, a
	// private list's own kind first.
	for _, ref := range sortedKeys(rq.taskLists(sv.wk)) {
		if o := rq.taskLists(sv.wk)[ref]; o.Ref != list.Ref && (list.Private() || !o.Private()) &&
			!(v.DeleteToGeneral && !o.Private() && o.Name == generalListName) {
			v.MoveTo = append(v.MoveTo, o)
		}
	}
	slices.SortStableFunc(v.MoveTo, func(a, b ListInfo) int {
		return cmp.Compare(btoi(a.Private() != list.Private()), btoi(b.Private() != list.Private()))
	})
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
	back := listHref(ref)
	for i := 0; i+1 < len(params); i += 2 {
		back += "&" + params[i] + "=" + url.QueryEscape(params[i+1])
	}
	http.Redirect(w, r, back, http.StatusFound)
}

// renameTagRoute: the Rename tag… dialog of /tasks?tag=<tag>. A refusal
// goes back to the dialog with the message; a new name in use, there with
// the offer to merge.
func (sv *server) renameTagRoute(w http.ResponseWriter, r *http.Request) {
	tag, name := r.PostFormValue("tag"), strings.TrimSpace(r.PostFormValue("new_name"))
	back := "/tasks?tag=" + url.QueryEscape(strings.TrimLeft(strings.TrimSpace(tag), "#"))
	_, err := sv.wk.renameTagOp(userOf(r), tag, name, r.PostFormValue("merge") != "", "")
	if err != nil {
		pe, ok := refusalOf(err)
		switch {
		case !ok:
			serverError(w, r, err)
		case pe.kind == refusedUnchanged:
			http.Redirect(w, r, back, http.StatusFound)
		default:
			back += "&rename_name=" + url.QueryEscape(name) + "&rename_error=" + url.QueryEscape(pe.text())
			if pe.kind == refusedExists {
				back += "&rename_merge=1"
			}
			http.Redirect(w, r, back, http.StatusFound)
		}
		return
	}
	http.Redirect(w, r, "/tasks?tag="+url.QueryEscape(strings.TrimLeft(name, "#")), http.StatusFound)
}

// listRefused answers a list operation's refusal: one the dialog can say
// goes back to the list's view with it (param: the dialog's error), a list
// that isn't there is a 404, a viewer's a 403; anything else failed.
func listRefused(w http.ResponseWriter, r *http.Request, err error, ref, param string, more ...string) {
	pe, ok := refusalOf(err)
	switch {
	case !ok:
		serverError(w, r, err)
	case pe.kind == refusedUnchanged:
		listBack(w, r, ref)
	case pe.kind == refusedNotFound, pe.kind == refusedReadOnly:
		pageFailed(w, r, err)
	default:
		listBack(w, r, ref, append([]string{param, pe.text()}, more...)...)
	}
}

// newListRoute: the New list… dialog of /tasks (its ⋯ menu), and Create it
// under an embed of a list that isn't there. The new list is pinned for who
// made it (pin=0: not; no dialog sends that) and opens; a refusal
// that another name would mend goes back to the dialog with the message.
func (sv *server) newListRoute(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	user := userOf(r)
	private, group := placeField(r.PostFormValue("for"))
	ref, err := sv.wk.createListOp(user, name, private || r.PostFormValue("private") != "", r.PostFormValue("pin") != "0", group, "")
	if err != nil {
		if pe, ok := refusalOf(err); ok && (pe.kind == refusedInvalid || pe.kind == refusedExists) {
			http.Redirect(w, r, "/tasks?newlist_name="+url.QueryEscape(name)+"&newlist_error="+url.QueryEscape(pe.text()), http.StatusFound)
			return
		}
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, listHref(ref), http.StatusFound)
}

// pinOrderRoute: the pinned lists in a new order (the row's pills, dragged:
// js/listsrow.js): every list field a ref, in the order wanted.
func (sv *server) pinOrderRoute(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		badRequestPage(w)
		return
	}
	if err := sv.wk.pinOrderOp(userOf(r), r.PostForm["list"]); err != nil {
		pageFailed(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// renameListRoute: a list's Rename… dialog (/tasks?list=<ref>).
func (sv *server) renameListRoute(w http.ResponseWriter, r *http.Request) {
	ref, name := cleanList(r.PostFormValue("list")), strings.TrimSpace(r.PostFormValue("new_name"))
	done, err := sv.wk.renameListOp(userOf(r), ref, name, "")
	if err != nil {
		listRefused(w, r, err, ref, "rename_error", "rename_name", name)
		return
	}
	http.Redirect(w, r, listHref(done.Ref), http.StatusFound)
}

// deleteListRoute: a list's Delete… dialog: its tasks go to another list
// (to) or to none; share: a private list's tasks may become shared so;
// close: its open tasks are closed as won't do.
func (sv *server) deleteListRoute(w http.ResponseWriter, r *http.Request) {
	ref, to := cleanList(r.PostFormValue("list")), cleanList(r.PostFormValue("to"))
	// confirm: the list the dialog asked about (its tasks to someone who
	// doesn't see it), said yes to; a yes for another list is none.
	confirmed := r.PostFormValue("confirm") != "" && cleanList(r.PostFormValue("confirm")) == cmp.Or(to, generalListName)
	_, err := sv.wk.deleteListOp(userOf(r), ref, to, r.PostFormValue("share") != "", r.PostFormValue("close") != "", confirmed, "")
	if ask := (*askError)(nil); errors.As(err, &ask) {
		// Who wouldn't see the tasks they have, said in the dialog: Delete again goes on.
		listBack(w, r, ref, "delete_error", ask.text(), "delete_to", cmp.Or(to, generalListName))
		return
	}
	if err != nil {
		listRefused(w, r, err, ref, "delete_error")
		return
	}
	if to != "" {
		http.Redirect(w, r, listHref(to), http.StatusFound)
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

// forValue: a For as the dialog's select names it ("group:dev"), from a
// link's (?newlist_for=@dev: New list on a group's entry of Groups).
func forValue(v string) string {
	if private, g := placeField(v); private {
		return "private"
	} else if g != "" {
		return "group:" + g
	}
	return ""
}

// listForRoute: a shared or group's list's Who sees it… dialog (its
// owners'): for everyone, or for a group of theirs (for: "group:<g>").
func (sv *server) listForRoute(w http.ResponseWriter, r *http.Request) {
	ref := cleanList(r.PostFormValue("list"))
	_, group := placeField(r.PostFormValue("for"))
	err := sv.wk.setListPlaceOp(userOf(r), ref, group, r.PostFormValue("confirm") != "")
	if ask := (*askError)(nil); errors.As(err, &ask) {
		// What it would take out of others' sight, said in the dialog: Save again goes on.
		listBack(w, r, ref, "for_error", ask.text(), "for_confirm", "1")
		return
	}
	if err != nil {
		listRefused(w, r, err, ref, "for_error")
		return
	}
	http.Redirect(w, r, listHref(ref), http.StatusFound)
}

// shareListRoute: a private list's Make shared… dialog: for everyone, or for
// a group of theirs (for: "group:<g>").
func (sv *server) shareListRoute(w http.ResponseWriter, r *http.Request) {
	ref := cleanList(r.PostFormValue("list"))
	_, group := placeField(r.PostFormValue("for"))
	name, err := sv.wk.shareListOp(userOf(r), ref, group, "")
	if err != nil {
		listRefused(w, r, err, ref, "share_error")
		return
	}
	http.Redirect(w, r, listHref(name), http.StatusFound)
}

// pinListRoute: a list's Pin and Unpin, in its ⋯ menu: pin is 1, first
// (its pill first) or 0. Back to the list.
// followListRoute: POST /tasks/follow-list: who asks follows the list
// (list), or with follow=0 no longer (followListOp); back to the list.
func (sv *server) followListRoute(w http.ResponseWriter, r *http.Request) {
	ref := cleanList(r.PostFormValue("list"))
	if _, err := sv.wk.followListOp(userOf(r), ref, r.PostFormValue("follow") != "0"); err != nil {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, listHref(ref), http.StatusFound)
}

func (sv *server) pinListRoute(w http.ResponseWriter, r *http.Request) {
	ref := cleanList(r.PostFormValue("list"))
	if err := sv.wk.pinListOp(userOf(r), ref, r.PostFormValue("pin")); err != nil {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, listHref(ref), http.StatusFound)
}

// tasksPageView: /tasks (tasks_page.html). List: the list shown, nil for
// all tasks and My tasks; Missing: the name ?list= gave when no
// list has it; Tag: the one tag ?tag= names; Places: the list switcher's
// pills and More its last one (nil: no switcher);
// Mine: the view is My tasks (MineAssigns: assignment counts in it for
// this user, mineAssigns), LeftOutLists: the lists left out of it; Inbox:
// the view is the Inbox (InboxPrivate: the user's own, with users);
// Unassigned: a shared list's open tasks that no one has (with users);
// LeftOut: the list is left out of the user's My tasks; DeleteToGeneral: a
// deleted shared list's tasks go to #general when no list is named;
// LinkSections: a list's Backlinks (with them the page has a page view's
// columns). Menu: the ⋯ menu (Export tasks; with Write, for who may change
// tasks, New list…, a list's pin, Make shared…, a tag's Rename tag…, the
// pills' order; with Manage a list's Rename…, Delete…); Users: with users, so New list… has its Private box. Pin: how the
// user pinned List ("", "1", "first": their first pinned list); Follow: whether they follow it; MoveTo: where its tasks can go
// when it is deleted. The …Name and …Error fields: a dialog back from a
// refusal.
type tasksPageView struct {
	view
	Heading, Missing, Tag           string
	List                            *ListInfo
	Pin                             string
	Follow                          int // with users, a shared or group's list: 1 the user follows it, -1 not; 0 no Follow in the menu
	MoveTo                          []ListInfo
	OpenInList                      int // the list's open tasks (Delete…'s "Close its open tasks")
	RenameName, RenameError         string
	RenameMerge                     bool
	ListRenameName, ListRenameError string
	DeleteError, ShareError         string
	DeleteTo                        string // the list a delete asks about (its tasks to someone who doesn't see it): the dialog's yes
	Menu, Write, Users              bool
	Manage                          bool // the list is the user's to rename, delete and set (canManageList)
	// Who sees it… (a shared or group's list's, for its owners): why the
	// dialog came back; Members: a group's list's members by name; Groups:
	// the groups the user is in, the places a For offers besides everyone.
	ForError                  string
	ForConfirm                bool // the dialog is back to ask: Save again goes on (confirm)
	Members, Groups           []string
	Mine, MineAssigns         bool
	NewListName, NewListError string
	NewListFor                string // what New list…'s For starts with ("group:dev"), the dialog open (?newlist_for=@dev: New list on a group's entry of Groups)
	Places                    []TaskPlace
	More                      *TasksMore
	Inbox, InboxPrivate       bool
	LeftOutLists              []listLink
	Unassigned                int
	GivenHref                 string
	Given                     int // My tasks: the open tasks the user made that someone else has (givenToOthers)
	LeftOut, DeleteToGeneral  bool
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

func (sv *server) apiToggleCheckbox(w http.ResponseWriter, r *http.Request) {
	path := sv.wk.safePath(r.PathValue("slug"))
	if path == "" || !exists(path) || sv.refuseWrite(w, r, r.PathValue("slug")) {
		if path == "" || !exists(path) {
			http.NotFound(w, r)
		}
		return
	}
	idx, ok := formInt(r, "idx")
	if !ok || idx < 0 {
		badRequestPage(w)
		return
	}
	content, err := readText(path)
	if err != nil {
		serverError(w, r, err)
		return
	}
	// The item is the one whose line the page view had (key): at idx, or,
	// the page changed since the view loaded, wherever it is now, if it is
	// there once. Checked on every tick: a view that ticked an item found
	// elsewhere still counts its items as it did.
	if key := r.PostFormValue("key"); key != "" {
		keys := render.TaskLineKeys(content, logf)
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
	toggled := render.ToggleNthCheckbox(content, idx, true, sv.wk.now(), logf)
	if err := sv.wk.writeDraft(userOf(r), r.PathValue("slug"), path, &content, toggled, false); err != nil {
		pageFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, M{"file_hash": mdtext.ContentHash(toggled)})
}

// apiPreview renders posted markdown (the editor's live preview, a task
// chip re-rendered alone: js/page.js rerenderTaskRef).
func (sv *server) apiPreview(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if tooLarge(err) {
		tooLargeError(w, bodyMax)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Where the boxes it shows are in the text: the editor ticks there.
	w.Header().Set("Zone-Task-Marks", joinInts(render.TaskMarkOffsets(string(body), true, logf)))
	// ?page=: the page being edited, for what depends on where the text is
	// (a private folder, or shared); only pages the user may see count.
	rq := sv.newReq(r)
	page := r.URL.Query().Get("page")
	if sv.wk.safePath(page) == "" || !sv.wk.canSee(rq.who(), page) {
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
func (sv *server) apiRenderNotes(w http.ResponseWriter, r *http.Request) {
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
				marks[i] = render.TaskMarkOffsets(text, false, logf)
			}
			out["marks"] = marks
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// apiSearch: the search modal's results (?limit=, ?unlinked=1; ?notes=1:
// notes only, for the Notes page's filter).
func (sv *server) apiSearch(w http.ResponseWriter, r *http.Request) {
	args := r.URL.Query()
	q := strings.TrimSpace(args.Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, []M{})
		return
	}
	quicknote := args.Get("notes") == "1"
	limit, ok := intArg(args.Get("limit"), args.Has("limit"))
	if !ok {
		limit = searchLimit
	}
	most := searchMaxLimit
	if quicknote {
		most = notesFilterLimit
	}
	results := sv.doSearch(sv.newReq(r), q, args.Get("unlinked") == "1", max(1, min(limit, most)), quicknote)
	// The search dialog's indicator (js/search.js) follows it: indexing → on.
	w.Header().Set("X-Zone-Semantic", sv.wk.semanticStatus())
	writeJSON(w, http.StatusOK, results)
}

// searchPage: /search, up to searchPageLimit results (the modal's "All
// results").
func (sv *server) searchPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	unlinked := r.URL.Query().Get("unlinked") == "1"
	var results []M
	if q != "" {
		results = sv.doSearch(rq, q, unlinked, searchPageLimit, false)
	}
	sv.page(w, rq, http.StatusOK, "search.html", "Search: "+q, shell{}, &searchView{Q: q, Results: results,
		Unlinked: unlinked, Limit: searchPageLimit})
}

// searchView: /search (search.html); Results as /api/search answers them.
type searchView struct {
	view
	Q        string
	Results  []M
	Unlinked bool
	Limit    int
}
