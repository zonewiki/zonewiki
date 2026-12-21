// The start's stores (design-6e section 2, S4's root and S5–S7): a .git
// at the root of a wiki kept in a repository per space refused
// (rootRepoError), the temp folders of first writes a stop cut off
// cleared, a new wiki's main store made before its format file is
// written, and each root entry no store's said in the log (StartFolder).

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// storeTempPrefix: the start of the name of the temp folder in .zone/tmp
// a store is made in on its first write (storeMadeIn), cleared at a start
// (dropStoreTemps).
const storeTempPrefix = "store-"

// mainStore: the main space's store key under SpaceStores.
const mainStore = storage.StoreKey(place.MainSpaceName)

// rootRepoError: why a start won't take a wiki in ReposFormat, or a new
// one (no format file), which the start makes one, whose folder has a
// .git at its root: no repository holds another, and git would take the
// spaces' files for the root repository's (F13: each space's own check,
// outerRepo, doesn't see it once the space has its .git). Said once, for
// the root; for a new one, zonewiki space adopt (the repository made a
// space) and zonewiki format (an older wiki) named, never --init
// (NewWikiError, asked after, leaves a .git to this). An error too where the format file or the .git can't be
// looked at.
func (st *Store) rootRepoError() error {
	git, err := history.HasGitDir(st.Cfg.Data)
	if err != nil || !git {
		return err
	}
	n, err := st.ReadWikiFormat()
	switch {
	case err != nil || n != 0 && n != ReposFormat:
		return err // an older format: refused by the format's check
	case n == 0:
		return fmt.Errorf("%s has a git repository at its root and isn't a wiki yet (no %s). A wiki keeps each space's "+
			"pages in a repository of its own (main/ the main space's) and commits into no other: to make that repository "+
			"a space of a wiki, use zonewiki space adopt; if the folder is an older wiki's, run zonewiki format; else move "+
			"the repository away, or set ZONE_DATA to an empty folder or to your wiki", st.Cfg.Data, FormatFileName)
	}
	return fmt.Errorf("%s has a git repository at its root; this Zonewiki keeps each space of the wiki in a "+
		"repository of its own in that folder (format %d), and no repository holds another: move the root's "+
		"repository away (it is no space's), then start again", st.Cfg.Data, ReposFormat)
}

// StartFolder: the start's stores, after the folder's lock and its
// checks (the format's, StartFolderError): the stores a stop cut off on
// their first write once in place listed (listPlacedStores), their temp
// folders and those of stores never in place cleared (dropStoreTemps); for a new
// wiki (no format file: the format's check let it through as new) main's
// repository made as a first write makes a store (newWikiMain), then the
// format file written last (ReposFormat, durable) and the folder taken
// again, a store per space now (TakeFolder); a wiki in ReposFormat
// without main/ refused (mainMissing); on a store that keeps a wiki
// whole (openStore: SQLite) no repository, a new wiki's database made
// and then its format file (storeNewWiki), and one in ReposFormat
// without its database refused (storeMissing); s put in effect and the
// stores read (StartStores), each root entry no store's said in the log
// (logNoOnes). A stop before the file leaves no format file and main/
// as made (newWikiMainLeft), or none, still a new wiki
// that the next start finishes; never the file without main/. Its error
// stops the start.
func (st *Store) StartFolder(s *Settings) error {
	kept, err := st.listPlacedStores("")
	if err != nil {
		return err
	}
	if err := st.dropStoreTemps(kept); err != nil {
		return err
	}
	n, err := st.ReadWikiFormat()
	if err != nil {
		return fmt.Errorf("%s can't be read: %v", FormatFileName, err)
	}
	switch {
	case n == 0 && openStore != nil:
		if err := st.storeNewWiki(); err != nil {
			return err
		}
	case n == 0:
		made, err := st.newWikiMain()
		if err != nil {
			return err
		}
		if err := st.madeWikiFormat(made); err != nil {
			return fmt.Errorf("%s can't be written (%v): mend that (the folder, its owner, the disk) and start again", FormatFileName, err)
		}
		if err := st.TakeFolder(st.Cfg); err != nil {
			return err
		}
	case n == ReposFormat && openStore == nil:
		if err := st.mainMissing(); err != nil {
			return err
		}
	case n == ReposFormat:
		if err := st.storeMissing(); err != nil {
			return err
		}
	}
	noOnes, err := st.StartStores(s)
	if err != nil {
		return err
	}
	return st.logNoOnes(noOnes)
}

