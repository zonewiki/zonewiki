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
	return newPathsSQLiteLandBy(t, st, "alice", rel, text)
}

// newPathsSQLiteLandBy: newPathsSQLiteLand by user ("": Zonewiki).
func newPathsSQLiteLandBy(t *testing.T, st *Store, user, rel, text string) storage.Landed {
	t.Helper()
	d, err := st.LandWrites(context.Background(), Landing{User: user, Message: "Edit " + rel,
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
		if key, inner, ok := st.StoreOf(rel); !ok || key != "" || inner != rel {
			t.Errorf("StoreOf(%q) = %q, %q, %v; want the store \"\" and the rel itself", rel, key, inner, ok)
		}
	}
	if key, inner, ok := st.StoreOf("x.md"); ok || key != "" || inner != "" {
		t.Errorf("StoreOf(x.md) = %q, %q, %v; want no one's", key, inner, ok)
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
	// Never started: the subject is the folder before its start.
	old, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(old) })
	if err := os.WriteFile(oldFormatPathIn(old.Cfg.Data), []byte("3\n"), 0o666); err != nil {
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

// A SQLite wiki in format 4 whose settings name no user lost its users'
// file where its store holds a user's or a made space's folder, or a
// user's version: StartKind refuses, never "not named yet" (which would
// make /setup's first visitor its admin). So is one with main's pages
// by Zonewiki alone, but where the format file says it is not named yet. A visitor's version too is refused (L-b):
// a visitor writes only in a public wiki, and a wiki is public only once
// it has users (Access.PublicMode), so one in its history says it had users once.
func TestSQLiteReposLostUsersAsksTheStore(t *testing.T) {
	for _, c := range []struct{ user, rel string }{
		{"", "~/bob/home/plan.md"}, {"", "garden/plan.md"}, {"alice", "main/ideas.md"}, {Visitor, "main/ideas.md"},
	} {
		st := openStoreSQLite(t)
		newPathsSQLiteLandBy(t, st, c.user, c.rel, "# Plan\n")
		if _, err := st.WriteWikiFormat(ReposFormat); err != nil {
			t.Fatal(err)
		}
		if kind, err := st.StartKind(); err == nil {
			t.Errorf("%s by %q: kind %v, nil error; want the users' file said lost", c.rel, c.user, kind)
		}
	}
	st := openStoreSQLite(t)
	newPathsSQLiteLandBy(t, st, "", "main/home.md", "# Home\n")
	if _, err := st.WriteWikiFormat(ReposFormat); err != nil {
		t.Fatal(err)
	}
	if kind, err := st.StartKind(); err == nil {
		t.Errorf("main by Zonewiki alone, named: %v; want the users' file said lost", kind)
	}
	if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if kind, err := st.StartKind(); err != nil || kind != NotNamed {
		t.Errorf("main by Zonewiki alone, not named: %v, %v; want not named yet", kind, err)
	}
}

// A SQLite start on a new wiki (no format file, nothing in its store)
// writes format 4, makes no repository and keeps the new paths in the one
// store ""; the next start on format 4 goes through. A store that holds
// pages without a format file is no new wiki: refused, no format written,
// so its kind is never judged as format 4's.
func TestSQLiteStartFolderNewWiki(t *testing.T) {
	st := openStoreSQLite(t)
	for i := range 2 {
		if err := st.StartFolder(st.Settings()); err != nil {
			t.Fatalf("start %d: %v", i+1, err)
		}
		if n, err := st.ReadWikiFormat(); err != nil || n != ReposFormat {
			t.Errorf("start %d: format %d, %v; want %d", i+1, n, err, ReposFormat)
		}
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "main")); err == nil {
		t.Error("main/ made on a SQLite wiki")
	}
	if !newPathsInMainSpace(st, "main/x.md") {
		t.Errorf("layout %v after the start, want the new paths", st.Layout())
	}
	if keys, err := st.storeKeys(); err != nil || len(keys) != 1 || keys[0] != "" {
		t.Errorf("keys %q, %v; want the one store \"\"", keys, err)
	}
	held := openStoreSQLite(t)
	newPathsSQLiteLandBy(t, held, "", "~/bob/home/plan.md", "# Plan\n")
	if err := held.StartFolder(held.Settings()); err == nil {
		t.Error("a store holding pages without a format file started as a new wiki")
	}
	if n, err := held.ReadWikiFormat(); err != nil || n != 0 {
		t.Errorf("format %d, %v after the refusal; want none written", n, err)
	}
}
