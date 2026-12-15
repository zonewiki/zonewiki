package content

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/pages"
	"zonewiki/internal/storage"
)

// unversionedWiki: a wiki with git holding p, q, notes/r, notes/gone,
// and bob's private x, committed; then alice's draft of p, bob's of q,
// notes/r edited by hand, notes/gone removed by hand, new.md and bob's
// new.md never committed, added.md added but not committed, "a b.md" and
// "ü.md" edited, and sub/ a repository of its own.
func unversionedWiki(t *testing.T) *Content {
	t.Helper()
	cn := importOpContent(t)
	t.Cleanup(func() { cn.ForgetDrafts("p.md", "q.md") })
	for _, rel := range []string{"p.md", "q.md", "notes/r.md", "notes/gone.md", "spaces/~/bob/x.md", "a b.md", "ü.md"} {
		pastContentCommitPage(t, cn, rel, "# "+rel+"\n", "Create "+rel)
	}
	write := func(rel, text string) {
		t.Helper()
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o666) != nil {
			t.Fatal("can't write", rel)
		}
	}
	for _, rel := range []string{"p.md", "q.md", "notes/r.md", "new.md", "spaces/~/bob/new.md", "added.md", "a b.md", "ü.md", "sub/s.md"} {
		write(rel, "# "+rel+"\nchanged\n")
	}
	cn.NoteDraft(filepath.Join(cn.Cfg.Data, "p.md"), "alice")
	cn.NoteDraft(filepath.Join(cn.Cfg.Data, "q.md"), "bob")
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "notes", "gone.md")); err != nil {
		t.Fatal(err)
	}
	if r := cn.RunGit("add", "--", "added.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if out, err := exec.Command("git", "-C", filepath.Join(cn.Cfg.Data, "sub"), "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init sub: %v %s", err, out)
	}
	return cn
}

// uncommittedFilesRels: the files' rels, in their order.
func uncommittedFilesRels(files []history.UncommittedFile) []string {
	var rels []string
	for _, f := range files {
		rels = append(rels, f.Filepath)
	}
	return rels
}

// unversionedRels: the files' rels, in their order.
func unversionedRels(us []storage.Unversioned) []string {
	var rels []string
	for _, u := range us {
		rels = append(rels, u.Rel)
	}
	return rels
}

// The history's Unversioned gives every reader what git status gave it:
// the same files in the same order, the whole wiki's and the spaces',
// each file held or not alike, the History page's list alike.
func TestUnversionedAnswersAsGitStatusDid(t *testing.T) {
	storeOnDiskOnly(t, "files on disk git hasn't committed, as git status lists them")
	t.Parallel()
	cn := unversionedWiki(t)
	old := func(under ...string) []string {
		t.Helper()
		r := cn.RunGit(append([]string{"status", "--porcelain", "-z", "--untracked-files=all", "--no-renames", "--"}, under...)...)
		if r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		var rels []string
		for _, entry := range strings.Split(r.Stdout, "\x00") {
			if len(entry) > 3 && !strings.HasSuffix(entry, "/") {
				rels = append(rels, entry[3:])
			}
		}
		return rels
	}
	now := func(ask storage.UnversionedAsk) []string {
		t.Helper()
		us, err := cn.UnversionedFiles(t.Context(), ask)
		if err != nil {
			t.Fatal(err)
		}
		return unversionedRels(us)
	}
	whole := old()
	if len(whole) != 9 {
		t.Fatalf("git status lists %q: the wiki isn't as made", whole)
	}
	if got := now(storage.UnversionedAsk{In: storage.Whole()}); !slices.Equal(got, whole) {
		t.Errorf("the wiki's: %q, git status said %q", got, whole)
	}
	if got, want := now(storage.UnversionedAsk{In: storage.Under("spaces")}), old("spaces"); !slices.Equal(got, want) || len(want) != 1 {
		t.Errorf("the spaces': %q, git status said %q", got, want)
	}
	for _, rel := range append(whole, "notes/x.md", "index.md", "spaces/~/bob/x.md", "sub/s.md") {
		path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		was := slices.Contains(whole, rel)
		is, err := cn.IsUncommitted(path)
		if was != is || err != nil {
			t.Errorf("%s held: %v %v, git status said %v", rel, is, err, was)
		}
	}
	files, err := cn.UncommittedFiles()
	if err != nil || !slices.Equal(uncommittedFilesRels(files), whole) {
		t.Fatalf("the Uncommitted list: %v %v, git status said %q", files, err, whole)
	}
	listed, err := cn.UncommittedEntries()
	if err != nil || len(listed) != len(files) {
		t.Fatalf("the History page lists %d (%v), git status %d", len(listed), err, len(files))
	}
	for i, f := range files {
		if f.Slug, f.Title = listed[i].Slug, listed[i].Title; !reflect.DeepEqual(listed[i], f) {
			t.Errorf("the History page's %d: %+v, from git status %+v", i, listed[i], f)
		}
	}
}

