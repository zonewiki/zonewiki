// A list kept whole as JSON in one file of Zonewiki's own folder: how it is
// read, checked, changed and written. What an entry is and who may change
// it is its owner's (the connections: grants.go; the share links:
// sharelinks.go).

package access

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// keptList: the list in the file at path. What can't be read is an error,
// never an empty list. mu and cache are the list's own, fields of Access:
// a keptList is made anew at each use.
type keptList[T any] struct {
	path string
	// mu with the file lock (path.lock): one change of the list at a time,
	// the server's and a command's.
	mu    *sync.Mutex
	cache *keptCache[T]
	// live: the entry still counts; one that doesn't is never read, and goes
	// from the file at the next change.
	live func(e T) bool
	// damaged: why the list as the file has it, ended entries too, can't be
	// one that was written; nil: whatever JSON reads as a list is one, null an
	// empty one.
	damaged func(all []T) error
}

// keptCache: a list as the file at path had it when it was last read
// (stamp: storage.FileStamp's), so a request doesn't parse it. A command on
// the host writes the file too.
type keptCache[T any] struct {
	sync.Mutex
	path, stamp string
	all         []T
}

// read: the live entries, in the file's order; none without the file, but
// a link that leads nowhere is one that can't be read. It doesn't take mu,
// so a change under way isn't waited for. What an entry points to is the
// cache's: not to be changed.
func (l keptList[T]) read() ([]T, error) {
	st, err := os.Stat(l.path)
	if errors.Is(err, os.ErrNotExist) {
		if fi, lerr := os.Lstat(l.path); lerr != nil || fi.Mode()&os.ModeSymlink == 0 { // a file: just made
			return nil, nil
		}
	}
	if err != nil {
		return nil, err
	}
	stamp := storage.FileStamp(st).String() // change time, size, inode: a rewrite that sets the mtime back too
	l.cache.Lock()
	defer l.cache.Unlock()
	if l.cache.path != l.path || l.cache.stamp != stamp {
		b, err := os.ReadFile(l.path)
		if err != nil {
			return nil, err
		}
		var all []T
		if err := json.Unmarshal(b, &all); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(filepath.Dir(l.path))+"/"+filepath.Base(l.path), err)
		}
		if l.damaged != nil {
			if err := l.damaged(all); err != nil {
				return nil, fmt.Errorf("%s: %w", filepath.Base(filepath.Dir(l.path))+"/"+filepath.Base(l.path), err)
			}
		}
		l.cache.path, l.cache.stamp, l.cache.all = l.path, stamp, all
	}
	live := make([]T, 0, len(l.cache.all))
	for _, e := range l.cache.all {
		if l.live(e) {
			live = append(live, e)
		}
	}
	return live, nil
}

// change reads the list, lets edit change it, and writes it back whole
// (entries no longer live gone), owner-only and synced. edit is asked under
// the list's locks; its error is handed on, and nothing is written. What an
// entry points to is the cache's here too: edit replaces it, never writes to it.
func (l keptList[T]) change(edit func(list []T) ([]T, error)) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(l.path), 0o777); err != nil {
		return err
	}
	unlock, err := store.LockFile(l.path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	list, err := l.read()
	if err != nil {
		return err
	}
	if list, err = edit(slices.Clone(list)); err != nil {
		return err
	}
	if list == nil {
		list = []T{}
	}
	b, _ := json.MarshalIndent(list, "", "  ")
	err = settingsfile.Write(l.path, string(b)+"\n")
	l.cache.Lock()
	l.cache.stamp = "" // read again: the file is new
	l.cache.Unlock()
	return err
}

// remove takes the file away, whatever it holds, synced: a crash of the host
// doesn't bring it back. Under the list's locks, as a change.
func (l keptList[T]) remove() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	unlock, err := store.LockFile(l.path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	if err := atomicfile.Remove(l.path); err != nil {
		return err
	}
	return atomicfile.SyncDirs(filepath.Dir(l.path), l.path)
}
