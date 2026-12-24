package store

import (
	"testing"
	"zonewiki/internal/storage"
)

// versionReadsRepo: a wiki whose a.md is written (wrote), an upload with
// "\r\n" in it put beside it, a.md changed (changed), then moved to b.md
// (moved), one commit each.
func versionReadsRepo(t *testing.T) (st *Store, wrote, changed, moved string) {
	t.Helper()
	st = gitStoreRepo(t)
	text := "# A\nsome lines to keep it the same file\nand more of them\n"
	wrote = pageHistoryWrite(t, st, "a.md", text, "Create a")
	pageHistoryWrite(t, st, "u.bin", "one\r\ntwo\r\n", "Upload u")
	changed = pageHistoryWrite(t, st, "a.md", text+"two\n", "Update a")
	moved = pageHistoryRename(t, st, "a.md", "b.md")
	return st, wrote, changed, moved
}

// versionReadsChange: the version sha as the wiki's history has it,
// failing the test where it can't say.
func versionReadsChange(t *testing.T, st *Store, sha string) storage.Change {
	t.Helper()
	h, ctx, cancel, err := portHistory(st)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	c, err := h.Change(ctx, storage.Version(sha))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A merge whose one parent sees a move of x.md to y.md and whose other
// sees x.md removed lists x.md once in FilesOf, as git's list of
// each parent's files, each file once, did; a version's move is a removal
// of its old name and an addition of its new one.
func TestFilesOfAMergeListEachFileOnce(t *testing.T) {
	t.Parallel()
	st := gitStoreRepo(t)
	text := "# X\nsome lines to keep it the same file\nand more of them\n"
	pageHistoryWrite(t, st, "x.md", text, "Create x")
	git := func(args ...string) {
		t.Helper()
		if r := gitStoreMain(st).RunGit(args...); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	git("checkout", "-q", "-b", "side")
	pageHistoryWrite(t, st, "y.md", text, "Copy x to y")
	git("checkout", "-q", "-")
	pageHistoryWrite(t, st, "z.md", "# Z\n", "Create z")
	git("merge", "-q", "--no-ff", "--no-commit", "side")
	git("rm", "-q", "x.md")
	git("commit", "-q", "-m", "Merge side, x gone")
	merge := pageHistoryHead(t, st)
	cs, err := portChangesOf(st, []string{merge}, false)
	if err != nil {
		t.Fatal(err)
	}
	got := FilesOf(cs[merge])
	seen := map[string]int{}
	for _, f := range got {
		seen[f.Path]++
	}
	if seen["x.md"] != 1 || seen["y.md"] != 1 {
		t.Errorf("the merge's files: %+v, want x.md and y.md once each", got)
	}
	wiki, _, _, moved := versionReadsRepo(t)
	if got := FilesOf(versionReadsChange(t, wiki, moved)); len(got) != 2 || got[0] != (FileChange{Path: "a.md", Kind: 'D'}) || got[1] != (FileChange{Path: "b.md", Kind: 'A'}) {
		t.Errorf("a move's files: %+v, want a.md removed and b.md added", got)
	}
}
