package spacerepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
)

// packRepo: a space's repository with packs commits packed one by one and
// one more that isn't; every object is loose too. It syncs its packs.
func packRepo(t *testing.T, packs int) Repo {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "main")
	if _, err := MakeSpaceRepo(dir, "main", 1700000000, makeRepoRun(dir)); err != nil {
		t.Fatal(err)
	}
	for i := range packs + 1 {
		if i > 0 {
			makeRepoGit(t, dir, "repack", "-q")
		}
		packCommit(t, dir, i)
	}
	return Repo{Repo: gitrepo.Repo{Dir: dir, Sync: true}}
}

// packCommit: a commit of eight new pages, the i-th, in the repository at dir.
func packCommit(t *testing.T, dir string, i int) {
	t.Helper()
	for j := range 8 {
		name := fmt.Sprintf("p%d-%d.md", i, j)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat(name+"\n", 50)), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	makeRepoGit(t, dir, "add", "-A")
	makeRepoGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "Pages")
}

// packPaths: the packs of the repository at dir.
func packPaths(t *testing.T, dir string) []string {
	t.Helper()
	packs, err := filepath.Glob(filepath.Join(dir, ".git", "objects", "pack", "*.pack"))
	if err != nil {
		t.Fatal(err)
	}
	return packs
}

// packSteps is a repository's commit lock, and the log of what is done in
// its order: the lock taken and let go, each with the packs there and how
// much is loose, each git that writes or removes objects or the
// commit-graph, by its command, and each sync of the packs' folder.
type packSteps struct {
	sync.Mutex
	t     *testing.T
	r     Repo
	loose int
	file  string
}

// packStepsOf: r's steps from here to the test's end, the git command fails
// failing ("": none); synced says what a sync of the packs' folder does.
func packStepsOf(t *testing.T, r Repo, fails string, synced func() error) *packSteps {
	t.Helper()
	bin := t.TempDir()
	s := &packSteps{t: t, r: r, loose: r.LooseObjects(), file: filepath.Join(bin, "log")}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	script := fmt.Sprintf(`#!/bin/sh
for a; do case $a in repack|pack-objects|prune-packed|prune|commit-graph)
	echo "$a" >> '%s'
	[ "$a" = '%s' ] && { echo 'failing on purpose' >&2; exit 1; }
	break;; esac; done
exec '%s' "$@"
`, s.file, fails, real)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	plaintest.Set(t, &atomicfile.SyncFile, func(f *os.File) error {
		if !strings.HasSuffix(f.Name(), "/objects/pack") {
			return nil
		}
		s.say("sync")
		return synced()
	})
	return s
}

func (s *packSteps) say(step string) {
	f, err := os.OpenFile(s.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.WriteString(step + "\n")
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		s.t.Error(err)
	}
}

// state: the packs there, and how much of what was loose is.
func (s *packSteps) state() string {
	loose := fmt.Sprintf("%d of %d", s.r.LooseObjects(), s.loose)
	switch s.r.LooseObjects() {
	case s.loose:
		loose = "all"
	case 0:
		loose = "none"
	}
	return fmt.Sprintf("(%d, %s loose)", len(packPaths(s.t, s.r.Dir)), loose)
}

func (s *packSteps) Lock() {
	s.Mutex.Lock()
	s.say("lock " + s.state())
}

func (s *packSteps) Unlock() {
	s.say("unlock " + s.state())
	s.Mutex.Unlock()
}

// done: the steps so far.
func (s *packSteps) done() string {
	return strings.Join(strings.Split(strings.TrimSpace(plaintest.FileText(s.t, s.file)), "\n"), ", ")
}

func packSynced() error { return nil }

// A pack is due every PackEvery commits, one at a time: a commit beside one
// counts, and is not forgotten. Claim takes it where none runs.
func TestPackingOneAtATime(t *testing.T) {
	t.Parallel()
	var p Packing
	for i := range history.PackEvery - 1 {
		if p.Due() || p.Runs() {
			t.Fatalf("due after %d commits", i+1)
		}
	}
	if !p.Claim() || !p.Runs() || p.Claim() {
		t.Error("not to be claimed, or claimed twice")
	}
	if p.Due() {
		t.Error("due while one runs")
	}
	p.Done()
	if p.Runs() || !p.Due() || !p.Runs() || p.Commits != 0 {
		t.Errorf("after it ended: %d commits counted, running %v; want the next commit to start one", p.Commits, p.Runs())
	}
}

func TestLooseObjects(t *testing.T) {
	t.Parallel()
	r := packRepo(t, 0)
	if n := r.LooseObjects(); n < 10 { // eight pages, a tree and a commit
		t.Errorf("%d loose objects", n)
	}
	if n := usersIn(t.TempDir()).LooseObjects(); n != 0 {
		t.Errorf("%d where git doesn't say", n)
	}
}

