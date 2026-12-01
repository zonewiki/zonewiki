// Getting started (Getting started in docs/spec/routes.md): a new wiki's
// home page holds nothing but its title, so its view shows a panel with
// the ways in (write the home page, import notes, example pages, connect
// an assistant, the manual, invite people) to whoever may write it. The
// panel is shown, never written: it goes once the home page says anything,
// and the files stay what the user wrote. Add example pages writes the
// pages in examples/tour/ and a line on the home page that links them, in
// one commit, so one Undo on Changes takes them all back.
package main

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"zonewiki/internal/mdtext"
)

//go:embed examples/tour/*.md
var examplesFS embed.FS

// examplesFolder: where Add example pages puts them, and their index.
const (
	examplesFolder = "tour"
	examplesIndex  = examplesFolder + "/index"
	examplesLine   = "- [[" + examplesIndex + "|A tour of Zonewiki]]"
	examplesCommit = "Add the example pages"
)

func (wk *Wiki) gettingStartedRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /example-pages", wk.writesPages(wk.examplePagesRoute))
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
func (wk *Wiki) gettingStarted(rq *Req, slug, content string) *gettingStartedView {
	if slug != "index" || rq.sharing || rq.user.Name == visitor || !wk.canWrite(rq.user, slug) {
		return nil
	}
	if _, body := mdtext.ParseFrontmatter(content); strings.TrimSpace(mdtext.StripH1(body)) != "" {
		return nil
	}
	s := wk.settings()
	return &gettingStartedView{
		Examples: !exists(wk.safePath(examplesIndex)) && wk.canWrite(rq.user, examplesIndex),
		Invite:   s.Users != nil && s.isAdmin(rq.user.Name),
	}
}

// examplePages: the example pages by slug, as examples/tour/ holds them.
func examplePages() ([]pageWrite, error) {
	var pages []pageWrite
	err := fs.WalkDir(examplesFS, "examples", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		text, err := examplesFS.ReadFile(p)
		if err != nil {
			return err
		}
		slug := strings.TrimSuffix(strings.TrimPrefix(p, "examples/"), path.Ext(p))
		pages = append(pages, pageWrite{slug: slug, text: string(text), isNew: true})
		return nil
	})
	return pages, err
}

// examplePagesOp writes the example pages and the home page's line to
// their index, in one commit: refused, with nothing written, when one of
// them is there already or user may not write it or the home page
// (writePagesOp).
func (wk *Wiki) examplePagesOp(user asker) error {
	pages, err := examplePages()
	if err != nil {
		return err
	}
	home, err := wk.writablePage(user, "index")
	if err != nil {
		return err
	}
	text, err := currentText(home)
	if err != nil {
		return err
	}
	if text == nil {
		return refuseTextAs(refusedNotFound, "No home page")
	}
	pages = append(pages, pageWrite{slug: "index", text: withLine(*text, examplesLine)})
	_, err = wk.writePagesOp(user, pagesWrite{pages: pages, message: examplesCommit, what: "the home page"})
	return err
}

// examplePagesRoute: Add example pages, then their index. Example pages
// there already (a second click, another tab) open as they are.
func (wk *Wiki) examplePagesRoute(w http.ResponseWriter, r *http.Request) {
	if !exists(wk.safePath(examplesIndex)) {
		if err := wk.examplePagesOp(userOf(r)); err != nil {
			pageFailed(w, r, err)
			return
		}
	}
	http.Redirect(w, r, pathURL("page", examplesIndex), http.StatusSeeOther)
}
