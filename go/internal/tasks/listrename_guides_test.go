package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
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

// A list's rename asks who writes a guide (GuideRefused) of the pages
// whose text it changes and of those that can't be read, and of no other:
// a guide the asker doesn't write refuses no rename by being unreadable.
func TestAListRenameAsksOfAGuideOnlyWhereItsTextChanges(t *testing.T) {
	t.Parallel()
	storetest.OnDiskOnly(t, "a page its mode makes unreadable")
	named, none := "# P\n\n[[tasks: list=board]]\n", "# P\n"
	cn := listRenameGuidesWiki(t, "main/plans.md", named, "main/none.md", none,
		"main/wiki-guide.md", named, "main/notes/AGENTS.md", none, "main/shut/CLAUDE.md", named)
	shut := filepath.Join(cn.Cfg.Data, "main", "shut", "CLAUDE.md")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o644) })
	info := cn.TaskLists(access.AsUser("alice"))["board"]
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	before := cn.GuideAsks.Load()
	plan, err := cn.PlanListRename(access.Asker{}, info, "board-list")
	if err != nil {
		t.Fatalf("the rename refused: %v", err)
	}
	if len(plan.Pages) != 1 || plan.Pages[0].Slug != "main/plans" {
		t.Errorf("the pages to write: %+v, want main/plans alone", plan.Pages)
	}
	if asks := cn.GuideAsks.Load() - before; asks != 3 { // the two whose text changes, the unreadable one
		t.Errorf("asked who writes a guide %d times, want 3", asks)
	}
}

// An assistant that renamed a list, or moved it to another space, is told
// that a guide names it as it was only of a guide its user sees: of one in a
// space they aren't in, nothing.
func TestAListRenameTellsOnlyOfGuidesItsAskerSees(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		guide string
		token bool
		to    string // the space it moves to; "": renamed
		left  bool
	}{
		{"hidden/AGENTS.md", true, "", false}, {"seen/AGENTS.md", true, "", true}, {"seen/AGENTS.md", false, "", false},
		{"hidden/AGENTS.md", true, "seen", false}, {"seen/AGENTS.md", true, "seen", true}, {"seen/AGENTS.md", false, "seen", false},
	} {
		cn := listRenameGuidesWiki(t, "main/plans.md", "# P\n")
		accesstest.WriteSpace(t, cn.Access, "hidden", "members = bob:owns\n")
		accesstest.WriteSpace(t, cn.Access, "seen", "members = bob:owns, alice:writes\n")
		text := "# G\n\n[[tasks: list=main/board]]\n"
		accesstest.ByHand(t, cn.Access, c.guide, &text)
		alice := access.AsUser("alice")
		alice.ByToken = c.token
		ph := sharedtest.HoldPages(t, cn)
		change := func(yes string) (*listRename, error) {
			if c.to != "" {
				return cn.SetListPlaceOp(ph, alice, "board", c.to, yes, "")
			}
			return cn.RenameListOp(ph, alice, "board", "board-list", "")
		}
		yes := ""
		if c.to != "" {
			_, asked := change("")
			yes = sharedtest.AskDigest(t, asked)
		}
		before := cn.GuideAsks.Load()
		done, err := change(yes)
		if err != nil || cn.GuideAsks.Load() == before {
			t.Fatalf("%s, to %q: the guide wasn't looked at: %v", c.guide, c.to, err)
		}
		if done.GuideLeft != c.left {
			t.Errorf("%s, with a token %v, to %q: told %v, want %v", c.guide, c.token, c.to, done.GuideLeft, c.left)
		}
	}
}
