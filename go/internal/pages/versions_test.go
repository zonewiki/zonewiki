package pages

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// versionsTestWrite writes rel's text and, with a message, commits it; the
// commit ("" without one).
func versionsTestWrite(t *testing.T, cn *Pages, rel, text, message string) string {
	t.Helper()
	if message != "" {
		return accesstest.Land(t, cn.Access, "", message, map[string]*string{rel: &text})
	}
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	return ""
}

// versionsTestGit runs git in the main space's repository, failing the test where it fails;
// the commit HEAD names after it.
func versionsTestGit(t *testing.T, cn *Pages, args ...string) string {
	t.Helper()
	if r := storetest.GitIn(t, cn.Store, "main", args...); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return accesstest.HeadSHA(t, cn.Access)
}

// versionsTestPage: a page a.md written twice, renamed to c.md, written
// again and deleted, each a commit; its entries newest first, as a page's
// log gives them (each with the path the commit left it at), and the
// commits.
func versionsTestPage(t *testing.T, cn *Pages) (entries []history.GitEntry, first, second, moved, third, gone string) {
	t.Helper()
	first = versionsTestWrite(t, cn, "main/a.md", "# A\none\n", "Create a")
	second = versionsTestWrite(t, cn, "main/a.md", "# A\ntwo\n", "Update a")
	moved = accesstest.Land(t, cn.Access, "", "Rename a.md", map[string]*string{"main/a.md": nil, "main/c.md": storeText("# A\ntwo\n")})
	third = versionsTestWrite(t, cn, "main/c.md", "# A\nthree\n", "Update c")
	gone = accesstest.Land(t, cn.Access, "", "Delete c", map[string]*string{"main/c.md": nil})
	entries = []history.GitEntry{{Sha: storage.VersionAt{ID: storage.Version(gone)}, Path: "main/c.md"}, {Sha: storage.VersionAt{ID: storage.Version(third)}, Path: "main/c.md"}, {Sha: storage.VersionAt{ID: storage.Version(moved)}, Path: "main/c.md"},
		{Sha: storage.VersionAt{ID: storage.Version(second)}, Path: "main/a.md"}, {Sha: storage.VersionAt{ID: storage.Version(first)}, Path: "main/a.md"}}
	return entries, first, second, moved, third, gone
}

// A version's path is the file's name at that commit (before a rename,
// the old one); a sha none of the entries is leaves the path as asked.
// Its text is the file at that commit, or for the commit that deleted it
// the text deleted (deleted true); a sha that isn't the page's is no
// version (ok false), not an empty text.
func TestAVersionIsReadAtItsOwnPath(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	entries, first, second, moved, third, gone := versionsTestPage(t, cn)
	now := filepath.Join(cn.Cfg.Data, "main/c.md")
	if got := cn.VersionPath(now, entries, storeShort(second, 10)); got != filepath.Join(cn.Cfg.Data, "main/a.md") {
		t.Errorf("before the rename: %s", got)
	}
	if got := cn.VersionPath(now, entries, third); got != now {
		t.Errorf("after the rename: %s", got)
	}
	other := filepath.Join(cn.Cfg.Data, "main/other.md")
	if got := cn.VersionPath(other, entries, "0123456789abcdef"); got != other {
		t.Errorf("no such version: %s", got)
	}
	for _, c := range []struct {
		sha, want string
		deleted   bool
	}{{first, "# A\none\n", false}, {second, "# A\ntwo\n", false}, {moved, "# A\ntwo\n", false},
		{third, "# A\nthree\n", false}, {gone, "# A\nthree\n", true}} {
		text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, storeShort(c.sha, 10))
		if err != nil || !ok || text != c.want || deleted != c.deleted {
			t.Errorf("%s: %q deleted %v ok %v %v, want %q deleted %v", storeShort(c.sha, 7), text, deleted, ok, err, c.want, c.deleted)
		}
	}
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, "0123456789abcdef"); ok || err != nil || text != "" || deleted {
		t.Errorf("a sha that isn't the page's: %q %v %v %v", text, deleted, ok, err)
	}
	// The first version of a file in the wiki's first commit: no version
	// before it to have deleted it from.
	root := storeRoot(t, cn)
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, []history.GitEntry{{Sha: storage.VersionAt{ID: storage.Version(root)}, Path: "main/c.md"}}, root); ok || err != nil || deleted {
		t.Errorf("a version without the file and no parent: %q %v %v %v", text, deleted, ok, err)
	}
}