// Before alice writes, the drafts other writers left are committed in
// their own names, never in alice's commit nor as nobody's: bob's draft
// of the page she writes, the drafts of pages a write to many takes,
// and what bob's private folder holds unsaved.
func TestUnversionedOthersDraftsAreCommittedAsTheirs(t *testing.T) {
	storeOnDiskOnly(t, "drafts on disk git hasn't committed, and git's log of them")
	t.Parallel()
	cn := unversionedWiki(t)
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	last := func(rel string) string {
		return strings.TrimSpace(cn.RunGit("log", "-1", "--format=%an: %s", "--", rel).Stdout)
	}
	alice := access.AsUser("alice")
	if err := cn.CommitOthersDraft(alice, "q", at("q.md")); err != nil || last("q.md") != "bob: Save q" {
		t.Errorf("bob's draft of q before alice's write: %v, %q", err, last("q.md"))
	}
	if err := cn.CommitOthersDrafts(alice, func(rel string) bool { return strings.HasPrefix(rel, "spaces/") }); err != nil ||
		!strings.HasPrefix(last("spaces/~/bob/new.md"), "bob: ") {
		t.Errorf("bob's unsaved private file before alice's write: %v, %q", err, last("spaces/~/bob/new.md"))
	}
	cn.NoteDraft(at("notes/r.md"), "bob")
	if n, err := cn.KeepPendingPages([]string{at("p.md"), at("notes/r.md")}, "two"); err != nil || n != 2 ||
		last("p.md") != "alice: Save two" || last("notes/r.md") != "bob: Save two" {
		t.Errorf("the drafts before a write to many: %d %v, p %q, r %q", n, err, last("p.md"), last("notes/r.md"))
	}
	cn.NoteDraft(at("a b.md"), "bob")
	if kept, err := cn.KeepPending(at("a b.md"), "a b"); err != nil || !kept || last("a b.md") != "bob: Save a b" {
		t.Errorf("bob's draft before a write that replaces it: %v %v, %q", kept, err, last("a b.md"))
	}
}

// Where the history can't say what isn't committed (the index damaged),
// no reader takes it as "nothing uncommitted": a write is refused, the
// undo of a file too, the History page's list is an error, and the exit's
// commit of a draft says why it left it.
// Not parallel: CommitDrafts' words are read from stderr.
func TestUnversionedFailedIsNeverAllCommitted(t *testing.T) {
	storeOnDiskOnly(t, "a broken .git/index; SQLite's case: TestOnSQLiteUnversionedFailedIsNeverAllCommitted")
	at := func(cn *Content, rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	alice := access.AsUser("alice")
	for name, read := range map[string]func(cn *Content) (said string, err error){
		"CommitOthersDraft": func(cn *Content) (string, error) { return "", cn.CommitOthersDraft(alice, "q", at(cn, "q.md")) },
		"CommitOthersDrafts": func(cn *Content) (string, error) {
			cn.ForgetDrafts("q.md")
			return "", cn.CommitOthersDrafts(alice, nil)
		},
		"KeepPending": func(cn *Content) (string, error) { _, err := cn.KeepPending(at(cn, "p.md"), "p"); return "", err },
		"KeepPendingPages": func(cn *Content) (string, error) {
			_, err := cn.KeepPendingPages([]string{at(cn, "p.md")}, "p")
			return "", err
		},
		"UncommittedEntries": func(cn *Content) (string, error) { _, err := cn.UncommittedEntries(); return "", err },
		"undo's file": func(cn *Content) (string, error) {
			_, err := pages.Uncommitted(nil).Has(cn.Pages, "p.md", at(cn, "p.md"))
			return "", err
		},
		"CommitDrafts": func(cn *Content) (string, error) {
			var err error
			said := stderrOf(t, func() { err = cn.CommitDrafts() })
			if !strings.Contains(said, "alice's draft of p.md") {
				return said, nil
			}
			return said, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			cn := unversionedWiki(t)
			if err := os.WriteFile(filepath.Join(cn.Cfg.Data, ".git", "index"), []byte("not an index"), 0o666); err != nil {
				t.Fatal(err)
			}
			if said, err := read(cn); err == nil {
				t.Errorf("the history failed, and %s went on as if nothing were uncommitted (said %q)", name, said)
			}
		})
	}
}

