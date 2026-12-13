//go:build sqlitestore

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

// openStoreSQLite: a store whose pages OpenStore opens in the SQLite store
// (its database, DBName in the wiki's folder, closed when the test ends),
// with what the SQLite build's store can do (History alone), opened.
func openStoreSQLite(t *testing.T) *Store {
	t.Helper()
	set(t, &OpenStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
			if err == nil {
				t.Cleanup(func() { s.Close() })
			}
			return s, err
		}})
	st := testStore(t, nil)
	st.Cfg.Caps = OpenStore.Caps
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	return st
}

// A landing on a store other than git's tells the hook Committed (whom a
// page names anew is told: news's mentions, the task notes), with its
// author and the version the store gave it; no git pack is started.
func TestASQLiteLandingTellsItsCommit(t *testing.T) {
	st := openStoreSQLite(t)
	var told []Commit
	st.Committed = func(c Commit) { told = append(told, c) }
	text := "# P\n\nfor [[~bob]]\n"
	d, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: "Edit p",
		Writes: []storage.Write{{Rel: "p.md", Text: &text}}, Expect: []storage.Expect{{Rel: "p.md"}}})
	if err != nil || d.Version == "" {
		t.Fatalf("landed %+v, %v", d, err)
	}
	if len(told) != 1 || told[0].User != "alice" || told[0].Sha != string(d.Version) || !told[0].Tells {
		t.Errorf("told %+v, want alice's version %s, telling", told, d.Version)
	}
	st.Packing.Lock()
	running := st.Packing.Running
	st.Packing.Unlock()
	if _, err := os.Stat(filepath.Join(st.Cfg.Data, ".git")); running || err == nil {
		t.Error("a git pack or repository on a SQLite wiki")
	}
}

// A store other than git's lands no files written on disk (Paths, Also):
// refused, not written; its pages have no file (PagePath refuses); the
// format is noted in .zone-format without a commit; its optional pieces
// are its own (Side), with no remote.
func TestASQLiteStoreLandsNoFilesOnDisk(t *testing.T) {
	st := openStoreSQLite(t)
	p := filepath.Join(st.Cfg.Data, "p.md")
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	text := "# Q\n"
	for _, l := range []Landing{
		{Message: "Add p", Paths: []string{p}},
		{Message: "Add q", Writes: []storage.Write{{Rel: "q.md", Text: &text}}, Also: []string{p}},
	} {
		if _, err := st.LandWrites(context.Background(), l); err == nil || !strings.Contains(err.Error(), "not written") {
			t.Errorf("%q: %v, want refused, not written", l.Message, err)
		}
	}
	if _, _, err := st.OpenPages(storage.NameRules{}).Read(context.Background(), "q"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("q written beside the refused files: %v", err)
	}
	if _, err := st.OpenPages(storage.NameRules{}).PagePath(context.Background(), "q"); err == nil {
		t.Error("a SQLite page handed a file on disk")
	}
	if err := st.NoteFormat(3); err != nil {
		t.Errorf("NoteFormat: %v", err)
	}
	if _, ok := st.Side().(*sqlitestore.Store); !ok {
		t.Errorf("Side is %T, not the SQLite store", st.Side())
	}
	if _, ok := storage.RemoteOf(st.Side()); ok {
		t.Error("the SQLite store points a remote")
	}
}

// git-remote on a store that keeps no remote is said in the log to be
// ignored, and nothing else is done: the wiki starts.
func TestASQLiteStoreIgnoresGitRemoteInTheLog(t *testing.T) {
	st := openStoreSQLite(t)
	s := *st.Current.Load()
	s.GitRemote = "https://example.org/wiki.git"
	st.Current.Store(&s)
	if got := openStoreStderr(t, st.pointRemote); got != "Zonewiki: this wiki's store keeps no remote: git-remote is ignored\n" {
		t.Errorf("logged %q", got)
	}
	s.GitRemote = ""
	st.Current.Store(&s)
	if got := openStoreStderr(t, st.pointRemote); got != "" {
		t.Errorf("logged without git-remote: %q", got)
	}
}