// A pack is written and synced beside commits, and the loose objects go
// under the commit lock; a step that fails leaves them. Many packs are made
// one after it, by JoinPacks. With atLeast a repository of few loose objects
// and packs gets its commit-graph alone, where it has none.
func TestPackNowSteps(t *testing.T) {
	const packed = "repack, sync, lock (1, all loose), prune-packed, unlock (1, none loose), commit-graph"
	unsynced := func() error { return errors.New("the disk refuses") }
	for _, c := range []struct {
		name           string
		packs, atLeast int
		fails          string
		synced         func() error
		want, log      string
	}{
		{"packed", 0, 0, "", packSynced, packed, ""},
		{"many loose", 0, 5, "", packSynced, packed, ""},
		{"few loose", 0, 1000, "", packSynced, "commit-graph", ""},
		{"no pack written", 0, 0, "repack", packSynced, "repack, commit-graph", "failing on purpose"},
		{"unsynced", 0, 0, "", unsynced, "repack, sync, commit-graph", "can't be synced"},
		{"many packs", 5, 1000, "", packSynced, "repack, sync, lock (6, all loose), prune-packed, unlock (6, none loose), " +
			"lock (6, none loose), unlock (6, none loose), pack-objects, sync, " +
			"lock (7, none loose), prune-packed, unlock (1, none loose), commit-graph", ""},
		{"many packs, no join", 5, 0, "pack-objects", packSynced, "repack, sync, lock (6, all loose), prune-packed, unlock (6, none loose), " +
			"lock (6, none loose), unlock (6, none loose), pack-objects, commit-graph", "failing on purpose"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := packRepo(t, c.packs)
			s := packStepsOf(t, r, c.fails, c.synced)
			log := plaintest.StderrOf(t, func() { r.PackNow(c.atLeast, s) })
			if got := s.done(); got != c.want {
				t.Errorf("the steps: %s\nwant: %s", got, c.want)
			}
			if said := strings.Contains(log, "git: packing failed"); said != (c.log != "") || !strings.Contains(log, c.log) {
				t.Errorf("the log: %q, want %q in it", log, c.log)
			}
			if c.atLeast == 1000 && c.packs == 0 {
				if r.PackNow(c.atLeast, s); s.done() != c.want {
					t.Errorf("with its commit-graph written: %s", s.done())
				}
			}
			makeRepoGit(t, r.Dir, "fsck", "--full")
		})
	}
}

// A join lists the packs under the commit lock, writes and syncs its own
// beside commits, and drops the old ones and what is loose under the lock
// again, held from before the first goes to the end; a step that fails
// leaves them all. Nothing is removed where the pack is the one there was.
func TestJoinPacksSteps(t *testing.T) {
	const listed = "lock (2, all loose), unlock (2, all loose), pack-objects"
	for _, c := range []struct {
		name, fails string
		joined      bool // joined before, what is loose left
		synced      func(r Repo, before []string) error
		want        string
		ok          bool
	}{
		{"joined", "", false, nil, listed + ", sync, lock (3, all loose), prune-packed, unlock (1, none loose)", true},
		{"joined already", "", true, nil, "lock (1, all loose), unlock (1, all loose), pack-objects", true},
		{"no pack written", "pack-objects", false, nil, listed, false},
		{"unsynced", "", false, func(Repo, []string) error { return errors.New("the disk refuses") }, listed + ", sync", false},
		{"its index gone", "", false, func(r Repo, before []string) error {
			for _, p := range packPaths(t, r.Dir) {
				if !slices.Contains(before, p) {
					return os.Remove(strings.TrimSuffix(p, ".pack") + ".idx")
				}
			}
			return nil
		}, listed + ", sync, lock (3, all loose), unlock (3, all loose)", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := packRepo(t, 2)
			if c.joined {
				joined, res := r.Join(context.Background(), time.Minute, new(sync.Mutex))
				if res.Code != 0 || r.Drop(joined).Code != 0 {
					t.Fatalf("the join before: %+v", res)
				}
			}
			before := packPaths(t, r.Dir)
			s := packStepsOf(t, r, c.fails, func() error {
				if c.synced == nil {
					return nil
				}
				return c.synced(r, before)
			})
			if res := r.JoinPacks(s); (res.Code == 0) != c.ok {
				t.Errorf("%+v, want it to succeed: %v", res, c.ok)
			}
			if got := s.done(); got != c.want {
				t.Errorf("the steps: %s\nwant: %s", got, c.want)
			}
			makeRepoGit(t, r.Dir, "fsck", "--full")
		})
	}
}

