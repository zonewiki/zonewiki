// The start's stores (design-6e section 2, S4's root and S5–S7): a .git
// at the root of a wiki kept in a repository per space refused
// (rootRepoError), the temp folders of first writes a stop cut off
// cleared, a new wiki's format file written before its main store is
// made, and each root entry no store's said in the log (StartFolder).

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
// the root. An error too where the format file or the .git can't be
// looked at.
func (st *Store) rootRepoError() error {
	git, err := history.HasGitDir(st.Cfg.Data)
	if err != nil || !git {
		return err
	}
	n, err := st.ReadWikiFormat()
	if err != nil || n != 0 && n != ReposFormat {
		return err // an older format: refused by the format's check
	}
	return fmt.Errorf("%s has a git repository at its root; this Zonewiki keeps each space of the wiki in a "+
		"repository of its own in that folder (format %d), and no repository holds another: move the root's "+
		"repository away (it is no space's), then start again", st.Cfg.Data, ReposFormat)
}

// StartFolder: the start's stores, after the folder's lock and its
// checks (the format's, StartFolderError): the temp folders of stores a
// stop cut off on their first write cleared (dropStoreTemps); for a new
// wiki (no format file: the format's check let it through as new) the
// format file written first (ReposFormat, durable) and the folder taken
// again, a store per space now (TakeFolder); s put in effect and the
// stores read (StartStores), each root entry no store's said in the log
// (logNoOnes); then main's repository made, as a first write makes a
// store (makeStore), where the wiki is new or a stop left it so (newWiki).
// A stop after the file leaves it without main/, which the next start
// makes; never main/.git without the file. Its error stops the start.
func (st *Store) StartFolder(s *Settings) error {
	if err := st.dropStoreTemps(); err != nil {
		return err
	}
	n, err := st.ReadWikiFormat()
	if err != nil {
		return fmt.Errorf("%s can't be read: %v", FormatFileName, err)
	}
	fresh, err := st.newWiki(n)
	if err != nil {
		return err
	}
	if n == 0 {
		if openStore != nil {
			return fmt.Errorf("%s is a new wiki, which this Zonewiki keeps in a repository per space (format %d), and this "+
				"build's store keeps a wiki whole: start the build with the git store on it", st.Cfg.Data, ReposFormat)
		}
		if _, err := st.WriteWikiFormat(ReposFormat); err != nil {
			return fmt.Errorf("%s can't be written (%v): mend that (the folder, its owner, the disk) and start again", FormatFileName, err)
		}
		if err := st.TakeFolder(st.Cfg); err != nil {
			return err
		}
	}
	noOnes, err := st.StartStores(s)
	if err != nil {
		return err
	}
	if err := st.logNoOnes(noOnes); err != nil {
		return err
	}
	if !fresh {
		return nil
	}
	if err := st.makeStore(mainStore, Landing{Message: "Make the main space's store of a new wiki"}); err != nil {
		return fmt.Errorf("the main space's repository of the new wiki can't be made (%v): mend that and start again", err)
	}
	return nil
}

// newWiki: the wiki, in format n, is a new one: no format file (the
// format's check took it as new), or format ReposFormat with nothing at
// its root but .zone and the format file (a start stopped after it wrote
// the file). An error where the root can't be listed.
func (st *Store) newWiki(n int) (bool, error) {
	if n != ReposFormat {
		return n == 0, nil
	}
	es, err := os.ReadDir(st.Cfg.Data)
	if err != nil {
		return false, fmt.Errorf("%s can't be listed, to see whether it is a new wiki: %v", st.Cfg.Data, err)
	}
	for _, e := range es {
		if e.Name() != people.StateDirName && !st.isFormatFile(e.Name()) {
			return false, nil
		}
	}
	return true, nil
}

// isFormatFile: whether name, of an entry at the wiki's root, is its
// format file (FormatPath, wherever that keeps it).
func (st *Store) isFormatFile(name string) bool {
	return filepath.Join(st.Cfg.Data, name) == st.FormatPath()
}

// dropStoreTemps: the temp folders in .zone/tmp of stores a stop cut off
// on their first write (storeTempPrefix: never in place, no one's),
// removed at the start, under the folder's lock; nothing else there is
// touched. An error where .zone/tmp isn't a folder (a symlink isn't
// followed), can't be listed or one can't be removed: the start stops
// rather than leave it unsaid.
func (st *Store) dropStoreTemps() error {
	tmp := st.StatePath("tmp")
	fi, err := os.Lstat(tmp)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil && !fi.IsDir() {
		return fmt.Errorf("%s isn't a folder (a symlink, or a file): Zonewiki keeps its temp folders there and takes "+
			"nothing outside the wiki's folder; make it a folder and start again", tmp)
	}
	es, err := os.ReadDir(tmp)
	if err != nil {
		return fmt.Errorf("%s can't be listed, to clear what a stop cut off there: %v", tmp, err)
	}
	for _, e := range es {
		if !strings.HasPrefix(e.Name(), storeTempPrefix) {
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
// scan said those of noOnes already (repositories no one's); .zone, the
// format file, the users' folder and the stores' are no such entry.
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
		if name == people.StateDirName || st.isFormatFile(name) || name == users ||
			slices.Contains(keys, storage.StoreKey(name)) || slices.Contains(noOnes, name) {
			continue
		}
		oplog.Logf("%s is no store's place (a file, or a folder of no space listed in the settings): no one's, "+
			"served by no door, left as it is", filepath.Join(st.Cfg.Data, name))
	}
	return nil
}
