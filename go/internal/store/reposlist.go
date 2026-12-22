// The list of the repositories Zonewiki made (.zone/repos, design-8 S2):
// one line a store's key, how its repository came (by the format's
// switch, the start, a first write, an adopt) and its first commit. A
// store is a key only where its folder's repository is on the list
// (storeOnDisk): a .git put at a space's place by anyone else is never
// handed to git. Written whole (temp file, rename, synced) by one
// function (ListRepos) under its own lock (.zone/repos.lock), taken
// inside the settings lock its writer holds, shared or not, so two
// writers lose no line.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// ReposListName: the list's file in .zone; its lock is the name with
// .lock.
const ReposListName = "repos"

// How a repository on the list came (RepoMade.How).
const (
	RepoByFormat = "format" // the format's switch put it in place
	repoByStart  = "start"  // a new wiki's start made main's
	repoByWrite  = "write"  // a store's first write made it
	RepoByAdopt  = "adopt"  // zonewiki space adopt took a folder's history in
	RepoByImport = "import" // the import brought it from the archive
)

// RepoMade: one line of the list: the store's key, how its repository
// came (RepoBy…) and its first commit ("" where git kept no history).
type RepoMade struct {
	Key, How, Sha string
}

// reposHeader: the list's first line, for whoever opens it.
const reposHeader = "# The repositories Zonewiki made: key, how, first commit. Zonewiki opens no other.\n"

// reposListPath: the list's file in the wiki's folder data.
func reposListPath(data string) string { return filepath.Join(StateDirIn(data), ReposListName) }

// readReposList: the list in the wiki's folder data, by key; empty where
// there is no file (no repository made yet: a store's folder with a .git
// is then no one's). An error where it can't be read or a line isn't
// one of the list's: never read as empty.
func readReposList(data string) (map[string]RepoMade, error) {
	b, err := os.ReadFile(reposListPath(data))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]RepoMade{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s/%s can't be read (%v), so which repositories Zonewiki made can't be told: make it readable",
			people.StateDirName, ReposListName, err)
	}
	list := map[string]RepoMade{}
	for i, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 3 || !repoKeyOK(f[0]) || !repoHowOK(f[1]) {
			return nil, fmt.Errorf("%s/%s, line %d, is no line of the list (key, how, first commit; tabs between), so which "+
				"repositories Zonewiki made can't be told: mend it", people.StateDirName, ReposListName, i+1)
		}
		list[f[0]] = RepoMade{Key: f[0], How: f[1], Sha: f[2]}
	}
	return list, nil
}

// RepoFirstCommit: the first commit the list of the repositories made
// (.zone/repos) names for the store key's repository ("" where git kept
// no history), and whether it names key at all (listed); an error where
// the list can't be read, never read as not listed.
func (st *Store) RepoFirstCommit(key storage.StoreKey) (sha string, listed bool, err error) {
	list, err := readReposList(st.Cfg.Data)
	r, listed := list[string(key)]
	return r.Sha, listed, err
}

// ListedRepos: the spaces the wiki's settings on disk list (SettingsIn,
// read anew) that have pages of their own, A–Z by key, each as its line
// on the list of the repositories made has it; a made or a private space
// never written in, on no line, by its key alone (How ""). Those whose
// file alone is left, deleted for good or moved to a private space, are
// none. What a copy of the whole wiki (an export) is held against. An
// error where the settings or the list can't be told, never fewer.
func (st *Store) ListedRepos() ([]RepoMade, error) {
	s, err := SettingsIn(st.Cfg.Data)
	if err != nil {
		return nil, err
	}
	if err := registryError(s); err != nil {
		return nil, err
	}
	list, err := readReposList(st.Cfg.Data)
	if err != nil {
		return nil, err
	}
	if err := dropUnlisted(s, list); err != nil {
		return nil, err
	}
	book := s.Spaces()
	for _, sp := range book.ByName() {
		if _, made := list[sp.Name]; !made && !sp.Erased && !sp.EndedPrivate {
			list[sp.Name] = RepoMade{Key: sp.Name}
		}
	}
	for user := range s.Users {
		for _, name := range book.PrivateKeptNames(user) {
			if key, ok := place.SpaceStores.PrivateSpaceFolder(user, name); ok && list[key] == (RepoMade{}) {
				list[key] = RepoMade{Key: key}
			}
		}
	}
	return slices.SortedFunc(maps.Values(list), func(a, b RepoMade) int { return strings.Compare(a.Key, b.Key) }), nil
}

