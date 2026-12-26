package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// The start's folder check (StartFolderError) of Zonewiki's own build
// refuses a folder holding the SQLite store's database, whatever else it
// holds (OtherStoreError), and passes a git wiki's folder.
func TestTheStartsFolderCheckRefusesTheOtherStoresWiki(t *testing.T) {
	t.Parallel()
	// Never started: the subject is the start's check of the folder.
	st, err := NewIn(t.TempDir(), map[string]string{"main/index": "# Home\n"}, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	if err := WriteFormatIn(st.Cfg.Data); err != nil {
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

// openStoreFake: a store other than git's, as openStore opens it, that
// lands every landing as version "7", answers Unversioned with
// unversioned (or unErr), and nothing else (its other methods are a nil
// storage.Store's).
type openStoreFake struct {
	storage.Store
	landings    []storage.Landing
	unversioned []storage.Unversioned
	unErr       error
}

// Stat: no page is there; past a file (ENOTDIR) under "raw/"; a failed
// look under "unread/".
func (f *openStoreFake) Stat(_ context.Context, slug string) (storage.PageInfo, error) {
	if strings.HasPrefix(slug, "raw/") {
		return storage.PageInfo{}, fmt.Errorf("%q: %w: %w", slug, storage.ErrNotExist, syscall.ENOTDIR)
	}
	if strings.HasPrefix(slug, "unread/") {
		return storage.PageInfo{}, errors.New("the fake's lookup failed")
	}
	return storage.PageInfo{}, storage.ErrNotExist
}

// Unversioned: unversioned, those of ask.Rel where it names one; unErr.
func (f *openStoreFake) Unversioned(_ context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	var out []storage.Unversioned
	for _, u := range f.unversioned {
		if ask.Rel == "" || u.Rel == ask.Rel {
			out = append(out, u)
		}
	}
	return out, f.unErr
}

// Land: version 7, telling, its landing kept.
func (f *openStoreFake) Land(_ context.Context, l storage.Landing) (storage.Landed, error) {
	f.landings = append(f.landings, l)
	return storage.Landed{Version: "7", Tells: !l.Quiet}, nil
}

// openStoreFaked: a store whose pages openStore opens in an
// openStoreFake on the database in its folder, with a history, opened.
func openStoreFaked(t *testing.T) (*Store, *openStoreFake) {
	t.Helper()
	fake := &openStoreFake{}
	var db string
	setAlone(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(path string, _ storage.NameRules, _ bool) (storage.Store, error) { db = path; return fake, nil }})
	st := startedStore(t, nil)
	st.Cfg.Caps = openStore.Caps
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	if db != filepath.Join(st.Cfg.Data, DBName) {
		t.Fatalf("opened %q, not the wiki's %s", db, DBName)
	}
	return st, fake
}

// A store other than git's is opened on wiki.db in the wiki's folder;
// its landings tell the hook Committed with the version it gave; it
// lands no files written on disk (Paths, an Also file on disk: refused,
// not written), and takes an Also rel not on disk in as its own draft;
// its pages have no file; the format is noted without a commit; it is
// its own Side, and git-remote is said to be ignored.
func TestAStoreOtherThanGitsLandsAndTells(t *testing.T) {
	st, fake := openStoreFaked(t)
	var told []Commit
	st.Committed = func(c Commit) { told = append(told, c) }
	text := "# P\n"
	d, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: "Edit p", Writes: []storage.Write{{Rel: "main/p.md", Text: &text}}})
	if err != nil || d.Version != "7" || len(told) != 1 || told[0].User != "alice" || told[0].Sha.ID != "7" || !told[0].Tells {
		t.Errorf("landed %+v, %v; told %+v", d, err, told)
	}
	p := filepath.Join(st.Cfg.Data, "main", "p.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, l := range []Landing{{Message: "Add p", Paths: []string{p}}, {Message: "Add q", Writes: []storage.Write{{Rel: "main/q.md", Text: &text}}, Also: []string{p}}} {
		if _, err := st.LandWrites(context.Background(), l); err == nil || !strings.Contains(err.Error(), "not written") {
			t.Errorf("%q: %v, want refused, not written", l.Message, err)
		}
	}
	if len(fake.landings) != 1 {
		t.Errorf("the store was handed %d landings, want the one", len(fake.landings))
	}
	if _, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: "Save r", Also: []string{filepath.Join(st.Cfg.Data, "main", "r.md")}}); err != nil ||
		len(fake.landings) != 2 || !slices.Equal(fake.landings[1].Also, []string{"main/r.md"}) {
		t.Errorf("a draft's rel in Also: %v, handed %+v", err, fake.landings)
	}
	if _, err := st.OpenPages(storage.NameRules{}).PagePath(context.Background(), "main/p"); err == nil {
		t.Error("a page handed a file on disk")
	}
	if _, err := st.OpenPages(storage.NameRules{}).PagePath(context.Background(), "raw/x"); !errors.Is(err, syscall.ENOTDIR) {
		t.Errorf("a page past a file: %v, want the store's ENOTDIR", err)
	}
	for _, slug := range []string{"notes/x", "unread/x"} { // nothing on its way; a failed look
		if _, err := st.OpenPages(storage.NameRules{}).PagePath(context.Background(), slug); !errors.Is(err, storage.ErrNoFile) {
			t.Errorf("%s: %v, want no file (ErrNoFile)", slug, err)
		}
	}
	if err := st.NoteFormat(); err != nil || len(fake.landings) != 2 {
		t.Errorf("NoteFormat: %v, %d landings", err, len(fake.landings))
	}
	if st.Side() != storage.Store(fake) {
		t.Errorf("Side is %T, not the store", st.Side())
	}
	s := *st.Current.Load()
	s.GitRemote = "https://example.org/wiki.git"
	st.Current.Store(&s)
	if got := openStoreStderr(t, st.sayRemoteIgnored); got != "Zonewiki: this wiki's store keeps no remote: git-remote is ignored\n" {
		t.Errorf("logged %q", got)
	}
}

