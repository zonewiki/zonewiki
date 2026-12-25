package pages

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// Before alice writes, the drafts other writers left are committed in
// their own names, never in alice's commit nor as nobody's: bob's draft
// of the page she writes, the drafts of pages a write to many takes,
// and what bob's private folder holds unsaved.
func TestUnversionedOthersDraftsAreCommittedAsTheirs(t *testing.T) {
	storeOnDiskOnly(t, "drafts on disk git hasn't committed, and git's log of them")
	t.Parallel()
	cn := unversionedWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	last := func(rel string) string {
		key, inner, _ := place.StoreOf(rel)
		return strings.TrimSpace(storetest.GitIn(t, cn.Store, key, "log", "-1", "--format=%an: %s", "--", inner).Stdout)
	}
	alice := access.AsUser("alice")
	if err := cn.CommitOthersDraft(ph, alice, "main/q", at("main/q.md")); err != nil || last("main/q.md") != "bob: Save main/q" {
		t.Errorf("bob's draft of q before alice's write: %v, %q", err, last("main/q.md"))
	}
	if _, err := cn.CommitOthersDrafts(ph, alice, nil, []string{at(layouttest.Own("bob", "new.md"))}); err != nil ||
		!strings.HasPrefix(last(layouttest.Own("bob", "new.md")), "bob: ") {
		t.Errorf("bob's unsaved private file before alice's write: %v, %q", err, last(layouttest.Own("bob", "new.md")))
	}
	cn.NoteDraft(at("main/notes/r.md"), "bob")
	if n, err := cn.KeepPendingPages(ph, []string{at("main/p.md"), at("main/notes/r.md")}, "two"); err != nil || n != 2 ||
		last("main/p.md") != "alice: Save two" || last("main/notes/r.md") != "bob: Save two" {
		t.Errorf("the drafts before a write to many: %d %v, p %q, r %q", n, err, last("main/p.md"), last("main/notes/r.md"))
	}
	cn.NoteDraft(at("main/a b.md"), "bob")
	if kept, err := cn.KeepPending(ph, at("main/a b.md"), "main/a b"); err != nil || !kept || last("main/a b.md") != "bob: Save main/a b" {
		t.Errorf("bob's draft before a write that replaces it: %v %v, %q", kept, err, last("main/a b.md"))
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
	versionsTestWrite(t, cn, "main/.gitattributes", "*.md -diff\n", "Attributes")
	first := versionsTestWrite(t, cn, "main/a.md", "# A\none\n", "Create a")
	second := versionsTestWrite(t, cn, "main/a.md", "# A\ntwo\n", "Update a")
	path, ctx := filepath.Join(cn.Cfg.Data, "main", "a.md"), t.Context()
	entries := []history.GitEntry{{Sha: storage.VersionAt{ID: storage.Version(second)}, Path: "main/a.md"}, {Sha: storage.VersionAt{ID: storage.Version(first)}, Path: "main/a.md"}}
	versionsTestWrite(t, cn, "main/a.md", "# A\nthree\n", "")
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

// What lies uncommitted in a group's folder that the writer isn't in, or
// in another user's, is committed first, under the folder's name: as
// Zonewiki's for a group, as the user's for theirs.
func TestOthersFilesInAGroupsFolderAreSavedUnderItsName(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct{ key, files, want string }{
		{layouttest.Space("dev"), layouttest.Space("dev", "a.md") + " " + layouttest.Space("dev", "b.md"), "Save 2 files in " + layouttest.Space("dev")},
		{layouttest.Own("alice"), layouttest.Own("alice", "a.md") + " " + layouttest.Own("alice", "notes/b.md"), "Save 2 files in " + layouttest.Own("alice")},
	} {
		cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
		ph := sharedtest.HoldPages(t, cn)
		storetest.GitOn(t, cn.Store, "dev", "~/alice/home") // repositories before the files lie uncommitted in them
		var links []string
		for _, rel := range strings.Fields(c.files) {
			accesstest.WritePage(t, cn.Access, rel)
			links = append(links, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
		}
		if unasked, err := cn.CommitOthersDrafts(ph, access.AsUser("bob"), nil, links); len(unasked) > 0 || err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(storetest.GitIn(t, cn.Store, c.key, "log", "-1", "--format=%s").Stdout); got != c.want {
			t.Errorf("the commit of %s: %q, want %q", c.files, got, c.want)
		}
	}
}
