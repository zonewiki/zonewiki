package gitstore

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// openBelowWiki: a folder of the wiki's (its root) beside a folder outside
// it, with a page, a page in a folder, a link in a folder's place on the
// way, a link in a page's place, links to the outside one (a file's and a
// folder's), and a pipe in a page's place.
func openBelowWiki(t *testing.T) (root, outside string) {
	t.Helper()
	base := t.TempDir()
	root, outside = filepath.Join(base, "wiki"), filepath.Join(base, "outside")
	for _, d := range []string{filepath.Join(root, "real"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for p, text := range map[string]string{
		filepath.Join(root, "a.md"):         "A",
		filepath.Join(root, "real", "b.md"): "B",
		filepath.Join(outside, "secret.md"): "secret",
	} {
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{
		"way":     "real",
		"l.md":    "a.md",
		"out.md":  filepath.Join(outside, "secret.md"),
		"outdir":  outside,
		"real/up": "..",
	} {
		if err := os.Symlink(to, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(root, "p.md"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, outside
}

// openBelowCases: open (rel in the wiki of openBelowWiki) reads the page
// and the page in a folder, never waits on the pipe, and refuses, never
// as "not there", every link on the way or at the file and every way out
// of the root ("..", an absolute path); a link met is ELOOP where
// linkOnWayIsLoop (openBelow's openat2; the part-wise open meets a link
// in a folder's place as no folder, ENOTDIR).
func openBelowCases(t *testing.T, root string, open func(rootFd int, root, rel string) (*os.File, error), linkOnWayIsLoop bool) {
	t.Helper()
	fd, err := openRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	for rel, want := range map[string]string{"a.md": "A", "real/b.md": "B", "real/./b.md": "B"} {
		f, err := open(fd, root, rel)
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil || string(b) != want {
			t.Errorf("%s: %q, %v; want %q", rel, b, err, want)
		}
	}
	for rel, loop := range map[string]bool{
		"way/b.md":                     linkOnWayIsLoop,
		"l.md":                         true,
		"out.md":                       true,
		"outdir/secret.md":             linkOnWayIsLoop,
		"real/up/a.md":                 linkOnWayIsLoop,
		"../outside/secret.md":         false,
		"real/../../outside/secret.md": false,
		filepath.Join(root, "a.md"):    false,
	} {
		f, err := open(fd, root, rel)
		switch {
		case err == nil:
			f.Close()
			t.Errorf("%s: opened; want refused", rel)
		case errors.Is(err, fs.ErrNotExist):
			t.Errorf("%s: %v, taken for not there; want refused", rel, err)
		case loop && !linkInPlace(err):
			t.Errorf("%s: %v; want a link met (ELOOP)", rel, err)
		}
	}
	done := make(chan error, 1)
	go func() {
		f, err := open(fd, root, "p.md")
		if err == nil {
			f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("p.md: %v; want the pipe opened without waiting", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("p.md: the open waits on the pipe")
	}
}

// openBelow (openat2) reads below the root and refuses links on the way
// and at the file and every way out of it.
func TestOpenBelowRefusesLinksAndLeavingTheRoot(t *testing.T) {
	root, _ := openBelowWiki(t)
	openBelowOpenat2Cases(t, root)
}

// openBelowOpenat2Cases: openBelowCases through openat2, skipped where
// the process opens part-wise (openat2 refused here: ENOSYS, EPERM).
func openBelowOpenat2Cases(t *testing.T, root string) {
	t.Helper()
	if f, err := openInRoot(root, "a.md"); err == nil { // the first openat2 decides
		f.Close()
	}
	if openBelowPartWise.Load() {
		t.Skip("openat2 refused here (ENOSYS or EPERM): the part-wise open in use")
	}
	openBelowCases(t, root, openBelow, true)
}

// Where the process opens part-wise (openat2 refused), the openat2 cases
// are skipped, not failed.
func TestOpenBelowOpenat2CasesSkipWhereRefused(t *testing.T) {
	root, _ := openBelowWiki(t)
	was := openBelowPartWise.Load()
	openBelowPartWise.Store(true)
	t.Cleanup(func() { openBelowPartWise.Store(was) })
	var skipped bool
	t.Run("refused", func(t *testing.T) {
		defer func() { skipped = t.Skipped() }()
		openBelowOpenat2Cases(t, root)
	})
	if !skipped {
		t.Error("the openat2 cases ran with openat2 refused; want skipped")
	}
}

// With openat2 refused (the fallback decided), openBelow opens part-wise,
// as safely: the same cases.
func TestOpenBelowPartWiseRefusesLinksAndLeavingTheRoot(t *testing.T) {
	root, _ := openBelowWiki(t)
	was := openBelowPartWise.Load()
	openBelowPartWise.Store(true)
	t.Cleanup(func() { openBelowPartWise.Store(was) })
	openBelowCases(t, root, openBelow, false)
	openBelowCases(t, root, openPartWise, false)
}

// openBelow falls back to the part-wise open for good on the answers of
// a kernel or a sandbox without openat2 (ENOSYS, EPERM), on no other.
func TestOpenBelowFallsBackOnlyWhereOpenat2IsRefused(t *testing.T) {
	for e, want := range map[syscall.Errno]bool{syscall.ENOSYS: true, syscall.EPERM: true, syscall.ENOENT: false, syscall.ELOOP: false, syscall.EXDEV: false, syscall.EACCES: false} {
		if got := openat2Refused(e); got != want {
			t.Errorf("%v: %v, want %v", e, got, want)
		}
	}
}
