// A page's view (GET /page/…, viewPage): the page as read, the frame around
// it that its editor shares (pageFrame), its rows of tags, file and draft,
// its linked tasks, and a checkbox ticked in it (POST
// /api/toggle-checkbox). The route table is in routes.go.

package web

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/wiki"
)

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
			Date: date, NoRestore: sv.wk.Pages.NoRestoreWhy(rq.User, slug), Shares: sv.sharesOf(rq, slug), GuideWaits: sv.guideWaits(rq, slug), BreadcrumbHTML: sv.buildBreadcrumb(rq, slug, title, "", "")})
		return
	}
	// The page the link was on (wikilinker): its editor offers pages of the
	// name elsewhere, and says whose the new page will be.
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
		f.FileRowHTML, metaRow = macro("file_row", row), metaRowOf(content)
		facts = row.Facts
	}
	if f.Menu != nil && f.Menu.Renamable {
		f.DeleteDialogHTML = sv.buildDeleteDialog(slug, title, facts) // Delete…'s, and Ctrl+Delete's
	}
	readsAlone := ""
	if f.ReadOnly {
		readsAlone = sv.wk.Access.ReadOnlyWhy(rq.User, slug).String()
	}
	f.RailTocHTML = railToc(toc)
	return &pageView{pageFrame: f, FromUncommitted: fromUncommitted, ReadsAlone: readsAlone,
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

// fileRow: what holds of a page's file: who sees it and when it last
// changed (file_row, above the title), with Commit where it is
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
	return fileRowView{Private: f.Private, Mark: f.Mark, Shares: f.Shares, Changed: changed, Commit: commit, Ignored: unkept, Facts: facts, Draft: draft, Editing: f.Editing, Watch: watchMarkOf(f)}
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
// is told it (Pages.DraftWriters: who sees the page, not a visitor),
// and which other writers of it have its editor open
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

// seenRow: the file row with who sees the page alone, strangers with a share
// link among them, where the rest of
// the row isn't shown (a page from the uncommitted list, a section's or a
// new page's editor); empty for a page everyone sees, but in the editor,
// where the row holds who else is editing.
func seenRow(f pageFrame) template.HTML {
	return macro("file_row", fileRowView{Private: f.Private, Mark: f.Mark, Shares: f.Shares, Editing: f.Editing})
}

// metaRowOf: the meta row under a page's title (meta_row): the tags and the
// tldr of its frontmatter; empty for a page without either.
func metaRowOf(content string) template.HTML {
	meta, _ := mdtext.ParseFrontmatter(content)
	return macro("meta_row", metaRowView{TagsHTML: htmlOf(renderTagsPillsHTML(meta.Tags)), Tldr: meta.Tldr})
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
		if inline.Has(t.ID, t.Owner) {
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
	FileRowHTML                                   template.HTML  // the row above the title: who sees the page and when it changed (fileRow, seenRow)
	LinkSections                                  []linkSection  // Backlinks, Linked tasks, Related (linkSections)
	LinksUnread                                   bool           // a page the reader sees couldn't be read for its links, or the listing Backlinks and Related go by failed: said above or in place of them (links_unread)
	Outlinks                                      []pageLink     // the right column's Links to
	Files                                         []shownFile    // Files: the uploads the page links to or shows (pageFiles)
	Menu                                          *pageMenuView  // the ⋯ menu (pageMenu; the editor's frameEditor); nil from the uncommitted list
	Shares                                        *sharesView    // the open share links that show it to strangers, as its reader is told of them (sharesOf); nil for none
	Editing                                       bool           // in the editor (edit.html): its own header, the preview beside it
	GuideWaits                                    guideWaitsView // a change proposed to this guide waits, said to who confirms it (guideWaits)
	TitleInText                                   bool           // in the editor, a whole page whose text starts with its # title (titleFirst): the text's first line is the title, the frame has no h1
}

// frameOf: the frame of the page slug, its text content, as the asker of
// rq sees it: its title, who sees it and whether they may change it.
func (sv *Server) frameOf(rq *shared.Req, slug, content string) pageFrame {
	private, _, _ := access.MarkedAs(sv.wk.Access.PlaceOf(slug))
	return pageFrame{Title: mdtext.PageTitle(content, slug), Slug: slug, Private: private,
		Mark: sv.wk.Access.PageMark(slug, rq.Who()), ReadOnly: sv.wk.Access.ReadOnly(rq.User, slug), Shares: sv.sharesOf(rq, slug), GuideWaits: sv.guideWaits(rq, slug)}
}

// sharesOf: the line above the page slug that says strangers read it, or
// would once it is made (Pages.ShareSaidTo, which asks who is told); nil for
// none. Where it can't be told, the line says that, and the log why.
func (sv *Server) sharesOf(rq *shared.Req, slug string) *sharesView {
	shares, err := sv.sharesTold(rq, slug)
	if err != nil {
		logSharesUntold(slug, err)
	}
	return shares
}

// sharesTold: sharesOf, why it can't be told beside it and not logged, for a
// list that asks it of many pages.
func (sv *Server) sharesTold(rq *shared.Req, slug string) (*sharesView, error) {
	said, err := sv.wk.Pages.ShareSaidTo(rq.User, slug)
	if err != nil {
		return &sharesView{Unread: true}, err
	}
	if said == nil {
		return nil, nil
	}
	return &sharesView{ShareSaid: *said}, nil
}

// logSharesUntold: the log's line where sharesTold can't tell of slug.
func logSharesUntold(slug string, err error) {
	oplog.Logf("whether a share link shows %s to strangers can't be told (where .zone/share-links is damaged, taking it away ends every link and mends that): %v", slug, err)
}

// pageView: a page's view (view.html), in its frame.
type pageView struct {
	view
	pageFrame
	FromUncommitted          bool   // opened from the uncommitted list: Commit instead of Edit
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
	Shares                     *sharesView // the open share links that will show it once restored; nil for none
	GuideWaits                 guideWaitsView
	BreadcrumbHTML             template.HTML
}

// apiToggleCheckbox answers POST /api/toggle-checkbox/{slug}: the page's
// checkbox the view shows with key (render.TaskOfView) made as the view wants
// it (on), so a tick sent again after its answer was lost doesn't take it
// back. A box that is so already is answered as saved, nothing written.
// Without either, a bad request.
func (sv *Server) apiToggleCheckbox(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if !sv.tickedThere(w, r, r.PathValue("slug")) || sv.refuseWrite(w, r, r.PathValue("slug")) {
		return
	}
	on := r.PostFormValue("on") // parses the form
	if !r.PostForm.Has("key") || on != "true" && on != "false" {
		badRequestPage(w)
		return
	}
	s, ok := sv.readToTick(w, r)
	if !ok {
		return
	}
	content := *s.Current
	idx := render.TaskOfView(content, r.PostForm.Get("key"), true, oplog.Logf)
	if idx < 0 {
		writeJSON(w, http.StatusConflict, M{"error": "page_changed"})
		return
	}
	toggled := render.ToggleNthCheckbox(content, idx, on == "true", true, sv.wk.Store.Now(), userOf(r).Name, oplog.Logf)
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
