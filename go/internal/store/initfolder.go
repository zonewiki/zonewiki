// --init on a folder of files (InitFolder): the files at the top moved
// into main/ once asked, and main/ made the main space's repository in
// place, the one exception to "never init in a store's place"
// (design-6e section 11), the format file written right before; so a
// stop at any step leaves what the next start with --init finishes, or
// refuses plainly.

package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/taskfiles"
)

// The steps of InitFolder a test stops at, as a kill there would.
const (
	stepInitMoved Step = "init-moved" // after each entry moved into main/
	stepInitMade  Step = "init-made"  // main's repository made and listed
)

// InitAsk: how InitFolder asks whether the files at the top may move
// into main/: question its words, yes the answer (anything but yes is
// no), asked false where no one can be asked (no terminal).
// Asked by the start before the server: a door asking it would move files
// under a running wiki.
type InitAsk func(question string) (yes, asked bool)

// InitFolder: under --init (Config.Init), a folder that is no wiki yet
// (no format file, none from before it; or one not named yet whose main/
// isn't made: UnnamedIn) made one in format ReposFormat:
// the entries at its top but .zone and main/ moved into main/ once ask
// says yes (none moves on a no, or where no one can be asked: refused,
// naming them), the format file written, durable, saying the wiki is not
// named yet, then main/ made the main space's repository in place
// (MakeSpaceRepo) and listed. Nothing to do where the top holds nothing
// but .zone (the start makes main/: startNotNamed).
// What a stop leaves, each finished by the next start with --init:
// entries part moved (asked again for the rest; a file linked into
// main/ and not yet taken from the top moved on), main/ without .git,
// the format file there or not (made in place, not asked again), main/
// made and listed (nothing to do; with the format file lost, the file
// written: initFormatLost). A refusal,
// never a guess: an import that didn't finish, the other store's wiki or
// a change of format cut off (TakeFolder's first checks), a .git at the top or at any depth of
// an entry to move, an older wiki's folders, an entry main/ holds
// already (asked again right at each move: nothing is moved over),
// main/ not a folder, or a main/.git not on .zone/repos (--init lists
// only the one it made: a stop between making and listing it is refused
// too, initForeignMain), one on it that is lost (mainLostError). The caller takes the folder again (TakeFolder)
// after it.
// Open to main, for who runs the command on the host.
//
//zone:door main
func (st *Store) InitFolder(ask InitAsk) error {
	if skip, err := st.initSkipped(); skip || err != nil {
		return err
	}
	st.DropFormatTemps() // a kill in a write of the format file: no file of the folder's, never moved
	state, unnamed, err := st.initMainState()
	if err != nil || state == mainMade && unnamed {
		return err // made: the start's to go on with
	}
	top, err := st.initTop()
	if err != nil {
		return err
	}
	if state == mainMade {
		return st.initFormatLost(top)
	}
	if len(top) == 0 && state == mainNone {
		return nil // nothing at the top: a new wiki, the start's (startNotNamed)
	}
	main := filepath.Join(st.Cfg.Data, string(mainStore))
	if len(top) > 0 {
		if err := st.initMove(main, top, ask); err != nil {
			return err
		}
	}
	return st.initMakeMain(main)
}

// initFormatLost: the format file written again for a wiki whose main/
// Zonewiki made and listed: only a loss leaves it without the file
// (startNotNamed), so it says ReposFormat alone, a named wiki, never one
// not named yet: a missing file says nothing about who had users.
// Refused where the top holds entries (top): moved means moved before
// main/'s first commit.
func (st *Store) initFormatLost(top []string) error {
	if len(top) > 0 {
		return fmt.Errorf("%s holds %s at its top beside main/'s history, which Zonewiki made: move them into "+
			"main/ or out of the folder, then start again with --init, which finishes the wiki", st.Cfg.Data, strings.Join(top, ", "))
	}
	if err := WriteFormatIn(st.Cfg.Data); err != nil {
		return fmt.Errorf("%s can't be written (%v): mend that (the folder, its owner, the disk) and start again with --init", FormatFileName, err)
	}
	return nil
}

