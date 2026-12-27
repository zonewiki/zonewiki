// The store's steps of a space deleted for good: a space's intent of the
// direction "erase" (spaceintent.go), certain to go once it is written.
// EraseSpaceStore takes the space's folder with its .git out of its
// place, into the intent's own folder (.zone/sequences/<id>/space), then
// its line off the list of the repositories and its last-change table;
// DropSpaceRepo forgets its entry in the table of repositories; then,
// what other places keep of it gone (the stage "clean"), EraseSpaceBytes
// deletes that one subfolder and RemoveSpaceIntent the intent. Each is
// judged from disk and may run again. A folder at the space's key is only
// ever renamed, at the intent's start, and never deleted; where one is
// there beside or after the folder taken (put back from a backup),
// nothing more is done and the intent is kept (eraseKeyFree). Only a
// rename that fails with nothing else done takes the intent back
// (ErrEraseTakenBack).
//
// In a store that keeps the wiki whole (SQLite) EraseSpaceStore deletes
// the space's entries and its history instead, in one transaction
// (spaceeraserows.go), and EraseSpaceBytes does so once more and clears
// what they held out of the database's files.
//
// Locks, in their order (page → ReloadMu → task → settings flock,
// exclusive → CommitMu → pack claim → tables): the repository's pack is
// waited for with the page lock alone (ClaimSpacePack), then claimed under
// CommitMu; EraseSpaceStore and DropSpaceRepo run with all of them held;
// repos.lock (editReposList) and the table's own lock are leaves;
// EraseSpaceBytes and RemoveSpaceIntent run under the page lock alone.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/spacerepo"
	"zonewiki/internal/storage"
)

// The stops of a deletion for good, after each step done (a test's, Steps).
const (
	stepEraseFolder Step = "erase-folder" // the folder in the intent's
	stepEraseList   Step = "erase-list"   // its line off the list
	stepEraseBytes  Step = "erase-bytes"  // the folder deleted
)

// erasedSpaceDir: the space's folder in its intent's.
const erasedSpaceDir = "space"

// ErrEraseTakenBack: the space's folder couldn't be renamed and nothing
// else was done: its intent is removed, the space as it was.
const ErrEraseTakenBack storeError = "the space's folder can't be moved out of its place: nothing changed, its deletion is taken back"

// ErrEraseBackUnsynced: a deletion begun and taken back, of whose space
// nothing changed, but its intent's removal couldn't be synced, so a power
// cut may bring it back, or the intent just written couldn't be removed
// (WriteSpaceIntent): the next start may still delete the space.
const ErrEraseBackUnsynced storeError = "nothing of the space changed, but its deletion may not be taken back for good"

// ErrSpacePacking: a pack or a join ran in the space's repository as long
// as ClaimSpacePack waited: nothing was taken.
const ErrSpacePacking storeError = "a pack or a join of the space's repository still runs: its space isn't deleted, nothing written"

// SpaceErased: what a deletion for good notes beside the space's key: its
// owner (a private space's user, "" for a made one) and its lists' names.
// Archives, the folders an adopt of its key replaced, is always empty here
// and in 0.9.0, but part of the file: an intent without the field, or with
// one not known, isn't read. The deletion goes by the names on the disk
// (DropSpaceArchives).
type SpaceErased struct {
	Owner    string   `json:"owner"`
	Lists    []string `json:"lists"`
	Archives []string `json:"archives"`
	// Head: the newest version as the intent was written ("": none), set
	// then, in a store that keeps the wiki whole (eraseHead): no later one's
	// changes are the deletion's. Nil on git.
	Head *storage.Version `json:"head,omitempty"`
}

