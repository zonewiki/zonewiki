//go:build unix

package adopt

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"zonewiki/internal/reformat"
)

// adoptSwapOnOpen: the folder as Compare reads it, but a file that the
// walk saw regular is swapped (swap, given its path) just before it is
// opened (a swap after Check).
type adoptSwapOnOpen struct {
	fs.FS
	dir, rel string
	swap     func(p string) error
}

func (f adoptSwapOnOpen) Open(name string) (fs.File, error) {
	if name == f.rel {
		p := filepath.Join(f.dir, filepath.FromSlash(name))
		if err := errors.Join(syscall.Unlink(p), f.swap(p)); err != nil {
			return nil, err
		}
	}
	return f.FS.Open(name)
}

// TestAdoptCompareFifoSwappedInRefuses: a pipe swapped in where the
// walk saw a file is refused at once, never waited on (carry b of 8d's
// review: Compare runs under the settings lock from 8h on).
func TestAdoptCompareFifoSwappedInRefuses(t *testing.T) {
	folder, staged := compareFolderAndStage(t)
	tree := compareTree(folder)
	done := make(chan error, 1)
	go func() {
		done <- compareTrees(adoptTree{folder, adoptSwapOnOpen{tree.fsys, folder, "index.md", func(p string) error { return syscall.Mkfifo(p, 0o600) }}}, compareTree(staged), false)
	}()
	select {
	case err := <-done:
		var refused reformat.Refused
		if !errors.As(err, &refused) || !strings.Contains(err.Error(), "can't be compared") {
			t.Errorf("Compare of a pipe: %v; want refused, can't be compared", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Compare waits on a pipe swapped in for a file")
	}
}

// TestAdoptCompareLinkSwappedInRefuses: a symlink swapped in where the
// walk saw a file, to a file outside with the staged bytes, is refused
// (openPlain's O_NOFOLLOW), never followed and called the same.
func TestAdoptCompareLinkSwappedInRefuses(t *testing.T) {
	folder, staged := compareFolderAndStage(t)
	outside := filepath.Join(t.TempDir(), "outside.md")
	b, err := os.ReadFile(filepath.Join(staged, "index.md"))
	if err := errors.Join(err, os.WriteFile(outside, b, 0o600)); err != nil {
		t.Fatal(err)
	}
	tree := compareTree(folder)
	err = compareTrees(adoptTree{folder, adoptSwapOnOpen{tree.fsys, folder, "index.md", func(p string) error { return os.Symlink(outside, p) }}}, compareTree(staged), false)
	var refused reformat.Refused
	if !errors.As(err, &refused) || !strings.Contains(err.Error(), "can't be compared") {
		t.Errorf("Compare of a link swapped in: %v; want refused, can't be compared", err)
	}
}

// TestAdoptMakeSkeletonRefusesPipe: a pipe among the folder's objects
// is an error, not opened (which would wait on it).
func TestAdoptMakeSkeletonRefusesPipe(t *testing.T) {
	f := newAdoptFolder(t)
	f.write(t, ".git/objects/pack/p.pack", "pack")
	if err := syscall.Mkfifo(f.path(".git/objects/pack/fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- MakeSkeleton(f.dir, t.TempDir()+"/s", "main", strings.Repeat("ab", 20)) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a pipe among the objects: no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("MakeSkeleton waits on a pipe")
	}
}

// TestAdoptMakeSkeletonFollowsNoLink: a link among the source's objects, or
// one swapped in for an object once it was listed (copyObject), is an
// error, its target's bytes not taken.
func TestAdoptMakeSkeletonFollowsNoLink(t *testing.T) {
	f := newAdoptFolder(t)
	f.write(t, "secret", "another's bytes")
	f.symlink(t, "../../../secret", ".git/objects/pack/p.pack")
	skel := t.TempDir() + "/s"
	if err := MakeSkeleton(f.dir, skel, "main", strings.Repeat("ab", 20)); err == nil {
		t.Error("a link among the objects: no error")
	}
	if err := copyObject(f.path(".git/objects/pack/p.pack"), filepath.Join(t.TempDir(), "o")); err == nil {
		t.Error("a link swapped in for an object: no error")
	}
	if _, err := os.Lstat(filepath.Join(skel, "objects/pack/p.pack")); err == nil {
		t.Error("the skeleton holds what the link names")
	}
}
