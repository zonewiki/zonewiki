package spaces

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
)

// movedThenWiki: alice with her private spaces journal and atlas and her
// home, holding files (rel → text), in git's store or SQLite's.
func movedThenWiki(t *testing.T, sqlite bool, files map[string]string) *spacesTestWiki {
	t.Helper()
	var wk *spacesTestWiki
	if sqlite && !storetest.KeptWhole() {
		wk = spacesOnSQLite(t)
	} else {
		wk = testSpaces(t, nil)
	}
	wk.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}, "bob": {Name: "bob"}}
	spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\n")
	spacesWriteSpace(t, wk, "~alice/atlas", "title = Atlas\n")
	wk.PageStore() // opened before the first landing, after the stores are read again
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		text := files[rel]
		spacesSQLiteLand(t, wk, "alice", rel, &text)
	}
	return wk
}

// movedThenServed: what the upload name of alice's space reads as, "" for
// none served.
func movedThenServed(t *testing.T, wk *spacesTestWiki, space, name string) string {
	t.Helper()
	f, err := wk.OpenUpload(place.Place{Kind: place.OfUser, Name: "alice", Space: space}, name)
	if err != nil {
		return ""
	}
	defer f.Close()
	var b strings.Builder
	buf := make([]byte, 256)
	for {
		n, err := f.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			return b.String()
		}
	}
}

// The pages moved out of a private space, one by one, with a folder or into
// the personal space, keep every file they show once that space is closed
// and deleted for good: a move between one's own spaces copies them.
func TestPagesMovedToAnOwnSpaceKeepTheirFilesOnceTheOldOneIsDeletedOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		wk := movedThenWiki(t, sqlite, map[string]string{
			"~/alice/journal/_assets/a.png": "a's bytes", "~/alice/journal/_assets/h.png": "h's bytes", "~/alice/journal/_assets/y.png": "y's bytes",
			"~/alice/journal/x.md": "![a](_assets/a.png)\n", "~/alice/journal/h.md": "![h](/uploads/~alice/journal/h.png)\n",
			"~/alice/journal/f/y.md": "![y](../_assets/y.png)\n", "~/alice/atlas/z.md": "# Z\n", "~/alice/home/z.md": "# Z\n",
		})
		alice := access.AsUser("alice")
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			for from, to := range map[string]string{"~/alice/journal/x": "~/alice/atlas/x", "~/alice/journal/h": "~/alice/home/h"} {
				_, _, err := wk.RenamePageOp(ph, alice, from, to, "", "")
				mustDo(t, err)
			}
			_, _, _, err := wk.MoveFolderOp(ph, alice, "~/alice/journal/f", "~/alice/atlas/f", "", "")
			mustDo(t, err)
		})
		mustDo(t, spacesEndIt(t, wk, alice, "~alice/journal"))
		wk.TakeSpacesNow()
		_, err := deleteYes(t, wk, "alice", "~alice/journal", "journal")
		mustDo(t, err)
		for slug, want := range map[string]string{"~/alice/atlas/x": "![a](_assets/a.png)\n", "~/alice/atlas/f/y": "![y](../_assets/y.png)\n", "~/alice/home/h": "![h](/uploads/~alice/h.png)\n"} {
			if text, err := wk.ReadPage(t.Context(), slug); err != nil || text != want {
				t.Errorf("%s: %q, %v, want %q", slug, text, err, want)
			}
		}
		for _, c := range [][3]string{{"atlas", "a.png", "a's bytes"}, {"atlas", "y.png", "y's bytes"}, {"", "h.png", "h's bytes"}, {"journal", "a.png", ""}} {
			if got := movedThenServed(t, wk, c[0], c[1]); got != c[2] {
				t.Errorf("%s of %q reads %q, want %q", c[1], c[0], got, c[2])
			}
		}
	})
}

