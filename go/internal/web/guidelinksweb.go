// Where people find the guides (Guides in docs/spec/users.md): the user
// menu's Wiki guide (wikiGuideLink), a space's own folder view
// (spaceGuideOf), and for who writes them the Admin page's Wiki tab
// (wikiGuideKept) and Manage… on Spaces (spacesGuides). What a guide is and
// who writes it are access's guidepages.go; the changes proposed to one
// guideproposalsweb.go's.

package web

import (
	"path"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// folderGuideName: the page Write one makes as a space's guide.
const folderGuideName = "AGENTS"

// guidePageLink: a guide there is; Name: its page's own name. Unread: its
// text can't be read, so there is nothing to edit.
type guidePageLink struct {
	Slug, Name string
	Unread     bool
}

// guidesKept: the guides at the top of a folder, for who writes them
// (guides_kept): each to edit, or where there is none Write, the page to
// make. Unread: which there are can't be told, never shown as none. MayWrite:
// they may be changed by who is shown them; else they are only named. Named:
// Edit says which page it opens, also where there is one alone.
type guidesKept struct {
	Pages    []guidePageLink
	Write    string
	Unread   bool
	MayWrite bool
	Named    bool
	Waits    guideWaitsView
}

// wikiGuideLink: the wiki's guide as the user menu's Wiki guide leads to it:
// for a signed-in user where there is one, or where that can't be told
// (WikiGuideMayBe, from memory: it is asked with every page shown); else "".
func (sv *Server) wikiGuideLink(rq *shared.Req) string {
	if rq.User.Name == "" || rq.User.Name == store.Visitor || !sv.wk.News.WikiGuideMayBe(rq) {
		return ""
	}
	return access.WikiGuideSlug()
}

// guidesAt: the guides directly in folder (GuidesIn), write the page to
// make where there is none. Each is read, so that one that can't be is said
// to be there.
func (sv *Server) guidesAt(folder, write string) (g guidesKept) {
	slugs, err := sv.wk.Pages.GuidesIn(folder)
	if err != nil {
		oplog.Logf("the guides in %s can't be listed: %v", folder, err)
		return guidesKept{Unread: true}
	}
	for _, slug := range slugs {
		_, there, err := sv.wk.Pages.GuideText(slug)
		if err != nil {
			oplog.Logf("the guide %s can't be read: %v", slug, err)
		}
		if there || err != nil {
			g.Pages = append(g.Pages, guidePageLink{slug, path.Base(slug), err != nil})
		}
	}
	if len(g.Pages) == 0 {
		g.Write = write
	}
	return g
}

// guidesWaiting: whether a change waits for rq's user of a guide of each
// place (guideWaitsView), from one reading of the proposals.
func (sv *Server) guidesWaiting(rq *shared.Req) func(place.Place) guideWaitsView {
	waiting, unread, err := sv.wk.Pages.WaitingGuides(rq.User)
	if err != nil {
		oplog.Logf("whether changes of guides wait can't be told: %v", err)
		return func(place.Place) guideWaitsView { return guideWaitsView{Unread: true} }
	}
	waits := map[place.Place]bool{}
	for _, w := range waiting {
		waits[sv.wk.Access.PlaceOf(w.Page)] = true
	}
	for _, w := range unread {
		waits[sv.wk.Access.PlaceOf(w.Page)] = true
	}
	return func(p place.Place) guideWaitsView { return guideWaitsView{Waits: waits[p]} }
}

// wikiGuideKept: the wiki's guide on the Admin page's Wiki tab, and that a
// change of it waits (not in sharing mode, as guideWaits). While the page
// wiki-guide isn't there, which the user menu leads to, it is offered to
// write, and an AGENTS or a CLAUDE there is named.
func (sv *Server) wikiGuideKept(rq *shared.Req) guidesKept {
	guide := access.WikiGuideSlug()
	g := sv.guidesAt(place.MainFolder(), guide)
	if g.MayWrite = sv.wk.Access.CanWrite(rq.User, guide); g.MayWrite && !rq.Sharing {
		g.Waits = sv.guidesWaiting(rq)(sv.wk.Access.PlaceOf(guide))
	}
	if g.MayWrite && !g.Unread && !slices.ContainsFunc(g.Pages, func(p guidePageLink) bool { return p.Slug == guide }) {
		g.Named, g.Write = true, guide
	}
	return g
}

// spacesGuides gives each space of rows whose guides rq's user writes its
// guide, for its Manage…, and that a change of one of its guides, in any of
// its folders, waits. Who manages a space but doesn't write its guides (an
// admin who isn't its owner) gets nothing, nor does anyone of an archived
// one. The main space's row has only the change that waits: the guides at
// its top are the wiki's. Nothing in sharing mode, as its share links.
func (sv *Server) spacesGuides(rq *shared.Req, rows []spaceRow) {
	if rq.Sharing {
		return
	}
	var waiting func(place.Place) guideWaitsView
	for i := range rows {
		p := place.Everyone()
		if !rows[i].Main {
			p = sv.wk.Access.PlaceIn(rows[i].Name)
		}
		folder, ok := p.Folder()
		// Asked of a folder's guide: by its place alone, there or not, and in
		// the main space too, where one at the top is the wiki's.
		if !ok || !sv.wk.Access.CanWrite(rq.User, path.Join(folder, "pages", folderGuideName)) {
			continue
		}
		if waiting == nil {
			waiting = sv.guidesWaiting(rq)
		}
		g := guidesKept{}
		if !rows[i].Main {
			g = sv.guidesAt(folder, path.Join(folder, folderGuideName))
		}
		g.MayWrite, g.Waits = true, waiting(p)
		rows[i].Guides = &g
	}
}

// spaceGuideView: the line of a space's own folder view that leads to its
// guide. Wiki: the main space's, whose guides are the wiki's.
type spaceGuideView struct {
	Pages  []guidePageLink
	Wiki   bool
	Unread bool // whether there is one can't be told
}

// spaceGuideOf: the guides of the space whose own folder folder is, for who
// is in it; nil where there is none, for anyone else, a visitor too, of a
// private space and any other folder, and in sharing mode, where one may be
// a page not for sharing.
func (sv *Server) spaceGuideOf(rq *shared.Req, folder string) *spaceGuideView {
	p := sv.wk.Access.PlaceIn(folder)
	own, ok := p.Folder()
	if rq.Sharing || !ok || own != folder || p.Personal() || rq.User.Name == store.Visitor || !sv.wk.Access.Sees(p, rq.Who()) {
		return nil
	}
	v := &spaceGuideView{Wiki: p.Shared()}
	slugs, err := sv.wk.Pages.GuidesIn(folder)
	if err != nil {
		oplog.Logf("the guides in %s can't be listed: %v", folder, err)
		v.Unread = true
		return v
	}
	for _, slug := range slugs {
		if sv.wk.Access.CanSee(rq.Who(), slug) {
			v.Pages = append(v.Pages, guidePageLink{Slug: slug, Name: path.Base(slug)})
		}
	}
	if len(v.Pages) == 0 {
		return nil
	}
	return v
}
