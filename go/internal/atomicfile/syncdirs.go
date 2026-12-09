// SyncDirs: the folders a write changed, synced once each (a write's Land
// in internal/store calls it); the writes themselves are atomicfile.go.

package atomicfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// SyncDirs: the folders a write under top changed, on disk, so that a new
// name, a move and a removal outlive a crash of the host (a write's Land,
// before git is asked). For each path the deepest folder of it that exists
// (the path itself when it is a folder, a file's own folder, or the folder
// above one the write removed) and every
// folder above that up to top, each folder once: that covers the folders
// a write made and those it removed. A path not under top is no write of
// the wiki's: an error, before anything is synced. A filesystem that
// can't sync a folder (EINVAL, ENOTSUP) fails nothing, as syncDir; any
// other error (a folder that can't be opened, a sync the disk refuses) is
// returned: the write stands on disk, not known to be durable.
func SyncDirs(top string, paths ...string) error {
	top = filepath.Clean(top)
	rels := make([]string, 0, len(paths))
	for _, p := range paths {
		rel, err := filepath.Rel(top, filepath.Clean(p))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("atomicfile: %s is not under %s: no folder of it synced", p, top)
		}
		rels = append(rels, rel)
	}
	done := map[string]bool{}
	for _, rel := range rels {
		dir := filepath.Join(top, rel)
		for dir != top && !isDir(dir) {
			dir = filepath.Dir(dir)
		}
		for ; !done[dir]; dir = filepath.Dir(dir) {
			done[dir] = true
			if err := syncFolder(dir); err != nil {
				return err
			}
			if dir == top {
				break
			}
		}
	}
	return nil
}

// isDir: dir is there, a folder. A Stat that fails for another reason
// than its absence counts as there, so that its sync says the error.
func isDir(dir string) bool {
	st, err := os.Stat(dir)
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	return st.IsDir()
}

// syncFolder: SyncDirs' sync of one folder; nil where the filesystem
// can't sync a folder.
func syncFolder(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = SyncFile(d)
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	if errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) {
		return nil
	}
	return err
}
