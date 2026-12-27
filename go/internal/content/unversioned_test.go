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
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// unversionedWiki: a wiki with git holding main's p, q, notes/r,
// notes/gone, and bob's private x, committed; then alice's draft of p,
// bob's of q, notes/r edited by hand, notes/gone removed by hand, main's
// new.md and bob's new.md never committed, main's added.md added but not
// committed, "a b.md" and "ü.md" edited, and main/sub/ a repository of
// its own.
func unversionedWiki(t *testing.T) *Content {
	t.Helper()
	cn := importOpContent(t)
	t.Cleanup(func() { cn.ForgetDrafts("main/p.md", "main/q.md") })
	for _, rel := range []string{"main/p.md", "main/q.md", "main/notes/r.md", "main/notes/gone.md", layouttest.Own("bob", "x.md"), "main/a b.md", "main/ü.md"} {
		pastContentCommitPage(t, cn, rel, "# "+rel+"\n", "Create "+rel)
	}
	write := func(rel, text string) {
		t.Helper()
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o666) != nil {
			t.Fatal("can't write", rel)
		}
	}
	for _, rel := range []string{"main/p.md", "main/q.md", "main/notes/r.md", "main/new.md", layouttest.Own("bob", "new.md"), "main/added.md", "main/a b.md", "main/ü.md", "main/sub/s.md"} {
		write(rel, "# "+rel+"\nchanged\n")
	}
	cn.NoteDraft(filepath.Join(cn.Cfg.Data, "main", "p.md"), "alice")
	cn.NoteDraft(filepath.Join(cn.Cfg.Data, "main", "q.md"), "bob")
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "main", "notes", "gone.md")); err != nil {
		t.Fatal(err)
	}
	if r := storetest.GitIn(t, cn.Store, "main", "add", "--", "added.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if out, err := exec.Command("git", "-C", filepath.Join(cn.Cfg.Data, "main", "sub"), "init", "-q").CombinedOutput(); err != nil {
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

// The history's Unversioned gives every reader what git status in each
// space's repository gave it: the same files in the same order, the
// whole wiki's and the users' spaces', each file held or not alike, the
// History page's list alike.
func TestUnversionedAnswersAsGitStatusDid(t *testing.T) {
	storeOnDiskOnly(t, "files on disk git hasn't committed, as git status lists them")
	t.Parallel()
	cn := unversionedWiki(t)
	old := func(under string) []string {
		t.Helper()
		var rels []string
		for _, key := range []string{"main", layouttest.Own("bob")} {
			r := storetest.GitIn(t, cn.Store, key, "status", "--porcelain", "-z", "--untracked-files=all", "--no-renames")
			if r.Code != 0 {
				t.Fatal(r.Stderr)
			}
			for _, entry := range strings.Split(r.Stdout, "\x00") {
				if rel := key + "/" + entry[min(3, len(entry)):]; len(entry) > 3 && !strings.HasSuffix(entry, "/") && strings.HasPrefix(rel, under) {
					rels = append(rels, rel)
				}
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
	whole := old("")
	if len(whole) != 9 {
		t.Fatalf("git status lists %q: the wiki isn't as made", whole)
	}
	if got := now(storage.UnversionedAsk{In: storage.Whole()}); !slices.Equal(got, whole) {
		t.Errorf("the wiki's: %q, git status said %q", got, whole)
	}
	if got, want := now(storage.UnversionedAsk{In: storage.Under("~")}), old("~/"); !slices.Equal(got, want) || len(want) != 1 {
		t.Errorf("the users' spaces': %q, git status said %q", got, want)
	}
	for _, rel := range append(whole, "main/notes/x.md", "main/index.md", layouttest.Own("bob", "x.md"), "main/sub/s.md") {
		path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		was := slices.Contains(whole, rel)
		is, err := cn.IsUncommitted(path)
		if was != is || err != nil {
			t.Errorf("%s held: %v %v, git status said %v", rel, is, err, was)
		}
	}
	// The list asks alice's parts of the wiki alone, not bob's.
	seen := slices.DeleteFunc(slices.Clone(whole), func(rel string) bool { return strings.HasPrefix(rel, "~/bob/") })
	files, err := cn.UncommittedSeen(access.AsUser("alice"), false)
	if err != nil || !slices.Equal(uncommittedFilesRels(files), seen) {
		t.Fatalf("the Uncommitted list: %v %v, git status said %q", files, err, seen)
	}
	listed, err := cn.UncommittedEntries(access.AsUser("alice"), false)
	if err != nil || len(listed) != len(files) {
		t.Fatalf("the History page lists %d (%v), git status %d", len(listed), err, len(files))
	}
	for i, f := range files {
		if f.Slug, f.Title = listed[i].Slug, listed[i].Title; !reflect.DeepEqual(listed[i], f) {
			t.Errorf("the History page's %d: %+v, from git status %+v", i, listed[i], f)
		}
	}
}

// unversionedReads: every reader of what isn't committed, by name. slug:
// the page KeepPendingPages is asked for; left: what the exit's commit of
// the drafts says of those it leaves.
func unversionedReads(t *testing.T, slug, left string) map[string]func(ph shared.PagesHeld, cn *Content) (said string, err error) {
	at := func(cn *Content, rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	alice := access.AsUser("alice")
	return map[string]func(ph shared.PagesHeld, cn *Content) (said string, err error){
		"CommitOthersDraft": func(ph shared.PagesHeld, cn *Content) (string, error) {
			return "", cn.CommitOthersDraft(ph, alice, "main/q", at(cn, "main/q.md"))
		},
		"CommitOthersDrafts": func(ph shared.PagesHeld, cn *Content) (string, error) {
			cn.ForgetDrafts("main/q.md")
			_, err := cn.CommitOthersDrafts(ph, alice, []string{at(cn, layouttest.Own("bob", "new.md"))}, nil)
			return "", err
		},
		"KeepPending": func(ph shared.PagesHeld, cn *Content) (string, error) {
			_, err := cn.KeepPending(ph, at(cn, "main/p.md"), "main/p")
			return "", err
		},
		"KeepPendingPages": func(ph shared.PagesHeld, cn *Content) (string, error) {
			_, err := cn.KeepPendingPages(ph, []string{at(cn, "main/p.md")}, slug)
			return "", err
		},
		"UncommittedEntries": func(ph shared.PagesHeld, cn *Content) (string, error) {
			_, err := cn.UncommittedEntries(access.AsUser("alice"), false)
			return "", err
		},
		"undo's file": func(ph shared.PagesHeld, cn *Content) (string, error) {
			_, err := pages.Uncommitted(nil).Has(cn.Pages, "main/p.md", at(cn, "main/p.md"))
			return "", err
		},
		"CommitDrafts": func(ph shared.PagesHeld, cn *Content) (string, error) {
			var err error
			said := plaintest.StderrOf(t, func() { err = cn.CommitDrafts(ph) })
			if !strings.Contains(said, left) {
				return said, nil // the exit didn't say why it left the drafts
			}
			return said, err
		},
	}
}

// Where the history can't say what isn't committed (each store's index
// damaged),
// no reader takes it as "nothing uncommitted": a write is refused, the
// undo of a file too, the History page's list is an error, and the exit's
// commit of a draft says why it left it.
// Not parallel: CommitDrafts' words are read from stderr.
func TestUnversionedFailedIsNeverAllCommitted(t *testing.T) {
	storeOnDiskOnly(t, "a broken .git/index; SQLite's case: TestOnSQLiteUnversionedFailedIsNeverAllCommitted")
	for name, read := range unversionedReads(t, "main/p", "alice's draft of main/p.md") {
		t.Run(name, func(t *testing.T) {
			cn := unversionedWiki(t)
			for _, key := range []string{"main", layouttest.Own("bob")} { // each store's: CommitOthersDrafts reads all but main's
				if err := os.WriteFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(key), ".git", "index"), []byte("not an index"), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			ph := sharedtest.HoldPages(t, cn)
			if said, err := read(ph, cn); err == nil {
				t.Errorf("the history failed, and %s went on as if nothing were uncommitted (said %q)", name, said)
			}
		})
	}
}
