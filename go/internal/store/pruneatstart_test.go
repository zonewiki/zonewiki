package store

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/people"
)

// pruneAtStartStore: a wiki's store with git, a commit of 40 pages (42 objects), its
// folder's lock taken when locked, and the id of a blob nothing reaches,
// three weeks old.
func pruneAtStartStore(t *testing.T, locked bool) (st *Store, old string) {
	t.Helper()
	st = gitStoreRepo(t)
	if locked {
		if err := st.TakeFolderLock(); err != nil {
			t.Skip("no folder lock here:", err)
		}
		t.Cleanup(func() { st.folderLock.Close() })
	}
	var paths []string
	for i := range 40 {
		paths = append(paths, filepath.Join(st.Cfg.Data, "main", fmt.Sprintf("p%d.md", i)))
		if err := os.WriteFile(paths[i], fmt.Appendf(nil, "# Page %d\n", i), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	commitFiles(t, st, "", "Pages", paths...)
	old = strings.TrimSpace(gitStoreMain(st).gitRepo().RunGitIn(time.Minute, "nothing reaches this\n", "hash-object", "-w", "--stdin").Stdout)
	then := time.Now().Add(-gitrepo.PruneAfter - 7*24*time.Hour)
	if err := os.Chtimes(filepath.Join(st.Cfg.Data, "main", ".git", "objects", old[:2], old[2:]), then, then); err != nil {
		t.Fatal(err)
	}
	return st, old
}

// pruneAtStartMark: the path of st's prune mark.
func pruneAtStartMark(st *Store) string {
	return filepath.Join(st.Cfg.Data, people.StateDirName, prunedFileName)
}

// The start's prune runs only where Zonewiki holds the folder's lock, and
// only when it is due: no mark, one that can't be read, one in the future
// or one older than PruneAfter. Where it ran it writes its mark, now.
func TestPruneAtStartOnlyWhenDueAndLocked(t *testing.T) {
	t.Parallel()
	now := time.Now()
	stamp := func(d time.Duration) string { return strconv.FormatInt(now.Add(d).Unix(), 10) + "\n" }
	cases := map[string]struct {
		locked bool
		mark   string // "-": none
		pruned bool
	}{
		"without the lock":     {false, "-", false},
		"no mark":              {true, "-", true},
		"a mark of yesterday":  {true, stamp(-24 * time.Hour), false},
		"a mark three weeks":   {true, stamp(-3 * 7 * 24 * time.Hour), true},
		"a mark in the future": {true, stamp(24 * time.Hour), true},
		"a garbled mark":       {true, "soon\n", true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st, old := pruneAtStartStore(t, c.locked)
			clock(t, st, now)
			if c.mark != "-" {
				if err := os.WriteFile(pruneAtStartMark(st), []byte(c.mark), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			st.pruneAtStart(takeFolderAllRepos(t, st), true)
			if gone := gitStoreMain(st).RunGit("cat-file", "-e", old).Code != 0; gone != c.pruned {
				t.Errorf("the old blob taken away: %v, want %v", gone, c.pruned)
			}
			mark, _ := os.ReadFile(pruneAtStartMark(st))
			if want := map[bool]string{true: stamp(0), false: c.mark}[c.pruned]; string(mark) != strings.TrimPrefix(want, "-") {
				t.Errorf("mark %q, want %q", mark, want)
			}
		})
	}
}

// A prune that fails (here at a ref naming what isn't there) removes
// nothing and writes no mark, so the next start tries again.
func TestPruneAtStartWritesNoMarkWhenItFails(t *testing.T) {
	st, old := pruneAtStartStore(t, true)
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "main", ".git", "refs", "heads", "broken"), []byte(strings.Repeat("1", 40)+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	st.pruneAtStart(takeFolderAllRepos(t, st), true)
	if gitStoreMain(st).RunGit("cat-file", "-e", old).Code != 0 {
		t.Error("the old blob is gone")
	}
	// The store after it is pruned all the same, and the mark still not written.
	other, stale := pruneAtStartStore(t, true)
	log := finishStderr(t, func() { st.pruneAtStart([]*repo{gitStoreMain(st), gitStoreMain(other)}, true) })
	if gitStoreMain(other).RunGit("cat-file", "-e", stale).Code == 0 {
		t.Errorf("the store after the one that failed isn't pruned: %s", log)
	}
	if _, err := os.Stat(pruneAtStartMark(st)); !os.IsNotExist(err) {
		t.Errorf("a mark after a failed prune: %v", err)
	}
}

// A git prune that fails comes after the old packs are removed: the log
// doesn't say that nothing was.
func TestPruneAtStartSaysAPruneCutShortIsInPart(t *testing.T) {
	st, _ := pruneAtStartStore(t, true)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" prune --expire=\"*) echo cut short >&2; exit 1 ;; esac\nexec %q \"$@\"\n", real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	log := finishStderr(t, func() { st.pruneAtStart(takeFolderAllRepos(t, st), true) })
	if !strings.Contains(log, "cut short") || !strings.Contains(log, "or only in part") || strings.Contains(log, "nothing was removed") {
		t.Errorf("the log: %s", log)
	}
}

// The prune holds the commit lock from before its repack to its end: a
// landing begun while git repacks (held there a moment by a git on the
// PATH that says when it starts) commits only after the prune's last git.
func TestPruneAtStartHoldsTheCommitLock(t *testing.T) {
	st, _ := pruneAtStartStore(t, true)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
for a; do case $a in repack|prune|commit|commit-graph) w=$a;; esac; done
[ "$w" = repack ] && { touch %[1]s/started; sleep 0.3; }
%[2]q "$@"; c=$?
[ -n "$w" ] && echo "$w" >> %[1]s/log
exit $c
`, dir, real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	done := make(chan struct{})
	rs := takeFolderAllRepos(t, st)
	go func() { st.pruneAtStart(rs, true); close(done) }()
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
			break
		}
		if time.Since(start) > time.Minute {
			t.Fatal("the prune's repack never started")
		}
	}
	writePage(t, st, "main/during.md")
	commitFiles(t, st, "", "During", filepath.Join(st.Cfg.Data, "main", "during.md"))
	<-done
	log, _ := os.ReadFile(filepath.Join(dir, "log"))
	if got := strings.Fields(string(log)); strings.Join(got, " ") != "prune prune repack repack prune commit-graph commit" {
		t.Errorf("the gits in their order: %v, want the landing's commit after the prune's", got)
	}
}

// A prune whose commit-graph can't be written anew writes no mark, and
// the next start prunes again (Repo.PruneUnreachable removes the graph,
// which would name commits the prune took away).
func TestPruneAtStartWritesNoMarkWithoutTheGraph(t *testing.T) {
	t.Parallel()
	st, old := pruneAtStartStore(t, true)
	graphs := filepath.Join(st.Cfg.Data, "main", ".git", "objects", "info", "commit-graphs")
	if err := os.RemoveAll(graphs); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(graphs, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	st.pruneAtStart(takeFolderAllRepos(t, st), true)
	if gitStoreMain(st).RunGit("cat-file", "-e", old).Code == 0 {
		t.Error("the old blob is kept: the prune didn't run")
	}
	if _, err := os.Stat(pruneAtStartMark(st)); !os.IsNotExist(err) {
		t.Errorf("a mark after a failed graph: %v", err)
	}
}

// Where nothing is unreachable (a wiki's first start) the prune removes
// nothing at all, not even the loose objects' empty folders, which a git
// of the user's (or a test's) writing beside it needs: git add failed
// with "unable to create temporary file" when git prune took the folder
// it had just made. It writes its mark: nothing can be old enough to go
// within its two weeks.
func TestPruneAtStartLeavesARepositoryWithNothingUnreachable(t *testing.T) {
	t.Parallel()
	st := gitStoreRepo(t)
	if err := st.TakeFolderLock(); err != nil {
		t.Skip("no folder lock here:", err)
	}
	t.Cleanup(func() { st.folderLock.Close() })
	writePage(t, st, "main/p.md")
	commitFiles(t, st, "", "Page", filepath.Join(st.Cfg.Data, "main", "p.md"))
	loose := (Repo{gitStoreMain(st).gitRepo()}).LooseObjects()
	st.pruneAtStart(takeFolderAllRepos(t, st), true)
	if packs, _ := filepath.Glob(filepath.Join(st.Cfg.Data, "main", ".git", "objects", "pack", "*.pack")); len(packs) != 0 || (Repo{gitStoreMain(st).gitRepo()}).LooseObjects() != loose {
		t.Errorf("packs %v, loose objects %d of %d", packs, (Repo{gitStoreMain(st).gitRepo()}).LooseObjects(), loose)
	}
	if _, err := os.Stat(pruneAtStartMark(st)); err != nil {
		t.Errorf("no mark: %v", err)
	}
}
