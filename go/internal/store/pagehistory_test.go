package store

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// pageHistoryRepo: a store with git on, its wiki a repository with its
// first commit, for the tests of a page's history (pagehistory.go).
func pageHistoryRepo(t *testing.T) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.GitEnabled = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return st
}

// pageHistoryWrite writes text to the file rel and, with a message,
// commits it; its commit's id ("" without a message).
func pageHistoryWrite(t *testing.T, st *Store, rel, text, message string) string {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	if message == "" {
		return ""
	}
	if err := st.GitCommit("", message, p); err != nil {
		t.Fatal(err)
	}
	return pageHistoryHead(t, st)
}

// pageHistoryHead: the commit HEAD is at.
func pageHistoryHead(t *testing.T, st *Store) string {
	t.Helper()
	r := st.RunGit("rev-parse", "HEAD")
	if r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// pageHistoryRename renames the file from to to and commits it; the commit.
func pageHistoryRename(t *testing.T, st *Store, from, to string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(st.Cfg.Data, filepath.FromSlash(to))), 0o777); err != nil {
		t.Fatal(err)
	}
	if r := st.RunGit("mv", from, to); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := st.RunGit("commit", "-q", "-m", "Rename "+from); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return pageHistoryHead(t, st)
}

// A file's log: newest first, what each commit did to it, at most max,
// from before a commit on; no rename followed.
func TestFileLogReadsOneFilesCommits(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	first := pageHistoryWrite(t, st, "a.md", "# A\none\n", "Create a")
	second := pageHistoryWrite(t, st, "a.md", "# A\ntwo\nthree\n", "Update a")
	pageHistoryWrite(t, st, "b.md", "# B\n", "Create b")
	log, err := st.FileLog("", "a.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 2 || log[0].Sha != second || log[1].Sha != first {
		t.Fatalf("%+v", log)
	}
	if e := log[0]; e.Created || e.Added != 2 || e.Deleted != 1 || e.Msg != "Update a" || e.Path != "a.md" {
		t.Errorf("the update: %+v", e)
	}
	if e := log[1]; !e.Created || e.Added != 2 || e.Deleted != 0 {
		t.Errorf("the creation: %+v", e)
	}
	if log, err := st.FileLog("", "a.md", 1); err != nil || len(log) != 1 || log[0].Sha != second {
		t.Errorf("at most one: %+v %v", log, err)
	}
	if log, err := st.FileLog(second, "a.md", 0); err != nil || len(log) != 1 || log[0].Sha != first {
		t.Errorf("before the update: %+v %v", log, err)
	}
	moved := pageHistoryRename(t, st, "a.md", "c.md")
	if log, err := st.FileLog("", "c.md", 0); err != nil || len(log) != 1 || log[0].Sha != moved || !log[0].Created {
		t.Errorf("no rename followed: %+v %v", log, err)
	}
}

// A log git couldn't give is an error, not a file without commits; and a
// before that isn't a commit's id is refused before git is asked.
func TestFileLogSaysWhenGitCant(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	if _, err := st.FileLog("--all", "a.md", 0); err == nil || !strings.Contains(err.Error(), "not a commit") {
		t.Errorf("an option as the commit: %v", err)
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, ".git", "HEAD"), []byte("garbage\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if log, err := st.FileLog("", "a.md", 0); err == nil {
		t.Errorf("a broken repository: %+v", log)
	}
}

