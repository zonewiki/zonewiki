// What a name left in Zonewiki's state folder (a user's watch file, seen
// marks and drafts left; a space's folder watched), asked by spaces before
// the name is given again (a sign-up, a new space): each answer keeps
// "nothing there" apart from "can't be told", so the asker takes the name
// as taken where it can't be told.
package content

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
)

// HasWatchFile: user has a watch file (WatchPath); false for a name that
// is no file's, an error where it can't be told.
func (cn *Content) HasWatchFile(user string) (bool, error) {
	return nameHistoryThere(cn.WatchPath(user))
}

// HasSeenFile: user has seen marks of tasks (SeenPath); false for a name
// that is no file's, an error where it can't be told.
func (cn *Content) HasSeenFile(user string) (bool, error) {
	return nameHistoryThere(cn.SeenPath(user))
}

// HasLeftDrafts: user has a folder of drafts left (LeftDraftsDir); false
// for a name that is no file's, an error where it can't be told.
func (cn *Content) HasLeftDrafts(user string) (bool, error) {
	if user == "" || user != filepath.Base(user) || strings.HasPrefix(user, ".") {
		return false, nil
	}
	return nameHistoryThere(filepath.Join(cn.LeftDraftsDir(), user))
}

// nameHistoryThere: something is at p (a symlink too, wherever it leads: to
// nothing while a disk isn't mounted); false for p "" and where nothing is, an error for any other failure.
func nameHistoryThere(p string) (bool, error) {
	if p == "" {
		return false, nil
	}
	_, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// WatchesUnder: a user's watch file names a page or folder in folder (a
// watch, a page seen, a mention), in any case, or follows a list whose key
// starts with list: what a watch tells reads the past, so a new space
// there would tell a stranger's news. Read from disk, every file, not the
// loaded ones; a file that can't be read, or a watch folder that can't be
// listed, names every folder.
func (cn *Content) WatchesUnder(folder, list string) bool {
	folded := place.FoldName(folder)
	inside := func(key string) bool { // folded as PlaceOf folds a name (spaces/ſhed is shed's)
		key = place.FoldName(strings.Trim(key, "/"))
		return key == folded || strings.HasPrefix(key, folded+"/")
	}
	entries, err := os.ReadDir(cn.WatchDir())
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		w, err := shared.ReadWatched(filepath.Join(cn.WatchDir(), e.Name()))
		if err != nil {
			return true
		}
		if nameHistoryNames(w.Watch, inside) || nameHistoryNames(w.Seen, inside) || nameHistoryNames(w.Mentions, inside) ||
			nameHistoryNames(w.Lists, func(k string) bool { return strings.HasPrefix(k, list) }) {
			return true
		}
	}
	return false
}

// nameHistoryNames: a key of m is one names holds.
func nameHistoryNames[V any](m map[string]V, names func(string) bool) bool {
	for k := range m {
		if names(k) {
			return true
		}
	}
	return false
}
