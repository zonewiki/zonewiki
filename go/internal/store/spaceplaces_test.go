package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/storage"
)

// placesPut: text written at rel in st's .zone, with its folders.
func placesPut(t *testing.T, st *Store, rel, text string) string {
	t.Helper()
	path := st.StatePath(filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// placesThere: whether path is there.
func placesThere(path string) bool { _, err := os.Lstat(path); return err == nil }

func placesPairing(from, to string) string {
	return `{"id":"x","from":{"store":"` + from + `","version":"1"},"to":{"store":"` + to + `","version":"2"},"pairs":[["a","b"]]}`
}

// The pairings that name the space on either side go, a neighbour's stay; a
// damaged one stays and is an error that gives nothing of it, the others
// done all the same.
func TestDropSpaceMovesTakesTheKeysPairings(t *testing.T) {
	st := startedStore(t, nil)
	if err := st.DropSpaceMoves("dev"); err != nil {
		t.Fatalf("no moves at all: %v", err)
	}
	gone := []string{placesPut(t, st, "moves/a.json", placesPairing("dev", "main")), placesPut(t, st, "moves/z.json", placesPairing("main", "dev"))}
	var stay []string
	for i, key := range []string{"dev2", "dev-x", "Dev", "~/alice/dev"} {
		stay = append(stay, placesPut(t, st, "moves/k"+string(rune('0'+i))+".json", placesPairing(key, "main")))
	}
	if _, ok := st.readMovePairing(gone[0]); !ok {
		t.Fatal("the pairing isn't read")
	}
	bad := []string{placesPut(t, st, "moves/bad.json", `{"id":"markedpage`), placesPut(t, st, "moves/none.json", `{}`)}
	err := st.DropSpaceMoves("dev")
	if err == nil || strings.Contains(err.Error(), "markedpage") || !strings.Contains(err.Error(), "bad.json") || !strings.Contains(err.Error(), "none.json") {
		t.Errorf("the damaged ones: %v", err)
	}
	for _, path := range gone {
		if placesThere(path) {
			t.Errorf("%s is still there", path)
		}
	}
	if _, ok := st.readMovePairing(gone[0]); ok {
		t.Error("a pairing deleted is still kept in memory")
	}
	for _, path := range append(stay, bad...) {
		if !placesThere(path) {
			t.Errorf("%s is gone", path)
		}
	}
	for _, path := range bad {
		_ = os.Remove(path)
	}
	if err := st.DropSpaceMoves("dev"); err != nil {
		t.Errorf("a second time: %v", err)
	}
	if err := st.DropSpaceMoves("~/alice/dev"); err != nil || placesThere(stay[3]) || !placesThere(stay[0]) {
		t.Errorf("a private space's: %v", err)
	}
}

// The table in .zone is written with the rule blocked; one that isn't a
// table stays as it is and is an error.
func TestBlockSpaceRedirectsWritesTheTable(t *testing.T) {
	st := startedStore(t, nil)
	if err := st.BlockSpaceRedirects("dev"); err != nil || placesThere(st.StatePath("redirects")) {
		t.Fatalf("no table: %v", err)
	}
	path := placesPut(t, st, "redirects", "spaces/dev\tdev\nspaces/dev2\tdev2\n")
	for range 2 {
		if err := st.BlockSpaceRedirects("dev"); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); string(b) != "spaces/dev\t\nspaces/dev2\tdev2\n" {
			t.Fatalf("%q", b)
		}
	}
	placesPut(t, st, "redirects", "spaces/dev\tdev\nbroken\n")
	if err := st.BlockSpaceRedirects("dev"); err == nil {
		t.Error("a broken table was taken")
	}
	if b, _ := os.ReadFile(path); string(b) != "spaces/dev\tdev\nbroken\n" {
		t.Errorf("a broken table was written over: %q", b)
	}
}

// An adopt's archives of the key go whole; those of a neighbour, a name
// that fits another key too, a link and a file stay, the last ones named.
func TestDropSpaceArchivesTakesOnlyWhatIsSurelyTheKeys(t *testing.T) {
	st := startedStore(t, nil)
	if left, err := st.DropSpaceArchives("dev"); err != nil || left != nil {
		t.Fatalf("no archives: %v %v", left, err)
	}
	put := func(name string) string {
		return filepath.Dir(placesPut(t, st, "archive/adopted/"+name+"/markedpage.md", "text"))
	}
	mine, second := put("dev-17"), put("dev-18")
	stay := []string{put("dev-x-17"), put("dev2-17"), put("Dev-17"), put("dev-17a"), put("dev-"), put("~-alicia-dev-17")}
	private, dashed := put("~-alice-dev-17"), put("~-alice-dev-x-17")
	outside := t.TempDir()
	kept := filepath.Join(outside, "kept.md")
	if err := os.WriteFile(kept, []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, st.StatePath("archive", "adopted", "dev-19")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		left, err := st.DropSpaceArchives("dev")
		if err != nil || !slices.Equal(left, []string{"dev-19"}) {
			t.Fatalf("left %v: %v", left, err)
		}
	}
	if placesThere(mine) || placesThere(second) {
		t.Error("an archive of the key is still there")
	}
	for _, path := range append(stay, private, dashed, kept) {
		if !placesThere(path) {
			t.Errorf("%s is gone", path)
		}
	}
	if left, err := st.DropSpaceArchives("~/alice/dev"); err != nil || left != nil || placesThere(private) {
		t.Errorf("a private space's: %v %v", left, err)
	}
	for _, key := range []storage.StoreKey{"~/alice/dev-x", "~/alice-dev/x"} {
		if left, err := st.DropSpaceArchives(key); err != nil || !slices.Equal(left, []string{"~-alice-dev-x-17"}) || !placesThere(dashed) {
			t.Errorf("%s, whose name fits another key: %v %v", key, left, err)
		}
	}
}

// Archives' folder that is a link, or whose own is one, is an error, and
// nothing in it is deleted.
func TestDropSpaceArchivesFollowsNoLink(t *testing.T) {
	for _, link := range [][]string{{"archive", "adopted"}, {"archive"}} {
		st := startedStore(t, nil)
		outside := t.TempDir()
		kept := filepath.Join(outside, "dev-17")
		if len(link) == 1 {
			kept = filepath.Join(outside, "adopted", "dev-17")
		}
		path := st.StatePath(link...)
		if err := errors.Join(os.MkdirAll(kept, 0o700), os.MkdirAll(filepath.Dir(path), 0o700), os.Symlink(outside, path)); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DropSpaceArchives("dev"); err == nil || !placesThere(kept) {
			t.Errorf("a link at %v: %v", link, err)
		}
	}
}

// An archive a part of which can't be read stays whole, its readable pages
// too, and is an error: what is mounted in it can't be told. SQLite is
// in the name for both builds to run it.
func TestDropSpaceArchivesKeepsAnUnreadableOneWholeOnSQLiteToo(t *testing.T) {
	st := startedStore(t, nil)
	page := placesPut(t, st, "archive/adopted/dev-17/a/markedpage.md", "text")
	shut := filepath.Dir(placesPut(t, st, "archive/adopted/dev-17/z/p.md", "text"))
	other := filepath.Dir(placesPut(t, st, "archive/adopted/dev-18/p.md", "text"))
	modetest.Unreadable(t, shut)
	if left, err := st.DropSpaceArchives("dev"); err == nil || left != nil || !strings.Contains(err.Error(), "dev-17 isn't deleted") {
		t.Errorf("left %v: %v", left, err)
	}
	if !placesThere(page) || !placesThere(shut) {
		t.Error("the archive isn't whole")
	}
	if placesThere(other) {
		t.Error("the key's other archive is still there")
	}
}