// What commits renamed, old → new, from one git; a commit that renamed
// nothing has none, and what isn't a commit's id isn't asked.
func TestCommitsRenamesOfSeveralCommits(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	created := pageHistoryWrite(t, st, "a.md", "# A\nsome text to find again\n", "Create a")
	moved := pageHistoryRename(t, st, "a.md", "b/a.md")
	got := st.CommitsRenames([]string{created, moved, "--all"})
	want := map[string]map[string]string{moved: {"a.md": "b/a.md"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if got := st.CommitsRenames(nil); len(got) != 0 {
		t.Errorf("none asked: %v", got)
	}
}

// A page's uncommitted change as a patch: all of a file git never saw, a
// committed file's change, none for a file as committed.
func TestUncommittedDiffOfAPage(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	path := filepath.Join(st.Cfg.Data, "a.md")
	pageHistoryWrite(t, st, "a.md", "# A\nnew\n", "")
	if d, err := st.UncommittedDiff(path); err != nil || !strings.Contains(d, "+# A\n+new") {
		t.Errorf("never committed: %q %v", d, err)
	}
	pageHistoryWrite(t, st, "a.md", "# A\nnew\n", "Create a")
	if d, err := st.UncommittedDiff(path); err != nil || d != "" {
		t.Errorf("as committed: %q %v", d, err)
	}
	pageHistoryWrite(t, st, "a.md", "# A\nchanged\n", "")
	if d, err := st.UncommittedDiff(path); err != nil || !strings.Contains(d, "-new\n+changed") {
		t.Errorf("changed: %q %v", d, err)
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, ".git", "HEAD"), []byte("garbage\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if d, err := st.UncommittedDiff(path); err == nil {
		t.Errorf("a broken repository: %q, no error", d)
	}
}

// Whether a page's file is uncommitted, and else when it was committed
// last under its name.
func TestPageChangeOfAPage(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	path := filepath.Join(st.Cfg.Data, "a.md")
	pageHistoryWrite(t, st, "a.md", "# A\n", "")
	if dirty, at, ok := st.PageChange("a.md", path); !dirty || !at.IsZero() || !ok {
		t.Errorf("never committed: %v %v", dirty, at)
	}
	pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	if dirty, at, ok := st.PageChange("a.md", path); dirty || at.IsZero() || !ok {
		t.Errorf("committed: %v %v", dirty, at)
	}
	pageHistoryWrite(t, st, "a.md", "# A\nmore\n", "")
	if dirty, _, ok := st.PageChange("a.md", path); !dirty || !ok {
		t.Error("changed: not dirty")
	}
	if dirty, at, ok := st.PageChange("b.md", filepath.Join(st.Cfg.Data, "b.md")); dirty || !at.IsZero() || !ok {
		t.Errorf("no such file: %v %v", dirty, at)
	}
}

// Where git fails, PageChange says it couldn't (ok false), so that its
// answer is not kept as the page's (F6).
func TestPageChangeSaysWhenGitFails(t *testing.T) {
	st := pageHistoryRepo(t)
	path := filepath.Join(st.Cfg.Data, "a.md")
	pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	realPath := os.Getenv("PATH")
	for _, sub := range []string{"status", "log"} {
		deletedHistoryFailingGit(t, sub)
		if _, _, ok := st.PageChange("a.md", path); ok {
			t.Errorf("%s failing: ok", sub)
		}
		t.Setenv("PATH", realPath)
	}
	if dirty, at, ok := st.PageChange("a.md", path); dirty || at.IsZero() || !ok {
		t.Errorf("git answering: %v %v %v", dirty, at, ok)
	}
}

// pageHistoryDiffs: what each operation that diffs a page says of a's
// change: committed "one" → "two" (then renamed to b.md with a line more),
// and uncommitted, as a change of a committed file and as a new file.
func pageHistoryDiffs(t *testing.T, st *Store) map[string]string {
	t.Helper()
	pageHistoryWrite(t, st, "a.md", "# A\none\nsome lines to keep it the same file\nand more of them\n", "Create a")
	created := pageHistoryHead(t, st)
	changed := pageHistoryWrite(t, st, "a.md", "# A\ntwo\nsome lines to keep it the same file\nand more of them\n", "Update a")
	a, b := filepath.Join(st.Cfg.Data, "a.md"), filepath.Join(st.Cfg.Data, "b.md")
	if err := os.Rename(a, b); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("# A\ntwo\nsome lines to keep it the same file\nand more of them\nthree\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := st.GitCommit("", "Rename a", a, b); err != nil {
		t.Fatal(err)
	}
	renamed := pageHistoryHead(t, st)
	got := map[string]string{}
	got["VersionDiff"], _ = st.gitDiff(changed, a)
	got["GitDiffRange"], _ = st.GitDiffRange(created, changed, a, a)
	log, err := st.FileLog("", "a.md", 0)
	if err != nil || len(log) != 3 {
		t.Fatalf("a's log: %+v %v", log, err)
	}
	got["FileLog"] = fmt.Sprintf("+%d -%d", log[1].Added, log[1].Deleted)
	added, deleted, old, err := st.RenamedTo(renamed, "b.md")
	got["RenamedTo"] = fmt.Sprintf("%s +%d -%d %v", old, added, deleted, err)
	got["CommitsRenames"] = fmt.Sprint(st.CommitsRenames([]string{renamed}))
	pageHistoryWrite(t, st, "b.md", "# A\nfour\nsome lines to keep it the same file\nand more of them\nthree\n", "")
	got["UncommittedDiff"] = must(st.UncommittedDiff(b))
	pageHistoryWrite(t, st, "c.md", "# C\nnew\n", "")
	got["UncommittedDiff new"] = must(st.UncommittedDiff(filepath.Join(st.Cfg.Data, "c.md")))
	return got
}

// pageHistoryDiffsRaw: whether got (pageHistoryDiffs) is the files' own
// text and counts, as git diffs them without the repository's settings.
func pageHistoryDiffsRaw(t *testing.T, got map[string]string) {
	t.Helper()
	want := map[string]string{
		"VersionDiff":         "-one\n+two",
		"GitDiffRange":        "-one\n+two",
		"FileLog":             "+1 -1",
		"RenamedTo":           "a.md +1 -0 <nil>",
		"CommitsRenames":      "a.md:b.md",
		"UncommittedDiff":     "-two\n+four",
		"UncommittedDiff new": "+# C\n+new",
	}
	for _, op := range pageHistoryKeys(want) {
		if !strings.Contains(got[op], want[op]) {
			t.Errorf("%s: %q, want it to have %q", op, got[op], want[op])
		}
	}
}

// pageHistoryKeys: m's keys, sorted.
func pageHistoryKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// A page's diffs are of its own text, whatever a .gitattributes committed
// in the wiki says (a sync or a hand edit can put one there): "-diff"
// made each a "Binary files … differ" and its counts 0.
func TestPageDiffsIgnoreACommittedGitattributes(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	pageHistoryWrite(t, st, ".gitattributes", "*.md -diff\n", "Attributes")
	pageHistoryDiffsRaw(t, pageHistoryDiffs(t, st))
}

// A page's diffs are of its own text, whatever the repository's config
// says: an external diff program (diff.external), or a text conversion
// (textconv, for an attribute .git/info/attributes gives, which Zonewiki
// keeps reading: it writes that file itself).
func TestPageDiffsIgnoreTheRepositorysDiffPrograms(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	for _, kv := range [][2]string{{"diff.external", "echo EXTERNAL"}, {"diff.shout.textconv", "tr a-z A-Z <"}} {
		if r := st.RunGit("config", kv[0], kv[1]); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	info := filepath.Join(st.Cfg.Data, ".git", "info", "attributes")
	old, _ := os.ReadFile(info)
	if err := os.WriteFile(info, append(old, "*.md diff=shout\n"...), 0o666); err != nil {
		t.Fatal(err)
	}
	pageHistoryDiffsRaw(t, pageHistoryDiffs(t, st))
}

// Where git can't say what the empty tree is, a diff goes on without it
// (as before), and the wiki's diffs of the next minute don't ask again,
// each one git more; after it, git is asked again, so that one git that
// timed out doesn't leave the attributes rule off until a restart.
func TestEmptyTreeIDAskedOnceWhereGitCant(t *testing.T) {
	st := pageHistoryRepo(t)
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	st.Clock = func() time.Time { return now }
	path := os.Getenv("PATH")
	deletedHistoryFailingGit(t, "hash-object")
	if id := st.emptyTreeID(); id != "" {
		t.Fatalf("a failing git gave %q", id)
	}
	t.Setenv("PATH", path)
	now = now.Add(30 * time.Second)
	if id := st.emptyTreeID(); id != "" {
		t.Errorf("asked git again %q within the minute: every diff would ask again", id)
	}
	now = now.Add(31 * time.Second)
	if id := st.emptyTreeID(); id == "" {
		t.Errorf("not asked again after a minute: the attributes rule stays off until a restart")
	}
}

// Where git can't say whether a page was ever committed (its status
// failed), its uncommitted diff is an error: not diff-files' "" for a file
// git never saw, as if nothing had changed.
func TestUncommittedDiffSaysWhenStatusFails(t *testing.T) {
	st := pageHistoryRepo(t)
	pageHistoryWrite(t, st, "a.md", "# A\nnew\n", "")
	deletedHistoryFailingGit(t, "status")
	if d, err := st.UncommittedDiff(filepath.Join(st.Cfg.Data, "a.md")); err == nil {
		t.Errorf("status failed: %q, no error", d)
	}
}

// A page's diff in a wiki with git but no .git gives git no attribute
// source (ownEnv), which git refuses without a repository.
func TestOwnDiffWithoutARepositorySetsNoAttrSource(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.GitEnabled = true
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "env")
	script := "#!/bin/sh\necho \"${GIT_ATTR_SOURCE-none}\" >> '" + log + "'\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	st.ownDiff("", "diff", "--no-index", "--no-textconv", "--no-ext-diff", "--", "/dev/null", "/dev/null")
	data, _ := os.ReadFile(log)
	if lines := strings.Fields(string(data)); len(lines) == 0 || lines[len(lines)-1] != "none" {
		t.Errorf("git's attribute sources: %q", lines)
	}
}
