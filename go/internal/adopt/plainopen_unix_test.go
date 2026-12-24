//go:build unix

package adopt

import (
	"strings"
	"syscall"
	"testing"
	"time"
)

// adoptWithin: f's error, failing the test where f hasn't returned
// within a few seconds (an open of a pipe no one writes to waits for
// ever).
func adoptWithin(t *testing.T, what string, f func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("%s waits on a pipe planted in .git", what)
		return nil
	}
}

// TestAdoptPipeInGitHangsNothing: a pipe (FIFO) planted in .git, where a
// file is read (HEAD, the branch's ref) or git would read one (its config),
// is refused at once by Check, and by the open itself (openPlain:
// O_NONBLOCK, then the kind of what was opened), also where it was swapped
// in after the Lstat that saw a file. One planted once Check passed doesn't
// hold up MakeSkeleton, which opens none of the three (a pipe among the
// objects: TestAdoptMakeSkeletonRefusesPipe).
func TestAdoptPipeInGitHangsNothing(t *testing.T) {
	for _, rel := range []string{".git/HEAD", ".git/refs/heads/main", ".git/config"} {
		t.Run(rel, func(t *testing.T) {
			f := newAdoptFolder(t)
			f.remove(t, rel)
			if err := syscall.Mkfifo(f.path(rel), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := adoptWithin(t, "openPlain", func() error {
				fl, err := openPlain(f.found(t).git, strings.TrimPrefix(rel, ".git/"))
				if err == nil {
					fl.Close()
				}
				return err
			}); err == nil {
				t.Error("openPlain opened a pipe")
			}
			if err := adoptWithin(t, "Check", func() error {
				if _, refused := Check(f.root, "dev", f.dir); refused != nil {
					return refused
				}
				return nil
			}); err == nil {
				t.Error("Check refused nothing of a pipe in .git")
			}
			if err := adoptWithin(t, "MakeSkeleton", func() error { return MakeSkeleton(f.found(t), t.TempDir()+"/s") }); err != nil {
				t.Errorf("MakeSkeleton read a pipe beside the objects: %v", err)
			}
		})
	}
}
