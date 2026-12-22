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
// Locks: EraseSpaceStore and DropSpaceRepo run with a move's locks held
// and the repository's pack claimed (spacerename.go); EraseSpaceBytes and
// RemoveSpaceIntent under the page lock alone.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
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

// errEraseWhole: the refusal of a deletion in a store that keeps the wiki
// whole, before anything is written.
var errEraseWhole = errors.New("a space can't be deleted for good in this store yet: nothing written")

// SpaceErased: what a deletion for good notes beside the space's key: its
// owner (a private space's user, "" for a made one), its half (the made
// space Make private ended it from; "" none), its lists' names, and the
// folders in .zone/archive/adopted an adopt of its key replaced, by name.
type SpaceErased struct {
	Owner    string           `json:"owner"`
	Half     storage.StoreKey `json:"half"`
	Lists    []string         `json:"lists"`
	Archives []string         `json:"archives"`
}

// checkErase: why f can't be a deletion's intent, nil where it can (its
// format, kind, id and user are checked: check).
func (f spaceIntentFile) checkErase() error {
	key, e := f.Rename[0], f.Erase
	owner, _ := place.SpaceStores.FolderOwner(string(key))
	user, _ := owner.User()
	switch {
	case !repoKeyOK(string(key)) || key == mainStore || f.Rename[1] != "":
		return fmt.Errorf("a space's intent deleting %q (and %q), which is no space that can be", key, f.Rename[1])
	case e == nil || len(f.File) != 0:
		return errors.New("a space's intent deleting it without what it erases, or with a space file")
	case e.Owner != user:
		return fmt.Errorf("a space's intent deleting %q as the owner %q's", key, e.Owner)
	case e.Half != "" && (!privateKey(key) || !repoKeyOK(string(e.Half)) || e.Half == mainStore || privateKey(e.Half)):
		return fmt.Errorf("a space's intent deleting %q with the half %q", key, e.Half)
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
// between.
func badListName(name string) bool {
	return name == "" || !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return r == ',' || unicode.IsControl(r) })
}

// archiveOf: whether name is an archive's of an adopt of key, as adopt
// names one (adopt.ArchivePath): the key's slashes as dashes, a dash and
// digits, so one name in the archives' folder.
func archiveOf(key storage.StoreKey, name string) bool {
	at, ok := strings.CutPrefix(name, strings.ReplaceAll(string(key), "/", "-")+"-")
	return ok && at != "" && strings.Trim(at, "0123456789") == ""
}