// dropUnlisted: the lines taken off list, as read, whose space s doesn't
// list (storeListed), or lists by its file alone, deleted for good or moved
// to a private space.
func dropUnlisted(s *Settings, list map[string]RepoMade) error {
	for key := range list {
		if listed, err := storeListed(s, keyFolder(storage.StoreKey(key))); err != nil {
			return err
		} else if !listed {
			delete(list, key)
		}
	}
	for _, sp := range s.Spaces().ByName() {
		if sp.Erased || sp.EndedPrivate {
			delete(list, sp.Name)
		}
	}
	return nil
}

// ReposAway: the spaces the settings s list that Zonewiki made a
// repository for (.zone/repos) and whose folder isn't there (a disk not
// mounted, a restore without it), A–Z by key: each is no store then, and
// what it holds would read as nothing. An error where that can't be told.
func (st *Store) ReposAway(s *Settings) ([]string, error) {
	list, err := readReposList(st.Cfg.Data)
	if err != nil {
		return nil, err
	}
	if err := dropUnlisted(s, list); err != nil {
		return nil, err
	}
	var away []string
	for _, key := range slices.Sorted(maps.Keys(list)) {
		if there, err := st.spaceFolderThere(storage.StoreKey(key)); err != nil {
			return nil, err
		} else if !there {
			away = append(away, key)
		}
	}
	return away, nil
}

// RepoInPlace: RepoFirstCommit of the store key's repository, which is
// there (a line outlives a folder moved away by hand): the store's
// folder and its user's each a folder (folderThere: no link, no file),
// with a .git as the scan judges one (history.HasGitDir). An error where
// one isn't there, one or the list can't be looked at, or the list
// doesn't name key.
func (st *Store) RepoInPlace(key storage.StoreKey) (sha string, err error) {
	sha, listed, err := st.RepoFirstCommit(key)
	if err != nil {
		return "", err
	}
	folder := keyDir(st.Cfg.Data, key)
	user, err1 := folderThere(filepath.Dir(folder))
	there, err2 := folderThere(folder)
	git, err3 := history.HasGitDir(folder)
	if err := errors.Join(err1, err2, err3); err != nil {
		return "", err
	}
	if !listed || !user || !there || !git {
		return "", fmt.Errorf("the store %q has no repository on %s/%s in place at %s", key, people.StateDirName, ReposListName, folder)
	}
	return sha, nil
}

// repoHowOK: how is one of the list's (RepoBy…).
func repoHowOK(how string) bool {
	return slices.Contains([]string{RepoByFormat, repoByStart, repoByWrite, RepoByAdopt, RepoByImport}, how)
}

// repoKeyOK: key names a store under SpaceStores.
func repoKeyOK(key string) bool { return key == place.MainSpaceName || place.IsStoreKey(key) }

// ListRepos: made put on the list of the wiki's folder data, each in
// place of a line of its key; where whole, the list is made alone (the
// format's switch: no line of a list from before stays). The one writer
// of the list: read and written whole (WriteDurable) under its lock
// (.zone/repos.lock), which the caller takes inside the settings lock it
// holds (LockSettings, ShareSettings), never the other way round.
func ListRepos(data string, whole bool, made ...RepoMade) error {
	return editReposList(data, func(list map[string]RepoMade) (bool, error) {
		if whole {
			clear(list)
		}
		for _, m := range made {
			list[m.Key] = m
		}
		return true, nil
	})
}

