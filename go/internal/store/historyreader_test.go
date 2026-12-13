package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
)

// historyReaderRepo: a wiki with git, and its commit after each of the
// files written (each a commit of its own).
func historyReaderRepo(t *testing.T, rels ...string) (*Store, []string) {
	t.Helper()
	st, g := deletedHistoryRepo(t)
	var shas []string
	for i, rel := range rels {
		g.write(st, rel, "# "+rel+" "+Itoa(i)+"\n")
		shas = append(shas, commitsHead(t, st))
	}
	return st, shas
}

// historyReaderChanges: what Changes hands on, a commit's id start and
// its files' status and path, until it has stop of them (0: all).
func historyReaderChanges(t *testing.T, h HistoryReader, from, to string, stop int) []string {
	t.Helper()
	var got []string
	err := h.Changes(from, to, func(r history.LogRecord) bool {
		sha, _, _ := strings.Cut(r.Head, "\x1f")
		got = append(got, sha[:7]+" "+strings.Join(r.Fields, " "))
		return len(got) == stop
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// HistoryReader reads the repository the wiki was in when it was made,
// after the wiki moved to another: its head, its commits from the start
// (newest first, until enough) and since a commit; a rev that is no
// commit's id isn't handed to git, and one git doesn't have is an error.
func TestHistoryReaderReadsItsRepository(t *testing.T) {
	t.Parallel()
	st, shas := historyReaderRepo(t, "a.md", "d/b.md", "a.md")
	h := st.HistoryReader()
	other, _ := historyReaderRepo(t, "c.md")
	st.Cfg.Data = other.Cfg.Data
	head, ok := h.Head()
	if head != shas[2] || !ok {
		t.Fatalf("head %q, want %q", head, shas[2])
	}
	if stamp, err := h.Stamp(context.Background()); err != nil || stamp.IsZero() {
		t.Errorf("no stamp: %v %v", stamp, err)
	}
	all := historyReaderChanges(t, h, "", head, 0)
	want := []string{shas[2][:7] + " M a.md", shas[1][:7] + " A d/b.md", shas[0][:7] + " A a.md"}
	if len(all) < 3 || !slices.Equal(all[:3], want) {
		t.Errorf("from the start: %q", all)
	}
	if got := historyReaderChanges(t, h, "", head, 2); !slices.Equal(got, want[:2]) {
		t.Errorf("until two: %q", got)
	}
	if got := historyReaderChanges(t, h, shas[0], head, 0); !slices.Equal(got, want[:2]) {
		t.Errorf("since the first: %q", got)
	}
	if got := historyReaderChanges(t, h, shas[2], head, 0); len(got) != 0 {
		t.Errorf("since the head: %q", got)
	}
	for _, c := range [][2]string{{"", "--all"}, {"--all", head}, {shas[0] + ".." + head, head}, {strings.Repeat("0", 40), head}} {
		if h.Changes(c[0], c[1], func(history.LogRecord) bool { return false }) == nil {
			t.Errorf("Changes(%q, %q) answered", c[0], c[1])
		}
	}
	if sha, ok := (HistoryReader{gitrepo.Repo{Dir: t.TempDir()}, &gitstore.DraftMap{}}).Head(); sha != "" || ok {
		t.Errorf("a head outside a repository: %q %v", sha, ok)
	}
	unborn := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", unborn).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if sha, ok := (HistoryReader{gitrepo.Repo{Dir: unborn}, &gitstore.DraftMap{}}).Head(); sha != "" || !ok {
		t.Errorf("a repository of no commit yet: %q %v", sha, ok)
	}
	// Without the wiki's drafts it reads nothing (its Unversioned would
	// name every draft's writer nobody).
	if sha, ok := (HistoryReader{gitrepo.Repo{Dir: unborn}, nil}).Head(); sha != "" || ok {
		t.Errorf("a reader without the drafts: %q %v", sha, ok)
	}
}

// CommittedSince: whether a commit after one touched a folder; ok false
// for a commit git doesn't have, or a rev that is none.
func TestCommittedSince(t *testing.T) {
	t.Parallel()
	st, shas := historyReaderRepo(t, "d/a.md", "e/b.md", "e/c.md")
	for _, c := range []struct {
		sha           string
		folders       []string
		committed, ok bool
	}{
		{shas[0], []string{"d"}, false, true},
		{shas[0], []string{"e"}, true, true},
		{shas[0], []string{"d", "e"}, true, true},
		{shas[0], nil, true, true},
		{shas[2], []string{"e"}, false, true},
		{shas[0][:7] + "^", []string{"d"}, true, true},
		{strings.Repeat("0", 40), []string{"d"}, false, false},
		{"--all", []string{"d"}, false, false},
	} {
		if committed, ok := st.CommittedSince(c.sha, c.folders...); committed != c.committed || ok != c.ok {
			t.Errorf("CommittedSince(%.9s, %v) = %v %v", c.sha, c.folders, committed, ok)
		}
	}
}

// AllCommitted says what git status says, a repository inside the wiki
// too (which the Uncommitted list leaves out: it is no file); without
// git, ok false. It asks of a list too long for one command line in
// shares.
func TestAllCommittedAndUncommittedInShares(t *testing.T) {
	t.Parallel()
	st, _ := historyReaderRepo(t, "d/a.md")
	if all, ok := st.AllCommitted("d"); !all || !ok {
		t.Errorf("committed: %v %v", all, ok)
	}
	if out, err := exec.Command("git", "init", "-q", filepath.Join(st.Cfg.Data, "d", "n")).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	if all, ok := st.AllCommitted("d"); all || !ok {
		t.Errorf("with a repository inside: %v %v", all, ok)
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "d", "a.md"), []byte("# changed\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	long := make([]string, 30000)
	for i := range long {
		long[i] = "d/" + strings.Repeat("x", 90) + Itoa(i) + ".md"
	}
	if all, ok := st.AllCommitted(append(long, "d/a.md")...); all || !ok {
		t.Errorf("a long list: %v %v", all, ok)
	}
	st.Cfg.Caps.History = false
	if _, ok := st.AllCommitted("d"); ok {
		t.Error("answered without git")
	}
}

// A HistoryReader no Store made (its zero value) is bound to no
// repository: it reads none, not the one the process runs in.
func TestHistoryReaderOfNoRepositoryReadsNone(t *testing.T) {
	st, _ := historyReaderRepo(t, "a.md")
	t.Chdir(st.Cfg.Data)
	var h HistoryReader
	if sha, ok := h.Head(); sha != "" || ok {
		t.Errorf("Head: %q %v", sha, ok)
	}
	if stamp, err := h.Stamp(context.Background()); !stamp.IsZero() || err == nil {
		t.Errorf("Stamp: %v %v", stamp, err)
	}
	seen := 0
	if err := h.Changes("", "HEAD", func(history.LogRecord) bool { seen++; return false }); err == nil || seen != 0 {
		t.Errorf("Changes: %v, %d commits", err, seen)
	}
}
