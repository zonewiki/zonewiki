package tasks

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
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

// A list's rename as no user (Asker{}) is asked as any asker's is: the
// guides, which it doesn't write (GuideRefused), are left as they were;
// any other page is re-pointed, one a guide's line "@style.md" names too.
func TestAListRenameAsNoUserSkipsGuides(t *testing.T) {
	t.Parallel()
	cn := listRenameGuidesWiki(t,
		"main/plans.md", "# P\n\n[[tasks: list=board]]\n",
		"main/wiki-guide.md", "# Guide\n\n@notes/style.md\n\n[[tasks: list=board]]\n",
		"main/notes/style.md", "# S\n\n[[tasks: list=board]]\n",
		layouttest.Space("dev", "AGENTS.md"), "# Dev guide\n\n[[tasks: list=main/board]]\n")
	if err := listRenameGuidesApply(t, cn); err != nil {
		t.Fatalf("the rename refused: %v", err)
	}
	listRenameGuidesRepointed(t, cn, "main/plans.md", "board")
	listRenameGuidesRepointed(t, cn, "main/notes/style.md", "board")
	for _, rel := range []string{"main/wiki-guide.md", layouttest.Space("dev", "AGENTS.md")} {
		if b := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); strings.Contains(b, "-list") {
			t.Errorf("%s, a guide no user wrote, re-pointed: %q", rel, b)
		}
	}
}
