// The editor in the browser (docs/spec/editor.md): its view (GET
// /edit), a save and its conflicts, set aside and keep mine, and the new
// page a link offers. The route table is in routes.go.

package web

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// editView: the editor (edit.html).
type editView struct {
	view
	pageFrame                   // the saved page's frame (frameLinked); a new page's only frameOf's
	PageTitle, Content          string
	OnlyTitle                   bool   // nothing but the title yet: the cursor starts after it
	Folder                      string // its place's folder where that is a user's or a group's ("~/alice/journal"), "" elsewhere: where `[[` offers a new page (completion.js)
	HasSection                  bool   // one section (Section, its heading line, its range StartChar–EndChar)
	Section, StartChar, EndChar int
	SectionHeading              string
	FileHash                    string   // the file's hash for conflict detection, whole page or section
	IsNew                       bool     // opened on a page not there: its saves until the first sends new=1 (madeMeanwhile)
	CanAssign                   bool     // the Task list dialog's Filter by person (canAssign)
	PrivateOffer                string   // a new shared page from a private one, or a group's: the link to the page in that folder, as any page may write it (place.FromNowhere)
	OfferGroup                  string   // the group whose folder PrivateOffer is in ("": the user's own)
	OfferOn                     string   // the page whose link led here, when Make it … can point that link at PrivateOffer ("": the note only says how)
	SameName                    []string // a new page opened from a link on LinkOn: the pages of its name elsewhere it may have meant (Did you mean)
	LinkOn                      string   // the page whose link to this missing one SameName's buttons re-point
	SpaceNew                    string   // a page made in its space from a missing link on LinkOn: the link's own slug, pointed here at the first save ("": none)
	SharedHref                  string   // with SpaceNew: the shared page's editor (Make it shared instead); "" where there is none to make
	LinkSlug                    string   // the missing link on LinkOn the save that makes this page points here (pointMadeLink); "" none
	LeftDraft                   *leftDraftView
	Paste                       *pasteHintView // after Move to wiki (pasteHint)
	OldCopy                     string         // after a Move to wiki across stores that kept the old copy (oldCopyNote); "" else
	TaskLists                   []string       // the lists there are as this page names them, for the Task list dialog
	Editor                      string         // the editor it opens in, visual or markdown (EditorOf)
	RememberEditor              bool           // the editor's switch keeps the choice (POST /api/editor-choice): who may make it
	EmbedKinds                  string         // the embeds' kinds, comma-separated, which the visual editor keeps as they are
	TasksHTML                   template.HTML  // the hidden task app, for Make task (editorTasksHTML)
}

// leftDraftView: changes the user left here in conflict, offered again.
type leftDraftView struct{ Content, At, Conflict, Base string }

var onlyTitleRE = regexp.MustCompile(`^# [^\n]*\n*$`)

func (sv *Server) editPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	a, ok := sv.readEditAsked(w, r, rq)
	if !ok {
		return
	}
	if !a.isNew {
		sv.wk.Pages.KeepGivenBase(a.content) // what a later save from this editor is merged from
	}
	// Changes the user left here in conflict: offered on the whole page,
	// to them alone (kept by their name and the page's).
	var left *leftDraftView
	d, ok := sv.wk.Pages.DraftLeft(rq.User.Name, a.slug)
	if ok && !a.isNew && d.Content == a.content {
		// The page holds it now: nothing to offer. Read again and dropped
		// under the page lock, where drafts are left (LeaveDraft): one left
		// since stays, and is offered. An expired one isn't offered (DraftLeft
		// reads only): it goes at the next save of the page (DropDraft).
		sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			if d, ok = sv.wk.Pages.DraftLeft(rq.User.Name, a.slug); ok && d.Content == a.content {
				sv.wk.Pages.DropDraft(ph, rq.User.Name, a.slug, d.Content, "")
				ok = false
			}
		})
	}
	if ok && !a.isNew {
		if a.hasSection {
			http.Redirect(w, r, mdtext.PathURL("edit", a.slug), http.StatusFound)
			return
		}
		// Its base's hash, sent back by the editor's saves (left_base): a
		// save from this editor drops this draft, not one left since. None
		// for a draft of no base, which no hash tells apart (DropDraft).
		left = &leftDraftView{Content: d.Content, At: d.At.Format("2006-01-02 15:04")}
		if d.Base != "" {
			left.Base = sv.wk.Pages.KeepGivenBase(d.Base)
		}
		if d.Base != "" {
			if merged, _, err := sv.wk.Pages.MergeText(d.Base, a.content, d.Content, "theirs"); err == nil {
				left.Conflict = merged
			}
		}
	}
	v := sv.editViewOf(rq, a, left)
	if err := sv.frameEditor(rq, a, v); err != nil {
		serverError(w, r, err)
		return
	}
	sv.page(w, rq, http.StatusOK, "edit.html", "Edit — "+a.title, shell{wide: true, editing: true}, v)
}

