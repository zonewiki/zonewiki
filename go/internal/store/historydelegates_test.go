package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// historyDelegatesRepo: a wiki with a page written, changed, then
// removed, and the commits after each.
func historyDelegatesRepo(t *testing.T) (st *Store, wrote, changed, removed string) {
	t.Helper()
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	wrote = commitsHead(t, st)
	g.write(st, "a.md", "# A, later\n")
	changed = commitsHead(t, st)
	g.remove(st, "a.md")
	return st, wrote, changed, commitsHead(t, st)
}

// Each of the history's reads that the store hands on (its delegates
// over the git store's History) answers "couldn't say" where the git it
// runs fails (here each of git's reads), never "none", "no" or "no
// history": Head, Log after a version, Deleted, and the store's
// RemovedTexts.
func TestHistoryDelegatesRefuseWhereGitFails(t *testing.T) {
	st, wrote, changed, removed := historyDelegatesRepo(t)
	deletedHistoryFailingGit(t, "rev-parse", "log", "cat-file", "ls-tree", "diff-tree", "merge-base", "symbolic-ref", "for-each-ref")
	if sha, err := portHeadErr(st); err == nil {
		t.Errorf("Head: %q", sha)
	}
	if cs, err := portSince(st, wrote); err == nil {
		t.Errorf("Log after: %v", cs)
	}
	if rs, err := portRemovals(st, changed); err == nil {
		t.Errorf("Deleted: %+v (removed %s)", rs, removed)
	}
	if texts, ok := st.RemovedTexts([]Removal{{Parent: changed, Path: "a.md"}}); ok {
		t.Errorf("RemovedTexts: %q", texts)
	}
	if rs, err := portRemovalsOf(st, "a.md"); err == nil {
		t.Errorf("Deleted of a.md: %+v", rs)
	}
}

// Where the wiki's .git is gone under a running wiki, the delegates say
// they couldn't (the git store never reads a repository around the wiki,
// nor reads "no .git" as "no history"), though git works.
func TestHistoryDelegatesRefuseWithoutTheRepository(t *testing.T) {
	t.Parallel()
	st, wrote, changed, removed := historyDelegatesRepo(t)
	if err := os.Rename(filepath.Join(gitStoreMain(st).dir(), ".git"), filepath.Join(gitStoreMain(st).dir(), ".git-away")); err != nil {
		t.Fatal(err)
	}
	if sha, err := portHeadErr(st); err == nil {
		t.Errorf("Head: %q", sha)
	}
	if cs, err := portSince(st, wrote); err == nil {
		t.Errorf("Log after: %v", cs)
	}
	if rs, err := portRemovals(st, ""); err == nil {
		t.Errorf("Deleted: %+v", rs)
	}
	if texts, ok := st.RemovedTexts([]Removal{{Parent: changed, Path: "a.md"}}); ok {
		t.Errorf("RemovedTexts: %q", texts)
	}
	if cs, err := portChanges(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(wrote), Upto: storage.Version(changed), Max: 1}); err == nil {
		t.Errorf("Log from wrote to changed: %v", cs)
	}
	if to, v, ok := st.Removed(removed, "a.md"); ok {
		t.Errorf("Removed: %q %q", to, v)
	}
}

// The delegates answer what the history says of a short one: Removed's
// last version, the log after the newest and before it, and a removal's
// day in the wiki's timezone.
func TestHistoryDelegatesAnswer(t *testing.T) {
	t.Parallel()
	st, wrote, changed, removed := historyDelegatesRepo(t)
	if to, v, ok := st.Removed(removed, "a.md"); !ok || to != "" || v != changed {
		t.Errorf("Removed: %q %q %v, want the version %s", to, v, ok, changed)
	}
	if cs, err := portSince(st, wrote); err != nil || len(cs) != 1 {
		t.Errorf("Log after the first: %v %v", cs, err)
	}
	if cs, err := portSince(st, removed); err != nil || len(cs) != 0 {
		t.Errorf("Log after the newest: %v %v", cs, err)
	}
	if cs, err := portSince(st, wrote, "elsewhere"); err != nil || len(cs) != 0 {
		t.Errorf("Log after the first in a folder nothing touched: %v %v", cs, err)
	}
	rs, err := portRemovals(st, "")
	if day := st.Now().Format("2006-01-02"); err != nil || len(rs) != 1 || rs[0].Date != day {
		t.Errorf("Deleted: %+v %v, want one of %s", rs, err, day)
	}
}

