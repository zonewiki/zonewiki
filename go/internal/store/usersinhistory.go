// Whether the wiki ever had users, by its history (usersInHistory), asked
// before it is named as a new one: every store it may ever have had, and
// why one that can't answer is an error, never "no users".

package store

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// usersInHistory: a user who made a commit in the wiki's history, "" if
// none did (spacerepo's UserInHistory). A wiki with such commits had
// users, so it isn't named as a new one (HadUsersBefore). On the store
// openStore names, its own history is read (storeUsersInHistory), never
// .git. Every store the wiki may ever have had (storesToName) is asked in
// turn until one names a user; a user's own names them by being there
// (usersStore); one that can't be read is an error, never "no users" (R5),
// and so is a store that can't answer (servedWay: its
// repository lost before the scan or since), whose folder without .git
// would read as no history, one that isn't what the list of the
// repositories Zonewiki made says (notAsListed), and one whose repository
// lacks the first commit the list names (notFirstCommit). A wiki made
// without git has none to lose.
func (st *Store) usersInHistory() (string, error) {
	if openStore != nil {
		return st.storeUsersInHistory()
	}
	keys, made, err := st.storesToName()
	if err != nil {
		return "", err
	}
	for _, key := range keys {
		r := st.repoOf(key)
		m, listed := made[string(key)]
		if keyFolder(key).user != "" {
			return "", r.usersStore(listed)
		}
		err := st.servedWay(key)
		if err == nil {
			err = r.notAsListed(m, listed)
		}
		if err != nil {
			return "", st.noHistoryToName(key, err)
		}
		if user, err := r.gitRepo().UserInHistory(st.Cfg.Caps.History); err != nil || user != "" {
			return user, err
		}
		if m.Sha != "" && !r.holds(m.Sha) {
			return "", notFirstCommit(r.dir(), m.Sha)
		}
	}
	return "", nil
}

// storesToName: the stores usersInHistory asks, A–Z, and the list of the
// repositories Zonewiki made, by key: the table's, each on the list, and
// each folder there that may be one (maybeStore), whether the settings list
// its space or not: a space's file may be lost with it. A user's are told by
// the list and the disk alone: the table keeps a home a scan found until the
// next, and one moved away since needs no restart. An error where any of it can't be read, never
// fewer. Read together under scanMu, so a store being put in place
// (placeMade) is found on the list and in its folder, or on neither; no git
// runs under it.
func (st *Store) storesToName() ([]storage.StoreKey, map[string]RepoMade, error) {
	st.scanMu.Lock()
	defer st.scanMu.Unlock()
	keys, err := st.storeKeys()
	if err != nil {
		return nil, nil, err
	}
	data := st.dataDir()
	made, err := readReposList(data)
	if err != nil {
		return nil, nil, err
	}
	keys = slices.DeleteFunc(keys, func(key storage.StoreKey) bool { return keyFolder(key).user != "" })
	for key := range made {
		keys = append(keys, storage.StoreKey(key))
	}
	found, unlisted := storeFolders(data)
	if err := errors.Join(unlisted.errs()...); err != nil {
		return nil, nil, fmt.Errorf("the spaces' folders in %s can't all be listed, to see whether the wiki had users: %v", data, err)
	}
	for _, f := range found {
		key := storage.StoreKey(f.key)
		if slices.Contains(keys, key) {
			continue
		}
		if maybe, err := maybeStore(f, keyDir(data, key)); err != nil {
			return nil, nil, err
		} else if maybe {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return slices.Compact(keys), made, nil
}

// maybeStore: whether f, at dir, may be a store no list names: a user's by
// being there, any other by its repository; false for a file, or a link to
// one. An error where that can't be told.
func maybeStore(f storeFolder, dir string) (bool, error) {
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		return false, nil
	}
	if f.user != "" {
		return true, nil
	}
	there, err := history.HasGitDir(dir)
	if err != nil {
		return false, fmt.Errorf("whether %s is a space's repository can't be told, to see whether the wiki had users (%v): "+
			"make it readable, or move it out of the wiki's folder if it is none of the wiki's", dir, err)
	}
	return there, nil
}

// usersStore: why a wiki where the store, a user's, is on the list of the
// repositories Zonewiki made (listed), or its folder there, isn't named:
// Zonewiki makes none before the naming is noted (NoteFormat, then
// KeepStoresMade), so listed the wiki had users, whatever is left of the
// store; not listed, somebody put it there, or the list is older. No git
// runs.
func (r *repo) usersStore(listed bool) error {
	if listed {
		return hadUsersError(fmt.Sprintf("%s is on %s/%s, the list of the repositories Zonewiki made, as only a user's space is",
			r.key, people.StateDirName, ReposListName))
	}
	if err := r.st.storeWay(r.key); err != nil {
		return err
	}
	switch there, err := history.HasGitDir(r.dir()); {
	case err != nil:
		return err
	case there:
		return foreignRepoErr(string(r.key), r.dir())
	}
	return madeByHandErr(r.key, r.dir())
}

// notAsListed: why what is in the store's folder isn't what m, its line on
// the list of the repositories Zonewiki made, says (listed: there is one),
// so its history may be lost, or another's; nil where it is, and for the
// store "", which no line names. No git runs: one not on the list isn't
// Zonewiki's to read. A folder without a history is as listed only where
// git isn't installed and the line names no first commit. Not on the
// list, main/ is refused without a repository too; any other such folder
// is no store. Not for a user's (usersStore).
func (r *repo) notAsListed(m RepoMade, listed bool) error {
	if r.key == "" {
		return nil
	}
	there, err := history.HasGitDir(r.dir())
	switch {
	case err != nil:
		return err
	case there && !listed:
		return foreignRepoErr(string(r.key), r.dir())
	case there:
		return nil
	case listed && (r.st.Cfg.Caps.History || m.Sha != ""):
		return noRepositoryHere(r.key, r.dir())
	case listed:
		if _, err := os.Stat(r.dir()); err != nil {
			return noRepositoryHere(r.key, r.dir())
		}
	case r.key == mainStore:
		state, err := r.st.mainStateNow()
		if err != nil {
			return err
		}
		return r.st.startMainRefused(state, formatSaid{unnamed: true})
	}
	return nil
}

// notFirstCommit: why the repository in dir, which lacks sha, the first
// commit the list of the repositories Zonewiki made names for it, says
// nothing of the users the wiki had, and the ways on. Any commit it holds
// that has no parent will do in the line: it is only looked for.
func notFirstCommit(dir, sha string) error {
	list := people.StateDirName + "/" + ReposListName
	return fmt.Errorf("the repository in %s lacks the space's first commit %s (%s), so it is another one, or its history was "+
		"rewritten. Put the space's own back from a backup, or %s/ whole from the same one. Only if you rewrote its history on "+
		"purpose: stop Zonewiki and write its first commit now (git -C %s rev-list --max-parents=0 HEAD; any one, where it "+
		"prints several) in place of %s in that line", dir, sha, list, people.StateDirName, dir, sha)
}

// noHistoryToName: why, for which the store key can't be asked for users'
// commits, in the words a start has for a main/ without its history
// (mainLostError): one made without git, git there since, has another way
// on than a backup.
func (st *Store) noHistoryToName(key storage.StoreKey, why error) error {
	if key != mainStore {
		return why
	}
	if state, err := st.mainStateNow(); err == nil && (state == mainLost || state == mainNoHistory) {
		return st.mainLostError(state, true)
	}
	return why
}