// The start's folder check of a build that opens another store refuses a
// folder holding .git, pages or uploads, and one it can't read; it passes
// one holding .zone, .zone-format, the database's files and an empty
// _assets, the database not taken for a new wiki's files.
func TestTheStartsFolderCheckRefusesAGitWikiForAnotherStore(t *testing.T) {
	setAlone(t, &openStore, &Opener{Caps: storage.Caps{History: true}})
	// Never started: the subject is the start's check of the folder.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	data := t.TempDir()
	st.Cfg.Data = data
	for _, name := range append([]string{".zone/", "_assets/", FormatFileName}, DBFiles()...) {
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
	plaintest.Alone(t)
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

// openStoreReads: a store other than git's for the store's own reads
// (openedStore): its Log hands authors (or fails with logErr), its
// Folders answers folders (or fails with foldersErr, and with topErr for
// its top alone); closed counts its Close calls.
type openStoreReads struct {
	storage.Store
	authors                    []string
	folders                    []string
	logErr, foldersErr, topErr error
	closed                     int
}

// Log: each of authors, or logErr.
func (f *openStoreReads) Log(_ context.Context, _ storage.LogAsk, see func(storage.Change) bool) error {
	for _, a := range f.authors {
		if !see(storage.Change{Author: a}) {
			break
		}
	}
	return f.logErr
}

// Folders: folders, or foldersErr; topErr for the top ("").
func (f *openStoreReads) Folders(_ context.Context, dir string) ([]string, error) {
	if dir == "" && f.topErr != nil {
		return nil, f.topErr
	}
	return f.folders, f.foldersErr
}

// Close: counted.
func (f *openStoreReads) Close() error { f.closed++; return nil }

// Before the pages are opened (a start, a command), the store's own
// reads of who made versions and which folders hold pages open the
// other store for them alone and close it; what it can't open or read
// refuses the start, never "no users": an open that fails, a log that
// fails, a listing that fails. The history is the store OpenPages
// opened, an error before. A user's version is named past
// Zonewiki's own (no author); folders, the first by name.
func TestTheStoresOwnReadsOfAnotherStoreRefuseWhatTheyCantRead(t *testing.T) {
	var fake *openStoreReads
	var openErr error
	setAlone(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(string, storage.NameRules, bool) (storage.Store, error) {
			if openErr != nil {
				return nil, openErr
			}
			return fake, nil
		}})
	// Never started: the subject is the reads before the pages are opened.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps = openStore.Caps
	openStoreMust(t, os.WriteFile(filepath.Join(st.Cfg.Data, DBName), nil, 0o666)) // the fake's database: there
	broken := io.ErrUnexpectedEOF
	for _, c := range []struct {
		what string
		fake openStoreReads
		open error
		says string
	}{
		{"an open that fails", openStoreReads{}, broken, "history can't be read"},
		{"a log that fails", openStoreReads{logErr: broken}, nil, "history can't be read"},
		{"a listing that fails", openStoreReads{foldersErr: broken}, nil, "can't be listed"},
		{"a user's version", openStoreReads{authors: []string{"", "bob", "carol"}}, nil, "bob made changes"},
		{"a folder", openStoreReads{folders: []string{"private/zed", "private/anna"}}, nil, "private/anna holds a folder"},
	} {
		fake, openErr = &c.fake, c.open
		if err := st.HadUsersBefore(); err == nil || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), "private/private") {
			t.Errorf("%s: %v, want refused: %s", c.what, err, c.says)
		}
		if c.open == nil && fake.closed == 0 {
			t.Errorf("%s: the store opened for the reads is left open", c.what)
		}
	}
	fake, openErr = &openStoreReads{authors: []string{""}}, nil
	if err := st.HadUsersBefore(); err != nil {
		t.Errorf("Zonewiki's own version alone: %v", err)
	}
	if _, _, _, err := st.history(); err == nil {
		t.Error("history before the pages are opened: answered")
	}
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	h, _, cancel, err := st.history()
	if err != nil || h != storage.History(fake) {
		t.Fatalf("history: %T, %v; want the store OpenPages opened", h, err)
	}
	cancel()
}

