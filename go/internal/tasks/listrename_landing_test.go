package tasks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// listRenameLandingWiki: alice's main-space list #board with a task,
// pinned and followed by bob, named by a page of the main space
// (plans.md), one of dev (spaces/dev/plans.md) and a task of bob's own,
// all committed.
func listRenameLandingWiki(t *testing.T) *Tasks {
	t.Helper()
	cn := importOpContent(t)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		mustList(t, ph, cn, "alice", "board", false)
		newTestTask(t, ph, cn, "alice", "Beans", false, "list", "board")
		newTestTask(t, ph, cn, "bob", "Mine", true, "description", "see [[tasks: list=main/board]]")
	})
	bob := access.AsUser("bob")
	if err := cn.PinListOp(bob, "board", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.FollowListOp(bob, "board", true); err != nil {
		t.Fatal(err)
	}
	listsContentWriteWikiFiles(t, cn, "Pages", "main/plans.md", "# P\n\n[[tasks: list=board]]\n", layouttest.Space("dev", "plans.md"), "# P\n\n[[tasks: list=main/board]]\n")
	return cn
}

// listRenameLandingApply: alice renames #board to plank as RenameListOp
// does, between run once it is planned, before anything lands (a hand
// edit there).
func listRenameLandingApply(t *testing.T, ph shared.PagesHeld, cn *Tasks, between func()) error {
	t.Helper()
	alice := access.AsUser("alice")
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	l, name, err := cn.ListRenameAsked(alice, "board", "plank")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := cn.PlanListRename(alice, l, name)
	if err != nil {
		return err
	}
	between()
	_, err = cn.ApplyListRename(ph, alice, plan, "")
	return err
}

// listRenameLandingPut: a hand edit of the wiki's file rel.
func listRenameLandingPut(t *testing.T, cn *Tasks, rel, text string) {
	t.Helper()
	accesstest.ByHandAt(t, cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), text)
}

// listRenameLandingNothing: the rename left nothing anywhere: the list
// and bob's pin still named #board, the pages of every place as they
// were (or as edited by hand), no commit of the rename or of another
// place's re-pointing.
func listRenameLandingNothing(t *testing.T, cn *Tasks) {
	t.Helper()
	if cn.TaskFiles.ReadLists(taskmodel.SharedOwner()).Find("board") == nil {
		t.Error("the list renamed")
	}
	if pins := cn.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned; !slices.Contains(pins, "board") {
		t.Errorf("bob's pins %v: re-pointed to a list that isn't there", pins)
	}
	for _, c := range listRenameLandingVersions(t, cn) { // every store's
		if strings.Contains(c.Message, "Re-point") || strings.Contains(c.Message, "Rename list") {
			t.Errorf("committed: %q", c.Message)
		}
	}
	if b := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "plans.md"))); !strings.Contains(b, "main/board") {
		t.Errorf("dev's page re-pointed: %q", b)
	}
}

// listRenameLandingOnePlace: each of Zonewiki's commits of the rename,
// in every store's history, holds the files of one place.
func listRenameLandingOnePlace(t *testing.T, cn *Tasks) {
	t.Helper()
	var all [][]string
	for _, c := range listRenameLandingVersions(t, cn) {
		if strings.HasPrefix(c.Message, "Re-point links and pins") {
			var files []string
			for _, f := range c.Files {
				files = append(files, f.Rel)
			}
			all = append(all, files)
		}
	}
	if len(all) == 0 {
		t.Fatal("no commit of another place")
	}
	for _, files := range all {
		var places []place.Place
		for _, f := range files {
			if p, _ := cn.PlaceOfFile(f); !slices.Contains(places, p) {
				places = append(places, p)
			}
		}
		if len(places) != 1 {
			t.Errorf("a commit holds %v, of places %v", files, places)
		}
	}
}

