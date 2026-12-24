//go:build unix

package adopt

import (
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

// TestAdoptPipeInGitHangsNothing: a pipe (FIFO) planted in .git, where
// a file is read (HEAD, the branch's ref), is refused at once by the
// open itself (openPlain: O_NONBLOCK, then the kind of what was opened),
// also where it was swapped in after the Lstat that saw a file, and by
// the fingerprint taken at A8 and by Check, never waited on.
func TestAdoptPipeInGitHangsNothing(t *testing.T) {
	for _, rel := range []string{".git/HEAD", ".git/refs/heads/main"} {
		t.Run(rel, func(t *testing.T) {
			f := newAdoptFolder(t)
			f.remove(t, rel)
			if err := syscall.Mkfifo(f.path(rel), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := adoptWithin(t, "openPlain", func() error {
				fl, err := openPlain(f.path(rel))
				if err == nil {
					fl.Close()
				}
				return err
			}); err == nil {
				t.Error("openPlain opened a pipe")
			}
			if err := adoptWithin(t, "Fingerprint", func() error { _, err := fingerprintAt(f.dir, fingerprintLater()); return err }); err == nil {
				t.Error("Fingerprint read a pipe in .git")
			}
			if err := adoptWithin(t, "HeadStill", func() error { return HeadStill(f.dir, "main", adoptCommit) }); err == nil {
				t.Error("HeadStill read a pipe in .git")
			}
			adoptPipeChecked(t, f)
		})
	}
	t.Run(".git/config", func(t *testing.T) {
		f := newAdoptFolder(t)
		f.remove(t, ".git/config")
		if err := syscall.Mkfifo(f.path(".git/config"), 0o600); err != nil {
			t.Fatal(err)
		}
		adoptPipeChecked(t, f)
	})
}

// adoptPipeChecked: Check of f, which holds a pipe in .git, returns
// within a few seconds and refuses.
func adoptPipeChecked(t *testing.T, f adoptFolder) {
	t.Helper()
	var refused int
	adoptWithin(t, "Check", func() error { _, r := Check(f.root, "dev", f.dir); refused = len(r); return nil })
	if refused == 0 {
		t.Error("Check refused nothing of a pipe in .git")
	}
}