// checkErase: why f can't be a deletion's intent, nil where it can (its
// format, kind, id and user are checked: check).
func (f spaceIntentFile) checkErase() error {
	key, e := f.Key, f.Erase
	owner, _ := place.FolderOwner(string(key))
	user, _ := owner.User()
	switch {
	case !repoKeyOK(string(key)) || key == mainStore:
		return fmt.Errorf("a space's intent deleting %q, which is no space that can be", key)
	case e == nil:
		return errors.New("a space's intent deleting it without what it erases")
	case e.Owner != user:
		return fmt.Errorf("a space's intent deleting %q as the owner %q's", key, e.Owner)
	case slices.ContainsFunc(e.Lists, badListName):
		return fmt.Errorf("a space's intent deleting %q with a list's name that can't be kept (empty, or a comma or a control character in it)", key)
	case slices.ContainsFunc(e.Archives, func(name string) bool { return !archiveOf(key, name) }):
		return fmt.Errorf("a space's intent deleting %q with an archive that isn't one of its key: %q", key, e.Archives)
	case !slices.Contains(eraseStages, f.Stage):
		return fmt.Errorf("a space's intent deleting it at the stage %q, not known", f.Stage)
	}
	return nil
}

// badListName: name can't be one of the names kept in a line, commas
// between: U+2028 and U+2029 too, which some editors break a line at.
func badListName(name string) bool {
	return name == "" || !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return r == ',' || r == '\u2028' || r == '\u2029' || unicode.IsControl(r) })
}

// archiveOf: whether name is an archive's of an adopt of key, the folder in
// .zone/archive/adopted in which 0.9.0 kept the one it replaced: the key's
// slashes as dashes, a dash and digits. No adopt makes one any more, so this
// is the only place that knows the name.
func archiveOf(key storage.StoreKey, name string) bool {
	at, ok := strings.CutPrefix(name, strings.ReplaceAll(string(key), "/", "-")+"-")
	return ok && at != "" && strings.Trim(at, "0123456789") == ""
}

// spaceErasable: nil where the space at key can be deleted for good,
// asked before its intent is written: its folder there, on the list of
// the repositories Zonewiki made and holding all that goes with it
// (eraseFolderWhole), or, for a space never written in, neither a folder
// nor a line. Refused where that can't be told. On git; in a store that
// keeps the wiki whole nothing is.
func (st *Store) spaceErasable(key storage.StoreKey) error {
	there, err := st.spaceFolderThere(key)
	if err != nil {
		return err
	}
	_, listed, err := st.RepoFirstCommit(key)
	switch {
	case err != nil:
		return err
	case there && !listed: // asked whether git keeps a history or not
		return fmt.Errorf("the space's folder %s isn't on the list of the repositories made (%s/%s), so Zonewiki can't tell it is the space's: "+
			"not deleted, nothing written; take the list back from a backup where it is, else move the folder out of the wiki's",
			keyDir(st.Cfg.Data, key), people.StateDirName, ReposListName)
	case there:
		return st.eraseFolderWhole(key)
	case listed:
		return st.eraseFolderGone(key)
	}
	return st.eraseListWhole(key)
}

// eraseListWhole: listLost in the words of a deletion, whose space's folder
// may be away, where its pages would stay.
func (st *Store) eraseListWhole(key storage.StoreKey) error {
	if err := st.listLost(key); err != nil {
		return fmt.Errorf("%w; not deleted, nothing written", err)
	}
	return nil
}

// listLost: nil where the list of the repositories can be believed that the
// space at key, with no folder there, never had one; why not where the list
// can't be read or lacks main's line though main has its repository: it is
// lost, and the space's folder may be away.
func (st *Store) listLost(key storage.StoreKey) error {
	list, err := readReposList(st.Cfg.Data)
	if err != nil {
		return err
	}
	return listLacksMain(st.Cfg.Data, list, key)
}

// listLacksMain: listLost of the list read from the wiki's folder data.
func listLacksMain(data string, list map[string]RepoMade, key storage.StoreKey) error {
	if _, listed := list[string(mainStore)]; listed {
		return nil
	}
	git, err := history.HasGitDir(keyDir(data, mainStore))
	if err != nil || !git {
		return err
	}
	return fmt.Errorf("the list of the repositories made (%s/%s) lacks even the main space's, so whether %q ever had one can't be told: "+
		"take the list back from a backup", people.StateDirName, ReposListName, key)
}

