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

// besideGCJoined: a repository whose largest pack is packed loosely (no
// differences between a file's versions), as an imported one's may be, with
// a small pack beside it, and its Join, not dropped yet: the joined pack is
// smaller than the largest old one, which a gc that keeps the largest pack
// then keeps instead.
func besideGCJoined(t *testing.T) (Repo, Joined) {
	t.Helper()
	r := repo(t)
	var text strings.Builder
	for i := range 400 {
		fmt.Fprintf(&text, "line %d of a page, %d\n", i, i*i*7919)
	}
	for i := range 12 {
		if err := os.WriteFile(filepath.Join(r.Dir, "page.txt"), []byte(fmt.Sprintf("version %d\n%s", i, text.String())), 0o666); err != nil {
			t.Fatal(err)
		}
		commitFiles(t, r, Call{}, i, 1)
	}
	must(t, r, Call{}, "repack", "-a", "-d", "-f", "-q", "--window=0")
	loosely := packsOf(t, r)
	commitFiles(t, r, Call{}, 100, 2)
	must(t, r, Call{}, "repack", "-q")
	must(t, r, Call{}, "prune-packed")
	joined, res := r.Join(context.Background(), time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(loosely) != 1 || len(joined.Old) != 2 || len(joined.Made) != 1 {
		t.Fatalf("the join: %+v, %+v; packed loosely %q", res, joined, loosely)
	}
	old, err := os.Stat(loosely[0])
	if err != nil {
		t.Fatal(err)
	}
	if made, err := os.Stat(joined.Made[0]); err != nil || made.Size() >= old.Size() {
		t.Fatalf("the joined pack isn't smaller than the largest (%v): the test shows nothing", err)
	}
	return r, joined
}

// besideGCWhole: every object of r's history is there.
func besideGCWhole(t *testing.T, r Repo) {
	t.Helper()
	if res := r.Run(context.Background(), Call{Timeout: time.Minute}, "rev-list", "--objects", "--all"); res.Code != 0 {
		t.Errorf("the history isn't whole: %s", res.Stderr)
	}
}

// besideGCPid: a gc.pid in r's .git, as old as age.
func besideGCPid(t *testing.T, r Repo, age time.Duration) string {
	t.Helper()
	path := filepath.Join(r.Dir, ".git", "gc.pid")
	if err := os.WriteFile(path, []byte("1 elsewhere"), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	return path
}

// A gc that ran whole between a join and its Drop, kept the largest old pack
// and removed the joined one: the Drop removes nothing, or the history is gone.
func TestADropAfterAGCThatTookTheJoinedPackRemovesNothing(t *testing.T) {
	r, joined := besideGCJoined(t)
	must(t, r, Call{}, "gc", "-q", "--keep-largest-pack")
	left := packsOf(t, r)
	if slices.Contains(left, joined.Made[0]) {
		t.Fatal("the gc kept the joined pack: the test shows nothing")
	}
	if res := r.Drop(joined); res.Code == 0 || !strings.Contains(res.Stderr, "isn't there whole") {
		t.Errorf("the drop: %+v", res)
	}
	if got := packsOf(t, r); !slices.Equal(got, left) {
		t.Errorf("the packs: %q, before the drop %q", got, left)
	}
	besideGCWhole(t, r)
}

// The same gc still running at the Drop, its new pack written without what
// the largest old one holds and the joined pack not removed yet: nothing is
// dropped, and the history is whole when the gc is through. Its git is one
// on the exec path that waits after pack-objects.
func TestADropBesideARunningGCRemovesNothing(t *testing.T) {
	r, joined := besideGCJoined(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	core := strings.TrimSpace(must(t, r, Call{}, "--exec-path"))
	commands, err := os.ReadDir(core)
	if err != nil {
		t.Fatal(err)
	}
	dir, at := t.TempDir(), t.TempDir()
	for _, c := range commands {
		if c.Name() != "git" {
			if err := os.Symlink(filepath.Join(core, c.Name()), filepath.Join(dir, c.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	written, proceed := filepath.Join(at, "written"), filepath.Join(at, "go")
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" pack-objects \"*) ;; *) exec '%s' \"$@\" ;; esac\n'%s' \"$@\"\ncode=$?\n: > '%s'\nwhile [ ! -e '%s' ]; do sleep 0.02; done\nexit $code\n", real, real, written, proceed)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	done := make(chan Result, 1)
	go func() {
		done <- r.Run(context.Background(), Call{Timeout: time.Minute, Env: []string{"GIT_EXEC_PATH=" + dir}}, "gc", "-q", "--keep-largest-pack", "--no-cruft")
	}()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(written); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the gc never wrote its pack")
		}
	}
	res := r.Drop(joined)
	if err := os.WriteFile(proceed, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if res.Code == 0 || !strings.Contains(res.Stderr, filepath.Join(r.Dir, ".git", "gc.pid")) {
		t.Errorf("the drop: %+v", res)
	}
	if res := <-done; res.Code != 0 {
		t.Errorf("the gc: %+v", res)
	}
	if slices.Contains(packsOf(t, r), joined.Made[0]) {
		t.Error("the gc kept the joined pack: the test shows nothing")
	}
	besideGCWhole(t, r)
}

// A joined pack of which only the .pack is left stands for nothing: git
// doesn't read it.
func TestADropNeedsTheJoinedPacksIndex(t *testing.T) {
	r, joined := besideGCJoined(t)
	if err := os.Remove(strings.TrimSuffix(joined.Made[0], ".pack") + ".idx"); err != nil {
		t.Fatal(err)
	}
	if res := r.Drop(joined); res.Code == 0 || !strings.Contains(res.Stderr, ".idx") {
		t.Errorf("the drop: %+v", res)
	}
	besideGCWhole(t, r)
}

// By gc.pid a gc runs as git gc has it: one there not older than 12 hours,
// or of a time to come, which the error says. Where .git is a file it is the repository's own.
func TestAGCRunsByItsPidFile(t *testing.T) {
	r := repo(t)
	if err := r.gcRuns(); err != nil {
		t.Errorf("no gc.pid: %v", err)
	}
	elsewhere := Repo{Dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(elsewhere.Dir, ".git"), []byte("gitdir: "+filepath.Join(r.Dir, ".git")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := elsewhere.gcRuns(); err != nil {
		t.Errorf("no gc.pid, .git a file: %v", err)
	}
	for age, runs := range map[time.Duration]bool{0: true, 11 * time.Hour: true, 13 * time.Hour: false, -13 * time.Hour: true} {
		besideGCPid(t, r, age)
		for name, r := range map[string]Repo{"its folder": r, "a .git file": elsewhere} {
			if err := r.gcRuns(); (err != nil) != runs || runs && !strings.Contains(err.Error(), "gc.pid") {
				t.Errorf("%s, a gc.pid %v old: %v, want one that runs: %v", name, age, err, runs)
			}
			if err := r.gcRuns(); err != nil && strings.Contains(err.Error(), "in the future") != (age < 0) {
				t.Errorf("%s, a gc.pid %v old: %v", name, age, err)
			}
		}
	}
}

// Where it can't be told whether a gc runs, nothing is removed: a .git that
// can't be looked into (a link to itself, which root can't pass either; a
// folder without its mode, where modes hold), or a .git file that names no
// repository.
func TestAGCThatCantBeToldRuns(t *testing.T) {
	loop := Repo{Dir: t.TempDir()}
	git := filepath.Join(loop.Dir, ".git")
	if err := os.Symlink(git, git); err != nil {
		t.Fatal(err)
	}
	nowhere := Repo{Dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(nowhere.Dir, ".git"), []byte("gitdir: nowhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]Repo{"a loop": loop, "names nowhere": nowhere} {
		if err := r.gcRuns(); err == nil || !strings.Contains(err.Error(), "can't be told") {
			t.Errorf("%s: %v", name, err)
		}
	}
	t.Run("no mode", func(t *testing.T) {
		if !modetest.FolderModeHolds(t) {
			t.Skip("this process looks into a folder past its mode")
		}
		r, joined := besideGCJoined(t)
		besideGCPid(t, r, 0)
		git := filepath.Join(r.Dir, ".git")
		t.Cleanup(func() { _ = os.Chmod(git, 0o755) })
		if err := os.Chmod(git, 0); err != nil {
			t.Fatal(err)
		}
		res := r.Drop(joined)
		if err := os.Chmod(git, 0o755); err != nil {
			t.Fatal(err)
		}
		if res.Code == 0 || !strings.Contains(res.Stderr, "can't be told") || len(packsOf(t, r)) != 3 {
			t.Errorf("the drop: %+v, packs left %q", res, packsOf(t, r))
		}
	})
}

// The start's prune removes no pack beside a gc, synced or not, and leaves
// what that gc is writing; its gc.pid left behind long ago stops nothing.
// One there already has no pack written either, which every start would do
// again; one that came while the new packs were synced is seen too.
func TestAPruneBesideAGCRemovesNothing(t *testing.T) {
	for _, sync := range []bool{false, true} {
		t.Run(fmt.Sprintf("sync %v", sync), func(t *testing.T) {
			r := pruneRepo(t)
			must(t, r, Call{}, "repack", "-q")
			commitFiles(t, r, Call{}, 100, 2) // loose, so that a repack's pack is a new one
			old := pruneLoose(t, r, "old loose\n")
			pruneAgeAll(t, r)
			r.Sync = sync
			pruneSyncSeen(t, r, func() error { return nil })
			besideGCPid(t, r, 0)
			writing := filepath.Join(r.packDir(), "tmp_pack_gc")
			if err := os.WriteFile(writing, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			later := time.Now().Add(time.Minute) // written while the prune runs
			if err := os.Chtimes(writing, later, later); err != nil {
				t.Fatal(err)
			}
			before := packsOf(t, r)
			if _, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now()); res.Code == 0 || !strings.Contains(res.Stderr, "gc.pid") {
				t.Errorf("beside a gc: %+v", res)
			}
			after := packsOf(t, r)
			for _, p := range before {
				if !slices.Contains(after, p) {
					t.Errorf("%s removed", p)
				}
			}
			if len(after) != len(before) {
				t.Errorf("%d packs, before %d: it repacked for nothing", len(after), len(before))
			}
			if sync {
				if err := os.Remove(filepath.Join(r.Dir, ".git", "gc.pid")); err != nil {
					t.Fatal(err)
				}
				pruneSyncSeen(t, r, func() error { besideGCPid(t, r, 0); return nil })
				if _, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now()); res.Code == 0 || !strings.Contains(res.Stderr, "gc.pid") {
					t.Errorf("a gc since the new packs were written: %+v", res)
				}
				if after := packsOf(t, r); !slices.Contains(after, before[0]) || len(after) == len(before) {
					t.Errorf("a gc since the new packs were written: packs %q, before %q", after, before)
				}
				pruneSyncSeen(t, r, func() error { return nil })
			}
			if _, err := os.Stat(writing); err != nil || !pruneHas(r, old) {
				t.Errorf("the gc's temp file: %v; the old object there: %v", err, pruneHas(r, old))
			}
			besideGCPid(t, r, 13*time.Hour)
			if _, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now()); res.Code != 0 || pruneHas(r, old) {
				t.Errorf("a gc.pid left behind: %+v, the old object there: %v", res, pruneHas(r, old))
			}
		})
	}
}