// frameEditor puts the editor v of what a asks in its page's frame: a
// page there gets its view's (frameLinked, from the saved text, with no
// contents in the right column while editing, its file row as the view
// shows it, a section's with who sees it alone), a new page frameOf's alone. The breadcrumb
// says Edit, or the section's number; the ⋯ menu is the editor's (page_menu, Editing). The
// error of a request that ended (frameLinked).
func (sv *Server) frameEditor(rq *shared.Req, a *editAsked, v *editView) error {
	slug := a.slug
	f, chip := sv.frameOf(rq, slug, a.content), template.HTML("")
	path := sv.wk.Access.PagePathKey(slug)
	if !a.isNew {
		var err error
		f, chip, err = sv.frameLinked(rq, slug, path, a.content, func([]wiki.TaskLink, []render.PageHeading) []string {
			var links []string
			sv.renderMd(rq, a.content, RenderOpts{Page: slug, Rel: slug + ".md", Links: &links})
			return links
		})
		if err != nil {
			return err
		}
	}
	f.Editing = true // the file row holds who else is editing (file_row)
	if !a.isNew && !v.HasSection {
		f.FileRowHTML = macro("file_row", sv.fileRow(rq, f, path, a.content, false))
	}
	if f.FileRowHTML == "" {
		f.FileRowHTML = seenRow(f) // a section, a new page: who sees it alone
	}
	extra := access.Crumb{Label: "Edit", Href: ""}
	if v.HasSection {
		extra = access.Crumb{Label: "§ " + strconv.Itoa(v.Section), Href: ""}
	}
	f.BreadcrumbHTML = sv.buildBreadcrumb(rq, slug, a.title, chip, "", extra)
	// The title edited in place, where the view has it: a whole page whose
	// text starts with it. A section, a new page or a text without one
	// keeps the frame's h1.
	// A chat page, always in markdown, starts with its frontmatter: its
	// title isn't the text's first line there.
	front, _ := mdtext.ParseFrontmatter(a.content)
	f.TitleInText = !a.isNew && !v.HasSection && mdtext.TitleFirst(a.content) && !front.Chat
	// The page's ⋯: the switch; Rename… and Delete… of a whole page there
	// (a visitor, on a public wiki, edits and makes pages, and moves none).
	f.Menu = &pageMenuView{Slug: slug, Title: a.title, Git: sv.wk.Store.Cfg.Caps.History, Editing: true, Contents: true}
	if !a.isNew && !v.HasSection {
		sv.menuRename(rq, slug, a.q, f.Menu)
	}
	if f.Menu.Renamable {
		f.DeleteDialogHTML = sv.buildDeleteDialog(slug, a.title)
	}
	v.pageFrame = f
	return nil
}

// editAsked: what the editor is opened on: the page (slug), its text and title now or, a new page, its first line; the
// section asked for (?section=, ?h=) and the rest of the query.
type editAsked struct {
	slug, title, content string
	isNew                bool
	section              int
	hasSection           bool
	q                    url.Values
}

// readEditAsked reads what the editor is opened on, or answers it (a bad
// name, a page the user doesn't see or may not change, a full wiki, an
// error).
func (sv *Server) readEditAsked(w http.ResponseWriter, r *http.Request, rq *shared.Req) (*editAsked, bool) {
	a := &editAsked{slug: r.PathValue("slug")}
	// An old address leads on only where no page can be made for them: a
	// new page's name in a space they see is typed here (POST /new).
	if sv.leadsOnUnnamed(w, r, rq, "edit", a.slug) || sv.refuseNamed(w, r, a.slug) {
		return nil, false
	}
	if sv.refusePage(w, r, rq, a.slug) || sv.refuseWrite(w, r, a.slug) {
		return nil, false // a viewer's editor on a shared page: 403 before anything is typed
	}
	// The page's text as the store has it: a new page only where it says
	// the page isn't there, a read that failed an error (never an empty
	// new page, whose save would write over the text).
	text, err := sv.wk.Pages.PageText(rq, a.slug)
	switch a.isNew = pages.IsNoPage(err); {
	case a.isNew:
		a.title = mdtext.SlugDisplayName(a.slug)
		a.content = "# " + a.title + "\n\n"
		// Full: refused before anything is typed, not at its first save.
		if err := sv.wk.Store.CheckRoom(int64(len(a.content))); err != nil {
			pageFailed(w, r, err)
			return nil, false
		}
	case err != nil:
		partUnread(w, r, err, "")
		return nil, false
	default:
		a.content = pagefiles.Newlines(text)
		a.title = mdtext.PageTitle(a.content, a.slug)
	}
	a.q = r.URL.Query()
	a.section, a.hasSection = intArg(a.q.Get("section"), a.q.Has("section"))
	return a, true
}

// editViewOf: the editor's data for what a asks, left the changes the user
// left here in conflict (nil: none).
func (sv *Server) editViewOf(rq *shared.Req, a *editAsked, left *leftDraftView) *editView {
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
	v := &editView{pageFrame: pageFrame{Slug: slug},
		PageTitle: a.title, Content: content, OnlyTitle: onlyTitle, Folder: sv.wk.Access.PlaceOf(slug).LinkedFolder(),
		HasSection: hasSection, Section: section, SectionHeading: heading, StartChar: start, EndChar: end, FileHash: fileHash, IsNew: isNew,
		LeftDraft: left, PrivateOffer: place.LinkFor(place.FromNowhere(), "", offer.private), OfferGroup: offer.group, OfferOn: offer.on, SameName: offer.sameName, LinkOn: q.Get("on"), SpaceNew: offer.spaceNew, SharedHref: offer.sharedHref, LinkSlug: offer.linkSlug, Paste: sv.pasteHint(rq, q.Get("paste"), q.Get("copied") == "1"),
		OldCopy:   sv.oldCopyNote(rq, q),
		TaskLists: sv.wk.Tasks.ListRefsOn(slug, sv.wk.Tasks.TaskListsFor(rq)),
		CanAssign: sv.canAssign(rq.Who().Name),
		TasksHTML: sv.editorTasksHTML(rq, slug)}
	v.Editor, v.RememberEditor, v.EmbedKinds = sv.editorChoiceOf(rq)
	return v
}