// eraseFolderWhole: nil where the folder of key, listed, holds its
// repository itself (gitInside, repoGoesAlong), none of whose objects
// another space borrows (gitLent), and nothing mounted (mountBelow), nor
// above it (mountAbove): what is deleted with it is the space's alone, and
// all of it.
func (st *Store) eraseFolderWhole(key storage.StoreKey) error {
	dir := keyDir(st.Cfg.Data, key)
	if err := gitInside(st.Cfg.Data, dir); err != nil {
		return err
	}
	if err := st.repoGoesAlong(key, true); err != nil {
		return err
	}
	if err := st.gitLent(key); err != nil {
		return err
	}
	if err := mountBelow(dir); err != nil {
		return err
	}
	return mountAbove(st.Cfg.Data, filepath.Dir(dir), st.StatePath(sequencesFolder))
}

// mountAbove: nil where the folders at, below the wiki's folder data, and
// every one between lie on data's own mount, so that a space's folder can be
// renamed from one to the other; refused, naming it, where another is
// mounted at one, or that can't be told. One not there yet is passed over.
func mountAbove(data string, at ...string) error {
	for _, dir := range at {
		for ; dir != data && len(dir) > len(data); dir = filepath.Dir(dir) {
			if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
				continue
			}
			same, err := SameMount(dir, filepath.Dir(dir))
			if err != nil {
				return fmt.Errorf("whether another disk or folder is mounted at %s can't be told (%w): the space isn't deleted, nothing written", dir, err)
			}
			if !same {
				return fmt.Errorf("another disk or folder is mounted at %s, so the space's folder can't be renamed into Zonewiki's: "+
					"the space isn't deleted, nothing written; unmount it, or keep the whole wiki on one", dir)
			}
		}
	}
	return nil
}

// gitInside: nil where dir, a space's folder in the wiki's (data), holds
// its history itself, or none; refused, naming where it is, where it is
// kept elsewhere (history.GitElsewhere), or some of it is, as a clone is
// refused (spacerepo.OwnObjects): it would stay after its space is said to be
// deleted.
func gitInside(data, dir string) error {
	at, err := history.GitElsewhere(dir)
	if err != nil {
		return fmt.Errorf("where the history of the space's folder %s is can't be told (%w): the space isn't deleted, nothing written", dir, err)
	}
	if at != "" {
		return fmt.Errorf("the history of the space's folder %s is kept at %s, where it would stay: the space isn't deleted, nothing written; "+
			"move it back into the space's folder first", dir, at)
	}
	if err := spacerepo.OwnObjects(data, dir); err != nil && !errors.Is(err, ErrCloneNotThere) {
		return fmt.Errorf("the history of the space's folder %s isn't all its own, or that can't be told (%w): what is kept elsewhere would stay, "+
			"the space isn't deleted", dir, err)
	}
	return nil
}

// gitLent: nil where no other repository on the list has its history in
// key's folder or borrows objects there (history.BorrowsFrom); refused,
// naming it, where one does, as it would lose its history with them, or
// where that can't be told. One outside the wiki can't be known.
func (st *Store) gitLent(key storage.StoreKey) error {
	list, err := readReposList(st.Cfg.Data)
	if err != nil {
		return err
	}
	for other := range list {
		if other == string(key) {
			continue
		}
		switch lent, err := history.BorrowsFrom(keyDir(st.Cfg.Data, storage.StoreKey(other)), keyDir(st.Cfg.Data, key)); {
		case err != nil:
			return fmt.Errorf("whether the space %q borrows its history from %q can't be told (%w): %q isn't deleted", other, key, err, key)
		case lent:
			return fmt.Errorf("the space %q has its history, or part of it, in the folder of %q and would lose it: %q isn't deleted; "+
				"give it a whole repository of its own first (where only objects/info/alternates in its git folder leads there: "+
				"git repack -a -d in its folder, then remove that file)", other, key, key)
		}
	}
	return nil
}