// A wiki said to be not named yet on another store (SQLite) whose top
// can't be listed is refused by StartKind, saying why it was looked at
// (reposLostUsers), never left never named.
func TestALostTopFolderListingRefusesTheStart(t *testing.T) {
	fake := &openStoreReads{topErr: io.ErrUnexpectedEOF}
	setAlone(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(string, storage.NameRules, bool) (storage.Store, error) { return fake, nil }})
	// Never started: the subject is the folder before its start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps = openStore.Caps
	openStoreMust(t, os.WriteFile(filepath.Join(st.Cfg.Data, DBName), nil, 0o666))
	openStoreMust(t, WriteUnnamedIn(st.Cfg.Data))
	kind, err := st.StartKind()
	if err == nil || kind != NotNamed {
		t.Fatalf("the top that can't be listed: %v, %v; want refused", kind, err)
	}
	for _, says := range []string{". in " + st.Cfg.Data + " can't be looked at", "whether the wiki had users", io.ErrUnexpectedEOF.Error()} {
		if !strings.Contains(err.Error(), says) {
			t.Errorf("the refusal %q doesn't say %q", err, says)
		}
	}
}

// openStoreShut: an openStoreFake that counts its Close calls, each
// failing with err.
type openStoreShut struct {
	*openStoreFake
	closed int
	err    error
}

// Close: counted, err.
func (s *openStoreShut) Close() error { s.closed++; return s.err }

