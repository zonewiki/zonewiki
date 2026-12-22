// What a start finds the wiki to be: named (a user in its settings, its
// format file not saying otherwise), to be named now, or not named yet; or why it won't start on it
// (StartKind). It only reads; first the start takes the folder's lock
// (TakeFolderLock).

package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// ErrFolderTaken: the wiki folder's lock is held by another (LockFolder):
// a Zonewiki runs on the folder, or an import into it. A constant, as the
// package exports no variable: written, it would turn off the folder lock
// (LockFolder returns it, TakeFolderLock tells it by errors.Is).
const ErrFolderTaken storeError = "another Zonewiki is running on this folder"

// ErrLockTaken: a file's lock is held by another (LockFileNow, which
// doesn't wait for it). A constant, as ErrFolderTaken.
const ErrLockTaken storeError = "another holds the lock"

// storeError: an error of the store's that is a constant (ErrFolderTaken,
// ErrLockTaken).
type storeError string

func (e storeError) Error() string { return string(e) }

// TakeFolderLock: the start takes the wiki folder's lock (LockFolder) and
// keeps it on the store for the life of the process, before anything of
// the start mends or writes: ErrFolderTaken stops the start, and so does
// any other lock that can't be had (folderLockErr), but on a system or a
// file system without file locks, where the start goes on without it,
// logged, and what only a lone Zonewiki may do is not done. Taken again
// by a store that holds it, it keeps the one it has.
func (st *Store) TakeFolderLock() error {
	if st.folderLock != nil {
		return nil
	}
	f, err := LockFolder(st.Cfg.Data)
	if err != nil {
		return folderLockErr(err)
	}
	st.folderLock = f
	return nil
}

// folderLockErr: what the start does with err, why LockFolder failed
// (F14): nil, logged, where locking is unsupported (errors.ErrUnsupported:
// no flock, ENOTSUP, ENOSYS); ErrFolderTaken as it is; any other error
// refuses, since zonewiki format and a second Zonewiki on the folder rely
// on the lock.
func folderLockErr(err error) error {
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		oplog.Logf("the wiki folder's lock can't be had: this system or file system has no file locks (%v); starting without it", err)
		return nil
	case errors.Is(err, ErrFolderTaken):
		return err
	}
	return fmt.Errorf("the wiki folder's lock can't be had (%v): zonewiki format and a second Zonewiki on the folder rely "+
		"on it, so the start doesn't go on without it. Mend that (the folder, its owner and mode, a file system that "+
		"locks) and start again", err)
}

// StartKind: what a start does with the wiki's users (Store.StartKind).
type StartKind int

const (
	// NotNamed: no user yet, by the format file's word (UnnamedIn; format
	// 0 or 1), none in the settings.
	NotNamed StartKind = iota
	// NameNow: users in the settings of a wiki not named yet (a new one's
	// first start, zonewiki user add, or a naming cut off): the start names
	// it (NameAtStart; a wiki in format 0 or 1 takes format 2).
	NameNow
	// Named: users, format 2 or above without the word of UnnamedIn.
	Named
)

