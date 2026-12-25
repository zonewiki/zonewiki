package gitrepo

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	if res.Code != 0 || len(first.Old) != 2 {
		t.Fatalf("the first join: %+v, to drop %v", res, first)
	}
	other := repo(t)
	blob := must(t, other, Call{Input: "another git's\n"}, "hash-object", "-w", "--stdin")
	beside := t.TempDir()
	must(t, other, Call{Input: blob}, "pack-objects", "-q", filepath.Join(beside, "pack"))
	path := os.Getenv("PATH")
	joinAgainAfter(t, "pack-objects", fmt.Sprintf("cp %q/* %q/", beside, r.packDir()))
	old, res := r.Join(ctx, time.Minute, &sync.Mutex{})
	t.Setenv("PATH", path)
	if res.Code != 0 || len(old.Old) != 2 {
		t.Errorf("the second join: %+v, to drop %v; want the first two packs", res, old)
	}
	kept := strings.TrimSuffix(first.Old[0], ".pack")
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
	r.Drop(Joined{first.Old[:1], old.Made})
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
	if old, res := r.Join(context.Background(), time.Minute, &sync.Mutex{}); res.Code == 0 || len(old.Old) != 0 || !strings.Contains(res.Stderr, "can't be listed") {
		t.Errorf("the join: %+v, to drop %v", res, old)
	}
	if res := r.repackCruft(context.Background(), Call{Timeout: time.Minute}, "2000-01-01 00:00:00 +0000"); res.Code == 0 || !strings.Contains(res.Stderr, "can't be listed") {
		t.Errorf("the repack: %+v", res)
	}
	if r.TimeToJoin() {
		t.Error("time to join what can't be listed")
	}
}

// joinAgainAfter: a git first on PATH that runs the shell's words after the
// real git's run of command (a git command's name), then ends as that did.
func joinAgainAfter(t *testing.T, command, words string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\n%q \"$@\"\ncode=$?\ncase \" $* \" in *\" %s \"*) %s ;; esac\nexit $code\n", real, command, words)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A joined pack that isn't there under the name git says, or a name that is
// no pack's, stands for nothing: the join fails and names nothing to drop.
func TestAJoinedPackThatIsntThereDropsNothing(t *testing.T) {
	for name, id := range map[string]string{"the pack gone": strings.Repeat("ab", 20), "a word that is no id": "none"} {
		t.Run(name, func(t *testing.T) {
			r := joinAgainRepo(t)
			words := "echo " + id
			if id == "none" { // a file of that name is there
				words += fmt.Sprintf("; : > %q", filepath.Join(r.packDir(), "pack-none.pack"))
			}
			joinAgainAfter(t, "pack-objects", words)
			if old, res := r.Join(context.Background(), time.Minute, &sync.Mutex{}); res.Code == 0 || len(old.Old) != 0 || !strings.Contains(res.Stderr, "so nothing is removed") {
				t.Errorf("the join: %+v, to drop %v; want it failed", res, old)
			}
		})
	}
}

// A pack that can't be looked at once the new ones are written (a link to
// nowhere) ends the prune's repack there: its removing run, which might take
// a new pack for an old one, isn't begun.
func TestAPackUnseenAfterTheRepackRemovesNothing(t *testing.T) {
	r := joinAgainRepo(t)
	r.Sync = true
	commitFiles(t, r, Call{}, 6, 1)
	before := packsOf(t, r)
	runs := filepath.Join(t.TempDir(), "runs")
	joinAgainAfter(t, "repack", fmt.Sprintf("echo \"$*\" >> %q; ln -sf nowhere %q", runs, filepath.Join(r.packDir(), "pack-lost.pack")))
	if res := r.repackCruft(context.Background(), Call{Timeout: time.Minute}, "2000-01-01 00:00:00 +0000"); res.Code == 0 || !strings.Contains(res.Stderr, "a pack can't be looked at, so nothing is removed") {
		t.Errorf("the repack: %+v", res)
	}
	if ran, err := os.ReadFile(runs); err != nil || strings.Count(string(ran), "\n") != 1 || strings.Contains(string(ran), " -d") {
		t.Errorf("git's repacks: %q %v; want the one that removes nothing", ran, err)
	}
	after := packsOf(t, r)
	for _, p := range before {
		if !slices.Contains(after, p) {
			t.Errorf("%s is gone; there are %v", p, after)
		}
	}
	if len(after) < len(before)+2 { // the link, and a new one
		t.Errorf("no new pack beside the old ones: %v", after)
	}
}

// Where the packs' folder isn't there (none was made yet, or .git is a file
// that names the repository elsewhere) there are no packs, and no error.
func TestNoPacksFolderIsNoPacks(t *testing.T) {
	r := joinAgainRepo(t)
	if packs, _, err := r.joinable(); len(packs) != 2 || err != nil {
		t.Fatalf("the packs: %v %v, want two", packs, err)
	}
	elsewhere := Repo{Dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(elsewhere.Dir, ".git"), []byte("gitdir: "+filepath.Join(r.Dir, ".git")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]Repo{"no folder": {Dir: t.TempDir()}, "a .git file": elsewhere} {
		packs, err := r.packs()
		join, out, joinErr := r.joinable()
		if len(packs)+len(join)+len(out) != 0 || err != nil || joinErr != nil {
			t.Errorf("%s: %v %v; to join %v, left out %v, %v", name, packs, err, join, out, joinErr)
		}
	}
}