// initSkipped: InitFolder has nothing to do: no --init, a format file
// there (but one of a wiki not named yet, whose main/ may not be made:
// initMainState), a wiki from before the file (the format's check refuses it),
// or a store that keeps a wiki whole (its own start takes the files).
// An error where the file can't be read, and where TakeFolder
// refuses the folder before its format (UnfinishedImport, first:
// .zone-import/ is no file to move into main/; OtherStoreError,
// formatUnfinishedIn, AdoptCutOffIn): never a wiki of files.
func (st *Store) initSkipped() (bool, error) {
	if !st.Cfg.Init || openStore != nil {
		return true, nil
	}
	if err := st.UnfinishedImport(); err != nil {
		return true, err
	}
	if err := st.OtherStoreError(); err != nil {
		return true, err
	}
	if _, err := formatUnfinishedIn(st.Cfg.Data); err != nil {
		return true, err
	}
	if err := AdoptCutOffIn(st.Cfg.Data); err != nil {
		return true, err
	}
	switch said, err := readFormatIn(st.Cfg.Data); {
	case err != nil:
		return true, fmt.Errorf("%s can't be read (%v), to see whether the folder is a wiki already", FormatFileName, err)
	case said.unnamed:
		return false, nil
	case said.n != 0:
		return true, nil
	}
	return wikiBeforeFormatFile(st.Cfg.Data)
}

// initTop: the entries at the folder's top InitFolder moves into main/
// (all but .zone, the guard beside it (writeFormatGuard) and main), A–Z, a folder's name ending in "/"; refused
// where the top can't be listed, or holds an older wiki's folders (the
// users', groups' and spaces' pages: moved, main's members would read
// them), a space's folder (initSpaceIn), a .git, or a folder with a .git
// at any depth: a history is
// never moved into another (git would keep it out of main's).
func (st *Store) initTop() ([]string, error) {
	es, err := os.ReadDir(st.Cfg.Data)
	if err != nil {
		return nil, fmt.Errorf("%s can't be listed, to see what --init makes a wiki of: %v", st.Cfg.Data, err)
	}
	users := place.UsersFolder()
	old := append(olderWikisFolders(), users)
	var top []string
	for _, e := range es {
		name := e.Name()
		if name == people.StateDirName || name == OldFormatFileName || name == string(mainStore) {
			continue
		}
		if slices.Contains(old, name) {
			return nil, fmt.Errorf("%s holds %s at its top, as an older wiki keeps its users', groups' or spaces' pages, "+
				"which --init would move into main/, where main's members read them: nothing moved. If it is a "+
				"wiki of an older Zonewiki, from before %s: %s; if it is one of this release that lost its %s/, restore that from a "+
				"backup; if it is none, rename %s, then start again with --init",
				st.Cfg.Data, name, OldFormatFileName, runsOn08, people.StateDirName, name)
		}
		git := ""
		switch {
		case name == ".git":
			git = name
		case e.IsDir():
			if git, err = initGitIn(st.Cfg.Data, name); err != nil {
				return nil, err
			}
			if err := initSpaceIn(st.Cfg.Data, name); err != nil {
				return nil, err
			}
		}
		if git != "" {
			return nil, fmt.Errorf("%s holds %s, a history, which --init doesn't move: a wiki keeps the main space's "+
				"pages in main/, with a history Zonewiki begins. Move it out of the folder (or start Zonewiki on an empty "+
				"folder and add the pages), then start again with --init", st.Cfg.Data, git)
		}
		if e.IsDir() {
			name += "/"
		}
		top = append(top, name)
	}
	return top, nil
}