// StartKind: what the wiki is to this start, by its format on disk (none:
// 0), the users in the settings taken, its history and the folders of an
// older layout (oldFolder); every answer it can't give is an error,
// never "no users". ReposFormat with the word of UnnamedIn is a wiki not
// named yet, whichever start made it: with users they are named now
// (NameNow, asked HadUsersBefore), without any it waits for them, but
// where it shows it had some (reposLostUsers). Any format from 2 on
// without the word means named: without a user it is refused, whatever
// it holds (usersLost). Format 0 or 1 with users is refused where it had users
// before (a user's commit, or folders in private/ or groups/), which only
// Zonewiki 0.8 takes on; with none, where the settings file lost them
// (a user's commit, or without .git a folder in spaces/~/, private/ or
// groups/), an old wiki password beside or not: its naming would be refused
// too (HadUsersBefore). First, whatever the format, a pack of the
// repository that lost its index is indexed again (mendPackIndex).
//
// A start asks it after the folder's checks (FormatRefusalIn,
// StartFolderError) and StartFolder, so it finds ReposFormat or the start
// stopped before: formats 1 to 3 and a copy without its format file are
// refused there (a SQLite wiki.db alone by storeNewWikiError), and a new
// wiki is given ReposFormat. Its answers for formats 0 to 3 (lostUsers,
// NameNow, the refusal of 2 and 3) are a second guard a real start
// doesn't reach; they stay, as the naming doors and the wiki's naming
// tests still take formats 0 and 1 (HadUsersBefore, NameNow).
func (st *Store) StartKind() (StartKind, error) {
	if err := st.mendPackIndex(); err != nil {
		return NotNamed, err
	}
	said, err := readFormatIn(st.Cfg.Data, false)
	if err != nil {
		return NotNamed, fmt.Errorf("%s can't be read: %v", FormatFileName, err)
	}
	format, s := said.n, st.Settings()
	switch {
	case said.unnamed && s.Users == nil:
		return NotNamed, st.reposLostUsers()
	case said.unnamed:
		return NameNow, st.HadUsersBefore()
	case format == ReposFormat && s.Users == nil:
		return NotNamed, st.usersLost()
	case format >= SpacesFormat && s.Users != nil:
		return Named, nil
	case format >= SpacesFormat:
		return NotNamed, fmt.Errorf("the wiki's files are in format %d (%s), which only a wiki with users is in, and its settings name no user: "+
			"restore %s from a backup, or add a user (zonewiki user add NAME)", format, FormatFileName, people.ConfigName())
	case s.Users != nil:
		return NameNow, st.HadUsersBefore()
	}
	return NotNamed, st.lostUsers()
}

// usersLost: why a named wiki in ReposFormat whose settings name no user
// isn't started: always an error, main/ alone too, since its format file
// says it had users. Where nothing on disk shows a user
// (neverNamedShown), the way on of a wiki that never had one, whose
// format file was lost and written again as 4, is said too.
func (st *Store) usersLost() error {
	if err := st.reposLostUsers(); err != nil {
		return err
	}
	never := ""
	if st.neverNamedShown() {
		never = fmt.Sprintf(". Only if this wiki never had a user, write \"%d %s\" into %s instead: whoever opens it first then makes "+
			"its first user", ReposFormat, formatUnnamed, FormatFileName)
	}
	return fmt.Errorf("the wiki's files are in format %d (%s), as a wiki with users is once it is named, and its settings file %s "+
		"names no user: the users' file is lost. Restore %s from a backup, or add a user (zonewiki user add NAME)%s",
		ReposFormat, FormatFileName, people.ConfigName(), people.ConfigName(), never)
}

// neverNamedShown: everything usersLost can ask says the wiki never had
// a user: .zone holds none of the files that only a wiki with users gets
// (the spaces' files, the main space's among them, which the naming
// writes, the spaces' log, the connections, the links, the removed users'
// names: an emptied one too), its list of repositories
// names main's alone, and the history was read and names no user
// (HadUsersBefore). False where any
// of it can't be told, a wiki without a history too: the words it lets
// usersLost say open the first-run page to whoever comes first.
func (st *Store) neverNamedShown() bool {
	for _, path := range []string{st.StatePath(people.SpaceFilesDir), st.StatePath(people.SpacesLogName),
		st.StatePath("grants"), st.StatePath("links"), st.StatePath("removed-users")} {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
	}
	made, err := readReposList(st.Cfg.Data)
	delete(made, string(mainStore))
	if err != nil || len(made) > 0 {
		return false
	}
	there, err := st.anyHistory()
	return err == nil && there && st.HadUsersBefore() == nil
}

// anyHistory: whether the wiki has a history to read: a repository
// (anyRepository), on the store openStore names its database.
func (st *Store) anyHistory() (bool, error) {
	if openStore == nil {
		return st.anyRepository()
	}
	s, done, err := st.openedStore()
	if err != nil {
		return false, err
	}
	defer done()
	return s != nil, nil
}

