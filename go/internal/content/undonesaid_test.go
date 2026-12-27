package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// pastContentCommitPage writes text to rel and commits it as alice.
func pastContentCommitPage(t *testing.T, cn *Content, rel, text, msg string) string {
	t.Helper()
	return accesstest.Land(t, cn.Access, "alice", msg, map[string]*string{rel: &text})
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
	diary := layouttest.Own("alice", "diary.md")
	pastContentCommitPage(t, cn, diary, "# Diary\n\nfirst\n", "Create ~/alice/home/diary")
	edit := pastContentCommitPage(t, cn, diary, "# Diary\n\nsecond\n", "Save ~/alice/home/diary")
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, alice, versionAtOf(t, cn, diary, edit), "", nil); err != nil {
		t.Fatal(err)
	}
	head := versionAtHead(t, cn, diary)
	undo := versionAtText(t, cn, diary, head)
	said := cn.UndoneSaid(alice, "", undo)
	if said == "" || !strings.Contains(said, "diary") {
		t.Fatalf("alice reads %q", said)
	}
	if got := cn.UndoneSaid(alice, "", " "+versionAtText(t, cn, diary, strings.ToUpper(head))+"\n"); got != said {
		t.Errorf("by its sha in capitals: %q", got)
	}
	for what, got := range map[string]string{
		"bob, of alice's diary":   cn.UndoneSaid(access.AsUser("bob"), "", undo),
		"a visitor":               cn.UndoneSaid(access.Asker{}, "", undo),
		"alice, of no undo":       cn.UndoneSaid(alice, "", versionAtText(t, cn, diary, edit)),
		"alice, of no commit":     cn.UndoneSaid(alice, "", versionAtText(t, cn, diary, strings.Repeat("0", 40))),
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
	pastContentCommitPage(t, cn, "main/secret.md", "# Secret plans\n", "Create secret")
	writeFile := func(rel, text string) {
		t.Helper()
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o666) != nil {
			t.Fatal("can't write", rel)
		}
	}
	writeFile("main/notes/p.md", "# Real Title\n\nunsaved\n")
	writeFile(layouttest.Uploads(layouttest.Main, "x.png"), "png")
	if err := os.Symlink("secret.md", filepath.Join(cn.Cfg.Data, "main", "link.md")); err != nil {
		t.Fatal(err)
	}
	got := map[string][2]string{}
	entries, err := cn.UncommittedEntries(access.AsUser("alice"), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range entries {
		got[f.Filepath] = [2]string{f.Slug, f.Title}
	}
	want := map[string][2]string{
		"main/notes/p.md": {"main/notes/p", "Real Title"},
		layouttest.Uploads(layouttest.Main, "x.png"): {"", layouttest.Uploads(layouttest.Main, "x.png")},
		"main/link.md": {"main/link", mdtext.SlugDisplayName("link")},
	}
	for path, w := range want {
		if g, ok := got[path]; !ok || g != w {
			t.Errorf("%s: %q (listed %v), want %q", path, g, ok, w)
		}
	}
	if strings.Contains(got["main/link.md"][1], "Secret") {
		t.Error("the link is named by the page it leads to")
	}
}

// Where git can't say which files aren't committed (its index broken),
// UncommittedEntries says so: never an empty list, "all committed".
func TestUncommittedEntriesSayAGitFailure(t *testing.T) {
	storeOnDiskOnly(t, "a broken .git/index; SQLite's case: TestOnSQLiteUnversionedFailedIsNeverAllCommitted")
	t.Parallel()
	cn := importOpContent(t)
	pastContentCommitPage(t, cn, "main/p.md", "# P\n", "Create p")
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "p.md"), []byte("# P\n\nunsaved\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", ".git", "index"), []byte("not an index"), 0o666); err != nil {
		t.Fatal(err)
	}
	if files, err := cn.UncommittedEntries(access.AsUser("alice"), false); err == nil {
		t.Errorf("git failed, and UncommittedEntries said %v, no error", files)
	}
}

// undoneSaidUndo: what Changes says to alice of her undo of the commit
// sha (UndoneSaid of the undo's commit), the page writes held (ph).
func undoneSaidUndo(t *testing.T, ph shared.PagesHeld, cn *Content, sha string) string {
	t.Helper()
	alice := access.AsUser("alice")
	if _, err := cn.UndoChangesOp(ph, alice, versionAtMain(t, cn, sha), "", nil); err != nil {
		t.Fatalf("the undo of %s: %v", sha, err)
	}
	return cn.UndoneSaid(alice, "", versionAtText(t, cn, place.MainSpaceName+"/x.md", accesstest.Head(t, cn.Access)))
}

// undoneSaidTask: whether said names the task title (quoted) as did.
func undoneSaidTask(said, title, did string) bool {
	_, after, ok := strings.Cut(said, "the task ")
	return ok && strings.Contains(after, title) && strings.Contains(after, " "+did)
}

// What Changes says of an undo names each kind it put back or took away:
// an upload's first version undone, the file deleted again; its edit
// undone, the file as before; a task made, edited and deleted, undone,
// deleted again, as before and back, each by its title.
func TestUndoneSaidOfUploadsAndTasks(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	up := layouttest.Uploads(layouttest.Main, "u.png")
	if said := undoneSaidUndo(t, ph, cn, pastContentCommitPage(t, cn, up, "png", "Upload "+up)); !strings.Contains(said, "the file "+up+" deleted again") {
		t.Errorf("the upload's making undone: %q", said)
	}
	pastContentCommitPage(t, cn, up, "png", "Upload "+up)
	if said := undoneSaidUndo(t, ph, cn, pastContentCommitPage(t, cn, up, "png2", "Upload "+up)); !strings.Contains(said, "the file "+up+" as before") {
		t.Errorf("the upload's edit undone: %q", said)
	}
	task := newTestTask(t, ph, cn, "alice", "Sow beans", false)
	if said := undoneSaidUndo(t, ph, cn, accesstest.Head(t, cn.Access)); !undoneSaidTask(said, "Sow beans", "deleted again") {
		t.Errorf("the task's making undone: %q", said)
	}
	task = newTestTask(t, ph, cn, "alice", "Water", false)
	data := jsonobj.Obj{}
	data.Set("title", "Water daily")
	if _, err := cn.UpdateTask(access.AsUser("alice"), task.ID, data, ""); err != nil {
		t.Fatal(err)
	}
	if said := undoneSaidUndo(t, ph, cn, accesstest.Head(t, cn.Access)); !undoneSaidTask(said, "Water", "as before") {
		t.Errorf("the task's edit undone: %q", said)
	}
	if err := cn.DeleteTask(access.AsUser("alice"), task.ID, commitwords.TaskDeleted.Say()); err != nil {
		t.Fatal(err)
	}
	if said := undoneSaidUndo(t, ph, cn, accesstest.Head(t, cn.Access)); !undoneSaidTask(said, "Water", "back") {
		t.Errorf("the task's deletion undone: %q", said)
	}
}