// storeNewWiki: a new wiki on a store that keeps a wiki whole
// (openStore: SQLite): no repository to make; the format file written,
// saying the new paths, as TakeFolder took it already, where the store
// holds nothing (storeNewWikiError): written before StartKind, it must
// not make a wiki that had users one in format 4 never named. The
// database made first (opened and closed), so that the format file is
// never there without it (storeMissing), as git's is never without main/;
// a wiki.db or its -wal, -shm SQLite mustn't open refused first
// (storeNewFilesRefused), nothing written.
func (st *Store) storeNewWiki() error {
	if err := st.storeNewFilesRefused(); err != nil {
		return err
	}
	if err := st.storeNewWikiError(); err != nil {
		return err
	}
	s, err := openStore.Open(filepath.Join(st.Cfg.Data, DBName), readRules, st.Cfg.Sync)
	if err != nil {
		return fmt.Errorf("%s can't be made in %s (%v): mend that (the folder, its owner, the disk) and start again", DBName, st.Cfg.Data, err)
	}
	closeStore(s)
	if _, err := st.WriteWikiFormat(ReposFormat); err != nil {
		return fmt.Errorf("%s can't be written (%v): mend that (the folder, its owner, the disk) and start again", FormatFileName, err)
	}
	return nil
}

// storeNewWikiError: why the store openStore names, in a folder without
// a format file, is no new wiki: it holds a folder (main's too) or a
// user's version (storeHeldBeyondMain), as a database copied without
// its .zone-format does; nil where it holds nothing. An error where it
// can't be read: never "nothing there".
func (st *Store) storeNewWikiError() error {
	at, err := st.storeHeldBeyondMain()
	if err == nil && at == "" {
		at, err = st.storeFirstFolder("")
	}
	switch {
	case err != nil:
		return fmt.Errorf("%s in %s can't be read (%v), to see whether it is a new wiki: make it readable", DBName, st.Cfg.Data, err)
	case at != "":
		return fmt.Errorf("%s holds %s (in %s) but has no %s, so it isn't a new wiki: put the format file back "+
			"(%d for a wiki on a space's paths) and its settings with it, or set ZONE_DATA to an empty folder",
			st.Cfg.Data, at, DBName, FormatFileName, ReposFormat)
	}
	return nil
}

