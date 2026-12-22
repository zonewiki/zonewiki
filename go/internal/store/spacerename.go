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
// kept, never guessed. In a store that keeps the wiki whole (SQLite)
// 3a is one landing that moves every entry under the old key to the new
// one (moveSpaceEntries), its version the boundary by which a space's past
// is told from another's (spacepast.go); 3b and 3d are none's there, 3e
// finds nothing to carry, and the versions made before stay at the old
// names.
//
// Locks, in the move's order (page → ReloadMu → task → settings flock,
// exclusive → CommitMu → pack claim → tables): the old repository's
// pack is waited for with the page lock alone (ClaimSpacePack), then
// claimed under CommitMu; RenameSpaceStore and HandOverRepo run with all
// of them held; repos.lock (editReposList) and the table's own lock are
// leaves.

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
	"syscall"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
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

// SpaceRepoMoves: nil where the space's folder at old, which is there, has
// a repository its move to new can carry; asked before the move's intent,
// as each of these would stop the move after the folder is renamed, at
// every start again: the list of the repositories can't be read; new is
// on it (a line outlives a folder moved away by hand); a last-change table
// is left at new beside old's (renameLastChange); git keeps a history and
// old's folder holds no .git (put there by hand); it holds one the list
// doesn't name (renameRepo); or it can't be looked at. Nothing is written
// then, and the error names all that has to go. A store that keeps the
// wiki whole has no repositories and no tables: the list alone is asked.
func (st *Store) SpaceRepoMoves(old, new storage.StoreKey) error {
	list, err := readReposList(st.Cfg.Data)
	if err != nil {
		return err
	}
	table := ""
	if openStore == nil {
		if table, err = st.lastChangeInTheWay(old, new); err != nil {
			return err
		}
	}
	if _, on := list[string(new)]; on {
		also := ""
		if table != "" {
			also = " and move " + table + " away"
		}
		return fmt.Errorf("%q is on the list of the repositories made (%s/%s) though nothing is at its folder: "+
			"the space at %q isn't moved there, nothing written; put the folder back, or take the line off the list%s",
			new, people.StateDirName, ReposListName, old, also)
	}
	if table != "" {
		return fmt.Errorf("the last-change table %s is left of an earlier space at %q: the space at %q isn't moved there, nothing written; "+
			"move that file away", table, new, old)
	}
	if openStore != nil {
		return nil
	}
	_, listed := list[string(old)]
	return st.repoGoesAlong(old, listed, "moved")
}

// repoGoesAlong: SpaceRepoMoves' check of the repository in old's folder,
// whose key is on the list of the repositories or not (listed); a
// deletion's too (spaceErasable). done: what isn't done to the space then.
func (st *Store) repoGoesAlong(old storage.StoreKey, listed bool, done string) error {
	git, err := history.HasGitDir(keyDir(st.Cfg.Data, old))
	switch {
	case err == nil && git && !listed:
		return fmt.Errorf("the space's folder %s holds a repository that isn't on the list of the repositories made (%s/%s): the space isn't "+
			"%s, nothing written; take the list back from a backup where the repository is this wiki's own, else move its repository away",
			old, people.StateDirName, ReposListName, done)
	case err == nil && !git && st.Cfg.Caps.History:
		err = errors.New("it has none")
	}
	if err != nil {
		return fmt.Errorf("the repository of the space's folder %s can't be told (%w): the space isn't %s, nothing written; "+
			"start Zonewiki again, which takes up a folder put there by hand", old, err, done)
	}
	return nil
}

// keyDir: the store key's folder in the wiki's folder data.
func keyDir(data string, key storage.StoreKey) string {
	return filepath.Join(data, filepath.FromSlash(place.StoreFolder(string(key))))
}

