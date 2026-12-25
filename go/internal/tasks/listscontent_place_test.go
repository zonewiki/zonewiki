package tasks

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A task's snapshot (an import's) goes to its space's list where the
// importer sees it; where it is gone, or theirs to see it isn't, to the
// importer's Inbox, never to a list general nor to the main space's.
func TestASnapshotWhoseListIsGoneGoesToTheInbox(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	listsContentMakeGeneral(t, cn, taskmodel.SharedOwner())
	dev := taskmodel.SpaceOwner("dev")
	listsContentMakeGeneral(t, cn, dev)
	for _, c := range []struct {
		user, snap, list string
		owner            access.Owner
		diverted         bool
	}{
		{"alice", `{"list":"devplans","space":"dev"}`, "devplans", dev, false},
		{"alice", `{"list":"general","space":"dev"}`, tasksyntax.GeneralListName, dev, false}, // named, so it is asked for
		{"alice", `{"list":"devplans-renamed","space":"dev"}`, "", taskmodel.UserOwner("alice"), true},
		{"alice", `{"list":"x","space":"nosuch"}`, "", taskmodel.UserOwner("alice"), true}, // no such space
		{"alice", `{"list":"x","space":"../dev"}`, "", taskmodel.UserOwner("alice"), true}, // no space's name
		{"bob", `{"list":"devplans","space":"dev"}`, "", taskmodel.UserOwner("bob"), true}, // a list he doesn't see
		{"bob", `{"list":"devplans-renamed","space":"dev"}`, "", taskmodel.UserOwner("bob"), true},
		{"bob", `{"list":"gone"}`, "", taskmodel.UserOwner("bob"), true},
	} {
		task := &access.Task{ID: "0123abcd-0000-0000-0000-000000000000", Title: "x"}
		snap := jsonobj.Obj{}
		if err := json.Unmarshal([]byte(c.snap), &snap); err != nil {
			t.Fatal(err)
		}
		diverted, err := cn.placeSnapshot(access.AsUser(c.user), task, snap, cn.TaskLists(access.AsUser(c.user)))
		if err != nil || task.List != c.list || task.Owner != c.owner || diverted != c.diverted {
			t.Errorf("%s, %s: owner %q, list %q, diverted %v, %v", c.user, c.snap, task.Owner, task.List, diverted, err)
		}
	}
}

// The API's task says its space, for a space's task: what a snapshot of it
// carries back. On a repository per space the main space's task says
// "main" too, the space its texts' links resolve from.
func TestAnAPITaskSaysItsSpace(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	inSpace := newTestTask(t, ph, cn, "alice", "In the space", false, "list", "dev/devplans")
	inMain := newTestTask(t, ph, cn, "alice", "In the main space", false)
	for task, want := range map[*access.Task]string{inSpace: `"space":"dev"`, inMain: `"space":"main"`} {
		b, err := json.Marshal(cn.APITaskFor(access.Asker{}, task))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(b), `"space"`); want == "" && got != 0 || want != "" && (got != 1 || !strings.Contains(string(b), want)) {
			t.Errorf("%s: %s", task.Title, b)
		}
	}
	// A key of that name kept from a file is no second one.
	inSpace.Extra = map[string]json.RawMessage{"space": json.RawMessage(`"main"`)}
	if b, _ := json.Marshal(cn.APITaskFor(access.Asker{}, inSpace)); strings.Count(string(b), `"space"`) != 1 || !strings.Contains(string(b), `"space":"dev"`) {
		t.Errorf("with a space in the file: %s", b)
	}
}