// newWikiMain: a new wiki's main/ made the main space's repository in
// .zone/tmp, as a first write makes a store (storeMadeIn), renamed into
// place (placeStore) and listed (listMade); kept where a stop left it made
// (newWikiMainLeft), refused where it holds more; made: this call made
// it (false for one kept).
func (st *Store) newWikiMain() (bool, error) {
	main := filepath.Join(st.Cfg.Data, string(mainStore))
	if _, err := os.Lstat(main); err == nil {
		left, err := newWikiMainLeft(st.Cfg.Data)
		if err != nil {
			return false, err
		}
		if !left {
			return false, fmt.Errorf("%s holds more than a new wiki's repository, and the wiki has no %s: put the file back "+
				"(git log in main/ has it), or move main/ away", main, FormatFileName)
		}
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	l := Landing{Message: "Make the main space's store of a new wiki"}
	tmp, made, sha, err := st.storeMadeIn(mainStore, repoByStart, l)
	unlisted := false
	if err == nil {
		var placed bool
		if placed, err = st.placeStore(mainStore, made, main, l); placed {
			if lerr := st.listMade(RepoMade{Key: string(mainStore), How: repoByStart, Sha: sha}); lerr != nil {
				unlisted, err = true, errors.Join(err, lerr)
			}
		}
	}
	if !unlisted { // in place and off the list: its temp folder is what lists it later (listPlacedStores)
		os.RemoveAll(tmp) //nolint:errcheck // a temp folder left is the next start's to clear (dropStoreTemps)
	}
	if err != nil {
		return false, fmt.Errorf("the main space's repository of the new wiki can't be made (%v): mend that and start again", err)
	}
	oplog.Logf("made the main space's store at %s for the new wiki", main)
	return true, nil
}

// newWikiMainLeft: the folder data's main/ is what a new wiki's start
// makes before it writes the format file (newWikiMain), so a start
// stopped between the two left it: a folder holding nothing but the
// empty ignore file a store's folder is made with (makeSpaceFolder) and,
// with git, its .git, a folder (not a file or a symlink naming a
// repository elsewhere). The checks of a folder without a format file
// (NewWikiError, storeRepoWithoutFormat) take it as a new wiki's. An
// error where main/ can't be listed.
func newWikiMainLeft(data string) (bool, error) {
	main := filepath.Join(data, string(mainStore))
	if fi, err := os.Lstat(main); err != nil || !fi.IsDir() {
		return false, nil
	}
	es, err := os.ReadDir(main)
	if err != nil {
		return false, fmt.Errorf("%s can't be listed, to see whether a new wiki's start left it: %v", main, err)
	}
	ignore, others, folders := false, 0, 0
	for _, e := range es {
		switch fi, err := e.Info(); {
		case err != nil:
			return false, err
		case e.Name() == place.StoreIgnoreFile && fi.Mode().IsRegular() && fi.Size() == 0:
			ignore = true
		default:
			others++
			if fi.IsDir() { // Info is Lstat's: a symlink is no folder
				folders++
			}
		}
	}
	switch {
	case !ignore || others > folders || others > 1:
		return false, nil
	case others == 0:
		return true, nil
	}
	return history.HasGitDir(main) // the one other entry, a folder, is its .git
}

// mainMissing: why a wiki in ReposFormat isn't started without main/: a
// new wiki's start writes the format file only once main/ is made
// (newWikiMain), so it was lost, and an empty one made would hide that.
// An error too where main/ can't be looked at.
func (st *Store) mainMissing() error {
	main := filepath.Join(st.Cfg.Data, string(mainStore))
	_, err := os.Lstat(main)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("main/ is missing in %s, a wiki in format %d, which always has the main space's repository there: "+
			"take main/ back from a backup or where it was moved, then start again", st.Cfg.Data, ReposFormat)
	case err != nil:
		return fmt.Errorf("%s can't be looked at (%v): make it readable and start again", main, err)
	}
	return nil
}

// storeMissing: mainMissing on a store that keeps a wiki whole
// (openStore: SQLite): a wiki in ReposFormat without its database
// refused, never started on an empty one made in its place; so is one
// whose wiki.db is no regular file with bytes in it (a symlink, which
// could reach outside the wiki's folder, a folder, an empty file, which
// SQLite would open as an empty database: a restore cut off), or whose
// wiki.db-wal or -shm is no regular file (storeSidecarsRefused).
func (st *Store) storeMissing() error {
	db := filepath.Join(st.Cfg.Data, DBName)
	fi, err := os.Lstat(db)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%s is missing in %s, a wiki in format %d, which always has its database there: "+
			"take %s back from a backup or where it was moved, then start again", DBName, st.Cfg.Data, ReposFormat, DBName)
	case err != nil:
		return fmt.Errorf("%s can't be looked at (%v): make it readable and start again", db, err)
	case !fi.Mode().IsRegular() || fi.Size() == 0:
		return fmt.Errorf("%s is no database (a symlink, a folder or an empty file), in %s, a wiki in format %d, which always has its database there: "+
			"take %s back from a backup, then start again", db, st.Cfg.Data, ReposFormat, DBName)
	}
	return st.storeSidecarsRefused(true)
}

// storeNewFilesRefused: storeMissing for a new wiki's first start (no
// format file): no wiki.db, or a regular file (empty too: a start
// stopped before the format file leaves it so); never a symlink, which
// SQLite would open outside the wiki's folder, nor a folder; and no
// wiki.db-wal or -shm without it (storeSidecarsRefused).
func (st *Store) storeNewFilesRefused() error {
	db := filepath.Join(st.Cfg.Data, DBName)
	fi, err := os.Lstat(db)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return st.storeSidecarsRefused(false)
	case err != nil:
		return fmt.Errorf("%s can't be looked at (%v): make it readable and start again", db, err)
	case !fi.Mode().IsRegular():
		return fmt.Errorf("%s is no database file (a symlink or a folder), in %s, a new wiki's folder: "+
			"move it away (or put the database itself there), then start again", db, st.Cfg.Data)
	}
	return st.storeSidecarsRefused(true)
}

