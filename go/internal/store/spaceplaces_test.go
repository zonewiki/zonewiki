package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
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

// The pairings that name the space on either side go, and the notes of moves cut
// off that name a page or a task of it, a neighbour's stay; a
// damaged one stays and is an error that gives nothing of it, the others
// done all the same.
func TestDropSpaceMovesTakesTheKeysPairings(t *testing.T) {
	t.Parallel()
	st := startedStore(t, nil)
	if err := st.DropSpaceMoves("dev"); err != nil {
		t.Fatalf("no moves at all: %v", err)
	}
	gone := []string{placesPut(t, st, "moves/a.json", placesPairing("dev", "main")), placesPut(t, st, "moves/z.json", placesPairing("main", "dev"))}
	note := func(id, rest string) string {
		return placesPut(t, st, "moves/open/00000000000000"+id+".json", `{"id":"00000000000000`+id+`",`+rest+`}`)
	}
	gone = append(gone, note("a1", `"pairs":[["dev/a.md","main/a.md"]]`), note("a2", `"pairs":[["main/a.md","ops/a.md"],["main/b.md","dev/b.md"]]`),
		note("a3", `"tasks":[{"id":"t1","stores":["main","dev","ops"]}]`))
	stay := []string{note("b1", `"pairs":[["dev2/a.md","main/dev/a.md"]],"tasks":[{"id":"dev","stores":["main","dev2"]}]`)}
	for i, key := range []string{"dev2", "dev-x", "~/alice/dev", "Dev"} {
		stay = append(stay, placesPut(t, st, "moves/k"+string(rune('0'+i))+".json", placesPairing(key, "main")))
	}
	if _, ok := st.readMovePairing(gone[0]); !ok {
		t.Fatal("the pairing isn't read")
	}
	bad := []string{placesPut(t, st, "moves/bad.json", `{"id":"markedpage`), placesPut(t, st, "moves/none.json", `{}`), note("c1", `"pairs":[["markedpage`)}
	err := st.DropSpaceMoves("dev")
	if err == nil || strings.Contains(err.Error(), "markedpage") || !strings.Contains(err.Error(), "bad.json") || !strings.Contains(err.Error(), "none.json") || !strings.Contains(err.Error(), "00c1.json") {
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

// A pairing that can't be read is an error that names its file in .zone,
// never the server's path.
func TestDropSpaceMovesErrorNamesNoServerPath(t *testing.T) {
	t.Parallel()
	st := startedStore(t, nil)
	modetest.Unreadable(t, placesPut(t, st, "moves/shut.json", placesPairing("dev", "main")))
	err := st.DropSpaceMoves("dev")
	if err == nil || !strings.Contains(err.Error(), "shut.json") || strings.Contains(err.Error(), st.Cfg.Data) {
		t.Errorf("%v", err)
	}
}
