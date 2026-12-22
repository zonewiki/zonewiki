// The folder view (docs/spec/navigation.md, The folder view): GET
// /folder/<path> lists a folder's subfolders and pages as its asker finds
// them (wiki.ListFolder), and the breadcrumb's folders lead to it.

package web

import (
	"crypto/hmac"
	"errors"
	"html/template"
	"net/http"
	"path"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// folderURL: the folder view of folder ("" the wiki's top), the route GET
// /folder/{path...}.
func folderURL(folder string) string { return mdtext.PathURL("folder", folder) }

// folderView: what templates/folder.html shows.
type folderView struct {
	view
	BreadcrumbHTML template.HTML
	Folder         string // "" the wiki's top
	Folders        []folderRow
	Pages          []folderPageRow
	ByEdit         bool
	Sort           string      // the query the links to subfolders keep: "" or "?sort=edited"
	NewHref        string      // New page here, where the asker writes; "" elsewhere
	Label, Sign    string      // what it is called, its last crumb's; Sign a place's own folder's (PlaceCrumb), "" else
	Move           *folderMove // Move folder…, where the asker writes; nil elsewhere
	OldCopy        string      // after a move across stores that kept the old copy (oldCopyNote); "" else
	Emptied        string      // after a move of all of a private space: what is said of it to its mover (moveSaid); "" else
}

// folderMove: the Move folder… dialog (folderMoveAsk): the spaces it
// offers, the one chosen and the folder's path in it, and, put again of
// the folder a move went back with (?move_to=), its refusal or its
// question and the yes to it; a refusal only the landing knew by its code
// (?refused=, landingRefusedSaid).
type folderMove struct {
	Targets             []access.FolderTarget
	Space, Path         string
	Error, Ask, Confirm string
}

// folderRow: a subfolder as the view shows it, with its count in words.
type folderRow struct{ Name, Href, Count string }

// folderPageRow: a page as the view shows it, with the day of its last edit.
type folderPageRow struct{ Slug, Title, Summary, Edited string }

// folderPage: GET /folder/<path>: the folder's subfolders, each with how
// many pages its asker finds in it, then its pages (its index first),
// by name or by last edit (?sort=edited), and New page here where they
// write. A folder they find nothing in answers as one that isn't
// (folderNotThere).
func (sv *Server) folderPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	folder := r.PathValue("path")
	byEdit := r.URL.Query().Get("sort") == "edited"
	list, ok := sv.wk.Pages.ListFolder(rq, folder, wiki.FolderAsk{ByEdit: byEdit})
	if !ok {
		sv.folderNotThere(w, r, rq, folder)
		return
	}
	sv.rememberSpace(w, r, rq.Who(), sv.wk.Access.PlaceIn(folder)) // the place of what is in it, as PlaceAt asks
	v := &folderView{Folder: folder, ByEdit: byEdit, OldCopy: sv.oldCopyNote(rq, r.URL.Query()), Emptied: sv.moveSaid(rq, folder, r.URL.Query().Get("said"))}
	for _, p := range list.Pages {
		v.Pages = append(v.Pages, folderPageRow{p.Slug, p.Title, p.Summary, sv.wk.Pages.FmtDate(p.Edited)})
	}
	if byEdit {
		v.Sort = "?sort=edited"
	}
	for _, f := range list.Folders {
		count := store.Itoa(f.Pages) + " pages"
		if f.Pages == 1 {
			count = "1 page"
		}
		v.Folders = append(v.Folders, folderRow{Name: f.Name, Href: folderURL(f.Path) + v.Sort, Count: count})
	}
	if sv.wk.Access.MayMakePageIn(rq.User, folder) {
		v.NewHref = "/new"
		if folder != "" {
			v.NewHref += "?in=" + quote(folder)
		}
		// Not in sharing mode: the question, the assistant's words, names
		// the folder's first page A–Z, a noshare one the view hides too.
		if !rq.Sharing {
			v.Move = sv.folderMoveAsk(rq.Who(), folder, r.URL.Query()["move_to"], r.URL.Query().Get("refused"))
		}
	}
	crumbs := sv.folderCrumbs(rq, folder)
	if len(crumbs) == 0 { // the top, for one outside the main space who finds a page there
		crumbs = []access.Crumb{{Label: sv.wk.Access.MainLabel(rq.User)}}
	}
	here := &crumbs[len(crumbs)-1]
	here.Href = ""
	v.Label, v.Sign = here.Label, here.Sign
	v.BreadcrumbHTML = sv.breadcrumb(rq, crumbs, "folder:"+folder, true, v.Label, "")
	title := v.Label // the window's, text alone
	if v.Sign != "" {
		title = access.SignedText(sv.wk.Access.PlaceIn(folder), title)
	}
	sv.page(w, rq, http.StatusOK, "folder.html", title, shell{}, v)
}

