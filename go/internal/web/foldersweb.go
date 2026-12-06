// The folder view (docs/spec/navigation.md, The folder view): GET
// /folder/<path> lists a folder's subfolders and pages as its asker finds
// them (wiki.ListFolder), and the breadcrumb's folders lead to it.

package web

import (
	"errors"
	"html/template"
	"net/http"
	"path"
	"strings"
	"zonewiki/internal/mdtext"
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
	Move           *folderMove // Move folder…, where the asker writes; nil elsewhere
}

// folderMove: the Move folder… dialog (folderMoveAsk): the spaces it
// offers, the one chosen and the folder's path in it, and, put again of
// the folder a move went back with (?move_to=), its refusal or its
// question and the yes to it.
type folderMove struct {
	Targets             []wiki.FolderTarget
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
// write. A folder they find nothing in answers as one that isn't: 404.
func (sv *Server) folderPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	folder := r.PathValue("path")
	byEdit := r.URL.Query().Get("sort") == "edited"
	list, ok := sv.wk.ListFolder(rq, folder, wiki.FolderAsk{ByEdit: byEdit})
	if !ok {
		http.NotFound(w, r)
		return
	}
	sv.rememberSpace(w, r, rq.Who(), sv.wk.PlaceOf(folder+"/x")) // the place of what is in it, as PlaceAt asks
	v := &folderView{Folder: folder, ByEdit: byEdit}
	for _, p := range list.Pages {
		v.Pages = append(v.Pages, folderPageRow{p.Slug, p.Title, p.Summary, sv.wk.FmtDate(p.Edited)})
	}
	if byEdit {
		v.Sort = "?sort=edited"
	}
	for _, f := range list.Folders {
		count := wiki.Itoa(f.Pages) + " pages"
		if f.Pages == 1 {
			count = "1 page"
		}
		v.Folders = append(v.Folders, folderRow{Name: f.Name, Href: folderURL(f.Path) + v.Sort, Count: count})
	}
	if sv.wk.MayMakePageIn(rq.User, folder) {
		v.NewHref = "/new"
		if folder != "" {
			v.NewHref += "?in=" + quote(folder)
		}
		// Not in sharing mode: the question, the assistant's words, names
		// the folder's first page A–Z, a noshare one the view hides too.
		if !rq.Sharing {
			v.Move = sv.folderMoveAsk(rq.Who(), folder, r.URL.Query()["move_to"])
		}
	}
	crumbs := sv.folderCrumbs(rq, folder)
	if len(crumbs) == 0 {
		crumbs = []wiki.Crumb{{Label: sv.wk.MainLabel(rq.User)}}
	}
	crumbs[len(crumbs)-1].Href = ""
	title := crumbs[len(crumbs)-1].Label
	v.BreadcrumbHTML = sv.breadcrumb(rq, crumbs, "folder:"+folder, true, title, "")
	sv.page(w, rq, http.StatusOK, "folder.html", title, shell{}, v)
}

// folderCrumbs: the crumbs of the folder dir ("" the wiki's top: none)
// and of the folders it is in, each leading to its folder view. In a
// private or a space's folder the place's crumb (PlaceCrumb) comes first,
// for the names of the place's folder, so such a folder is never taken
// for one of the wiki's.
func (sv *Server) folderCrumbs(rq *wiki.Req, dir string) []wiki.Crumb {
	if dir == "" || dir == "." {
		return nil
	}
	parts := strings.Split(dir, "/")
	var crumbs []wiki.Crumb
	first := 0
	if rq != nil {
		if p := sv.wk.PlaceOf(dir + "/x"); p.Folder() != "" {
			if c, ok := sv.wk.PlaceCrumb(p, rq.Who()); ok {
				c.Href = folderURL(p.Folder())
				crumbs, first = append(crumbs, c), strings.Count(p.Folder(), "/")+1 // the place's folder's names
			}
		}
	}
	for i := first; i < len(parts); i++ {
		crumbs = append(crumbs, wiki.Crumb{Label: mdtext.TitleWords(strings.ReplaceAll(parts[i], "-", " ")),
			Href: folderURL(strings.Join(parts[:i+1], "/"))})
	}
	return crumbs
}

