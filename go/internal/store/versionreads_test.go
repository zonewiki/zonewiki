package store

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// versionReadsRepo: a wiki whose a.md is written (wrote), an upload with
// "\r\n" in it put beside it, a.md changed (changed), then moved to b.md
// (moved), one commit each.
func versionReadsRepo(t *testing.T) (st *Store, wrote, changed, moved string) {
	t.Helper()
	st = pageHistoryRepo(t)
	text := "# A\nsome lines to keep it the same file\nand more of them\n"
	wrote = pageHistoryWrite(t, st, "a.md", text, "Create a")
	pageHistoryWrite(t, st, "u.bin", "one\r\ntwo\r\n", "Upload u")
	changed = pageHistoryWrite(t, st, "a.md", text+"two\n", "Update a")
	moved = pageHistoryRename(t, st, "a.md", "b.md")
	return st, wrote, changed, moved
}

// versionReadsNone: whether each read the store hands on to the history
// says it couldn't (ok false, an error, or none where its callers take
// none for that), never what it would answer with the history readable;
// what answered otherwise, one line each.
func versionReadsNone(st *Store, wrote, changed, moved string) []string {
	var wrong []string
	say := func(what string, bad bool) {
		if bad {
			wrong = append(wrong, what)
		}
	}
	a, b := filepath.Join(st.Cfg.Data, "a.md"), filepath.Join(st.Cfg.Data, "b.md")
	_, ok := st.GitShow(changed, a)
	say("GitShow", ok)
	_, ok = st.GitBlob(changed, "u.bin")
	say("GitBlob", ok)
	say("CommitsChanges", len(st.CommitsChanges([]string{moved})) != 0)
	say("CommitsRenames", len(st.CommitsRenames([]string{moved})) != 0)
	_, _, _, err := st.RenamedTo(moved, "b.md")
	say("RenamedTo", err == nil)
	say("HistoryOf", st.HistoryOf(nil, "b.md", 2) != nil)
	_, ok = st.HistorySince(wrote)
	say("HistorySince", ok)
	_, ok = st.HistorySince("")
	say("HistorySince from the first", ok)
	say("OldestCommit", st.OldestCommit([]string{changed, wrote}) != "")
	say("LatestShas", len(st.LatestShas(3)) != 0)
	say("NewestFirst", len(st.NewestFirst(3)) != 0)
	_, ok = st.gitDiff(changed, a)
	say("gitDiff", ok)
	_, ok = st.GitDiffRange(wrote, moved, a, b)
	say("GitDiffRange", ok)
	_, _, ok = st.PageChange("b.md", b)
	say("PageChange", ok)
	return wrong
}