// listRenameLandingVersions: the versions of every store's history, with
// their files (the wiki's rels).
func listRenameLandingVersions(t *testing.T, cn *Tasks) []storage.Change {
	t.Helper()
	var out []storage.Change
	for _, key := range cn.HistoryKeys() {
		h, err := cn.HistoryIn(key)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Log(context.Background(), storage.LogAsk{In: storage.Whole(), Files: true}, func(c storage.Change) bool {
			out = append(out, c)
			return true
		}); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// A rename whose own landing is refused by a hand edit after its read
// (the list's registry, a page of its place) is a conflict, and lands
// nothing anywhere: no other place's page or pin names an address no
// list has.
func TestARenameRefusedAtItsOwnLandingLandsNoOtherPlace(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{layouttest.ListsFile(layouttest.Main), "main/plans.md"} {
		t.Run(rel, func(t *testing.T) {
			t.Parallel()
			cn := listRenameLandingWiki(t)
			ph := sharedtest.HoldPages(t, cn)
			err := listRenameLandingApply(t, ph, cn, func() {
				b := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
				listRenameLandingPut(t, cn, rel, b+"\n")
			})
			if pagefiles.WrittenAnyway(err) || !listsContentRefusedWith(err, refusal.RefusedConflict) {
				t.Errorf("told %v, not the lists' refusal", err)
			}
			listRenameLandingNothing(t, cn)
		})
	}
}

// A task file of the list's place changed by hand after the rename's
// read is read again for its landing, never overwritten: the task
// retitled there keeps its title, and is filed under the new name.
func TestARenameRereadsItsPlacesTaskFiles(t *testing.T) {
	t.Parallel()
	cn := listRenameLandingWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	err := listRenameLandingApply(t, ph, cn, func() {
		files, err := cn.TaskFiles.Files([]access.Owner{taskmodel.SharedOwner()})
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			b := accesstest.File(t, cn.Access, f.Path)
			if !strings.Contains(b, `"Beans"`) {
				continue
			}
			accesstest.ByHandAt(t, cn.Access, f.Path, strings.ReplaceAll(b, `"Beans"`, `"Beans by hand"`))
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	var lists []string
	for _, task := range cn.TaskFiles.Open(access.AsUser("alice")) {
		if strings.HasPrefix(task.Title, "Beans") {
			lists = append(lists, task.Title+" in "+task.List)
		}
	}
	if !slices.Equal(lists, []string{"Beans by hand in plank"}) {
		t.Errorf("the list's tasks: %v", lists)
	}
}

// A task file of the list's place that can't be read at its landing
// refuses the rename whole, never landing the list without its tasks.
func TestARenameRefusesItsPlacesUnreadableTaskFile(t *testing.T) {
	t.Parallel()
	cn := listRenameLandingWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	err := listRenameLandingApply(t, ph, cn, func() {
		files, err := cn.TaskFiles.Files([]access.Owner{taskmodel.SharedOwner()})
		if err != nil || len(files) == 0 {
			t.Fatal(files, err)
		}
		for _, f := range files {
			accesstest.ByHandAt(t, cn.Access, f.Path, "{not json\n")
		}
	})
	if err == nil || pagefiles.WrittenAnyway(err) {
		t.Errorf("told %v, not refused", err)
	}
	listRenameLandingNothing(t, cn)
}

// Another place refused (a hand edit of dev's page after the read) keeps
// the old name there alone: the rename is done, said in part to alice,
// who sees dev; who followed the list follows it by its new name; the
// other places land, each commit of Zonewiki's holding one place.
func TestARenameWithAnotherPlaceRefusedFollowsTheNewName(t *testing.T) {
	t.Parallel()
	cn := listRenameLandingWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	err := listRenameLandingApply(t, ph, cn, func() {
		listRenameLandingPut(t, cn, layouttest.Space("dev", "plans.md"), "# P\n\n[[tasks: list=main/board]] by hand\n")
	})
	if !pagefiles.WrittenAnyway(err) || strings.Contains(err.Error(), "not committed") || !strings.Contains(err.Error(), shared.MsgListsMadeInPart.With().String()) {
		t.Errorf("told %v, not in part", err)
	}
	if cn.TaskFiles.ReadLists(taskmodel.SharedOwner()).Find("plank") == nil {
		t.Error("the list not renamed")
	}
	if _, ok := cn.WatchesOf("bob").Lists[shared.ListFollowKey(taskmodel.SharedOwner(), "plank")]; !ok {
		t.Errorf("bob follows %v, not the new name", cn.WatchesOf("bob").Lists)
	}
	if b := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "plans.md"))); !strings.Contains(b, "by hand") {
		t.Errorf("dev's hand edit overwritten: %q", b)
	}
	if pins := cn.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned; !slices.Contains(pins, "plank") {
		t.Errorf("bob's pins %v", pins)
	}
	listRenameLandingOnePlace(t, cn)
}

// Who follows a list whose watch file couldn't be read when the files were
// loaded goes along with its rename once it can be; while it can't, or no
// file can be listed, the log says whose follow stays at the old name. It
// says nothing of a list that is gone or a private one, which nobody
// follows anywhere.
func TestARenameTakesAFollowerWhoseFileWasUnreadAlong(t *testing.T) {
	rename := func(user, ref string) func(ph shared.PagesHeld, cn *Tasks) error {
		return func(ph shared.PagesHeld, cn *Tasks) error {
			_, err := cn.RenameListOp(ph, access.AsUser(user), ref, "plank", "")
			return err
		}
	}
	const line = "who follows the list #board goes along to #plank, but for "
	for name, c := range map[string]struct {
		folder, mended bool // what can't be read: the files' folder, else bob's; until the change
		run            func(ph shared.PagesHeld, cn *Tasks) error
		want           string // what the log says, "" nothing
	}{
		"mended":             {false, true, rename("alice", "board"), ""},
		"unread still":       {false, false, rename("alice", "board"), line + "bob: "},
		"no file listed":     {true, false, rename("alice", "board"), line + "anyone whose file can't be listed: "},
		"bob's private list": {false, false, rename("bob", "private/own"), ""},
		"deleted, for no one": {false, false, func(ph shared.PagesHeld, cn *Tasks) error {
			_, err := cn.DeleteListOp(ph, access.AsUser("alice"), "board", "", false, "", "")
			return err
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			cn := listRenameLandingWiki(t)
			path := cn.WatchPath("bob")
			if c.folder {
				path = cn.WatchDir()
			}
			mend := followKeptUnread(t, path)
			cn.WatchStore.By = nil // as at a start
			if len(cn.WatchesOf("bob").Lists) != 0 {
				t.Fatal("bob's file reads")
			}
			if c.mended {
				mend()
			}
			said := plaintest.StderrOf(t, func() {
				if err := c.run(sharedtest.HoldPages(t, cn), cn); err != nil {
					t.Fatal(err)
				}
			})
			if n := strings.Count(said, "goes along to"); n > 1 || (n == 1) != (c.want != "") || !strings.Contains(said, c.want) {
				t.Errorf("logged %d times, want %q:\n%s", n, c.want, said)
			}
			if !c.mended {
				return
			}
			if got := cn.WatchesOf("bob").Lists; got[shared.ListFollowKey(taskmodel.SharedOwner(), "plank")] == "" || len(got) != 1 {
				t.Errorf("bob follows %v, not the new name", got)
			}
		})
	}
}

// A task file of a place alice doesn't see (bob's own) that can't be
// read at its landing is left as it lies, the rest of that place landing
// (bob's pin), and alice is told nothing of it: being told would say
// that a task there named the list.
func TestARenameTellsAnUnreadOtherPlaceOnlyWhereSeen(t *testing.T) {
	t.Parallel()
	cn := listRenameLandingWiki(t)
	files, err := cn.TaskFiles.Files([]access.Owner{taskmodel.UserOwner("bob")})
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	ph := sharedtest.HoldPages(t, cn)
	err = listRenameLandingApply(t, ph, cn, func() {
		for _, f := range files {
			accesstest.ByHandAt(t, cn.Access, f.Path, "{not json\n")
		}
	})
	if err != nil {
		t.Errorf("alice told %v of bob's file", err)
	}
	if pins := cn.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned; !slices.Contains(pins, "plank") {
		t.Errorf("bob's pins %v", pins)
	}
	if b := accesstest.File(t, cn.Access, files[0].Path); b != "{not json\n" {
		t.Errorf("bob's file %q", b)
	}
}

// A listing of the pages that fails as a whole refuses the rename's
// plan (ScanPages), never read as no more pages to re-point.
func TestARenameRefusesPagesItCantList(t *testing.T) {
	t.Parallel()
	storetest.OnDiskOnly(t, "the wiki's folder its mode makes unlistable")
	cn := listRenameLandingWiki(t)
	alice := access.AsUser("alice")
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	l, name, err := cn.ListRenameAsked(alice, "board", "plank")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := cn.PlanListRename(alice, l, name)
	if err != nil || len(plan.Pages) != 2 {
		t.Fatalf("planned %v, %d pages", err, len(plan.Pages))
	}
	plan.Pages = nil
	mainDir := filepath.Join(cn.Cfg.Data, "main") // the main space's store, where the list's pages are
	if err := os.Chmod(mainDir, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(mainDir, 0o755) })
	err = plan.scanPages(cn, alice)
	if err := os.Chmod(mainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err == nil || !strings.Contains(err.Error(), "can't be listed") || len(plan.Pages) != 0 {
		t.Errorf("told %v, %d pages", err, len(plan.Pages))
	}
}

// A page that can't be read refuses the rename, nothing written.
func TestARenameRefusesAnUnreadablePage(t *testing.T) {
	t.Parallel()
	storetest.OnDiskOnly(t, "a page its mode makes unreadable")
	cn := listRenameLandingWiki(t)
	path := filepath.Join(cn.Cfg.Data, "main", "plans.md")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	ph := sharedtest.HoldPages(t, cn)
	_, err := cn.RenameListOp(ph, access.AsUser("alice"), "board", "plank", "")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err == nil || !strings.Contains(err.Error(), "a page can't be read") {
		t.Errorf("told %v", err)
	}
	listRenameLandingNothing(t, cn)
}

// A folder of the wiki the listing can't go into refuses the rename
// (PartPages), nothing written: never the tasks renamed and the
// pages there left naming the old address.
func TestARenameRefusesAFolderItCantList(t *testing.T) {
	t.Parallel()
	storetest.OnDiskOnly(t, "a folder its mode makes unlistable")
	cn := listRenameLandingWiki(t)
	listsContentWriteWikiFiles(t, cn, "Notes", "main/notes/n.md", "# N\n\n[[tasks: list=board]]\n")
	plans := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, "main", "plans.md"))
	notes := filepath.Join(cn.Cfg.Data, "main", "notes")
	if err := os.Chmod(notes, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(notes, 0o755) })
	ph := sharedtest.HoldPages(t, cn)
	_, err := cn.RenameListOp(ph, access.AsUser("alice"), "board", "plank", "")
	if err := os.Chmod(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err == nil || !strings.Contains(err.Error(), "can't be listed") {
		t.Errorf("told %v", err)
	}
	listRenameLandingNothing(t, cn)
	if b := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, "main", "plans.md")); b != plans {
		t.Errorf("plans re-pointed: %q", b)
	}
	if b := accesstest.File(t, cn.Access, filepath.Join(notes, "n.md")); !strings.Contains(b, "list=board") {
		t.Errorf("notes re-pointed: %q", b)
	}
}
