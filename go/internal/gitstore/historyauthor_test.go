package gitstore

import (
	"os/exec"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// historyAuthorCommit: a commit on HEAD in dir, written as git writes no
// such commit itself (its author line author, e.g. a zone git can't
// parse, as imported history has), committed at 1700000000 +0000; its id.
func historyAuthorCommit(t *testing.T, dir string, head storage.Version, author string) storage.Version {
	t.Helper()
	tree := historyGitRun(t, dir, "x", time.Now(), "rev-parse", string(head)+"^{tree}")
	cmd := exec.Command("git", "hash-object", "-t", "commit", "-w", "--literally", "--stdin")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader("tree " + tree + "\nparent " + string(head) + "\nauthor " + author + "\ncommitter a <a@zone> 1700000000 +0000\n\nFrom a remote\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(string(out))
	historyGitRun(t, dir, "x", time.Now(), "update-ref", "HEAD", id)
	return storage.Version(id)
}

// An author's time git can't write with its zone (+9999) is its time in
// UTC; an author line with no time leaves the commit's own time: Log,
// Change and Changes read the commit either way (before AuthorAt, only
// the commit time was read).
func TestGitstoreReadsACommitOfABadAuthorTime(t *testing.T) {
	for _, c := range []struct {
		author string
		want   time.Time
	}{
		{"a <a@zone> 1600000000 +9999", time.Unix(1600000000, 0).UTC()},
		{"a <a@zone>", time.Unix(1700000000, 0)},
	} {
		dir, h, v := historyLinesRepo(t)
		id := historyAuthorCommit(t, dir, v, c.author)
		var logged []storage.Change
		err := h.Log(t.Context(), storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool { logged = append(logged, c); return true })
		if err != nil || len(logged) == 0 || logged[0].ID != id || !logged[0].AuthorAt.Equal(c.want) {
			t.Errorf("Log with the author %q: %v, %d handed out, want its time %v", c.author, err, len(logged), c.want)
			continue
		}
		one, err := h.Change(t.Context(), id)
		if err != nil || !one.AuthorAt.Equal(c.want) {
			t.Errorf("Change with the author %q: %+v %v", c.author, one, err)
		}
		if got := historyBatchOf(t, h, id); len(got) != 1 || !got[0].AuthorAt.Equal(c.want) {
			t.Errorf("Changes with the author %q: %+v", c.author, got)
		}
	}
}

// historyBatchOf: what Changes hands out for ids, failing on an error.
func historyBatchOf(t *testing.T, h storage.History, ids ...storage.Version) []storage.Change {
	t.Helper()
	var got []storage.Change
	if err := h.Changes(t.Context(), ids, storage.ChangesAsk{}, func(c storage.Change) bool { got = append(got, c); return true }); err != nil {
		t.Fatalf("Changes(%q): %v", ids, err)
	}
	return got
}
