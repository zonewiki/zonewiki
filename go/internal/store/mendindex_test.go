package store

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// A start mends the damaged index of one space (gitrepo's MendIndex) and
// says so once in the log, beside the old lock the same stop left: the next save there is recorded, a hand edit
// stays uncommitted, and the space beside it is untouched.
func TestStartMendsADamagedIndex(t *testing.T) {
	st, main, dev := perRepoStore(t, true)
	index := func(r *repo) string { return filepath.Join(r.dir(), ".git", "index") }
	if err := os.WriteFile(index(main), nil, 0o666); err != nil { // as a power cut leaves it
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(main.dir(), "index.md"), []byte("# by hand\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	lock, old := index(main)+".lock", time.Now().Add(-2*time.Minute)
	if err := os.WriteFile(lock, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	beside, err := os.ReadFile(index(dev))
	if err != nil {
		t.Fatal(err)
	}
	log := finishStderr(t, func() {
		if err := st.GitSetup(); err != nil { // the next start
			t.Error(err)
		}
	})
	if strings.Count(log, "built git's index") != 1 || !strings.Contains(log, "built git's index "+index(main)+" anew") {
		t.Errorf("the log: %s", log)
	}
	if now, err := os.ReadFile(index(dev)); err != nil || !bytes.Equal(now, beside) {
		t.Errorf("dev's index changed (%v)", err)
	}
	text := "# next\n"
	for _, r := range []*repo{main, dev} {
		if _, err := perRepoLand(st, r, storage.Landing{Message: "m", Writes: []storage.Write{{Rel: "next.md", Text: &text}}}); err != nil {
			t.Errorf("the next save in %s: %v", r.key, err)
		}
	}
	if res := main.RunGit("show", "--name-status", "--format=", "HEAD"); res.Stdout != "A\tnext.md\n" {
		t.Errorf("the save's commit holds %q %s", res.Stdout, res.Stderr)
	}
	if res := main.RunGit("status", "--porcelain"); res.Stdout != " M index.md\n" {
		t.Errorf("uncommitted: %q %s", res.Stdout, res.Stderr)
	}
}