// olderWikisFolders: the folders at the top an older wiki keeps its
// users', groups' and spaces' pages in, never moved into main/.
func olderWikisFolders() []string {
	return []string{place.FormerUsersFolder(), place.FormerGroupsFolder(), place.SpacesFolder()}
}

// initSpaceIn: the refusal of the folder name at the top of data that
// holds a task store's folder (taskfiles.DirName), which no folder of
// pages does: a space's, of a wiki whose .zone/ was lost (a copy
// without it, its histories too), whose members main's aren't; nil
// where it holds none, an error where that can't be told. Asked by
// --init (initTop) and by a plain start (filesWithoutFormatError), whose
// words would else have it moved into main/ by hand. A space that never
// kept a task isn't refused: with an _assets/ the question says it may be
// a space's (initMayBeSpaces), without one it looks like any folder of
// pages, and is only listed.
func initSpaceIn(data, name string) error {
	if holds, err := initHolds(data, name, taskfiles.DirName); err != nil || !holds {
		return err
	}
	return fmt.Errorf("%s holds %s/%s, as a wiki keeps a space's tasks, so %s is a space's folder of a wiki that lost "+
		"its .zone/, which --init would move into main/, where main's members read it: nothing moved. Take .zone/ back "+
		"from a backup; if there is none, move %s out of the folder, then start again with --init",
		data, name, taskfiles.DirName, name, name)
}

// initHolds: whether the folder name at the top of data holds an entry
// called entry; an error where that can't be told.
func initHolds(data, name, entry string) (bool, error) {
	_, err := os.Lstat(filepath.Join(data, name, entry))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("%s can't be looked at, to see whether it is a space's folder, before --init moves it: %v", name, err)
	}
	return err == nil, nil
}

// initMayBeSpaces: what the question says of the folders among top that
// hold an _assets/, as a space's does once a file was uploaded, and as a
// folder of notes may: they may be a space's, and who reads them after a
// yes. "" where there is none; else it ends in a space.
func initMayBeSpaces(data string, top []string) (string, error) {
	var may []string
	for _, name := range top {
		folder, ok := strings.CutSuffix(name, "/")
		if !ok {
			continue
		}
		switch holds, err := initHolds(data, folder, "_assets"); {
		case err != nil:
			return "", err
		case holds:
			may = append(may, name)
		}
	}
	if len(may) == 0 {
		return "", nil
	}
	return fmt.Sprintf("%s may be a space's, of a wiki that lost its .zone/ (there is an _assets/ in it, as where a space "+
		"keeps its uploads): once it is in main/, every member of the main space reads it. ", strings.Join(may, ", ")), nil
}

