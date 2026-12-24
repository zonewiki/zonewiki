package gitstore

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// Where git's cat-file answers other than one line a version (here none),
// Changes is an error, never "none of them known".
func TestGitstoreChangesOfAShortAnswerFail(t *testing.T) {
	_, h, v := historyLinesRepo(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in cat-file) cat >/dev/null; exit 0;; esac; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	seen := 0
	err = h.Changes(t.Context(), []storage.Version{v}, storage.ChangesAsk{}, func(storage.Change) bool { seen++; return true })
	if err == nil {
		t.Errorf("no error (%d versions handed out)", seen)
	}
}

// Where git's log answers for fewer commits than cat-file resolved (it
// drops the first id of its stdin), or for another in its place,
// Changes is an error, never fewer Changes or another's (as
// Change fails on a short answer).
func TestGitstoreChangesWhoseLogSkipsAnIdFail(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	for name, stdin := range map[string]string{"skips one": "sed 1d", "gives another": "{ sed 1d; echo GRANDPARENT; }"} {
		t.Run(name, func(t *testing.T) {
			dir, h, v := historyLinesRepo(t)
			parent := historyGitRun(t, dir, "x", time.Now(), "rev-parse", string(v)+"^")
			stdin := strings.ReplaceAll(stdin, "GRANDPARENT", historyGitRun(t, dir, "x", time.Now(), "rev-parse", string(v)+"~2"))
			bin := t.TempDir()
			script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in --no-walk=unsorted) " + stdin + " | " + real + " \"$@\"; exit $?;; esac; done\nexec " + real + " \"$@\"\n"
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			var seen []storage.Version
			err = h.Changes(t.Context(), []storage.Version{v, storage.Version(parent)}, storage.ChangesAsk{}, func(c storage.Change) bool { seen = append(seen, c.ID); return true })
			if err == nil {
				t.Errorf("no error; handed out %v of 2", seen)
			}
		})
	}
}

// A page of 400 versions: Changes of them all, moves found or not (a
// page history's, every version of the page), cost about what one
// diff-tree --stdin of them all costs, as before B6.4a2b (once a Change a
// version, 5 s against 12 ms: owed point 8). The limit is 20 times that
// one diff-tree, but never under a second: the Go side runs under -race
// and beside pytest in ./run.sh test, which slows it and not git, so 20
// times a 12 ms diff-tree failed now and then (2026-12-13: 258.8 ms
// against 253.6 ms); a second still catches the 5 s. The gits are counted
// too: a git a version, on a machine that runs 400 within the second.
func TestGitstoreChangesOfManyVersionsCostAboutOneGit(t *testing.T) {
	dir, h := historyMovedRepo(t, "alice")
	n := 400
	var b strings.Builder
	for i := range n {
		text := fmt.Sprintf("# A\nversion %d\n", i)
		fmt.Fprintf(&b, "commit refs/heads/main\ncommitter a <a@b> %d +0000\ndata 1\nx\n", 1700000000+i)
		fmt.Fprintf(&b, "M 100644 inline main/a.md\ndata %d\n%s\n", len(text), text)
	}
	gitIn := func(input string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(input)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %.300s", args, err, out)
		}
	}
	gitIn(b.String(), "fast-import", "--quiet")
	var ids []storage.Version
	shas := historyGitRun(t, dir, "x", time.Now(), "rev-list", "HEAD")
	for _, sha := range strings.Fields(shas) {
		ids = append(ids, storage.Version(sha))
	}
	start := time.Now()
	gitIn(shas+"\n", "diff-tree", "--stdin", "--root", "-m", "-r", "--name-status", "--no-renames", "-z")
	one := time.Since(start)
	runs := historyGitCounting(t, "")
	for _, moves := range []bool{false, true} {
		start, got := time.Now(), 0
		if err := h.Changes(t.Context(), ids, storage.ChangesAsk{Moves: moves}, func(storage.Change) bool { got++; return true }); err != nil {
			t.Fatal(err)
		}
		took := time.Since(start)
		t.Logf("%d versions: one diff-tree %v, Changes (moves %v) %v", n, one, moves, took)
		if got != n {
			t.Errorf("Changes (moves %v): %d of %d versions answered", moves, got, n)
		}
		if gits := len(runs()); gits > 2 {
			t.Errorf("Changes (moves %v) of %d versions ran %d gits, want at most 2", moves, n, gits)
		}
		if took > max(20*one, time.Second) {
			t.Errorf("Changes (moves %v) %v of %d versions; one diff-tree %v", moves, took, n, one)
		}
	}
}

// Where the log fails after it handed out some commits (git's log gives
// them all, then fails), Changes is an error, moves found or not: never
// the commits read before the failure as all there is.
func TestGitstoreChangesFailingPartWayRefuse(t *testing.T) {
	dir, h, _ := historyLinesRepo(t)
	var ids []storage.Version
	for _, sha := range strings.Fields(historyGitRun(t, dir, "x", time.Now(), "rev-list", "HEAD")) {
		ids = append(ids, storage.Version(sha))
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in log) " + real + " \"$@\"; echo 'fatal: failing on purpose' >&2; exit 128;; esac; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, moves := range []bool{false, true} {
		seen := 0
		if err := h.Changes(t.Context(), ids, storage.ChangesAsk{Moves: moves}, func(storage.Change) bool { seen++; return true }); err == nil {
			t.Errorf("Changes (moves %v): no error after %d of %d versions", moves, seen, len(ids))
		}
	}
}

// A merge whose files can't be read apart (git's log of it fails) makes
// a log of a part an error, never the merge handed out with no files, or
// left out (a part's log keeps a version by its files).
func TestGitstoreLogWhoseMergeCantBeReadFails(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	h, v := historyGitKit.Merged(t, storagetest.Rules())
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in --no-walk=unsorted) exit 1;; esac; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, files := range []bool{false, true} {
		var seen []storage.Change
		err = h.Log(t.Context(), storage.LogAsk{In: storage.In("main"), Files: files}, func(c storage.Change) bool { seen = append(seen, c); return true })
		if err == nil || len(seen) > 0 && seen[0].ID == v[len(v)-1] {
			t.Errorf("Files %v: %v; handed out %+v", files, err, seen)
		}
	}
}