// newPageFolder: the folder ?in= names on /new, where the asker may make a
// page in it and finds it (ListFolder); "" for any other, which the form
// then doesn't name.
func (sv *Server) newPageFolder(rq *wiki.Req, in string) string {
	if in == "" || mdtext.ToSlug(in) != in || path.Clean(in) != in || !sv.wk.MayMakePageIn(rq.User, in) {
		return ""
	}
	if _, ok := sv.wk.ListFolder(rq, in, wiki.FolderAsk{}); !ok {
		return ""
	}
	return in
}

// folderMoveAsk: the folder view's Move folder… for folder, nil where it
// is no folder of a space but the space's own (the wiki's top, a space's
// folder) or the asker writes in no space. to: the folder a move went back
// with (moveFolderRoute), its values in the query; its refusal or question
// is put again from it (CheckFolderMove, as renameAsk does a page's), the
// dialog open with the space it lies in chosen; an empty one too (no folder
// given: the operation's refusal). Without to, the folder's own space and
// path.
func (sv *Server) folderMoveAsk(user wiki.Asker, folder string, tos []string) *folderMove {
	own := sv.wk.PlaceOf(folder + "/x").Folder()
	targets := sv.wk.FolderTargets(user)
	if folder == own || len(targets) == 0 {
		return nil
	}
	m := &folderMove{Targets: targets, Space: own, Path: strings.TrimPrefix(folder, own+"/")}
	if len(tos) == 0 || tos[0] == folder {
		return m
	}
	to := tos[0]
	m.Space, m.Path = "", to
	for _, t := range targets { // the longest folder it lies in: a space's, else the main one
		if rest, in := strings.CutPrefix(to, t.Folder+"/"); in && t.Folder != "" {
			m.Space, m.Path = t.Folder, rest
		}
	}
	_, err := sv.wk.CheckFolderMove(user, folder, to, "")
	if a := (*wiki.AskError)(nil); errors.As(err, &a) {
		m.Ask, m.Confirm = a.Text(), a.Confirm(to)
	} else if pe, ok := wiki.RefusalOf(err); ok {
		m.Error = pe.Text()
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
// which the view doesn't offer, is a bad request. Nothing in sharing mode.
func (sv *Server) moveFolderRoute(w http.ResponseWriter, r *http.Request) {
	folder := r.PathValue("path")
	// Sharing mode: refused before anything is asked, as Tell is, since the
	// question names the folder's first page, a noshare one too.
	if sharingOn(r) {
		http.NotFound(w, r)
		return
	}
	if spaceTop(folder) {
		badRequestPage(w)
		return
	}
	to := path.Join(r.PostFormValue("space"), mdtext.ToSlug(strings.Trim(r.PostFormValue("path"), " /")))
	_, _, _, err := sv.wk.MoveFolderOp(userOf(r), folder, to, "", wiki.ConfirmedDigest(r.PostFormValue("confirmed"), to))
	back := folderURL(folder) + "?move_to=" + quote(to)
	if errors.As(err, new(*wiki.AskError)) {
		http.Redirect(w, r, back, http.StatusFound)
		return
	}
	if _, err = wiki.Partly(err); err != nil {
		switch pe, ok := wiki.RefusalOf(err); {
		case !ok || pe.Kind == wiki.RefusedNotFound || pe.Kind == wiki.RefusedReadOnly:
			pageFailed(w, r, err)
		case pe.Kind == wiki.RefusedUnchanged:
			http.Redirect(w, r, folderURL(folder), http.StatusFound)
		default:
			http.Redirect(w, r, back, http.StatusFound)
		}
		return
	}
	http.Redirect(w, r, folderURL(to), http.StatusFound)
}

// spaceTop: folder is a space's own folder, which the view doesn't offer
// (its home page among its pages), or one above it: the wiki's top,
// spaces, spaces/<name>, spaces/~ and spaces/~/<name>, in any case. By its
// names alone, not by PlaceOf, which takes spaces/~/<name> for no one's
// where no user has that name: so a POST is answered alike whether the
// space or user is there or not.
func spaceTop(folder string) bool {
	parts := strings.Split(strings.ToLower(folder), "/")
	if parts[0] != wiki.SpacesDir {
		return folder == ""
	}
	return len(parts) <= 2 || len(parts) == 3 && parts[1] == "~"
}
