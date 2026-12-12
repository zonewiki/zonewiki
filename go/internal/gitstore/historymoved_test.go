package gitstore

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// What git says of the history that the store's old tests checked through
// its own git (store/commits_test.go, deletedhistory_test.go), here of the
// git store's History, which the store's methods now ask.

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
	dir, h := historyMovedRepo(t, "alice", "a.md")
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
}

// Log's folders with Fold are compared in any case, each a folder's name
// taken literally ("*" is no pattern); its Author takes a user's commits
// as Zonewiki wrote them from 2026-10-27 to 10-31 (name@leaf), not one
// made by hand with another address.
func TestGitstoreLogFoldsFoldersLiterallyAndTakesLeafAuthors(t *testing.T) {
	t.Parallel()
	dir, h := historyMovedRepo(t, "alice", "spaces/dev/x.md")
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
	}{{storage.Under("Spaces/DEV"), true}, {storage.Under("spaces/*"), false}, {storage.Under("spaces/ops", "spaces/dev"), true}, {storage.Under("spaces/de"), false}} {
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
	dir, h := historyMovedRepo(t, "alice", "p.md", "d/x.md")
	historyGitRun(t, dir, "x", time.Now(), "mv", "p.md", "q.md")
	historyGitWrite(t, dir, "d/y.md", "# Y\n")
	historyGitRun(t, dir, "x", time.Now(), "add", "-A")
	historyGitRun(t, dir, "x", time.Now(), "commit", "-q", "-m", "Move p, add d/y")
	tree := historyGitRun(t, dir, "x", time.Now(), "rev-parse", "HEAD:d")
	if err := os.Remove(filepath.Join(dir, ".git", "objects", tree[:2], tree[2:])); err != nil {
		t.Fatal(err)
	}
	if err := h.Deleted(t.Context(), storage.DeletedAsk{Rel: "p.md"}, func(rm storage.Removal) bool {
		t.Errorf("handed out %+v", rm)
		return true
	}); err == nil {
		t.Error("no error")
	}
}
