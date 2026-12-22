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
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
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

// ErrEraseBackUnsynced: as ErrEraseTakenBack, but the intent's removal
// couldn't be synced: nothing changed and no intent is there now, but a
// power cut may bring it back, and the next start then deletes the space.
const ErrEraseBackUnsynced storeError = "the space's folder can't be moved out of its place: nothing changed, but its deletion may not be taken back for good"

// errEraseWhole: the refusal of a deletion in a store that keeps the wiki
// whole, before anything is written.
var errEraseWhole = errors.New("a space can't be deleted for good in this store yet: nothing written")

// SpaceErased: what a deletion for good notes beside the space's key: its
// owner (a private space's user, "" for a made one), its half (the made
// space Make private ended it from, which has its name; "" none), its lists' names, and the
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
	case e.Half != "" && (!privateKey(key) || string(e.Half) != path.Base(string(key)) || !repoKeyOK(string(e.Half)) || e.Half == mainStore):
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
// asked before its intent is written: its folder there, on the list of
// the repositories Zonewiki made and holding all that goes with it
// (eraseFolderWhole), or, for a space never written in, neither a folder
// nor a line. Refused where that can't be told, and in a store that keeps
// the wiki whole.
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
	case there && !listed: // asked whether git keeps a history or not
		return fmt.Errorf("the space's folder %s isn't on the list of the repositories made (%s/%s), so Zonewiki can't tell it is the space's: "+
			"not deleted, nothing written; take the list back from a backup where it is, else move the folder out of the wiki's",
			keyDir(st.Cfg.Data, key), people.StateDirName, ReposListName)
	case there:
		return st.eraseFolderWhole(key)
	case listed:
		return st.eraseFolderGone(key)
	}
	return nil
}

// eraseFolderWhole: nil where the folder of key, listed, holds its
// repository itself (gitInside, repoGoesAlong), none of whose objects
// another space borrows (gitLent), and nothing mounted (mountBelow): what
// is deleted with it is the space's alone, and all of it.
func (st *Store) eraseFolderWhole(key storage.StoreKey) error {
	dir := keyDir(st.Cfg.Data, key)
	if err := gitInside(st.Cfg.Data, dir); err != nil {
		return err
	}
	if err := st.repoGoesAlong(key, true, "deleted"); err != nil {
		return err
	}
	if err := st.gitLent(key); err != nil {
		return err
	}
	return mountBelow(dir)
}

// gitInside: nil where dir, a space's folder in the wiki's (data), holds
// its history itself, or none; refused, naming where it is, where it is
// kept elsewhere (history.GitElsewhere), or some of it is, as a clone is
// refused (cloneOwnObjects): it would stay after its space is said to be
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
	if err := cloneOwnObjects(data, filepath.Join(dir, ".git")); err != nil && !errors.Is(err, ErrCloneNotThere) {
		return fmt.Errorf("the history of the space's folder %s isn't all its own, or that can't be told (%w): what is kept elsewhere would stay, "+
			"the space isn't deleted", dir, err)
	}
	return nil
}

// gitLent: nil where no other repository on the list borrows key's
// objects; refused, naming it, where one's alternates lead into key's
// folder, as it would lose its history with them, or where that can't be
// told. One outside the wiki can't be known, nor one that borrows by way
// of it.
func (st *Store) gitLent(key storage.StoreKey) error {
	list, err := readReposList(st.Cfg.Data)
	if err != nil {
		return err
	}
	lender, err := filepath.EvalSymlinks(keyDir(st.Cfg.Data, key))
	if err != nil {
		return err
	}
	for other := range list {
		if other == string(key) {
			continue
		}
		switch lent, err := borrowsFrom(keyDir(st.Cfg.Data, storage.StoreKey(other)), lender); {
		case err != nil:
			return fmt.Errorf("whether the space %q borrows its history from %q can't be told (%w): %q isn't deleted", other, key, err, key)
		case lent:
			return fmt.Errorf("the space %q borrows its history from %q (.git/objects/info/alternates) and would lose it: %q isn't deleted; "+
				"give it its own objects first (git repack -a -d in its folder, then remove that file)", other, key, key)
		}
	}
	return nil
}

// borrowsFrom: whether the alternates of the repository in dir name a
// folder in lender (its real path); none there, or one that leads
// nowhere, borrows nothing. An error where that can't be told, as for a
// path in quotes, which only git reads.
func borrowsFrom(dir, lender string) (bool, error) {
	objects := filepath.Join(dir, ".git", "objects")
	b, err := os.ReadFile(filepath.Join(objects, "info", "alternates"))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	for at := range strings.Lines(string(b)) {
		at = strings.TrimSuffix(at, "\n")
		switch {
		case at == "" || at[0] == '#':
			continue
		case at[0] == '"':
			return false, fmt.Errorf("its alternates name %s", at)
		case !filepath.IsAbs(at):
			at = filepath.Join(objects, at)
		}
		real, err := filepath.EvalSymlinks(at)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return false, err
		}
		if rel, err := filepath.Rel(lender, real); err != nil || filepath.IsLocal(rel) {
			return err == nil, err
		}
	}
	return false, nil
}

// mountBelow: nil where every folder below dir is on its parent's mount;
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
		if at == dir || !e.IsDir() {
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
// a space never written in has only the last two. ErrEraseTakenBack or
// ErrEraseBackUnsynced where the folder can't be renamed, the intent
// gone; any other error keeps the intent. The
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
// ErrEraseTakenBack (ErrEraseBackUnsynced where that can't be synced);
// else why, the intent kept.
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
// stays; refused while anything is mounted below it (mountBelow). Done
// where it is gone; an error where something of it can't be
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
