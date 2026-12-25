// What the users' watch files keep of a space, dropped when the space is
// deleted for good (the spaces' DropSpacePlaces).

package shared

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// DropSpaceWatches: every user's watches of the space key and of what is in
// it, what they saw of its pages, their mentions there (those marked read
// too), the lists of it they follow and the asks to join it taken out of
// their files, whoever the settings still have; the rest of each file as
// it is. A folder that can't be listed is an error, and so is each file
// that can't be read or written, which stays; the others are changed all
// the same. Each file under the watches' lock, as its other writers take
// it (ChangeWatches). They are written without a sync, so all are synced at
// the end, the unchanged too: a run before may have failed at that.
func (sh *Shared) DropSpaceWatches(key storage.StoreKey) error {
	entries, err := os.ReadDir(sh.WatchDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the users' watch files can't be listed: %w", err)
	}
	users, _ := sh.movingWatchers() // entries has them all
	for _, e := range entries {
		// A file the load didn't see too: it read the folder once.
		if user, ok := strings.CutSuffix(e.Name(), ".json"); ok && !e.IsDir() && sh.WatchPath(user) != "" {
			users = append(users, user)
		}
	}
	slices.Sort(users)
	var failed []string
	done := []string{sh.WatchDir()} // a file left empty is deleted
	for _, user := range slices.Compact(users) {
		if !sh.ChangeWatches(user, dropSpaceKeys(key)) {
			sh.forgetWatched(user)
			failed = append(failed, user)
			continue
		}
		done = append(done, sh.WatchPath(user))
	}
	if err = atomicfile.SyncFiles(sh.Cfg.Data, done...); err != nil {
		err = fmt.Errorf("the users' watch files can't be synced: %w", err)
	}
	if len(failed) > 0 {
		err = errors.Join(err, fmt.Errorf("the watch files of %s can't be read or written, and may name the space still", strings.Join(failed, ", ")))
	}
	return err
}

// DropWatchFile: user's watch file deleted, whatever it holds, one that
// can't be read too, and what is kept of it in memory with it: a removed
// user's, whose home is deleted for good. That nobody living has the name
// is the caller's to know. None there is none; a link in its place goes,
// never what it leads to. An error: it may be there still, after a crash
// of the host too.
func (sh *Shared) DropWatchFile(user string) error {
	path := sh.WatchPath(user)
	if path == "" {
		return fmt.Errorf("%q has no watch file: that is no user's name", user)
	}
	sh.WatchStore.Lock()
	defer sh.WatchStore.Unlock()
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the watch file of %s can't be deleted: %w", user, err)
	}
	delete(sh.WatchStore.By, user)
	delete(sh.WatchStore.unread, user)
	sh.WatchStore.follows = nil
	if err := atomicfile.SyncDirs(sh.Cfg.Data, path); err != nil {
		return fmt.Errorf("the users' watch files can't be synced: %w", err)
	}
	return nil
}

// dropSpaceKeys: the change of a user's watches that takes out what is of
// the space key; whether there was any.
func dropSpaceKeys(key storage.StoreKey) func(w *Watched) bool {
	below := string(key) + "/"
	gone := moveWatchKeys(func(name string) (string, bool) { return "", strings.HasPrefix(name, below) })
	lists := "" // a private space's lists have no followers (FollowListOp)
	if !strings.Contains(string(key), "/") {
		lists = ListFollowKey(taskmodel.SpaceOwner(string(key)), "")
	}
	return func(w *Watched) bool {
		had := len(w.Lists) + len(w.Asks)
		maps.DeleteFunc(w.Lists, func(list, _ string) bool { return lists != "" && strings.HasPrefix(list, lists) })
		maps.DeleteFunc(w.Asks, func(ask string, _ SpaceAsk) bool { return strings.HasPrefix(ask, below) })
		return gone(w) || len(w.Lists)+len(w.Asks) != had
	}
}

// forgetWatched: what is kept of user's file forgotten, to be read again
// when it is next asked for: a change of it that couldn't be written is in
// memory alone, and a second run would find nothing left to change.
func (sh *Shared) forgetWatched(user string) {
	sh.WatchStore.Lock()
	defer sh.WatchStore.Unlock()
	delete(sh.WatchStore.By, user)
	sh.WatchStore.unread[user] = time.Time{}
	sh.WatchStore.follows = nil
}
