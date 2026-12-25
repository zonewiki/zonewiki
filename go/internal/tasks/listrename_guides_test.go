package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// listRenameGuidesWiki: alice's main-space list #board, the space dev
// (alice's group), bob, and the wiki's files files (a path, its text, …)
// committed by hand.
func listRenameGuidesWiki(t *testing.T, files ...string) *Tasks {
	t.Helper()
	cn := importOpContent(t)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		mustList(t, ph, cn, "alice", "board", false)
	})
	listsContentWriteWikiFiles(t, cn, "Pages", files...)
	return cn
}

// listRenameGuidesApply: no user (access.Asker{}) renames #board to
// board-list: PlanListRename and ApplyListRename under the task files'
// lock (RenameListOp asks CanManageList, which refuses Asker{}).
func listRenameGuidesApply(t *testing.T, cn *Tasks) error {
	t.Helper()
	lists := cn.TaskLists(access.AsUser("alice"))
	info, ok := lists["board"]
	if !ok {
		t.Fatalf("no #board in %v", lists)
	}
	ph := sharedtest.HoldPages(t, cn)
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	plan, err := cn.PlanListRename(access.Asker{}, info, "board-list")
	if err != nil {
		return err
	}
	_, err = cn.ApplyListRename(ph, access.Asker{}, plan, "")
	return err
}

// listRenameGuidesRepointed: the page rel names the list by its new
// name and no longer by its old.
func listRenameGuidesRepointed(t *testing.T, cn *Tasks, rel, ref string) {
	t.Helper()
	b := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	if !strings.Contains(b, "list="+ref+"-list") {
		t.Errorf("%s not re-pointed by the rename: %q", rel, b)
	}
}

// listRenameGuidesLoop: the wiki's guide can't be read: it pulls in
// notes/loop.md, a link to itself, and its reading is forgotten.
func listRenameGuidesLoop(t *testing.T, cn *Tasks) {
	t.Helper()
	loop := filepath.Join(cn.Cfg.Data, "main", "notes", "loop.md")
	if err := os.MkdirAll(filepath.Dir(loop), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("loop.md", loop); err != nil {
		t.Skipf("no links here: %v", err)
	}
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "main", "wiki-guide.md")})
	if !cn.GuideRefused(access.AsUser("bob"), "plans") {
		t.Fatal("the guide's reading didn't fail: the case tests nothing")
	}
}

// listRenameGuidesPulled: a wiki whose guides (the wiki's, dev's), the
// pages they pull in and main/plans.md, no guide's, name #board. What the
// guides pull in was read while the wiki was made, before these files: it
// is forgotten, as a hand's commit is seen only once that reading is a
// second old.
func listRenameGuidesPulled(t *testing.T) *Tasks {
	t.Helper()
	cn := listRenameGuidesWiki(t,
		"main/plans.md", "# P\n\n[[tasks: list=board]]\n",
		"main/wiki-guide.md", "# Guide\n\n@notes/style.md\n\n[[tasks: list=board]]\n",
		"main/notes/style.md", "# S\n\n[[tasks: list=board]]\n",
		layouttest.Space("dev", "AGENTS.md"), "# Dev guide\n\n@style.md\n\n[[tasks: list=main/board]]\n",
		layouttest.Space("dev", "style.md"), "# S\n\n[[tasks: list=main/board]]\n")
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "main", "wiki-guide.md")})
	return cn
}

// A list's rename as no user (Asker{}) is asked as any asker's is: the
// guides and the pages they pull in, which it doesn't write
// (GuideRefused), are left as they were; any other page is re-pointed.
func TestAListRenameAsNoUserSkipsGuides(t *testing.T) {
	t.Parallel()
	cn := listRenameGuidesPulled(t)
	if err := listRenameGuidesApply(t, cn); err != nil {
		t.Fatalf("the rename refused: %v", err)
	}
	listRenameGuidesRepointed(t, cn, "main/plans.md", "board")
	for _, rel := range []string{"main/wiki-guide.md", "main/notes/style.md", layouttest.Space("dev", "AGENTS.md"), layouttest.Space("dev", "style.md")} {
		if b := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); strings.Contains(b, "-list") {
			t.Errorf("%s, a guide no user wrote, re-pointed: %q", rel, b)
		}
	}
}

// Zonewiki (access.Asker{}) opens no way past the guides' pulls where it
// is no writer of the main space: a write that would have the wiki's guide
// pull in a page it doesn't now is refused, and so is any write of the
// guide, or of a page it pulls in, while its reading failed, never read as
// nothing there.
func TestZonewikiMayNotMakeTheGuidePullInAPage(t *testing.T) {
	storetest.OnDiskOnly(t, "a guide's pull that can't be read (a link to itself) only a disk has")
	t.Parallel()
	cn := listRenameGuidesWiki(t, "main/wiki-guide.md", "# Guide\n\n@notes/loop.md\n@notes/style.md\n",
		"main/notes/style.md", "# S\n", "main/notes/x.md", "# X\n")
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = @dev, admins:owns\n")
	guide := filepath.Join(cn.WikiRoot(), "main", "wiki-guide.md")
	if cn.GuidePullRefused(access.Asker{}, guide, "# Guide\n\n@notes/loop.md\n@notes/style.md\n@notes/x.md\n") == nil {
		t.Error("Zonewiki may have the wiki's guide pull in a page of a space it isn't in")
	}
	listRenameGuidesLoop(t, cn)
	if cn.GuidePullRefused(access.Asker{}, guide, "# Guide\n\n@notes/loop.md\n@notes/style.md\n\nMore.\n") == nil {
		t.Error("Zonewiki writes the wiki's guide while its reading failed")
	}
	if cn.GuidePullRefused(access.Asker{}, filepath.Join(cn.WikiRoot(), "main", "notes", "style.md"), "# S\n\nMore.\n") == nil {
		t.Error("Zonewiki writes a page the guide pulls in while the guide can't be read")
	}
}
