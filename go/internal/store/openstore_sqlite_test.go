//go:build sqlitestore

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

// openStoreSQLite: a store whose pages openStore opens in the SQLite store
// (its database, DBName in the wiki's folder, closed when the test ends),
// with what the SQLite build's store can do (History alone), opened.
func openStoreSQLite(t *testing.T) *Store {
	t.Helper()
	set(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
			if err == nil {
				t.Cleanup(func() { s.Close() })
			}
			return s, err
		}})
	// Never started: many callers' subject is the folder before its start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps = openStore.Caps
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
		Writes: []storage.Write{{Rel: "main/p.md", Text: &text}}, Expect: []storage.Expect{{Rel: "main/p.md"}}})
	if err != nil || d.Version == "" {
		t.Fatalf("landed %+v, %v", d, err)
	}
	if len(told) != 1 || told[0].User != "alice" || told[0].Sha.ID != d.Version || !told[0].Tells {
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
	p := filepath.Join(st.Cfg.Data, "main", "p.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	text := "# Q\n"
	for _, l := range []Landing{
		{Message: "Add p", Paths: []string{p}},
		{Message: "Add q", Writes: []storage.Write{{Rel: "main/q.md", Text: &text}}, Also: []string{p}},
	} {
		if _, err := st.LandWrites(context.Background(), l); err == nil || !strings.Contains(err.Error(), "not written") {
			t.Errorf("%q: %v, want refused, not written", l.Message, err)
		}
	}
	if _, _, err := st.OpenPages(storage.NameRules{}).Read(context.Background(), "main/q"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("q written beside the refused files: %v", err)
	}
	if _, err := st.OpenPages(storage.NameRules{}).PagePath(context.Background(), "main/q"); err == nil {
		t.Error("a SQLite page handed a file on disk")
	}
	if err := st.NoteFormat(); err != nil {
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

// A SQLite landing is made as the git store's: under CommitMu (it waits
// for a commit holding it, so versions and their hooks come in one
// order), the test's stop at StepCommit before its transaction (nothing
// written, no hook), and a visitor's version authored as on git
// (anonymous, people.VisitorAuthor).
func TestASQLiteLandingIsMadeAsGitsIs(t *testing.T) {
	st := openStoreSQLite(t)
	text := "# P\n"
	land := func(user string) error {
		_, err := st.LandWrites(context.Background(), Landing{User: user, Message: "Add p",
			Writes: []storage.Write{{Rel: "main/p.md", Text: &text}}, Expect: []storage.Expect{{Rel: "main/p.md"}}})
		return err
	}
	told := 0
	st.Committed = func(Commit) { told++ }
	stop := errors.New("stopped")
	st.Steps = func(step Step, _ Landing) error {
		if step == StepCommit {
			return stop
		}
		return nil
	}
	if err := land("alice"); !errors.Is(err, stop) || told != 0 {
		t.Fatalf("stopped at commit: %v, %d told", err, told)
	}
	if _, _, err := st.OpenPages(storage.NameRules{}).Read(context.Background(), "main/p"); !errors.Is(err, storage.ErrNotExist) {
		t.Fatalf("p written past the stop: %v", err)
	}
	st.Steps = nil
	st.CommitMu.Lock()
	done := make(chan error)
	go func() { done <- land(Visitor) }()
	select {
	case err := <-done:
		st.CommitMu.Unlock()
		t.Fatalf("landed while CommitMu was held: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	st.CommitMu.Unlock()
	if err := <-done; err != nil || told != 1 {
		t.Fatalf("landed %v, %d told", err, told)
	}
	var authors []string // the visitor's: "anonymous", people.VisitorAuthor, which this file may not import
	err := r5WholeHistory(st.OpenPages(storage.NameRules{})).Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool {
		authors = append(authors, c.Author)
		return true
	})
	if err != nil || !slices.Equal(authors, []string{"anonymous"}) {
		t.Errorf("authors %q, %v; want the visitor's as on git", authors, err)
	}
}

// openStoreClosing: a SQLite store that counts its Close calls.
type openStoreClosing struct {
	*sqlitestore.Store
	closed int
}

// Close: counted, then the store's.
func (c *openStoreClosing) Close() error {
	c.closed++
	return c.Store.Close()
}

// The store OpenPages opened is closed when it is left: by OpenPages
// opening the wiki's next folder (a test pointing Cfg.Data elsewhere),
// and by ClosePages (Wiki.Settle, the process's idle exit), after which
// the next OpenPages opens it again; each handle closed once.
func TestASQLiteStoreLeftIsClosed(t *testing.T) {
	var opened []*openStoreClosing
	set(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
			if err != nil {
				return nil, err
			}
			c := &openStoreClosing{Store: s}
			opened = append(opened, c)
			return c, nil
		}})
	// Never started: the subject is the handles NewIn and OpenPages open.
	st, err := NewIn(t.TempDir(), map[string]string{"main/a": "# A\n"}, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	rules := storage.NameRules{Page: func(string) bool { return true }}
	before := len(opened) // NewIn's own handle, closed after its landing
	st.OpenPages(rules)
	first := opened[before]
	st.Cfg.Data = t.TempDir()
	st.OpenPages(rules)
	if first.closed != 1 || len(opened) != before+2 {
		t.Fatalf("the first folder's store closed %d times, %d opened since: want once, and one more", first.closed, len(opened)-before)
	}
	second := opened[before+1]
	st.ClosePages()
	if second.closed != 1 {
		t.Fatalf("ClosePages closed the store %d times, want once", second.closed)
	}
	if _, err := storage.Exists(context.Background(), st.OpenPages(rules), "a"); err != nil || len(opened) != before+3 {
		t.Fatalf("after ClosePages: %v, %d opened: want the store opened again", err, len(opened)-before)
	}
	st.ClosePages()
	for i, c := range opened {
		if c.closed != 1 {
			t.Errorf("handle %d closed %d times, want once", i, c.closed)
		}
	}
}

// On SQLite a draft's writer is its entry's (Writer, Writers), until a
// version takes the text in; an error where it isn't open or can't be
// read, never "no writer".
func TestASQLiteDraftsWriterIsItsEntrys(t *testing.T) {
	st := openStoreSQLite(t)
	if w, err := st.Writer("main/p.md"); w != "" || err != nil {
		t.Errorf("before anything: %q, %v", w, err)
	}
	text := "# P\n"
	for _, l := range []Landing{
		{User: "alice", Message: "Edit p", Draft: true, Writes: []storage.Write{{Rel: "main/p.md", Text: &text}}},
		{User: "bob", Message: "Edit q", Draft: true, Writes: []storage.Write{{Rel: "main/q.md", Text: &text}}},
	} {
		if _, err := st.LandWrites(context.Background(), l); err != nil {
			t.Fatal(err)
		}
	}
	if w, err := st.Writer("main/p.md"); w != "alice" || err != nil {
		t.Errorf("p's writer: %q, %v", w, err)
	}
	if d, err := st.Draft("main/p.md"); err != nil || d.Rel != "main/p.md" || d.Writer() != "alice" || d.Since.IsZero() {
		t.Errorf("p's draft: %+v, %v; want alice's, with its time", d, err)
	}
	if d, err := st.Draft("main/x.md"); err != nil || !reflect.DeepEqual(d, storage.Unversioned{}) {
		t.Errorf("a draft not there: %+v, %v; want the zero one", d, err)
	}
	if ws, err := st.Writers(); err != nil || len(ws) != 2 || ws["main/q.md"] != "bob" {
		t.Errorf("writers: %v, %v", ws, err)
	}
	if _, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: "Save p", Also: []string{filepath.Join(st.Cfg.Data, "main/p.md")}}); err != nil {
		t.Fatal(err)
	}
	if w, err := st.Writer("main/p.md"); w != "" || err != nil {
		t.Errorf("p's writer after its version: %q, %v", w, err)
	}
	st.Side().(*sqlitestore.Store).Close()
	if _, err := st.Writers(); err == nil {
		t.Error("a closed store's writers read as none")
	}
	// Never started: a store never opened.
	unopened, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(unopened) })
	unopened.Cfg.Caps = openStore.Caps
	if _, err := unopened.Writer("main/p.md"); err == nil {
		t.Error("the writer of a store not opened read as none")
	}
}

