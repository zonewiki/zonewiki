package content

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A space's list deleted with no list named for its tasks: they stay in the
// space, in its own list general, made there for them; never in the main
// space's, where everyone in the main space reads them. The commit, which
// writes nothing outside the space, is no change of an outsider's.
func TestASpacesListDeletedKeepsItsTasksInItsSpace(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	task := newTestTask(t, ph, cn, "alice", "Buy the quokkazeph company", false, "list", "dev/devplans")
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "dev/devplans", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	dev := taskmodel.SpaceOwner("dev")
	if got := openByID(cn, "alice")[task.ID]; got == nil || got.Owner != dev || got.List != tasksyntax.GeneralListName {
		t.Errorf("the task after its list went: %+v", got)
	}
	if got := openByID(cn, "bob")[task.ID]; got != nil {
		t.Errorf("bob, outside the space, sees its task in list %q of owner %q", got.List, got.Owner)
	}
	if cn.TaskFiles.ReadLists(dev).Find(tasksyntax.GeneralListName) == nil || cn.TaskFiles.ReadLists(taskmodel.SharedOwner()).Find(tasksyntax.GeneralListName) != nil {
		t.Error("general is made in the main space, or not in the space")
	}
	if l, ok := cn.TaskLists(access.AsUser("alice"))["dev/general"]; !ok || l.Owner != dev {
		t.Errorf("alice's general: %+v", l)
	}
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser("bob"), history.ChangesOf{}, 100)) {
		if strings.Contains(e.Msg, "devplans") || strings.Contains(e.Msg, "quokkazeph") {
			t.Errorf("bob's Changes say %q", e.Msg)
		}
	}
}

// Into a list of another space by name the tasks go as a move does; the
// commit, which bob sees for the tasks it brings into the main space,
// doesn't name the list that was the space's, though no list has that
// name any more.
func TestASpacesListDeletedIntoTheMainSpaceKeepsItsNameInTheSpace(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, ph, cn, "alice", "board", false)
	task := newTestTask(t, ph, cn, "alice", "Plan the year", false, "list", "dev/devplans")
	_, asked := cn.DeleteListOp(ph, access.AsUser("alice"), "dev/devplans", "board", false, "", "")
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "dev/devplans", "board", false, sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "bob")[task.ID]; got == nil || got.List != "board" {
		t.Fatalf("the task in board: %+v", got)
	}
	seen := false
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser("bob"), history.ChangesOf{}, 100)) {
		if strings.Contains(e.Msg, "devplans") {
			t.Errorf("bob's Changes say %q", e.Msg)
		}
		seen = seen || strings.Contains(e.Msg, "list")
	}
	if !seen {
		t.Error("bob's Changes have no word of the list")
	}
	found := false
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{}, 100)) {
		found = found || strings.Contains(e.Msg, "Delete list #devplans")
	}
	if !found {
		t.Error("alice, in the space, isn't told the list's name")
	}
}

