package store

import (
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// A log of the whole wiki after the commit before b's, with the files
// of each (History's Log): each file's commits from b's on, newest first,
// as a log of the one file gives them.
func TestLogSinceIsEachFilesCommitsFromTheOldest(t *testing.T) {
	t.Parallel()
	st := gitStoreRepo(t)
	a1 := pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	b1 := pageHistoryWrite(t, st, "b.md", "# B\n", "Create b")
	a2 := pageHistoryWrite(t, st, "a.md", "# A\ntwo\n", "Update a")
	a3 := pageHistoryWrite(t, st, "a.md", "# A\nthree\n", "Update a again")
	log, err := portChanges(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(a1), Files: true})
	if err != nil {
		t.Fatal(err)
	}
	h := map[string][]string{}
	for _, c := range log {
		for _, f := range c.Files {
			h[f.Rel] = append(h[f.Rel], string(c.ID))
		}
	}
	if !slices.Equal(h["a.md"], []string{a3, a2}) || !slices.Equal(h["b.md"], []string{b1}) || len(h) != 2 {
		t.Errorf("since b's commit: %v", h)
	}
	if want, err := portIDs(st, storage.LogAsk{Rel: "a.md", Max: 1}); err != nil || !slices.Equal(h["a.md"][:1], want) || !slices.Equal(want, []string{a3}) {
		t.Errorf("the newest of a: %v from the log, %v %v from a's log", h["a.md"][:1], want, err)
	}
	if got, err := portIDs(st, storage.LogAsk{Rel: "a.md", Max: 5}); err != nil || len(got) != 3 || got[0] != a3 {
		t.Errorf("the whole log of a: %v %v", got, err)
	}
}

// A range with a merge in it shows the merge's parents (a caller that
// can't take one asks file by file), and a store with no repository gives
// an error: never a log without the commits.
func TestLogSinceShowsAMergeAndRefusesWithoutGit(t *testing.T) {
	t.Parallel()
	st := gitStoreRepo(t)
	base := pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	if r := gitStoreMain(st).RunGit("checkout", "-q", "-b", "side"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	pageHistoryWrite(t, st, "b.md", "# B\n", "Create b")
	if r := gitStoreMain(st).RunGit("checkout", "-q", "-"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	pageHistoryWrite(t, st, "c.md", "# C\n", "Create c")
	ask := storage.LogAsk{In: storage.Whole(), After: storage.Version(base), Files: true}
	if log, err := portChanges(st, ask); err != nil || len(log) != 1 {
		t.Fatalf("before the merge: %v %v", log, err)
	}
	if r := gitStoreMain(st).RunGit("merge", "-q", "--no-ff", "--no-edit", "side"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	log, err := portChanges(st, ask)
	if merges := slices.ContainsFunc(log, func(c storage.Change) bool { return len(c.Parents) > 1 }); err != nil || !merges {
		t.Errorf("a merge in the range: %v %v", log, err)
	}
	bare := startedStore(t, nil)
	if log, err := portChanges(bare, ask); err == nil {
		t.Errorf("no repository: %v", log)
	}
}

// A log after a commit counts the versions between it and HEAD: the
// furthest from HEAD is the one with most after it; a sha git doesn't know
// is an error, so the caller passes it over.
func TestLogAfterCountsFromTheFurthestFromHead(t *testing.T) {
	t.Parallel()
	st := gitStoreRepo(t)
	first := pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	second := pageHistoryWrite(t, st, "a.md", "# A\ntwo\n", "Update a")
	third := pageHistoryWrite(t, st, "a.md", "# A\nthree\n", "Update a again")
	after := func(sha string) int {
		ids, err := portIDs(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(sha)})
		if err != nil {
			return -1
		}
		return len(ids)
	}
	if a, b, c := after(first), after(second), after(third); a != 2 || b != 1 || c != 0 {
		t.Errorf("after the first, second, third: %d %d %d", a, b, c)
	}
	if n := after("0123456789abcdef"); n != -1 {
		t.Errorf("an unknown sha: %d", n)
	}
}
