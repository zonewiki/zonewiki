// SyncDirs: the folders a write changed, synced once each (a write's Land
// in internal/store calls it), SyncDirsAndFile, these and one file beside
// them, SyncFiles, files with theirs, SyncFoldersIn,
// a folder and those in it, and SyncTree, a whole folder; the writes themselves are atomicfile.go.

package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// SyncDirs: the folders a write under top changed, on disk, so that a new
// name, a move and a removal outlive a crash of the host (a write's Land,
// before git is asked). For each path the deepest folder of it that is
// there (the path itself when it is a folder, a file's own folder, or the
// folder above one the write removed) and every folder above that up to
// top, each folder once: that covers the folders a write made and those it
// removed, and a folder above that another write made and hasn't synced yet
// (an unchanged one costs next to nothing). They are found first, then
// synced side by side (syncAll). A link is no folder of the path's: the folder that holds it is
// synced, never what it points at, so nothing outside top is. A path not
// under top is no write of the wiki's: an error, before anything is
// synced. A filesystem that can't sync a folder (EINVAL, ENOTSUP) fails
// nothing, as syncDir; any other error (a folder that can't be looked at
// or opened, a sync the disk refuses) is returned: the write stands on
// disk, not known to be durable.
func SyncDirs(top string, paths ...string) error {
	dirs, err := foldersOf(top, paths)
	if err != nil {
		return err
	}
	return syncAll(dirs)
}

// SyncDirsAndFile: SyncDirs of paths and, side by side with the folders,
// the file at file synced: any failure of its is an error, as of a text's
// own sync (closeStaged), also its absence and a filesystem that can't.
func SyncDirsAndFile(top, file string, paths ...string) error {
	dirs, err := foldersOf(top, paths)
	if err != nil {
		return err
	}
	errs := make([]error, len(dirs)+1)
	sideBySide(len(errs), func(i int) {
		if i == len(dirs) {
			errs[i] = syncStrictly(file)
		} else {
			errs[i] = syncPath(dirs[i])
		}
	})
	return errors.Join(errs...)
}

// foldersOf: the folders SyncDirs syncs for paths under top.
func foldersOf(top string, paths []string) ([]string, error) {
	top = filepath.Clean(top)
	rels := make([]string, 0, len(paths))
	for _, p := range paths {
		rel, err := filepath.Rel(top, filepath.Clean(p))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("atomicfile: %s is not under %s: no folder of it synced", p, top)
		}
		rels = append(rels, rel)
	}
	done := map[string]bool{}
	var dirs []string
	for _, rel := range rels {
		dir, err := deepestFolder(top, rel)
		if err != nil {
			return nil, err
		}
		for ; !done[dir]; dir = filepath.Dir(dir) {
			done[dir] = true
			dirs = append(dirs, dir)
			if dir == top {
				break
			}
		}
	}
	return dirs, nil
}

// SyncFiles: the files at paths under top, written without a sync (Write),
// on disk now, and the folders of each (SyncDirs). One that isn't there is
// none; one that can't be opened or synced is an error, as in SyncDirs.
func SyncFiles(top string, paths ...string) error {
	errs := make([]error, len(paths))
	sideBySide(len(paths), func(i int) {
		if err := syncPath(paths[i]); !errors.Is(err, os.ErrNotExist) {
			errs[i] = err
		}
	})
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return SyncDirs(top, paths...)
}

// SyncFoldersIn: the folder dir and every folder in it, not those below
// them (a link is none), on disk. One in it that is gone by its turn is
// passed over (git gc beside a save takes away the folders of objects/ it
// emptied; dir, which held its name, is synced all the same); any other
// error, and dir gone, is one, as in SyncDirs.
func SyncFoldersIn(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	entries = slices.DeleteFunc(entries, func(e fs.DirEntry) bool { return !e.IsDir() })
	errs := make([]error, len(entries))
	sideBySide(len(entries), func(i int) {
		if err := syncPath(filepath.Join(dir, entries[i].Name())); !errors.Is(err, os.ErrNotExist) {
			errs[i] = err
		}
	})
	return errors.Join(append(errs, syncPath(dir))...)
}

// SyncTree: all under the folder top on disk, before a rename moves it into
// place whole: every regular file, then every folder, top among them (a
// link is its folder's entry, never followed). What can't be listed,
// opened or synced is an error, as in SyncDirs.
func SyncTree(top string) error {
	var files, dirs []string
	err := filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			dirs = append(dirs, p)
		case d.Type().IsRegular():
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := syncAll(files); err != nil {
		return err
	}
	return syncAll(dirs)
}

// syncAll: syncPath of each of paths, side by side (the disk takes many
// syncs together): every one has ended when it returns, their errors
// joined.
func syncAll(paths []string) error {
	errs := make([]error, len(paths))
	sideBySide(len(paths), func(i int) { errs[i] = syncPath(paths[i]) })
	return errors.Join(errs...)
}

// deepestFolder: the deepest folder on the way from top down to rel that
// is there, each step a folder, not a link (Lstat); top when the first is
// none. An Lstat that fails for another reason than its absence is the
// error: what is there is not known.
func deepestFolder(top, rel string) (string, error) {
	dir := top
	if rel == "." {
		return dir, nil
	}
	for _, name := range strings.Split(rel, string(filepath.Separator)) {
		next := filepath.Join(dir, name)
		st, err := os.Lstat(next)
		if errors.Is(err, os.ErrNotExist) || err == nil && !st.IsDir() {
			break
		}
		if err != nil {
			return "", err
		}
		dir = next
	}
	return dir, nil
}

// syncPath: the sync of one folder or file (SyncDirs and those beside it);
// nil where the filesystem can't sync it.
func syncPath(path string) error {
	err := syncStrictly(path)
	if errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) {
		return nil
	}
	return err
}

// syncStrictly: the sync of one folder or file, any failure an error.
func syncStrictly(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	err = SyncFile(d)
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	return err
}
