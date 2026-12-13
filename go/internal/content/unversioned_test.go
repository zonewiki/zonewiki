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
	t.Parallel()
	cn := unversionedWiki(t)
	old := func(under ...string) []string {
		t.Helper()
		files, err := cn.GitUncommitted(under...)
		if err != nil {
			t.Fatal(err)
		}
		var rels []string
		for _, f := range files {
			rels = append(rels, f.Filepath)
		}
		return rels
	}
	now := func(ask storage.UnversionedAsk) []string {
		t.Helper()
		us, err := cn.unversionedFiles(t.Context(), ask)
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
		was, werr := cn.IsUncommitted(path)
		is, err := cn.isUnversioned(path)
		if was != is || werr != nil || err != nil {
			t.Errorf("%s held: %v %v, git status said %v %v", rel, is, err, was, werr)
		}
	}
	files, err := cn.GitUncommitted()
	if err != nil {
		t.Fatal(err)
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
			_, err := uncommitted(nil).has(cn, "p.md", at(cn, "p.md"))
			return "", err
		},
		"CommitDrafts": func(cn *Content) (string, error) {
			said := stderrOf(t, cn.CommitDrafts)
			if !strings.Contains(said, "alice's draft of p.md") {
				return said, nil
			}
			return said, os.ErrInvalid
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
