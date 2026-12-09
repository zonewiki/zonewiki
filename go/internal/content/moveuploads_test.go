package content

// The temp files a start takes away (DropStagedCopies): only those git
// doesn't track, however many.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A start that finds more temp-like files in the uploads folders than fit
// on git's command line still asks git which of them it tracks (in
// shares): before, ls-files failed ("argument list too long") and none
// was taken away.
func TestUntrackedOfMoreFilesThanACommandLineHolds(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testContent(t, nil)
	cn.Cfg.GitEnabled = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	tracked := filepath.Join(cn.Cfg.Data, "_assets", "kept.png")
	if err := os.MkdirAll(filepath.Dir(tracked), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tracked, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := cn.GitCommit("", "Tracked", tracked); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for i := range 30000 {
		paths = append(paths, filepath.Join(cn.Cfg.Data, "_assets", "."+strings.Repeat("u", 90)+".tmp-"+strconv.Itoa(i)))
	}
	left := cn.untracked(append(paths, tracked))
	if len(left) != len(paths) || left[0] != paths[0] || left[len(left)-1] != paths[len(paths)-1] {
		t.Errorf("%d of %d untracked left", len(left), len(paths))
	}
}