// A version whose text the history can't read (its blob gone from
// .git/objects, or the wiki's .git gone) is an error: never read as
// deleted in it, with the version before shown in its place (H1), nor as
// no such version.
func TestAVersionThatCantBeReadIsAnError(t *testing.T) {
	storeOnDiskOnly(t, "a git object removed, and .git moved away; SQLite's case: TestOnSQLiteAVersionThatCantBeReadIsAnError")
	t.Parallel()
	cn := importOpContent(t)
	first := versionsTestWrite(t, cn, "main/a.md", "# A\none\n", "Create a")
	second := versionsTestWrite(t, cn, "main/a.md", "# A\ntwo\n", "Update a")
	entries := []history.GitEntry{{Sha: storage.VersionAt{ID: storage.Version(second)}, Path: "main/a.md"}, {Sha: storage.VersionAt{ID: storage.Version(first)}, Path: "main/a.md"}}
	now := filepath.Join(cn.Cfg.Data, "main/a.md")
	blob := strings.TrimSpace(storetest.GitIn(t, cn.Store, "main", "rev-parse", second+":a.md").Stdout)
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "main", ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, second); err == nil {
		t.Errorf("a damaged version read: %q deleted %v ok %v", text, deleted, ok)
	}
	// The version that deleted it reads the damaged one's text: an error
	// too, not "no text".
	versionsTestGit(t, cn, "rm", "-q", "a.md")
	gone := versionsTestGit(t, cn, "commit", "-q", "-m", "Delete a")
	withGone := append([]history.GitEntry{{Sha: storage.VersionAt{ID: storage.Version(gone)}, Path: "main/a.md"}}, entries...)
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, withGone, gone); err == nil {
		t.Errorf("the deletion of a damaged version read: %q deleted %v ok %v", text, deleted, ok)
	}
	if text, _, ok, err := cn.VersionText(t.Context(), now, entries, first); err != nil || !ok || text != "# A\none\n" {
		t.Errorf("the version before: %q %v %v", text, ok, err)
	}
	if err := os.Rename(filepath.Join(cn.Cfg.Data, "main", ".git"), filepath.Join(cn.Cfg.Data, "main", ".git-away")); err != nil {
		t.Fatal(err)
	}
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, first); err == nil {
		t.Errorf(".git gone: %q deleted %v ok %v", text, deleted, ok)
	}
}

