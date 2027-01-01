// What a space leaves outside its own folder, dropped as it is deleted for
// good (Other places in A space deleted for good, docs/spec/spaces.md).

package spaces

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// DropSpacePlaces: what every other place keeps of the space key taken out,
// in all users' files, and with a removed user's home their own files
// (dropRemovedUsersFiles): the step between the stages SpaceStageGone and
// SpaceStageClean of its deletion. search is the search's own part
// (Search.DropSpace), which is above the spaces and so handed in.
//
// It judges by the key alone: the space's file, folder and store are gone
// by then, and its owner may be no user any more. It may run again, and
// finds nothing the second time. A place that fails stops none of the
// others: every error comes back, joined, and with one the intent stays. A
// file that can't be read is such an error, never read as holding nothing,
// and never written over. No error and no line of the log names a page of
// the space.
//
// Locks: the caller holds the page lock (ph), under which a draft and a move
// of pages are written, and none of those after it
// (page, ReloadMu, task files, settings, CommitMu): the tasks there are
// asked for, and a look at the wiki may read the settings again. Taken
// here, one after the other and none within another but the last changes'
// two (ForgetSpaceKept) and those of a removed user's files, within the
// settings file's: the watches', the looks', the pages' caches', the moves',
// the search's (its indexes', the semantic sync's, the
// query log's) and the grants' with its file lock.
func (sps *Spaces) DropSpacePlaces(ph shared.PagesHeld, key storage.StoreKey, search func(key storage.StoreKey) error) error {
	if err := sps.CheckHeld(ph, "DropSpacePlaces"); err != nil {
		return err
	}
	if key == place.MainSpaceName || !place.IsStoreKey(string(key)) {
		return fmt.Errorf("what other places keep of %q isn't dropped: that is no space that can be deleted", key)
	}
	sps.ForgetSpaceKept(key)
	return errors.Join(
		sps.dropRemovedUsersFiles(ph, key), // first: one of theirs that can't be read holds up nothing below
		sps.DropSpaceWatches(key),
		sps.DropSpaceDrafts(ph, key),
		sps.DropSpaceProposals(ph, key),
		sps.DropArchiveDocs(key),
		search(key),
		sps.DropSpaceMoves(key),
		sps.dropTasksMark(),
		sps.dropSpaceGrants(key),
	)
}

// dropTasksMark: .zone/tasks-checked, which Zonewiki 0.10.0 wrote with a
// line for each space and nothing reads, deleted whole. The folder is synced
// even where it wasn't there: a run before may have failed at that.
func (sps *Spaces) dropTasksMark() error {
	path := sps.StatePath("tasks-checked")
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the mark of the task files can't be deleted: %w", err)
	}
	return atomicfile.SyncDirs(sps.Cfg.Data, filepath.Dir(path))
}

// dropSpaceGrants: a made space's name taken out of what the assistants'
// connections are limited to, as its Close did: one of that space alone
// reaches none then, never every one. No limit names a private space.
func (sps *Spaces) dropSpaceGrants(key storage.StoreKey) error {
	if strings.Contains(string(key), "/") {
		return nil
	}
	if err := sps.RegroupGrants([]string{string(key)}, ""); err != nil {
		return fmt.Errorf("the assistants' connections (grants) can't be read or written: %w", err)
	}
	return nil
}

// dropRemovedUsersFiles: where key is a user's home, what Zonewiki keeps of
// them by their name alone deleted with it: the drafts they left, what they
// watch with their mentions and mails, the tasks they have seen. The next
// user of the name would have it all.
//
// Only a removed user's home is deleted, but from its intent on they may be
// added again, by a command of the host's or the settings file edited too.
// So it is asked here once more, under the settings file's lock, held until
// the files are gone: nobody is added between the two. A user of the name,
// in effect or in the file, keeps everything (said in the log). Where that
// can't be told nothing goes, and the error keeps the intent.
func (sps *Spaces) dropRemovedUsersFiles(ph shared.PagesHeld, key storage.StoreKey) error {
	user, ok := homeUser(key)
	if !ok {
		return nil
	}
	h, err := sps.LockSettings()
	if err != nil {
		return fmt.Errorf("whether %s is a user again can't be told: %w", user, err)
	}
	defer h.Unlock()
	switch there, err := sps.userThere(user); {
	case err != nil:
		return fmt.Errorf("whether %s is a user again can't be told, so their drafts, proposals, watches and tasks seen stay: %w", user, err)
	case there:
		oplog.Logf("the home of %s is deleted for good, but %s is a user again: the drafts, proposals, watches and tasks seen under the name stay, and are theirs", user, user)
		return nil
	}
	_, proposals := sps.DropUserProposals(ph, user)
	return errors.Join(sps.DropUserDrafts(ph, user), proposals, sps.DropWatchFile(user), sps.DropSeenFile(user))
}

// homeUser: whose home the space key is; false for any other space.
func homeUser(key storage.StoreKey) (user string, ok bool) {
	private, ok := strings.CutPrefix(string(key), place.UserMark+"/")
	if !ok {
		return "", false
	}
	user, _, _ = strings.Cut(private, "/")
	home, ok := place.PrivateSpaceFolder(user, "")
	return user, ok && home == string(key)
}

// userThere: there is a user of the name, by the settings in effect or by
// the settings file as it is now (settingsInFile), whose lock the caller
// holds.
func (sps *Spaces) userThere(user string) (bool, error) {
	if sps.Settings().Users[user] != nil {
		return true, nil
	}
	s, err := sps.settingsInFile()
	if err != nil {
		return false, err
	}
	return s.Users[user] != nil, nil
}

// settingsInFile: the settings the settings file makes as it is now,
// whatever is in effect, for who holds its lock, shared or alone. A file
// that isn't there or names no user (emptied, a write of it cut off) is an
// error, as one that can't be read is, not a wiki without users: whose
// names it had isn't known, and a running wiki doesn't take such a file
// either (loginTakenAway).
func (sps *Spaces) settingsInFile() (*people.Settings, error) {
	s, err := store.SettingsIn(sps.Cfg.Data)
	if err != nil {
		return nil, err
	}
	if len(s.Users) == 0 {
		return nil, errors.New("the settings file isn't there or names no user")
	}
	return s, nil
}
