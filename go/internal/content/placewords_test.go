package content

import (
	"path/filepath"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// placeAnswers: what a place answers, each question of place in place.go,
// membership.go and access.go
// that code outside the access code asks, every function of placewords.go
// that takes a place (PageSeenBy and PageMark, which take a slug, are
// TestWhoSeesAPageInWords'), and the uploads' paths, for one asker where
// the answer is theirs (PlaceCrumb).
type placeAnswers struct {
	personal, forMembers   bool
	author                 string
	listsOwner             access.Owner
	from                   string // access.NewFrom
	home                   string
	uploads                string // "": it keeps none
	indexName              string
	who, opens, name, icon string
	mark                   [2]string
	private                bool // access.MarkedAs
	group                  string
	linkClass, linkTitle   string
	label                  string       // FolderLabel of the folder dir
	crumb                  access.Crumb // PlaceCrumb's; Label "": none
	homeText               string
	uploadRel, uploadURL   string
	uploadDir              string // relative to the wiki
}

func answersOf(cn *Content, p place.Place, user access.Asker, dir string) placeAnswers {
	a := placeAnswers{personal: p.Personal(), forMembers: p.ForMembers(), author: p.Author(), listsOwner: p.ListsOwner(),
		from: access.NewFrom(p), home: p.Home(), indexName: p.IndexName(), who: cn.PlaceWho(p).String(), opens: cn.WhoOpens(p),
		name: access.PlaceName(p), icon: access.PlaceIcon(p), label: cn.FolderLabel(p, dir), homeText: access.HomeText(p),
		uploadRel: pagefiles.UploadRel(p, "a b.png"), uploadURL: pagefiles.UploadURL(p, "a b.png")}
	if folder, ok := p.Uploads(); ok {
		a.uploads = folder
	}
	a.mark[0], a.mark[1] = cn.PlaceMark(p)
	a.private, a.group, _ = access.MarkedAs(p)
	a.linkClass, a.linkTitle = access.LinkMark(p)
	if c, ok := cn.PlaceCrumb(p, user); ok {
		a.crumb = c
	}
	if d := cn.UploadDir(p); d != "" {
		rel, _ := filepath.Rel(cn.Cfg.Data, d)
		a.uploadDir = filepath.ToSlash(rel)
	}
	return a
}
