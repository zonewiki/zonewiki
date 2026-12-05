// Package atomicfile writes a file so that no reader ever sees half of it.
package atomicfile

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

// Write writes a temp file and renames it into place: a reader sees
// the whole old file or the whole new one, never a half-written one, and a
// crash in the middle leaves the old one. The file keeps its permissions
// (a new one: 0666 less the umask), a link stays a link.
func Write(path, text string) error { return write(path, text, 0) }

// WriteOwnerOnly: Write for a file only its owner reads, whatever mode it
// had (0600): Zonewiki's own state that holds users' words (what they searched,
// what they saw, their tasks' records), which other accounts on the host
// have no business reading, as they have none reading the settings file.
func WriteOwnerOnly(path, text string) error { return write(path, text, 0o600) }

// write: Write, the file's mode mode (0: as it was, or a new file's).
func write(path, text string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil { // _tasks/ in a new wiki
		return err
	}
	// A link (a page linked into the wiki) is written through, as
	// os.WriteFile would: the file it points at changes, the link stays.
	// A link whose file isn't there (or can't be reached) is an error: a
	// file written in its place would end the link.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	} else if st, lerr := os.Lstat(path); lerr == nil && st.Mode()&os.ModeSymlink != 0 {
		return err
	}
	if mode == 0 {
		// An old file keeps its mode; a new one gets the temp file's,
		// made as os.WriteFile makes a file (0666 less the umask, so a
		// group-shared wiki stays group-writable). The target itself is
		// never made before its text is whole: a crash before the rename
		// leaves no file, not an empty one.
		if st, err := os.Stat(path); err == nil {
			mode = st.Mode().Perm()
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	perm := os.FileMode(0o666)
	if mode != 0 {
		perm = 0o600 // others never read it, before its chmod either
	}
	tmp, err := createTemp(path, perm)
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(text)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && mode != 0 {
		err = os.Chmod(tmp.Name(), mode)
	}
	if err == nil {
		err = beforeRename(tmp.Name())
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return err
	}
	syncDir(filepath.Dir(path))
	return nil
}

// syncDir: the folder's entries on disk, so the rename outlives a crash of
// the host. Done as well as it can be: the write took place with the
// rename, so a folder that can't be opened or synced (one that can't be
// listed, a filesystem that can't sync a folder) fails nothing.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// beforeRename: a test's failure between the temp file written and its
// rename onto the target.
var beforeRename = func(string) error { return nil }

// tempMark: what a temp file's name has after its target's, before its
// number (createTemp).
const tempMark = ".tmp-"

// createTemp: a new file beside path, named after it, made with perm less
// the umask.
func createTemp(path string, perm os.FileMode) (*os.File, error) {
	for range 100 {
		name := fmt.Sprintf("%s%s%d", path, tempMark, rand.Uint32())
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if !errors.Is(err, os.ErrExist) {
			return f, err
		}
	}
	return nil, fmt.Errorf("atomicfile: no free temp name beside %s", path)
}

// DropTemps removes the temp files of writes of path that a kill or a
// crash cut off before their rename, and returns their paths: for where
// no write of path can be under way (a start, before anything writes it),
// as a temp file is never removed by the write that made it then.
func DropTemps(path string) []string {
	dir, name := filepath.Split(path)
	entries, _ := os.ReadDir(filepath.Clean(dir))
	var dropped []string
	for _, e := range entries {
		n, ok := strings.CutPrefix(e.Name(), name+tempMark)
		if !ok || n == "" || strings.Trim(n, "0123456789") != "" || !e.Type().IsRegular() {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err == nil {
			dropped = append(dropped, filepath.Join(dir, e.Name()))
		}
	}
	return dropped
}
