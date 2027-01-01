// Getting started (Getting started in docs/spec/routes.md): a new wiki's
// home page holds nothing but its title, so its view shows a panel with
// the ways in (write the home page, import notes, example pages, connect
// an assistant, the manual, invite people) to whoever may write it
// (gettingstartedweb.go); while nobody is in the main space, an admin's
// private home shows it instead (StartHome). The panel is shown, never
// written: it goes once the home page says anything, and the files stay
// what the user wrote. Add example pages writes the pages in
// examples/tour/ and a line on the home page that links them, in one
// commit, so one Undo on Changes takes them all back.

package wiki

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"path"
	"strings"
	"zonewiki/internal/access"
	pagespkg "zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"

	"zonewiki/internal/commitwords"
)

//go:embed examples/tour/*.md
var examplesFS embed.FS

// examplesFolder: where Add example pages puts them.
const examplesFolder = "tour"

// examplesLine: the home page's line to the example pages' index, a
// wikilink from the home's folder (its space's top in format 4).
var examplesLine = "- [[" + place.IndexOf(examplesFolder) + "|A tour of Zonewiki]]"

// StartHome: the home page user finds Getting started on: the wiki's, and
// for an admin of a wiki whose main space has nobody in it (NobodyInMain)
// their private one. Anyone else there is offered what they were: the
// panel leads to what only an admin opens, the main space.
func (wk *Wiki) StartHome(user access.Asker) string {
	s := wk.Store.Settings()
	if home := wk.Access.PrivateSpaceHome(user, ""); home != "" && s.NobodyInMain() && s.IsAdmin(user.Name) {
		return home
	}
	return place.Everyone().Home()
}

// LeadsToSpaces: / leads user to Spaces: nobody is in the main space, and
// a viewer has no private home, so neither home opens for them. While
// others are in the main space it leads them where it did.
func (wk *Wiki) LeadsToSpaces(user access.Asker) bool {
	home := wk.Access.PrivateHomeSlug(user)
	return home != "" && wk.Store.Settings().NobodyInMain() && !wk.Access.Writes(wk.Access.PlaceOf(home), user)
}

// ExamplesIndex: the index of the example pages beside the page home
// (StartHome), which that page's line (examplesLine) links and Getting
// started looks for.
func ExamplesIndex(home string) string {
	return path.Join(path.Dir(home), place.IndexOf(examplesFolder))
}

// examplePages: the example pages by slug in the folder (the home's), as
// examples/tour/ holds them.
func examplePages(folder string) ([]pagespkg.PageWrite, error) {
	var pages []pagespkg.PageWrite
	err := fs.WalkDir(examplesFS, "examples", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		text, err := examplesFS.ReadFile(p)
		if err != nil {
			return err
		}
		slug := path.Join(folder, strings.TrimSuffix(strings.TrimPrefix(p, "examples/"), path.Ext(p)))
		pages = append(pages, pagespkg.PageWrite{Slug: slug, Text: string(text), IsNew: true})
		return nil
	})
	return pages, err
}

// ExamplePagesOp writes the example pages beside home, the wiki's home
// or user's private one, and home's line to their index, in one commit:
// refused, with nothing written, when one of them is there already or
// user may not write it or the home page (WritePagesOp), or when the
// home page changed after it was read (its read's stamp: PageWrite.At).
func (wk *Wiki) ExamplePagesOp(ph shared.PagesHeld, user access.Asker, home string) error {
	if err := wk.Shared.CheckHeld(ph, "ExamplePagesOp"); err != nil {
		return err
	}
	return wk.examplePagesIn(ph, user, home, wk.Access.PageStore())
}

// examplePagesIn: ExamplePagesOp, the home page read from store (the
// wiki's PageStore; another only in a test, to change the page after
// the read).
func (wk *Wiki) examplePagesIn(ph shared.PagesHeld, user access.Asker, homePage string, store storage.Pages) error {
	pages, err := examplePages(path.Dir(homePage))
	if err != nil {
		return err
	}
	if _, err := wk.Pages.WritablePage(user, homePage); err != nil {
		return err
	}
	text, at, err := store.Read(context.Background(), homePage)
	if errors.Is(err, storage.ErrNotExist) {
		return refusal.RefuseAs(refusal.RefusedNotFound, msgPageNoHome)
	}
	if err != nil {
		return err
	}
	pages = append(pages, pagespkg.PageWrite{Slug: homePage, Text: pagespkg.WithLineAdded(text, examplesLine), At: at})
	_, err = wk.Pages.WritePagesOp(ph, user, pagespkg.PagesWrite{Pages: pages, Message: commitwords.ExamplesAdded.Say(), What: "the home page"})
	return err
}