// Where the log of what was taken away fails while HEAD is read (a git
// timed out on a long history, say), Deleted says it couldn't, never
// "nothing was removed".
func TestHistoryDelegatesRefuseWhereTheRemovalsCantBeRead(t *testing.T) {
	st, _, changed, removed := historyDelegatesRepo(t)
	deletedHistoryFailingGit(t, "--diff-filter=DR")
	if sha, err := portHeadErr(st); err != nil || string(sha) != removed {
		t.Fatalf("Head: %q %v", sha, err)
	}
	for _, known := range []string{"", changed} {
		if rs, err := portRemovals(st, known); err == nil {
			t.Errorf("Deleted after %q: %+v", known, rs)
		}
	}
	if rs, err := portRemovalsOf(st, "a.md"); err == nil {
		t.Errorf("Deleted of a.md: %+v", rs)
	}
}

// Where the wiki's folder can't be opened (gone, as a volume unmounted
// under a running wiki), every delegate says it couldn't, never "none".
func TestHistoryDelegatesRefuseWithoutTheFolder(t *testing.T) {
	t.Parallel()
	st, wrote, changed, removed := historyDelegatesRepo(t)
	st.Cfg.Data = filepath.Join(t.TempDir(), "gone")
	if sha, err := portHeadErr(st); err == nil {
		t.Errorf("Head: %q", sha)
	}
	if cs, err := portChanges(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(wrote), Upto: storage.Version(changed), Max: 1}); err == nil {
		t.Errorf("Log from wrote to changed: %v", cs)
	}
	if cs, err := portSince(st, wrote); err == nil {
		t.Errorf("Log after: %v", cs)
	}
	if rs, err := portRemovals(st, ""); err == nil {
		t.Errorf("Deleted: %+v", rs)
	}
	if texts, ok := st.RemovedTexts([]Removal{{Parent: changed, Path: "a.md"}}); ok {
		t.Errorf("RemovedTexts: %q", texts)
	}
	if rs, err := portRemovalsOf(st, "a.md"); err == nil {
		t.Errorf("Deleted of a.md: %+v", rs)
	}
	if to, v, ok := st.Removed(removed, "a.md"); ok {
		t.Errorf("Removed: %q %q", to, v)
	}
}

// A commit's first parent is in the Change the history gives (the root's
// has none), its file read at it, and an id git hasn't names no version.
func TestHistoryDelegatesTakeAParent(t *testing.T) {
	t.Parallel()
	st, wrote, _, removed := historyDelegatesRepo(t)
	c := versionReadsChange(t, st, removed)
	if len(c.Parents) != 1 {
		t.Fatalf("the removal's parents: %v", c.Parents)
	}
	if is, err := portChanges(st, storage.LogAsk{In: storage.Whole(), After: c.Parents[0], Upto: storage.Version(removed), Max: 1}); err != nil || len(is) != 1 {
		t.Errorf("the parent in removed's history: %v %v", is, err)
	}
	if text, err := portText(st, string(c.Parents[0]), "a.md"); err != nil || text == "" {
		t.Errorf("a.md at removed's parent: %q %v", text, err)
	}
	first := strings.TrimSpace(gitStoreMain(st).RunGit("rev-list", "--max-parents=0", "HEAD").Stdout)
	if c := versionReadsChange(t, st, first); len(c.Parents) != 0 {
		t.Errorf("the first commit's parents: %v", c.Parents)
	}
	if text, err := portText(st, strings.Repeat("0", 40), "a.md"); err == nil {
		t.Errorf("a.md at no commit: %q", text)
	}
	if cs, err := portChanges(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(wrote), Upto: storage.Version(strings.Repeat("0", 40)), Max: 1}); err == nil {
		t.Errorf("Log up to no commit: %v", cs)
	}
}
