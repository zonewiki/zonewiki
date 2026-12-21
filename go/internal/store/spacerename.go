// The store's steps of a space's move to another store key (Share…,
// Make private; its intent: spaceintent.go), each judged from disk so
// that a stop between any two is finished forward by running them
// again: the folder renamed with its .git (3a), its line on the list of
// the repositories carried to the new key (3b, renameRepo), its
// last-change table renamed (3d); then the repository's entry in the
// table handed over (3e, HandOverRepo) and the settings swapped and the
// stores read again (SwapSpacesNow). The space's files (3c) are
// access's. Where the disk is in no state a step knows (both folders
// there, or neither; both keys listed), it refuses and the intent is
// kept, never guessed.
//
// Locks, in the move's order (page → ReloadMu → task → settings flock,
// exclusive → CommitMu → pack claim → tables): the old repository's
// pack is waited for with the page lock alone (ClaimSpacePack), then
// claimed under CommitMu; RenameSpaceStore and HandOverRepo run with all
// of them held; repos.lock (editReposList) and the table's own lock are
// leaves.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// The stops of a space's move, after each step done (a test's, Steps).
const (
	stepSpaceFolder Step = "space-folder" // 3a: the folder at the new key
	stepSpaceList   Step = "space-list"   // 3b: the list carried
)

// renameRepo: on the list of the repositories of the wiki at data
// (.zone/repos), old's line replaced by new's with old's how and first
// commit in one write (editReposList), judged from the list so it can
// be done again: old listed and new not, replaced; new listed and old
// not, done (nothing written); both, refused (new taken); neither,
// nothing to carry where new's folder holds no .git (old had no
// repository), refused where it holds one or can't be looked at (a
// repository no line names). A list that can't be read refuses.
func renameRepo(data string, old, new storage.StoreKey) error {
	return editReposList(data, func(list map[string]RepoMade) (bool, error) {
		was, oldOn := list[string(old)]
		_, newOn := list[string(new)]
		switch {
		case oldOn && newOn:
			return false, fmt.Errorf("%q and %q are both on the list of the repositories made: %q is taken, nothing carried", old, new, new)
		case newOn:
			return false, nil
		case oldOn:
			delete(list, string(old))
			list[string(new)] = RepoMade{Key: string(new), How: was.How, Sha: was.Sha}
			return true, nil
		}
		dir := keyDir(data, new)
		if git, err := history.HasGitDir(dir); git || err != nil {
			return false, fmt.Errorf("neither %q nor %q is on the list of the repositories made, and %s holds a repository or can't be "+
				"looked at (%v): whose repository it is can't be told, nothing carried", old, new, dir, err)
		}
		return false, nil
	})
}

// keyDir: the store key's folder in the wiki's folder data.
func keyDir(data string, key storage.StoreKey) string {
	return filepath.Join(data, filepath.FromSlash(place.StoreFolder(string(key))))
}

// RenameSpaceStore: the steps 3a, 3b and 3d of the open space's intent
// id, which must be at its start (nothing of the rename known done):
// its old key's folder renamed with its .git to the new key's
// (renameSpaceFolder), the list carried (renameRepo), the last-change
// table renamed (renameLastChange); each judged from disk, so a run
// stopped after any of them is finished by running it again. The caller
// holds the move's locks and the old repository's pack claimed
// (ClaimSpacePack): no commit, pack or join has the old path meanwhile.
func (st *Store) RenameSpaceStore(id string) error {
	in, err := st.readSpaceIntentID(id)
	if err != nil {
		return err
	}
	if in.space.Stage != SpaceStageStart {
		return fmt.Errorf("the space's intent %s is at the stage %q: its rename is done", id, in.space.Stage)
	}
	old, new := in.space.Rename[0], in.space.Rename[1]
	if err := st.renameSpaceFolder(old, new); err != nil {
		return err
	}
	if err := st.landStep(stepSpaceFolder, Landing{}); err != nil {
		return err
	}
	if err := renameRepo(st.Cfg.Data, old, new); err != nil {
		return err
	}
	if err := st.landStep(stepSpaceList, Landing{}); err != nil {
		return err
	}
	return st.renameLastChange(old, new)
}

// renameSpaceFolder: 3a, old's folder renamed to new's (renameNew:
// never over an entry), new's parent made first, both parents synced
// (Config.Sync); done where old's is gone and new's is a folder.
// Refused where both are there or neither, where one is no folder, or
// where one can't be looked at: never read as not there.
func (st *Store) renameSpaceFolder(old, new storage.StoreKey) error {
	from, to := keyDir(st.Cfg.Data, old), keyDir(st.Cfg.Data, new)
	fromThere, err := folderThere(from)
	if err != nil {
		return err
	}
	toThere, err := folderThere(to)
	switch {
	case err != nil:
		return err
	case fromThere && toThere:
		return fmt.Errorf("the space's folders %s and %s are both there: which is the space's can't be told, nothing renamed", from, to)
	case toThere:
		return nil
	case !fromThere:
		return fmt.Errorf("the space's folder is neither at %s nor at %s: nothing renamed", from, to)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
		return err
	}
	if err := renameNew(from, to); err != nil {
		return err
	}
	if !st.Cfg.Sync {
		return nil
	}
	return atomicfile.SyncDirs(st.Cfg.Data, filepath.Dir(from), to)
}

