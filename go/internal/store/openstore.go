// Which store keeps the wiki (openStore): the git store of the wiki's
// folder, Zonewiki's own, or one a build hands in (the tagged build's
// SQLite store, go/sqlitestore.go); the folder checked for the other
// store's files before anything is written there (OtherStoreError); and
// the opened store's optional pieces (Side).

package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// DBName: the SQLite store's database in the wiki's folder, beside .zone
// (the database is content, .zone is local); SQLite keeps its -wal and
// -shm files beside it (DBFiles).
// Open to tests and their helpers alone: adopt's plant it to be refused,
// those on the SQLite store find the database by it.
//
//zone:door main_test wikitest storetest accesstest sqlite_test
const DBName = "wiki.db"

// DBFiles: the database's files, each the SQLite store's alone: no
// build that keeps the wiki as files serves or commits a folder holding
// one (OtherStoreError). A function, as the package exports no variable.
func DBFiles() []string { return []string{DBName, DBName + "-wal", DBName + "-shm"} }

// Opener: a store other than git's: what it can do (Caps, set on Cfg by
// LoadConfig) and how it is opened (Open): on its database db (DBName in
// the wiki's folder), holding to rules, synced at every write where sync
// (Config.Sync).
// Open to main and storetest as what UseStore takes.
//
//zone:door main storetest sqlite_test
type Opener struct {
	Caps storage.Caps
	Open func(db string, rules storage.NameRules, sync bool) (storage.Store, error)
}

// openStore: the store a build opens the wiki in; nil in Zonewiki's own
// build: the git store. Set before the wiki's settings are loaded (main,
// through UseStore), never after. Unexported, as the package exports no
// variable: a door may set it (UseStore, main's) but nobody can read it and
// open a second store on the wiki's folder. Which store it is, the code
// above asks Store.KeptWhole; a test, storetest.
var openStore *Opener

// UseStore: the wiki is kept in the store o opens (openStore); nil: the
// git store. Called by main before anything opens the wiki, and by the
// tests that run a layer on another store.
// Never while the server runs: that would flip the store under the open
// wiki, its drafts and landings (data loss).
//
//zone:door main storetest sqlite_test
func UseStore(o *Opener) { openStore = o }

// diskless: a store other than git's as Pages, in the wiki's store st:
// its pages are no files on disk, so PagePath refuses (storage.ErrNoFile): a
// read or write by a page's file (SafePath) is refused, never handed a
// path outside the store; and each version it lands does what the git
// store's do (Land: landed).
type diskless struct {
	storage.Store
	st *Store
}

// PagePath: storage.ErrNoFile, no file; but the store's error where a
// file is on the page's way (syscall.ENOTDIR), as the git store's
// PagePath answers: no page's name (access.PageNamed), so a write there
// is told a file is in its way. Any other answer of the store, a failed
// one too, is ErrNoFile as before: what is read or written is judged by
// the store again (its Land refuses a write through a file). A slug of no
// folder has nothing on its way: the store isn't asked.
func (d diskless) PagePath(ctx context.Context, slug string) (string, error) {
	if !strings.Contains(slug, "/") {
		return "", storage.ErrNoFile
	}
	if _, err := d.Stat(ctx, slug); errors.Is(err, syscall.ENOTDIR) {
		return "", err
	}
	return "", storage.ErrNoFile
}

// Land: the store's Land as the git store's is made (under CommitMu, so
// its version and its hook come in the order of every other commit's;
// the test's stop at StepCommit first: nothing written), its version's
// author a visitor's as on git (people.VisitorAuthor, commitAuthor's),
// then, for a version it made, what a version does (landed: counted, the
// hook Committed told unless the test's stop at StepTell says no), as the
// git store's hooks do. A draft keeps its writer as the user it is.
func (d diskless) Land(ctx context.Context, l storage.Landing) (storage.Landed, error) {
	d.st.CommitMu.Lock()
	defer d.st.CommitMu.Unlock()
	if err := d.st.landStep(StepCommit, asStore(nil, l)); err != nil {
		return storage.Landed{}, err
	}
	as := l
	if as.User == Visitor && !as.Draft {
		as.User = people.VisitorAuthor
	}
	landed, err := d.Store.Land(ctx, as)
	if err == nil && landed.Version != "" {
		d.st.landed(nil, asStore(nil, l), landed)
	}
	return landed, err
}

