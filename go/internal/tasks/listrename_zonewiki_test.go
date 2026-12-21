package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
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
// renames #board to board-list, as a step at start does: its own plan
// (PlanZonewikisListRename; without own, PlanListRename asked as
// Asker{}) and ApplyListRename under the task files' lock (RenameListOp
// asks CanManageList, which refuses Asker{}).
func listRenameZonewikiApply(t *testing.T, cn *Tasks, own bool) error {
	t.Helper()
	lists := cn.TaskLists(access.AsUser("alice"))
	info, ok := lists["board"]
	if !ok {
		t.Fatalf("no #board in %v", lists)
	}
	ph := sharedtest.HoldPages(t, cn)
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	plan, err := cn.PlanZonewikisListRename(info, "board-list")
	if !own {
		plan, err = cn.PlanListRename(access.Asker{}, info, "board-list")
	}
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
			files := []string{"main/plans.md", "# P\n\n[[tasks: list=board]]\n",
				layouttest.Space("dev", "AGENTS.md"), "# Dev guide\n\n@style.md\n",
				layouttest.Space("dev", "plans.md"), "# P\n\n[[tasks: list=main/board]]\n"}
			if !narrowed { // bob sees no main-space list where only dev reads it
				files = append(files, layouttest.Own("bob", "notes.md"), "# N\n\n[[tasks: list=main/board]]\n")
			}
			cn := listRenameZonewikiWiki(t, files...)
			if narrowed {
				writeSpace(t, cn, place.MainSpaceFile, "members = @dev, admins:owns\n")
			}
			if err := listRenameZonewikiApply(t, cn, true); err != nil {
				t.Fatalf("Zonewiki's rename refused: %v", err)
			}
			listRenameZonewikiRepointed(t, cn, "main/plans.md", "board")
			listRenameZonewikiRepointed(t, cn, layouttest.Space("dev", "plans.md"), "main/board")
			if !narrowed {
				listRenameZonewikiRepointed(t, cn, layouttest.Own("bob", "notes.md"), "main/board")
			}
		})
	}
}

// listRenameZonewikiGuides: a wiki whose guides (the wiki's, dev's) and
// the pages they pull in name #board.
func listRenameZonewikiGuides(t *testing.T) *Tasks {
	t.Helper()
	return listRenameZonewikiWiki(t,
		"main/wiki-guide.md", "# Guide\n\n@notes/style.md\n\n[[tasks: list=board]]\n",
		"main/notes/style.md", "# S\n\n[[tasks: list=board]]\n",
		layouttest.Space("dev", "AGENTS.md"), "# Dev guide\n\n@style.md\n\n[[tasks: list=main/board]]\n",
		layouttest.Space("dev", "style.md"), "# S\n\n[[tasks: list=main/board]]\n")
}

// Zonewiki's own rename re-points a list on the guides too (the wiki's, a
// space's) and on the pages they pull in: its re-pointing changes no
// pull, and a guide skipped would keep naming a list by a name it no
// longer has.
func TestZonewikisListRenameRepointsGuides(t *testing.T) {
	t.Parallel()
	cn := listRenameZonewikiGuides(t)
	if err := listRenameZonewikiApply(t, cn, true); err != nil {
		t.Fatalf("Zonewiki's rename refused: %v", err)
	}
	for rel, ref := range map[string]string{"main/wiki-guide.md": "board", "main/notes/style.md": "board", layouttest.Space("dev", "AGENTS.md"): "main/board", layouttest.Space("dev", "style.md"): "main/board"} {
		listRenameZonewikiRepointed(t, cn, rel, ref)
	}
}

// Asker{} without Zonewiki's own plan is asked as any asker is: the
// guides, which it doesn't write (GuideRefused), are left as they were;
// the own plan (PlanZonewikisListRename) is the only way past that.
func TestAListRenameAsNoUserSkipsGuidesWithoutZonewikisPlan(t *testing.T) {
	t.Parallel()
	cn := listRenameZonewikiGuides(t)
	if err := listRenameZonewikiApply(t, cn, false); err != nil {
		t.Fatalf("the rename refused: %v", err)
	}
	listRenameZonewikiRepointed(t, cn, "main/notes/style.md", "board")
	for _, rel := range []string{"main/wiki-guide.md", layouttest.Space("dev", "AGENTS.md"), layouttest.Space("dev", "style.md")} {
		if b := storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); strings.Contains(b, "-list") {
			t.Errorf("%s, a guide no user wrote, re-pointed: %q", rel, b)
		}
	}
}

