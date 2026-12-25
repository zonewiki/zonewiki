package store

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// JoinPacks beside another git's gc: one there already has no join begun, no
// pack written; one that came while the join wrote its pack has nothing
// removed, neither the old packs nor the loose copies, and is said.
func TestJoinPacksBesideAGC(t *testing.T) {
	st, main, _, _ := cloneStore(t)
	d := main.dir()
	cloneGit(t, d, "repack", "-q")
	if err := cloneBesideCommit(st, main, 0); err != nil {
		t.Fatal(err)
	}
	cloneGit(t, d, "repack", "-q")
	if err := cloneBesideCommit(st, main, 1); err != nil {
		t.Fatal(err)
	}
	packs := func() []string {
		found, err := filepath.Glob(filepath.Join(d, ".git/objects/pack/pack-*.pack"))
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	before, loose := packs(), main.looseObjects()
	pid := filepath.Join(d, ".git", "gc.pid")
	refused := func(when string, want int) {
		t.Helper()
		if res := st.JoinPacks(main.gitRepo()); res.Code == 0 || !strings.Contains(res.Stderr, pid) {
			t.Errorf("%s: %+v", when, res)
		}
		after := packs()
		for _, p := range before {
			if !slices.Contains(after, p) {
				t.Errorf("%s: %s removed", when, p)
			}
		}
		if len(after) != want || main.looseObjects() != loose {
			t.Errorf("%s: %d packs, want %d; %d loose objects, before %d", when, len(after), want, main.looseObjects(), loose)
		}
	}
	if err := os.WriteFile(pid, []byte("1 elsewhere"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused("a gc before the join", len(before))
	if err := os.Remove(pid); err != nil {
		t.Fatal(err)
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" pack-objects \"*) echo 1 elsewhere > '%s' ;; esac\nexec '%s' \"$@\"\n", pid, real)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	refused("a gc since the join began", len(before)+1)
}
