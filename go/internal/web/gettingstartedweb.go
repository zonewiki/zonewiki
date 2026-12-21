// Getting started in the browser (Getting started in docs/spec/routes.md):
// the panel on an empty home page, to whoever may write it, and Add example
// pages (POST /example-pages), which writes them (gettingstarted.go). A
// new space's offer to import pages into it is the wiki's SpaceImport.

package web

import (
	"net/http"
	"strings"

	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

func (sv *Server) gettingStartedRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /example-pages", sv.writesPages(sv.examplePagesRoute))
}

// gettingStartedView: the panel on an empty home page (view.html).
type gettingStartedView struct {
	Examples bool // the example pages aren't there yet: offer them
	Invite   bool // an admin of a wiki with users: Invite people
}

// gettingStarted: the panel for rq on the page slug with content, nil
// when it isn't shown: only the wiki's home, only while it holds nothing
// below its title (frontmatter aside), only to who may change it, never
// in sharing mode.
func (sv *Server) gettingStarted(rq *shared.Req, slug, content string) *gettingStartedView {
	if slug != sv.wk.Store.Layout().Home(place.Everyone()) || rq.Sharing || rq.User.Name == store.Visitor || !sv.wk.Access.CanWrite(rq.User, slug) {
		return nil
	}
	if _, body := mdtext.ParseFrontmatter(content); strings.TrimSpace(mdtext.StripH1(body)) != "" {
		return nil
	}
	s := sv.wk.Store.Settings()
	// Offered where the store says the examples' index isn't there; not
	// where it couldn't tell (a second set would go over the first).
	there, err := sv.wk.Pages.PageThere(rq, sv.wk.ExamplesIndex())
	return &gettingStartedView{
		Examples: err == nil && !there && sv.wk.Access.CanWrite(rq.User, sv.wk.ExamplesIndex()),
		Invite:   s.IsAdmin(rq.User.Name),
	}
}

// examplePagesRoute: Add example pages, then their index. Example pages
// there already (a second click, another tab) open as they are.
func (sv *Server) examplePagesRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	there, ok := sv.pageThere(w, r, nil, sv.wk.ExamplesIndex())
	if !ok {
		return
	}
	if !there {
		if err := sv.wk.ExamplePagesOp(ph, userOf(r)); err != nil {
			pageFailed(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("page", sv.wk.ExamplesIndex()), http.StatusSeeOther)
}