// The newest version is current while the page holds its text: not with
// an edit on disk since, not once the file is gone, not without entries,
// and not where it removed the page. Where the history can't give the
// version (a sha it doesn't know) or the page can't be read (a folder at
// its name), that is an error, not "changed since".
func TestIsCurrentOnlyWhileThePageHoldsTheNewestVersion(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	first := versionsTestWrite(t, cn, "main/a.md", "# A\none\n", "Create a")
	second := versionsTestWrite(t, cn, "main/a.md", "# A\ntwo\n", "Update a")
	entry := func(sha string) history.GitEntry {
		return history.GitEntry{Sha: storage.VersionAt{ID: storage.Version(sha)}, Path: "main/a.md"}
	}
	entries := []history.GitEntry{entry(second), entry(first)}
	is := func(what string, entries []history.GitEntry, want, fails bool) {
		t.Helper()
		if current, err := cn.IsCurrent(t.Context(), "main/a", entries); current != want || (err != nil) != fails {
			t.Errorf("%s: %v, %v; want %v, an error: %v", what, current, err, want, fails)
		}
	}
	is("the page as committed", entries, true, false)
	is("an older version", entries[1:], false, false)
	is("no entries", nil, false, false)
	is("a version the history can't give", []history.GitEntry{entry("0123456789abcdef0123456789abcdef01234567")}, false, true)
	accesstest.ByHand(t, cn.Access, "main/a.md", storeText("# A\ntwo, edited\n"))
	is("an edit on disk since", entries, false, false)
	accesstest.ByHand(t, cn.Access, "main/a.md", nil)
	is("the file gone", entries, false, false)
	accesstest.ByHand(t, cn.Access, "main/a.md", storeText("# A\ntwo\n"))
	gone := accesstest.Land(t, cn.Access, "", "Delete a", map[string]*string{"main/a.md": nil})
	accesstest.ByHand(t, cn.Access, "main/a.md", storeText("# A\ntwo\n"))
	is("put back by hand since its deletion", append([]history.GitEntry{entry(gone)}, entries...), false, false)
	accesstest.ByHand(t, cn.Access, "main/a.md", nil)
	if err := os.Mkdir(filepath.Join(cn.Cfg.Data, "main", "a.md"), 0o777); err != nil {
		t.Fatal(err)
	}
	is("a folder at its name", entries, false, true)
}

// The version that deleted a page reads the text it deleted from its
// parent, which it asks the history for (Change): where that read fails
// it is an error, never "no text in it" (review b6-4b1a, owed 6). And a
// restore with the wiki's .git gone is an error, never refused as a
// version with no text (as when the page's log read as empty).
func TestAVersionsParentThatCantBeReadIsAnError(t *testing.T) {
	storeOnDiskOnly(t, "git's log failing, and .git moved away; SQLite's case: TestOnSQLiteAVersionsParentThatCantBeReadIsAnError")
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	versionsTestWrite(t, cn, "main/a.md", "# A\none\n", "Create a")
	versionsTestGit(t, cn, "rm", "-q", "a.md")
	gone := versionsTestGit(t, cn, "commit", "-q", "-m", "Delete a")
	now := filepath.Join(cn.Cfg.Data, "main/a.md")
	entries := must(cn.GitLog(now, 0))
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, gone); err != nil || !ok || !deleted || text != "# A\none\n" {
		t.Fatalf("the deletion: %q deleted %v ok %v %v", text, deleted, ok, err)
	}
	t.Run("the change fails", func(t *testing.T) {
		plaintest.FailingGit(t, "log")
		if text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, gone); err == nil {
			t.Errorf("read: %q deleted %v ok %v", text, deleted, ok)
		}
	})
	versionsTestWrite(t, cn, "main/b.md", "# B\none\n", "Create b")
	b := versionsTestWrite(t, cn, "main/b.md", "# B\ntwo\n", "Update b")
	if err := os.Rename(filepath.Join(cn.Cfg.Data, "main", ".git"), filepath.Join(cn.Cfg.Data, "main", ".git-away")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cn.RestorePageOp(ph, access.AsUser("alice"), "main/b", b, ""); err == nil {
		t.Error(".git gone: restored")
	} else if _, refused := refusal.RefusalOf(err); refused {
		t.Errorf(".git gone: refused, %v", err)
	}
}

