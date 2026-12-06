// The folder view (docs/spec/navigation.md, The folder view): GET
// /folder/<path> lists a folder's subfolders and pages as its asker finds
// them (wiki.ListFolder), and the breadcrumb's folders lead to it.

package web

import (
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
	Sort           string // the query the links to subfolders keep: "" or "?sort=edited"
	NewHref        string // New page here, where the asker writes; "" elsewhere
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
