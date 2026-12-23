package history

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/place"
)

// A write of a repository's attributes that fails half way (here at a
// limit on a file's size, as on a full disk) leaves what was there whole:
// the line that keeps files as they are stored is written once and never
// again. Run as a process of its own, which the limit holds for.
func TestAttributesStayWholeWhenAWriteFails(t *testing.T) {
	dir := os.Getenv("ATTRIBUTES_WHOLE_DIR")
	if dir != "" {
		signal.Ignore(syscall.SIGXFSZ)
		var before syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &before); err != nil {
			t.Fatal(err)
		}
		limit := syscall.Rlimit{Cur: 20, Max: before.Max}
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
			t.Fatal(err)
		}
		NoDeltaForUploadsIn(dir, place.SpaceStores.UploadFolderGlobs(), "main", false)
		// Under -cover the test binary writes its counts as it ends.
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &before); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir = t.TempDir()
	path := filepath.Join(dir, ".git", "info", "attributes")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := KeepFilesAsStored(dir, false); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1")
	cmd.Env = append(os.Environ(), "ATTRIBUTES_WHOLE_DIR="+dir)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "could not update the attributes") {
		t.Errorf("the write under the limit: %v\n%s", err, out)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != gitrepo.AsStoredAttributes+"\n" {
		t.Errorf("left: %q, %v", b, err)
	}
}

// Where there is no repository there is none to tell: an error, and no .git
// made with nothing but attributes in it.
func TestKeepFilesAsStoredWithoutARepositoryIsAnError(t *testing.T) {
	dir := t.TempDir()
	if err := KeepFilesAsStored(dir, false); err == nil {
		t.Error("no error")
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
		t.Errorf("a .git was made: %v", err)
	}
}
