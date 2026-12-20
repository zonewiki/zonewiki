package store

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// pageHistoryRepo: a store with git on, its wiki a repository with its
// first commit, for the tests of a page's history (pagehistory.go).
func pageHistoryRepo(t *testing.T) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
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

// A file's log (History's Log of a Rel): newest first, what each commit
// did to it, at most Max, from before a commit on; no rename followed.
func TestFileLogReadsOneFilesCommits(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	first := pageHistoryWrite(t, st, "a.md", "# A\none\n", "Create a")
	second := pageHistoryWrite(t, st, "a.md", "# A\ntwo\nthree\n", "Update a")
	pageHistoryWrite(t, st, "b.md", "# B\n", "Create b")
	ask := func(rel string) storage.LogAsk { return storage.LogAsk{Rel: rel, Files: true, Lines: true} }
	log, err := portChanges(st, ask("a.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 2 || string(log[0].ID) != second || string(log[1].ID) != first {
		t.Fatalf("%+v", log)
	}
	if e := log[0]; len(e.Files) != 1 || e.Files[0].How == storage.Added || e.Files[0].Added != 2 || e.Files[0].Deleted != 1 || strings.TrimSpace(e.Message) != "Update a" || e.Files[0].Rel != "a.md" {
		t.Errorf("the update: %+v", e)
	}
	if e := log[1]; len(e.Files) != 1 || e.Files[0].How != storage.Added || e.Files[0].Added != 2 || e.Files[0].Deleted != 0 {
		t.Errorf("the creation: %+v", e)
	}
	atMost := ask("a.md")
	atMost.Max = 1
	if log, err := portChanges(st, atMost); err != nil || len(log) != 1 || string(log[0].ID) != second {
		t.Errorf("at most one: %+v %v", log, err)
	}
	before := ask("a.md")
	before.Before = storage.Version(second)
	if log, err := portChanges(st, before); err != nil || len(log) != 1 || string(log[0].ID) != first {
		t.Errorf("before the update: %+v %v", log, err)
	}
	moved := pageHistoryRename(t, st, "a.md", "c.md")
	if log, err := portChanges(st, ask("c.md")); err != nil || len(log) != 1 || string(log[0].ID) != moved || !slices.ContainsFunc(log[0].Files, func(f storage.FileChange) bool { return f.Rel == "c.md" && f.How == storage.Added }) {
		t.Errorf("no rename followed: %+v %v", log, err)
	}
}

// A log git couldn't give is an error, not a file without commits.
func TestFileLogSaysWhenGitCant(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, ".git", "HEAD"), []byte("garbage\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if log, err := portChanges(st, storage.LogAsk{Rel: "a.md"}); err == nil {
		t.Errorf("a broken repository: %+v", log)
	}
}

// What commits renamed, old → new, from one git's Changes; a commit that
// renamed nothing has none, and none asked reads none.
func TestChangesFindTheMovesOfSeveralCommits(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	created := pageHistoryWrite(t, st, "a.md", "# A\nsome text to find again\n", "Create a")
	moved := pageHistoryRename(t, st, "a.md", "b/a.md")
	cs, err := portChangesOf(st, []string{created, moved}, true)
	want := map[string]map[string]string{moved: {"a.md": "b/a.md"}}
	if got := portMoves(cs); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%v %v, want %v", got, err, want)
	}
	if got, err := portChangesOf(st, nil, true); err != nil || len(got) != 0 {
		t.Errorf("none asked: %v %v", got, err)
	}
}

// pageHistoryDiffs: what each operation that diffs a page says of a's
// change: committed "one" → "two" (then renamed to b.md with a line more).
// A version's and an uncommitted diff are content's (content's
// TestPageDiffsAreOfTheFilesOwnText).
func pageHistoryDiffs(t *testing.T, st *Store) map[string]string {
	t.Helper()
	pageHistoryWrite(t, st, "a.md", "# A\none\nsome lines to keep it the same file\nand more of them\n", "Create a")
	pageHistoryWrite(t, st, "a.md", "# A\ntwo\nsome lines to keep it the same file\nand more of them\n", "Update a")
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
	log, err := portChanges(st, storage.LogAsk{Rel: "a.md", Files: true, Lines: true})
	if err != nil || len(log) != 3 || len(log[1].Files) != 1 {
		t.Fatalf("a's log: %+v %v", log, err)
	}
	got["Log"] = fmt.Sprintf("+%d -%d", log[1].Files[0].Added, log[1].Files[0].Deleted)
	added, deleted, old, err := portRenamedTo(st, renamed, "b.md")
	got["RenamedTo"] = fmt.Sprintf("%s +%d -%d %v", old, added, deleted, err)
	cs, err := portChangesOf(st, []string{renamed}, true)
	got["CommitsRenames"] = fmt.Sprint(portMoves(cs), err)
	return got
}

// pageHistoryDiffsRaw: whether got (pageHistoryDiffs) is the files' own
// text and counts, as git diffs them without the repository's settings.
func pageHistoryDiffsRaw(t *testing.T, got map[string]string) {
	t.Helper()
	want := map[string]string{
		"Log":            "+1 -1",
		"RenamedTo":      "a.md +1 -0 <nil>",
		"CommitsRenames": "a.md:b.md",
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
