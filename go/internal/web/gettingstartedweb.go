// Getting started in the browser (Getting started in docs/spec/routes.md):
// the panel on an empty home page, to whoever may write it, and Add example
// pages (POST /example-pages), which writes them (gettingstarted.go).

package web

import (
	"net/http"
	"strings"
	"zonewiki/internal/pagefiles"

	"zonewiki/internal/mdtext"
	"zonewiki/internal/wiki"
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
func (sv *Server) gettingStarted(rq *wiki.Req, slug, content string) *gettingStartedView {
	if slug != "index" || rq.Sharing || rq.User.Name == wiki.Visitor || !sv.wk.CanWrite(rq.User, slug) {
		return nil
	}
	if _, body := mdtext.ParseFrontmatter(content); strings.TrimSpace(mdtext.StripH1(body)) != "" {
		return nil
	}
	s := sv.wk.Settings()
	return &gettingStartedView{
		Examples: !pagefiles.Exists(sv.wk.SafePath(wiki.ExamplesIndex)) && sv.wk.CanWrite(rq.User, wiki.ExamplesIndex),
		Invite:   s.Users != nil && s.IsAdmin(rq.User.Name),
	}
}

// examplePagesRoute: Add example pages, then their index. Example pages
// there already (a second click, another tab) open as they are.
func (sv *Server) examplePagesRoute(w http.ResponseWriter, r *http.Request) {
	if !pagefiles.Exists(sv.wk.SafePath(wiki.ExamplesIndex)) {
		if err := sv.wk.ExamplePagesOp(userOf(r)); err != nil {
			pageFailed(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("page", wiki.ExamplesIndex), http.StatusSeeOther)
}
