//go:build sqlitestore

package store

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// newPathsSQLiteLand: text landed at rel in st by alice, the version it
// made; the test fails where it doesn't land.
func newPathsSQLiteLand(t *testing.T, st *Store, rel, text string) storage.Landed {
	t.Helper()
	d, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: "Edit " + rel,
		Writes: []storage.Write{{Rel: rel, Text: &text}}, Expect: []storage.Expect{{Rel: rel}}})
	if err != nil || d.Version == "" {
		t.Fatalf("landing %s: %+v, %v", rel, d, err)
	}
	return d
}

// SQLite keeps the wiki on the new paths (a store per space's layout) in
// its one store "": main/x, ~/alice/home/x and dev/x are read, listed and
// landed there, no repository made; a rel at the top, in no space, is
// no one's and refused. A SQLite wiki in an older format (the old paths)
// is refused, never read on the new ones.
func TestSQLiteNewPathsOneStore(t *testing.T) {
	ctx := context.Background()
	st := openStoreSQLite(t)
	if !newPathsInMainSpace(st, "main/x.md") {
		t.Fatalf("layout %v: main/x.md in no space, want the new paths", st.Layout())
	}
	if keys, err := st.storeKeys(); err != nil || !slices.Equal(keys, []storage.StoreKey{""}) {
		t.Fatalf("keys %q, %v; want the one store \"\"", keys, err)
	}
	rels := []string{"main/x.md", "~/alice/home/x.md", "dev/x.md"}
	for _, rel := range rels {
		newPathsSQLiteLand(t, st, rel, "# "+rel+"\n")
		if key, inner, ok := st.layoutOf(rel); !ok || key != "" || inner != rel {
			t.Errorf("layoutOf(%q) = %q, %q, %v; want the store \"\" and the rel itself", rel, key, inner, ok)
		}
	}
	pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	if keys := pages.Keys(); len(keys) != 1 || keys[0] != "" {
		t.Errorf("the pages' keys %q, want the one store \"\"", keys)
	}
	for _, rel := range rels {
		slug := rel[:len(rel)-len(".md")]
		if text, _, err := pages.Read(ctx, slug); err != nil || text != "# "+rel+"\n" {
			t.Errorf("Read(%q) = %q, %v", slug, text, err)
		}
	}
	var listed []string
	if err := pages.Names(ctx, storage.Whole(), func(n string) bool { listed = append(listed, n); return true }); err != nil {
		t.Fatal(err)
	}
	slices.Sort(listed)
	if want := []string{"dev/x", "main/x", "~/alice/home/x"}; !slices.Equal(listed, want) {
		t.Errorf("listed %q, want %q", listed, want)
	}
	var inMain []string
	if err := pages.Names(ctx, storage.Under("main"), func(n string) bool { inMain = append(inMain, n); return true }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(inMain, []string{"main/x"}) {
		t.Errorf("listed under main %q, want main/x alone", inMain)
	}
	top := "# Top\n"
	if _, err := st.LandWrites(ctx, Landing{User: "alice", Message: "Add top",
		Writes: []storage.Write{{Rel: "top.md", Text: &top}}}); err == nil {
		t.Error("a page at the top, in no space, landed")
	}
	for _, git := range []string{".git", filepath.Join("main", ".git")} {
		if _, err := os.Lstat(filepath.Join(st.Cfg.Data, git)); err == nil {
			t.Errorf("%s made on a SQLite wiki", git)
		}
	}
	old := testStore(t, nil)
	if _, err := old.WriteWikiFormat(ReposFormat - 1); err != nil {
		t.Fatal(err)
	}
	if err := old.TakeFolder(old.Cfg); err == nil {
		t.Errorf("a SQLite wiki in format %d (the old paths) taken: layout %v", ReposFormat-1, old.Layout())
	}
	if _, err := old.storeKeys(); err == nil {
		t.Error("the refused folder's table answers: want every read refused")
	}
}

// A version landed on SQLite is the store ""'s, though the path layout
// puts its page in main's space: the commit told says so, the router
// finds it there, and a page's history is the store ""'s.
func TestSQLiteVersionStoreIsRoot(t *testing.T) {
	st := openStoreSQLite(t)
	if !newPathsInMainSpace(st, "main/x.md") {
		t.Fatalf("layout %v: main/x.md isn't in main's space", st.Layout())
	}
	var told []Commit
	st.Committed = func(c Commit) { told = append(told, c) }
	d := newPathsSQLiteLand(t, st, "main/x.md", "# X\n")
	if len(told) != 1 || told[0].Sha.Store != "" || told[0].Sha.ID != d.Version {
		t.Fatalf("told %+v, want the version %s in the store \"\"", told, d.Version)
	}
	pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	v, _, ok := pages.Version(string(d.Version))
	if !ok || v.Store != "" || v.ID != d.Version {
		t.Errorf("Version(%s) = %+v, %v; want it in the store \"\"", d.Version, v, ok)
	}
	if key, _, err := pages.HistoryAt("main/x.md"); err != nil || key != "" {
		t.Errorf("HistoryAt(main/x.md) = %q, %v; want the store \"\"", key, err)
	}
}