// reposLostUsers: why a wiki in ReposFormat whose settings name no user
// lost its users' file: the users' folder (~/) is there, or a made
// space's folder (a store the table keys but main, or a repository no
// one's at the root); on a store that keeps a wiki whole (openStore:
// SQLite) the store is asked (storeHeldBeyondMain), as its folders are
// no store's; nil with main alone, or nothing: a wiki not named
// yet (NotNamed) where the format file says so, else lost all the same
// (usersLost). An error where a folder can't be looked at.
func (st *Store) reposLostUsers() error {
	at, err := "", error(nil)
	if openStore != nil {
		at, err = st.storeHeldBeyondMain()
	} else {
		at, err = storeRepoIn(st.Cfg.Data, string(mainStore))
	}
	if err != nil {
		return fmt.Errorf("%s in %s can't be looked at (%v), to see whether the wiki had users: make it readable", at, st.Cfg.Data, err)
	}
	if at == "" && openStore == nil {
		keys, err := st.storeKeys()
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(keys, func(k storage.StoreKey) bool { return k != mainStore }); i >= 0 {
			at = string(keys[i])
		}
	}
	if at == "" {
		return nil
	}
	return usersFileLost(at)
}

// usersFileLost: reposLostUsers' words, at what says the wiki had users
// (topBeforeMain's too, for the users' folder).
func usersFileLost(at string) error {
	return fmt.Errorf("the wiki's files are in format %d (%s), and its settings file %s names no user, but %s is there, "+
		"as a wiki with users keeps its users' spaces (~/) and its made spaces: the users' file is lost. "+
		"Restore %s from a backup, or add a user (zonewiki user add NAME)",
		ReposFormat, FormatFileName, people.ConfigName(), at, people.ConfigName())
}

// storeHeldBeyondMain: what the store openStore names holds that says a
// wiki had users: the first folder at its top but main's (a user's
// folder ~, a made space's), or else a user's version ("a version by
// alice"); "" where it holds main's pages by Zonewiki alone, or nothing.
// An error where it can't be read: never "nothing there".
func (st *Store) storeHeldBeyondMain() (string, error) {
	s, done, err := st.openedStore()
	switch {
	case err != nil:
		return DBName, err
	case s == nil:
		return "", nil // no database: nothing in it
	}
	defer done()
	folders, err := s.Folders(context.Background(), "")
	if err != nil {
		return ".", err
	}
	slices.Sort(folders)
	if i := slices.IndexFunc(folders, func(f string) bool { return f != string(mainStore) }); i >= 0 {
		return folders[i], nil
	}
	switch user, err := st.usersInHistory(); {
	case err != nil:
		return "its history", err
	case user != "":
		return "a version by " + user, nil
	}
	return "", nil
}

// HadUsersBefore: why a wiki not named yet (NotNamedYet) whose settings
// name users had users before they were named (a user's commit, folders
// in private/ or groups/), which in format 0 or 1 only Zonewiki 0.8 takes
// on, and in ReposFormat (its format file's word lost or put back from
// before) only a backup; nil where it had none.
// Asked wherever a wiki is named: at a start (StartKind), at /setup and
// at a reload that brings the first users (nameWiki), so every door
// answers a wiki alike. A history that can't be read is an error.
func (st *Store) HadUsersBefore() error {
	user, err := st.usersInHistory()
	if err != nil {
		return err
	}
	folder := ""
	if user == "" {
		if folder, err = st.oldFolder(); err != nil || folder == "" {
			return err
		}
	}
	format, err := st.ReadWikiFormat()
	switch {
	case err != nil:
		return fmt.Errorf("%s can't be read: %v", FormatFileName, err)
	case user == "":
		return oldFoldersError(folder, format)
	case format == ReposFormat:
		return fmt.Errorf("this wiki had users before (%s made changes in its history), and %s says it was never named: "+
			"what %s/ held is lost, or an older copy was put back. Restore %s/ whole from one backup",
			user, FormatFileName, people.StateDirName, people.StateDirName)
	}
	return fmt.Errorf("this wiki had users before (%s made changes in its history), and its files are in an older format (%s): "+
		"start it once with Zonewiki 0.8, which takes them on, then this release", user, FormatFileName)
}