// A SQLite version carries its author's address as a git commit does
// (history.AuthorEmail): a user's version reads back as theirs, a
// visitor's as anonymous's, Zonewiki's own with none.
func TestASQLiteVersionCarriesItsAuthorsEmail(t *testing.T) {
	st := openStoreSQLite(t)
	for i, user := range []string{"alice", Visitor, ""} {
		text := "# P\n" + strings.Repeat("x\n", i)
		if _, err := st.LandWrites(context.Background(), Landing{User: user, Message: "Edit p",
			Writes: []storage.Write{{Rel: "main/p.md", Text: &text}}}); err != nil {
			t.Fatalf("%q's landing: %v", user, err)
		}
	}
	var got []string
	err := r5WholeHistory(st.OpenPages(storage.NameRules{})).Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool {
		got = append(got, c.Author+" <"+c.Email+">")
		return true
	})
	want := []string{" <>", "anonymous <anonymous@zone>", "alice <alice@zone>"} // history.AuthorEmail's, which this file may not import
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("authors %q, %v; want %q", got, err, want)
	}
}

// PagesByHand puts a test's pages in the database, not on disk, where a
// test's wiki would pass on nothing: read back through the pages store,
// one opened before too, each call a version, and none made for no page.
func TestSQLitePagesByHandAreInTheDatabase(t *testing.T) {
	st := openStoreSQLite(t)
	ctx := t.Context()
	rules := storage.NameRules{Page: func(string) bool { return true }}
	var kept Pages
	for i, pages := range []map[string]string{{"main/a": "# A\n", "~/alice/home/b": "# B\n"}, {}, {"main/a": "# A2\n"}} {
		if err := st.PagesByHand(pages); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		kept = st.OpenPages(rules)
		for slug, want := range pages {
			if text, _, err := kept.Read(ctx, slug); err != nil || text != want {
				t.Errorf("call %d, %s: %q, %v; want %q", i, slug, text, err, want)
			}
			if _, err := os.Lstat(filepath.Join(st.Cfg.Data, filepath.FromSlash(slug)+".md")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s on disk: %v", slug, err)
			}
		}
	}
	if text, _, err := kept.Read(ctx, "~/alice/home/b"); err != nil || text != "# B\n" {
		t.Errorf("a page of the first call: %q, %v", text, err)
	}
}
