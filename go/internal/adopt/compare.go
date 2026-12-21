// The compare of adopt's A9 (design-8 4.4): the folder's tree against the
// staged checkout of its history, file by file, without git status, and
// the size of a tree for the disk check (4.1).

package adopt

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"zonewiki/internal/reformat"
)

// compareShownMax: how many files a dirty refusal names of each kind, as
// the format's formatShownMax.
const compareShownMax = 20

// Compare: A9's dirty check of folder against staged, the staged
// repository's checkout: every regular file below folder's top but .git
// must be in staged with the same bytes, and every file of staged but
// .git in folder. Mode bits are not compared. gitignoreAdded says the
// stage added the top .gitignore (A6), empty; it is skipped only where
// folder has none or an empty one (F12), else the folder's is not in git. nil where they agree; else
// reformat.Refused, word dirty, one reason a kind (changed, line endings
// alone, deleted, not in git). A file or folder that can't be read, or
// that is no regular file, refuses too: never read as equal (F3).
func Compare(folder, staged string, gitignoreAdded bool) error {
	return compareTrees(adoptTree{folder, os.DirFS(folder)}, adoptTree{staged, os.DirFS(staged)}, gitignoreAdded)
}

// adoptTree: a folder Compare reads, by its path (for what it says) and
// as an fs.FS (what it reads; a test's fails where it asks).
type adoptTree struct {
	path string
	fsys fs.FS
}

// compareTrees: Compare of the trees folder and staged.
func compareTrees(folder, staged adoptTree, gitignoreAdded bool) error {
	inFolder, err := regularFilesBelow(folder)
	if err != nil {
		return compareUnread(err)
	}
	inStaged, err := regularFilesBelow(staged)
	if err != nil {
		return compareUnread(err)
	}
	var d dirtyFiles
	for _, rel := range slices.Sorted(maps.Keys(inFolder)) {
		if err := d.add(folder, staged, rel, inStaged[rel], gitignoreAdded); err != nil {
			return compareUnread(err)
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(inStaged)) {
		if _, ok := inFolder[rel]; !ok && !(gitignoreAdded && rel == ".gitignore") {
			d.deleted = append(d.deleted, rel)
		}
	}
	return d.refused()
}

// dirtyFiles: the files a compare found differing, by kind.
type dirtyFiles struct {
	changed, lineEnds, deleted, notInGit []string
}

// add: the folder's file rel to its kind, where it differs from the
// stage's (inStaged: the stage has one).
func (d *dirtyFiles) add(folder, staged adoptTree, rel string, inStaged, gitignoreAdded bool) error {
	if !inStaged {
		d.notInGit = append(d.notInGit, rel)
		return nil
	}
	same, endsOnly, err := sameFile(folder, staged, rel)
	switch {
	case err != nil:
		return err
	case !same && gitignoreAdded && rel == ".gitignore":
		d.notInGit = append(d.notInGit, rel) // the stage's is empty: the folder's is untracked
	case endsOnly:
		d.lineEnds = append(d.lineEnds, rel)
	case !same:
		d.changed = append(d.changed, rel)
	}
	return nil
}

// refused: nil where no file differs; else reformat.Refused, word dirty,
// one reason a kind.
func (d *dirtyFiles) refused() error {
	var refused reformat.Refused
	for _, kind := range []struct {
		text  string
		files []string
	}{
		{"changed since the last commit", d.changed},
		{"line endings changed by git's config (core.autocrlf?)", d.lineEnds},
		{"deleted since the last commit", d.deleted},
		{"not in git (untracked or ignored)", d.notInGit},
	} {
		if len(kind.files) > 0 {
			refused = append(refused, reformat.Refusal{Word: "dirty", Text: kind.text + ": " + namedFiles(kind.files)})
		}
	}
	if len(refused) > 0 {
		return refused
	}
	return nil
}

// compareUnread: the refusal of a compare that couldn't read a file.
func compareUnread(err error) error {
	return reformat.Refused{{Word: "dirty", Text: fmt.Sprintf("the folder can't be compared with its history (%v)", err)}}
}

// namedFiles: files, at most compareShownMax of them, and how many more.
func namedFiles(files []string) string {
	if len(files) <= compareShownMax {
		return strings.Join(files, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(files[:compareShownMax], ", "), len(files)-compareShownMax)
}

// regularFilesBelow: every file below t's top but its .git, by its
// slash path; an error where a folder can't be read or an entry is
// neither a folder nor a regular file.
func regularFilesBelow(t adoptTree) (map[string]bool, error) {
	files := map[string]bool{}
	err := fs.WalkDir(t.fsys, ".", func(rel string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case rel == ".git":
			if d.IsDir() {
				return fs.SkipDir
			}
		case d.IsDir():
		case d.Type().IsRegular():
			files[rel] = true
		default:
			return fmt.Errorf("%s is no regular file", rel)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", t.path, err)
	}
	return files, nil
}

// sameFile: whether the file rel holds the same bytes in a and b, and
// whether they differ only in CRLF against LF (F13).
func sameFile(a, b adoptTree, rel string) (same, lineEndsOnly bool, err error) {
	if same, err = sameBytes(a, b, rel, false); same || err != nil {
		return same, false, err
	}
	lineEndsOnly, err = sameBytes(a, b, rel, true)
	return false, lineEndsOnly, err
}

// sameBytes: whether rel reads the same in a and b, with each CRLF read
// as LF where crlf.
func sameBytes(a, b adoptTree, rel string, crlf bool) (bool, error) {
	fa, err := a.fsys.Open(rel)
	if err != nil {
		return false, fmt.Errorf("%s: %w", a.path, err)
	}
	defer fa.Close()
	fb, err := b.fsys.Open(rel)
	if err != nil {
		return false, fmt.Errorf("%s: %w", b.path, err)
	}
	defer fb.Close()
	ra, rb := bufio.NewReader(fa), bufio.NewReader(fb)
	if crlf {
		return sameReads(&lfReader{r: ra}, &lfReader{r: rb})
	}
	return sameReads(ra, rb)
}

// sameReads: whether ra and rb read the same to their ends.
func sameReads(ra, rb io.Reader) (bool, error) {
	bufA, bufB := make([]byte, 32<<10), make([]byte, 32<<10)
	for {
		na, errA := io.ReadFull(ra, bufA)
		nb, errB := io.ReadFull(rb, bufB)
		for _, err := range []error{errA, errB} {
			if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
				return false, err
			}
		}
		if na != nb || !bytes.Equal(bufA[:na], bufB[:nb]) {
			return false, nil
		}
		if errA != nil || errB != nil {
			return errA != nil && errB != nil, nil
		}
	}
}

// lfReader: what r reads, each CR before an LF dropped.
type lfReader struct{ r *bufio.Reader }

// Read: up to len(p) bytes of r, CRLF read as LF.
func (l *lfReader) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		c, err := l.r.ReadByte()
		if err != nil {
			return n, err
		}
		if c == '\r' {
			if next, err := l.r.Peek(1); err == nil && next[0] == '\n' {
				continue
			}
		}
		p[n] = c
		n++
	}
	return n, nil
}

// TreeSize: the bytes of every file below dir, its .git's included, for
// the disk check (4.1); an error where an entry can't be read, never a
// smaller size.
func TreeSize(dir string) (int64, error) { return treeSize(os.DirFS(dir)) }

// treeSize: TreeSize of the tree fsys.
func treeSize(fsys fs.FS) (int64, error) {
	var size int64
	err := fs.WalkDir(fsys, ".", func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		size += info.Size()
		return nil
	})
	return size, err
}