// general is one per place: a space's made for its tasks leaves the main
// space its own, and the other way round. Each takes its own place's
// tasks, from a delete; a member of the space names the
// space's as dev/general, and who isn't in it never sees it.
func TestEachPlaceHasItsOwnGeneral(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	listsContentMakeGeneral(t, cn, taskmodel.SharedOwner()) // the main space's, as most wikis have it
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	inDev := newTestTask(t, ph, cn, "alice", "In the space", false, "list", "dev/devplans")
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "dev/devplans", "", false, "", ""); err != nil {
		t.Fatalf("dev's list, no list named, with a main space's general: %v", err)
	}
	dev := taskmodel.SpaceOwner("dev")
	if got := openByID(cn, "alice")[inDev.ID]; got == nil || got.List != tasksyntax.GeneralListName || got.Owner != dev {
		t.Errorf("dev's task: %+v", got)
	}
	mustList(t, ph, cn, "bob", "board", false)
	inMain := newTestTask(t, ph, cn, "bob", "In the main space", false, "list", "board")
	if _, err := cn.DeleteListOp(ph, access.AsUser("bob"), "board", "", false, "", ""); err != nil {
		t.Errorf("bob's main-space list, no list named: %v", err)
	}
	if got := openByID(cn, "bob")[inMain.ID]; got == nil || got.List != tasksyntax.GeneralListName || !got.Owner.Shared() {
		t.Errorf("bob's task: %+v", got)
	}
	// alice sees both, by their refs; bob the main space's alone.
	lists := cn.TaskLists(access.AsUser("alice"))
	if l, ok := tasksyntax.ResolveList("general", lists); !ok || !l.Owner.Shared() {
		t.Errorf("alice's general: %+v", l)
	}
	if l, ok := tasksyntax.ResolveList("dev/general", lists); !ok || l.Owner != dev || tasksyntax.TaskListRef(openByID(cn, "alice")[inDev.ID], lists) != "dev/general" {
		t.Errorf("alice's dev/general: %+v", l)
	}
	for ref, l := range cn.TaskLists(access.AsUser("bob")) {
		if l.Owner == dev || strings.Contains(ref, "dev") {
			t.Errorf("bob sees %q", ref)
		}
	}
	// The space's general goes, and its pins; the main space's stays. A
	// general has no owners of its own: it is its space's owners' (alice,
	// made one here), not who deleted a list into it.
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "dev/general", "devplans", false, "", ""); !listsContentRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("dev/general deleted by who owns no space: %v", err)
	}
	accesstest.WriteSpace(t, cn.Access, "dev", "members = @dev:writes, alice:owns\n")
	if err := cn.PinListOp(access.AsUser("alice"), "dev/general", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "devlater", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "dev/general", "dev/devlater", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := listsContentRefsOf(cn.PinnedLists(access.AsUser("alice"), cn.TaskLists(access.AsUser("alice")))); len(got) != 0 {
		t.Errorf("alice's pins: %v", got)
	}
	if cn.TaskFiles.ReadLists(taskmodel.SharedOwner()).Find(tasksyntax.GeneralListName) == nil || cn.TaskFiles.ReadLists(dev).Find(tasksyntax.GeneralListName) != nil {
		t.Error("the wrong general went")
	}
}

// A list is named with its space: a plain name is the list of the space it
// is read in (the page's; the main space where there is no page) and never
// falls back to another space's, and a space's list read by who isn't in
// the space is no list, as a name no list has.
func TestAPlainNameIsOneSpacesList(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "plans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	dev := taskmodel.SpaceOwner("dev")
	lists := cn.TaskLists(access.AsUser("alice"))
	if l, ok := tasksyntax.ResolveList("plans", lists); ok {
		t.Errorf("plans where there is no page is %q's", l.Owner)
	}
	if l, ok := tasksyntax.ResolveList("dev/plans", lists); !ok || l.Owner != dev || l.Ref != "dev/plans" {
		t.Errorf("dev/plans: %+v", l)
	}
	if l, ok := cn.ListOnPage("plans", layouttest.Space("dev", "notes"), lists); !ok || l.Owner != dev {
		t.Errorf("plans on a page of dev: %+v", l)
	}
	if l, ok := cn.ListOnPage("plans", "main/index", lists); ok {
		t.Errorf("plans on the home page is %q's", l.Owner)
	}
	if l, ok := cn.ListOnPage("dev/plans", "main/index", lists); !ok || l.Owner != dev {
		t.Errorf("dev/plans on the home page: %+v", l)
	}
	mustList(t, ph, cn, "alice", "board", false)
	if l, ok := cn.ListOnPage("main/board", layouttest.Space("dev", "notes"), cn.TaskLists(access.AsUser("alice"))); !ok || !l.Owner.Shared() {
		t.Errorf("main/board on a page of dev: %+v", l)
	}
	if l, ok := cn.ListOnPage("board", layouttest.Space("dev", "notes"), cn.TaskLists(access.AsUser("alice"))); ok {
		t.Errorf("board on a page of dev is %q's", l.Owner)
	}
	if _, ok := tasksyntax.ResolveList("dev/plans", cn.TaskLists(access.AsUser("bob"))); ok {
		t.Error("bob, not in dev, has dev/plans")
	}
	// A snapshot names its list by its address.
	task := &access.Task{ID: "0123abcd-0000-0000-0000-000000000001", Title: "x"}
	snap := jsonobj.Obj{}
	snap.Set("list", "dev/plans")
	if diverted, err := cn.placeSnapshot(access.AsUser("alice"), task, snap, lists); err != nil || diverted || task.Owner != dev || task.List != "plans" {
		t.Errorf("a snapshot of dev/plans: owner %q, list %q", task.Owner, task.List)
	}
}

