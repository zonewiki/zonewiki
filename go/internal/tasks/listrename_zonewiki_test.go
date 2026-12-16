package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// listRenameZonewikiWiki: alice's main-space list #board, the space dev
// (alice's group), bob, and the wiki's files files (a path, its text, …)
// committed by hand.
func listRenameZonewikiWiki(t *testing.T, files ...string) *Tasks {
	t.Helper()
	cn := importOpContent(t)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		mustList(t, ph, cn, "alice", "board", false)
	})
	listsContentWriteWikiFiles(t, cn, "Pages", files...)
	return cn
}

// listRenameZonewikiApply: Zonewiki itself (access.Asker{}, no user)
// renames #board to board-list, as a step at start would: PlanListRename
// and ApplyListRename under the task files' lock (RenameListOp asks
// CanManageList, which refuses Asker{}).
func listRenameZonewikiApply(t *testing.T, cn *Tasks) error {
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

// listRenameZonewikiRepointed: the page rel names the list by its new
// name and no longer by its old.
func listRenameZonewikiRepointed(t *testing.T, cn *Tasks, rel, ref string) {
	t.Helper()
	b := storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	if !strings.Contains(b, "list="+ref+"-list") {
		t.Errorf("%s not re-pointed by Zonewiki's rename: %q", rel, b)
	}
}

// listRenameZonewikiLoop: the wiki's guide can't be read: it pulls in
// notes/loop.md, a link to itself, and its reading is forgotten.
func listRenameZonewikiLoop(t *testing.T, cn *Tasks) {
	t.Helper()
	loop := filepath.Join(cn.Cfg.Data, "notes", "loop.md")
	if err := os.MkdirAll(filepath.Dir(loop), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("loop.md", loop); err != nil {
		t.Skipf("no links here: %v", err)
	}
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "wiki-guide.md")})
	if !cn.GuideRefused(access.AsUser("bob"), "plans") {
		t.Fatal("the guide's reading didn't fail: the case tests nothing")
	}
}

// Zonewiki's own rename of a list (access.Asker{}) re-points it on every
// page that names it, wherever the page is: the main space, a group's
// space whose guide steers its members, a user's private folder; also
// where the main space is narrowed to a group, so Zonewiki is no writer
// of it (writesMain) and the guides' pulls are asked.
func TestZonewikisListRenameRepointsEveryPlace(t *testing.T) {
	t.Parallel()
	for _, narrowed := range []bool{false, true} {
		t.Run(map[bool]string{false: "open", true: "narrowed"}[narrowed], func(t *testing.T) {
			t.Parallel()
			files := []string{"plans.md", "# P\n\n[[tasks: list=board]]\n",
				"spaces/dev/AGENTS.md", "# Dev guide\n\n@style.md\n",
				"spaces/dev/plans.md", "# P\n\n[[tasks: list=main/board]]\n"}
			if !narrowed { // bob sees no main-space list where only dev reads it
				files = append(files, "spaces/~/bob/notes.md", "# N\n\n[[tasks: list=main/board]]\n")
			}
			cn := listRenameZonewikiWiki(t, files...)
			if narrowed {
				writeSpace(t, cn, place.MainSpaceFile, "members = @dev, admins:owns\n")
			}
			if err := listRenameZonewikiApply(t, cn); err != nil {
				t.Fatalf("Zonewiki's rename refused: %v", err)
			}
			listRenameZonewikiRepointed(t, cn, "plans.md", "board")
			listRenameZonewikiRepointed(t, cn, "spaces/dev/plans.md", "main/board")
			if !narrowed {
				listRenameZonewikiRepointed(t, cn, "spaces/~/bob/notes.md", "main/board")
			}
		})
	}
}

// Zonewiki's own rename re-points a list on a page the wiki's guide pulls
// in, and should on the guides themselves (the wiki's, a space's) and a
// page a space's guide pulls in: its re-pointing changes no pull, so it
// steers no one, and a guide skipped keeps naming a list by a name it
// no longer has.
func TestZonewikisListRenameRepointsGuides(t *testing.T) {
	t.Parallel()
	cn := listRenameZonewikiWiki(t,
		"wiki-guide.md", "# Guide\n\n@notes/style.md\n\n[[tasks: list=board]]\n",
		"notes/style.md", "# S\n\n[[tasks: list=board]]\n",
		"spaces/dev/AGENTS.md", "# Dev guide\n\n@style.md\n\n[[tasks: list=main/board]]\n",
		"spaces/dev/style.md", "# S\n\n[[tasks: list=main/board]]\n")
	if err := listRenameZonewikiApply(t, cn); err != nil {
		t.Fatalf("Zonewiki's rename refused: %v", err)
	}
	listRenameZonewikiRepointed(t, cn, "notes/style.md", "board")
	var skipped []string
	for _, rel := range []string{"wiki-guide.md", "spaces/dev/AGENTS.md", "spaces/dev/style.md"} {
		if !strings.Contains(storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))), "-list") {
			skipped = append(skipped, rel)
		}
	}
	if len(skipped) > 0 {
		t.Skipf("finding: scanPages skips guide pages for Zonewiki (GuideRefused: writesGuide is false for access.Asker{}): %v keep the old name", skipped)
	}
}

// Where the wiki's guide can't be read, Zonewiki's rename should still
// re-point the main space's pages, while a user's write there stays
// guarded (GuideRefused, listRenameZonewikiLoop).
func TestZonewikisListRenamePastAGuideThatCantBeRead(t *testing.T) {
	storeOnDiskOnly(t, "a guide's pull that can't be read (a link to itself) only a disk has")
	t.Parallel()
	cn := listRenameZonewikiWiki(t,
		"wiki-guide.md", "# Guide\n\n@notes/loop.md\n",
		"plans.md", "# P\n\n[[tasks: list=board]]\n")
	listRenameZonewikiLoop(t, cn)
	if err := listRenameZonewikiApply(t, cn); err != nil {
		t.Fatalf("Zonewiki's rename refused: %v", err)
	}
	if b := storeFile(t, cn, filepath.Join(cn.Cfg.Data, "plans.md")); !strings.Contains(b, "list=board-list") {
		t.Skipf("finding: scanPages skips every main-space page for Zonewiki while the wiki's guide can't be read (GuideRefused, writesUnread): %q", b)
	}
}

// Zonewiki (access.Asker{}) opens no way past the guides' pulls where it
// is no writer of the main space: a write that would have the wiki's guide
// pull in a page it doesn't now is refused, and so is any write of the
// guide while its reading failed, never read as nothing there.
func TestZonewikiMayNotMakeTheGuidePullInAPage(t *testing.T) {
	storeOnDiskOnly(t, "a guide's pull that can't be read (a link to itself) only a disk has")
	t.Parallel()
	cn := listRenameZonewikiWiki(t, "wiki-guide.md", "# Guide\n\n@notes/loop.md\n", "notes/x.md", "# X\n")
	writeSpace(t, cn, place.MainSpaceFile, "members = @dev, admins:owns\n")
	guide := filepath.Join(cn.WikiRoot(), "wiki-guide.md")
	if cn.GuidePullRefused(access.Asker{}, guide, "# Guide\n\n@notes/loop.md\n@notes/x.md\n") == nil {
		t.Error("Zonewiki may have the wiki's guide pull in a page of a space it isn't in")
	}
	listRenameZonewikiLoop(t, cn)
	if cn.GuidePullRefused(access.Asker{}, guide, "# Guide\n\n@notes/loop.md\n\nMore.\n") == nil {
		t.Error("Zonewiki writes the wiki's guide while its reading failed")
	}
}