// folderNotThere answers the view of a folder its asker finds nothing in:
// at an address from before the wiki's format, by where it is now
// (Pages.FolderMovedTo); where what they see there couldn't all be listed,
// an error (not in sharing mode, which would tell of a folder it hides);
// else 404. The error comes first only where the name may be a folder's
// now: any other lies in no space, so every place they see is listed for
// it, and one that can't be read says nothing of the folder.
func (sv *Server) folderNotThere(w http.ResponseWriter, r *http.Request, rq *shared.Req, folder string) {
	to, moved := sv.wk.Pages.FolderMovedTo(rq, folder)
	if !moved || mayBeNamed(sv.wk.Access.FolderNameFor(rq.User, folder)) {
		if _, err := sv.wk.Access.SeenPagesStrict(rq.Who(), folder); err != nil && !rq.Sharing {
			serverError(w, r, err)
			return
		}
	}
	if moved {
		redirectOld(w, r, "folder", to)
		return
	}
	http.NotFound(w, r)
}

// folderCrumbs: the crumbs of the folder dir ("" or "." the wiki's top)
// and of the folders it is in, each leading to its folder view. In a
// private or a space's folder the place's crumb (PlaceCrumb) comes first,
// for the names of the place's folder, so such a folder is never taken
// for one of the wiki's; in the main space, for who is in it, its top
// (MainLabel, as the top's own view is named), so a page at the top has
// a way to a folder view too.
func (sv *Server) folderCrumbs(rq *shared.Req, dir string) []access.Crumb {
	if dir == "." {
		dir = ""
	}
	var crumbs []access.Crumb
	own := "" // the place's folder, whose names its crumb stands for
	if p := sv.wk.Access.PlaceIn(dir); p.Shared() && sv.wk.Access.Sees(p, rq.Who()) {
		own = sv.wk.Store.Layout().MainFolder()
		crumbs = append(crumbs, access.Crumb{Label: sv.wk.Access.MainLabel(rq.User), Href: folderURL(own)})
	} else if c, ok := sv.wk.Access.PlaceCrumb(p, rq.Who()); ok && sv.wk.Store.Layout().LinkedFolder(p) != "" {
		own = sv.wk.Store.Layout().LinkedFolder(p)
		c.Href = folderURL(own)
		crumbs = append(crumbs, c)
	}
	if dir == own {
		return crumbs
	}
	parts, first := strings.Split(dir, "/"), 0
	if own != "" {
		first = strings.Count(own, "/") + 1
	}
	for i := first; i < len(parts); i++ {
		crumbs = append(crumbs, access.Crumb{Label: mdtext.TitleWords(strings.ReplaceAll(parts[i], "-", " ")),
			Href: folderURL(strings.Join(parts[:i+1], "/")), Folder: true})
	}
	return crumbs
}

// newPageFolder: the folder ?in= names on /new, where the asker may make a
// page in it and finds it (ListFolder); "" for any other, which the form
// then doesn't name.
func (sv *Server) newPageFolder(rq *shared.Req, in string) string {
	if in == "" || sv.wk.Store.Layout().Slug(in) != in || path.Clean(in) != in || !sv.wk.Access.MayMakePageIn(rq.User, in) {
		return ""
	}
	if _, ok := sv.wk.Pages.ListFolder(rq, in, wiki.FolderAsk{}); !ok {
		return ""
	}
	return in
}

// folderMoveAsk: the folder view's Move folder… for folder, nil where it
// is no folder of a space but the space's own (the wiki's top, a space's
// folder; the asker's own private space's is one to move), a folder of no
// one's or the asker writes in no space. to: the folder a move went back
// with (moveFolderRoute), its values in the query; its refusal or question
// is put again from it (CheckFolderMove, as renameAsk does a page's), the
// dialog open with the space it lies in chosen; an empty one too (no folder
// given: the operation's refusal). Without to, or with one in no space
// offered, the folder's own space and path; of a private space's own folder, which can't move into itself, the
// space's name in the personal space, which no one new sees.
func (sv *Server) folderMoveAsk(user access.Asker, folder string, tos []string, refused string) *folderMove {
	own, kept := sv.wk.Store.Layout().Folder(sv.wk.Access.PlaceIn(folder))
	if !kept {
		return nil // no one's: no space it lies in, never the main space
	}
	targets := sv.wk.Access.FolderTargets(user)
	if sv.wk.Access.SpaceTop(user, folder) || len(targets) == 0 {
		return nil
	}
	m := &folderMove{Targets: targets, Space: own, Path: strings.TrimPrefix(folder, own+"/")}
	if own == folder {
		m.Targets = slices.DeleteFunc(targets, func(t access.FolderTarget) bool { return t.Folder == own })
		m.Space, m.Path = sv.wk.Access.PrivateFolder(user), path.Base(folder)
	}
	if len(tos) == 0 || tos[0] == folder {
		return m
	}
	to := tos[0]
	offered := false              // else the dialog keeps what it opens with, never no space chosen (a browser sends the first)
	for _, t := range m.Targets { // the longest folder it lies in, or a space's top (no path)
		if rest, in := strings.CutPrefix(to+"/", t.Folder+"/"); in && t.Folder != "" {
			m.Space, m.Path, offered = t.Folder, strings.TrimSuffix(rest, "/"), true
		}
	}
	_, err := sv.wk.Pages.CheckFolderMove(user, folder, to, "")
	if a := (*shared.AskError)(nil); errors.As(err, &a) {
		if offered { // a yes is to what the form holds
			m.Ask, m.Confirm = a.Text(), a.Confirm(to)
		}
	} else if pe, ok := refusal.RefusalOf(err); ok {
		m.Error = pe.Text()
	}
	if m.Error == "" {
		m.Error = landingRefusedSaid(refused)
	}
	return m
}