// spaceErasable: nil where the space at key can be deleted for good,
// asked before its intent is written: its folder there, with a repository
// the list of the repositories names (repoGoesAlong), or, for a space
// never written in, neither a folder nor a line. Refused where that can't
// be told, and in a store that keeps the wiki whole.
func (st *Store) spaceErasable(key storage.StoreKey) error {
	if openStore != nil {
		return errEraseWhole
	}
	there, err := st.spaceFolderThere(key)
	if err != nil {
		return err
	}
	_, listed, err := st.RepoFirstCommit(key)
	switch {
	case err != nil:
		return err
	case there:
		return st.repoGoesAlong(key, listed, "deleted")
	case listed:
		return st.eraseFolderGone(key)
	}
	return nil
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

// readErase: the space's intent id read whole, an error where it deletes
// no space.
func (st *Store) readErase(id string) (*sequenceIntent, error) {
	in, err := st.readSpaceIntentID(id)
	if err == nil && in.space.Direction != SpaceErase {
		return nil, fmt.Errorf("the space's intent %s is a move, not a deletion: nothing deleted", id)
	}
	return in, err
}

// EraseSpaceStore: the space of the open deletion id taken out of its
// place, whole or not at all: its folder with its .git into the intent's
// (eraseFolder), then its line off the list of the repositories and its
// last-change table removed. It finds nothing left to do the second time;
// a space never written in has only the last two. ErrEraseTakenBack where
// the folder can't be renamed; any other error keeps the intent. The
// caller holds a move's locks and the repository's pack (ClaimSpacePack).
func (st *Store) EraseSpaceStore(id string) error {
	in, err := st.readErase(id)
	if err != nil {
		return err
	}
	if openStore != nil {
		return st.eraseSpaceEntries(in)
	}
	return st.eraseSpaceRepo(in)
}

// eraseSpaceEntries: EraseSpaceStore in a store that keeps the wiki
// whole: not built yet, refused (spaceErasable lets no intent be written).
func (st *Store) eraseSpaceEntries(*sequenceIntent) error { return errEraseWhole }

// eraseSpaceRepo: EraseSpaceStore on git.
func (st *Store) eraseSpaceRepo(in *sequenceIntent) error {
	key := in.space.Rename[0]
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
// where the list still names it (eraseFolderGone), or eraseKeyFree does.
func (st *Store) eraseFolder(in *sequenceIntent) error {
	if err := st.eraseKeyFree(in); err != nil {
		return err
	}
	key := in.space.Rename[0]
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
		if _, listed, err := st.RepoFirstCommit(key); err != nil || !listed {
			return err
		}
		return st.eraseFolderGone(key)
	}
	return atomicfile.SyncDirs(st.Cfg.Data, filepath.Dir(from), to)
}

// takeEraseBack: the deletion in, whose folder's rename failed with why,
// taken back where the folder is still at its key and not in the
// intent's: the intent removed, durably, so no start finds it again, and
// ErrEraseTakenBack; else why, the intent kept.
func (st *Store) takeEraseBack(in *sequenceIntent, why error) error {
	from, err1 := st.spaceFolderThere(in.space.Rename[0])
	to, err2 := folderThere(filepath.Join(in.dir, erasedSpaceDir))
	if err := errors.Join(err1, err2); err != nil || !from || to {
		return errors.Join(why, err)
	}
	left := in.remove()
	if _, err := os.Lstat(filepath.Join(in.dir, "intent.json")); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(why, left, err)
	}
	if err := atomicfile.SyncDirs(st.Cfg.Data, in.dir); err != nil {
		return errors.Join(why, err)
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
	there, err := st.spaceFolderThere(in.space.Rename[0])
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
			"move that folder out of the wiki's and start Zonewiki again", keyDir(st.Cfg.Data, in.space.Rename[0]), in.space.ID)
	}
	return err
}

// DropSpaceRepo: the space of the open deletion id, its folder taken
// (EraseSpaceStore), forgotten by the table of repositories: its entry
// with its drafts' writers and pack counters, and its key, so the pages'
// router closes it and a new space of the name starts on an entry and a
// mark of its own; a scan running meanwhile reads again (gen). Refused
// while a folder is still at its key. Called with EraseSpaceStore's locks
// held, before SwapSpacesNow.
func (st *Store) DropSpaceRepo(id string) error {
	in, err := st.readErase(id)
	if err != nil {
		return err
	}
	key := in.space.Rename[0]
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
	st.putKeysLocked(slices.DeleteFunc(slices.Clone(st.repos.keys), func(k storage.StoreKey) bool { return k == key }))
	return nil
}

// EraseSpaceBytes: the folder of the space of the open deletion id,
// which must be at the stage SpaceStageClean, deleted from the intent's
// own folder, and nothing else: a link in it goes, what it leads to
// stays. Done where it is gone; an error where something of it can't be
// deleted, the rest for the next run, the intent kept.
func (st *Store) EraseSpaceBytes(id string) error {
	in, err := st.readErase(id)
	switch {
	case err != nil:
		return err
	case in.space.Stage != SpaceStageClean:
		return fmt.Errorf("the space's intent %s is at the stage %q: its folder is kept", id, in.space.Stage)
	case openStore != nil:
		return errEraseWhole
	}
	if err := st.eraseKeyFree(in); err != nil {
		return err
	}
	dir := filepath.Join(in.dir, erasedSpaceDir)
	if _, err := folderThere(dir); err != nil {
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