// A page takes along the files it shows of every space of its user's, not
// only of the one it leaves: a file of the personal space and one of
// atlas, shown on a page of journal, go to home and atlas as each lacks them.
func TestAPageTakesTheFilesOfAnyOwnSpaceAlongOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		shows := "![h](/uploads/~alice/h.png) ![m](/spaces/~alice/atlas/_assets/m.png)\n"
		wk := movedThenWiki(t, sqlite, map[string]string{
			"~/alice/home/_assets/h.png": "home's", "~/alice/atlas/_assets/m.png": "atlas's",
			"~/alice/journal/x.md": shows, "~/alice/journal/y.md": shows,
		})
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			for from, to := range map[string]string{"~/alice/journal/x": "~/alice/atlas/x", "~/alice/journal/y": "~/alice/home/y"} {
				_, _, err := wk.RenamePageOp(ph, access.AsUser("alice"), from, to, "", "")
				mustDo(t, err)
			}
		})
		for slug, want := range map[string]string{
			"~/alice/atlas/x": "![h](/uploads/~alice/atlas/h.png) ![m](/spaces/~alice/atlas/_assets/m.png)\n",
			"~/alice/home/y":  "![h](/uploads/~alice/h.png) ![m](/spaces/~alice/_assets/m.png)\n",
		} {
			if text, err := wk.ReadPage(t.Context(), slug); err != nil || text != want {
				t.Errorf("%s: %q, %v, want %q", slug, text, err, want)
			}
		}
		if h, m := movedThenServed(t, wk, "atlas", "h.png"), movedThenServed(t, wk, "", "m.png"); h != "home's" || m != "atlas's" {
			t.Errorf("atlas's copy reads %q, home's %q", h, m)
		}
	})
}

// The pages moved out of a home keep the files they show once the user is
// removed, an admin deletes the home for good and the user is added again,
// also those an escaped address shows; the question says what loses its
// files, for a home as for any space.
func TestPagesMovedOutOfAHomeKeepTheirFilesOnceItIsDeletedOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		wk := movedThenWiki(t, sqlite, map[string]string{
			"~/alice/home/_assets/a_b.png": "a's bytes", "~/alice/home/_assets/r.png": "r's bytes",
			"~/alice/home/x.md": "![a](/uploads/~alice/a\\_b.png) ![r](_assets/r.png)\n",
		})
		wk.Settings().Users["dana"] = &people.User{Name: "dana", Role: people.RoleAdmin}
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, _, err := wk.RenamePageOp(ph, access.AsUser("alice"), "~/alice/home/x", "~/alice/journal/x", "", "")
			mustDo(t, err)
		})
		mustDo(t, os.WriteFile(wk.ConfigPath(), []byte(homeLeftFile("bob", "dana")), 0o600))
		alice := wk.Settings().Users["alice"]
		delete(wk.Settings().Users, "alice")
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err := wk.DeleteSpaceOp(ph, access.AsUser("dana"), "~alice", "", "", deleteSearch)
			if err == nil || !strings.Contains(err.Error(), "Pages and tasks elsewhere that show a file kept in it lose that file.") {
				t.Errorf("the home's question: %v", err)
			}
		})
		_, err := deleteYes(t, wk, "dana", "~alice", "alice")
		mustDo(t, err)
		wk.Settings().Users["alice"] = alice
		_, err = wk.SwapSpacesNow() // as a change of the settings file reads the stores again
		mustDo(t, err)
		if text, err := wk.ReadPage(t.Context(), "~/alice/journal/x"); err != nil || text != "![a](/uploads/~alice/journal/a_b.png) ![r](_assets/r.png)\n" {
			t.Errorf("the page reads %q, %v", text, err)
		}
		for _, c := range [][3]string{{"journal", "a_b.png", "a's bytes"}, {"journal", "r.png", "r's bytes"}, {"", "a_b.png", ""}} {
			if got := movedThenServed(t, wk, c[0], c[1]); got != c[2] {
				t.Errorf("%s of %q reads %q, want %q", c[1], c[0], got, c[2])
			}
		}
	})
}
