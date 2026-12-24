//go:build unix

package adopt

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestAdoptMakeSkeletonRefusesPipe: a pipe among the source's objects,
// or one swapped in for an object once it was listed (copyObject), is an
// error, not waited on.
func TestAdoptMakeSkeletonRefusesPipe(t *testing.T) {
	f := newAdoptFolder(t)
	f.write(t, ".git/objects/pack/p.pack", "pack")
	if err := syscall.Mkfifo(f.path(".git/objects/pack/fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := adoptWithin(t, "MakeSkeleton", func() error { return MakeSkeleton(f.found(t), t.TempDir()+"/s") }); err == nil {
		t.Error("a pipe among the objects: no error")
	}
	if err := adoptWithin(t, "copyObject", func() error { return copyObject(f.found(t).git, "objects/pack/fifo", t.TempDir()+"/o") }); err == nil {
		t.Error("a pipe swapped in for an object: no error")
	}
}

// TestAdoptMakeSkeletonFollowsNoLink: a link among the source's objects, or
// one swapped in for an object once it was listed (copyObject), is an
// error, its target's bytes not taken.
func TestAdoptMakeSkeletonFollowsNoLink(t *testing.T) {
	f := newAdoptFolder(t)
	f.write(t, "secret", "another's bytes")
	f.symlink(t, "../../../secret", ".git/objects/pack/p.pack")
	f.symlink(t, "pack-1.pack", ".git/objects/pack/in.pack") // one os.Root itself follows
	skel := t.TempDir() + "/s"
	if err := MakeSkeleton(f.found(t), skel); err == nil {
		t.Error("a link among the objects: no error")
	}
	for _, name := range []string{"p.pack", "in.pack"} {
		if err := copyObject(f.found(t).git, "objects/pack/"+name, filepath.Join(t.TempDir(), "o")); err == nil {
			t.Errorf("%s, a link swapped in for an object: no error", name)
		}
	}
	if _, err := os.Lstat(filepath.Join(skel, "objects/pack/p.pack")); err == nil {
		t.Error("the skeleton holds what the link names")
	}
}