// NewIn lands a test's pages in the store openStore opens (one landing,
// by a handle closed after it) and makes none for no pages; the store
// OpenPages opened is closed when it is left, by the next folder's
// OpenPages and by ClosePages (a failed close only logged), and the git
// store's ClosePages does nothing.
func TestAStoreOtherThanGitsIsClosedWhenLeft(t *testing.T) {
	var opened []*openStoreShut
	setAlone(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(string, storage.NameRules, bool) (storage.Store, error) {
			s := &openStoreShut{openStoreFake: &openStoreFake{}, err: io.ErrClosedPipe}
			opened = append(opened, s)
			return s, nil
		}})
	// Never started (here and below): the subject is the handles NewIn and
	// OpenPages open and close, counted.
	newStore := func(pages map[string]string) *Store {
		t.Helper()
		st, err := NewIn(t.TempDir(), pages, "", func(Commit) {}, func(old, s *Settings) {}, func() {})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { settleStore(st) })
		return st
	}
	if newStore(nil); len(opened) != 0 {
		t.Fatalf("no pages, yet %d stores opened", len(opened))
	}
	st := newStore(map[string]string{"main/a": "# A\n"})
	if len(opened) != 1 || opened[0].closed != 1 || len(opened[0].landings) != 1 || len(opened[0].landings[0].Writes) != 1 || opened[0].landings[0].Writes[0].Rel != "main/a.md" {
		t.Fatalf("NewIn's pages: %d opened, %+v", len(opened), opened[0])
	}
	if st.Cfg.Caps != openStore.Caps {
		t.Errorf("NewIn's caps %+v, not the store's", st.Cfg.Caps)
	}
	rules := storage.NameRules{Page: func(string) bool { return true }}
	st.OpenPages(rules)
	st.Cfg.Data = t.TempDir()
	st.OpenPages(rules)
	st.ClosePages()
	st.ClosePages() // nothing open: nothing closed again
	if len(opened) != 3 || opened[1].closed != 1 || opened[2].closed != 1 {
		t.Errorf("%d opened; closed %d and %d times, want once each", len(opened), opened[1].closed, opened[2].closed)
	}
	setAlone(t, &openStore, nil)
	git := newStore(map[string]string{"main/a": "# A\n"})
	git.SplitStores([]storage.StoreKey{"main"})
	git.OpenPages(rules)
	git.ClosePages()
	if _, err := storage.Exists(context.Background(), git.OpenPages(rules), "main/a"); err != nil {
		t.Errorf("the git store after ClosePages: %v", err)
	}
}

// On a store other than git's, a text's writer is the one its history
// names (Writer, Writers, Drafts: its Unversioned, with its Since), never
// the git drafts noted in memory; a hand edit names none; a history that fails, or a store not
// opened, is an error, never "no writer".
func TestAStoreOtherThanGitsWritersAreItsHistorys(t *testing.T) {
	st, fake := openStoreFaked(t)
	st.repoOf("").drafts.NoteDraft(st.Cfg.Data, "main/p.md", "mallory", nil)
	since := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	fake.unversioned = []storage.Unversioned{{Rel: "main/p.md", How: storage.Changed, Writers: []string{"alice"}, Since: since}, {Rel: "main/h.md", How: storage.Changed}}
	if w, err := st.Writer("main/p.md"); w != "alice" || err != nil {
		t.Errorf("p's writer: %q, %v", w, err)
	}
	if w, err := st.Writer("main/h.md"); w != "" || err != nil {
		t.Errorf("a hand edit's writer: %q, %v", w, err)
	}
	if ws, err := st.Writers(); err != nil || !maps.Equal(ws, map[string]string{"main/p.md": "alice"}) {
		t.Errorf("writers: %v, %v", ws, err)
	}
	if ds, err := st.Drafts(); err != nil || !maps.EqualFunc(ds, map[string]storage.Unversioned{"main/p.md": {Rel: "main/p.md", Writers: []string{"alice"}, Since: since}}, func(a, b storage.Unversioned) bool { return reflect.DeepEqual(a, b) }) {
		t.Errorf("drafts: %v, %v", ds, err)
	}
	fake.unErr = errors.New("the history failed")
	if _, err := st.Writer("main/p.md"); err == nil {
		t.Error("a failed history's writer read as none")
	}
	if _, err := st.Writers(); err == nil {
		t.Error("a failed history's writers read as none")
	}
	if _, err := st.Drafts(); err == nil {
		t.Error("a failed history's drafts read as none")
	}
	// Never started: a store never opened.
	unopened, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(unopened) })
	unopened.Cfg.Caps = openStore.Caps
	if _, err := unopened.Writers(); err == nil {
		t.Error("the writers of a store not opened read as none")
	}
	st.NoteDraft(filepath.Join(st.Cfg.Data, "main", "q.md"), "bob")
	if w, _, _ := st.repoOf("").drafts.DraftOf(st.Cfg.Data, "main/q.md"); len(w) != 0 {
		t.Errorf("NoteDraft noted %q in git's drafts on another store", w)
	}
}