// Close: the store's handles closed (closeStore's io.Closer), so the
// router closing its stores closes this one.
func (d diskless) Close() error {
	if c, ok := d.Store.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

// openPages: the store openStore names, opened on the database in the
// folder data with rules, as the wiki's store "" (diskless).
func (st *Store) openPages(data string, rules storage.NameRules) (storage.Store, error) {
	s, err := openStore.Open(filepath.Join(data, DBName), rules, st.Cfg.Sync)
	if err != nil {
		return nil, err
	}
	return diskless{s, st}, nil
}

// readRules: the name rules of a store opened for the store's own reads
// (openedStore): every name, as they read versions and folders, no page
// handed out.
var readRules = storage.NameRules{Page: func(string) bool { return true }, File: func(string) bool { return true }}

// pagesOpened: the store openStore names as OpenPages opened it for the
// wiki's folder; false where it hasn't.
func (st *Store) pagesOpened() (storage.Store, bool) {
	st.pageStore.Lock()
	r, open := st.pageStore.router, st.pageStore.data == st.Cfg.Data
	st.pageStore.Unlock()
	if r == nil || !open || openStore == nil {
		return nil, false
	}
	e, err := r.Store("") // opened by OpenPages already
	d, ok := e.Raw.(diskless)
	if err != nil || !ok {
		return nil, false
	}
	return d.Store, true
}

// openedStore: the store openStore names, for the store's own reads (who
// made versions, which folders hold something, its history): the one
// OpenPages opened for the folder, or, before it is (a start, a command),
// one opened on its database for these reads alone (readRules), closed
// by done. No database there (a first start's folder, which the start
// and the commands checked before: OtherStoreError): nil, none made, as
// it has no version and no folder. An error where it can't be looked at
// or opened: never "nothing there".
func (st *Store) openedStore() (s storage.Store, done func(), err error) {
	if s, ok := st.pagesOpened(); ok {
		return s, func() {}, nil
	}
	switch _, err := os.Lstat(filepath.Join(st.Cfg.Data, DBName)); {
	case errors.Is(err, fs.ErrNotExist):
		return nil, func() {}, nil
	case err != nil:
		return nil, nil, err
	}
	if s, err = openStore.Open(filepath.Join(st.Cfg.Data, DBName), readRules, st.Cfg.Sync); err != nil {
		return nil, nil, err
	}
	return s, func() { closeStore(s) }, nil
}

// closeStore: s closed where it holds something open (io.Closer: the
// SQLite store's database handle); its error only logged, as nothing
// waits on it.
func closeStore(s any) {
	if c, ok := s.(io.Closer); ok {
		if err := c.Close(); err != nil {
			oplog.Logf("the store couldn't be closed: %v", err)
		}
	}
}

// ClosePages: the store openStore names, as OpenPages opened it, closed
// and forgotten (the next OpenPages opens it again), so that the wiki's
// folder can go (Wiki.Settle, at the end of a test or the process). The
// git store holds nothing open: nothing to do.
// Open to storetest, which closes the pages so that they open wrapped.
//
//zone:door storetest
func (st *Store) ClosePages() {
	st.pageStore.Lock()
	defer st.pageStore.Unlock()
	if openStore != nil && st.pageStore.router != nil {
		closeRouter(st.pageStore.router)
		st.pageStore.pages, st.pageStore.data, st.pageStore.router = nil, "", nil
	}
}

// storeUsersInHistory: usersInHistory on the store openStore names: the
// author of a version of its history (its Log of the whole wiki) that a
// user made, a visitor too (people.VisitorAuthor, as git's history counts
// one: only a named wiki has visitors), "" if only Zonewiki made them
// (no author). A history that can't be read is an error.
func (st *Store) storeUsersInHistory() (string, error) {
	s, done, err := st.openedStore()
	if err != nil {
		return "", fmt.Errorf("the wiki's history can't be read, to see whether it had users: %v", err)
	}
	defer done()
	user := ""
	if s == nil {
		return "", nil // no database yet: no version
	}
	err = s.Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool {
		user = c.Author
		return user == ""
	})
	if err != nil {
		return "", fmt.Errorf("the wiki's history can't be read, to see whether it had users: %v", err)
	}
	return user, nil
}

