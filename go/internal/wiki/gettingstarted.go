// Getting started (Getting started in docs/spec/routes.md): a new wiki's
// home page holds nothing but its title, so its view shows a panel with
// the ways in (write the home page, import notes, example pages, connect
// an assistant, the manual, invite people) to whoever may write it
// (gettingstartedweb.go). The panel is shown, never written: it goes once
// the home page says anything, and the files stay what the user wrote. Add
// example pages writes the pages in examples/tour/ and a line on the home
// page that links them, in one commit, so one Undo on Changes takes them
// all back.

package wiki

import (
	"embed"
	"io/fs"
	"path"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"

	"zonewiki/internal/commitwords"
)

//go:embed examples/tour/*.md
var examplesFS embed.FS

// examplesFolder: where Add example pages puts them, and their index.
const (
	examplesFolder = "tour"
	ExamplesIndex  = examplesFolder + "/index"
	examplesLine   = "- [[" + ExamplesIndex + "|A tour of Zonewiki]]"
)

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

// ExamplePagesOp writes the example pages and the home page's line to
// their index, in one commit: refused, with nothing written, when one of
// them is there already or user may not write it or the home page
// (writePagesOp).
func (wk *Wiki) ExamplePagesOp(user access.Asker) error {
	pages, err := examplePages()
	if err != nil {
		return err
	}
	home, err := wk.writablePage(user, "index")
	if err != nil {
		return err
	}
	text, err := pagefiles.CurrentText(home)
	if err != nil {
		return err
	}
	if text == nil {
		return refusal.RefuseAs(refusal.RefusedNotFound, msgPageNoHome)
	}
	pages = append(pages, pageWrite{slug: "index", text: withLine(*text, examplesLine)})
	_, err = wk.writePagesOp(user, pagesWrite{pages: pages, message: commitwords.ExamplesAdded.Say(), what: "the home page"})
	return err
}
