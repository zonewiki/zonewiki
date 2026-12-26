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
	return besideGCFile(t, r, "gc.pid", age)
}

// besideGCFile: the file name in r's .git, as old as age.
func besideGCFile(t *testing.T, r Repo, name string, age time.Duration) string {
	t.Helper()
	path := filepath.Join(r.Dir, ".git", name)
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
// or of a time to come, which the error says; by maintenance.lock a
// maintenance alike. Where .git is a file it is the repository's own.
func TestAGCRunsByItsPidFile(t *testing.T) {
	r := repo(t)
	if err := r.gcRuns(); err != nil {
		t.Errorf("no gc: %v", err)
	}
	elsewhere := Repo{Dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(elsewhere.Dir, ".git"), []byte("gitdir: "+filepath.Join(r.Dir, ".git")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := elsewhere.gcRuns(); err != nil {
		t.Errorf("no gc, .git a file: %v", err)
	}
	for _, file := range []string{"gc.pid", "objects/maintenance.lock"} {
		for age, runs := range map[time.Duration]bool{0: true, 11 * time.Hour: true, 13 * time.Hour: false, -13 * time.Hour: true} {
			path := besideGCFile(t, r, file, age)
			for name, r := range map[string]Repo{"its folder": r, "a .git file": elsewhere} {
				err := r.gcRuns()
				if (err != nil) != runs || runs && !strings.Contains(err.Error(), file) {
					t.Errorf("%s, a %s %v old: %v, want one that runs: %v", name, file, age, err, runs)
				}
				if err != nil && strings.Contains(err.Error(), "in the future") != (age < 0) {
					t.Errorf("%s, a %s %v old: %v", name, file, age, err)
				}
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// besideGCUnnamed gives a pack the name another git's repack has it under
// until it is through (besideGCRenamed), its files' times age ago; it returns
// the function that takes them away, as that git does when it fails.
func besideGCUnnamed(t *testing.T, pack string, age time.Duration) (failed func()) {
	t.Helper()
	files, at := besideGCRenamed(t, pack, ".tmp-1-"+filepath.Base(pack)), time.Now().Add(-age)
	for _, f := range files {
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		for _, f := range files {
			if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
	}
}

// besideGCRenamed renames a pack to the file name to, its index and what else
// belongs to it along; it returns their paths then.
func besideGCRenamed(t *testing.T, pack, to string) []string {
	t.Helper()
	files, err := filepath.Glob(strings.TrimSuffix(pack, "pack") + "*")
	if err != nil || len(files) < 2 {
		t.Fatalf("the files of %s: %q, %v", pack, files, err)
	}
	for i, f := range files {
		files[i] = filepath.Join(filepath.Dir(f), strings.TrimSuffix(to, ".pack")+filepath.Ext(f))
		if err := os.Rename(f, files[i]); err != nil {
			t.Fatal(err)
		}
	}
	return files
}

// Regression: a commit by hand of many files started git's own maintenance,
// whose pack, not named yet, held them all; Prune took the loose copies away
// over it, that git failed for want of them and removed its pack, and the
// history was gone. A loose object stays beside such a pack, however old, and
// beside a maintenance, and where the packs can't be listed; beside a
// finished pack of git's loose-objects task (want "") it goes.
func TestAPruneBesideAnotherGitsPackKeepsTheLooseObjects(t *testing.T) {
	for _, c := range []struct {
		name, want string
		begin      func(t *testing.T, r Repo) (end func())
	}{
		{"a pack without its name", ".tmp-1-pack-", func(t *testing.T, r Repo) func() {
			return besideGCUnnamed(t, packsOf(t, r)[0], 0)
		}},
		{"one a killed git left", ".tmp-1-pack-", func(t *testing.T, r Repo) func() {
			return besideGCUnnamed(t, packsOf(t, r)[0], 30*24*time.Hour)
		}},
		{"a maintenance", "maintenance.lock", func(t *testing.T, r Repo) func() {
			lock := besideGCFile(t, r, "objects/maintenance.lock", 0)
			return func() { _ = os.Remove(lock) }
		}},
		{"a finished pack of git's loose-objects task", "", func(t *testing.T, r Repo) func() {
			pack := packsOf(t, r)[0]
			besideGCRenamed(t, pack, strings.Replace(filepath.Base(pack), "pack-", "loose-", 1))
			return func() {}
		}},
		{"packs that can't be listed", "can't be listed", func(t *testing.T, r Repo) func() {
			aside := r.packDir() + ".aside"
			if err := os.Rename(r.packDir(), aside); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(r.packDir(), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return func() { _ = os.Remove(r.packDir()); _ = os.Rename(aside, r.packDir()) }
		}},
	} {
		for _, gitFile := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, .git a file %v", c.name, gitFile), func(t *testing.T) {
				r := repo(t)
				commitFiles(t, r, Call{}, 0, 5)
				must(t, r, Call{}, "repack", "-q")
				pruner := r
				if gitFile {
					pruner.Dir = t.TempDir()
					if err := os.WriteFile(filepath.Join(pruner.Dir, ".git"), []byte("gitdir: "+filepath.Join(r.Dir, ".git")+"\n"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				before := pruneLooseFiles(r)
				end := c.begin(t, r)
				res := pruner.Prune(context.Background(), time.Minute)
				if refused := res.Code != 0; refused != (c.want != "") || !strings.Contains(res.Stderr, c.want) {
					t.Errorf("the prune: %+v, want one refused over %q (none: not refused)", res, c.want)
				}
				if after := pruneLooseFiles(r); before == 0 || c.want != "" && after != before || c.want == "" && after != 0 {
					t.Errorf("%d loose objects, before %d", after, before)
				}
				end()
				must(t, r, Call{}, "fsck", "--full")
				if res := pruner.Prune(context.Background(), time.Minute); res.Code != 0 {
					t.Errorf("a prune once the other git is through: %+v", res)
				}
			})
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
