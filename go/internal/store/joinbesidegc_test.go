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

// joinBesideCommit: a commit on main's branch of a new file i, as the
// wiki commits (under CommitMu), and every tenth a blob no commit takes.
func joinBesideCommit(t *testing.T, st *Store, main *repo, i int) {
	t.Helper()
	st.CommitMu.Lock()
	defer st.CommitMu.Unlock()
	name := fmt.Sprintf("beside%d.md", i)
	if err := os.WriteFile(filepath.Join(main.dir(), name), []byte(strings.Repeat(name+"\n", 50)), 0o666); err != nil {
		t.Fatal(err)
	}
	cloneGit(t, main.dir(), "add", name)
	cloneGit(t, main.dir(), "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", name)
	if i%10 == 9 {
		cloneGit(t, main.dir(), "hash-object", "-w", ".git/HEAD")
	}
}

// JoinPacks beside another git's gc: one there already has no join begun, no
// pack written; one that came while the join wrote its pack has nothing
// removed, neither the old packs nor the loose copies, and is said.
func TestJoinPacksBesideAGC(t *testing.T) {
	st, main := cloneStore(t)
	d := main.dir()
	cloneGit(t, d, "repack", "-q")
	joinBesideCommit(t, st, main, 0)
	cloneGit(t, d, "repack", "-q")
	joinBesideCommit(t, st, main, 1)
	packs := func() []string {
		found, err := filepath.Glob(filepath.Join(d, ".git/objects/pack/pack-*.pack"))
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	before, loose := packs(), (Repo{main.gitRepo()}).LooseObjects()
	pid := filepath.Join(d, ".git", "gc.pid")
	refused := func(when string, want int) {
		t.Helper()
		if res := (Repo{main.gitRepo()}.JoinPacks(&st.CommitMu)); res.Code == 0 || !strings.Contains(res.Stderr, pid) {
			t.Errorf("%s: %+v", when, res)
		}
		after := packs()
		for _, p := range before {
			if !slices.Contains(after, p) {
				t.Errorf("%s: %s removed", when, p)
			}
		}
		if len(after) != want || (Repo{main.gitRepo()}).LooseObjects() != loose {
			t.Errorf("%s: %d packs, want %d; %d loose objects, before %d", when, len(after), want, (Repo{main.gitRepo()}).LooseObjects(), loose)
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

// A pack a killed git left before it had its name keeps the loose objects
// where they are, and holds up no join: that takes its objects in, and the
// loose ones go then.
func TestPackBesideAPackAKilledGitLeft(t *testing.T) {
	t.Parallel()
	st, main := cloneStore(t)
	d := main.dir()
	cloneGit(t, d, "repack", "-q")
	files, err := filepath.Glob(filepath.Join(d, ".git/objects/pack/pack-*"))
	if err != nil || len(files) < 2 {
		t.Fatalf("the pack: %q, %v", files, err)
	}
	for _, f := range files {
		if err := os.Rename(f, filepath.Join(filepath.Dir(f), ".tmp-1-"+filepath.Base(f))); err != nil {
			t.Fatal(err)
		}
	}
	loose := (Repo{main.gitRepo()}).LooseObjects()
	main.packNow(0)
	if after := (Repo{main.gitRepo()}).LooseObjects(); loose == 0 || after != loose {
		t.Errorf("beside it: %d loose objects, before %d", after, loose)
	}
	for i := 0; !main.gitRepo().TimeToJoin(); i++ {
		joinBesideCommit(t, st, main, i)
		cloneGit(t, d, "repack", "-q")
	}
	main.packNow(0)
	packs, err := filepath.Glob(filepath.Join(d, ".git/objects/pack/*.pack"))
	if left, unnamed := (Repo{main.gitRepo()}).LooseObjects(), slices.ContainsFunc(packs, func(p string) bool { return strings.HasPrefix(filepath.Base(p), ".tmp-") }); err != nil || left != 0 || len(packs) != 1 || unnamed {
		t.Errorf("after the join: %d loose objects, packs %q, %v", left, packs, err)
	}
	cloneGit(t, d, "fsck", "--full")
}