// RenameSpaceStore: the steps 3a, 3b and 3d of the open space's intent
// id, which must be at its start (nothing of the rename known done):
// its old key's folder renamed with its .git to the new key's
// (renameSpaceFolder; SQLite: moveSpaceEntries), the list carried (renameRepo), the last-change
// table renamed (renameLastChange); each judged from disk, so a run
// stopped after any of them is finished by running it again. The caller
// holds the move's locks and the old repository's pack claimed
// (ClaimSpacePack): no commit, pack or join has the old path meanwhile.
func (st *Store) RenameSpaceStore(id string) error {
	in, err := st.readSpaceIntentID(id)
	if err != nil {
		return err
	}
	if in.space.Direction == SpaceErase {
		return fmt.Errorf("the space's intent %s deletes the space for good: nothing renamed", id)
	}
	if in.space.Stage != SpaceStageStart {
		return fmt.Errorf("the space's intent %s is at the stage %q: its rename is done", id, in.space.Stage)
	}
	old, new := in.space.Rename[0], in.space.Rename[1]
	if openStore != nil {
		err = st.moveSpaceEntries(id, in.space.User, old, new)
	} else {
		err = st.renameSpaceFolder(old, new)
	}
	if err != nil {
		return err
	}
	if err := st.landStep(stepSpaceFolder, Landing{}); err != nil {
		return err
	}
	if openStore != nil {
		return nil // no repository and no table to carry; what lies on the disk at new is no store's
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

// SpaceLandedAgain: 3a of the open space's intent id at the stage
// "files" looked at once more, in a store that keeps the wiki whole:
// without Config.Sync a power cut can lose the landing and keep the
// stage, which is written durably; the entries still at the old key are
// moved then (moveSpaceEntries judges). On git nothing is asked. The
// caller holds the move's locks.
func (st *Store) SpaceLandedAgain(id string) error {
	if openStore == nil {
		return nil
	}
	in, err := st.readSpaceIntentID(id)
	if err != nil {
		return err
	}
	if in.space.Direction == SpaceErase {
		return fmt.Errorf("the space's intent %s deletes the space for good: nothing moved", id)
	}
	return st.moveSpaceEntries(id, in.space.User, in.space.Rename[0], in.space.Rename[1])
}

// SpaceHeld: whether the space of the store key key holds anything where
// the wiki keeps it: its folder on disk (folderThere), or, in a store
// that keeps the wiki whole, an entry under it. An error where that can't
// be told, wrapping syscall.ENOTDIR where something other than a folder
// is there: never read as nothing there.
func (st *Store) SpaceHeld(key storage.StoreKey) (bool, error) {
	if openStore == nil {
		return folderThere(keyDir(st.Cfg.Data, key))
	}
	es, err := st.spaceEntries(key)
	return len(es) > 0, err
}

// SpaceMoveNeedsIntent: whether the move of the space of the store key
// key is made under an intent: on git where it has a folder to rename
// (SpaceHeld); in a store that keeps the wiki whole always, as the move
// of a space that holds nothing lands its boundary too.
func (st *Store) SpaceMoveNeedsIntent(key storage.StoreKey) (bool, error) {
	if openStore != nil {
		return true, nil
	}
	return st.SpaceHeld(key)
}

// spaceEntries: every entry under the store key key in the store that
// keeps the wiki whole; an error where it isn't open or can't list them
// all, never fewer.
func (st *Store) spaceEntries(key storage.StoreKey) ([]storage.Entry, error) {
	s, ok := st.pagesOpened()
	if !ok {
		return nil, fmt.Errorf("the pages' store isn't open, so what %s holds can't be told: nothing moved", key)
	}
	var es []storage.Entry
	err := s.Files().Entries(context.Background(), storage.Under(string(key)), func(e storage.Entry) bool {
		es = append(es, e)
		return true
	})
	if err != nil {
		return nil, fmt.Errorf("what %s holds couldn't all be listed (%w): nothing moved", key, err)
	}
	return es, nil
}

// moveSpaceEntries: 3a in a store that keeps the wiki whole: every entry
// under old moved to its name under new in one version of user's, each
// expected as it was listed, all or none, with its boundary; a space that
// holds nothing leaves the boundary alone. Whether it is done already is
// asked of the entries first: where old still holds some they are moved,
// whatever the boundaries say (a power cut may have lost the landing and
// left an older one the same way); where old holds none, it is done if
// the newest boundary naming old is this move. Refused where both hold
// something, where new holds something no boundary says came from old
// (with Config.Sync off a power cut can lose this move's landing and the
// one before it: the words name the way out, by the intent's id), or
// where a listing or the boundaries can't be read. The version names
// the writers of the drafts it takes in, and tells no one of what its
// pages mention (Quiet). A busy store is tried again as landWrites does.
// The caller holds CommitMu, so nothing lands between listing and move.
func (st *Store) moveSpaceEntries(id, user string, old, new storage.StoreKey) error {
	from, err := st.spaceEntries(old)
	if err != nil {
		return err
	}
	newHeld, err := st.SpaceHeld(new)
	switch {
	case err != nil:
		return err
	case len(from) > 0 && newHeld:
		return fmt.Errorf("both %s and %s hold something: which is the space's can't be told, nothing moved", old, new)
	case len(from) == 0:
		if done, err := st.spaceLanded(old, new); err != nil || done {
			return err
		}
		if newHeld {
			return fmt.Errorf("%s holds nothing and %s something, though no move from the one to the other is the last recorded of %s: "+
				"whose it is can't be told, nothing moved. Only if what %s holds is this space's (with ZONE_SYNC=off a power cut can lose this move and the one before it), "+
				"an admin can give the move up: stop Zonewiki, remove %s/%s/%s and start it again; where the space's pages then lie in no space, "+
				"make the private space of that name again, or put the spaces' files right in %s/%s/",
				old, new, old, new, people.StateDirName, sequencesFolder, id, people.StateDirName, people.SpaceFilesDir)
		}
	}
	l, err := st.spaceEntriesLanding(user, old, new, from)
	if err != nil {
		return err
	}
	s, ok := st.pagesOpened()
	if !ok {
		return fmt.Errorf("the pages' store isn't open: %s not moved", old)
	}
	_, err = landTried(func() (storage.Landed, error) { return diskless{s, st}.landHeld(context.Background(), l) })
	return err
}

// spaceEntriesLanding: the landing of moveSpaceEntries: from, old's
// entries, each moved to its name under new, and the boundary of the
// move (SpaceMove, which nothing else sets). The co-writers are read of
// the names the entries leave, where their drafts are noted
// (coWriterLines reads the names written).
func (st *Store) spaceEntriesLanding(user string, old, new storage.StoreKey, from []storage.Entry) (storage.Landing, error) {
	author, email := versionAuthor(user)
	message := commitwords.FolderMoved.Say(string(old), string(new))
	drafts, err := st.storeDrafts(storage.UnversionedAsk{In: storage.Under(string(old))}) // old's alone: another space's that can't be read is no matter
	if err != nil {
		return storage.Landing{}, fmt.Errorf("who wrote the drafts in %s can't be read, so they can't be named: nothing moved: %w", old, err)
	}
	l := storage.Landing{User: user, Email: email, Quiet: true, SpaceMove: &storage.SpaceMove{Old: old, New: new}}
	var names, lines []string
	for _, e := range from {
		inner, below := strings.CutPrefix(e.Rel, string(old)+"/")
		if !below {
			return storage.Landing{}, fmt.Errorf("%s is no entry in the space's folder %s: nothing moved", e.Rel, old)
		}
		l.Writes = append(l.Writes, storage.Write{Rel: string(new) + "/" + inner, From: e.Rel})
		l.Expect = append(l.Expect, storage.Expect{Rel: e.Rel, At: e.At})
		names, lines = coWritersAdded(message, e.Rel, author, drafts[e.Rel].Writers, names, lines)
	}
	l.Message = history.WithTrailers(message, lines)
	return l, nil
}

// folderThere: whether a folder is at dir; an error where something
// else is there (a file, a link: syscall.ENOTDIR) or it can't be looked
// at.
func folderThere(dir string) (bool, error) {
	fi, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%s can't be looked at (%w): nothing renamed", dir, err)
	case !fi.IsDir():
		return false, fmt.Errorf("%s is no folder: nothing renamed (%w)", dir, syscall.ENOTDIR)
	}
	return true, nil
}

// lastChangeTable: the path of the store key's last-change table.
func (st *Store) lastChangeTable(key storage.StoreKey) string {
	return filepath.Join(st.StatePath(history.LastChangeDir), filepath.FromSlash(string(key))+".json")
}

// lastChangeInTheWay: the path of a last-change table at new that
// renameLastChange would refuse old's for, "" where none is or old has
// none; an error where either can't be looked at.
func (st *Store) lastChangeInTheWay(old, new storage.StoreKey) (string, error) {
	for _, path := range []string{st.lastChangeTable(old), st.lastChangeTable(new)} {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			return "", nil
		} else if err != nil {
			return "", fmt.Errorf("the last-change table %s can't be looked at: %w", path, err)
		}
	}
	return st.lastChangeTable(new), nil
}

// renameLastChange: 3d, the last-change table of old
// (.zone/last-change/<key>.json) renamed to new's, its folder made
// first, synced; nothing to do where old has none (none written, or
// renamed already). Refused where new has one too (renameNew), or old's
// can't be looked at.
func (st *Store) renameLastChange(old, new storage.StoreKey) error {
	from, to := st.lastChangeTable(old), st.lastChangeTable(new)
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
// Each of the two that is in the table (old until the next scan, new
// where one came before) gets a new mark: the pages' router opens it
// anew, on its entry of now, and a walk over old is told that it went; a
// scan running meanwhile reads again (gen).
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
	keys := st.repos.keys
	if others := slices.DeleteFunc(slices.Clone(keys), func(k storage.StoreKey) bool { return k == old || k == new }); len(others) < len(keys) {
		st.putKeysLocked(others)
		st.putKeysLocked(keys) // old and new, where listed, enter anew
	}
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
