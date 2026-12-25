package gitrepo

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// A pack with a .keep beside it only while the join's git runs (made after
// the packs were listed, gone before the Drop: a backup's, another git's) is
// joined as it was listed: git leaving it out by itself, it was dropped and
// its commits were gone.
func TestAPackKeptOnlyMeanwhileIsJoined(t *testing.T) {
	r := joinAgainRepo(t)
	packs := packsOf(t, r)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	keep, bin := strings.TrimSuffix(packs[0], ".pack")+".keep", t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\n: > %q\n%q \"$@\"\ncode=$?\nrm %q\nexit $code\n", keep, real, keep)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	old, res := r.Join(context.Background(), time.Minute, &sync.Mutex{})
	t.Setenv("PATH", path)
	if res.Code != 0 || len(old.Old) != 2 {
		t.Errorf("the join: %+v, to drop %v; want both packs", res, old)
	}
	r.Drop(old)
	if res := r.Run(context.Background(), Call{Timeout: time.Minute}, "fsck", "--full"); res.Code != 0 {
		t.Errorf("fsck: %s%s", res.Stderr, res.Stdout)
	}
}