// storeFirstFolder: firstFolder on the store openStore names: the first
// folder in dir (by name, a rel: "private/carol") that holds a page or a
// file at any depth (its Folders), "" where none does or there is no
// database yet; an error where it can't be listed.
func (st *Store) storeFirstFolder(dir string) (string, error) {
	s, done, err := st.openedStore()
	if err == nil && s != nil {
		defer done()
		var folders []string
		if folders, err = s.Folders(context.Background(), dir); err == nil && len(folders) > 0 {
			return slices.Min(folders), nil // rels: "private/carol"
		}
	}
	if err != nil {
		return "", fmt.Errorf("%s/ can't be listed, to see whether it holds a user's or a group's pages: %v", dir, err)
	}
	return "", nil
}

// Side: the opened store's optional pieces, to ask storage.UpkeepOf
// of: the git side (gitSide), or the store openStore
// opened (nil before OpenPages opened it: it has none then).
func (st *Store) Side() any {
	if openStore == nil {
		return gitSide{st}
	}
	if s, ok := st.pagesOpened(); ok {
		return s
	}
	return nil
}

// OtherStoreError: why this build doesn't use the wiki's folder because
// the other store keeps a wiki there, asked first at a start, before
// anything is written in it. Zonewiki's own build (the git store) refuses
// a folder holding any of DBFiles: it would commit the database to git
// and serve an empty wiki beside it. A build that opens another store
// (openStore) refuses one holding .git or anything but .zone,
// .zone-format, DBFiles and an empty _assets: it would serve an empty
// wiki beside the pages. A folder (or file) that can't be looked at is
// refused too, never read as nothing there.
// Open to main, whose commands ask whether they may go on: no page.
//
//zone:door main
func (st *Store) OtherStoreError() error {
	data := st.Cfg.Data
	if openStore == nil {
		for _, name := range DBFiles() {
			switch _, err := os.Lstat(filepath.Join(data, name)); {
			case err == nil:
				return fmt.Errorf("%s holds %s, a wiki kept in a SQLite database, which this build of Zonewiki doesn't open "+
					"(it would serve an empty wiki and commit the database to git). "+
					"Start the build with the SQLite store on it (ZONE_STORE=sqlite), or set ZONE_DATA to another folder.", data, name)
			case !errors.Is(err, fs.ErrNotExist):
				return fmt.Errorf("%s can't be looked for in %s (%v): Zonewiki doesn't start on a folder it can't check", name, data, err)
			}
		}
		return nil
	}
	entries, err := os.ReadDir(data)
	if err != nil {
		return fmt.Errorf("%s can't be read (%v): Zonewiki doesn't start on a folder it can't check", data, err)
	}
	for _, e := range entries {
		name := e.Name()
		switch {
		case slices.Contains(DBFiles(), name), name == people.StateDirName && e.IsDir(), name == OldFormatFileName:
			continue
		case name == "_assets" && e.IsDir():
			files, err := os.ReadDir(filepath.Join(data, name))
			if err == nil && len(files) == 0 {
				continue
			}
		}
		return fmt.Errorf("%s holds %s: a wiki kept as files (the git store's), which the SQLite store doesn't open "+
			"(it would serve an empty wiki beside them). "+
			"Start Zonewiki's own store on it (no ZONE_STORE), or set ZONE_DATA to another, empty folder.", data, name)
	}
	return nil
}

// noneOnDisk: nil where l, on the store openStore names, hands in no file
// written on disk: no Paths, and no Also rel (also) that is a file or
// folder in the wiki's folder, which the store would leave out of its
// version unsaid. An Also rel not on disk is the store's own draft. One
// that can't be looked at is refused too, never read as not there.
func (st *Store) noneOnDisk(l *Landing, also []string) error {
	if len(l.Paths) > 0 {
		return fmt.Errorf("commit %q: files on disk don't land in this wiki's store: not written", l.Message)
	}
	for _, rel := range also {
		switch _, err := os.Lstat(filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))); {
		case err == nil:
			return fmt.Errorf("commit %q: files on disk (%s) don't land in this wiki's store: not written", l.Message, rel)
		case !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("commit %q: %s can't be looked for on disk (%v): not written", l.Message, rel, err)
		}
	}
	return nil
}