// storeSidecarsRefused: an error where wiki.db's -wal or -shm is there
// and no regular file (a symlink SQLite would follow outside the wiki's
// folder), or is there at all where the database isn't (dbThere false:
// a stray SQLite would take up into a new database); an error too where
// one can't be looked at.
func (st *Store) storeSidecarsRefused(dbThere bool) error {
	for _, name := range DBFiles()[1:] {
		at := filepath.Join(st.Cfg.Data, name)
		fi, err := os.Lstat(at)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return fmt.Errorf("%s can't be looked at (%v): make it readable and start again", at, err)
		case !dbThere:
			return fmt.Errorf("%s is there without %s, in %s: move it away (or put the database it belongs to back), then start again", at, DBName, st.Cfg.Data)
		case !fi.Mode().IsRegular():
			return fmt.Errorf("%s is no regular file (a symlink or a folder), in %s: move it away, then start again", at, st.Cfg.Data)
		}
	}
	return nil
}

// storeTempsThere: whether tmp, the stores' temp folder (.zone/tmp), is
// there; an error where it isn't a folder (a symlink isn't followed:
// Zonewiki takes nothing outside the wiki's folder) or can't be looked at.
func storeTempsThere(tmp string) (bool, error) {
	fi, err := os.Lstat(tmp)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%s can't be looked at (%v): make it readable and start again", tmp, err)
	case !fi.IsDir():
		return false, fmt.Errorf("%s isn't a folder (a symlink, or a file): Zonewiki keeps its temp folders there and takes "+
			"nothing outside the wiki's folder; make it a folder and start again", tmp)
	}
	return true, nil
}

// dropStoreTemps: the temp folders in .zone/tmp of stores a stop cut off
// on their first write (storeTempPrefix: never in place, no one's),
// removed at the start, under the folder's lock, but those kept (a
// cut-off first write listPlacedStores couldn't judge); nothing else
// there is touched. An error where .zone/tmp isn't a folder (a symlink
// isn't followed), can't be listed or one can't be removed: the start
// stops rather than leave it unsaid.
func (st *Store) dropStoreTemps(kept map[string]bool) error {
	tmp := st.StatePath("tmp")
	if there, err := storeTempsThere(tmp); !there {
		return err
	}
	es, err := os.ReadDir(tmp)
	if err != nil {
		return fmt.Errorf("%s can't be listed, to clear what a stop cut off there: %v", tmp, err)
	}
	for _, e := range es {
		if !strings.HasPrefix(e.Name(), storeTempPrefix) || kept[e.Name()] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(tmp, e.Name())); err != nil {
			return fmt.Errorf("%s, a store a stop cut off on its first write, can't be removed (%v): remove it and start again",
				filepath.Join(tmp, e.Name()), err)
		}
		oplog.Logf("took away %s, a store a stop cut off on its first write", filepath.Join(tmp, e.Name()))
	}
	return nil
}

// logNoOnes: each entry at the root of a wiki kept in a repository per
// space that is no store's place (a file, a folder of no space listed),
// said once in the log: no one's, served by no door, left as it is. The
// scan said those of noOnes already (repositories no one's); .zone (the
// format file in it), the users' folder and the stores', and the database's
// own files where the store keeps the wiki whole (openStore: DBFiles), are
// no such entry.
// Nothing under any other layout; an error where the root can't be
// listed.
func (st *Store) logNoOnes(noOnes []string) error {
	if st.Layout() != place.SpaceStores {
		return nil
	}
	keys, err := st.storeKeys()
	if err != nil {
		return err
	}
	es, err := os.ReadDir(st.Cfg.Data)
	if err != nil {
		return fmt.Errorf("%s can't be listed, to see what in it is no store's: %v", st.Cfg.Data, err)
	}
	users, _ := place.SpaceStores.UsersFolder()
	for _, e := range es {
		name := e.Name()
		if name == people.StateDirName || name == users ||
			slices.Contains(keys, storage.StoreKey(name)) || slices.Contains(noOnes, name) ||
			openStore != nil && slices.Contains(DBFiles(), name) {
			continue
		}
		oplog.Logf("%s is no store's place (a file, or a folder of no space listed in the settings): no one's, "+
			"served by no door, left as it is", filepath.Join(st.Cfg.Data, name))
	}
	return nil
}
