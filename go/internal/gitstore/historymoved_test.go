package gitstore

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// What git says of the history, asked of the git store's History: Head,
// a log's folders and authors, and what the versions took away.

// historyMovedRepo: a repository in a folder of its own with the files
// committed, one commit each, by user; its folder and History.
func historyMovedRepo(t *testing.T, user string, files ...string) (string, storage.History) {
	t.Helper()
	dir := t.TempDir()
	historyGitRun(t, dir, "x", time.Now(), "init", "-q", "-b", "main")
	historyGitRun(t, dir, "x", time.Now(), "config", "gc.auto", "0")
	for _, rel := range files {
		historyGitWrite(t, dir, rel, "# "+rel+"\nsome text that stays the same\n")
		historyGitRun(t, dir, user, time.Now(), "add", "-A")
		historyGitRun(t, dir, user, time.Now(), "commit", "-q", "-m", "Save "+rel)
	}
	st, err := Open(dir, storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	return dir, st
}

// Head is an error, never "no commit yet", where HEAD is on a branch with
// no commit while another branch has commits, and where it is detached at
// a commit git can't find.
func TestGitstoreHeadWhereHEADNamesNoCommitBesideOthers(t *testing.T) {
	t.Parallel()
	dir, h := historyMovedRepo(t, "alice", "main/a.md")
	historyGitRun(t, dir, "x", time.Now(), "symbolic-ref", "HEAD", "refs/heads/unborn")
	if v, err := h.Head(t.Context()); err == nil {
		t.Errorf("on a branch with no commit beside one with commits: %q", v)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("0123456789012345678901234567890123456789\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, err := h.Head(t.Context()); err == nil {
		t.Errorf("detached at no commit: %q", v)
	}
	historyGitRun(t, dir, "x", time.Now(), "update-ref", "-d", "refs/heads/main")
	if v, err := h.Head(t.Context()); err == nil {
		t.Errorf("detached at no commit, with no ref: %q", v)
	}
}

// Deleted after a commit that is there but not in HEAD's line (as after a
// rewrite) is ErrNoVersion, never the removals of another line: the list
// of deleted pages then reads the whole history anew.
func TestGitstoreDeletedAfterACommitOffHEADsLineIsNoVersion(t *testing.T) {
	t.Parallel()
	dir, h := historyMovedRepo(t, "alice", "main/a.md")
	off := historyGitRun(t, dir, "x", time.Now(), "commit-tree", "-m", "off", "HEAD^{tree}")
	historyGitRun(t, dir, "x", time.Now(), "rm", "-q", "main/a.md")
	historyGitRun(t, dir, "x", time.Now(), "commit", "-q", "-m", "Delete a")
	for _, ask := range []storage.DeletedAsk{{In: storage.Whole()}, {Rel: "main/a.md"}} {
		ask.After = storage.Version(off)
		err := h.Deleted(t.Context(), ask, func(rm storage.Removal) bool {
			t.Errorf("handed out %+v", rm)
			return true
		})
		if !errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("Deleted(%+v): %v, want ErrNoVersion", ask, err)
		}
	}
}

// After a commit whose parent a power cut took, or that is gone itself, a
// history taken back to before them is asked as after any commit off its
// line: ErrNoVersion, though merge-base fails on it. Where the head's own
// history can't be walked it is git's failure, also after the very commit
// it breaks off at: never "not in that line".
func TestGitstoreHistoryAfterACommitWhoseParentIsGone(t *testing.T) {
	t.Parallel()
	dir, h := historyMovedRepo(t, "alice", "main/a.md", "main/b.md", "main/c.md", "main/d.md")
	id := func(rev string) string { return historyGitRun(t, dir, "x", time.Now(), "rev-parse", rev) }
	first, head, parent, known := id("HEAD~3"), id("HEAD~2"), id("HEAD~1"), id("HEAD")
	lose := func(id string) {
		t.Helper()
		if err := os.Remove(filepath.Join(dir, ".git", "objects", id[:2], id[2:])); err != nil {
			t.Fatal(err)
		}
	}
	after := func(id string) []error {
		v := storage.Version(id)
		return []error{
			h.Log(t.Context(), storage.LogAsk{In: storage.Whole(), After: v, Upto: storage.Version(head)}, func(storage.Change) bool { return true }),
			h.Log(t.Context(), storage.LogAsk{Rel: "main/a.md", After: v}, func(storage.Change) bool { return true }),
			h.Deleted(t.Context(), storage.DeletedAsk{In: storage.Whole(), After: v}, func(storage.Removal) bool { return true }),
		}
	}
	historyGitRun(t, dir, "x", time.Now(), "reset", "-q", "--hard", head)
	lose(parent)
	if out, err := exec.Command("git", "-C", dir, "merge-base", "--is-ancestor", known, head).CombinedOutput(); err == nil || len(out) == 0 {
		t.Fatalf("merge-base says %q, %v: want it to fail", out, err)
	}
	for name, id := range map[string]string{"its parent gone": known, "gone itself": parent} {
		for i, err := range after(id) {
			if !errors.Is(err, storage.ErrNoVersion) {
				t.Errorf("%s, read %d: %v, want ErrNoVersion", name, i, err)
			}
		}
	}
	lose(first)
	for name, id := range map[string]string{"its parent gone": known, "gone itself": parent, "gone, and in the line": first} {
		for i, err := range after(id) {
			if err == nil || errors.Is(err, storage.ErrNoVersion) {
				t.Errorf("the head's history broken, after one %s, read %d: %v, want git's failure", name, i, err)
			}
		}
	}
}

// Log's folders with Fold are compared in any case, each a folder's name
// taken literally ("*" is no pattern); its Author takes a user's commits
// as Zonewiki wrote them from 2026-10-27 to 10-31 (name@leaf), not one
// made by hand with another address.
func TestGitstoreLogFoldsFoldersLiterallyAndTakesLeafAuthors(t *testing.T) {
	t.Parallel()
	dir, h := historyMovedRepo(t, "alice", layouttest.Space("dev", "main/x.md"))
	for _, author := range []string{"carol <carol@leaf>", "dave <dave@example.org>"} {
		historyGitWrite(t, dir, author[:4]+".md", "# "+author+"\n")
		historyGitRun(t, dir, "x", time.Now(), "add", "-A")
		historyGitRun(t, dir, "x", time.Now(), "commit", "-q", "-m", "Save", "--author="+author)
	}
	found := func(ask storage.LogAsk) bool {
		t.Helper()
		ask.Max, ask.Fold = 1, len(ask.In.Prefixes()) > 0 && ask.In.Prefixes()[0] != ""
		any := false
		if err := h.Log(t.Context(), ask, func(storage.Change) bool { any = true; return false }); err != nil {
			t.Fatalf("%+v: %v", ask, err)
		}
		return any
	}
	for _, c := range []struct {
		in   storage.Scope
		want bool
	}{{storage.Under("DEV"), true}, {storage.Under("*"), false}, {storage.Under("ops", "dev"), true}, {storage.Under("de"), false}} {
		if got := found(storage.LogAsk{In: c.in}); got != c.want {
			t.Errorf("%v: %v, want %v", c.in.Prefixes(), got, c.want)
		}
	}
	for user, want := range map[string]bool{"alice": true, "bob": false, "carol": true, "dave": false} {
		if got := found(storage.LogAsk{In: storage.Whole(), Author: user}); got != want {
			t.Errorf("Author %s: %v, want %v", user, got, want)
		}
	}
}

// Where git can't say where a version moved a file (its diff can't read
// a folder's tree the version changed too), Deleted of the file is an
// error, never the move read as a removal.
func TestGitstoreDeletedOfAFileWhereItsMoveCantBeRead(t *testing.T) {
	t.Parallel()
	dir, h := historyMovedRepo(t, "alice", "main/p.md", "main/d/x.md")
	historyGitRun(t, dir, "x", time.Now(), "mv", "main/p.md", "main/q.md")
	historyGitWrite(t, dir, "main/d/y.md", "# Y\n")
	historyGitRun(t, dir, "x", time.Now(), "add", "-A")
	historyGitRun(t, dir, "x", time.Now(), "commit", "-q", "-m", "Move p, add d/y")
	tree := historyGitRun(t, dir, "x", time.Now(), "rev-parse", "HEAD:main/d")
	if err := os.Remove(filepath.Join(dir, ".git", "objects", tree[:2], tree[2:])); err != nil {
		t.Fatal(err)
	}
	if err := h.Deleted(t.Context(), storage.DeletedAsk{Rel: "main/p.md"}, func(rm storage.Removal) bool {
		t.Errorf("handed out %+v", rm)
		return true
	}); err == nil {
		t.Error("no error")
	}
}

// Deleted of a file stops at the removal see takes: where an older move
// away is read (each removal's Change) only once see asks on, taking the
// newest of three costs fewer gits than reading all three.
func TestGitstoreDeletedOfAFileStopsAtTheOneTaken(t *testing.T) {
	dir, h := historyMovedRepo(t, "alice")
	for i := range 3 {
		historyGitWrite(t, dir, "main/p.md", "# P "+strconv.Itoa(i)+"\n")
		historyGitRun(t, dir, "x", time.Now(), "add", "-A")
		historyGitRun(t, dir, "x", time.Now(), "commit", "-q", "-m", "Save p")
		historyGitRun(t, dir, "x", time.Now(), "rm", "-q", "main/p.md")
		historyGitRun(t, dir, "x", time.Now(), "commit", "-q", "-m", "Delete p")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin, runs := t.TempDir(), filepath.Join(t.TempDir(), "runs")
	script := "#!/bin/sh\necho >> " + runs + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	gits := func(want int) int {
		t.Helper()
		os.Remove(runs)
		n := 0
		if err := h.Deleted(t.Context(), storage.DeletedAsk{Rel: "main/p.md"}, func(storage.Removal) bool { n++; return n < want }); err != nil || n != want {
			t.Fatalf("Deleted: %d handed out, %v; want %d", n, err, want)
		}
		b, _ := os.ReadFile(runs)
		return strings.Count(string(b), "\n")
	}
	if first, all := gits(1), gits(3); first >= all {
		t.Errorf("the newest taken: %d gits, all three: %d", first, all)
	}
}
