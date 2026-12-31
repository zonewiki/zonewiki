package gitstore

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// What the history's walks make of git's output where it is odd, and
// which versions a folder's log and Deleted give where history merged:
// each as before the history was storage.History's (pinned, not chosen
// anew here).

// historyOddRecord: one commit of git log -z in logFormat's fields, with
// the files (status, then the path or paths) after it.
func historyOddRecord(id, parents, secs string, files ...string) string {
	rec := "\x1e" + id + "\x00" + parents + "\x00alice\x00a@x\x00" + secs + "\x00" + secs + "\x002026-03-01T09:00:00Z\x00msg\x00"
	for i, f := range files {
		if i == 0 || strings.ContainsAny(f[:1], "ACDMR") && len(f) == 1 {
			rec += "\n"
		}
		rec += f + "\x00"
	}
	return rec
}

// historyOddParse: the changes logParse reads from out, the last one
// too, or its error.
func historyOddParse(out io.Reader) ([]storage.Change, error) {
	var got []storage.Change
	last, _, err := logParse(out, func(c storage.Change) bool {
		got = append(got, c)
		return true
	})
	if last != nil {
		got = append(got, *last)
	}
	return got, err
}

// Odd output of git log is an error, never a shorter log read as whole:
// a file before any commit, a commit cut short (its last field too), a time
// that isn't one, a file's change cut short, a reader that fails. A merge listed once a parent (-m) is one
// version, each file once.
func TestGitstoreLogParseOfOddOutput(t *testing.T) {
	t.Parallel()
	for name, out := range map[string]string{
		"a file before a commit": "\nM\x00a.md\x00",
		"a commit cut short":     "\x1eabc\x00p\x00alice\x00",
		"a time that isn't one":  historyOddRecord("abc", "", "soon"),
		"a message cut short":    strings.TrimSuffix(historyOddRecord("abc", "", "1"), "g\x00"),
		"a move cut short":       historyOddRecord("abc", "", "1") + "\nR100\x00a.md\x00",
		"a file's name cut":      historyOddRecord("abc", "", "1") + "\nM\x00a.m",
	} {
		if got, err := historyOddParse(strings.NewReader(out)); err == nil {
			t.Errorf("%s: read as %+v, no error", name, got)
		}
	}
	broken := errors.New("broken pipe")
	if got, err := historyOddParse(io.MultiReader(strings.NewReader(historyOddRecord("abc", "", "1")), iotest.ErrReader(broken))); !errors.Is(err, broken) {
		t.Errorf("a reader that fails after a commit: read as %+v, %v", got, err)
	}
	merge := historyOddRecord("m1", "p1 p2", "1", "M", "main/a.md", "A", "main/b.md") + historyOddRecord("m1", "p1 p2", "1", "M", "main/a.md", "A", "main/c.md")
	got, err := historyOddParse(strings.NewReader(merge))
	if err != nil || len(got) != 1 || len(got[0].Files) != 3 || len(got[0].Parents) != 2 {
		t.Fatalf("a merge once a parent: %+v %v", got, err)
	}
	var rels []string
	for _, f := range got[0].Files {
		rels = append(rels, f.Rel)
	}
	if !slices.Equal(rels, []string{"main/a.md", "main/b.md", "main/c.md"}) {
		t.Errorf("the merge's files: %v", rels)
	}
}

// historyOddMerged: a wiki whose main line changed other.md while a side
// line changed d/x.md and removed gone.md, merged with main's tree kept
// (-s ours: the merge took none of the side's changes) but other.md
// removed in the merge's resolution; the side's commit.
func historyOddMerged(t *testing.T) (*Store, storage.Version) {
	t.Helper()
	at := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	h, _ := historyGitMake(t, storagetest.Rules(), []storagetest.HistoryStep{
		{User: "alice", Message: "base", At: at, Put: map[string]string{"main/d/x.md": "x\n", "main/other.md": "o\n", "main/gone.md": "g\n"}},
	}, nil)
	st := h.(*Store)
	git := func(args ...string) string { return historyGitRun(t, st.root, "alice", at.Add(time.Hour), args...) }
	git("checkout", "-q", "-b", "side")
	historyGitWrite(t, st.root, "main/d/x.md", "x on the side\n")
	git("rm", "-q", "main/gone.md")
	git("add", "-A")
	git("commit", "-q", "-m", "side")
	side := git("rev-parse", "HEAD")
	git("checkout", "-q", "main")
	historyGitWrite(t, st.root, "main/other.md", "o changed\n")
	git("add", "-A")
	git("commit", "-q", "-m", "main")
	git("merge", "-q", "-s", "ours", "--no-commit", "side")
	git("rm", "-q", "main/other.md")
	git("commit", "-q", "-m", "merged")
	return st, storage.Version(side)
}

// A folder's log (Changes of a folder, HasCommit, CommittedSince ask it)
// follows git's simplified history: a side line whose changes a merge
// didn't take isn't the folder's past, so its commit isn't listed; the
// whole wiki's log lists it. Deleted lists the side's removal of
// gone.md (a name that is back: content filters those), but not
// other.md, which the merge's resolution removed: git's log shows a
// merge no diff unless asked (-m), as before.
func TestGitstoreAFoldersLogFollowsGitsSimplifiedHistory(t *testing.T) {
	t.Parallel()
	st, side := historyOddMerged(t)
	ctx := t.Context()
	ids := func(ask storage.LogAsk) []storage.Version {
		t.Helper()
		var got []storage.Version
		if err := st.Log(ctx, ask, func(c storage.Change) bool { got = append(got, c.ID); return true }); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := ids(storage.LogAsk{In: storage.Under("main/d")}); len(got) != 1 || slices.Contains(got, side) {
		t.Errorf("d's log: %v, want the base alone (not the side's %s)", got, side)
	}
	if got := ids(storage.LogAsk{In: storage.Whole()}); len(got) != 4 || !slices.Contains(got, side) {
		t.Errorf("the whole log: %v, want all 4 with the side's", got)
	}
	var removed []string
	if err := st.Deleted(ctx, storage.DeletedAsk{In: storage.Whole()}, func(r storage.Removal) bool {
		removed = append(removed, string(r.Version)+" "+r.Rel)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != string(side)+" main/gone.md" {
		t.Errorf("the removals: %v, want the side's of gone.md alone", removed)
	}
}
