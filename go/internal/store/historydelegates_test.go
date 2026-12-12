package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
// history": Head, the HistoryReader's Head, CommittedSince, RemovalsSince,
// RemovedTexts and LastRemoval.
func TestHistoryDelegatesRefuseWhereGitFails(t *testing.T) {
	st, wrote, changed, removed := historyDelegatesRepo(t)
	h := st.HistoryReader()
	deletedHistoryFailingGit(t, "rev-parse", "log", "cat-file", "ls-tree", "diff-tree", "merge-base", "symbolic-ref", "for-each-ref")
	if sha, ok := st.Head(); ok {
		t.Errorf("Head: %q", sha)
	}
	if sha, ok := h.Head(); ok {
		t.Errorf("HistoryReader's Head: %q", sha)
	}
	if committed, ok := st.CommittedSince(wrote); ok {
		t.Errorf("CommittedSince: %v", committed)
	}
	if all, rs, ok := st.RemovalsSince(changed, removed); ok {
		t.Errorf("RemovalsSince: %v %+v", all, rs)
	}
	if texts, ok := st.RemovedTexts([]Removal{{Parent: changed, Path: "a.md"}}); ok {
		t.Errorf("RemovedTexts: %q", texts)
	}
	if rm, ok := st.LastRemoval("a.md", func(Removal) bool { return true }); ok {
		t.Errorf("LastRemoval: %+v", rm)
	}
}

// Where the wiki's .git is gone under a running wiki, the delegates say
// they couldn't (the git store never reads a repository around the wiki,
// nor reads "no .git" as "no history"), though git works.
func TestHistoryDelegatesRefuseWithoutTheRepository(t *testing.T) {
	t.Parallel()
	st, wrote, changed, removed := historyDelegatesRepo(t)
	h := st.HistoryReader()
	if err := os.Rename(filepath.Join(st.Cfg.Data, ".git"), filepath.Join(st.Cfg.Data, ".git-away")); err != nil {
		t.Fatal(err)
	}
	if sha, ok := st.Head(); ok {
		t.Errorf("Head: %q", sha)
	}
	if sha, ok := h.Head(); ok {
		t.Errorf("HistoryReader's Head: %q", sha)
	}
	if _, err := h.Stamp(t.Context()); err == nil {
		t.Error("HistoryReader's Stamp: no error")
	}
	if committed, ok := st.CommittedSince(wrote); ok {
		t.Errorf("CommittedSince: %v", committed)
	}
	if all, rs, ok := st.RemovalsSince("", removed); ok {
		t.Errorf("RemovalsSince: %v %+v", all, rs)
	}
	if texts, ok := st.RemovedTexts([]Removal{{Parent: changed, Path: "a.md"}}); ok {
		t.Errorf("RemovedTexts: %q", texts)
	}
	if is, ok := st.IsAncestor(wrote, changed); ok {
		t.Errorf("IsAncestor: %v", is)
	}
	if has, ok := st.HasFile(changed, "a.md"); ok {
		t.Errorf("HasFile: %v", has)
	}
	if ps, ok := st.Parents(changed); ok {
		t.Errorf("Parents: %v", ps)
	}
	if to, v, ok := st.Removed(removed, "a.md"); ok {
		t.Errorf("Removed: %q %q", to, v)
	}
}

// The delegates answer what the history says of a short one: Removed's
// last version, CommittedSince after the newest and before it, and a
// removal's day in the wiki's timezone.
func TestHistoryDelegatesAnswer(t *testing.T) {
	t.Parallel()
	st, wrote, changed, removed := historyDelegatesRepo(t)
	if to, v, ok := st.Removed(removed, "a.md"); !ok || to != "" || v != changed {
		t.Errorf("Removed: %q %q %v, want the version %s", to, v, ok, changed)
	}
	if committed, ok := st.CommittedSince(wrote); !ok || !committed {
		t.Errorf("CommittedSince the first: %v %v", committed, ok)
	}
	if committed, ok := st.CommittedSince(removed); !ok || committed {
		t.Errorf("CommittedSince the newest: %v %v", committed, ok)
	}
	if committed, ok := st.CommittedSince(wrote, "elsewhere"); !ok || committed {
		t.Errorf("CommittedSince in a folder nothing touched: %v %v", committed, ok)
	}
	_, rs, ok := st.RemovalsSince("", removed)
	if day := st.Now().Format("2006-01-02"); !ok || len(rs) != 1 || rs[0].Date != day {
		t.Errorf("RemovalsSince: %+v %v, want one of %s", rs, ok, day)
	}
}

