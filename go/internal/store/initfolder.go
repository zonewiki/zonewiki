// --init on a folder of files (InitFolder): the files at the top moved
// into main/ once asked, and main/ made the main space's repository in
// place, the one exception to "never init in a store's place"
// (design-6e section 11); then the format file, so a stop at any step
// leaves what the next start with --init finishes, or refuses plainly.

package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// The steps of InitFolder a test stops at, as a kill there would.
const (
	stepInitMoved Step = "init-moved" // after each entry moved into main/
	stepInitMade  Step = "init-made"  // main's repository made, the format file not yet written
)

// InitAsk: how InitFolder asks whether the files at the top may move
// into main/: question its words, yes the answer (anything but yes is
// no), asked false where no one can be asked (no terminal).
type InitAsk func(question string) (yes, asked bool)

// InitFolder: under --init (Config.Init), a folder that is no wiki yet
// (no format file, none from before it) made one in format ReposFormat:
// the entries at its top but .zone and main/ moved into main/ once ask
// says yes (none moves on a no, or where no one can be asked: refused,
// naming them), main/ made the main space's repository in place
// (MakeSpaceRepo), then the format file written, durable. Nothing to do
// where the top holds nothing but .zone (the start's S7 makes main/).
// What a stop leaves, each finished by the next start with --init:
// entries part moved (asked again for the rest), main/ without .git or
// with one without a commit (made again in place), main/.git with
// Zonewiki's first commit and no format file (the file written). A
// refusal, never a guess: a .git at the top or in an entry to move, the
// users' folder, an entry main/ holds already, main/ not a folder, or
// main/.git with a history not begun by Zonewiki. The caller takes the
// folder again (TakeFolder) after it.
func (st *Store) InitFolder(ask InitAsk) error {
	if skip, err := st.initSkipped(); skip || err != nil {
		return err
	}
	main := filepath.Join(st.Cfg.Data, string(mainStore))
	top, err := st.initTop()
	if err != nil {
		return err
	}
	made, err := st.initMainState(main, len(top) > 0)
	if err != nil {
		return err
	}
	if len(top) == 0 && made == "" {
		return nil // nothing at the top: a new wiki, S7's
	}
	if len(top) > 0 {
		if err := st.initMove(main, top, ask); err != nil {
			return err
		}
	}
	if made != "ours" {
		if err := st.initMakeMain(main); err != nil {
			return err
		}
	}
	if _, err := st.WriteWikiFormat(ReposFormat); err != nil {
		return fmt.Errorf("%s can't be written (%v): mend that (the folder, its owner, the disk) and start again with --init", FormatFileName, err)
	}
	return nil
}

// initSkipped: InitFolder has nothing to do: no --init, a format file
// there, a wiki from before the file (the format's check refuses it),
// or a store that keeps a wiki whole (its own start takes the files).
// An error where the file can't be looked for.
func (st *Store) initSkipped() (bool, error) {
	if !st.Cfg.Init || openStore != nil {
		return true, nil
	}
	switch _, err := os.Lstat(st.FormatPath()); {
	case err == nil:
		return true, nil
	case !errors.Is(err, fs.ErrNotExist):
		return true, fmt.Errorf("%s can't be looked for (%v), to see whether the folder is a wiki already", FormatFileName, err)
	}
	return wikiBeforeFormatFile(st.Cfg.Data)
}

// initTop: the entries at the folder's top InitFolder moves into main/
// (all but .zone and main), A–Z, a folder's name ending in "/"; refused
// where the top can't be listed, or holds a .git, the users' folder of a
// wiki kept in a repository per space, or a folder with its own .git:
// a history is never moved into another.
func (st *Store) initTop() ([]string, error) {
	es, err := os.ReadDir(st.Cfg.Data)
	if err != nil {
		return nil, fmt.Errorf("%s can't be listed, to see what --init makes a wiki of: %v", st.Cfg.Data, err)
	}
	users, _ := place.SpaceStores.UsersFolder()
	var top []string
	for _, e := range es {
		name := e.Name()
		if name == people.StateDirName || name == string(mainStore) {
			continue
		}
		git := false
		if e.IsDir() {
			git, err = history.HasGitDir(filepath.Join(st.Cfg.Data, name))
		}
		switch {
		case err != nil:
			return nil, err
		case name == ".git" || name == users || git:
			return nil, fmt.Errorf("%s holds %s at its top, a history or a wiki's own folder, which --init doesn't move: "+
				"a wiki keeps the main space's pages in main/, with a history Zonewiki begins. Move it out of the folder "+
				"(or start Zonewiki on an empty folder and add the pages), then start again with --init", st.Cfg.Data, name)
		}
		if e.IsDir() {
			name += "/"
		}
		top = append(top, name)
	}
	return top, nil
}