// The main space's board moved into dev: what names it follows only where
// every reader sees it in dev, a page of dev and alice's own page (in her
// commit the page of dev, in Zonewiki's her own); the main space's page,
// which bob reads, and bob's own page and pin keep the old address, which
// names no list now; bob lets go of following it, alice follows it there.
// bob's Changes say nothing of the re-pointing. Its own task's text names
// it by its address in dev, in the move's commit; another task of the main
// space keeps its text.
func TestAMovedListIsFollowedOnlyWhereAllReadersSeeIt(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	storetest.GitOn(t, cn.Store, "dev") // dev's page is committed by hand below
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "board", false)
	text := "[go](/tasks?list=board) [[tasks: list=board]]"
	own := newTestTask(t, ph, cn, "alice", "Own", false, "list", "board", "description", text)
	other := newTestTask(t, ph, cn, "alice", "Other", false, "description", text)
	for _, who := range []access.Asker{alice, bob} {
		if err := cn.PinListOp(who, "board", "1"); err != nil {
			t.Fatal(err)
		}
		if _, err := cn.FollowListOp(who, "board", true); err != nil {
			t.Fatal(err)
		}
	}
	embed, link := "# P\n\n[[tasks: list=board]]\n", "# P\n\n[go](/tasks?list=board)\n"
	accesstest.WriteFiles(t, cn.Access, "Pages", "main/plans.md", embed)
	accesstest.WriteFiles(t, cn.Access, "Pages", layouttest.Space("dev", "plans.md"), "# P\n\n[[tasks: list=main/board]]\n")
	accesstest.WriteFiles(t, cn.Access, "Pages", layouttest.Own("alice", "mine.md"), link)
	accesstest.WriteFiles(t, cn.Access, "Pages", layouttest.Own("bob", "mine.md"), link)
	before := pastContentChangesSay(cn, "bob")
	_, asked := cn.SetListPlaceOp(ph, alice, "board", "dev", "", "")
	var ref string
	var err error
	ref, err = cn.SetListPlaceOp(ph, alice, "board", "dev", sharedtest.AskDigest(t, asked), "")
	if err != nil || ref != "dev/board" {
		t.Fatalf("the move: %q, %v", ref, err)
	}
	for slug, want := range map[string]string{
		"main/plans.md":                     embed,
		layouttest.Space("dev", "plans.md"): "# P\n\n[[tasks: list=board]]\n",
		layouttest.Own("alice", "mine.md"):  "# P\n\n[go](/tasks?list=dev/board)\n",
		layouttest.Own("bob", "mine.md"):    link,
	} {
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, slug)); got != want {
			t.Errorf("%s reads:\n%s", slug, got)
		}
	}
	// each store's side of the move: main's in two versions, the task file
	// (pageopsundo's movedPartRefusal) and the registry, dev's in one; and
	// alice's re-pointing; on another store main's and dev's are one version
	away := "Move list #board out to another space\n\n"
	left := away + "_tasks/lists/board/tasks.json\n" + away + "_tasks/lists.json\n"
	if storetest.KeptWhole() {
		left = "Move list #board to the space dev\n\n_tasks/lists.json\n_tasks/lists/board/tasks.json\n"
	}
	for key, want := range map[string]string{
		"main":         left,
		"dev":          "Move list #board to the space dev\n\n_tasks/lists.json\n_tasks/lists/board/tasks.json\nplans.md\n",
		"~/alice/home": "Re-point links and pins to a moved list\n\n_tasks/lists.json\nmine.md\n",
	} {
		if got := listsContentStoreLog(t, cn, key, strings.Count(want, "\n\n")); got != want {
			t.Errorf("%s's last versions:\n%s", key, got)
		}
	}
	if got := openByID(cn, "alice"); got[own.ID].Description != "[go](/tasks?list=dev/board) [[tasks: list=board]]" || got[other.ID].Description != text {
		t.Errorf("the tasks' text: %q, %q", got[own.ID].Description, got[other.ID].Description)
	}
	if got := listsContentRefsOf(cn.PinnedLists(alice, cn.TaskLists(alice))); !slices.Contains(got, "dev/board") {
		t.Errorf("alice's pins: %v", got)
	}
	if reg := cn.TaskFiles.ReadLists(taskmodel.UserOwner("bob")); !slices.Contains(reg.Pinned, "board") {
		t.Errorf("bob's pins: %v", reg.Pinned)
	}
	if w := cn.WatchesOf("alice"); w.Lists[shared.ListFollowKey(taskmodel.SpaceOwner("dev"), "board")] == "" {
		t.Errorf("alice follows %v", w.Lists)
	}
	if w := cn.WatchesOf("bob"); len(w.Lists) != 0 {
		t.Errorf("bob follows %v", w.Lists)
	}
	if said := pastContentChangesSay(cn, "bob"); strings.Contains(said, "Re-point") || strings.Contains(said, "dev") {
		t.Errorf("bob's Changes, before:\n%s\nnow:\n%s", before, said)
	}
}
