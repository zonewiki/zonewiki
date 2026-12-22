package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// dropPlaces: DropSpacePlaces of key under the page lock, the search's part
// answering searched; asked: the key that part was handed.
func dropPlaces(wk *spacesTestWiki, key storage.StoreKey, searched error) (asked storage.StoreKey, err error) {
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.DropSpacePlaces(ph, key, func(key storage.StoreKey) error { asked = key; return searched })
	})
	return asked, err
}

// Every place is done though others fail, each failure comes back, and none
// is taken for done: a second run says it again, and one after it is mended
// nothing.
func TestDropSpacePlacesGoesOnPastAFailureOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, wk *spacesTestWiki) {
		put := func(rel, text string) string {
			path := wk.StatePath(filepath.FromSlash(rel))
			mustDo(t, os.MkdirAll(filepath.Dir(path), 0o700))
			mustDo(t, os.WriteFile(path, []byte(text), 0o600))
			return path
		}
		for _, limit := range [][]string{{"dev", "dev2"}, {"dev"}} {
			if _, _, err := wk.NewGrant("alice", "app", "", "", access.Less{Spaces: &limit}, func(string) bool { return true }); err != nil {
				t.Fatal(err)
			}
		}
		limited, err := os.ReadFile(wk.StatePath("grants"))
		mustDo(t, err)
		bad := map[string]string{"watch/zoe.json": "{", "moves/bad.json": "{", "redirects": "bad\n", "grants": "{"}
		for rel, text := range bad {
			put(rel, text)
		}
		put("watch/gone.json", `{"watch":{"dev/plan":1,"dev2/plan":1}}`)
		draft := put("drafts/_/dev/plan.json", "{}")
		archive := filepath.Dir(put("archive/adopted/dev-17/plan.md", "x"))
		put("archive/adopted/dev-18", "whose?")
		searchFails := errors.New("the search's part failed")
		for range 2 {
			var asked storage.StoreKey
			var err error
			if said := spacesStderrOf(t, func() { asked, err = dropPlaces(wk, "dev", searchFails) }); !strings.Contains(said, "dev-18") {
				t.Errorf("the archive that stays isn't named in the log: %q", said)
			}
			if asked != "dev" || !errors.Is(err, searchFails) {
				t.Fatalf("asked for %q: %v", asked, err)
			}
			for _, part := range []string{"zoe", "moves/bad.json", "redirect table", "(grants)"} {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("nothing says %q failed: %v", part, err)
				}
			}
			for rel, text := range bad {
				if b, _ := os.ReadFile(wk.StatePath(filepath.FromSlash(rel))); string(b) != text {
					t.Errorf("%s written over: %q", rel, b)
				}
			}
		}
		for _, path := range []string{draft, archive} {
			if _, err := os.Stat(path); err == nil {
				t.Errorf("%s is still there", path)
			}
		}
		if w := wk.WatchesOf("gone"); len(w.Watch) != 1 || w.Watch["dev2/plan"] != 1 {
			t.Errorf("a removed user's watches: %v", w.Watch)
		}
		for rel := range bad {
			mustDo(t, os.Remove(wk.StatePath(filepath.FromSlash(rel))))
		}
		mustDo(t, os.WriteFile(wk.StatePath("grants"), limited, 0o600))
		if _, err := dropPlaces(wk, "dev", nil); err != nil {
			t.Errorf("mended: %v", err)
		}
		grants, err := wk.ReadGrants()
		if err != nil || len(grants) != 2 {
			t.Fatalf("%d connections: %v", len(grants), err)
		}
		for i, want := range []string{"dev2", ""} {
			if s := grants[i].Less.Spaces; s == nil || strings.Join(*s, ",") != want {
				t.Errorf("connection %d reaches %v, want %q alone", i, s, want)
			}
		}
	})
}

// Only a space that can be deleted has its places dropped, and only under
// the page lock.
func TestDropSpacePlacesRefusesWhatIsNoSpace(t *testing.T) {
	t.Parallel()
	wk := testSpaces(t, nil)
	for _, key := range []storage.StoreKey{"", "main", "~", "~/alice", "~/alice/", "dev/", "dev/x", "../dev", "spaces"} {
		if asked, err := dropPlaces(wk, key, nil); err == nil || asked != "" {
			t.Errorf("%q was taken: %v", key, err)
		}
	}
	testSpaces(t, nil).WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.DropSpacePlaces(ph, "dev", func(storage.StoreKey) error { return nil }); err == nil {
			t.Error("done under another wiki's page lock")
		}
	})
}
