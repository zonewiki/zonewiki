// Which store keeps the wiki (OpenStore): the git store of the wiki's
// folder, Zonewiki's own, or one a build hands in (the tagged build's
// SQLite store, go/sqlitestore.go); the folder checked for the other
// store's files before anything is written there (OtherStoreError); and
// the opened store's optional pieces (Side).

package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// DBName: the SQLite store's database in the wiki's folder, beside .zone
// (the database is content, .zone is local); SQLite keeps its -wal and
// -shm files beside it (DBFiles).
const DBName = "wiki.db"

// DBFiles: the database's files, each the SQLite store's alone: no
// build that keeps the wiki as files serves or commits a folder holding
// one (OtherStoreError).
var DBFiles = []string{DBName, DBName + "-wal", DBName + "-shm"}

// Opener: a store other than git's: what it can do (Caps, set on Cfg by
// LoadConfig) and how it is opened (Open): on its database db (DBName in
// the wiki's folder), holding to rules, synced at every write where sync
// (Config.Sync).
type Opener struct {
	Caps storage.Caps
	Open func(db string, rules storage.NameRules, sync bool) (storage.Store, error)
}

// OpenStore: the store a build opens the wiki in; nil in Zonewiki's own
// build: the git store. Set before the wiki's settings are loaded (main,
// through wiki.UseStore), never after.
var OpenStore *Opener

// diskless: a store other than git's as Pages, in the wiki's store st:
// its pages are no files on disk, so PagePath refuses (errNotOnDisk): a
// read or write by a page's file (SafePath) is refused, never handed a
// path outside the store; and each version it lands does what the git
// store's do (Land: landed).
type diskless struct {
	storage.Store
	st *Store
}

// errNotOnDisk: PagePath's answer on a store whose pages are no files.
var errNotOnDisk = errors.New("this wiki's store keeps no page as a file on disk: refused, nothing read or written")

// PagePath: errNotOnDisk, no file.
func (diskless) PagePath(context.Context, string) (string, error) { return "", errNotOnDisk }

// Land: the store's Land, then, for a version it made, what a version
// does (landed: counted, the hook Committed told unless the test's stop
// at StepTell says no), as the git store's hooks do.
func (d diskless) Land(ctx context.Context, l storage.Landing) (storage.Landed, error) {
	landed, err := d.Store.Land(ctx, l)
	if err == nil && landed.Version != "" {
		d.st.landed(asStore(nil, l), landed)
	}
	return landed, err
}

// openPages: the store OpenStore names, opened on the database in the
// folder data with rules, as Pages.
func (st *Store) openPages(data string, rules storage.NameRules) (Pages, error) {
	s, err := OpenStore.Open(filepath.Join(data, DBName), rules, st.Cfg.Sync)
	if err != nil {
		return nil, err
	}
	return diskless{s, st}, nil
}

// Side: the opened store's optional pieces, to ask storage.MergerOf,
// RemoteOf and UpkeepOf of: the git side (gitSide), or the store OpenStore
// opened (nil before OpenPages opened it: it has none then).
func (st *Store) Side() any {
	if OpenStore == nil {
		return gitSide{st}
	}
	st.pageStore.Lock()
	defer st.pageStore.Unlock()
	if d, ok := st.pageStore.pages.(diskless); ok && st.pageStore.data == st.Cfg.Data {
		return d.Store
	}
	return nil
}

// OtherStoreError: why this build doesn't use the wiki's folder because
// the other store keeps a wiki there, asked first at a start, before
// anything is written in it. Zonewiki's own build (the git store) refuses
// a folder holding any of DBFiles: it would commit the database to git
// and serve an empty wiki beside it. A build that opens another store
// (OpenStore) refuses one holding .git or anything but .zone,
// .zone-format, DBFiles and an empty _assets: it would serve an empty
// wiki beside the pages. A folder (or file) that can't be looked at is
// refused too, never read as nothing there.
func (st *Store) OtherStoreError() error {
	data := st.Cfg.Data
	if OpenStore == nil {
		for _, name := range DBFiles {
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
		case slices.Contains(DBFiles, name), name == people.StateDirName && e.IsDir(), name == FormatFileName:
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