// A prune has the commit lock from before its first git to after its last,
// the commit-graph's; a step that fails is no prune, and lets the lock go.
// No .git is nothing to prune; one that can't be looked at is a failure, and
// so is one that doesn't say whether it is left to its owner.
// What nothing reached for less than gitrepo.PruneAfter stays.
func TestPruneNowSteps(t *testing.T) {
	for _, c := range []struct {
		name, fails, git string // git: what became of .git
		ok, gone         bool   // gone: the old object is
		log              string
	}{
		{"pruned", "", "", true, true, "git: pruned 1 objects"},
		{"not pruned", "prune", "", false, false, "isn't pruned, or only in part"},
		{"no commit-graph", "commit-graph", "", false, true, "rewriting the commit-graph after the prune failed"},
		{"no .git", "", "gone", true, false, ""},
		{"an unreadable .git", "", "unreadable", false, false, "isn't pruned (the next start tries again)"},
		{"not told whether it is left alone", "", "config", false, false, "(extensions.preciousObjects) can't be told"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := packRepo(t, 1)
			blob := func(text string) string {
				return strings.TrimSpace(r.RunGitIn(time.Minute, text, "hash-object", "-w", "--stdin").Stdout)
			}
			old, young := blob("nothing reaches this\n"), blob("nor this, since today\n")
			then := time.Now().Add(-gitrepo.PruneAfter - 7*24*time.Hour)
			git := filepath.Join(r.Dir, ".git")
			if err := os.Chtimes(filepath.Join(git, "objects", old[:2], old[2:]), then, then); err != nil {
				t.Fatal(err)
			}
			s := packStepsOf(t, r, c.fails, packSynced)
			at := git // where its objects are
			var err error
			switch c.git {
			case "config":
				err = os.WriteFile(filepath.Join(git, "config"), []byte("[extensions\n"), 0o666)
			case "gone", "unreadable":
				at = git + "-away"
				err = os.Rename(git, at)
			}
			if c.git == "unreadable" {
				err = errors.Join(err, os.Symlink(filepath.Join(r.Dir, "nowhere"), git))
			}
			if err != nil {
				t.Fatal(err)
			}
			var ok bool
			log := plaintest.StderrOf(t, func() { ok = r.PruneNow(time.Now(), s) })
			if ok != c.ok || !strings.Contains(log, c.log) {
				t.Errorf("pruned %v, want %v; the log: %q, want %q in it", ok, c.ok, log, c.log)
			}
			steps := s.done()
			if c.git != "" {
				if steps != "" {
					t.Errorf("the steps: %s, want none", steps)
				}
				if _, err := os.Stat(filepath.Join(at, "objects", old[:2], old[2:])); err != nil {
					t.Errorf("the old object: %v", err)
				}
				return
			}
			inside, locked := strings.CutPrefix(steps, "lock (1, all loose), ")
			inside, freed := strings.CutSuffix(inside[:strings.LastIndex(inside, " (")+1], ", unlock ")
			if !locked || !freed || strings.Contains(inside, "lock") || !strings.Contains(inside, "prune") {
				t.Errorf("the steps: %s, want every git under one lock", steps)
			}
			if c.ok && !strings.HasSuffix(inside, "commit-graph") {
				t.Errorf("the steps: %s, want the commit-graph's git last", steps)
			}
			if gone := r.RunGit("cat-file", "-e", old).Code != 0; gone != c.gone {
				t.Errorf("the old object gone: %v, want %v", gone, c.gone)
			}
			if young == "" || r.RunGit("cat-file", "-e", young).Code != 0 {
				t.Errorf("the young object %q is gone", young)
			}
		})
	}
}

// A repository whose .git is a file, a person's worktree, is neither packed
// nor pruned, nor given a commit-graph, nothing is said of it, and it holds
// up no mark of the start's prune; nor does one whose owner forbids git to
// remove objects. Where it can't be told, that is said, and
// it does. Not in parallel: it reads the log.
func TestAWorktreeIsLeftToItsOwner(t *testing.T) {
	whole := packRepo(t, 6)
	side := filepath.Join(t.TempDir(), "side")
	makeRepoGit(t, whole.Dir, "worktree", "add", "-q", side)
	r := Repo{Repo: gitrepo.Repo{Dir: side, Sync: true}}
	packs, loose := packPaths(t, whole.Dir), whole.LooseObjects()
	said := plaintest.StderrOf(t, func() {
		r.PackNow(0, &sync.Mutex{})
		r.PackNow(1, &sync.Mutex{})
		if !r.PruneNow(time.Now().Add(2*gitrepo.PruneAfter), &sync.Mutex{}) {
			t.Error("it holds up the prune's mark")
		}
	})
	if after := packPaths(t, whole.Dir); said != "" || !slices.Equal(after, packs) || whole.LooseObjects() != loose || whole.HasGraph() {
		t.Errorf("said %q; packs %q, before %q; %d loose, before %d; a graph: %v", said, after, packs, whole.LooseObjects(), loose, whole.HasGraph())
	}
	makeRepoGit(t, whole.Dir, "config", "extensions.preciousObjects", "true")
	said = plaintest.StderrOf(t, func() {
		whole.PackNow(0, &sync.Mutex{})
		if !whole.PruneNow(time.Now().Add(2*gitrepo.PruneAfter), &sync.Mutex{}) {
			t.Error("precious objects hold up the prune's mark")
		}
	})
	if after := packPaths(t, whole.Dir); said != "" || !slices.Equal(after, packs) || whole.LooseObjects() != loose {
		t.Errorf("precious objects: said %q; packs %q, before %q", said, after, packs)
	}
	gone := Repo{Repo: gitrepo.Repo{Dir: t.TempDir()}}
	if said := plaintest.StderrOf(t, func() { gone.PackNow(0, &sync.Mutex{}) }); !strings.Contains(said, "can't be told") {
		t.Errorf("no .git: said %q", said)
	}
}