// mountBelow: nil where dir and every folder below it is on its parent's mount;
// refused where one isn't, as what is mounted there would be emptied with
// dir, and where one can't be read, as that can't be told. A link isn't
// followed. SameMount says what is told: on Linux every mount, a bind
// mount of the same disk too; on macOS another device, as it has no bind
// mounts; elsewhere nothing, so no folder with one below it is deleted.
func mountBelow(dir string) error {
	return filepath.WalkDir(dir, func(at string, e fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("what is in %s can't be told (%w): not deleted", at, err)
		}
		if !e.IsDir() {
			return nil
		}
		same, err := SameMount(at, filepath.Dir(at))
		if err != nil {
			return fmt.Errorf("whether another disk or folder is mounted at %s can't be told (%w): not deleted", at, err)
		}
		if !same {
			return fmt.Errorf("another disk or folder is mounted at %s, whose files would be deleted too: not deleted; unmount it first", at)
		}
		return nil
	})
}

// eraseFolderGone: the refusal of a deletion whose space's folder is
// nowhere though the list of the repositories names it: moved away by
// hand, or on a disk not mounted, where its pages would stay.
func (st *Store) eraseFolderGone(key storage.StoreKey) error {
	return fmt.Errorf("the space %q is on the list of the repositories made (%s/%s) but its folder %s isn't there: not deleted; "+
		"put the folder back, or take the line off the list", key, people.StateDirName, ReposListName, keyDir(st.Cfg.Data, key))
}

// spaceFolderThere: whether the store key's folder is there (folderThere),
// each folder above it in the wiki's asked too: an error where one is a
// link or a file, as what lies past it isn't the wiki's.
func (st *Store) spaceFolderThere(key storage.StoreKey) (bool, error) {
	dir := st.Cfg.Data
	for name := range strings.SplitSeq(place.StoreFolder(string(key)), "/") {
		dir = filepath.Join(dir, name)
		if there, err := folderThere(dir); err != nil || !there {
			return false, err
		}
	}
	return true, nil
}

// EraseSpaceStore: the space of the open deletion id taken out of its
// place, whole or not at all: its folder with its .git into the intent's
// (eraseFolder), then its line off the list of the repositories and its
// last-change table removed. It finds nothing left to do the second time;
// a space never written in has only the last two. In a store that keeps
// the wiki whole its rows (eraseSpaceEntries), at any stage, as a power
// cut may have lost them the first time. ErrEraseTakenBack or
// ErrEraseBackUnsynced where the folder can't be renamed, the intent
// gone; any other error keeps the intent, the store's entry dropped
// (DropSpaceRepo) where the folder is taken all the same. The
// caller holds the deletion's locks and the repository's pack (ClaimSpacePack).
func (st *Store) EraseSpaceStore(id string) error {
	in, err := st.readSpaceIntentID(id)
	if err != nil {
		return err
	}
	if openStore != nil {
		return st.eraseSpaceEntries(in)
	}
	if err := st.eraseSpaceRepo(in); err != nil {
		_ = st.DropSpaceRepo(id) // where its folder is taken; refused by itself while it is at its key
		return err
	}
	return nil
}

// eraseSpaceRepo: EraseSpaceStore on git.
func (st *Store) eraseSpaceRepo(in *sequenceIntent) error {
	key := in.space.Key
	if err := st.eraseFolder(in); err != nil {
		return err
	}
	if err := st.landStep(stepEraseFolder, Landing{}); err != nil {
		return err
	}
	err := editReposList(st.Cfg.Data, func(list map[string]RepoMade) (bool, error) {
		_, on := list[string(key)]
		delete(list, string(key))
		return on, nil
	})
	if err != nil {
		return err
	}
	if err := st.landStep(stepEraseList, Landing{}); err != nil {
		return err
	}
	table := st.lastChangeTable(key)
	if err := os.Remove(table); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the last-change table %s can't be removed: %w", table, err)
	}
	return atomicfile.SyncDirs(st.Cfg.Data, filepath.Dir(table))
}