// Two spaces with a list of one name each: a name is one list's in its
// space only. Each is made, renamed and deleted by its own address, and a
// rename or a delete re-points only what names that list: an embed by its
// page's space, a link and a pin as the Tasks page reads them; and of
// dev's, only where every reader sees dev (bob, who reads the main space's
// page, isn't in it).
func TestTwoSpacesHaveAListOfOneName(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice, dev := access.AsUser("alice"), taskmodel.SpaceOwner("dev")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "todo", false)
	if ref, err := cn.CreateListOp(ph, alice, "todo", false, false, "dev", ""); err != nil || ref != "dev/todo" {
		t.Fatalf("dev's todo beside the main space's: %q, %v", ref, err)
	}
	if _, err := cn.CreateListOp(ph, alice, "Todo", false, false, "dev", ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("a second todo in dev: %v", err)
	}
	if err := cn.CheckNewList(alice, "todo", false, ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("a second todo in the main space: %v", err)
	}
	inMain := newTestTask(t, ph, cn, "alice", "In the main space", false, "list", "todo")
	inDev := newTestTask(t, ph, cn, "alice", "In dev", false, "list", "dev/todo")
	if inMain.Owner != taskmodel.SharedOwner() || inDev.Owner != dev || inDev.List != "todo" {
		t.Fatalf("the tasks: %+v, %+v", inMain, inDev)
	}
	for _, ref := range []string{"todo", "dev/todo"} {
		if err := cn.PinListOp(alice, ref, "1"); err != nil {
			t.Fatal(err)
		}
	}
	pages := map[string]string{
		"main/notes":                     "# Notes\n\n[[tasks: list=todo]] [[tasks: list=dev/todo]] [go](/tasks?list=todo)\n",
		layouttest.Space("dev", "notes"): "# Dev\n\n[[tasks: list=todo]] [[tasks: list=main/todo]] [go](/tasks?list=todo) [dev](/tasks?list=dev/todo)\n",
	}
	for slug, text := range pages { // one landing per space's store
		accesstest.Land(t, cn.Access, "alice", "Pages that name the lists", map[string]string{slug + ".md": text})
	}
	var done *listRename
	var err error
	done, err = cn.RenameListOp(ph, alice, "dev/todo", "doing", "")
	if err != nil || done.Ref != "dev/doing" || done.Tasks != 1 {
		t.Fatalf("dev's rename: %+v, %v", done, err)
	}
	for slug, want := range map[string]string{
		"main/notes":                     pages["main/notes"],
		layouttest.Space("dev", "notes"): "# Dev\n\n[[tasks: list=doing]] [[tasks: list=main/todo]] [go](/tasks?list=todo) [dev](/tasks?list=dev/doing)\n",
	} {
		if text, _ := accesstest.PageText(cn.Access, slug); text != want {
			t.Errorf("%s after dev's rename:\n%s", slug, text)
		}
	}
	if got := openByID(cn, "alice"); got[inMain.ID].List != "todo" || got[inDev.ID].List != "doing" {
		t.Errorf("the tasks after dev's rename: %q, %q", got[inMain.ID].List, got[inDev.ID].List)
	}
	if got := listsContentRefsOf(cn.PinnedLists(alice, cn.TaskLists(alice))); !slices.Equal(got, []string{"todo", "dev/doing"}) {
		t.Errorf("her pins after dev's rename: %v", got)
	}
	// The main space's takes the name dev's has now.
	done, err = cn.RenameListOp(ph, alice, "todo", "doing", "")
	if err != nil || done.Ref != "doing" {
		t.Fatalf("the main space's rename: %+v, %v", done, err)
	}
	for slug, want := range map[string]string{
		"main/notes":                     "# Notes\n\n[[tasks: list=doing]] [[tasks: list=dev/todo]] [go](/tasks?list=doing)\n",
		layouttest.Space("dev", "notes"): "# Dev\n\n[[tasks: list=doing]] [[tasks: list=main/doing]] [go](/tasks?list=doing) [dev](/tasks?list=dev/doing)\n",
	} {
		if text, _ := accesstest.PageText(cn.Access, slug); text != want {
			t.Errorf("%s after the main space's rename:\n%s", slug, text)
		}
	}
	// dev's goes, its task to dev's general; the main space's stays, and
	// so does its pin.
	if _, err := cn.DeleteListOp(ph, alice, "dev/doing", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	lists := cn.TaskLists(alice)
	if _, ok := lists["doing"]; !ok {
		t.Error("the main space's doing went with dev's")
	}
	if got := openByID(cn, "alice"); got[inMain.ID].List != "doing" || got[inDev.ID].List != tasksyntax.GeneralListName || got[inDev.ID].Owner != dev {
		t.Errorf("the tasks after dev's delete: %+v, %+v", got[inMain.ID], got[inDev.ID])
	}
	if got := listsContentRefsOf(cn.PinnedLists(alice, lists)); !slices.Equal(got, []string{"doing"}) {
		t.Errorf("her pins after dev's delete: %v", got)
	}
	// Shared into a space, a private list's name is refused only there.
	mustList(t, ph, cn, "alice", "plans", true)
	if _, err := cn.CreateListOp(ph, alice, "plans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.ShareListOp(ph, alice, "private/plans", "dev", "", ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("shared into dev beside its plans: %v", err)
	}
	_, asked := cn.ShareListOp(ph, alice, "private/plans", "", "", "")
	if ref, err := cn.ShareListOp(ph, alice, "private/plans", "", sharedtest.AskDigest(t, asked), ""); err != nil || ref != "plans" {
		t.Errorf("shared into the main space: %q, %v", ref, err)
	}
}

