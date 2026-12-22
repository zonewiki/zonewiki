// What the start and --init find main/ to be on a wiki not named yet or
// without a format file (mainState), the one judgement of it, and the
// start of such a wiki on the git store (startNotNamed): the format file
// saying so first (WriteUnnamedIn), then main/, so a stop between any
// two steps leaves what the next start finishes or refuses plainly.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// mainState: what main/ is, by its folder, its .git and .zone/repos.
type mainState int

const (
	// mainNone: nothing there, and none on the list: not made yet.
	mainNone mainState = iota
	// mainFiles: a folder without a history, not on the list: --init's to
	// make the main space's.
	mainFiles
	// mainPlaced: without git, the folder as a new wiki's start puts it in
	// place (makeSpaceFolder: the empty ignore file alone), not on the
	// list: a stop before its listing left it, which with git its temp
	// folder tells (listPlacedStores).
	mainPlaced
	// mainForeign: a history not on the list, no run's of Zonewiki's own.
	mainForeign
	// mainMade: on the list, with its history (without git, its folder).
	mainMade
	// mainLost: on the list, and its folder or its history gone.
	mainLost
)

// mainStateNow: what main/ is, asked after listPlacedStores, which lists
// one a stop left in place. An error where it is no folder, or it, its
// .git or the list can't be read: never read as none there.
func (st *Store) mainStateNow() (mainState, error) {
	main := filepath.Join(st.Cfg.Data, string(mainStore))
	list, err := readReposList(st.Cfg.Data)
	if err != nil {
		return mainNone, err
	}
	_, listed := list[string(mainStore)]
	info, err := os.Lstat(main)
	switch {
	case errors.Is(err, fs.ErrNotExist) && listed:
		return mainLost, nil
	case errors.Is(err, fs.ErrNotExist):
		return mainNone, nil
	case err != nil:
		return mainNone, fmt.Errorf("%s can't be looked at, to make it the main space's folder: %v", main, err)
	case !info.IsDir():
		return mainNone, fmt.Errorf("%s is no folder, and Zonewiki keeps the main space there: rename it, then start again", main)
	}
	switch git, err := history.HasGitDir(main); {
	case err != nil:
		return mainNone, err
	case git && !listed:
		return mainForeign, nil
	case listed && !git && st.Cfg.Caps.History:
		return mainLost, nil
	case listed:
		return mainMade, nil
	case st.Cfg.Caps.History:
		return mainFiles, nil
	}
	return mainWithoutGit(main)
}

// mainWithoutGit: mainStateNow of the folder main, not on the list and
// without a history, where there is no git: mainPlaced where it holds
// the empty ignore file and nothing else, else mainFiles.
func mainWithoutGit(main string) (mainState, error) {
	es, err := os.ReadDir(main)
	if err != nil {
		return mainNone, fmt.Errorf("%s can't be listed, to see whether a new wiki's start left it: %v", main, err)
	}
	if len(es) != 1 || es[0].Name() != place.StoreIgnoreFile {
		return mainFiles, nil
	}
	fi, err := es[0].Info()
	if err != nil {
		return mainNone, err
	}
	if fi.Mode().IsRegular() && fi.Size() == 0 {
		return mainPlaced, nil
	}
	return mainFiles, nil
}

// mainLostError: why neither a start nor --init makes main/ again where
// it is on .zone/repos and gone, or without its history: an empty one,
// or a new history over its files, would hide that.
func (st *Store) mainLostError() error {
	return fmt.Errorf("%s is on %s/%s, the list of the repositories Zonewiki made, but it isn't there or has no history: "+
		"a volume not mounted, a restore cut short, or a wiki made where git wasn't installed. Take main/ back, whole, from a backup "+
		"or where it was moved, then start again", filepath.Join(st.Cfg.Data, string(mainStore)), people.StateDirName, ReposListName)
}

// startNotNamed: StartFolder of a wiki on the git store whose format file
// is missing (a new one) or says it is not named yet (said): main/ made
// where it isn't, the format file written before it, so that no stop
// leaves main/ without the file; one made kept as it is. Refused, nothing
// made, where main/ is anything else (startMainRefused), or not made and
// the top holds files (topBeforeMain).
func (st *Store) startNotNamed(said formatSaid) error {
	state, err := st.mainStateNow()
	if err != nil {
		return err
	}
	if state == mainMade && said.unnamed {
		return nil
	}
	if err := st.startMainRefused(state, said); err != nil {
		return err
	}
	if said.unnamed {
		if err := st.topBeforeMain(); err != nil {
			return err
		}
	} else if err := st.writeUnnamed(); err != nil {
		return err
	}
	if state == mainPlaced {
		return st.listMade(RepoMade{Key: string(mainStore), How: repoByStart})
	}
	if err := st.newWikiMain(); err != nil || said.unnamed {
		return err
	}
	return st.TakeFolder(st.Cfg) // a store per space now
}

// startMainRefused: why the start doesn't go on with main/ in state,
// where the format file says said: nil where there is none to make yet,
// or one a stop left in place on a wiki not named yet. A history is
// never begun in it here: that is --init's.
func (st *Store) startMainRefused(state mainState, said formatSaid) error {
	main := filepath.Join(st.Cfg.Data, string(mainStore))
	switch {
	case state == mainNone, state == mainPlaced && said.unnamed:
		return nil
	case state == mainLost:
		return st.mainLostError()
	case state == mainForeign:
		return initForeignMain(main)
	case state == mainMade: // no format file
		return formatMissing(st.Cfg.Data, string(mainStore), nil)
	case said.unnamed:
		return fmt.Errorf("%s holds files and isn't the main space's repository yet: start Zonewiki again with --init, which makes "+
			"them its first commit, or move main/ out of the folder", main)
	}
	return fmt.Errorf("%s holds files, and the wiki has no %s: put the file back, or move main/ away", main, FormatFileName)
}

// topBeforeMain: why the start doesn't make main/ on a wiki not named
// yet: its top holds files, put there before main/ was made, which only
// --init moves in, once asked, as in a folder without a format file
// (NewWikiError). Once main/ is made, one put there is no one's
// (logNoOnes).
func (st *Store) topBeforeMain() error {
	es, err := os.ReadDir(st.Cfg.Data)
	if err != nil {
		return fmt.Errorf("%s can't be listed, to see what it holds before main/ is made: %v", st.Cfg.Data, err)
	}
	var names []string
	for _, name := range notNewWikisEntries(es) {
		if name != string(mainStore)+"/" { // a stop's (mainPlaced)
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return fmt.Errorf("%s holds files (%s), and the wiki begun there has no main/ yet, the main space's folder: start Zonewiki "+
		"again with --init on a terminal, which asks before it moves them into main/, or move them out of the folder",
		st.Cfg.Data, namesShown(names))
}

// writeUnnamed: WriteUnnamedIn of the wiki, its error saying what to do.
func (st *Store) writeUnnamed() error {
	if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
		return fmt.Errorf("%s can't be written (%v): mend that (the folder, its owner, the disk) and start again", FormatFileName, err)
	}
	return nil
}
