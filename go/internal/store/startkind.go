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
	"slices"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// ErrFolderTaken: the wiki folder's lock is held by another (LockFolder):
// a Zonewiki runs on the folder, or an import into it. A constant, as the
// package exports no variable: written, it would turn off the folder lock
// (LockFolder returns it, TakeFolderLock tells it by errors.Is).
//
//zone:door
const ErrFolderTaken storeError = "another Zonewiki is running on this folder"

// ErrLockTaken: a file's lock is held by another (LockFileNow, which
// doesn't wait for it). A constant, as ErrFolderTaken.
//
//zone:door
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
// refuses, since a second Zonewiki on the folder relies
// on the lock.
func folderLockErr(err error) error {
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		oplog.Logf("the wiki folder's lock can't be had: this system or file system has no file locks (%v); starting without it", err)
		return nil
	case errors.Is(err, ErrFolderTaken):
		return err
	}
	return fmt.Errorf("the wiki folder's lock can't be had (%v): a second Zonewiki on the folder relies "+
		"on it, so the start doesn't go on without it. Mend that (the folder, its owner and mode, a file system that "+
		"locks) and start again", err)
}

// StartKind: what a start does with the wiki's users (Store.StartKind).
type StartKind int

const (
	// NotNamed: no user yet, by the format file's word (UnnamedIn), none
	// in the settings.
	NotNamed StartKind = iota
	// NameNow: users in the settings of a wiki not named yet (a new one's
	// first start, zonewiki user add, or a naming cut off): the start names
	// it (NameAtStart).
	NameNow
	// Named: users, and a format file without the word of UnnamedIn.
	Named
)

// StartKind: what the wiki is to this start, by its format file, the
// users in the settings taken and its history; every answer it can't give
// is an error, never "no users". The word of UnnamedIn is a wiki not named yet, whichever start
// made it: with users they are named now (NameNow, asked HadUsersBefore),
// without any it waits for them, but where it shows it had some
// (reposLostUsers). Without the word it is named: without a user it is
// refused, whatever it holds (usersLost). First a pack of the repository
// that lost its index is indexed again (mendPackIndex), and what a power
// cut broke in the histories is repaired (mendHistories).
//
// A start asks it after the folder's checks (FormatRefusalIn,
// StartFolderError) and StartFolder, which gives a new wiki ReposFormat;
// any other format, or none, is refused here too (formatNotServed), never
// answered as named or as new.
// Open to main, which starts the wiki by it.
//
//zone:door main
func (st *Store) StartKind() (StartKind, error) {
	if err := st.mendPackIndex(); err != nil {
		return NotNamed, err
	}
	st.mendHistories(history.GitTimeout)
	said, err := readFormatIn(st.Cfg.Data)
	if err != nil {
		return NotNamed, fmt.Errorf("%s can't be read: %v", FormatFileName, err)
	}
	users := st.Settings().Users != nil
	switch {
	case said.n != ReposFormat:
		return NotNamed, formatNotServed(said.n)
	case said.unnamed && !users:
		return NotNamed, st.reposLostUsers(true)
	case said.unnamed:
		return NameNow, st.HadUsersBefore()
	case !users:
		return NotNamed, st.usersLost()
	}
	return Named, nil
}

// usersLost: why a named wiki in ReposFormat whose settings name no user
// isn't started: always an error, main/ alone too, since its format file
// says it had users. Where nothing on disk shows a user
// (neverNamedShown), the way on of a wiki that never had one, whose
// format file was lost and written again as 4, is said too.
func (st *Store) usersLost() error {
	if err := st.reposLostUsers(false); err != nil {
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
// writes, the spaces' log, the connections, the links, the share links, the
// removed users' names: an emptied one too), its list of repositories
// names main's alone, and the history was read and names no user
// (HadUsersBefore). False where any
// of it can't be told, a wiki without a history too: the words it lets
// usersLost say open the first-run page to whoever comes first.
func (st *Store) neverNamedShown() bool {
	for _, path := range []string{st.StatePath(people.SpaceFilesDir), st.StatePath(people.SpacesLogName),
		st.StatePath("grants"), st.StatePath("links"), st.StatePath("share-links"), st.StatePath("removed-users")} {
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
// (usersLost). Where it isn't named yet (unnamed), a user can be added only
// where the naming would take one (HadUsersBefore), whose why is said else.
// An error where a folder can't be looked at.
func (st *Store) reposLostUsers(unnamed bool) error {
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
	if unnamed {
		if why := st.HadUsersBefore(); why != nil {
			return usersFileLost(at, fmt.Sprintf("Restore %s/ whole from one backup; no user can be added as it is: %v", people.StateDirName, why))
		}
	}
	return usersFileLost(at, fmt.Sprintf("Restore %s from a backup, or add a user (zonewiki user add NAME)", people.ConfigName()))
}

// usersFileLost: reposLostUsers' words, at what says the wiki had users
// (topBeforeMain's too, for the users' folder), wayOn what to do.
func usersFileLost(at, wayOn string) error {
	return fmt.Errorf("the wiki's files are in format %d (%s), and its settings file %s names no user, but %s is there, "+
		"as a wiki with users keeps its users' spaces (~/) and its made spaces: the users' file is lost. %s",
		ReposFormat, FormatFileName, people.ConfigName(), at, wayOn)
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
// name users had users before they were named (a user's commit or space):
// its format file's word was put back from before, or what .zone held is
// lost, and only a backup is the way on; nil where it had none.
// Asked wherever a wiki is named: at a start (StartKind), at /setup and
// at a reload that brings the first users (nameWiki), so every door
// answers a wiki alike. A history that can't be read, is lost, or isn't
// the one Zonewiki made is an error, whether the settings list its space
// or not (usersInHistory).
func (st *Store) HadUsersBefore() error {
	user, err := st.usersInHistory()
	if err != nil {
		return err
	}
	if user == "" {
		return nil
	}
	return hadUsersError(user + " made changes in its history")
}

// hadUsersError: why a wiki not named yet that had users, by what shows it
// (shown), isn't named.
func hadUsersError(shown string) error {
	return fmt.Errorf("this wiki had users before (%s), but %s doesn't say that it is named: "+
		"what %s/ held is lost, or an older copy was put back. Restore %s/ whole from one backup",
		shown, FormatFileName, people.StateDirName, people.StateDirName)
}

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