// initMainState: what main/ holds for InitFolder: "" nothing there,
// "files" a folder without a history (or one a stop left without a
// commit: made again in place), "ours" a history whose first commit
// Zonewiki made for main (a stop before the format file); refused: an
// entry there that is no folder, a history not Zonewiki's, or one beside
// entries still at the top (moved means made after). An error where it
// can't be looked at.
func (st *Store) initMainState(main string, moving bool) (string, error) {
	info, err := os.Lstat(main)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("%s can't be looked at, to make it the main space's folder: %v", main, err)
	case !info.IsDir():
		return "", fmt.Errorf("%s is no folder, and --init makes it the main space's folder: rename it, then start again with --init", main)
	}
	git, err := history.HasGitDir(main)
	if err != nil || !git {
		return "files", err
	}
	if !st.Cfg.Caps.History {
		return "", fmt.Errorf("%s has a history (.git), and git isn't installed (not on PATH) to read it: install git", main)
	}
	commits := st.initGit(main, "rev-list", "-n1", "--all")
	if commits.Code != 0 {
		return "", fmt.Errorf("the history in %s can't be read (%s): mend it, or remove %s/.git, then start again with --init",
			main, strings.TrimSpace(commits.Stderr), main)
	}
	if strings.TrimSpace(commits.Stdout) == "" {
		return "files", nil // git init and no commit: a stop in MakeSpaceRepo
	}
	first := st.initGit(main, "log", "--max-parents=0", "--format=%an %(trailers:key="+history.SpaceTrailerKey+",valueonly,separator=)", "HEAD")
	if moving || first.Code != 0 || strings.TrimSpace(first.Stdout) != AppName+" "+string(mainStore) {
		return "", fmt.Errorf("%s has a history (.git) Zonewiki didn't begin, or files are still at the top beside it: --init "+
			"makes main/ a history of its own and takes no other on. Move %s/.git away, then start again with --init", main, main)
	}
	return "ours", nil
}

// initMove: the entries top moved into main (made where it isn't
// there) once ask says yes, each by a rename and synced (Config.Sync);
// refused, nothing moved, on a no, where no one can be asked, or where
// main holds an entry of the name already.
func (st *Store) initMove(main string, top []string, ask InitAsk) error {
	for _, name := range top {
		in := filepath.Join(main, strings.TrimSuffix(name, "/"))
		if _, err := os.Lstat(in); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s is at the top of %s and in main/ too (or can't be looked at there: %v), so --init can't "+
				"move it into main/: nothing moved. Rename one, then start again with --init", name, st.Cfg.Data, err)
		}
	}
	names := strings.Join(top, ", ")
	yes, asked := ask(fmt.Sprintf("%s holds files at its top (%s). A wiki keeps the main space's pages in main/, so --init "+
		"moves them into %s and makes them its first commit. Move them? [y/N] ", st.Cfg.Data, names, main))
	switch {
	case !asked:
		return fmt.Errorf("%s holds files at its top (%s), which --init would move into main/, the main space's folder, "+
			"and no one can be asked (no terminal): nothing moved. Start Zonewiki with --init once on a terminal to answer, "+
			"or move them into main/ yourself and start again", st.Cfg.Data, names)
	case !yes:
		return fmt.Errorf("nothing moved: %s is as it was. Move the files into main/ yourself and start again with --init, "+
			"or set ZONE_DATA to an empty folder or to your wiki", st.Cfg.Data)
	}
	if err := os.MkdirAll(main, 0o777); err != nil {
		return fmt.Errorf("%s can't be made (%v), so nothing moved: mend that and start again with --init", main, err)
	}
	for _, name := range top {
		name = strings.TrimSuffix(name, "/")
		if err := os.Rename(filepath.Join(st.Cfg.Data, name), filepath.Join(main, name)); err != nil {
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

// initMakeMain: main made the main space's repository in place
// (MakeSpaceRepo: its files Zonewiki's first commit; the folder alone
// without git), git given the whole history's time (history.JoinTimeout:
// a folder of many files), then the test's stop asked (stepInitMade).
func (st *Store) initMakeMain(main string) error {
	run := SpaceRepoRun{}
	if st.Cfg.Caps.History {
		run.Git = func(env []string, args ...string) GitResult { return st.initGitEnv(main, env, args...) }
	}
	if _, err := MakeSpaceRepo(main, string(mainStore), time.Now().Unix(), run); err != nil {
		return fmt.Errorf("main/'s first commit can't be made (%v): mend that and start again with --init, which makes it again", err)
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
