package access

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/probetest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// With a made space's folder shut, alice, who sees it, is told of each name
// there that the store couldn't be asked, one the rules refuse as ever; to
// who doesn't see it its names are unseen as before, the store not asked.
// PageNamed, SafePath and PagePathKey stay closed.
func TestANameInASpaceThatCantBeReadIsUnjudgedToWhoSeesIt(t *testing.T) {
	ac, pr := nameForProbe(t)
	space := probetest.Spaces.Made
	dir := filepath.Join(ac.Cfg.Data, filepath.FromSlash(space))
	mustDo(t, os.Chmod(dir, 0))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	for _, slug := range []string{space + "/" + probetest.Page, space + "/new", space + "/deep/er/new"} {
		if got := ac.NameFor(probetest.Alice, slug); got != NameUnjudged {
			t.Errorf("NameFor(alice, %q) = %d, want NameUnjudged", slug, got)
		}
		if ac.PageNamed(slug) || ac.SafePath(slug) != "" || ac.PagePathKey(slug) != "" {
			t.Errorf("%q: a gate is open", slug)
		}
		pr.Unseen(func() {
			for _, who := range []Asker{probetest.Bob, probetest.Narrowed} {
				if got := ac.NameFor(who, slug); got != NameUnseen {
					t.Errorf("NameFor(%v, %q) = %d, want NameUnseen", who, slug, got)
				}
			}
		})
	}
	if got := ac.FolderNameFor(probetest.Alice, space+"/f"); got != NameUnjudged {
		t.Errorf("FolderNameFor(alice) = %d, want NameUnjudged", got)
	}
	pr.Unseen(func() {
		if got := ac.FolderNameFor(probetest.Bob, space+"/f"); got != NameUnseen {
			t.Errorf("FolderNameFor(bob) = %d, want NameUnseen", got)
		}
	})
	if got := ac.NameFor(probetest.Alice, space+"/_assets/x"); got != NameRefused {
		t.Errorf("a name the rules refuse: %d, want NameRefused", got)
	}
	if got := ac.NameFor(probetest.Alice, "main/x"); got != NameKept {
		t.Errorf("main/x: %d, want NameKept", got)
	}
}

// The guides' check of moved pages, into a shut space or out of it, is
// refused, never let through unasked.
func TestAMoveIntoASpaceThatCantBeReadIsRefused(t *testing.T) {
	ac, _ := nameForProbe(t)
	mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, "main", "f"), 0o755))
	mustDo(t, os.WriteFile(filepath.Join(ac.Cfg.Data, "main", "f", "x.md"), []byte("# X\n"), 0o600))
	to := probetest.Spaces.Made + "/f"
	moved := map[string]string{"main/f/x": to + "/x"}
	apart := probetest.Alice.WithSpaces([]string{"zqmade"}) // who writes main is asked nothing (writesMain)
	if err := ac.MovePullsRefused(apart, moved); err != nil {
		t.Fatalf("the space whole: %v", err)
	}
	if err := ac.MovePullsRefused(apart, map[string]string{probetest.Spaces.Made + "/" + probetest.Page: "main/f/y"}); err != nil {
		t.Fatalf("out of the space whole: %v", err)
	}
	dir := filepath.Join(ac.Cfg.Data, filepath.FromSlash(probetest.Spaces.Made))
	mustDo(t, os.Chmod(dir, 0))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := ac.MovePullsRefused(apart, moved); err == nil {
		t.Error("MovePullsRefused: let through")
	}
	if err := ac.MovePullsRefused(apart, map[string]string{probetest.Spaces.Made + "/" + probetest.Page: "main/f/y"}); err == nil {
		t.Error("MovePullsRefused of a page in the shut space: let through")
	}
}

// In a wiki that can be read, a link or a file on the way, and a name longer
// than a file's may be, are the store's refusal of the name (NameUnkept),
// never that it couldn't be asked.
func TestANameTheStoreRefusesIsUnkept(t *testing.T) {
	ac, _ := nameForProbe(t)
	space := filepath.Join(ac.Cfg.Data, filepath.FromSlash(probetest.Spaces.Made))
	mustDo(t, os.Symlink(t.TempDir(), filepath.Join(space, "link")))
	mustDo(t, os.WriteFile(filepath.Join(space, "file.md"), []byte("x"), 0o600))
	for _, name := range []string{"link/x", "file.md/x", strings.Repeat("x", 300)} {
		if got := ac.NameFor(probetest.Alice, probetest.Spaces.Made+"/"+name); got != NameUnkept {
			t.Errorf("NameFor(alice, …/%.20s) = %d, want NameUnkept", name, got)
		}
	}
}

// A store that couldn't be opened couldn't be asked, whatever the name: on
// SQLite, whose opener fails here (on git the test's folder would have no
// store of main's to open). Not parallel: storetest.OpenerInUse() is the
// process's.
func TestANameOnASQLiteStoreNotOpenedIsUnjudged(t *testing.T) {
	before := storetest.OpenerInUse()
	if before == nil {
		t.Skip("the wiki kept in git")
	}
	ac := testAccess(t, map[string]string{"main/notes": "# Notes\n"})
	storetest.UseStore(&store.Opener{Open: func(string, storage.NameRules, bool) (storage.Store, error) {
		return nil, errors.New("no database")
	}})
	t.Cleanup(func() { storetest.UseStore(before) })
	ac.Cfg.Data = t.TempDir()
	if got := ac.storeNaming("main/notes"); got != NameUnjudged || !ac.unjudged("main/notes") {
		_, err := ac.wikiPages().PagePath(t.Context(), "main/notes")
		t.Errorf("storeNaming = %d, %v; want NameUnjudged", got, err)
	}
}
