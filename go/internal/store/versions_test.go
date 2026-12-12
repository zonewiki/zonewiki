package store

import (
	"path/filepath"
	"strings"
	"testing"
)

// versionsPage: a page a.md written twice, renamed to c.md, written again
// and deleted, each a commit; its entries newest first, as a page's log
// gives them (each with the path the commit left it at), and the commits.
// (A version's text, path and IsCurrent are content's: content/versions_test.go.)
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