// lostUsers: why a wiki in format 0 or 1 whose settings name no user lost
// its users' file: a user's commit in its history, or without a history
// (a copy without its dot-files) a folder of its spaces, users or groups
// (spaces/, private/, groups/; on format 4's paths, a copy that lost its
// format file too, ~/ or a space's folder at the top: topFolder), refused
// also where a wiki never named is run without git; nil where nothing
// says it had users. On the store openStore names (SQLite) the history
// is its versions' authors, and a folder of those that holds a page or
// file in it refuses whatever the history holds: a database loaded from
// a wiki's files has no user's version to say it had users.
func (st *Store) lostUsers() error {
	user, err := st.usersInHistory()
	if err != nil {
		return err
	}
	if user != "" {
		return fmt.Errorf("this wiki had users (%s made changes in its history), but its settings file %s, "+
			"which holds them, names no user: it isn't there or holds none (Zonewiki doesn't keep it in git, "+
			"so a clone of the git remote has none). "+
			"Restore %s from a backup, or add the users again with Zonewiki 0.8 (zonewiki user add NAME) and start it once with 0.8, "+
			"which takes them on, then this release.",
			user, people.ConfigName(), people.ConfigName())
	}
	// Any folder in spaces/, not only a user's (spaces/~/): a made space's
	// pages were its members' alone too.
	spaces := path.Dir(path.Dir(place.OneStore.UserFolder(""))) // spaces
	folder, err := st.oldFolder()
	if err == nil && folder == "" {
		folder, err = st.firstFolderOf(spaces)
	}
	if err == nil && folder == "" {
		folder, err = st.topFolder()
	}
	if err != nil || openStore != nil && folder == "" {
		return err
	}
	if openStore != nil {
		return fmt.Errorf("this wiki's database (%s) holds no user's version, no format file (%s), and its settings file %s names no user, "+
			"but %s holds a page, as a named wiki keeps its users' pages (~/) and its spaces' at its top, or kept them in %s/ "+
			"or before that in %s/ and %s/: if it is a copy of a named wiki, copy its %s/ and %s with it, or restore %s from a backup",
			DBName, FormatFileName, people.ConfigName(), folder, spaces, place.FormerUsersFolder(), place.FormerGroupsFolder(),
			people.StateDirName, OldFormatFileName, people.ConfigName())
	}
	if there, err := st.anyRepository(); err != nil || there || folder == "" {
		return err
	}
	return fmt.Errorf("this wiki has no history (.git), no format file (%s), and its settings file %s names no user, "+
		"but %s holds a folder, as a named wiki keeps its users' pages (~/) and its spaces' at its top, or kept them in %s/ "+
		"or before that in %s/ and %s/: if it is a copy of a named wiki, copy it again with its hidden files (.git, %s/, %s), "+
		"or restore %s from a backup; if it really is a new wiki, not named yet, move its pages into main/ and rename or remove "+
		"the other folders at its top and in %s/, %s/ and %s/",
		FormatFileName, people.ConfigName(), folder, spaces, place.FormerUsersFolder(), place.FormerGroupsFolder(),
		people.StateDirName, OldFormatFileName, people.ConfigName(), spaces, place.FormerUsersFolder(), place.FormerGroupsFolder())
}

// topFolder: the first folder at the wiki's top, but those a wiki never
// named holds (main/, the start's or --init's, and notNewWikisFile's),
// that holds something (firstFolder): a user's folder (~/) or a made
// space's on format 4's paths; on the store openStore names, the first
// folder at its top but main (storeHeldBeyondMain, whose history its
// caller asked already). An error where it can't be looked at.
func (st *Store) topFolder() (string, error) {
	if openStore != nil {
		at, err := st.storeHeldBeyondMain()
		if err != nil {
			return "", fmt.Errorf("%s in %s can't be read, to see whether it holds a user's or a space's pages: %v", at, DBName, err)
		}
		return at, nil
	}
	return firstFolder(os.DirFS(st.Cfg.Data), ".")
}