// UseStore sets the opener the store is kept in (openStore), nil again for
// the git store; Environ reads the process's
// environment. The package exports no variable, so these are the doors'
// way to the opener and the environment (storedoors_guard_test.go). Not
// parallel: the opener is the process's.
func TestUseStoreSetsTheOpenerInUse(t *testing.T) {
	before := openStore
	t.Cleanup(func() { openStore = before })
	o := &Opener{Caps: storage.Caps{History: true}}
	if UseStore(o); openStore != o {
		t.Errorf("after UseStore(o) the opener in use is %p, want %p", openStore, o)
	}
	if UseStore(nil); openStore != nil {
		t.Errorf("after UseStore(nil) the opener in use is %p, want nil (git)", openStore)
	}
	t.Setenv("ZONE_ENVIRON_TEST", "x")
	if got := Environ("ZONE_ENVIRON_TEST"); got != "x" {
		t.Errorf("Environ read %q, want the environment's %q", got, "x")
	}
}

// openStoreSized: an openStoreFake whose entries hold size bytes (Size),
// and Read answers that the page isn't there.
type openStoreSized struct {
	*openStoreFake
	size int64
}

// Size: size, what its entries hold now.
func (s *openStoreSized) Size(context.Context) (int64, error) { return s.size, nil }

// Read: no page.
func (s *openStoreSized) Read(context.Context, string) (string, storage.Stamp, error) {
	return "", storage.Stamp{}, storage.ErrNotExist
}

// The storage-max figure of a store openStore names is its files' size
// on disk (the database keeps a deleted page's bytes, its old versions),
// not what its entries hold now: delete and upload again can't take the
// files past the limit.
func TestAStoreOtherThanGitsUsageIsItsFilesOnDisk(t *testing.T) {
	setAlone(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(string, storage.NameRules, bool) (storage.Store, error) {
			return &openStoreSized{openStoreFake: &openStoreFake{}, size: 10}, nil
		}})
	st := startedStore(t, nil)
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	for name, n := range map[string]int{DBName: 5000, DBName + "-wal": 700} {
		if err := os.WriteFile(filepath.Join(st.Cfg.Data, name), make([]byte, n), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	freshUsage(t, st)
	if got, err := st.UsedBytes(true); err != nil || got < 5700 {
		t.Errorf("UsedBytes = %d, %v; want at least the database's 5700 bytes on disk", got, err)
	}
}

// The Pages OpenPages handed out over a store openStore names, held
// across ClosePages, fail every call after it (router.ErrClosed) and
// open no store again.
func TestAStoreOtherThanGitsClosedPagesRefuse(t *testing.T) {
	opened := 0
	setAlone(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(string, storage.NameRules, bool) (storage.Store, error) {
			opened++
			return &openStoreSized{openStoreFake: &openStoreFake{}}, nil
		}})
	st := startedStore(t, nil)
	opened = 0 // the start's own reads
	pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	if _, _, err := pages.Read(context.Background(), "main/a"); !errors.Is(err, storage.ErrNotExist) || opened != 1 {
		t.Fatalf("before ClosePages: %v, %d opened", err, opened)
	}
	st.ClosePages()
	if _, _, err := pages.Read(context.Background(), "main/a"); !errors.Is(err, router.ErrClosed) {
		t.Errorf("Read after ClosePages: %v, want ErrClosed", err)
	}
	if err := pages.Names(context.Background(), storage.Whole(), func(string) bool { return true }); !errors.Is(err, router.ErrClosed) {
		t.Errorf("Names after ClosePages: %v, want ErrClosed", err)
	}
	if opened != 1 {
		t.Errorf("%d stores opened, want the one: none opened again after ClosePages", opened)
	}
}