// moveFolderRoute: POST /move-folder/<path>, Move folder…: the folder's
// pages to the path given in the space chosen, by the assistant's folder
// move (MoveFolderOp), which judges each page where it is and where it
// lands and asks first of a move to other people. A question or a refusal
// goes back to the folder view with the folder asked of alone, where the
// dialog says it again (folderMoveAsk), so no words of a request are shown
// as the wiki's; confirmed: the yes to the question it put, its digest
// with it, so a question changed since asks again. A space's own folder,
// which the view doesn't offer (but the asker's own private space's), is a
// bad request. Nothing in sharing mode.
func (sv *Server) moveFolderRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	folder := r.PathValue("path")
	// Sharing mode: refused before anything is asked, as Tell is, since the
	// question names the folder's first page, a noshare one too.
	if sharingOn(r) {
		http.NotFound(w, r)
		return
	}
	if sv.wk.Access.SpaceTop(userOf(r), folder) {
		badRequestPage(w)
		return
	}
	// The path typed, in the space chosen, as the layout slugs it (as /new
	// does with in): one it slugs to nothing (a climb, x/../g, or "!!!",
	// the space's top) is refused in words, never slugged into another
	// folder (x/g).
	space, typed := r.PostFormValue("space"), strings.Trim(r.PostFormValue("path"), " /")
	to := sv.wk.Store.Layout().Slug(space + "/" + typed)
	if typed != "" && (to == "" || to == sv.wk.Store.Layout().Slug(space)) {
		sv.nameUnusablePage(w, typed)
		return
	}
	if to == sv.wk.Store.Layout().MainFolder() {
		to = "" // the main space's top, however named: the operation's refusal of no folder
	}
	moves, _, _, err := sv.wk.Pages.MoveFolderOp(ph, userOf(r), folder, to, "", shared.ConfirmedDigest(r.PostFormValue("confirmed"), to))
	back := folderURL(folder) + "?move_to=" + quote(to)
	if errors.As(err, new(*shared.AskError)) {
		http.Redirect(w, r, back, http.StatusFound)
		return
	}
	oldCopy := oldCopyQuery(err)
	if _, err = pages.Partly(err); err != nil {
		switch pe, ok := refusal.RefusalOf(err); {
		case !ok:
			writeFailed(w, r, err)
		case pe.Kind == refusal.RefusedNotFound || pe.Kind == refusal.RefusedReadOnly:
			pageFailed(w, r, err)
		case pe.Kind == refusal.RefusedUnchanged:
			http.Redirect(w, r, folderURL(folder), http.StatusFound)
		default:
			http.Redirect(w, r, back+landingRefusedArg(err), http.StatusFound)
		}
		return
	}
	http.Redirect(w, r, folderURL(to)+withSaid(oldCopy, sv.moveSaidCode(userOf(r), to, sv.wk.Pages.EmptiedSpace(userOf(r), folder, moves))), http.StatusFound)
}

// moveSaidCode: the code a move of all of a private space's pages goes on
// to the folder to with, where kind (pages.EmptiedSpace) is said to user,
// its mover, alone (moveSaid): signed for them and to, so that the address,
// passed on, says nothing of where the pages came from. "" for no kind.
func (sv *Server) moveSaidCode(user access.Asker, to, kind string) string {
	if kind == "" {
		return ""
	}
	return sv.sign("emptied:" + kind + ":" + user.Name + ":" + to)[:16]
}

// moveSaid: what code (?said=) says on folder's view, in fixed words
// (pages.EmptiedSpaceSaid): only to the mover it was made for
// (moveSaidCode), and never in sharing mode; "" for any other.
func (sv *Server) moveSaid(rq *shared.Req, folder, code string) string {
	if rq.Sharing {
		return ""
	}
	for _, kind := range []string{"space", "home"} {
		if hmac.Equal([]byte(code), []byte(sv.moveSaidCode(rq.Who(), folder, kind))) {
			return pages.EmptiedSpaceSaid(kind)
		}
	}
	return ""
}

// withSaid: the query a folder's move goes on with (oldCopyQuery's or
// ""), code added (moveSaidCode's or "").
func withSaid(query, code string) string {
	switch {
	case code == "":
		return query
	case query == "":
		return "?said=" + code
	}
	return query + "&said=" + code
}