// A version's diff is what its commit did to the page: an edit its lines,
// a rename both names (the one before from the next older entry). A sha
// that is none of the page's versions as its reader has them (a commit
// of another page, one git doesn't know) is storage.ErrNoVersion, not an
// empty diff, nor what that commit did; a path outside the wiki is an error too. A
// range across the rename is the page's change from its file then.
func TestAVersionsDiffIsWhatItsCommitDid(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	entries, first, second, moved, third, _ := versionsTestPage(t, cn)
	other := versionsTestWrite(t, cn, "main/o.md", "# O\nsecret\n", "Create o")
	now := filepath.Join(cn.Cfg.Data, "main/c.md")
	ctx := t.Context()
	if d, err := cn.VersionDiff(ctx, now, entries, second); err != nil || !strings.Contains(d, "-one") || !strings.Contains(d, "+two") {
		t.Errorf("the update: %v %q", err, d)
	}
	if d, err := cn.VersionDiff(ctx, now, entries, storeShort(third, 7)); err != nil || !strings.Contains(d, "-two") || !strings.Contains(d, "+three") {
		t.Errorf("the update after the rename, by its short sha: %v %q", err, d)
	}
	if d, err := cn.VersionDiff(ctx, now, entries, moved); err != nil || !strings.Contains(d, "rename from a.md") || !strings.Contains(d, "rename to c.md") {
		t.Errorf("the rename: %v %q", err, d)
	}
	for _, sha := range []string{other, "0123456789abcdef"} {
		if d, err := cn.VersionDiff(ctx, now, entries, sha); !errors.Is(err, storage.ErrNoVersion) || d != "" {
			t.Errorf("%s, none of the page's versions: %q %v", sha, d, err)
		}
	}
	if d, err := cn.VersionDiff(ctx, filepath.Join(t.TempDir(), "x.md"), []history.GitEntry{{Sha: storage.VersionAt{ID: storage.Version(second)}, Path: "../x.md"}}, second); err == nil {
		t.Errorf("a path outside the wiki: %q", d)
	}
	a := filepath.Join(cn.Cfg.Data, "main/a.md")
	if d, err := cn.DiffRange(ctx, first, third, a, now); err != nil || !strings.Contains(d, "-one") || !strings.Contains(d, "+three") {
		t.Errorf("the range across the rename: %v %q", err, d)
	}
	if d, err := cn.DiffRange(ctx, "0123456789abcdef", third, a, now); err == nil {
		t.Errorf("a range from a sha git doesn't know: %q", d)
	}
}

// A diff git can't give is an error, of one version and of a range, never
// the empty diff of a version that changed nothing.
func TestADiffGitCantGiveIsAnError(t *testing.T) {
	storeOnDiskOnly(t, "git's commands failing")
	cn := importOpContent(t)
	entries, first, second, _, _, _ := versionsTestPage(t, cn)
	a := filepath.Join(cn.Cfg.Data, "main/a.md")
	plaintest.FailingGit(t, "")
	if d, err := cn.VersionDiff(t.Context(), a, entries, second); err == nil || errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("a version's: %q, %v", d, err)
	}
	if d, err := cn.DiffRange(t.Context(), first, second, a, a); err == nil || errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("a range's: %q, %v", d, err)
	}
}

// What a commit's pages named before it is the history's text in its
// parent: "" where the parent hasn't the file; an error, never "", where
// it couldn't be read (its blob gone from .git/objects).
func TestTextBeforeTellsNoneFromCouldntRead(t *testing.T) {
	storeOnDiskOnly(t, "a git object removed; SQLite's case: TestOnSQLiteTextBeforeTellsNoneFromCouldntRead")
	t.Parallel()
	cn := importOpContent(t)
	first := versionsTestWrite(t, cn, "main/a.md", "# A\none\n", "Create a")
	if text, err := cn.TextBefore(first, "main/a.md"); text != "# A\none\n" || err != nil {
		t.Errorf("a at its commit: %q %v", text, err)
	}
	if text, err := cn.TextBefore(first, "main/b.md"); text != "" || err != nil {
		t.Errorf("b, not in it: %q %v", text, err)
	}
	blob := strings.TrimSpace(storetest.GitIn(t, cn.Store, "main", "rev-parse", first+":a.md").Stdout)
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "main", ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	if text, err := cn.TextBefore(first, "main/a.md"); err == nil {
		t.Errorf("a damaged text read as %q", text)
	}
}