// ListImported: the list of the wiki at data, which an import put
// together, made whole of the repositories it brought (keys: at their
// folders) that the settings written there list (storeListed, as the
// start judges them), by RepoByImport; one they don't list stays off.
// Settings that can't be read, or can't judge the stores, refuse. The
// list's lock file, made in the import's stage (no one else's), is taken
// away again: the wiki it becomes isn't handed one.
func ListImported(data string, keys []string) error {
	s, err := SettingsIn(data)
	if err != nil {
		return err
	}
	if err := registryError(s); err != nil {
		return err
	}
	var made []RepoMade
	for _, key := range keys {
		listed, err := storeListed(s, keyFolder(storage.StoreKey(key)))
		if err != nil {
			return err
		}
		if listed {
			made = append(made, RepoMade{Key: key, How: RepoByImport})
		}
	}
	if err := ListRepos(data, true, made...); err != nil {
		return err
	}
	if err := os.Remove(reposListPath(data) + ".lock"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// editReposList: the list of data read, changed by edit and written
// whole under its lock; nothing written where it can't be read, a key
// edit puts is no store's, or edit refuses or changed nothing (false).
func editReposList(data string, edit func(map[string]RepoMade) (bool, error)) error {
	unlock, err := LockFile(reposListPath(data) + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	list, err := readReposList(data)
	if err != nil {
		return err
	}
	if changed, err := edit(list); err != nil || !changed {
		return err
	}
	var b strings.Builder
	b.WriteString(reposHeader)
	for _, key := range slices.Sorted(maps.Keys(list)) {
		m := list[key]
		if !repoKeyOK(m.Key) || m.Key != key || strings.ContainsAny(m.How+m.Sha, "\t\n") {
			return fmt.Errorf("%q can't be put on %s/%s: no store's key, or a tab or a line break in it", m.Key, people.StateDirName, ReposListName)
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\n", m.Key, m.How, m.Sha)
	}
	return atomicfile.WriteDurable(reposListPath(data), b.String(), 0o600)
}

// foreignRepoErr: why the store key's folder dir, holding a repository
// that isn't on the list of a wiki with its format file, is no key and
// is never written to. For main/ adopt takes no repository in as main
// and --init skips a wiki with the file, so it says what leads
// somewhere there: the list back from a backup where the history is the
// wiki's own, or main/ moved out (adopted as another space if wanted)
// and the wiki's main/ taken back. Without the file, formatMissing
// gives --init's words (initForeignMain).
func foreignRepoErr(key, dir string) error {
	if key == string(mainStore) {
		return fmt.Errorf("%s holds a repository that isn't on %s/%s, the list of the repositories Zonewiki made, so "+
			"the main space isn't opened and nothing runs there: if it is this wiki's main space, take %s/%s back from "+
			"a backup; otherwise move %s out of the folder (zonewiki space adopt takes it in as another space) and take "+
			"the wiki's main/ back from a backup or where it was moved", dir, people.StateDirName, ReposListName,
			people.StateDirName, ReposListName, dir)
	}
	return fmt.Errorf("%s holds a repository Zonewiki didn't make (not in %s/%s), so the store %q isn't opened and nothing "+
		"runs there: take its history in with zonewiki space adopt %s, or move the folder away", dir, people.StateDirName,
		ReposListName, key, key)
}

// reposStamp: what a look at the list sees of its file (none: not
// there or not to be looked at), so a scan that read it tells a change
// (reposChanged).
type reposStamp struct {
	info fs.FileInfo
}

// reposStampOf: the list's file of data as a look sees it now.
func reposStampOf(data string) reposStamp {
	fi, err := os.Stat(reposListPath(data))
	if err != nil {
		return reposStamp{}
	}
	return reposStamp{info: fi}
}

// same: a and b saw the same file: both none, or the same file of the
// same time, size and mode (a write renames a new file in).
func (a reposStamp) same(b reposStamp) bool {
	if a.info == nil || b.info == nil {
		return a.info == nil && b.info == nil
	}
	return os.SameFile(a.info, b.info) && a.info.ModTime().Equal(b.info.ModTime()) && a.info.Size() == b.info.Size() &&
		a.info.Mode() == b.info.Mode()
}

// rescanIfReposChanged: the stores read again (rescanStores) where the
// list changed since the last scan read it (an adopt from the host, a
// hand edit): a repository newly on it opens without a restart (F7).
func (st *Store) rescanIfReposChanged() {
	st.scanMu.Lock()
	seen, scanned := st.reposSeen, st.reposScanned
	st.scanMu.Unlock()
	if scanned && !seen.same(reposStampOf(st.dataDir())) {
		st.rescanStores()
	}
}
