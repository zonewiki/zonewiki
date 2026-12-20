package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared/sharedtest"
)

// pastContentCommitPage writes text to rel and commits it as alice.
func pastContentCommitPage(t *testing.T, cn *Content, rel, text, msg string) string {
	t.Helper()
	return storeLand(t, cn, "alice", msg, map[string]*string{rel: &text})
}

// What Changes says of an undo is read again from its commit, for who
// sees all of it: alice, whose diary it put back, reads which page, by a
// sha in any case and spacing; bob, who doesn't see her diary, reads
// nothing of it, nor does anyone of a commit that is no undo or isn't
// there.
func TestUndoneSaidTellsWhoSeesTheUndoAlone(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	pastContentCommitPage(t, cn, layouttest.Own("alice", "diary.md"), "# Diary\n\nfirst\n", "Create spaces/~/alice/diary")
	edit := pastContentCommitPage(t, cn, layouttest.Own("alice", "diary.md"), "# Diary\n\nsecond\n", "Save spaces/~/alice/diary")
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, alice, undoVersionsAt(t, edit), "", nil); err != nil {
		t.Fatal(err)
	}
	undo := storeHead(t, cn)
	said := cn.UndoneSaid(alice, "", undo)
	if said == "" || !strings.Contains(said, "diary") {
		t.Fatalf("alice reads %q", said)
	}
	if got := cn.UndoneSaid(alice, "", " "+strings.ToUpper(undo)+"\n"); got != said {
		t.Errorf("by its sha in capitals: %q", got)
	}
	for what, got := range map[string]string{
		"bob, of alice's diary":   cn.UndoneSaid(access.AsUser("bob"), "", undo),
		"a visitor":               cn.UndoneSaid(access.Asker{}, "", undo),
		"alice, of no undo":       cn.UndoneSaid(alice, "", edit),
		"alice, of no commit":     cn.UndoneSaid(alice, "", strings.Repeat("0", 40)),
		"alice, of no sha at all": cn.UndoneSaid(alice, "", "--all"),
	} {
		if got != "" {
			t.Errorf("%s: %q", what, got)
		}
	}
}

// The uncommitted files list a page with its slug and its title, a file
// that isn't a page by its path alone, and a page that is a link to another by
// its own name, never the title of the page the link leads to.
func TestUncommittedEntriesNameThePagesAsTheyAre(t *testing.T) {
	storeOnDiskOnly(t, "files on disk git hasn't committed, one a symlink")
	t.Parallel()
	cn := importOpContent(t)
	pastContentCommitPage(t, cn, "secret.md", "# Secret plans\n", "Create secret")
	writeFile := func(rel, text string) {
		t.Helper()
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o666) != nil {
			t.Fatal("can't write", rel)
		}
	}
	writeFile("notes/p.md", "# Real Title\n\nunsaved\n")
	writeFile(layouttest.Uploads(layouttest.Main, "x.png"), "png")
	if err := os.Symlink("secret.md", filepath.Join(cn.Cfg.Data, "link.md")); err != nil {
		t.Fatal(err)
	}
	got := map[string][2]string{}
	entries, err := cn.UncommittedEntries()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range entries {
		got[f.Filepath] = [2]string{f.Slug, f.Title}
	}
	want := map[string][2]string{
		"notes/p.md": {"notes/p", "Real Title"},
		layouttest.Uploads(layouttest.Main, "x.png"): {"", layouttest.Uploads(layouttest.Main, "x.png")},
		"link.md": {"link", mdtext.SlugDisplayName("link")},
	}
	for path, w := range want {
		if g, ok := got[path]; !ok || g != w {
			t.Errorf("%s: %q (listed %v), want %q", path, g, ok, w)
		}
	}
	if strings.Contains(got["link.md"][1], "Secret") {
		t.Error("the link is named by the page it leads to")
	}
}

// Where git can't say which files aren't committed (its index broken),
// UncommittedEntries says so: never an empty list, "all committed".
func TestUncommittedEntriesSayAGitFailure(t *testing.T) {
	storeOnDiskOnly(t, "a broken .git/index; SQLite's case: TestOnSQLiteUnversionedFailedIsNeverAllCommitted")
	t.Parallel()
	cn := importOpContent(t)
	pastContentCommitPage(t, cn, "p.md", "# P\n", "Create p")
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "p.md"), []byte("# P\n\nunsaved\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, ".git", "index"), []byte("not an index"), 0o666); err != nil {
		t.Fatal(err)
	}
	if files, err := cn.UncommittedEntries(); err == nil {
		t.Errorf("git failed, and UncommittedEntries said %v, no error", files)
	}
}