// A move stopped before its own landing leaves nothing: the list and its
// task stay in the main space, nothing of it is in dev, and no page or
// task of any place is re-pointed or committed (none names an address no
// list has). The move's landing can't place its task file in dev (a
// folder took its place after the plan was made).
func TestAMoveWhoseRePointingFailsMovesNothing(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "board", false)
	task := newTestTask(t, ph, cn, "alice", "Own", false, "list", "board")
	note := newTestTask(t, ph, cn, "alice", "Note", true, "description", "[go](/tasks?list=board)")
	listsContentWriteWikiFiles(t, cn, "Pages", layouttest.Space("dev", "plans.md"), "# P\n\n[[tasks: list=main/board]]\n",
		layouttest.Own("alice", "mine.md"), "# P\n\n[go](/tasks?list=board)\n")
	block := func([]string) error {
		x1InTheWay(t, cn, layouttest.TasksFile(layouttest.Space("dev"), "board"))
		return nil
	}
	_, asked := cn.SetListPlaceOp(ph, alice, "board", "dev", "", "")
	var err error
	_, err = cn.SetListPlaceOp(ph, alice, "board", "dev", sharedtest.AskDigest(t, asked), "", block)
	if err == nil {
		t.Fatal("the move went on")
	}
	if cn.TaskFiles.ReadLists(taskmodel.SharedOwner()).Find("board") == nil || cn.TaskFiles.ReadLists(taskmodel.SpaceOwner("dev")).Find("board") != nil {
		t.Error("the list moved")
	}
	if got := openByID(cn, "alice")[task.ID]; got == nil || got.Owner != taskmodel.SharedOwner() {
		t.Errorf("its task: %+v", got)
	}
	if got := openByID(cn, "alice")[note.ID]; got == nil || got.Description != "[go](/tasks?list=board)" {
		t.Errorf("alice's note: %+v", got)
	}
	if got := x1Pending(t, cn, layouttest.Space("dev", "plans.md"), layouttest.Own("alice")); got != "" {
		t.Errorf("left uncommitted:\n%s", got)
	}
	for _, c := range listRenameLandingVersions(t, cn) { // every store's
		if strings.Contains(c.Message, "Move list") || strings.Contains(c.Message, "Re-point") {
			t.Errorf("committed: %s", c.Message)
		}
	}
	for rel, want := range map[string]string{layouttest.Space("dev", "plans.md"): "main/board", layouttest.Own("alice", "mine.md"): "list=board)"} {
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); !strings.Contains(got, want) {
			t.Errorf("%s re-pointed: %q", rel, got)
		}
	}
}