// versionReadsChange: the version sha as the wiki's history has it,
// failing the test where it can't say.
func versionReadsChange(t *testing.T, st *Store, sha string) storage.Change {
	t.Helper()
	h, ctx, cancel, err := st.history()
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

// The reads answer what the history says: a file at a version and its
// parent ("^"), byte for byte for an upload; a move as a removal and an
// addition in the order of their names, and as a rename with its lines;
// the latest versions; a version's diff and a range's across the move.
func TestVersionReadsAnswer(t *testing.T) {
	t.Parallel()
	st, wrote, changed, moved := versionReadsRepo(t)
	a, b := filepath.Join(st.Cfg.Data, "a.md"), filepath.Join(st.Cfg.Data, "b.md")
	if text, ok := st.GitShow(moved+"^", a); !ok || !strings.HasSuffix(text, "two\n") {
		t.Errorf("GitShow of a at moved^: %q %v", text, ok)
	}
	if text, ok := st.GitShow("HEAD", a); ok {
		t.Errorf("GitShow of a at HEAD, after its move: %q", text)
	}
	if text, ok := st.GitShow("HEAD~1", a); ok {
		t.Errorf("GitShow of a revision no commitRev: %q", text)
	}
	if blob, ok := st.GitBlob(changed, "u.bin"); !ok || string(blob) != "one\r\ntwo\r\n" {
		t.Errorf("GitBlob: %q %v", blob, ok)
	}
	if got := FilesOf(versionReadsChange(t, st, moved)); len(got) != 2 || got[0].Path != "a.md" || got[0].Kind != 'D' || got[1].Path != "b.md" || got[1].Kind != 'A' {
		t.Errorf("FilesOf the move: %+v", got)
	}
	if got := st.CommitsChanges([]string{changed, "--all"}); len(got) != 1 || len(got[changed]) != 1 || got[changed][0].Kind != 'M' {
		t.Errorf("CommitsChanges: %+v", got)
	}
	if added, deleted, old, err := st.RenamedTo(moved, "b.md"); old != "a.md" || added != 0 || deleted != 0 || err != nil {
		t.Errorf("RenamedTo: %s +%d -%d %v", old, added, deleted, err)
	}
	if _, _, old, err := st.RenamedTo(changed, "b.md"); old != "" || err != nil {
		t.Errorf("RenamedTo of a commit that didn't touch b.md: %q %v", old, err)
	}
	if got := st.LatestShas(2); len(got) != 2 || !got[moved] || !got[changed] {
		t.Errorf("LatestShas: %v", got)
	}
	if got := st.NewestFirst(3); len(got) != 3 || got[moved] != 0 || got[changed] != 1 || slices.Contains(slices.Collect(maps.Keys(got)), wrote) {
		t.Errorf("NewestFirst: %v", got)
	}
	if len(st.LatestShas(0)) != 0 || len(st.NewestFirst(0)) != 0 || st.HistoryOf(nil, "b.md", 0) != nil {
		t.Error("none asked: some")
	}
	if d, ok := st.gitDiff(moved, b, a); !ok || !strings.Contains(d, "rename from a.md") {
		t.Errorf("gitDiff of the move: %q %v", d, ok)
	}
	if d, ok := st.GitDiffRange(wrote, "HEAD", a, b); !ok || !strings.Contains(d, "+two") {
		t.Errorf("GitDiffRange across the move: %q %v", d, ok)
	}
	if _, at, ok := st.PageChange("b.md", b); !ok || at.IsZero() {
		t.Errorf("PageChange of b: %v %v", at, ok)
	}
}

// Each read says it couldn't where every git it runs fails, where the
// wiki's .git is gone under a running wiki, and where the wiki's folder
// is: never "none there", "no history" or an empty diff.
func TestVersionReadsRefuseWhereTheHistoryCant(t *testing.T) {
	t.Run("git fails", func(t *testing.T) {
		st, wrote, changed, moved := versionReadsRepo(t)
		deletedHistoryFailingGit(t, "rev-parse", "log", "cat-file", "ls-tree", "diff-tree", "merge-base", "hash-object", "show", "diff", "status")
		if wrong := versionReadsNone(st, wrote, changed, moved); len(wrong) > 0 {
			t.Errorf("answered: %v", wrong)
		}
	})
	t.Run(".git gone", func(t *testing.T) {
		st, wrote, changed, moved := versionReadsRepo(t)
		if err := os.Rename(filepath.Join(st.Cfg.Data, ".git"), filepath.Join(st.Cfg.Data, ".git-away")); err != nil {
			t.Fatal(err)
		}
		if wrong := versionReadsNone(st, wrote, changed, moved); len(wrong) > 0 {
			t.Errorf("answered: %v", wrong)
		}
	})
	t.Run("folder gone", func(t *testing.T) {
		st, wrote, changed, moved := versionReadsRepo(t)
		st.Cfg.Data = filepath.Join(t.TempDir(), "gone")
		if wrong := versionReadsNone(st, wrote, changed, moved); len(wrong) > 0 {
			t.Errorf("answered: %v", wrong)
		}
	})
}

// Where the history can't give oldest's own commit (its log fails), but
// would give the versions after it, HistorySince says it couldn't, never
// the whole log as for a commit with no parent; where the count of a
// move's lines fails, RenamedTo is an error, never "no rename".
func TestVersionReadsRefuseWhereOnePartFails(t *testing.T) {
	st, _, changed, moved := versionReadsRepo(t)
	deletedHistoryFailingGit(t, "--no-walk")
	if h, ok := st.HistorySince(changed); ok {
		t.Errorf("HistorySince: %v", h)
	}
	if got := st.HistoryOf(nil, "b.md", 3); !slices.Equal(got, []string{moved}) {
		t.Errorf("HistoryOf b, its log readable: %v", got)
	}

	deletedHistoryFailingGit(t, "diff-tree")
	if added, deleted, old, err := st.RenamedTo(moved, "b.md"); err == nil {
		t.Errorf("RenamedTo: %s +%d -%d", old, added, deleted)
	}
}

// A merge whose one parent sees a move of x.md to y.md and whose other
// sees x.md removed lists x.md once in CommitsChanges, as git's list of
// each parent's files, each file once, did.
func TestCommitsChangesOfAMergeListsEachFileOnce(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	text := "# X\nsome lines to keep it the same file\nand more of them\n"
	pageHistoryWrite(t, st, "x.md", text, "Create x")
	git := func(args ...string) {
		t.Helper()
		if r := st.RunGit(args...); r.Code != 0 {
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
	got := st.CommitsChanges([]string{merge})[merge]
	seen := map[string]int{}
	for _, f := range got {
		seen[f.Path]++
	}
	if seen["x.md"] != 1 || seen["y.md"] != 1 {
		t.Errorf("the merge's files: %+v, want x.md and y.md once each", got)
	}
}

// A page of 400 versions: CommitsChanges and CommitsRenames (a page
// history's, every version of the page) cost about what one diff-tree
// --stdin of them all costs, as before B6.4a2b (once a Change a version,
// 5 s against 12 ms: owed point 8); 20 times it is ample headroom.
func TestCommitsChangesOfManyVersionsCostAboutOneGit(t *testing.T) {
	st := pageHistoryRepo(t)
	n := 400
	var b strings.Builder
	for i := range n {
		text := fmt.Sprintf("# A\nversion %d\n", i)
		fmt.Fprintf(&b, "commit refs/heads/main\ncommitter a <a@b> %d +0000\ndata 1\nx\n", 1700000000+i)
		fmt.Fprintf(&b, "M 100644 inline a.md\ndata %d\n%s\n", len(text), text)
	}
	if r := st.RunGitIn(time.Minute, b.String(), "fast-import", "--quiet"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	versionReadsGit(t, st, "symbolic-ref", "HEAD", "refs/heads/main")
	shas := strings.Fields(versionReadsGit(t, st, "rev-list", "HEAD"))
	start := time.Now()
	if r := st.RunGitIn(time.Minute, strings.Join(shas, "\n")+"\n", "diff-tree", "--stdin", "--root", "-m", "-r", "--name-status", "--no-renames", "-z"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	one := time.Since(start)
	start = time.Now()
	got := st.CommitsChanges(shas)
	changes := time.Since(start)
	start = time.Now()
	st.CommitsRenames(shas)
	renames := time.Since(start)
	t.Logf("%d versions: one diff-tree %v, CommitsChanges %v, CommitsRenames %v", n, one, changes, renames)
	if len(got) != n {
		t.Errorf("%d of %d versions answered", len(got), n)
	}
	if limit := 20 * max(one, 10*time.Millisecond); changes > limit || renames > limit {
		t.Errorf("CommitsChanges %v, CommitsRenames %v of %d versions; one diff-tree %v", changes, renames, n, one)
	}
}

// versionReadsGit: git run in st's wiki, its output trimmed; fails the
// test where git does.
func versionReadsGit(t *testing.T, st *Store, args ...string) string {
	t.Helper()
	r := st.RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// Where the history's read fails after it handed out some commits (git's
// log gives them all, then fails), CommitsChanges and CommitsRenames have
// none: never the commits read before the failure as all there is.
func TestCommitsChangesFailingPartWayHaveNone(t *testing.T) {
	st, wrote, changed, moved := versionReadsRepo(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in log) " + real + " \"$@\"; echo 'fatal: failing on purpose' >&2; exit 128;; esac; done\nexec " + real + " \"$@\"\n"
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	shas := []string{wrote, changed, moved}
	if got := st.CommitsChanges(shas); len(got) != 0 {
		t.Errorf("CommitsChanges: %v, want none", got)
	}
	if got := st.CommitsRenames(shas); len(got) != 0 {
		t.Errorf("CommitsRenames: %v, want none", got)
	}
}

// GitShow, which seven callers above the store read a file's past text
// by: its line ends "\n" (an upload's "\r\n" too, where GitBlob keeps the
// bytes), and none for a file outside the wiki, a sha no version is, or a
// file the version doesn't have (owed 6 of B6.4b1a's review).
func TestVersionReadsGitShowReadsTextWithItsLineEnds(t *testing.T) {
	t.Parallel()
	st, wrote, changed, _ := versionReadsRepo(t)
	if text, ok := st.GitShow(changed, filepath.Join(st.Cfg.Data, "u.bin")); !ok || text != "one\ntwo\n" {
		t.Errorf("GitShow of u.bin: %q %v", text, ok)
	}
	if text, ok := st.GitShow(wrote, filepath.Join(st.Cfg.Data, "a.md")); !ok || strings.HasSuffix(text, "two\n") {
		t.Errorf("GitShow of a as first written: %q %v", text, ok)
	}
	for what, ask := range map[string][2]string{
		"outside the wiki":   {changed, filepath.Join(filepath.Dir(st.Cfg.Data), "a.md")},
		"no such version":    {"0000000", filepath.Join(st.Cfg.Data, "a.md")},
		"not in the version": {wrote, filepath.Join(st.Cfg.Data, "u.bin")},
	} {
		if text, ok := st.GitShow(ask[0], ask[1]); ok {
			t.Errorf("%s: %q", what, text)
		}
	}
}