// oldFoldersError: why a wiki in format can't be named while private/ or
// groups/ hold a folder (folder: oldFolder), as a user's or a group's
// pages were kept before spaces/ (place.FormerUsersFolder), which only
// Zonewiki 0.8 moves, and not in a wiki in ReposFormat (HadUsersBefore).
func oldFoldersError(folder string, format int) error {
	if format == ReposFormat {
		return fmt.Errorf("%s holds a folder, as a wiki with users kept its users' and groups' pages before spaces/, and %s says "+
			"this wiki was never named: if it had users, restore its whole folder from one backup; if not, rename %s/ and %s/, "+
			"or move them out of the wiki's folder", folder, FormatFileName, place.FormerUsersFolder(), place.FormerGroupsFolder())
	}
	return fmt.Errorf("%s holds a folder, as a wiki with users kept its users' and groups' pages before spaces/: "+
		"if it had users, start it once with Zonewiki 0.8, which moves them into spaces/, then this release; "+
		"if not, rename %s/ and %s/", folder, place.FormerUsersFolder(), place.FormerGroupsFolder())
}

// oldFolder: the first folder in private/ or groups/ ("private/alice"),
// "" where neither holds one; an error where either can't be listed.
func (st *Store) oldFolder() (string, error) {
	for _, dir := range []string{place.FormerUsersFolder(), place.FormerGroupsFolder()} {
		if folder, err := st.firstFolderOf(dir); err != nil || folder != "" {
			return folder, err
		}
	}
	return "", nil
}

// firstFolderOf: the first folder in dir that holds something: on disk
// (firstFolder: a file at any depth, a link) for the git store, through
// the store openStore names (storeFirstFolder: a page or a file at any
// depth, as its Folders says) for another; the disk isn't read there.
func (st *Store) firstFolderOf(dir string) (string, error) {
	if openStore != nil {
		return st.storeFirstFolder(dir)
	}
	return firstFolder(os.DirFS(st.Cfg.Data), dir)
}

// firstFolder: the first folder in dir, a folder of the wiki whose folder
// wiki is ("private/alice"; "." its top, but a new wiki's folders:
// topFolder), that holds a file (heldFile), "" where it holds none
// or isn't there; an error where it, or anything in its folders, can't be
// listed. A link counts, as it may name a folder.
func firstFolder(wiki fs.FS, dir string) (string, error) {
	entries, err := fs.ReadDir(wiki, dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s/ can't be listed, to see whether it holds a user's or a group's pages: %v", dir, err)
	}
	for _, e := range entries {
		folder := path.Join(dir, e.Name())
		switch {
		case dir == "." && (e.Name() == string(mainStore) || notNewWikisFile(e.Name())):
			continue
		case e.Type()&fs.ModeSymlink != 0:
			return folder, nil
		case !e.IsDir() || hiddenName(e.Name()):
			continue
		}
		held, err := heldFile(wiki, folder)
		if err != nil {
			return "", fmt.Errorf("%s/ can't be listed, to see whether it holds a user's or a group's pages: %v", folder, err)
		}
		if held {
			return folder, nil
		}
	}
	return "", nil
}

// heldFile: whether the folder dir of wiki holds anything but folders, at any
// depth, outside a dot-named file or folder (.git, .DS_Store): an empty
// folder, or one of a tool's, held no one's pages. An error where a
// folder in it can't be listed.
func heldFile(wiki fs.FS, dir string) (bool, error) {
	found := errors.New("found")
	err := fs.WalkDir(wiki, dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case p == dir:
			return nil
		case hiddenName(d.Name()) && d.IsDir():
			return fs.SkipDir
		case hiddenName(d.Name()) || d.IsDir():
			return nil
		}
		return found
	})
	if errors.Is(err, found) {
		return true, nil
	}
	return false, err
}

// hiddenName: a dot-named file or folder.
func hiddenName(name string) bool { return strings.HasPrefix(name, ".") }

// anyRepository: whether any of the wiki's repositories has its .git
// (history.HasGitDir); an error where one can't be looked at, never read
// as none there.
func (st *Store) anyRepository() (bool, error) {
	rs, err := st.allRepos()
	if err != nil {
		return false, err
	}
	for _, r := range rs {
		if there, err := history.HasGitDir(r.dir()); err != nil || there {
			return there, err
		}
	}
	return false, nil
}