// Text left unsaved on a page a list's move re-points is committed first,
// saying the move: "Save pages before moving list #board" (the list's
// name alone, which every reader of the page sees it by there).
func TestAMoveKeepsTextNotYetCommittedFirst(t *testing.T) {
	t.Parallel()
	aMoveKeepsTextNotYetCommittedFirst(t)
}

// TestAMoveKeepsTextNotYetCommittedFirst on SQLite.
func TestOnSQLiteAMoveKeepsTextNotYetCommittedFirst(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAMoveKeepsTextNotYetCommittedFirst")
	aMoveKeepsTextNotYetCommittedFirst(t)
}

// aMoveKeepsTextNotYetCommittedFirst: TestAMoveKeepsTextNotYetCommittedFirst, on the store in use.
func aMoveKeepsTextNotYetCommittedFirst(t *testing.T) {
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "board", false)
	listsContentWriteWikiFiles(t, cn, "Pages", layouttest.Space("dev", "plans.md"), "# P\n\n[[tasks: list=main/board]]\n")
	draft := "# P\n\n[[tasks: list=main/board]]\n\nA draft line\n"
	if !storetest.KeptWhole() {
		if err := pagefiles.WriteText(filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "plans.md")), draft, false); err != nil {
			t.Fatal(err)
		}
	} else { // no text stays out of a version there but a draft: Zonewiki's own
		accesstest.LandDraft(t, cn.Access, "", layouttest.Space("dev", "plans.md"), draft)
	}
	_, asked := cn.SetListPlaceOp(ph, alice, "board", "dev", "", "")
	var err error
	_, err = cn.SetListPlaceOp(ph, alice, "board", "dev", sharedtest.AskDigest(t, asked), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := x1SubjectsOf(t, cn, layouttest.Space("dev", "plans.md")); len(got) < 2 || got[1] != "Save pages before moving list #board" {
		t.Errorf("the commits before the move: %q", got)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "plans.md"))); got != strings.Replace(draft, "main/board", "board", 1) {
		t.Errorf("the page reads:\n%s", got)
	}
}

// A connection given only the main space renames the main space's board
// only where it sees: its page in the main space, not dev's page nor
// alice's own, which it wasn't given, though alice sees the list there.
func TestANarrowedConnectionRenamesAListOnlyWhereItSees(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "board", false)
	pages := []string{"main/plans.md", "# P\n\n[[tasks: list=board]]\n", layouttest.Space("dev", "plans.md"), "# P\n\n[[tasks: list=main/board]]\n",
		layouttest.Own("alice", "mine.md"), "# P\n\n[go](/tasks?list=board)\n"}
	listsContentWriteWikiFiles(t, cn, "Pages", pages...)
	narrowed := access.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main"})
	var err error
	_, err = cn.RenameListOp(ph, narrowed, "board", "plank", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(pages); i += 2 {
		want := pages[i+1]
		if i == 0 {
			want = "# P\n\n[[tasks: list=plank]]\n"
		}
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, pages[i])); got != want {
			t.Errorf("%s reads:\n%s", pages[i], got)
		}
	}
}