// editorChoiceOf: the editor the page opens in for who asks (EditorOf),
// whether its switch keeps a choice (as the gates let them post one:
// someone who may watch and isn't a viewer; a public wiki's visitor edits
// and switches, and keeps nothing), and the embeds' kinds by name.
func (sv *Server) editorChoiceOf(rq *shared.Req) (editor string, remember bool, kinds string) {
	s := sv.wk.Store.Settings()
	names := []string{}
	for _, k := range sv.wk.Pages.Kinds.All() {
		names = append(names, k.Name())
	}
	return sv.wk.Shared.EditorOf(rq.User, s), sv.wk.Shared.MayWatch(rq.User) && !sv.wk.Access.IsViewer(s, rq.User.Name),
		strings.Join(names, ",")
}

// editorChoiceRoute: POST /api/editor-choice, the editor's switch keeps
// the editor a user turned to (editor=visual or markdown) as theirs, in
// their watch file: their own, no commit, nothing of the wiki. Whose file
// is the session's alone, never a name the form gives; who may not watch
// (no one, a visitor) gets a 404, a viewer the viewer gate's 403. 204 when
// kept; 500 when their file can't be read, which is left as it is; 403 from
// an editor opened for another user (otherUsersCall).
func (sv *Server) editorChoiceRoute(w http.ResponseWriter, r *http.Request) {
	if why := otherUsersCall(r); why != "" {
		http.Error(w, why, http.StatusForbidden)
		return
	}
	user := userOf(r)
	if !sv.wk.Shared.MayWatch(user) {
		http.NotFound(w, r)
		return
	}
	editor := people.EditorChoice(r.PostFormValue("editor"))
	if editor == "" {
		http.Error(w, "editor is visual or markdown.", http.StatusBadRequest)
		return
	}
	if !sv.wk.Shared.ChangeWatches(user.Name, func(wt *shared.Watched) bool {
		changed := wt.Editor != editor
		wt.Editor = editor
		return changed
	}) {
		http.Error(w, editorChoiceUnread, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// editorChoiceUnread: why the editor chosen wasn't kept.
const editorChoiceUnread = "Your choice of editor wasn't kept: the file this wiki keeps it in couldn't be read, or couldn't be saved. " +
	"Tell whoever runs this wiki: its log says why."

// newPageOffer: what the editor of a new page offers besides making it
// where its name says (editView's PrivateOffer, OfferGroup, OfferOn and
// SameName).
type newPageOffer struct {
	private, group, on   string
	spaceNew, sharedHref string
	linkSlug             string
	sameName             []string
}

// spaceNewOf: the page in on's space a missing link to slug on the page on
// makes, and the group whose it is (LinkNewTarget, which LinkNewOp points
// the link by); "" for anything else: the shared page, as before.
func (sv *Server) spaceNewOf(rq *shared.Req, slug, on string) (target, group string) {
	if on == "" || on != place.Slug(on) {
		return "", ""
	}
	target, group, _ = sv.wk.Pages.LinkNewTarget(rq.User, on, slug)
	return target, group
}

// sharedNewOf: the shared page the missing page slug of on's own space is
// made as instead (LinkSharedTarget, which logs a store that can't say);
// "" where there is none to make.
func (sv *Server) sharedNewOf(rq *shared.Req, slug, on string) string {
	target, _ := sv.wk.Pages.LinkSharedTarget(rq.User, on, slug)
	return target
}

// sharedNewHref: the editor of the shared page target, made instead of one
// in the space of the page on, whose link led here.
func (sv *Server) sharedNewHref(target, on string) string {
	return mdtext.PathURL("edit", target) + "?from=" + access.NewFrom(sv.wk.Access.PlaceOf(on)) + "&on=" + url.QueryEscape(on)
}

// sameNameOf: the pages of slug's name elsewhere, when the page on, which
// the user may change, links to slug (Did you mean).
func (sv *Server) sameNameOf(rq *shared.Req, slug, on string) []string {
	if on == "" || on != place.Slug(on) || !sv.wk.Access.CanWrite(rq.User, on) {
		return nil
	}
	if s, err := sv.wk.Pages.EditorRead(on); err == nil && s.Current != nil && pagefiles.PageLinkTargets(*s.Current, sv.wk.Pages.LinksFrom(on), sv.wk.Pages.Kinds)[slug] {
		return sv.wk.Pages.SameNamePages(rq, slug, pages.MaxSameName)
	}
	return nil
}

// newPageOfferOf: the offers of the editor of the new page slug, opened
// from a link (q: from, the link's page's folder; on, the link's page).
func (sv *Server) newPageOfferOf(rq *shared.Req, slug string, q url.Values) newPageOffer {
	var o newPageOffer
	on := q.Get("on")
	// The page in the space of the page the link is on, where pageNotThere
	// sent the missing link [[link]]: made here, the link pointed here at
	// the first save (pointMadeLink); the shared page a click away. Did you
	// mean asks of the link's own slug.
	if link := q.Get("link"); link != "" {
		if target, group := sv.spaceNewOf(rq, link, on); target == slug {
			o.spaceNew, o.linkSlug, o.group = link, link, group
			o.sharedHref = sv.sharedNewHref(link, on)
			o.sameName = sv.sameNameOf(rq, link, on)
		}
		return o
	}
	// The page a bare link on a page of the same space names
	// where each space is a store: made here, the link as it is; the shared page a click away.
	if sv.wk.Pages.LinksInSpace(rq.User, on, slug) {
		o.spaceNew, o.sameName = slug, sv.sameNameOf(rq, slug, on)
		_, o.group, _ = access.MarkedAs(sv.wk.Access.PlaceOf(on))
		if target := sv.sharedNewOf(rq, slug, on); target != "" {
			o.sharedHref = sv.sharedNewHref(target, on)
		}
		return o
	}
	// A new page from a link on a private page, or a group's: shared, unless
	// it is made in that folder.
	o.private, o.group = sv.wk.Access.SharedNewOffer(rq.User, slug, q.Get("from"))
	// The page the link is on, when it is one of that folder they may
	// change, with a link the click points (LinkNewPoints: none from the
	// top): one click makes the new page there and points the link at it
	// (the same page: the same folder, so the from the link made).
	if target, _ := sv.spaceNewOf(rq, slug, on); o.private != "" && target == o.private && sv.wk.Pages.LinkNewPoints(on, slug, target) {
		o.on = on
		// Come from Make it shared instead: the link named target, and is
		// pointed here at the first save.
		if sv.sharedNewOf(rq, target, on) == slug {
			o.linkSlug = target
		}
	}
	// A new page from a link on a page they may change: pages of its name
	// elsewhere, one of which the link may have meant (Did you mean).
	o.sameName = sv.sameNameOf(rq, slug, on)
	return o
}

// editorTasksHTML: the editor's hidden task app, for Make task; none for a
// public wiki's visitor, who makes no tasks.
func (sv *Server) editorTasksHTML(rq *shared.Req, slug string) template.HTML {
	if rq.User.Name == store.Visitor {
		return ""
	}
	return htmlOf(sv.buildTasksEmbed(rq, wiki.TasksParams{}, 0, true, "", "", ""))
}

// postedContent: the editor's text, the browser's CRLF line ends as LF;
// false when the post has no content field at all (an empty one is a page
// emptied).
func postedContent(r *http.Request) (string, bool) {
	_ = r.ParseMultipartForm(32 << 20)
	text, present := r.PostForm["content"]
	if !present || len(text) == 0 {
		return "", false
	}
	return pagefiles.Newlines(text[0]), true
}

// saveNoContent: why a save with no content field is refused. The visual
// editor posts none when it can't write its text; read as "" it would
// empty the page.
const saveNoContent = "No text came with this save, so nothing was saved: reload the editor and try again."

// readEditorSave reads the editor's post, or answers it (bad slug, a save
// from another user's editor (refuseOtherUsersSave, before the write
// check: its reason the one to tell), write refused, no content field,
// error).
func (sv *Server) readEditorSave(w http.ResponseWriter, r *http.Request) (*pages.EditorSave, bool) {
	slug := r.PathValue("slug")
	if sv.refuseNamed(w, r, slug) {
		return nil, false
	}
	if refuseOtherUsersSave(w, r) || sv.refuseWrite(w, r, slug) {
		return nil, false
	}
	text, ok := postedContent(r)
	if !ok {
		http.Error(w, saveNoContent, http.StatusBadRequest)
		return nil, false
	}
	s, err := sv.wk.Pages.EditorRead(slug) // the text now and the stamp the save rests on
	if err != nil {
		serverError(w, r, err)
		return nil, false
	}
	s.Text, s.FileHash, s.LeftBase = text, r.PostFormValue("file_hash"), r.PostFormValue("left_base")
	start, okS := formInt(r, "start_char")
	end, okE := formInt(r, "end_char")
	s.Start, s.End, s.Section = start, end, s.FileHash != "" && okS && okE
	return s, true
}

// linkNew: POST /link-new: the new page slug, opened from a link on the
// page on (one of the user's private pages, or a group's), is made in on's
// folder instead of shared: the link on on points there, and the editor
// opens for the page in that folder (LinkNewOp). Not from an editor opened
// for another user (refuseOtherUsersSave).
func (sv *Server) linkNew(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if refuseOtherUsersSave(w, r) {
		return
	}
	target, err := sv.wk.Pages.LinkNewOp(ph, userOf(r), r.PostFormValue("on"), r.PostFormValue("slug"))
	if err != nil && !pagefiles.WrittenAnyway(err) {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("edit", target), http.StatusSeeOther)
}

// pointMadeLink: the save s that makes a page from a missing link, made in
// the space of the page the link is on or, in a store per space, shared
// instead of there (the editor's link_on and link_slug: spaceNewOf,
// sharedNewOf), first points that link at it (LinkNewOp), so a
// stop between leaves a link to the page not made yet, never a page the
// link misses. A save of a page there, or of another page than the
// link's, points nothing; a refusal (the link gone, or pointed already by
// an auto-save racing this one) is logged and the save goes on. True where
// the link's page may be changed by it (writeLinked).
func (sv *Server) pointMadeLink(ph shared.PagesHeld, r *http.Request, s *pages.EditorSave) bool {
	on, link := r.PostFormValue("link_on"), r.PostFormValue("link_slug")
	if s.Current != nil || on == "" || link == "" {
		return false
	}
	rq := sv.newReq(r)
	target := sv.sharedNewOf(rq, link, on)
	if target == "" || target != s.Slug {
		return false
	}
	if _, err := sv.wk.Pages.LinkNewOp(ph, userOf(r), on, link); err != nil && !pagefiles.WrittenAnyway(err) {
		oplog.Logf("save %s: the link on %s not pointed here: %v", s.Slug, on, err)
		return false
	}
	return true
}

// writeLinked: write, the write of the save s, the link it is made from
// pointed at it first (pointMadeLink). Where that pointed one, a write that
// itself changed nothing is no longer an error that says so
// (pagefiles.NothingChanged).
func (sv *Server) writeLinked(ph shared.PagesHeld, r *http.Request, s *pages.EditorSave, write func() error) error {
	pointed := sv.pointMadeLink(ph, r, s)
	err := write()
	if pointed && pagefiles.NothingChanged(err) {
		return pagefiles.WriteFailed("a link was pointed at "+s.Slug+", which couldn't be written", err)
	}
	return err
}

// relink: POST /relink: the editor of the missing page slug, opened from a
// link on the page on, offered target, a page of that name elsewhere (Did
// you mean): the link on on points there (RelinkOp), and target is shown.
// Not from an editor opened for another user (refuseOtherUsersSave).
func (sv *Server) relink(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if refuseOtherUsersSave(w, r) {
		return
	}
	target := r.PostFormValue("target")
	if err := sv.wk.Pages.RelinkOp(ph, sv.newReq(r), r.PostFormValue("on"), r.PostFormValue("slug"), target); err != nil && !pagefiles.WrittenAnyway(err) {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", place.Slug(target)), http.StatusSeeOther)
}

func (sv *Server) savePage(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	s, ok := sv.readEditorSave(w, r)
	if !ok {
		return
	}
	sv.wk.Pages.LeftEditing(sv.newReq(r), s.Slug) // Done: back in the editor after a conflict, its next poll notes it again
	content := s.Text
	conflict := mdtext.PathURL("edit", s.Slug) + "?conflict=1"
	var changed bool
	if s.Section {
		var spliced string
		if spliced, _, _, _, ok = s.SpliceSent(); ok {
			content = spliced
		}
		changed = !ok
	} else {
		changed = s.ChangedSince() || sv.madeMeanwhile(r, s)
	}
	if changed {
		// Changed since the editor loaded it: merged, if it merges cleanly.
		m, ok := sv.wk.Pages.MergeSave(s, userOf(r))
		if !ok || !m.Clean {
			sv.newPagesConflict(ph, w, r, s, conflict)
			return
		}
		content = m.Content
	}
	if err := sv.writeLinked(ph, r, s, func() error { return sv.wk.Pages.WriteDraft(ph, userOf(r), s, content, true) }); err != nil {
		if sv.wk.Pages.ChangedMeanwhile(err) { // changed by hand since it was read: as one changed since the editor's load
			sv.newPagesConflict(ph, w, r, s, conflict)
			return
		}
		pageFailed(w, r, err)
		return
	}
	sv.wk.Pages.KeepBase(s.Written) // its links pointed into the space, as written
	sv.wk.Pages.DropDraft(ph, userOf(r).Name, s.Slug, s.Written, s.LeftBase)
	http.Redirect(w, r, mdtext.PathURL("page", s.Slug), http.StatusFound)
}

// refuseOtherUsersSave: a save from an editor opened for another user
// than the signed-in one (editor_user, the user the page was opened for,
// "" for a visitor's: their session ended without Sign out, another
// signed in in the same browser, their stale editor saving or posting a
// copy again under this session) is refused, 403 (true), before anything
// is read: theirs, never saved as this user's, its copy stays in the
// browser for its own user. A save naming no user is the editor's from
// before editor_user (still open across a deploy) and goes on; a replay
// naming none is refused, as every replay names its copy's user.
func refuseOtherUsersSave(w http.ResponseWriter, r *http.Request) bool {
	replay := r.PostFormValue("replay") == "1" // parses the form
	named, ok := r.PostForm["editor_user"]
	if !ok && !replay {
		return false
	}
	if ok && editorIsOf(r, named[0]) {
		return false
	}
	http.Error(w, otherUserSaveRefused(r.PostFormValue("editor_user")), http.StatusForbidden)
	return true
}

// editorIsOf: whether an editor opened for named ("" a visitor's) is the
// signed-in user's.
func editorIsOf(r *http.Request, named string) bool {
	user := userOf(r).Name
	if user == store.Visitor {
		user = "" // a visitor's page names no one (the shell's data-user)
	}
	return named == user
}

// editorUserHeader names the user the editor was opened for on its calls
// that post no form (js/editorcalls.js), as editor_user does on a save.
const editorUserHeader = "Zone-Editor-User"

// otherUsersCall: why a call of an editor opened for another user than the
// signed-in one is refused (refuseOtherUsersSave's rule and words, the name
// from editorUserHeader), "" where it goes on: the user's own editor's, or
// one naming no user (the task app's, a script's from before a deploy).
func otherUsersCall(r *http.Request) string {
	named, ok := r.Header[editorUserHeader]
	if !ok || editorIsOf(r, named[0]) {
		return ""
	}
	return otherUserSaveRefused(named[0])
}

// otherUserSaveRefused: why a save from the editor of named ("" a
// visitor's, or none named) wasn't saved, the Not saved notice's reason
// (js/editor.js's showSaveFailed), true whether another user is signed in
// now or no one (a wiki visitors edit: an ended session is a visitor's).
func otherUserSaveRefused(named string) string {
	if named == "" {
		return "someone has signed in in this browser since this editor was opened, so nothing was saved."
	}
	return "you’re no longer signed in as " + named + " in this browser, so nothing was saved. Sign in as " + named + " again to save it."
}

// apiSave: the editor's auto-save (no commit): a whole page, a section
// (guarded by the file's hash), or force_section (spliced where the section
// with section_heading is now, refused if that can't be told). A
// save onto a file that changed since is merged when the editor takes a
// merged answer (merge=1: it puts the merged text into its textarea) and
// the lines don't clash; else 409.
func (sv *Server) apiSave(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	s, ok := sv.readEditorSave(w, r)
	if !ok {
		return
	}
	if sv.replayTaken(ph, w, r, s) {
		return
	}
	if r.PostFormValue("leaving") == "1" && r.PostFormValue("replay") != "1" {
		// Whatever the save's outcome: the editor is gone. A replay comes
		// from an editor just opened, not leaving.
		sv.wk.Pages.LeftEditing(sv.newReq(r), s.Slug)
	}
	sv.keepPostedBase(r, s)
	force, okF := formInt(r, "force_section")
	isForce := okF && force >= 1
	if r.PostFormValue("set_aside") == "1" {
		sv.setAside(ph, w, r, s, force)
		return
	}
	if r.PostFormValue("keep_left") == "1" {
		// Leaving the page with the banner up or markers left: kept for the
		// next visit, the page left as it is; not kept, an error.
		if err := sv.keepLeftDraft(ph, r, s); err != nil {
			serverError(w, r, err)
			return
		}
		sv.noteTaken(ph, r, s)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	t, ok := sv.checkSave(ph, w, r, s, force, isForce)
	if !ok {
		return
	}
	err := sv.writeLinked(ph, r, s, func() error {
		if isForce || r.PostFormValue("overwrite") == "1" {
			// Keep mine: whatever the page holds, but never what was never in git.
			return sv.wk.Pages.KeepMineOp(ph, userOf(r), s, t.content)
		}
		return sv.wk.Pages.WriteDraft(ph, userOf(r), s, t.content, false)
	})
	if sv.wk.Pages.ChangedMeanwhile(err) {
		sv.changedMeanwhile(w, s)
		return
	}
	if err != nil {
		pageFailed(w, r, err)
		return
	}
	sv.wk.Pages.DropDraft(ph, userOf(r).Name, s.Slug, t.content, s.LeftBase) // the text written (Keep mine's too)
	sv.wk.Pages.KeepBase(t.content)
	if r.PostFormValue("leaving") == "1" {
		sv.noteTaken(ph, r, s)
	}
	writeJSON(w, http.StatusOK, t.answer(s, isForce))
}

// replayTaken: the browser's copy of a save on leaving, posted again by
// the next editor of the page (replay=1), whose text is the user's last
// save on leaving Zonewiki took (Pages.Taken): answered 200 {taken: true,
// file_hash: the page's hash now (none where no page is)}, nothing
// written, so the editor drops the copy (true). Where the page holds the
// text the save was sent from again (HoldsFrom: reverted to it since, or
// deleted and made again), the copy may be the same edit made again: it
// is kept as the user's left draft, the page left as it is, and answered
// as a refused save on leaving whose draft was kept (409 left: true), for
// the banner to offer; written, it would undo the revert unseen. A new
// page's copy where no page is now can't wait for a banner (none is
// offered on a page not there): saved as any save on leaving (false), as
// is any other replay.
func (sv *Server) replayTaken(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request, s *pages.EditorSave) bool {
	if r.PostFormValue("replay") != "1" || !sv.wk.Pages.Taken(userOf(r).Name, s) {
		return false
	}
	if s.HoldsFrom() {
		if s.Current == nil {
			return false
		}
		hash := sv.wk.Pages.KeepGivenBase(*s.Current) // a section's draft is spliced into it (keepLeftDraft)
		if err := sv.keepLeftDraft(ph, r, s); err != nil {
			serverError(w, r, err) // not kept: the copy stays and is tried again
			return true
		}
		writeJSON(w, http.StatusConflict, M{"error": "file_changed", "file_hash": hash, "left": true})
		return true
	}
	answer := M{"taken": true}
	if s.Current != nil {
		answer["file_hash"] = mdtext.ContentHash(*s.Current)
	}
	writeJSON(w, http.StatusOK, answer)
	return true
}

// noteTaken: the save on leaving s (leaving=1 or keep_left=1) was taken,
// written, merged or kept as the left draft: its text's hash noted for its
// user (Pages.NoteTaken), so its copy replayed later writes nothing
// (replayTaken). A note not written is logged there and changes nothing
// here: the save's outcome stands; its copy is then offered again as a
// clash, never lost.
func (sv *Server) noteTaken(ph shared.PagesHeld, r *http.Request, s *pages.EditorSave) {
	_ = sv.wk.Pages.NoteTaken(ph, userOf(r).Name, s)
}

// keepPostedBase: the base of a whole page's save on leaving (leaving=1
// or keep_left=1; the browser's copy sends it), the text its editor
// loaded, kept as a given base where its hash is the save's file_hash and
// no list has that text: after a restart the save would otherwise have no
// merge and no Merge by hand. The hash check guards against a base that
// isn't the save's (a copy gone wrong), not against a user, who posts
// both: so it is taken only where the browser's copy sends it, a
// signed-in user's whole page's save on leaving.
func (sv *Server) keepPostedBase(r *http.Request, s *pages.EditorSave) {
	base := r.PostFormValue("base")
	leaving := r.PostFormValue("leaving") == "1" || r.PostFormValue("keep_left") == "1"
	if base == "" || !leaving || s.Section || userOf(r).Name == store.Visitor || s.FileHash == "" || mdtext.ContentHash(base) != s.FileHash {
		return
	}
	if _, ok := sv.wk.Pages.BaseText(s.FileHash); !ok {
		sv.wk.Pages.KeepGivenBase(base)
	}
}

// apiPageHash: POST /api/page-hash/{slug}: the page's hash now, for an open
// editor asking whether someone changed it since (Live changes in
// docs/spec/editor.md), to whoever may open its editor, and not from an
// editor opened for another user (otherUsersCall). With hash, the one
// the editor holds, and the page changed since: also its text (the
// section whose heading line is h, and its range) and who changed it; kept
// as a given base for the editor's next save to merge from where no list
// has it (a save kept its own: kept again per question, a busy page's
// texts would push out other editors' bases). An editor with nothing
// typed since its last save takes it (takeLive). Nothing is
// written: a save of the editor's unchanged text would commit another's
// draft first, or note the page as its user's draft (sameTextDraft). Not
// counted as use for the idle exit (countRequests). The question also
// notes its user as editing the page, on the section h heads, its caret
// in line at of the text of hash (Pages.SeenEditing; leaving=1, sent as
// the editor's page goes with nothing to save, drops the note instead),
// and the answer says who else is, and in which line of the asker's
// frame (editing, Pages.EditingAt; Who else is editing in
// docs/spec/editor.md). A POST, as
// it notes: behind the Origin check (crossSite), so a link or a form of
// another site notes no one.
func (sv *Server) apiPageHash(w http.ResponseWriter, r *http.Request) {
	rq, slug := sv.newReq(r), r.PathValue("slug")
	if sv.refuseNamed(w, r, slug) {
		return
	}
	if why := otherUsersCall(r); why != "" { // before anything of the page is read or noted
		http.Error(w, why, http.StatusForbidden)
		return
	}
	if sv.refusePage(w, r, rq, slug) || sv.refuseWrite(w, r, slug) {
		return
	}
	s, err := sv.wk.Pages.EditorRead(slug)
	if err != nil {
		serverError(w, r, err)
		return
	}
	if s.Current == nil {
		http.NotFound(w, r)
		return
	}
	q, text := r.URL.Query(), *s.Current
	now := sv.wk.Store.Now()
	// A section's editor sends h, empty where its heading line was blanked
	// (still a section, found nowhere); a whole page's editor sends none.
	inSection := q.Has("h")
	if q.Get("leaving") == "1" { // the editor's last word as its page goes, nothing to save
		sv.wk.Pages.LeftEditing(rq, slug)
	} else {
		sv.wk.Pages.SeenEditing(rq, slug, text, q.Get("h"), inSection, q.Get("hash"), q.Get("at"), now)
	}
	answer := M{"file_hash": mdtext.ContentHash(text)}
	if others := sv.wk.Pages.EditingAt(rq, slug, text, q.Get("h"), inSection, now); len(others) > 0 {
		answer["editing"] = others
	}
	if held := q.Get("hash"); held == "" || held == answer["file_hash"] {
		writeJSON(w, http.StatusOK, answer)
		return
	}
	if inSection {
		_, start, end, ok := render.FindSection(text, 0, render.HeadingKey(q.Get("h")))
		if !ok { // the section isn't there once: nothing to take
			writeJSON(w, http.StatusOK, answer)
			return
		}
		answer["start_char"], answer["end_char"] = start, end
		text = strings.TrimRight(mdtext.RuneSlice(text, start, end), "\n")
	}
	if _, kept := sv.wk.Pages.BaseText(answer["file_hash"].(string)); !kept {
		sv.wk.Pages.KeepGivenBase(*s.Current) // a hand edit's, an assistant's: no save kept it
	}
	answer["content"], answer["by"] = text, sv.wk.Pages.OtherAuthor(sv.wk.Access.PagePathKey(slug), rq.User.Name)
	writeJSON(w, http.StatusOK, answer)
}

// changedMeanwhile: the auto-save s refused, its page changed by hand
// between the read and the write: the editor's conflict, as saveConflict
// answers one changed since it loaded (409 file_changed), with the hash
// of the text the page holds now to merge by hand from.
func (sv *Server) changedMeanwhile(w http.ResponseWriter, s *pages.EditorSave) {
	answer := M{"error": "file_changed"}
	if now, err := sv.wk.Pages.EditorRead(s.Slug); err == nil && now.Current != nil {
		answer["file_hash"] = sv.wk.Pages.KeepGivenBase(*now.Current)
	}
	writeJSON(w, http.StatusConflict, answer)
}

// madeMeanwhile: the save s comes from a new page's editor (new=1, and
// no hash yet: none of its saves has made the page) and the page is
// there by now, made by someone else since the editor opened: a conflict,
// as a page changed since a hash, never a write over it. Not where its
// user's own save made it (OwnNewPage: the pagehide save sent while the
// first auto-save was on its way). Only the editor sends new=1: a save
// with no hash from anything else (a script, Keep mine's overwrite=1)
// writes the page as it did.
func (sv *Server) madeMeanwhile(r *http.Request, s *pages.EditorSave) bool {
	return s.FileHash == "" && s.Current != nil && r.PostFormValue("new") == "1" && !sv.wk.Pages.OwnNewPage(s, userOf(r).Name)
}

// newPagesConflict: Done refused as a conflict, answered with the editor
// at conflict. Of a new page's editor (new=1, no hash yet), the page made
// by someone else meanwhile, a native form post, so the editor at
// ?conflict=1 has nothing of its text but its left draft, offered there
// with the conflict banner's choices: kept first, and where it can't be,
// an error, never the conflict's editor as if kept.
func (sv *Server) newPagesConflict(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request, s *pages.EditorSave, conflict string) {
	if s.FileHash == "" && r.PostFormValue("new") == "1" {
		if err := sv.keepLeftDraft(ph, r, s); err != nil {
			serverError(w, r, err)
			return
		}
	}
	http.Redirect(w, r, conflict, http.StatusFound)
}

// savedText: what an auto-save writes: the page's whole text, its hash
// and, for a section, the section's range in it; merged when the save was
// merged with a change made since (saveConflict).
type savedText struct {
	content, hash string
	start, end    int
	merged        *pages.MergeOutcome
}

// checkSave: what the auto-save s writes, after its checks: force (>= 1:
// isForce) into the section found by its heading, a section guarded by
// the file's hash, or the whole page; a change made since merged when it
// can be. ok false when it was answered (the file or section gone, a
// conflict).
func (sv *Server) checkSave(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request, s *pages.EditorSave, force int, isForce bool) (*savedText, bool) {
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
			writeJSON(w, http.StatusConflict, M{"error": "section_gone", "file_hash": sv.wk.Pages.KeepGivenBase(*s.Current)})
			return nil, false
		}
		t.content, t.hash, t.start, t.end, _ = mdtext.SpliceSection(s.Current, mdtext.ContentHash(*s.Current), start, end, s.Text)
	case s.Section:
		var ok bool
		if t.content, t.hash, t.start, t.end, ok = s.SpliceSent(); !ok && sv.saveConflict(ph, w, r, s, t) {
			return nil, false
		}
	default:
		// The whole page: a hash checks for a conflict.
		t.content = s.Text
		if (s.ChangedSince() || sv.madeMeanwhile(r, s)) && sv.saveConflict(ph, w, r, s, t) {
			return nil, false
		}
	}
	return t, true
}

// saveConflict: the file changed since the editor loaded it. Merged into
// t if it can be and the editor takes a merged answer (false), else a 409
// (true).
func (sv *Server) saveConflict(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request, s *pages.EditorSave, t *savedText) bool {
	m, ok := sv.wk.Pages.MergeSave(s, userOf(r))
	if ok && m.Clean && r.PostFormValue("merge") == "1" {
		t.merged, t.content = &m, m.Content
		t.hash, t.start, t.end = mdtext.ContentHash(t.content), m.Start, m.End
		return false
	}
	answer := M{"error": "file_changed"}
	if s.Current != nil {
		answer["file_hash"] = sv.wk.Pages.KeepGivenBase(*s.Current) // Merge by hand saves from it
	}
	if ok {
		answer["by"] = m.By
		if !m.Clean && !s.Section {
			// The lines that clash, with git's markers, for Merge by hand.
			answer["conflict"] = m.Content
		}
	}
	if r.PostFormValue("leaving") == "1" {
		if err := sv.keepLeftDraft(ph, r, s); err != nil {
			serverError(w, r, err) // not kept: never told as a conflict whose text waits
			return true
		}
		if userOf(r).Name != store.Visitor { // a visitor's is kept nowhere (keepLeftDraft)
			answer["left"] = true // the browser's copy of it can go
			sv.noteTaken(ph, r, s)
		}
	}
	writeJSON(w, http.StatusConflict, answer)
	return true
}

// answer: the auto-save's answer once t is written (s the save, isForce
// a force_section).
func (t *savedText) answer(s *pages.EditorSave, isForce bool) M {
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
func (sv *Server) setAside(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request, s *pages.EditorSave, section int) {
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
	if !sv.wk.Store.Cfg.Caps.History || mine == theirs {
		writeJSON(w, http.StatusOK, M{"set_aside": false})
		return
	}
	if err := sv.wk.Pages.SetAsideOp(ph, userOf(r), s, mine, theirs); err != nil {
		pageFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, M{"set_aside": true})
}

// keepLeftDraft: the editor's save on leaving the page (leaving=1) was
// refused: its text, as a whole page, is kept for its user (LeaveDraft).
// A section goes into the text it came from, or, that not kept, into the
// page as it is now at its index (section_idx). An error where it isn't
// kept (a section that can't be placed in either, LeaveDraft's). A
// visitor's is kept nowhere (LeaveDraft), so it's no error either.
func (sv *Server) keepLeftDraft(ph shared.PagesHeld, r *http.Request, s *pages.EditorSave) error {
	if userOf(r).Name == store.Visitor {
		return nil
	}
	base, _ := sv.wk.Pages.BaseText(s.FileHash)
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
			return errors.New("the section left can't be placed in its page: not kept")
		}
	}
	return sv.wk.Pages.LeaveDraft(ph, userOf(r).Name, s.Slug, whole, base)
}
