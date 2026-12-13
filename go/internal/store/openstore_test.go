package store

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// The start's folder check (StartFolderError) of Zonewiki's own build
// refuses a folder holding the SQLite store's database, whatever else it
// holds (OtherStoreError), and passes a git wiki's folder.
func TestTheStartsFolderCheckRefusesTheOtherStoresWiki(t *testing.T) {
	st := testStore(t, map[string]string{"index": "# Home\n"})
	if _, err := st.WriteWikiFormat(WikiFormat); err != nil {
		t.Fatal(err)
	}
	if err := st.StartFolderError(); err != nil {
		t.Fatalf("a git wiki's folder refused: %v", err)
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, DBName+"-shm"), nil, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := st.StartFolderError(); err == nil || !strings.Contains(err.Error(), DBName+"-shm") {
		t.Errorf("a folder holding the database's -shm: %v", err)
	}
}

// openStoreFake: a store other than git's, as OpenStore opens it, that
// lands every landing as version "7" and answers nothing else (its
// methods but Land are a nil storage.Store's).
type openStoreFake struct {
	storage.Store
	landings []storage.Landing
}

// Land: version 7, telling, its landing kept.
func (f *openStoreFake) Land(_ context.Context, l storage.Landing) (storage.Landed, error) {
	f.landings = append(f.landings, l)
	return storage.Landed{Version: "7", Tells: !l.Quiet}, nil
}

// openStoreFaked: a store whose pages OpenStore opens in an
// openStoreFake on the database in its folder, with a history, opened.
func openStoreFaked(t *testing.T) (*Store, *openStoreFake) {
	t.Helper()
	fake := &openStoreFake{}
	var db string
	set(t, &OpenStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(path string, _ storage.NameRules, _ bool) (storage.Store, error) { db = path; return fake, nil }})
	st := testStore(t, nil)
	st.Cfg.Caps = OpenStore.Caps
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	if db != filepath.Join(st.Cfg.Data, DBName) {
		t.Fatalf("opened %q, not the wiki's %s", db, DBName)
	}
	return st, fake
}

// A store other than git's is opened on wiki.db in the wiki's folder;
// its landings tell the hook Committed with the version it gave; it
// lands no files written on disk (Paths, Also: refused, not written);
// its pages have no file; the format is noted without a commit; it is
// its own Side, and git-remote is said to be ignored.
func TestAStoreOtherThanGitsLandsAndTells(t *testing.T) {
	st, fake := openStoreFaked(t)
	var told []Commit
	st.Committed = func(c Commit) { told = append(told, c) }
	text := "# P\n"
	d, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: "Edit p", Writes: []storage.Write{{Rel: "p.md", Text: &text}}})
	if err != nil || d.Version != "7" || len(told) != 1 || told[0].User != "alice" || told[0].Sha != "7" || !told[0].Tells {
		t.Errorf("landed %+v, %v; told %+v", d, err, told)
	}
	p := filepath.Join(st.Cfg.Data, "p.md")
	for _, l := range []Landing{{Message: "Add p", Paths: []string{p}}, {Message: "Add q", Writes: []storage.Write{{Rel: "q.md", Text: &text}}, Also: []string{p}}} {
		if _, err := st.LandWrites(context.Background(), l); err == nil || !strings.Contains(err.Error(), "not written") {
			t.Errorf("%q: %v, want refused, not written", l.Message, err)
		}
	}
	if len(fake.landings) != 1 {
		t.Errorf("the store was handed %d landings, want the one", len(fake.landings))
	}
	if _, err := st.OpenPages(storage.NameRules{}).PagePath(context.Background(), "p"); err == nil {
		t.Error("a page handed a file on disk")
	}
	if err := st.NoteFormat(WikiFormat); err != nil || len(fake.landings) != 1 {
		t.Errorf("NoteFormat: %v, %d landings", err, len(fake.landings))
	}
	if st.Side() != storage.Store(fake) {
		t.Errorf("Side is %T, not the store", st.Side())
	}
	s := *st.Current.Load()
	s.GitRemote = "https://example.org/wiki.git"
	st.Current.Store(&s)
	if got := openStoreStderr(t, st.pointRemote); got != "Zonewiki: this wiki's store keeps no remote: git-remote is ignored\n" {
		t.Errorf("logged %q", got)
	}
}

// The start's folder check of a build that opens another store refuses a
// folder holding .git, pages or uploads, and one it can't read; it passes
// one holding .zone, .zone-format, the database's files and an empty
// _assets, the database not taken for a new wiki's files.
func TestTheStartsFolderCheckRefusesAGitWikiForAnotherStore(t *testing.T) {
	set(t, &OpenStore, &Opener{Caps: storage.Caps{History: true}})
	st := testStore(t, nil)
	data := t.TempDir()
	st.Cfg.Data = data
	for _, name := range append([]string{".zone/", "_assets/", FormatFileName}, DBFiles...) {
		if strings.HasSuffix(name, "/") {
			openStoreMust(t, os.Mkdir(filepath.Join(data, name), 0o777))
		} else {
			openStoreMust(t, os.WriteFile(filepath.Join(data, name), nil, 0o666))
		}
	}
	if err := st.StartFolderError(); err != nil {
		t.Fatalf("a SQLite wiki's folder refused: %v", err)
	}
	for _, name := range []string{"_assets/a.png", ".git/HEAD", "index.md"} {
		openStoreMust(t, os.MkdirAll(filepath.Dir(filepath.Join(data, name)), 0o777))
		openStoreMust(t, os.WriteFile(filepath.Join(data, name), nil, 0o666))
		if err := st.StartFolderError(); err == nil || !strings.Contains(err.Error(), "the SQLite store doesn't open") {
			t.Errorf("a folder holding %s: %v", name, err)
		}
		openStoreMust(t, os.RemoveAll(filepath.Join(data, strings.SplitN(name, "/", 2)[0])))
		openStoreMust(t, os.MkdirAll(filepath.Join(data, "_assets"), 0o777))
	}
	st.Cfg.Data = filepath.Join(data, "gone")
	if err := st.StartFolderError(); err == nil {
		t.Error("a folder that can't be read passed")
	}
}

// openStoreStderr: what f wrote on standard error (the log, oplog).
func openStoreStderr(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	openStoreMust(t, err)
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}

// openStoreMust: the test stops on err.
func openStoreMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
