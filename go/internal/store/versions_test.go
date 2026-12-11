package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// versionsPage: a page a.md written twice, renamed to c.md, written again
// and deleted, each a commit; its entries newest first, as a page's log
// gives them (each with the path the commit left it at), and the commits.
func versionsPage(t *testing.T, st *Store) (entries []GitEntry, first, second, moved, third, gone string) {
	t.Helper()
	first = pageHistoryWrite(t, st, "a.md", "# A\none\n", "Create a")
	second = pageHistoryWrite(t, st, "a.md", "# A\ntwo\n", "Update a")
	moved = pageHistoryRename(t, st, "a.md", "c.md")
	third = pageHistoryWrite(t, st, "c.md", "# A\nthree\n", "Update c")
	if r := st.RunGit("rm", "-q", "c.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := st.RunGit("commit", "-q", "-m", "Delete c"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	gone = pageHistoryHead(t, st)
	entries = []GitEntry{{Sha: gone, Path: "c.md"}, {Sha: third, Path: "c.md"}, {Sha: moved, Path: "c.md"},
		{Sha: second, Path: "a.md"}, {Sha: first, Path: "a.md"}}
	return entries, first, second, moved, third, gone
}

// A version's path is the file's name at that commit (before a rename,
// the old one); a sha none of the entries is leaves the path as asked.
// Its text is the file at that commit, or for the commit that deleted it
// the text deleted (deleted true); a sha that isn't the page's is no
// version (ok false), not an empty text.
func TestAVersionIsReadAtItsOwnPath(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	entries, first, second, moved, third, gone := versionsPage(t, st)
	now := filepath.Join(st.Cfg.Data, "c.md")
	if got := st.VersionPath(now, entries, second[:10]); got != filepath.Join(st.Cfg.Data, "a.md") {
		t.Errorf("before the rename: %s", got)
	}
	if got := st.VersionPath(now, entries, third); got != now {
		t.Errorf("after the rename: %s", got)
	}
	other := filepath.Join(st.Cfg.Data, "other.md")
	if got := st.VersionPath(other, entries, "0123456789abcdef"); got != other {
		t.Errorf("no such version: %s", got)
	}
	for _, c := range []struct {
		sha, want string
		deleted   bool
	}{{first, "# A\none\n", false}, {second, "# A\ntwo\n", false}, {moved, "# A\ntwo\n", false},
		{third, "# A\nthree\n", false}, {gone, "# A\nthree\n", true}} {
		text, deleted, ok := st.VersionText(now, entries, c.sha)
		if !ok || text != c.want || deleted != c.deleted {
			t.Errorf("%s: %q deleted %v ok %v, want %q deleted %v", c.sha[:7], text, deleted, ok, c.want, c.deleted)
		}
	}
	if text, deleted, ok := st.VersionText(now, entries, "0123456789abcdef"); ok || text != "" || deleted {
		t.Errorf("a sha that isn't the page's: %q %v %v", text, deleted, ok)
	}
}

// A version's diff is what its commit did to the page: an edit its lines,
// a rename both names (the one before from the next older entry), and a
// sha git doesn't know is no diff (ok false), not an empty one.
func TestAVersionsDiffIsWhatItsCommitDid(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	entries, _, second, moved, third, _ := versionsPage(t, st)
	now := filepath.Join(st.Cfg.Data, "c.md")
	if d, ok := st.VersionDiff(now, entries, second); !ok || !strings.Contains(d, "-one") || !strings.Contains(d, "+two") {
		t.Errorf("the update: %v %q", ok, d)
	}
	if d, ok := st.VersionDiff(now, entries, third); !ok || !strings.Contains(d, "-two") || !strings.Contains(d, "+three") {
		t.Errorf("the update after the rename: %v %q", ok, d)
	}
	if d, ok := st.VersionDiff(now, entries, moved); !ok || !strings.Contains(d, "rename from a.md") || !strings.Contains(d, "rename to c.md") {
		t.Errorf("the rename: %v %q", ok, d)
	}
	if d, ok := st.VersionDiff(now, entries, "0123456789abcdef"); ok {
		t.Errorf("a sha git doesn't know: %q", d)
	}
	if d, ok := st.VersionDiff(filepath.Join(t.TempDir(), "x.md"), nil, second); ok {
		t.Errorf("a path outside the wiki: %q", d)
	}
}

// The newest version is current while the page holds its text: not with
// an edit on disk since, not once the file is gone, not without entries,
// and not when git can't give the version (a sha it doesn't know).
func TestIsCurrentOnlyWhileThePageHoldsTheNewestVersion(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	first := pageHistoryWrite(t, st, "a.md", "# A\none\n", "Create a")
	second := pageHistoryWrite(t, st, "a.md", "# A\ntwo\n", "Update a")
	path := filepath.Join(st.Cfg.Data, "a.md")
	entries := []GitEntry{{Sha: second, Path: "a.md"}, {Sha: first, Path: "a.md"}}
	if !st.IsCurrent(path, entries) {
		t.Error("the page as committed isn't current")
	}
	if st.IsCurrent(path, entries[1:]) {
		t.Error("an older version is current")
	}
	if st.IsCurrent(path, nil) {
		t.Error("no entries: current")
	}
	if st.IsCurrent(path, []GitEntry{{Sha: "0123456789abcdef0123456789abcdef01234567", Path: "a.md"}}) {
		t.Error("a version git can't give: current")
	}
	pageHistoryWrite(t, st, "a.md", "# A\ntwo, edited\n", "")
	if st.IsCurrent(path, entries) {
		t.Error("an edit on disk since: current")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if st.IsCurrent(path, entries) {
		t.Error("the file gone: current")
	}
}
