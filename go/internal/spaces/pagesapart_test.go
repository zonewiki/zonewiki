package spaces

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
)

// pagesApartWiki: spacesOpsWiki with two pages in main, one in alice's
// space garden, and barn, which nothing was written in yet.
func pagesApartWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	if _, err := wk.MakeSpaceOp(access.AsUser("alice"), "barn", "", nil); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"main/index.md", "main/notes/a.md", "garden/a.md"} {
		spacesWriteTestPage(t, wk, rel)
	}
	return wk
}

// pagesApartShut: the pages of the space folder can't be listed.
func pagesApartShut(t *testing.T, wk *spacesTestWiki, folder string) {
	t.Helper()
	spacesOnDiskOnly(t, "a folder that can't be read (the SQLite store's: the web's and shared's tests)")
	shut := filepath.Join(wk.Cfg.Data, folder)
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
}

// A space that can't be listed has no count on Spaces, never 0 pages; every
// other keeps its own, one with nothing in it its 0, to an admin in none of
// them as to alice.
func TestSpacesCountPastAnUnlistedSpace(t *testing.T) {
	wk := pagesApartWiki(t)
	counts := func(shown []SpaceShown) map[string]int {
		out := map[string]int{}
		for _, sp := range shown {
			if out[sp.Name] = sp.Pages; sp.Uncounted {
				out[sp.Name] = -1
			}
		}
		return out
	}
	check := func(what string, garden int) {
		t.Helper()
		for who, shown := range map[string][]SpaceShown{"dana, an admin": wk.EverySpace(&shared.Req{User: access.AsUser("dana")}), "alice": wk.SpacesOf(&shared.Req{User: access.AsUser("alice")})} {
			if got := counts(shown); got["garden"] != garden || got[place.MainSpaceFile] != 2 || got["barn"] != 0 {
				t.Errorf("%s, %s: %v", what, who, got)
			}
		}
	}
	check("all listed", 2)
	spacesWritePages(t, wk, "garden/deep/b")
	check("one more", 3)
	pagesApartShut(t, wk, "garden/deep")
	check("a folder of garden shut", -1)
	pagesApartShut(t, wk, "garden")
	check("garden shut", -1)
}

// The question that narrows the main space says no count of pages it
// couldn't list, never 0; another space that can't be listed leaves the
// count.
func TestNarrowingAMainSpaceThatCantBeListedSaysNoCount(t *testing.T) {
	for shut, want := range map[string]string{"garden": "its 2 pages,", "main": "its pages,", "main/notes": "its pages,"} {
		wk := pagesApartWiki(t)
		pagesApartShut(t, wk, shut)
		var ask *shared.AskError
		err := wk.formSaved(access.AsUser("dana"), place.MainSpaceFile, entries(t, wk, "admins:owns"), "")
		if !errors.As(err, &ask) || !strings.Contains(ask.Text(), want) {
			t.Errorf("%s shut: %v; want %q", shut, err, want)
		}
	}
}

// Where nothing could be listed no space has a count, none 0 pages.
func TestSpacesHaveNoCountWhereNothingWasListed(t *testing.T) {
	wk := pagesApartWiki(t)
	ctx, end := context.WithCancel(t.Context())
	end()
	shown := wk.EverySpace(&shared.Req{User: access.AsUser("dana"), Ctx: ctx})
	if len(shown) < 3 {
		t.Fatalf("shown %v", shown)
	}
	for _, sp := range shown {
		if !sp.Uncounted {
			t.Errorf("%s: %d pages", sp.Name, sp.Pages)
		}
	}
}