// eraseFolder: the space's folder renamed into the intent's (renameNew:
// never over an entry; judged by spaceErasable once more, as it was
// before the intent) and both parents synced, whatever Config.Sync
// says: the stage noted after it is durable, and a rename lost behind it
// would leave the space at its key, taken for another's. Done where it is
// there already (synced again) or nowhere and not on the list; refused
// where the list still names it (eraseFolderGone), or at the stage's start
// is lost itself (eraseListWhole), or eraseKeyFree does.
func (st *Store) eraseFolder(in *sequenceIntent) error {
	if err := st.eraseKeyFree(in); err != nil {
		return err
	}
	key := in.space.Key
	from, to := keyDir(st.Cfg.Data, key), filepath.Join(in.dir, erasedSpaceDir)
	fromThere, err := st.spaceFolderThere(key)
	if err != nil {
		return err
	}
	toThere, err := folderThere(to)
	switch {
	case err != nil:
		return err
	case fromThere:
		if err := st.spaceErasable(key); err != nil { // a folder put there by hand since the intent is no space's
			return err
		}
		if err := renameNew(from, to); err != nil {
			return st.takeEraseBack(in, err)
		}
	case !toThere:
		_, listed, err := st.RepoFirstCommit(key)
		switch {
		case err != nil:
			return err
		case listed:
			return st.eraseFolderGone(key)
		case in.space.Stage == SpaceStageStart:
			return st.eraseListWhole(key) // the list lost, its folder may be away: not finished
		}
		return nil
	}
	return atomicfile.SyncDirs(st.Cfg.Data, filepath.Dir(from), to)
}

// takeEraseBack: the deletion in, whose folder's rename failed with why,
// taken back where the folder is still at its key and not in the
// intent's: the intent removed, durably, so no start finds it again, and
// ErrEraseTakenBack (ErrEraseBackUnsynced where that can't be synced);
// else why, the intent kept.
func (st *Store) takeEraseBack(in *sequenceIntent, why error) error {
	from, err1 := st.spaceFolderThere(in.space.Key)
	to, err2 := folderThere(filepath.Join(in.dir, erasedSpaceDir))
	if err := errors.Join(err1, err2); err != nil || !from || to {
		return errors.Join(why, err)
	}
	left := in.remove()
	if _, err := os.Lstat(filepath.Join(in.dir, "intent.json")); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(why, left, err)
	}
	if err := atomicfile.SyncDirs(st.Cfg.Data, in.dir); err != nil {
		return fmt.Errorf("%w (%w; %w)", ErrEraseBackUnsynced, why, err)
	}
	return fmt.Errorf("%w (%w)", ErrEraseTakenBack, why)
}

// eraseKeyTaken: whether something is at the key of the deletion in that
// isn't the folder it takes: at its start one beside the folder taken
// already, later any. An error where that can't be told, or where it is a
// link or a file. Never so in a store that keeps the wiki whole.
func (st *Store) eraseKeyTaken(in *sequenceIntent) (bool, error) {
	if openStore != nil {
		return false, nil
	}
	there, err := st.spaceFolderThere(in.space.Key)
	if err != nil || !there || in.space.Stage != SpaceStageStart {
		return there, err
	}
	return folderThere(filepath.Join(in.dir, erasedSpaceDir))
}

// eraseKeyFree: the refusal, the intent kept, where eraseKeyTaken finds a
// folder at the key of the deletion in or can't tell.
func (st *Store) eraseKeyFree(in *sequenceIntent) error {
	taken, err := st.eraseKeyTaken(in)
	if err == nil && taken {
		err = fmt.Errorf("a folder is at %s again, though the space there is being deleted for good (%s): it isn't touched, the deletion waits; "+
			"move that folder out of the wiki's and start Zonewiki again", keyDir(st.Cfg.Data, in.space.Key), in.space.ID)
	}
	return err
}