// A page's uncommitted change as a patch: all of a file git never saw, a
// committed file's change, none for a file as committed; an error, not
// "", where the history couldn't say (a broken repository, a status that
// failed) or the file isn't the wiki's.
func TestUncommittedDiffOfAPage(t *testing.T) {
	storeOnDiskOnly(t, "a page's text on disk git hasn't committed, and git's status failing; SQLite's case: TestOnSQLiteUncommittedDiffAndPageChangeFailClosed")
	cn := importOpContent(t)
	path, ctx := filepath.Join(cn.Cfg.Data, "a.md"), t.Context()
	versionsTestWrite(t, cn, "a.md", "# A\nnew\n", "")
	if d, err := cn.UncommittedDiff(ctx, path); err != nil || !strings.Contains(d, "+# A\n+new") {
		t.Errorf("never committed: %q %v", d, err)
	}
	versionsTestWrite(t, cn, "a.md", "# A\nnew\n", "Create a")
	if d, err := cn.UncommittedDiff(ctx, path); err != nil || d != "" {
		t.Errorf("as committed: %q %v", d, err)
	}
	versionsTestWrite(t, cn, "a.md", "# A\nchanged\n", "")
	if d, err := cn.UncommittedDiff(ctx, path); err != nil || !strings.Contains(d, "-new\n+changed") {
		t.Errorf("changed: %q %v", d, err)
	}
	if d, err := cn.UncommittedDiff(ctx, filepath.Join(t.TempDir(), "x.md")); err == nil {
		t.Errorf("outside the wiki: %q, no error", d)
	}
	failingGit(t, "status")
	if d, err := cn.UncommittedDiff(ctx, path); err == nil {
		t.Errorf("status failed: %q, no error", d)
	}
}

// Whether a page's file is uncommitted, and else when it was committed
// last under its name; where git fails (its status, its log), ok false,
// so that the answer is not kept as the page's.
func TestPageChangeOfAPage(t *testing.T) {
	storeOnDiskOnly(t, "a page's text on disk git hasn't committed, and git's status and log failing; SQLite's case: TestOnSQLiteUncommittedDiffAndPageChangeFailClosed")
	cn := importOpContent(t)
	path := filepath.Join(cn.Cfg.Data, "a.md")
	versionsTestWrite(t, cn, "a.md", "# A\n", "")
	if dirty, at, ok := cn.PageChange("a.md", path); !dirty || !at.IsZero() || !ok {
		t.Errorf("never committed: %v %v %v", dirty, at, ok)
	}
	versionsTestWrite(t, cn, "a.md", "# A\n", "Create a")
	if dirty, at, ok := cn.PageChange("a.md", path); dirty || at.IsZero() || !ok {
		t.Errorf("committed: %v %v %v", dirty, at, ok)
	}
	if dirty, at, ok := cn.PageChange("b.md", filepath.Join(cn.Cfg.Data, "b.md")); dirty || !at.IsZero() || !ok {
		t.Errorf("no such file: %v %v %v", dirty, at, ok)
	}
	versionsTestWrite(t, cn, "a.md", "# A\nmore\n", "")
	if dirty, _, ok := cn.PageChange("a.md", path); !dirty || !ok {
		t.Errorf("changed: %v %v", dirty, ok)
	}
	versionsTestWrite(t, cn, "a.md", "# A\n", "")
	real := os.Getenv("PATH")
	for _, sub := range []string{"status", "log"} {
		failingGit(t, sub)
		if _, _, ok := cn.PageChange("a.md", path); ok {
			t.Errorf("%s failing: ok", sub)
		}
		t.Setenv("PATH", real)
	}
}

// A page's diffs (a version's, a range's, what isn't committed) are of
// its own text, whatever a .gitattributes committed in the wiki says: a
// sync or a hand edit can put "*.md -diff" there, which made each a
// "Binary files … differ".
func TestPageDiffsAreOfTheFilesOwnText(t *testing.T) {
	storeOnDiskOnly(t, "a .gitattributes committed in the wiki, and a page's text on disk git hasn't committed")
	t.Parallel()
	cn := importOpContent(t)
	versionsTestWrite(t, cn, ".gitattributes", "*.md -diff\n", "Attributes")
	first := versionsTestWrite(t, cn, "a.md", "# A\none\n", "Create a")
	second := versionsTestWrite(t, cn, "a.md", "# A\ntwo\n", "Update a")
	path, ctx := filepath.Join(cn.Cfg.Data, "a.md"), t.Context()
	entries := []history.GitEntry{{Sha: second, Path: "a.md"}, {Sha: first, Path: "a.md"}}
	versionsTestWrite(t, cn, "a.md", "# A\nthree\n", "")
	got := map[string]string{}
	got["VersionDiff"], _ = cn.VersionDiff(ctx, path, entries, second)
	got["DiffRange"], _ = cn.DiffRange(ctx, first, second, path, path)
	got["UncommittedDiff"], _ = cn.UncommittedDiff(ctx, path)
	for op, want := range map[string]string{"VersionDiff": "-one\n+two", "DiffRange": "-one\n+two", "UncommittedDiff": "-two\n+three"} {
		if !strings.Contains(got[op], want) {
			t.Errorf("%s: %q, want it to have %q", op, got[op], want)
		}
	}
}
