package pages

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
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
		return strings.TrimSpace(cn.RunGit("log", "-1", "--format=%an: %s", "--", rel).Stdout)
	}
	alice := access.AsUser("alice")
	if err := cn.CommitOthersDraft(ph, alice, "q", at("q.md")); err != nil || last("q.md") != "bob: Save q" {
		t.Errorf("bob's draft of q before alice's write: %v, %q", err, last("q.md"))
	}
	if err := cn.CommitOthersDrafts(ph, alice, func(rel string) bool { return strings.HasPrefix(rel, place.SpacesDir+"/") }); err != nil ||
		!strings.HasPrefix(last(layouttest.Own("bob", "new.md")), "bob: ") {
		t.Errorf("bob's unsaved private file before alice's write: %v, %q", err, last(layouttest.Own("bob", "new.md")))
	}
	cn.NoteDraft(at("notes/r.md"), "bob")
	if n, err := cn.KeepPendingPages(ph, []string{at("p.md"), at("notes/r.md")}, "two"); err != nil || n != 2 ||
		last("p.md") != "alice: Save two" || last("notes/r.md") != "bob: Save two" {
		t.Errorf("the drafts before a write to many: %d %v, p %q, r %q", n, err, last("p.md"), last("notes/r.md"))
	}
	cn.NoteDraft(at("a b.md"), "bob")
	if kept, err := cn.KeepPending(ph, at("a b.md"), "a b"); err != nil || !kept || last("a b.md") != "bob: Save a b" {
		t.Errorf("bob's draft before a write that replaces it: %v %v, %q", kept, err, last("a b.md"))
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
	entries := []history.GitEntry{{Sha: storage.VersionAt{ID: storage.Version(second)}, Path: "a.md"}, {Sha: storage.VersionAt{ID: storage.Version(first)}, Path: "a.md"}}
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

// What lies uncommitted in a group's folder that the writer isn't in, or
// in another user's, is committed first, under the folder's name: as
// Zonewiki's for a group, as the user's for theirs.
func TestOthersFilesInAGroupsFolderAreSavedUnderItsName(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct{ files, want string }{
		{layouttest.Space("dev", "a.md") + " " + layouttest.Space("dev", "b.md"), "Save 2 files in " + layouttest.Space("dev")},
		{layouttest.Own("alice", "a.md") + " " + layouttest.Own("alice", "notes/b.md"), "Save 2 files in " + layouttest.Own("alice")},
	} {
		cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
		ph := sharedtest.HoldPages(t, cn)
		cn.Cfg.Caps.History = true
		cn.GitSetup()
		for _, rel := range strings.Fields(c.files) {
			writeTestPage(t, cn, rel)
		}
		if err := cn.CommitOthersDrafts(ph, access.AsUser("bob"), nil); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(cn.RunGit("log", "-1", "--format=%s").Stdout); got != c.want {
			t.Errorf("the commit of %s: %q, want %q", c.files, got, c.want)
		}
	}
}