// A closed space that is open again by the time it is asked who writes
// there is refused as closed by every door that names it for a list, never
// taken for no space: the list would be made in, or moved to, the main
// space. The race is dana's look at the settings from before it closed: an
// admin's, who may reopen it, and who writes in it by them.
func TestAListForASpaceReopenedMeanwhileNeverGoesToTheMainSpace(t *testing.T) {
	cn := membersWiki(t)
	ph, dana := sharedtest.HoldPages(t, cn), access.AsUser("dana")
	accesstest.WriteSpace(t, cn.Access, "garden", "title = The garden\nmembers = dana:owns\n")
	mustList(t, ph, cn, "dana", "plans", false)
	dana.Under = cn.Settings()
	accesstest.WriteSpace(t, cn.Access, "garden", "title = The garden\nended = yes\nmembers = dana:owns\n")
	garden := access.SpacePlace("garden")
	if !cn.MayRestore(dana, garden) || cn.MayWriteTasksAt(dana, garden) != nil {
		t.Fatal("dana doesn't both reopen garden and write there")
	}
	want := access.MsgSpaceEndedClosed.With("The garden").String()
	for when, user := range map[string]access.Asker{"closed": access.AsUser("dana"), "reopened meanwhile": dana} {
		_, made := cn.CreateListOp(ph, user, "secret", false, false, "garden", "")
		for door, err := range map[string]error{"make": made, "share": cn.CheckShareList(user, "plans", "garden"), "move": cn.CheckListPlace(user, "plans", "garden")} {
			if !listsContentRefusedWith(err, refusal.RefusedReadOnly) || when == "closed" && err.Error() != want {
				t.Errorf("%s, %s: %v", when, door, err)
			}
		}
	}
	if tasksyntax.RegTaken(cn.TaskFiles.ReadLists(taskmodel.SharedOwner()), "secret") {
		t.Error("the list is in the main space")
	}
}

// A name taken where a list goes is refused alike by Make shared… and
// Who sees…, and by their dialogs' checks: as a name that is there
// (RefusedExists), with the place it is taken in by its own name, a space
// never called shared; nothing asked, nothing written.
func TestATakenNameIsRefusedAlikeByBothDoorsOfAMove(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	storetest.GitOn(t, cn.Store)
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	for _, group := range []string{"", "garden", "dev"} { // in each place a list to move and the name it is moved to
		if _, err := cn.CreateListOp(ph, alice, "herbs", false, false, group, ""); err != nil {
			t.Fatal(err)
		}
	}
	mustList(t, ph, cn, "alice", "herbs", true)
	before := listsContentTaskFilesText(t, cn)
	for _, c := range []struct{ from, to, where string }{{"garden/herbs", "", "the main space"}, {"herbs", "garden", "the space garden"}, {"garden/herbs", "dev", "the space dev"}} {
		_, shared := cn.ShareListOp(ph, alice, "private/herbs", c.to, "", "")
		_, moved := cn.SetListPlaceOp(ph, alice, c.from, c.to, "", "")
		for door, err := range map[string]error{
			"Make shared…": shared, "Make shared…'s check": cn.CheckShareList(alice, "private/herbs", c.to),
			"Who sees…": moved, "Who sees…'s check": cn.CheckListPlace(alice, c.from, c.to),
		} {
			if !listsContentRefusedWith(err, refusal.RefusedExists) {
				t.Errorf("%s to %s: not refused as a name that is there: %v", door, c.where, err)
			}
			if err == nil || !strings.HasPrefix(err.Error(), "There is a list #herbs in "+c.where+" already") {
				t.Errorf("%s to %s says: %v", door, c.where, err)
			}
		}
	}
	if after := listsContentTaskFilesText(t, cn); after != before {
		t.Errorf("a refused move wrote:\n%s", after)
	}
}