// DropSpaceRepo: the space of the open deletion id, its folder taken
// (EraseSpaceStore), forgotten by the table of repositories: its entry
// with its drafts' writers and pack counters, and its key, so the pages'
// router closes it and a new space of the name starts on an entry and a
// mark of its own; a scan running meanwhile reads again (gen). Refused
// while a folder is still at its key. Called with EraseSpaceStore's locks
// held.
func (st *Store) DropSpaceRepo(id string) error {
	in, err := st.readSpaceIntentID(id)
	if err != nil {
		return err
	}
	key := in.space.Key
	if openStore == nil {
		if there, err := st.spaceFolderThere(key); err != nil {
			return err
		} else if there {
			return fmt.Errorf("a folder is still at %q: its repository is kept in the table", key)
		}
	}
	st.repos.Lock()
	defer st.repos.Unlock()
	delete(st.repos.by, key)
	delete(st.repos.unopenable, key)
	delete(st.repos.closed, key)
	st.putKeysLocked(slices.DeleteFunc(slices.Clone(st.repos.keys), func(k storage.StoreKey) bool { return k == key }))
	return nil
}

// EraseSpaceBytes: the folder of the space of the open deletion id,
// which must be at the stage SpaceStageClean, deleted from the intent's
// own folder, and nothing else: a link in it goes, what it leads to
// stays; refused while anything is mounted at it or below (mountBelow). Done
// where it is gone; an error where something of it can't be
// deleted, the rest for the next run, the intent kept. In a store that
// keeps the wiki whole clearSpaceRows. Only once it answers nil may the
// intent be removed.
func (st *Store) EraseSpaceBytes(id string) error {
	in, err := st.readSpaceIntentID(id)
	switch {
	case err != nil:
		return err
	case in.space.Stage != SpaceStageClean:
		return fmt.Errorf("the space's intent %s is at the stage %q: its folder is kept", id, in.space.Stage)
	case openStore != nil:
		return st.clearSpaceRows(in)
	}
	if err := st.eraseKeyFree(in); err != nil {
		return err
	}
	dir := filepath.Join(in.dir, erasedSpaceDir)
	there, err := folderThere(dir)
	if err == nil && there {
		err = mountBelow(dir) // mounted since it was asked before the rename
	}
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("the deleted space's folder isn't all removed: %w", err)
	}
	if err := atomicfile.SyncDirs(st.Cfg.Data, in.dir); err != nil {
		return err
	}
	return st.landStep(stepEraseBytes, Landing{})
}

// repoGoesAlong: nil where the repository in old's folder, whose key is on
// the list of the repositories or not (listed), can go with it
// (spaceErasable); else why not, nothing written.
func (st *Store) repoGoesAlong(old storage.StoreKey, listed bool) error {
	git, err := history.HasGitDir(keyDir(st.Cfg.Data, old))
	switch {
	case err == nil && git && !listed:
		return fmt.Errorf("the space's folder %s holds a repository that isn't on the list of the repositories made (%s/%s): the space isn't "+
			"deleted, nothing written; take the list back from a backup where the repository is this wiki's own, else move its repository away",
			old, people.StateDirName, ReposListName)
	case err == nil && !git && st.Cfg.Caps.History:
		err = errors.New("it has none")
	}
	if err != nil {
		return fmt.Errorf("the repository of the space's folder %s can't be told (%w): the space isn't deleted, nothing written; "+
			"start Zonewiki again, which takes up a folder put there by hand", old, err)
	}
	return nil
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

// SpacePackWait: the longest a pack and a join of a repository run: how
// long a start waits for them (ClaimSpacePack).
const SpacePackWait = history.PackTimeout + history.JoinTimeout

// ClaimSpacePack: the locks take takes (a deletion's, CommitMu last) held
// and the pack of the repository at key claimed, so no pack, prune or join
// runs in it while its folder is renamed: first, holding no lock of take's
// (a pack's prune takes CommitMu), waited until no pack or join runs in
// it, at most limit in all (ErrSpacePacking then, nothing taken); then take,
// and the claim; where a pack began meanwhile, every lock let go and
// waited again. The returned release unmarks the claim and lets take's
// locks go (its release).
func (st *Store) ClaimSpacePack(key storage.StoreKey, limit time.Duration, take func() (release func(), err error)) (release func(), err error) {
	r := st.repoOf(key)
	until := time.Now().Add(limit)
	for {
		for r.packRunning() {
			if time.Now().After(until) {
				return nil, fmt.Errorf("%w (%s, after %s)", ErrSpacePacking, key, limit)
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
