package content

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
)

// listRenameLandingWiki: alice's main-space list #board with a task,
// pinned and followed by bob, named by a page of the main space
// (plans.md), one of dev (spaces/dev/plans.md) and a task of bob's own,
// all committed.
func listRenameLandingWiki(t *testing.T) *Content {
	t.Helper()
	cn := importOpContent(t)
	mustList(t, cn, "alice", "board", false)
	newTestTask(t, cn, "alice", "Beans", false, "list", "board")
	newTestTask(t, cn, "bob", "Mine", true, "description", "see [[tasks: list=main/board]]")
	bob := access.AsUser("bob")
	if err := cn.PinListOp(bob, "board", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.FollowListOp(bob, "board", true); err != nil {
		t.Fatal(err)
	}
	listsContentWriteWikiFiles(t, cn, "Pages", "plans.md", "# P\n\n[[tasks: list=board]]\n", "spaces/dev/plans.md", "# P\n\n[[tasks: list=main/board]]\n")
	return cn
}

// listRenameLandingApply: alice renames #board to plank as RenameListOp
// does, between run once it is planned, before anything lands (a hand
// edit there).
func listRenameLandingApply(t *testing.T, cn *Content, between func()) error {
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
	_, err = cn.ApplyListRename(alice, plan, "")
	return err
}

// listRenameLandingPut: a hand edit of the wiki's file rel.
func listRenameLandingPut(t *testing.T, cn *Content, rel, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// listRenameLandingNothing: the rename left nothing anywhere: the list
// and bob's pin still named #board, the pages of every place as they
// were (or as edited by hand), no commit of the rename or of another
// place's re-pointing.
func listRenameLandingNothing(t *testing.T, cn *Content) {
	t.Helper()
	if cn.TaskFiles.ReadLists(taskmodel.SharedOwner).Find("board") == nil {
		t.Error("the list renamed")
	}
	if pins := cn.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned; !slices.Contains(pins, "board") {
		t.Errorf("bob's pins %v: re-pointed to a list that isn't there", pins)
	}
	if log := cn.RunGit("log", "--format=%s").Stdout; strings.Contains(log, "Re-point") || strings.Contains(log, "Rename list") {
		t.Errorf("committed:\n%s", log)
	}
	if b, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, "spaces", "dev", "plans.md")); !strings.Contains(string(b), "main/board") {
		t.Errorf("dev's page re-pointed: %q", b)
	}
}

// listRenameLandingOnePlace: each of Zonewiki's commits of the rename
// holds the files of one place.
func listRenameLandingOnePlace(t *testing.T, cn *Content) {
	t.Helper()
	shas := strings.Fields(cn.RunGit("log", "--format=%H", "--grep=^Re-point links and pins").Stdout)
	if len(shas) == 0 {
		t.Fatal("no commit of another place")
	}
	for _, sha := range shas {
		files := strings.Fields(cn.RunGit("show", "--name-only", "--format=", sha).Stdout)
		var places []place.Place
		for _, f := range files {
			if p, _ := cn.placeOfFile(f); !slices.Contains(places, p) {
				places = append(places, p)
			}
		}
		if len(places) != 1 {
			t.Errorf("commit %s holds %v, of places %v", sha, files, places)
		}
	}
}

// A rename whose own landing is refused by a hand edit after its read
// (the list's registry, a page of its place) is a conflict, and lands
// nothing anywhere: no other place's page or pin names an address no
// list has.
func TestARenameRefusedAtItsOwnLandingLandsNoOtherPlace(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{"_tasks/lists.json", "plans.md"} {
		t.Run(rel, func(t *testing.T) {
			t.Parallel()
			cn := listRenameLandingWiki(t)
			err := listRenameLandingApply(t, cn, func() {
				b, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
				listRenameLandingPut(t, cn, rel, string(b)+"\n")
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
	err := listRenameLandingApply(t, cn, func() {
		files, err := cn.TaskFiles.Files([]access.Owner{taskmodel.SharedOwner})
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			b, _ := os.ReadFile(f.Path)
			if !strings.Contains(string(b), `"Beans"`) {
				continue
			}
			if err := os.WriteFile(f.Path, []byte(strings.ReplaceAll(string(b), `"Beans"`, `"Beans by hand"`)), 0o666); err != nil {
				t.Fatal(err)
			}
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
	err := listRenameLandingApply(t, cn, func() {
		files, err := cn.TaskFiles.Files([]access.Owner{taskmodel.SharedOwner})
		if err != nil || len(files) == 0 {
			t.Fatal(files, err)
		}
		for _, f := range files {
			if err := os.WriteFile(f.Path, []byte("{not json\n"), 0o666); err != nil {
				t.Fatal(err)
			}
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
	err := listRenameLandingApply(t, cn, func() {
		listRenameLandingPut(t, cn, "spaces/dev/plans.md", "# P\n\n[[tasks: list=main/board]] by hand\n")
	})
	if !pagefiles.WrittenAnyway(err) || strings.Contains(err.Error(), "not committed") || !strings.Contains(err.Error(), msgListsMadeInPart.With().String()) {
		t.Errorf("told %v, not in part", err)
	}
	if cn.TaskFiles.ReadLists(taskmodel.SharedOwner).Find("plank") == nil {
		t.Error("the list not renamed")
	}
	if _, ok := cn.WatchesOf("bob").Lists[ListFollowKey(taskmodel.SharedOwner, "plank")]; !ok {
		t.Errorf("bob follows %v, not the new name", cn.WatchesOf("bob").Lists)
	}
	if b, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, "spaces", "dev", "plans.md")); !strings.Contains(string(b), "by hand") {
		t.Errorf("dev's hand edit overwritten: %q", b)
	}
	if pins := cn.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned; !slices.Contains(pins, "plank") {
		t.Errorf("bob's pins %v", pins)
	}
	listRenameLandingOnePlace(t, cn)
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
	err = listRenameLandingApply(t, cn, func() {
		for _, f := range files {
			if err := os.WriteFile(f.Path, []byte("{not json\n"), 0o666); err != nil {
				t.Fatal(err)
			}
		}
	})
	if err != nil {
		t.Errorf("alice told %v of bob's file", err)
	}
	if pins := cn.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned; !slices.Contains(pins, "plank") {
		t.Errorf("bob's pins %v", pins)
	}
	if b, _ := os.ReadFile(files[0].Path); string(b) != "{not json\n" {
		t.Errorf("bob's file %q", b)
	}
}

// A listing of the pages that fails as a whole refuses the rename's
// plan (scanPages), never read as no more pages to re-point.
func TestARenameRefusesPagesItCantList(t *testing.T) {
	t.Parallel()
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
	if err := os.Chmod(cn.Cfg.Data, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(cn.Cfg.Data, 0o755) })
	err = plan.scanPages(cn, alice)
	if err := os.Chmod(cn.Cfg.Data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err == nil || !strings.Contains(err.Error(), "can't be listed") || len(plan.Pages) != 0 {
		t.Errorf("told %v, %d pages", err, len(plan.Pages))
	}
}

// A page that can't be read refuses the rename, nothing written.
func TestARenameRefusesAnUnreadablePage(t *testing.T) {
	t.Parallel()
	cn := listRenameLandingWiki(t)
	path := filepath.Join(cn.Cfg.Data, "plans.md")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	_, err := cn.RenameListOp(access.AsUser("alice"), "board", "plank", "")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err == nil || !strings.Contains(err.Error(), "a page can't be read") {
		t.Errorf("told %v", err)
	}
	listRenameLandingNothing(t, cn)
}