// Where the wiki's guide can't be read, Zonewiki's rename still
// re-points the main space's pages, while a user's write there stays
// guarded (GuideRefused, listRenameZonewikiLoop).
func TestZonewikisListRenamePastAGuideThatCantBeRead(t *testing.T) {
	storeOnDiskOnly(t, "a guide's pull that can't be read (a link to itself) only a disk has")
	t.Parallel()
	cn := listRenameZonewikiWiki(t,
		"main/wiki-guide.md", "# Guide\n\n@notes/loop.md\n",
		"main/plans.md", "# P\n\n[[tasks: list=board]]\n")
	listRenameZonewikiLoop(t, cn)
	if err := listRenameZonewikiApply(t, cn, true); err != nil {
		t.Fatalf("Zonewiki's rename refused: %v", err)
	}
	listRenameZonewikiRepointed(t, cn, "main/plans.md", "board")
}

// Where the main space is narrowed (Zonewiki writes no page there:
// writesMain) and the wiki's guide can't be read, Zonewiki's rename
// re-points the main space's pages and leaves a page the guide pulls in
// as it was: that page is the guide's, read by everyone, not all of whom
// see the list (FollowsInto). Its write would be refused whole while the
// reading failed (GuidePullsRefused), never let through as if the guide
// pulled in nothing.
func TestZonewikisListRenameInANarrowedMainPastAGuideThatCantBeRead(t *testing.T) {
	storeOnDiskOnly(t, "a guide's pull that can't be read (a link to itself) only a disk has")
	t.Parallel()
	cn := listRenameZonewikiWiki(t,
		"main/wiki-guide.md", "# Guide\n\n@notes/loop.md\n@notes/style.md\n",
		"main/notes/style.md", "# S\n\n[[tasks: list=board]]\n",
		"main/plans.md", "# P\n\n[[tasks: list=board]]\n")
	writeSpace(t, cn, place.MainSpaceFile, "members = @dev, admins:owns\n")
	listRenameZonewikiLoop(t, cn)
	style := filepath.Join(cn.Cfg.Data, "main", "notes", "style.md")
	if cn.GuidePullRefused(access.Asker{}, style, "# S\n\n[[tasks: list=board-list]]\n") == nil {
		t.Error("Zonewiki writes a page the guide pulls in while the guide can't be read")
	}
	if err := listRenameZonewikiApply(t, cn, true); err != nil {
		t.Fatalf("Zonewiki's rename refused: %v", err)
	}
	listRenameZonewikiRepointed(t, cn, "main/plans.md", "board")
	if b := storeFile(t, cn, style); strings.Contains(b, "-list") {
		t.Errorf("the guide's page, whose readers don't all see the list, re-pointed: %q", b)
	}
}

// Zonewiki (access.Asker{}) opens no way past the guides' pulls where it
// is no writer of the main space: a write that would have the wiki's guide
// pull in a page it doesn't now is refused, and so is any write of the
// guide while its reading failed, never read as nothing there.
func TestZonewikiMayNotMakeTheGuidePullInAPage(t *testing.T) {
	storeOnDiskOnly(t, "a guide's pull that can't be read (a link to itself) only a disk has")
	t.Parallel()
	cn := listRenameZonewikiWiki(t, "main/wiki-guide.md", "# Guide\n\n@notes/loop.md\n", "main/notes/x.md", "# X\n")
	writeSpace(t, cn, place.MainSpaceFile, "members = @dev, admins:owns\n")
	guide := filepath.Join(cn.WikiRoot(), "main", "wiki-guide.md")
	if cn.GuidePullRefused(access.Asker{}, guide, "# Guide\n\n@notes/loop.md\n@notes/x.md\n") == nil {
		t.Error("Zonewiki may have the wiki's guide pull in a page of a space it isn't in")
	}
	listRenameZonewikiLoop(t, cn)
	if cn.GuidePullRefused(access.Asker{}, guide, "# Guide\n\n@notes/loop.md\n\nMore.\n") == nil {
		t.Error("Zonewiki writes the wiki's guide while its reading failed")
	}
}