// Where the log of what was taken away fails while HEAD is read (a git
// timed out on a long history, say), RemovalsSince and LastRemoval say
// they couldn't, never "nothing was removed".
func TestHistoryDelegatesRefuseWhereTheRemovalsCantBeRead(t *testing.T) {
	st, _, changed, removed := historyDelegatesRepo(t)
	deletedHistoryFailingGit(t, "--diff-filter=DR")
	if sha, ok := st.Head(); !ok || sha != removed {
		t.Fatalf("Head: %q %v", sha, ok)
	}
	for _, known := range []string{"", changed} {
		if all, rs, ok := st.RemovalsSince(known, removed); ok {
			t.Errorf("RemovalsSince(%q): %v %+v", known, all, rs)
		}
	}
	if rm, ok := st.LastRemoval("a.md", func(Removal) bool { return true }); ok {
		t.Errorf("LastRemoval: %+v", rm)
	}
}

// Where the wiki's folder can't be opened (gone, as a volume unmounted
// under a running wiki), every delegate says it couldn't, never "none".
func TestHistoryDelegatesRefuseWithoutTheFolder(t *testing.T) {
	t.Parallel()
	st, wrote, changed, removed := historyDelegatesRepo(t)
	st.Cfg.Data = filepath.Join(t.TempDir(), "gone")
	if sha, ok := st.Head(); ok {
		t.Errorf("Head: %q", sha)
	}
	if is, ok := st.IsAncestor(wrote, changed); ok {
		t.Errorf("IsAncestor: %v", is)
	}
	if ps, ok := st.Parents(changed); ok {
		t.Errorf("Parents: %v", ps)
	}
	if has, ok := st.HasFile(changed, "a.md"); ok {
		t.Errorf("HasFile: %v", has)
	}
	if committed, ok := st.CommittedSince(wrote); ok {
		t.Errorf("CommittedSince: %v", committed)
	}
	if all, rs, ok := st.RemovalsSince("", removed); ok {
		t.Errorf("RemovalsSince: %v %+v", all, rs)
	}
	if texts, ok := st.RemovedTexts([]Removal{{Parent: changed, Path: "a.md"}}); ok {
		t.Errorf("RemovedTexts: %q", texts)
	}
	if rm, ok := st.LastRemoval("a.md", func(Removal) bool { return true }); ok {
		t.Errorf("LastRemoval: %+v", rm)
	}
	if to, v, ok := st.Removed(removed, "a.md"); ok {
		t.Errorf("Removed: %q %q", to, v)
	}
}

// HEAD and an id followed by "^" name the commits they name; the first
// commit's "^" and an id git hasn't name none: ok false.
func TestHistoryDelegatesTakeHEADAndAParent(t *testing.T) {
	t.Parallel()
	st, wrote, changed, removed := historyDelegatesRepo(t)
	if ps, ok := st.Parents("HEAD"); !ok || len(ps) != 1 || ps[0] != changed {
		t.Errorf("Parents of HEAD: %v %v", ps, ok)
	}
	if is, ok := st.IsAncestor(removed+"^", "HEAD"); !ok || !is {
		t.Errorf("IsAncestor(removed^, HEAD): %v %v", is, ok)
	}
	if has, ok := st.HasFile(removed+"^", "a.md"); !ok || !has {
		t.Errorf("HasFile at removed^: %v %v", has, ok)
	}
	first := strings.TrimSpace(st.RunGit("rev-list", "--max-parents=0", "HEAD").Stdout)
	for _, rev := range []string{first + "^", strings.Repeat("0", 40) + "^"} {
		if has, ok := st.HasFile(rev, "a.md"); ok {
			t.Errorf("HasFile at %s: %v", rev, has)
		}
	}
	if is, ok := st.IsAncestor(wrote, strings.Repeat("0", 40)); ok {
		t.Errorf("IsAncestor of no commit: %v", is)
	}
	if committed, ok := st.CommittedSince(strings.Repeat("0", 40) + "^"); ok {
		t.Errorf("CommittedSince no commit's parent: %v", committed)
	}
}
