package store

import (
	"slices"
	"testing"
)

// HistorySince: for each file, the commits from oldest (it included) to
// HEAD that changed it, newest first, as lastCommitsOf (HistoryOf without
// a history) gives them; the commits before oldest left out.
func TestHistorySinceIsEachFilesCommitsFromTheOldest(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	b1 := pageHistoryWrite(t, st, "b.md", "# B\n", "Create b")
	a2 := pageHistoryWrite(t, st, "a.md", "# A\ntwo\n", "Update a")
	a3 := pageHistoryWrite(t, st, "a.md", "# A\nthree\n", "Update a again")
	h, ok := st.HistorySince(b1)
	if !ok {
		t.Fatal("no history")
	}
	if !slices.Equal(h["a.md"], []string{a3, a2}) || !slices.Equal(h["b.md"], []string{b1}) || len(h) != 2 {
		t.Errorf("since b's commit: %v", h)
	}
	if got, want := st.HistoryOf(h, "a.md", 1), st.HistoryOf(nil, "a.md", 1); !slices.Equal(got, want) || !slices.Equal(got, []string{a3}) {
		t.Errorf("the newest of a: %v from the history, %v from git", got, want)
	}
	if got := st.HistoryOf(h, "a.md", 5); !slices.Equal(got, []string{a3, a2}) {
		t.Errorf("more than there are: %v", got)
	}
	if got := st.HistoryOf(h, "none.md", 2); len(got) != 0 {
		t.Errorf("a file no commit changed: %v", got)
	}
	if got := st.HistoryOf(nil, "a.md", 5); len(got) != 3 || got[0] != a3 {
		t.Errorf("git's whole log of a: %v", got)
	}
}

// A range with a merge in it is no history (ok false: the caller asks
// file by file), and neither is one git can't give (no repository): never
// a history without the commits.
func TestHistorySinceIsNoneForAMergeOrWithoutGit(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	base := pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	if r := st.RunGit("checkout", "-q", "-b", "side"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	pageHistoryWrite(t, st, "b.md", "# B\n", "Create b")
	if r := st.RunGit("checkout", "-q", "-"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	pageHistoryWrite(t, st, "c.md", "# C\n", "Create c")
	if h, ok := st.HistorySince(base); !ok || len(h) != 2 {
		t.Fatalf("before the merge: %v %v", h, ok)
	}
	if r := st.RunGit("merge", "-q", "--no-ff", "--no-edit", "side"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if h, ok := st.HistorySince(base); ok || h != nil {
		t.Errorf("a merge in the range: %v %v", h, ok)
	}
	bare := testStore(t, nil)
	if h, ok := bare.HistorySince(base); ok || h != nil {
		t.Errorf("no repository: %v %v", h, ok)
	}
}

// OldestCommit: of commits on HEAD's line, the furthest from HEAD; a sha
// git doesn't know is passed over, and none known is "".
func TestOldestCommitIsTheFurthestFromHead(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	first := pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	second := pageHistoryWrite(t, st, "a.md", "# A\ntwo\n", "Update a")
	third := pageHistoryWrite(t, st, "a.md", "# A\nthree\n", "Update a again")
	if got := st.OldestCommit([]string{second, third, first}); got != first {
		t.Errorf("of three: %s, want %s", got, first)
	}
	if got := st.OldestCommit([]string{third, "0123456789abcdef", second}); got != second {
		t.Errorf("with an unknown sha: %s, want %s", got, second)
	}
	if got := st.OldestCommit([]string{"0123456789abcdef"}); got != "" {
		t.Errorf("none known: %q", got)
	}
	if got := st.OldestCommit(nil); got != "" {
		t.Errorf("none asked: %q", got)
	}
}
