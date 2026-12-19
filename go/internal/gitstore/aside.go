// The set-aside of a Land (steps 4, 5 and 8 of the B6.2 design; How a
// page write is made in docs/spec/rendering.md): under the commit lock,
// the old file of each rel a Landing overwrites is linked into the
// landing's own folder .zone/aside/<n>/ (Options.Aside/<n>/ where one is
// handed in), and each rel it removes is moved
// there, so a take-back renames it back: its bytes and its inode (not its
// stamp), never read into memory. Where the file system takes no link or
// rename there (another file system: EXDEV; a link refused: EPERM) the
// file is copied as a stream. .zone is out of git and nothing serves it;
// the folder is taken away once the Landing is done (drop), or kept as
// kept-<n> where a take-back failed (keptFolder), and what a kill leaves
// is cleared by the next start (content's SweepAtStart).

package gitstore

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"zonewiki/internal/atomicfile"
)

// asides: a Landing's set-aside files.
type asides struct {
	root string            // the wiki's folder
	top  string            // where the Landing's folders go (Options.Aside); "": root/.zone/aside
	dir  string            // .zone/aside/<n>, "" until a file is set aside
	made []string          // the folders made for dir above it (.zone, .zone/aside), the deepest first
	at   map[string]string // each path set aside: its first aside (what it held before the Landing)
}

// folder: the Landing's aside folder, made (O_EXCL, a random name) the
// first time it is asked for.
func (a *asides) folder() (string, error) {
	if a.dir != "" {
		return a.dir, nil
	}
	top := a.top
	if top == "" {
		top = filepath.Join(a.root, ".zone", "aside")
	}
	made, err := makeFolders(top)
	a.made = append(a.made, made...)
	if err != nil {
		return "", err
	}
	a.dir, err = os.MkdirTemp(top, "")
	return a.dir, err
}

// keep: the file at path set aside as aside n: linked (the name stays),
// or moved where move (a removal, asking the fault point as a removal
// does); copied where the file system takes neither. Its aside's path;
// the caller notes the first of a path's in at.
func (a *asides) keep(path string, n int, move bool) (string, error) {
	dir, err := a.folder()
	if err != nil {
		return "", fmt.Errorf("no folder to set aside what it holds, to take it back: %w", err)
	}
	to := filepath.Join(dir, strconv.Itoa(n))
	if move {
		err = atomicfile.Rename(path, to)
	} else {
		err = os.Link(path, to)
	}
	if errors.Is(err, syscall.EXDEV) || !move && errors.Is(err, syscall.EPERM) {
		if err = asideCopy(path, to); err == nil && move {
			if err = atomicfile.Remove(path); err != nil {
				os.Remove(to)
			}
		}
	}
	if err != nil {
		return "", fmt.Errorf("what it holds can't be set aside to take it back: %w", err)
	}
	return to, nil
}

// putBack: path as it was before its write: its aside from renamed back
// (copied back where it lies on another file system), or path taken
// away where nothing was set aside for it (from "": it wasn't there).
// The aside stays named in a.at, for differs.
func (a *asides) putBack(path, from string, synced bool) error {
	if from == "" {
		return atomicfile.Remove(path)
	}
	err := atomicfile.Rename(from, path)
	if errors.Is(err, syscall.EXDEV) {
		err = asideCopyBack(from, path, synced)
	}
	return err
}

// asideCopy: the file or link at from copied to the new name to, a file
// as a stream.
func asideCopy(from, to string) error {
	info, err := os.Lstat(from)
	switch {
	case err != nil:
		return err
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(from)
		if err != nil {
			return err
		}
		return os.Symlink(target, to)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is neither a file nor a link", from)
	}
	src, err := os.OpenFile(from, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return errors.Join(err, dst.Close())
}

// asideCopyBack: the aside from copied back to path, in place of what is
// there: a link made anew (path is a removal's: nothing is there), a file
// staged beside path and renamed over it (its mode the staging's, as a
// text taken back always had).
func asideCopyBack(from, path string, synced bool) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return asideCopy(from, path)
	}
	st, err := atomicfile.StageWritten(path, func(w io.Writer) error {
		src, err := os.Open(from)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(w, src)
		return err
	}, synced)
	if err != nil {
		return err
	}
	return st.Place()
}

// asideSame: the files (or links) at a and b hold the same bytes (the
// same target), compared as streams; false where either can't be read.
func asideSame(a, b string) bool {
	ia, erra := os.Lstat(a)
	ib, errb := os.Lstat(b)
	switch {
	case erra != nil || errb != nil || ia.Mode().Type() != ib.Mode().Type():
		return false
	case ia.Mode()&fs.ModeSymlink != 0:
		ta, erra := os.Readlink(a)
		tb, errb := os.Readlink(b)
		return erra == nil && errb == nil && ta == tb
	case !ia.Mode().IsRegular() || ia.Size() != ib.Size():
		return false
	}
	fa, erra := os.Open(a)
	if erra != nil {
		return false
	}
	defer fa.Close()
	fb, errb := os.Open(b)
	if errb != nil {
		return false
	}
	defer fb.Close()
	return asideSameStream(fa, fb)
}

// asideSameStream: a and b read to their ends hold the same bytes, a
// buffer at a time; false where a read fails.
func asideSameStream(a, b io.Reader) bool {
	ba, bb := make([]byte, 32<<10), make([]byte, 32<<10)
	for {
		na, erra := io.ReadFull(a, ba)
		nb, errb := io.ReadFull(b, bb)
		if !bytes.Equal(ba[:na], bb[:nb]) {
			return false
		}
		ended := func(err error) bool { return err == io.EOF || err == io.ErrUnexpectedEOF }
		if erra != nil || errb != nil {
			return ended(erra) && ended(errb)
		}
	}
}

// keptFolder: where a take-back left rels changed (an aside may be the
// old file's only copy), the aside folder renamed kept-<n> (the name is
// the mark: content's sweepAsides leaves it, said in the log at every
// start), and a clause for ErrTakeBack naming it; "" where nothing was
// set aside. A rename that fails leaves it as it is, named so.
func (a *asides) keptFolder() string {
	if a.dir == "" {
		return ""
	}
	kept := filepath.Join(filepath.Dir(a.dir), "kept-"+filepath.Base(a.dir))
	if err := os.Rename(a.dir, kept); err != nil {
		return fmt.Sprintf("; the old files set aside are in %s, which the next start takes away (it can't be named kept: %v)", a.dir, err)
	}
	a.dir = kept
	return fmt.Sprintf("; the old files set aside are kept in %s, to be put back or removed by hand", kept)
}

// drop: the aside folder taken away, and the folders made for it where
// nothing else is in them; kept where a take-back left rels changed
// (left: keptFolder).
func (a *asides) drop(left bool) {
	if a.dir == "" || left {
		return
	}
	if os.RemoveAll(a.dir) == nil {
		for _, d := range a.made {
			_ = os.Remove(d)
		}
	}
}
