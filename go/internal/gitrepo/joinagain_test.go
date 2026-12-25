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
	"zonewiki/internal/modetest"
)

// joinAgainRepo: a repository whose history is in two packs alone, no loose
// copy of anything.
func joinAgainRepo(t *testing.T) Repo {
	t.Helper()
	r := repo(t)
	for first := 0; first < 6; first += 3 {
		commitFiles(t, r, Call{}, first, 3)
		must(t, r, Call{}, "repack", "-q")
	}
	must(t, r, Call{}, "prune-packed")
	return r
}

// A join stopped before its Drop, joined again with nothing new: git writes
// the joined pack under the name it has already, and it isn't among those to
// drop, also where another git put a pack beside it as the join ran. The
// history is whole after the Drop, which leaves a pack kept by hand since.
func TestAJoinAgainNeverDropsItsOwnPack(t *testing.T) {
	r := joinAgainRepo(t)
	ctx := context.Background()
	first, res := r.Join(ctx, time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(first) != 2 {
		t.Fatalf("the first join: %+v, to drop %v", res, first)
	}
	other := repo(t)
	blob := must(t, other, Call{Input: "another git's\n"}, "hash-object", "-w", "--stdin")
	beside := t.TempDir()
	must(t, other, Call{Input: blob}, "pack-objects", "-q", filepath.Join(beside, "pack"))
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\n%q \"$@\"\ncode=$?\ncase \" $* \" in *\" pack-objects \"*) cp %q/* %q/ ;; esac\nexit $code\n", real, beside, r.packDir())
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	old, res := r.Join(ctx, time.Minute, &sync.Mutex{})
	t.Setenv("PATH", path)
	if res.Code != 0 || len(old) != 2 {
		t.Errorf("the second join: %+v, to drop %v; want the first two packs", res, old)
	}
	kept := strings.TrimSuffix(first[0], ".pack")
	if err := os.WriteFile(kept+".keep", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r.Drop(old)
	if _, err := os.Stat(kept + ".pack"); err != nil {
		t.Errorf("a pack kept by hand: %v", err)
	}
	if err := os.Remove(kept + ".keep"); err != nil {
		t.Fatal(err)
	}
	r.Drop(first[:1])
	if res := r.Run(ctx, Call{Timeout: time.Minute}, "fsck", "--full", "--strict"); res.Code != 0 {
		t.Errorf("fsck: %s%s", res.Stderr, res.Stdout)
	}
	if res := r.Run(ctx, Call{Timeout: time.Minute}, "log", "--format=%s", "-p"); res.Code != 0 || strings.Count(res.Stdout, "Files from") != 2 || !strings.Contains(res.Stdout, "+file 5") {
		t.Errorf("log: %+v", res)
	}
}

// Packs that can't be listed (where modes hold) are not none: a join fails
// and names nothing to drop, and a repack that would remove some isn't run.
func TestPacksThatCantBeListedAreNotJoined(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process lists a folder past its mode")
	}
	r := joinAgainRepo(t)
	r.Sync = true
	commitFiles(t, r, Call{}, 6, 1)
	t.Cleanup(func() { _ = os.Chmod(r.packDir(), 0o755) })
	if err := os.Chmod(r.packDir(), 0o333); err != nil {
		t.Fatal(err)
	}
	if old, res := r.Join(context.Background(), time.Minute, &sync.Mutex{}); res.Code == 0 || len(old) != 0 || !strings.Contains(res.Stderr, "can't be listed") {
		t.Errorf("the join: %+v, to drop %v", res, old)
	}
	if res := r.repackCruft(context.Background(), Call{Timeout: time.Minute}, "2000-01-01 00:00:00 +0000"); res.Code == 0 || !strings.Contains(res.Stderr, "can't be listed") {
		t.Errorf("the repack: %+v", res)
	}
	if r.TimeToJoin() {
		t.Error("time to join what can't be listed")
	}
}