// Who may not put a list where it is to go (a space they aren't in, one
// they only read, the main space they are outside of) is told that by both
// doors, the same for a name taken there, one that isn't and lists that
// can't be read, and is asked nothing.
func TestAMoveToWhereOneMayNotPutListsTellsNothingOfThem(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	accesstest.WriteSpace(t, cn.Access, "garden", "title = The garden\nmembers = bob:owns\n")
	accesstest.WriteSpace(t, cn.Access, "orchard", "title = The orchard\nmembers = alice:owns, bob:reads\n")
	ph, alice, bob := sharedtest.HoldPages(t, cn), access.AsUser("alice"), access.AsUser("bob")
	places := map[string]access.Owner{"": taskmodel.SharedOwner(), "dev": taskmodel.SpaceOwner("dev"), "orchard": taskmodel.SpaceOwner("orchard")}
	for group := range places {
		if _, err := cn.CreateListOp(ph, alice, "herbs", false, false, group, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"herbs", "seeds", "unread"} {
		mustList(t, ph, cn, "bob", name, true)
		if _, err := cn.CreateListOp(ph, bob, name, false, false, "garden", ""); err != nil {
			t.Fatal(err)
		}
		for group, owner := range places {
			if name == "unread" {
				writeRegistry(t, cn, owner, "[[[")
			}
			want := cn.MayPutAt(bob, owner)
			if want == nil {
				t.Fatalf("bob may put lists in %q", group)
			}
			for door, err := range map[string]error{"share": cn.CheckShareList(bob, "private/"+name, group), "move": cn.CheckListPlace(bob, "garden/"+name, group)} {
				if err == nil || err.Error() != want.Error() {
					t.Errorf("%s of %s to %q: %v, want %v", door, name, group, err, want)
				}
			}
		}
	}
}

// What can't be read asks nothing and is refused at both doors and by
// their dialogs' checks, as the write would refuse it: the registry of the
// place a list goes to (whose names it can't tell) and the tasks of a list
// that goes; nothing written.
func TestAMoveThatCantBeReadIsRefusedBeforeItsQuestion(t *testing.T) {
	t.Parallel()
	for _, broken := range []string{"the registry it goes to", "its tasks"} {
		cn := taskMoveWiki(t)
		ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
		newTestTask(t, ph, cn, "alice", "Sow", false, "list", "garden/beds")
		if broken == "its tasks" {
			accesstest.ByHandAt(t, cn.Access, filepath.Join(cn.TaskFiles.Dir(taskmodel.SpaceOwner("garden")), "lists", "beds", "tasks.json"), "{")
		} else {
			writeRegistry(t, cn, taskmodel.SpaceOwner("yard"), "[[[")
		}
		before := listsContentTaskFilesText(t, cn)
		_, shared := cn.ShareListOp(ph, alice, "private/own", "yard", "", "")
		_, moved := cn.SetListPlaceOp(ph, alice, "garden/beds", "yard", "", "")
		for door, err := range map[string]error{
			"Make shared…": shared, "Make shared…'s check": cn.CheckShareList(alice, "private/own", "yard"),
			"Who sees…": moved, "Who sees…'s check": cn.CheckListPlace(alice, "garden/beds", "yard"),
		} {
			if !errors.Is(err, taskfiles.ErrCorrupt) {
				t.Errorf("%s, %s unreadable: %v", door, broken, err)
			}
		}
		if after := listsContentTaskFilesText(t, cn); after != before {
			t.Errorf("%s unreadable: a refused move wrote:\n%s", broken, after)
		}
	}
}

// A question that can't be put, of a place the mover doesn't see (any more:
// taken off it since the door asked), is a refusal, never leave to go on.
func TestAListsMoveWhoseQuestionCantBePutIsRefused(t *testing.T) {
	t.Parallel()
	cn := taskMoveWiki(t)
	bob := access.AsUser("bob")
	beds, ok := tasksyntax.ResolveList("garden/beds", cn.TaskLists(bob))
	if !ok {
		t.Fatal("bob doesn't see garden/beds")
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	if err := cn.listMoveAsked(bob, beds, taskmodel.SpaceOwner("dev"), ""); !listsContentRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a move to a space bob isn't in: %v", err)
	}
}

// Who sees… refuses a private list, which Make shared… alone takes out (and
// makes its mover's to manage), and the place a list is in already; and
// the question is of the list's closed tasks too: a yes stays one when a
// task of it is closed, as the same tasks go along.
func TestWhoSeesTakesNoPrivateListAndAsksOfClosedTasksToo(t *testing.T) {
	t.Parallel()
	cn := taskMoveWiki(t)
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	if err := cn.CheckListPlace(alice, "private/own", "yard"); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("a private list: %v", err)
	}
	if err := cn.CheckListPlace(alice, "garden/beds", "garden"); !listsContentRefusedWith(err, refusal.RefusedUnchanged) {
		t.Errorf("where it is already: %v", err)
	}
	sow := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "garden/beds")
	asked := sharedtest.AskDigest(t, cn.CheckListPlace(alice, "garden/beds", "yard"))
	done := jsonobj.Obj{}
	done.Set("completed", true)
	if _, err := cn.UpdateTask(alice, sow.ID, done, ""); err != nil {
		t.Fatal(err)
	}
	if openByID(cn, "alice")[sow.ID] != nil {
		t.Fatal("the task is still open")
	}
	if again := sharedtest.AskDigest(t, cn.CheckListPlace(alice, "garden/beds", "yard")); again != asked {
		t.Error("a task closed since is left out of the question")
	}
}
