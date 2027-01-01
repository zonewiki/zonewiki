// The page menu's writes in the browser: a new page, rename, promote a
// note, append, delete, and the page list (/api/pages). The route table
// is in routes.go.

package web

import (
	"errors"
	"net/http"
	"net/url"
	"path"
	"slices"
	"sort"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
	"zonewiki/internal/wiki"
)

// newPageView: /new (new.html): the groups the user is in, whose folders a
// new page can be made in.
type newPageView struct {
	view
	formSpaces
	In string // the folder it is made in (FolderFound), which then decides its space; "" none
}

// formSpaces: the spaces the forms New page (For) and Import (Space) offer,
// and the one chosen (formSpacesAt).
type formSpaces struct {
	Main          bool           // the user writes in the main space
	Groups        []string       // the made spaces the user writes in
	PrivateSpaces []people.Space // the user's private spaces besides the personal one; none a viewer's, who writes in none
	Folders       wikiFolders    // how the choices name their folders
	For           string         // the one chosen: "" (the main space), "private", "private:<space>", "group:<name>"
}

// formSpacesAt: the spaces a form offers r's user, who the one chosen.
// offered: who is among them, judged by the very lists the form shows. One
// that isn't (its space's file broke since ImportSpace took it) would leave
// the form with its first choice, the main space.
func (sv *Server) formSpacesAt(r *http.Request, who string) (f formSpaces, offered bool) {
	user := userOf(r)
	f = formSpaces{Folders: wikiFolders{user.Name}, For: who}
	f.Main, f.Groups = sv.wk.Access.SpacesWritten(user)
	f.PrivateSpaces = slices.DeleteFunc(sv.wk.Access.PrivateSpaces(user), func(s people.Space) bool {
		return !sv.wk.Access.CanWrite(user, sv.wk.Access.PrivateSpaceHome(user, s.Name))
	})
	group, made := strings.CutPrefix(who, "group:")
	return f, who == "" && f.Main || who == "private" || made && slices.Contains(f.Groups, group) ||
		slices.ContainsFunc(f.PrivateSpaces, func(s people.Space) bool { return who == wiki.ImportForPrivate+s.Name })
}

// errSpaceWent: the space a form was asked for in went as the form was made.
var errSpaceWent = errors.New("the space asked for went while the form was made")

// newPageForm: GET /new, with the spaces the page can go into: those the
// user writes in (a viewer makes no page). It opens with the folder or the
// space asked for (in=, the folder view's New page here, which decides alone;
// for= or private=1), or is refused: never with another.
func (sv *Server) newPageForm(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rq, in, who := sv.newReq(r), q.Get("in"), ""
	if in != "" {
		if found, err := sv.wk.Pages.FolderFound(rq, in); !found {
			sv.folderNotThere(w, r, err)
			return
		}
		if !sv.wk.Access.MayMakePageIn(rq.User, in) {
			http.Error(w, sv.wk.Access.WriteRefused(rq.User, sv.wk.Access.PlaceIn(in)).String(), http.StatusForbidden)
			return
		}
	} else {
		var err error
		if who, err = sv.wk.ImportSpace(rq.User, q.Get("for"), q.Get("private")); err != nil {
			spaceNotOffered(w, r, err)
			return
		}
	}
	spaces, offered := sv.formSpacesAt(r, who)
	if who != "" && !offered {
		partUnread(w, r, errSpaceWent, "")
		return
	}
	sv.page(w, rq, http.StatusOK, "new.html", "New Page", shell{}, &newPageView{formSpaces: spaces, In: in})
}

// spaceNotOffered answers the New page form or Import asked for in a space it
// can't offer (ImportSpace's err): the refusal's words, or that a part
// couldn't be read.
func spaceNotOffered(w http.ResponseWriter, r *http.Request, err error) {
	if pe, ok := refusal.RefusalOf(err); ok {
		http.Error(w, pe.Text(), refusalStatus(pe.Kind))
		return
	}
	partUnread(w, r, err, "")
}

