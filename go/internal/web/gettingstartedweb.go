// Getting started in the browser (Getting started in docs/spec/routes.md):
// the panel on an empty home page, to whoever may write it (an admin's
// private home while nobody is in the main space: StartHome), and Add example
// pages (POST /example-pages), which writes them (gettingstarted.go). A
// new space's offer to import pages into it is the wiki's SpaceImport.

package web

import (
	"net/http"
	"strings"

	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

func (sv *Server) gettingStartedRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /example-pages", sv.writesPages(sv.examplePagesRoute))
}

// gettingStartedView: the panel on an empty home page (view.html).
type gettingStartedView struct {
	Private  bool // on the user's private home: its own words, the main space to add
	Examples bool // the example pages aren't there yet: offer them
	Invite   bool // an admin of a wiki with users: Invite people
}

// gettingStarted: the panel for rq on the page slug with content, nil
// when it isn't shown: only the home StartHome names, only while it holds
// nothing below its title (frontmatter aside; the private one, nothing but
// what Zonewiki wrote there), only to who may change it, never
// in sharing mode.
func (sv *Server) gettingStarted(rq *shared.Req, slug, content string) *gettingStartedView {
	if slug != sv.wk.StartHome(rq.User) || rq.Sharing || rq.User.Name == store.Visitor || !sv.wk.Access.CanWrite(rq.User, slug) {
		return nil
	}
	private := slug != place.Everyone().Home()
	_, body := mdtext.ParseFrontmatter(content)
	if text := belowTitle(body); text != "" && !(private && text == belowTitle(access.PrivateHomeText("Private"))) {
		return nil
	}
	s := sv.wk.Store.Settings()
	// Offered where the store says the examples' index isn't there; not
	// where it couldn't tell (a second set would go over the first).
	there, err := sv.wk.Pages.PageThere(rq, wiki.ExamplesIndex(slug))
	return &gettingStartedView{
		Private:  private,
		Examples: err == nil && !there && sv.wk.Access.CanWrite(rq.User, wiki.ExamplesIndex(slug)),
		Invite:   s.IsAdmin(rq.User.Name),
	}
}

// belowTitle: what a page's body says below its title, trimmed.
func belowTitle(body string) string { return strings.TrimSpace(mdtext.StripH1(body)) }

// examplePagesRoute: Add example pages, then their index. Example pages
// there already (a second click, another tab) open as they are. The form
// says which home it was on (for, as /import's): one sent from the private
// home writes there whoever is in the main space by now, never in it.
func (sv *Server) examplePagesRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	home := place.Everyone().Home()
	if r.PostFormValue("for") != "" {
		home = sv.wk.Access.PrivateSpaceHome(userOf(r), "")
	}
	index := wiki.ExamplesIndex(home)
	there, ok := sv.pageThere(w, r, nil, index)
	if !ok {
		return
	}
	if !there {
		if err := sv.wk.ExamplePagesOp(ph, userOf(r), home); err != nil {
			pageFailed(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("page", index), http.StatusSeeOther)
}