// folderThere: whether a folder is at dir; an error where something
// else is there (a file, a link) or it can't be looked at.
func folderThere(dir string) (bool, error) {
	fi, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%s can't be looked at (%w): nothing renamed", dir, err)
	case !fi.IsDir():
		return false, fmt.Errorf("%s is no folder: nothing renamed", dir)
	}
	return true, nil
}

// renameLastChange: 3d, the last-change table of old
// (.zone/last-change/<key>.json) renamed to new's, its folder made
// first, synced; nothing to do where old has none (none written, or
// renamed already). Refused where new has one too (renameNew), or old's
// can't be looked at.
func (st *Store) renameLastChange(old, new storage.StoreKey) error {
	path := func(key storage.StoreKey) string {
		return filepath.Join(st.StatePath(history.LastChangeDir), filepath.FromSlash(string(key))+".json")
	}
	from, to := path(old), path(new)
	if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("the last-change table %s can't be looked at: %w", from, err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := renameNew(from, to); err != nil {
		return fmt.Errorf("the last-change table %s can't be renamed to %s (%w): kept", from, to, err)
	}
	if !st.Cfg.Sync {
		return nil
	}
	return atomicfile.SyncDirs(st.Cfg.Data, filepath.Dir(from), filepath.Dir(to))
}

// HandOverRepo: 3e's part in the table of repositories: old's entry
// (repos.by) taken out, so neither PackingNow nor a store made at old
// later finds it (a fresh one is made then); new's made fresh in place
// of any left from an earlier store at that key, with old's notes of
// who wrote what isn't committed (the rels inside the folder stay):
// none is dropped, also where a file was saved after the move committed
// what was pending (KeepPendingPages, before its intent). Called after
// RenameSpaceStore, with the move's locks held, before SwapSpacesNow.
// Refused, the table as it was, where the entry left at new still packs
// (a store at new whose folder went while its pack ran): its prune or
// join would run in the moved repository beside the fresh entry's.
func (st *Store) HandOverRepo(old, new storage.StoreKey) error {
	st.repos.Lock()
	if stale := st.repos.by[new]; stale != nil && stale.packRunning() {
		st.repos.Unlock()
		return fmt.Errorf("a pack or a join of an earlier store at %q still runs: the space's repository isn't handed over to it, "+
			"its move is stopped before \"renamed\"", new)
	}
	was := st.repos.by[old]
	delete(st.repos.by, old)
	r := &repo{st: st, key: new, packing: &packing{}}
	if st.repos.by == nil {
		st.repos.by = map[storage.StoreKey]*repo{}
	}
	st.repos.by[new] = r
	st.repos.Unlock()
	if was != nil {
		was.drafts.HandOver(&r.drafts)
	}
	return nil
}

// spacePackWait: how long ClaimSpacePack waits for a pack or a join of
// the old repository to end: the longest they run.
const spacePackWait = history.PackTimeout + history.JoinTimeout

// ClaimSpacePack: the locks take takes (the move's, CommitMu last) held
// and the old repository's pack claimed, so no pack, prune or join runs
// in it while its folder is renamed: first, holding no lock of take's
// (a pack's prune takes CommitMu), waited until no pack or join runs in
// it, at most spacePackWait (refused then, nothing taken); then take,
// and the claim; where a pack began meanwhile, every lock let go and
// waited again. The returned release unmarks the claim and lets take's
// locks go (its release).
func (st *Store) ClaimSpacePack(old storage.StoreKey, take func() (release func(), err error)) (release func(), err error) {
	return st.claimSpacePack(old, spacePackWait, take)
}

// claimSpacePack: ClaimSpacePack waiting at most limit in all.
func (st *Store) claimSpacePack(old storage.StoreKey, limit time.Duration, take func() (func(), error)) (func(), error) {
	r := st.repoOf(old)
	until := time.Now().Add(limit)
	for {
		for r.packRunning() {
			if time.Now().After(until) {
				return nil, fmt.Errorf("a pack or a join still runs in the store %q after %s: its space isn't moved, nothing written", old, limit)
			}
			time.Sleep(20 * time.Millisecond)
		}
		let, err := take()
		if err != nil {
			return nil, err
		}
		if r.claimPack() {
			return func() {
				r.packing.Lock()
				r.packing.Running = false
				r.packing.Unlock()
				let()
			}, nil
		}
		let()
	}
}

// packRunning: a pack or a join runs in the repository now.
func (r *repo) packRunning() bool {
	r.packing.Lock()
	defer r.packing.Unlock()
	return r.packing.Running
}