// createPage: /new, the form for a new page's name (pages are made from
// links to them; this is its form without JavaScript), in the space
// private=1 or for= says (newPageIn), or with in=<folder> in that folder
// (the folder view's New page here).
func (sv *Server) createPage(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	raw := r.PostFormValue("slug")
	if err := pagefiles.TitleRefused(raw); err != nil { // the new page's title: one line
		pageFailed(w, r, err)
		return
	}
	slug, err := sv.newPageAsked(r, raw)
	if err != nil {
		if pe, ok := refusal.RefusalOf(err); ok {
			http.Error(w, pe.Text(), refusalStatus(pe.Kind)) // its words: which Space to choose
			return
		}
		writeFailed(w, r, err)
		return
	}
	if slug == "" {
		sv.nameUnusablePage(w, raw)
		return
	}
	// A page by that name is there already: it opens in the editor.
	if err := sv.wk.Pages.CreatePageOp(ph, userOf(r), slug, "# "+mdtext.TitleWords(strings.TrimSpace(raw))+"\n\n", ""); err != nil {
		if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedExists {
			pageFailed(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("edit", slug), http.StatusFound)
}

// newPageAsked: the slug /new's form names by the name raw typed there:
// in the folder in=, New page here's (the write asks who may write there; an
// error of nothing written where the folder can't be told: FolderFound),
// else in the space chosen (newPageIn); "" for a name of no page.
func (sv *Server) newPageAsked(r *http.Request, raw string) (string, error) {
	slug := sv.typedSlug(raw)
	if slug == "" {
		return "", nil
	}
	if in := r.PostFormValue("in"); in != "" {
		if _, err := sv.wk.Pages.FolderFound(sv.newReq(r), in); err != nil {
			return "", pagefiles.NothingWritten("the folder couldn't be told", err)
		}
		return place.Slug(in + "/" + raw), nil
	}
	return sv.newPageIn(userOf(r), slug, r.PostFormValue("for"), r.PostFormValue("private") == "1")
}

// newPageIn: where /new puts the page slug for the space who (for=) or
// private names, as an import goes there (ImportFolder), a space the user
// can't choose (any more) refused as there (ImportSpace), never read as
// the main space. In the main space (who "") a slug with a folder stays
// as typed, the write asking who may write there: a folder of no space
// is refused as one of a space the user doesn't see, never put in the
// main space. So does one a visitor, who has no private folder, asks for
// as private.
func (sv *Server) newPageIn(user access.Asker, slug, who string, private bool) (string, error) {
	if private && who == "" {
		if sv.wk.Access.PrivateFolder(user) == "" {
			return slug, nil
		}
		who = "private"
	}
	who, err := sv.wk.ImportSpace(user, who, "")
	if err != nil {
		return "", err
	}
	if who == "" && strings.Contains(slug, "/") {
		return slug, nil
	}
	return sv.wk.ImportFolder(user, who, slug, "")
}

func (sv *Server) renamePage(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	// Back to where the rename was asked for, the editor's ⋯ menu (from=edit)
	// or the page view's, which reopens its dialog with the error; a rename
	// done goes on there, under the new name.
	at := "page"
	if r.PostFormValue("from") == "edit" {
		at = "edit"
	}
	back := mdtext.PathURL(at, slug)
	// share_to: a space Move to space… or Make shared… showed with the move's
	// question (ShareTargets), sent as the yes to it (shared.AskError.Confirm): the name
	// and the yes at once, while it is one of the spaces offered.
	raw, shareTo := r.PostFormValue("new_name"), r.PostFormValue("share_to")
	if shareTo != "" {
		raw, _ = shared.SplitConfirm(shareTo)
	}
	// Slug (mdtext.ToSlug) keeps underscores, so note timestamps survive a rename.
	newSlug := sv.typedNewSlug(slug, raw)
	if newSlug == "" && strings.TrimSpace(raw) != "" {
		// A name the layout slugs to nothing (a climb, "!!!"): back to the
		// dialog, which says why from the name (renameAsk), nothing renamed.
		http.Redirect(w, r, back+"?rename_name="+quote(raw), http.StatusFound)
		return
	}
	if newSlug == "" {
		newSlug = slug
	}
	// confirmed: the yes to the question of a move to another space the
	// rename dialog put of that name (renameAsk), its digest with it: a yes
	// to one name is none to another, and one to a question changed since
	// (a member list, say) asks again.
	confirm := r.PostFormValue("confirmed")
	if shareTo != "" {
		confirm = ""
		if slices.ContainsFunc(sv.wk.Spaces.ShareTargets(userOf(r), slug), func(t spaces.ShareTarget) bool { return t.Slug == newSlug }) {
			confirm = shareTo
		}
	}
	_, _, err := sv.wk.Pages.RenamePageOp(ph, userOf(r), slug, newSlug, "", shared.ConfirmedDigest(confirm, newSlug))
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		// The name alone: the dialog puts the question again (renameAsk).
		http.Redirect(w, r, back+"?rename_name="+quote(newSlug), http.StatusFound)
		return
	}
	if _, err = pages.Partly(err); err != nil {
		if !saidItself(w, err) {
			renameFailed(w, r, err, back, refusedName(newSlug, raw))
		}
		return
	}
	http.Redirect(w, r, mdtext.PathURL(at, newSlug), http.StatusFound)
}

// renameFailed answers a page's rename that failed with err: what its dialog
// says again goes back to it (back, the page's view) with the name asked for.
func renameFailed(w http.ResponseWriter, r *http.Request, err error, back, name string) {
	switch pe, ok := refusal.RefusalOf(err); {
	case !ok:
		writeFailed(w, r, err)
	case pe.Kind == refusal.RefusedNotFound || pe.Kind == refusal.RefusedProtected || pe.Kind == refusal.RefusedReadOnly:
		pageFailed(w, r, err)
	case pe.Kind == refusal.RefusedUnchanged:
		http.Redirect(w, r, back, http.StatusFound)
	default:
		// The name alone here too: the dialog says the refusal again
		// from it (renameAsk), so no words of a request are shown, or
		// one the landing alone knows by its code (landingRefusedArg).
		http.Redirect(w, r, back+"?rename_name="+quote(name)+landingRefusedArg(err), http.StatusFound)
	}
}

// landingRefusals: the refusals of a dialog's write (a page's rename or
// move, a folder's, a list's or a tag's change, an undo) that its landing
// alone knows (the names can't tell them again: renameAsk, folderMoveAsk,
// listAsk), by the code the door sends back to the dialog (refused=): a
// fixed list, said in fixed words, so a link puts no words of its own in a
// dialog. "pageunread" is of the look before an append (appendTarget), which
// may find the page again by the time the dialog is back. "erasing", "unread" and "away" are the store's own, said as it says them
// (landingRefusedSaid), which names no space.
var landingRefusals = map[string]error{"changed": pages.ErrMoveChangedMeanwhile,
	"erasing": storage.ErrSpaceErasing, "unread": storage.ErrSequenceUnread, "away": storage.ErrStoreAway,
	"listschanged": tasks.ErrListsChanged, "pageunread": errAppendUnread}

// errAppendUnread: the page to append to couldn't be looked at (appendTarget).
var errAppendUnread = errors.New("That page couldn't be read just now")

// landingRefusedCode: err's code in landingRefusals; "" for any other.
func landingRefusedCode(err error) string {
	for code, refused := range landingRefusals {
		if errors.Is(err, refused) {
			return code
		}
	}
	return ""
}

// landingRefusedArg: the query argument that sends err's code in
// landingRefusals back to a dialog ("&refused=changed"); "" for any other.
func landingRefusedArg(err error) string {
	if code := landingRefusedCode(err); code != "" {
		return "&refused=" + code
	}
	return ""
}

// landingRefusedSaid: the words of the code in landingRefusals a dialog
// was sent back with; "" for a code not on the list, or none.
func landingRefusedSaid(code string) string {
	if refused, ok := landingRefusals[code]; ok {
		return pagefiles.StoreAway(pagefiles.SequenceUnread(pagefiles.SpaceErasing(refused))).Error()
	}
	return ""
}

// comeback: what a dialog back from a refusal or a question says again:
// why its write was refused (Refused), what it would do, asked first (Ask),
// and the yes to that question its form sends (Confirm,
// shared.AskError.Confirm); each "" for none.
type comeback struct{ Refused, Ask, Confirm string }

// comebackOf: what a dialog says of err, its operation's check asked again
// of the names it came back with: the question, a yes to it being one to
// of, or the refusal. A refusal only the landing knew (code, the request's
// refused: landingRefusedSaid) is said beside a question, or where the
// check refuses nothing now. A check that failed is logged and said as the
// operation says it (writeFailed), which names nothing; the landing's
// refusal alone where there is one, which says what became of the write.
func comebackOf(err error, of, code string) comeback {
	if a := (*shared.AskError)(nil); errors.As(err, &a) {
		return comeback{Refused: landingRefusedSaid(code), Ask: a.Text(), Confirm: a.Confirm(of)}
	}
	if pe, ok := refusal.RefusalOf(err); ok {
		return comeback{Refused: pe.Text()}
	}
	c := comeback{Refused: landingRefusedSaid(code)}
	if err != nil {
		oplog.Logf("what a dialog came back with (%q) couldn't be checked: %v", of, err)
		if c.Refused == "" {
			c.Refused = wiki.MsgNothingChanged.With().String()
		}
	}
	return c
}

// quicknoteArg: the note a Move to wiki or Append route acts on
// (400 for another page, 404 for none).
func (sv *Server) quicknoteArg(w http.ResponseWriter, r *http.Request) (string, bool) {
	slug := r.PathValue("slug")
	if _, err := sv.wk.Pages.NotePath(userOf(r), slug); err != nil {
		pageFailed(w, r, err)
		return "", false
	}
	return slug, true
}

// promotePage moves a note into the wiki (the Move to wiki dialog),
// links to it following, with its own commit message.
func (sv *Server) promotePage(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	slug, ok := sv.quicknoteArg(w, r)
	if !ok {
		return
	}
	rawLink := strings.TrimSpace(r.PostFormValue("link_from"))
	folder, name, keepDate := r.PostFormValue("folder"), r.PostFormValue("name"), r.PostFormValue("keep_date") != ""
	date := ""
	if keepDate {
		date = sv.wk.Pages.NoteDate(slug)
	}
	to := place.PromotedSlug(folder, name, date, sv.wk.Pages.NoteFolder(userOf(r)))
	// A refusal and a question both go back with the name alone (and the
	// page to link from typed): the page view says them again from it
	// (promoteAsk), so no words of a request are shown in the dialog.
	back := mdtext.PathURL("page", slug) + "?promote_to=" + url.QueryEscape(to) + "&promote_link=" + url.QueryEscape(rawLink)
	linkSlug, ok := sv.linkFrom(userOf(r), slug, rawLink)
	if !ok {
		http.Redirect(w, r, back, http.StatusFound)
		return
	}
	// confirmed: the yes to the question the dialog put of that name, its
	// digest with it (asked again below, the dialog filled in with it).
	newSlug, _, err := sv.wk.Pages.MoveQuicknote(ph, userOf(r), slug, folder, name, keepDate, "", shared.ConfirmedDigest(r.PostFormValue("confirmed"), to))
	if _, err = pages.Partly(err); err != nil {
		if saidItself(w, err) {
			return
		}
		if _, refused := refusal.RefusalOf(err); refused || errors.As(err, new(*shared.AskError)) {
			// A refusal its landing alone knows goes back by its code
			// (landingRefusedArg), as a rename's does.
			http.Redirect(w, r, back+landingRefusedArg(err), http.StatusFound)
			return
		}
		writeFailed(w, r, err)
		return
	}
	// The page to link it from opens in the editor, the link to paste where
	// it belongs (js/pagemenu.js copied it on Move); a page linking to the
	// note already links here now: nothing to paste.
	// A text that can't be read is taken for one without the link: the
	// editor opens, which says so itself.
	if linkSlug != "" {
		text, _ := sv.wk.Pages.PageText(sv.newReq(r), linkSlug)
		if !pagefiles.PageLinkTargets(text, sv.wk.Pages.LinksFrom(linkSlug), sv.wk.Pages.Kinds)[newSlug] {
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
// in its dialog (raw; "" for none): its slug, "" for none. ok false where
// there is no such page user may change (or whether there is couldn't be
// told: no link is offered on a guess), or it is the note itself.
func (sv *Server) linkFrom(user access.Asker, slug, raw string) (linkSlug string, ok bool) {
	if raw == "" {
		return "", true
	}
	linkSlug = sv.wk.Pages.PageFromInput(user, raw)
	if linkSlug == "" || linkSlug == slug || !sv.wk.Access.CanWrite(user, linkSlug) {
		return "", false
	}
	if there, err := sv.wk.Pages.PageThere(nil, linkSlug); !there {
		if err != nil {
			oplog.Logf("whether %s is there to link from couldn't be told: %v", linkSlug, err)
		}
		return "", false
	}
	return linkSlug, true
}

// appendPage appends a note to a page as a section and deletes the
// note; links to the note point at that section, all in one commit (into
// another store, a move's two).
func (sv *Server) appendPage(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	slug, ok := sv.quicknoteArg(w, r)
	if !ok {
		return
	}
	raw, heading := strings.TrimSpace(r.PostFormValue("page")), r.PostFormValue("heading")
	// A refusal and a question both go back with the page and the heading
	// typed alone: the page view says them again from them (appendAsk), so
	// no words of a request are shown in the dialog.
	back := mdtext.PathURL("page", slug) + "?append_page=" + url.QueryEscape(raw) + "&append_heading=" + url.QueryEscape(heading)
	target, refused := sv.appendTarget(userOf(r), raw)
	if refused != nil {
		http.Redirect(w, r, back+landingRefusedArg(refused), http.StatusFound)
		return
	}
	// confirmed: the yes to the question the dialog put of that page, its
	// digest with it (asked again, the dialog filled in with it).
	anchor, _, _, err := sv.wk.Pages.AppendQuicknote(ph, userOf(r), slug, target, heading, "", shared.ConfirmedDigest(r.PostFormValue("confirmed"), target))
	if _, err = pages.Partly(err); err != nil {
		if saidItself(w, err) {
			return
		}
		if _, refused := refusal.RefusalOf(err); refused || errors.As(err, new(*shared.AskError)) {
			// A refusal its landing alone knows goes back by its code
			// (landingRefusedArg), as Move to wiki's does.
			http.Redirect(w, r, back+landingRefusedArg(err), http.StatusFound)
			return
		}
		writeFailed(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", target)+"#"+anchor, http.StatusFound)
}

// appendAsk: what Append to page's dialog says again (comebackOf) of the
// note slug appended to the page typed (raw) under heading, and of a
// landing's code (code), as promoteAsk does Move to wiki's: why it can't
// be, or into another space the question asked first. The page typed is in
// no sentence of its own: it stays in its field.
func (sv *Server) appendAsk(user access.Asker, slug, raw, heading, code string) comeback {
	target, refused := sv.appendTarget(user, raw)
	if refused != nil {
		return comeback{Refused: refused.Error()}
	}
	return comebackOf(sv.wk.Pages.CheckAppend(user, slug, target, heading, ""), target, code)
}

// appendTarget: the page typed (raw) in Append to page's dialog, "" for
// none typed, and why user can't append to it, nil where they can.
func (sv *Server) appendTarget(user access.Asker, raw string) (target string, refused error) {
	target = sv.wk.Pages.PageFromInput(user, raw)
	if target != "" && sv.wk.Access.ReadOnly(user, target) {
		return target, errors.New(sv.wk.Access.ReadOnlyWhy(user, target).String())
	}
	if raw == "" {
		return target, nil
	}
	if target == "" || !sv.wk.Access.CanWrite(user, target) {
		return target, errors.New("There is no page of that name")
	}
	if there, err := sv.wk.Pages.PageThere(nil, target); err != nil {
		oplog.Logf("whether %s is there to append to couldn't be told: %v", target, err)
		return target, errAppendUnread
	} else if !there {
		return target, errors.New("There is no page of that name")
	}
	return target, nil
}

func (sv *Server) deletePage(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if _, err := sv.wk.Pages.DeletePageOp(ph, userOf(r), slug, ""); err != nil {
		pageFailed(w, r, err)
		return
	}
	next := r.PostFormValue("next")
	if !isLocalPath(next) || leadsToPage(next, slug) {
		next = "/" // which knows the home of who asks (home)
	}
	http.Redirect(w, r, next, http.StatusFound)
}

// leadsToPage: the address next is the page slug's view or its editor,
// however its path is spelled (a "/" at its end, "//", "/./", "x/../", the
// page's file name with .md), or can't be read.
func leadsToPage(next, slug string) bool {
	u, err := url.Parse(next)
	if err != nil {
		return true
	}
	at := strings.TrimSuffix(path.Clean(u.Path), ".md")
	return at == "/page/"+slug || at == "/edit/"+slug
}

// apiPagesList: every page for the search modal's list, and the built-in
// ones: Tasks and Notes are modules (typing finds them); Changes and
// Deleted Pages are pinned to the top of the empty query's list (special).
// Where a page's links couldn't be counted the header says so (saySearchPart).
func (sv *Server) apiPagesList(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	listed, _, err := rq.ShownStats(sv.wk.Shared)
	if err != nil {
		serverError(w, r, err) // not a wiki without pages
		return
	}
	counts, unread := sv.wk.Pages.AllBacklinkCounts(rq)
	saySearchPart(w, unread != nil)
	pages := []M{}
	for _, p := range listed {
		if sv.wk.Pages.HiddenPage(rq, p.Slug) {
			continue
		}
		title := sv.wk.Pages.ListedTitle(rq, p)
		// Not hidden above: a private page is the user's own, a group's page one of the user's groups'.
		private, group, in := access.MarkedAs(sv.wk.Access.PlaceOf(p.Slug))
		space := ""
		if group != "" {
			space = sv.wk.Access.SpaceTitleTo(sv.wk.Access.PlaceOf(p.Slug), rq.Who()) // the 👥's tooltip names it by its title
		}
		pages = append(pages, M{"slug": p.Slug, "title": title, "links": counts[p.Slug], "private": private,
			"group": group, "space": space, "in": in, // the search modal's Where
			"note":  sv.wk.Access.IsQuicknote(p.Slug), // the search modal's Notes filter
			"mtime": p.Mtime.Unix(), "created": sv.wk.Pages.FmtDate(p.Created), "edited": sv.wk.Pages.FmtDate(p.Mtime)})
	}
	sort.SliceStable(pages, func(i, j int) bool {
		return strings.ToLower(pages[i]["title"].(string)) < strings.ToLower(pages[j]["title"].(string))
	})
	if rq.User.Name == store.Visitor {
		// A public wiki's visitor: the pages, not the views that need an account.
		writeJSON(w, http.StatusOK, pages)
		return
	}
	out := []M{}
	if sv.wk.Store.Cfg.Caps.History {
		out = append(out,
			M{"slug": "/changes", "title": "Changes", "href": "/changes", "links": 0, "mtime": 0, "builtin": true, "special": true},
			M{"slug": "_deleted", "title": "Deleted Pages", "links": 0, "mtime": 0, "builtin": true, "special": true})
	}
	out = append(out, pages...)
	out = append(out,
		M{"slug": "/tasks", "title": "Tasks", "href": "/tasks", "links": 0, "mtime": 0, "builtin": true},
		M{"slug": "/notes", "title": "Notes", "href": "/notes", "links": 0, "mtime": 0, "builtin": true},
		M{"slug": "/help", "title": "Help", "href": "/help", "links": 0, "mtime": 0, "builtin": true})
	if !sv.wk.Access.ChangesNothing(rq.User) {
		// Found by typing, as Help is: the one way to Import pages.
		out = append(out, M{"slug": "/import", "title": "Import pages", "href": "/import", "links": 0, "mtime": 0, "builtin": true})
	}
	writeJSON(w, http.StatusOK, out)
}