// initGitIn: the first .git (a folder or a file) at any depth of the
// entry name at the top of data, as "notes/x/.git"; "" where there is
// none or name is no folder (links not followed). An error where any of
// it can't be listed: never read as none.
func initGitIn(data, name string) (string, error) {
	var found string
	err := fs.WalkDir(os.DirFS(data), name, func(rel string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.Name() == ".git":
			found = rel
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("%s can't be looked through for a history (.git) before --init moves it: %v", name, err)
	}
	return found, nil
}

// initMainState: what main/ is for InitFolder (mainStateNow, after a
// making a stop cut off is finished: finishTemps), and whether
// the format file says the wiki is not named yet; refused: one whose
// history isn't on .zone/repos (initForeignMain: --init lists only what
// it made, so it is no run's of its own, whatever its commits say), and
// one on it that is gone or has no history (mainLostError).
func (st *Store) initMainState() (state mainState, unnamed bool, err error) {
	if err := st.finishTemps(); err != nil {
		return mainNone, false, err
	}
	if unnamed, err = UnnamedIn(st.Cfg.Data); err != nil {
		return mainNone, false, err
	}
	switch state, err = st.mainStateNow(); {
	case err != nil:
		return mainNone, false, err
	case state == mainForeign:
		return state, unnamed, initForeignMain(filepath.Join(st.Cfg.Data, string(mainStore)))
	case state == mainLost, state == mainNoHistory:
		return state, unnamed, st.mainLostError(state, unnamed)
	}
	return state, unnamed, nil
}

// initForeignMain: the refusal of a main/.git that isn't on .zone/repos:
// --init takes no history on, not even one begun by Zonewiki (a first
// commit anyone can write, or a stop before this run listed its own),
// and says how to go on: without the history, or with it adopted. Moved
// out, never removed: it may be the person's own.
func initForeignMain(main string) error {
	return fmt.Errorf("%s has a history (.git) that isn't on .zone/%s, the list of the repositories Zonewiki made, "+
		"so --init doesn't take it on: move %s/.git out of the wiki's folder (the files stay, and --init makes them "+
		"main's first commit), or move %s out of the folder and adopt it after as a made space (zonewiki space adopt THAT-FOLDER dev), "+
		"then start again with --init", main, ReposListName, main, main)
}

// initMove: the entries top moved into main (made where it isn't
// there) once ask, told which may be a space's (initMayBeSpaces), says
// yes, each by initMoveOne and synced
// (Config.Sync); refused, nothing moved, on a no, where no one can be
// asked, or where main holds an entry of the name already (initClash).
func (st *Store) initMove(main string, top []string, ask InitAsk) error {
	for _, name := range top {
		if err := st.initClash(name, filepath.Join(main, strings.TrimSuffix(name, "/"))); err != nil {
			return err
		}
	}
	may, err := initMayBeSpaces(st.Cfg.Data, top)
	if err != nil {
		return err
	}
	names := strings.Join(top, ", ")
	yes, asked := ask(fmt.Sprintf("%s holds files at its top (%s). A wiki keeps the main space's pages in main/, so --init "+
		"moves them into %s and makes them its first commit. %sMove them? [y/N] ", st.Cfg.Data, names, main, may))
	switch {
	case !asked:
		return fmt.Errorf("%s holds files at its top (%s), which --init would move into main/, the main space's folder, "+
			"and no one can be asked (no terminal): nothing moved. %sStart Zonewiki with --init once on a terminal to answer, "+
			"or move them into main/ yourself and start again", st.Cfg.Data, names, may)
	case !yes:
		return fmt.Errorf("nothing moved: %s is as it was. Move the files into main/ yourself and start again with --init, "+
			"or set ZONE_DATA to an empty folder or to your wiki", st.Cfg.Data)
	}
	if err := os.MkdirAll(main, 0o777); err != nil {
		return fmt.Errorf("%s can't be made (%v), so nothing moved: mend that and start again with --init", main, err)
	}
	for _, name := range top {
		name = strings.TrimSuffix(name, "/")
		if err := initMoveOne(filepath.Join(st.Cfg.Data, name), filepath.Join(main, name)); err != nil {
			return fmt.Errorf("%s can't be moved into main/ (%v): mend that and start again with --init, which moves the rest", name, err)
		}
		if st.Cfg.Sync {
			if err := atomicfile.SyncDirs(st.Cfg.Data, filepath.Join(main, name), filepath.Join(st.Cfg.Data, name)); err != nil {
				return err
			}
		}
		if err := st.landStep(stepInitMoved, Landing{}); err != nil {
			return err
		}
	}
	return nil
}

// initClash: an error where main/ holds an entry in, of the name of the
// top's entry name, other than the same file (a stop in initMoveOne's
// link), or where in can't be looked at.
func (st *Store) initClash(name, in string) error {
	_, err := os.Lstat(in)
	if errors.Is(err, fs.ErrNotExist) || err == nil && initLinked(filepath.Join(st.Cfg.Data, name), in) {
		return nil
	}
	return fmt.Errorf("%s is at the top of %s and in main/ too (or can't be looked at there: %v), so --init can't "+
		"move it into main/: nothing moved. Rename one, then start again with --init", name, st.Cfg.Data, err)
}

// initMoveOne: the entry from moved to to, never over an entry there: a
// file or a link linked there (refused where to is taken, but by from
// itself, a stop's), then taken from from; a folder renamed (renameNew:
// refused where anything is there, an empty folder too).
func initMoveOne(from, to string) error {
	info, err := os.Lstat(from)
	switch {
	case err != nil:
		return err
	case info.IsDir():
		return renameNew(from, to)
	}
	if err := os.Link(from, to); err != nil && !(errors.Is(err, fs.ErrExist) && initLinked(from, to)) {
		return err
	}
	return os.Remove(from)
}

// initLinked: to is from itself, linked by initMoveOne and not yet taken
// from the top (a stop's).
func initLinked(from, to string) bool {
	f, err1 := os.Lstat(from)
	t, err2 := os.Lstat(to)
	return err1 == nil && err2 == nil && !f.IsDir() && os.SameFile(f, t)
}

// initMakeMain: main made the main space's repository in place
// (MakeSpaceRepo: its files Zonewiki's first commit; the folder alone
// without git), git given the whole history's time (history.JoinTimeout:
// a folder of many files), synced whole where the wiki syncs, and put on .zone/repos by its first commit as
// a new wiki's start puts it, under the settings lock taken for both
// (ListRepos: the one way a history becomes ours, so only one this run
// made is listed), then the test's stop asked (stepInitMade). Under the
// lock, right before git runs, main/ is looked at again: a .git there now
// (made while the question waited) is refused (initForeignMain), never
// taken over by git init and listed; then the format file is written
// (WriteUnnamedIn), so that no main/ is made without it. A stop between making and listing
// leaves a history not listed: refused by the next --init too.
func (st *Store) initMakeMain(main string) error {
	unlock, err := st.ShareSettings()
	if err != nil {
		return err
	}
	defer unlock()
	switch git, err := history.HasGitDir(main); {
	case err != nil:
		return err
	case git:
		return initForeignMain(main)
	}
	if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
		return fmt.Errorf("%s can't be written (%v): mend that (the folder, its owner, the disk) and start again with --init", FormatFileName, err)
	}
	run := SpaceRepoRun{Sync: st.Cfg.Sync}
	if st.Cfg.Caps.History {
		run.Git = func(env []string, args ...string) GitResult { return st.initGitEnv(main, env, args...) }
	}
	sha, err := MakeSpaceRepo(main, string(mainStore), time.Now().Unix(), run)
	if err == nil && run.Git != nil {
		err = gitrepo.Repo{Dir: main, Sync: st.Cfg.Sync}.SyncWhole()
	}
	if err == nil && st.Cfg.Sync { // the repository's own name in main/, and main/'s
		err = atomicfile.SyncDirs(st.Cfg.Data, main)
	}
	if err != nil {
		return fmt.Errorf("main/'s first commit can't be made (%v): mend that, remove %s/.git if git made it, and start again with --init", err, main)
	}
	if err := ListRepos(st.Cfg.Data, false, RepoMade{Key: string(mainStore), How: repoByStart, Sha: sha}); err != nil {
		return fmt.Errorf("main/ can't be put on .zone/%s (%v): mend that, remove %s/.git, and start again with --init", ReposListName, err, main)
	}
	if st.Cfg.Caps.History {
		st.repoOf(mainStore).noteSetUp()
	}
	return st.landStep(stepInitMade, Landing{})
}

// initGit: git run in dir for InitFolder.
func (st *Store) initGit(dir string, args ...string) GitResult {
	return st.initGitEnv(dir, nil, args...)
}

// initGitEnv: initGit with env added.
func (st *Store) initGitEnv(dir string, env []string, args ...string) GitResult {
	return gitrepo.Repo{Dir: dir, Env: env, Sync: st.Cfg.Sync}.Run(context.Background(), gitrepo.Call{Timeout: history.JoinTimeout}, args...)
}
