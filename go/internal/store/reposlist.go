// The list of the repositories Zonewiki made (.zone/repos, design-8 S2):
// one line a store's key, how its repository came (by the start, a first
// write, an adopt, an import, or Zonewiki 0.9's change to format 4) and
// its first commit. A
// store is a key only where its folder's repository is on the list
// (storeOnDisk): a .git put at a space's place by anyone else is never
// handed to git. Written whole (temp file, rename, synced) by one
// function (editReposList) under its own lock (.zone/repos.lock), taken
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
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// ReposListName: the list's file in .zone; its lock is the name with
// .lock.
// Open to the doors for who reads the list or adds to it (ListRepos).
//
//zone:door
const ReposListName = "repos"

// How a repository on the list came (RepoMade.How).
const (
	// RepoByFormat: Zonewiki 0.9's change to format 4 put it in place; read,
	// written no more. Open to the doors as a word of the list.
	//
	//zone:door
	RepoByFormat = "format"
	repoByStart  = "start" // a new wiki's start made main's
	repoByWrite  = "write" // the server made it with its space (0.9.0: on its first write)
	// RepoByAdopt: zonewiki space adopt took a folder's history in. Open to
	// the doors as a word of the list.
	//
	//zone:door
	RepoByAdopt = "adopt"
	// RepoByImport: the import brought it from the archive. Open to the doors
	// as a word of the list.
	//
	//zone:door
	RepoByImport = "import"
)

// RepoMade: one line of the list: the store's key, how its repository
// came (RepoBy…) and its first commit ("" where git kept no history).
// Open to the doors for who reads the list or adds to it (ListRepos).
//
//zone:door
type RepoMade struct {
	Key, How, Sha string
}

// line: m as the list holds it.
func (m RepoMade) line() string { return m.Key + "\t" + m.How + "\t" + m.Sha + "\n" }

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
	return parseReposList(b)
}

// parseReposList: the list b holds, by key; an error where a line isn't
// one of the list's.
func parseReposList(b []byte) (map[string]RepoMade, error) {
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
//
//zone:door main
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
			if key, ok := place.PrivateSpaceFolder(user, name); ok && list[key] == (RepoMade{}) {
				list[key] = RepoMade{Key: key}
			}
		}
	}
	return slices.SortedFunc(maps.Values(list), func(a, b RepoMade) int { return strings.Compare(a.Key, b.Key) }), nil
}

// dropUnlisted: the lines taken off list, as read, whose space has no
// folder by s (storeAwaited).
func dropUnlisted(s *Settings, list map[string]RepoMade) error {
	for key := range list {
		if awaited, err := storeAwaited(s, storage.StoreKey(key)); err != nil {
			return err
		} else if !awaited {
			delete(list, key)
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

// keyDir: the store key's folder in the wiki's folder data.
func keyDir(data string, key storage.StoreKey) string {
	return filepath.Join(data, filepath.FromSlash(place.StoreFolder(string(key))))
}

// repoHowOK: how is one of the list's (RepoBy…).
func repoHowOK(how string) bool {
	return slices.Contains([]string{RepoByFormat, repoByStart, repoByWrite, RepoByAdopt, RepoByImport}, how)
}

// repoKeyOK: key names a store in a store per space.
func repoKeyOK(key string) bool { return key == place.MainSpaceName || place.IsStoreKey(key) }

// ListRepos: made put on the list of the wiki's folder data, each in
// place of a line of its key; where whole, the list is made alone (the
// format's switch: no line of a list from before stays). Read and
// written whole (WriteDurable) under the list's lock
// (.zone/repos.lock), which the caller takes inside the settings lock it
// holds (LockSettings, ShareSettings), never the other way round.
// Open to the doors as the list's one writer, for who holds the settings
// lock.
//
//zone:door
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

// listNewRepo: m put on the list of the wiki's folder data, refused where
// its key is there already (asked under the list's lock: of two writers
// one wins); tried once the list's write began, which may have put the
// line there though err isn't nil. The settings lock held, as ListRepos.
func listNewRepo(data string, m RepoMade) (tried bool, err error) {
	err = editReposList(data, func(list map[string]RepoMade) (bool, error) {
		if _, there := list[m.Key]; there {
			return false, fmt.Errorf("the store %q can't be made: it is on %s/%s already", m.Key, people.StateDirName, ReposListName)
		}
		list[m.Key], tried = m, true
		return true, nil
	})
	return tried, err
}

// unlistRepo: m taken off the list of the wiki's folder data, where its
// key's line is m's own, the first commit included: never another's.
func unlistRepo(data string, m RepoMade) error {
	return editReposList(data, func(list map[string]RepoMade) (bool, error) {
		if list[m.Key] != m {
			return false, nil
		}
		delete(list, m.Key)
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
//
//zone:door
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
		b.WriteString(m.line())
	}
	return writeReposList(reposListPath(data), b.String(), 0o600)
}

// writeReposList writes the list; a test's fails once the line is there.
var writeReposList = atomicfile.WriteDurable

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
			"a backup; otherwise move %s out of the folder (zonewiki space adopt THAT-FOLDER dev takes it in as another space) and take "+
			"the wiki's main/ back from a backup or where it was moved", dir, people.StateDirName, ReposListName,
			people.StateDirName, ReposListName, dir)
	}
	return fmt.Errorf("%s holds a repository Zonewiki didn't make (not in %s/%s), so the store %q isn't opened and nothing "+
		"runs there: move it out of the wiki's folder; zonewiki space adopt THAT-FOLDER %s then takes its history in", dir, people.StateDirName,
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
