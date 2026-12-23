package store

import (
	"fmt"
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
	st = gitStoreRepo(t)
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
	_, err := portText(st, changed, "a.md")
	say("TextAt", err == nil)
	_, err = portBlob(st, changed, "u.bin")
	say("OpenAt", err == nil)
	_, err = portChangesOf(st, []string{moved}, false)
	say("Changes", err == nil)
	_, err = portChangesOf(st, []string{moved}, true)
	say("Changes with moves", err == nil)
	_, _, _, err = portRenamedTo(st, moved, "b.md")
	say("RenamedTo", err == nil)
	_, err = portIDs(st, storage.LogAsk{Rel: "b.md", Max: 2})
	say("Log of a file", err == nil)
	_, err = portChanges(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(wrote), Files: true})
	say("Log after a version", err == nil)
	_, err = portChanges(st, storage.LogAsk{In: storage.Whole(), Files: true})
	say("Log from the first", err == nil)
	_, err = portChanges(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(changed)})
	say("Log after the older of two", err == nil)
	_, err = portChanges(st, storage.LogAsk{In: storage.Whole(), Max: 3})
	say("Log of the latest", err == nil)
	return wrong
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

// The reads answer what the history says: a file at a version and its
// parent, byte for byte for an upload; a move as a removal and an
// addition in the order of their names, and as a rename with its lines;
// the latest versions; a version's diff and a range's across the move.
func TestVersionReadsAnswer(t *testing.T) {
	t.Parallel()
	st, wrote, changed, moved := versionReadsRepo(t)
	parent := string(versionReadsChange(t, st, moved).Parents[0])
	if text, err := portText(st, parent, "a.md"); err != nil || !strings.HasSuffix(text, "two\n") {
		t.Errorf("TextAt of a at moved's parent: %q %v", text, err)
	}
	if text, err := portText(st, moved, "a.md"); err == nil {
		t.Errorf("TextAt of a at the move itself: %q", text)
	}
	if blob, err := portBlob(st, changed, "u.bin"); err != nil || string(blob) != "one\r\ntwo\r\n" {
		t.Errorf("OpenAt: %q %v", blob, err)
	}
	if got := FilesOf(versionReadsChange(t, st, moved)); len(got) != 2 || got[0].Path != "a.md" || got[0].Kind != 'D' || got[1].Path != "b.md" || got[1].Kind != 'A' {
		t.Errorf("FilesOf the move: %+v", got)
	}
	if cs, err := portChangesOf(st, []string{changed}, false); err != nil || len(cs) != 1 || len(FilesOf(cs[changed])) != 1 || FilesOf(cs[changed])[0].Kind != 'M' {
		t.Errorf("Changes: %+v %v", cs, err)
	}
	if added, deleted, old, err := portRenamedTo(st, moved, "b.md"); old != "a.md" || added != 0 || deleted != 0 || err != nil {
		t.Errorf("RenamedTo: %s +%d -%d %v", old, added, deleted, err)
	}
	if _, _, old, err := portRenamedTo(st, changed, "b.md"); old != "" || err != nil {
		t.Errorf("RenamedTo of a commit that didn't touch b.md: %q %v", old, err)
	}
	if got, err := portIDs(st, storage.LogAsk{In: storage.Whole(), Max: 2}); err != nil || !slices.Equal(got, []string{moved, changed}) {
		t.Errorf("the latest two: %v %v", got, err)
	}
	if got, err := portIDs(st, storage.LogAsk{In: storage.Whole(), Max: 3}); err != nil || len(got) != 3 || got[0] != moved || got[1] != changed || slices.Contains(got, wrote) {
		t.Errorf("the latest three, newest first: %v %v", got, err)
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
		if err := os.Rename(filepath.Join(gitStoreMain(st).dir(), ".git"), filepath.Join(gitStoreMain(st).dir(), ".git-away")); err != nil {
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

// Where the history can't give a version's own commit (its log fails),
// Change says it couldn't, never a commit with no parent; where the count
// of a move's lines fails, the log of the moved file is an error, never
// "no rename".
func TestVersionReadsRefuseWhereOnePartFails(t *testing.T) {
	st, _, changed, moved := versionReadsRepo(t)
	deletedHistoryFailingGit(t, "--no-walk")
	if h, ctx, cancel, err := portHistory(st); err != nil {
		t.Fatal(err)
	} else if c, err := h.Change(ctx, storage.Version(changed)); err == nil {
		t.Errorf("Change: %+v", c)
		cancel()
	} else {
		cancel()
	}
	if got, err := portIDs(st, storage.LogAsk{Rel: "b.md", Max: 3}); err != nil || !slices.Equal(got, []string{moved}) {
		t.Errorf("the log of b, readable: %v %v", got, err)
	}

	deletedHistoryFailingGit(t, "diff-tree")
	if added, deleted, old, err := portRenamedTo(st, moved, "b.md"); err == nil {
		t.Errorf("RenamedTo: %s +%d -%d", old, added, deleted)
	}
}

// A merge whose one parent sees a move of x.md to y.md and whose other
// sees x.md removed lists x.md once in FilesOf, as git's list of
// each parent's files, each file once, did.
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
}

// A page of 400 versions: the history's Changes of them all, moves found
// or not (a page history's, every version of the page), cost about what one diff-tree
// --stdin of them all costs, as before B6.4a2b (once a Change a version,
// 5 s against 12 ms: owed point 8). The limit is 20 times that one
// diff-tree, but never under a second: the Go side runs under -race and
// beside pytest in ./run.sh test, which slows it and not git, so 20 times
// a 12 ms diff-tree failed now and then (2026-12-13: 258.8 ms against
// 253.6 ms); a second still catches the 5 s.
func TestChangesOfManyVersionsCostAboutOneGit(t *testing.T) {
	st := gitStoreRepo(t)
	n := 400
	var b strings.Builder
	for i := range n {
		text := fmt.Sprintf("# A\nversion %d\n", i)
		fmt.Fprintf(&b, "commit refs/heads/main\ncommitter a <a@b> %d +0000\ndata 1\nx\n", 1700000000+i)
		fmt.Fprintf(&b, "M 100644 inline a.md\ndata %d\n%s\n", len(text), text)
	}
	if r := gitStoreMain(st).RunGitIn(time.Minute, b.String(), "fast-import", "--quiet"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	versionReadsGit(t, st, "symbolic-ref", "HEAD", "refs/heads/main")
	shas := strings.Fields(versionReadsGit(t, st, "rev-list", "HEAD"))
	start := time.Now()
	if r := gitStoreMain(st).RunGitIn(time.Minute, strings.Join(shas, "\n")+"\n", "diff-tree", "--stdin", "--root", "-m", "-r", "--name-status", "--no-renames", "-z"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	one := time.Since(start)
	start = time.Now()
	got, err := portChangesOf(st, shas, false)
	changes := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	if _, err := portChangesOf(st, shas, true); err != nil {
		t.Fatal(err)
	}
	renames := time.Since(start)
	t.Logf("%d versions: one diff-tree %v, Changes %v, with moves %v", n, one, changes, renames)
	if len(got) != n {
		t.Errorf("%d of %d versions answered", len(got), n)
	}
	if limit := max(20*one, time.Second); changes > limit || renames > limit {
		t.Errorf("Changes %v, with moves %v of %d versions; one diff-tree %v", changes, renames, n, one)
	}
}

// versionReadsGit: git run in st's wiki, its output trimmed; fails the
// test where git does.
func versionReadsGit(t *testing.T, st *Store, args ...string) string {
	t.Helper()
	r := gitStoreMain(st).RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// Where the history's read fails after it handed out some commits (git's
// log gives them all, then fails), Changes is an error, moves found or
// not: never the commits read before the failure as all there is.
func TestChangesFailingPartWayRefuse(t *testing.T) {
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
	for _, moves := range []bool{false, true} {
		if got, err := portChangesOf(st, shas, moves); err == nil {
			t.Errorf("Changes (moves %v): %v, want an error", moves, got)
		}
	}
}

// History's TextAt, which seven callers above the store read a file's past
// text by: its line ends "\n" (an upload's "\r\n" too, where OpenAt keeps
// the bytes), and none for a sha no version is, or a file the version
// doesn't have (owed 6 of B6.4b1a's review).
func TestVersionReadsTextAtReadsTextWithItsLineEnds(t *testing.T) {
	t.Parallel()
	st, wrote, changed, _ := versionReadsRepo(t)
	if text, err := portText(st, changed, "u.bin"); err != nil || text != "one\ntwo\n" {
		t.Errorf("TextAt of u.bin: %q %v", text, err)
	}
	if text, err := portText(st, wrote, "a.md"); err != nil || strings.HasSuffix(text, "two\n") {
		t.Errorf("TextAt of a as first written: %q %v", text, err)
	}
	for what, ask := range map[string][2]string{
		"no such version":    {"0000000", "a.md"},
		"not in the version": {wrote, "u.bin"},
	} {
		if text, err := portText(st, ask[0], ask[1]); err == nil {
			t.Errorf("%s: %q", what, text)
		}
	}
}
