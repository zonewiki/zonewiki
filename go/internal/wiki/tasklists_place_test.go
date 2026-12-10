package wiki

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A space's list deleted with no list named for its tasks: they stay in the
// space, in its own list general, made there for them; never in the main
// space's, where everyone in the main space reads them. The commit, which
// writes nothing outside the space, is no change of an outsider's.
func TestASpacesListDeletedKeepsItsTasksInItsSpace(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	if _, err := wk.CreateListOp(access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	task := newTestTask(t, wk, "alice", "Buy the quokkazeph company", false, "list", "dev/devplans")
	if _, err := wk.DeleteListOp(access.AsUser("alice"), "dev/devplans", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	dev := taskmodel.SpaceOwner("dev")
	if got := openByID(wk, "alice")[task.ID]; got == nil || got.Owner != dev || got.List != tasksyntax.GeneralListName {
		t.Errorf("the task after its list went: %+v", got)
	}
	if got := openByID(wk, "bob")[task.ID]; got != nil {
		t.Errorf("bob, outside the space, sees its task in list %q of owner %q", got.List, got.Owner)
	}
	if wk.TaskFiles.ReadLists(dev).Find(tasksyntax.GeneralListName) == nil || wk.TaskFiles.ReadLists(taskmodel.SharedOwner).Find(tasksyntax.GeneralListName) != nil {
		t.Error("general is made in the main space, or not in the space")
	}
	if l, ok := wk.TaskLists(access.AsUser("alice"))["dev/general"]; !ok || l.Owner != dev {
		t.Errorf("alice's general: %+v", l)
	}
	for _, e := range must(wk.WikiChanges(access.AsUser("bob"), ChangesOf{}, 100)) {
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
	wk := importOpWiki(t)
	if _, err := wk.CreateListOp(access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, wk, "alice", "board", false)
	task := newTestTask(t, wk, "alice", "Plan the year", false, "list", "dev/devplans")
	_, asked := wk.DeleteListOp(access.AsUser("alice"), "dev/devplans", "board", false, "", "")
	if _, err := wk.DeleteListOp(access.AsUser("alice"), "dev/devplans", "board", false, askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(wk, "bob")[task.ID]; got == nil || got.List != "board" {
		t.Fatalf("the task in board: %+v", got)
	}
	seen := false
	for _, e := range must(wk.WikiChanges(access.AsUser("bob"), ChangesOf{}, 100)) {
		if strings.Contains(e.Msg, "devplans") {
			t.Errorf("bob's Changes say %q", e.Msg)
		}
		seen = seen || strings.Contains(e.Msg, "list")
	}
	if !seen {
		t.Error("bob's Changes have no word of the list")
	}
	found := false
	for _, e := range must(wk.WikiChanges(access.AsUser("alice"), ChangesOf{}, 100)) {
		found = found || strings.Contains(e.Msg, "Delete list #devplans")
	}
	if !found {
		t.Error("alice, in the space, isn't told the list's name")
	}
}

// Ending a space whose lists were deleted leaves none of its tasks outside
// it: they are in its general, which closes with it, seen by no one, its
// members neither, until Restore brings it back, the task in it.
func TestEndingASpaceWhoseListsWentLeavesItsTasksInIt(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, "dev", "members = alice:owns, @dev:writes\n")
	alice := access.AsUser("alice")
	if _, err := wk.CreateListOp(alice, "beds", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	task := newTestTask(t, wk, "alice", "Dig the zebrawombat bed", false, "list", "dev/beds")
	if _, err := wk.DeleteListOp(alice, "dev/beds", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.DeleteListOp(alice, "dev/general", "", false, "", ""); !refusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("the space's general, which alice manages as she did beds, went with its tasks and no list named: %v", err)
	}
	if _, err := endIt(t, wk, alice, "dev", SpacePagesDelete, "", ""); err != nil {
		t.Fatalf("not ended: %v", err)
	}
	for _, who := range []string{"frank", "bob", "alice"} {
		if got := openByID(wk, who)[task.ID]; got != nil {
			t.Errorf("%s sees the ended space's task: %+v", who, got)
		}
	}
	if err := wk.RestoreSpaceOp(alice, "dev", restoreSpaceYes(wk, alice, "dev")); err != nil {
		t.Fatal(err)
	}
	got := openByID(wk, "alice")[task.ID]
	if got == nil || got.Owner != taskmodel.SpaceOwner("dev") {
		t.Errorf("the task left the space: %+v", got)
	}
}

// A task's snapshot (an undo after a delete, an import) whose list is gone
// goes to its own space's general, as the snapshot names the space, or
// nowhere, where the restorer doesn't write there; never to the main
// space's.
func TestASnapshotWhoseListIsGoneGoesToItsSpace(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	if _, err := wk.CreateListOp(access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	place := func(user, snapshot string) (*access.Task, bool, bool) {
		task := &access.Task{ID: "0123abcd-0000-0000-0000-000000000000", Title: "x", Assignee: "alice"}
		snap := JSONObj{}
		if err := json.Unmarshal([]byte(snapshot), &snap); err != nil {
			t.Fatal(err)
		}
		return task, wk.PlaceSnapshot(access.AsUser(user), task, snap, wk.TaskLists(access.AsUser(user))), false
	}
	dev := taskmodel.SpaceOwner("dev")
	if task, general, inbox := place("alice", `{"list":"devplans-renamed","space":"dev"}`); !general || inbox || task.Owner != dev || task.List != tasksyntax.GeneralListName {
		t.Errorf("alice's: owner %q, list %q (general %v, inbox %v)", task.Owner, task.List, general, inbox)
	}
	// Its own list, when it is there.
	if task, general, _ := place("alice", `{"list":"devplans","space":"dev"}`); general || task.Owner != dev || task.List != "devplans" {
		t.Errorf("into its list: owner %q, list %q", task.Owner, task.List)
	}
	// Where the restorer may not put it, it is put there all the same, for
	// the caller to refuse (MayPutAt), as for a list it names: a write
	// outside says nothing of what is there.
	for _, c := range []struct{ user, snap string }{
		{"bob", `{"list":"devplans-renamed","space":"dev"}`}, // not in it
		{"alice", `{"list":"x","space":"nosuch"}`},           // no such space
		{"alice", `{"list":"x","space":"../dev"}`},           // no space's name
		{"bob", `{"list":"devplans","space":"dev"}`},         // a list he doesn't see
	} {
		task, general, inbox := place(c.user, c.snap)
		if inbox || task.Owner.Shared() || task.Owner.Personal() || wk.MayPutAt(access.AsUser(c.user), task.Owner) == nil {
			t.Errorf("%s, %s: owner %q, list %q (general %v, inbox %v)", c.user, c.snap, task.Owner, task.List, general, inbox)
		}
	}
	// A main space's task: the main space's general, as before.
	if task, general, inbox := place("bob", `{"list":"gone"}`); !general || inbox || task.Owner != taskmodel.SharedOwner || task.List != tasksyntax.GeneralListName {
		t.Errorf("a main space's task: owner %q, list %q", task.Owner, task.List)
	}
	// With general a list of the main space, the space's is its own all the same.
	makeGeneral(t, wk, taskmodel.SharedOwner)
	if task, general, _ := place("alice", `{"list":"gone","space":"dev"}`); !general || task.Owner != dev {
		t.Errorf("with the main space's general there: owner %q, list %q", task.Owner, task.List)
	}
}

// The API's task says its space, for a space's task: what a snapshot of it
// carries back.
func TestAnAPITaskSaysItsSpace(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	if _, err := wk.CreateListOp(access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	inSpace := newTestTask(t, wk, "alice", "In the space", false, "list", "dev/devplans")
	inMain := newTestTask(t, wk, "alice", "In the main space", false)
	for task, want := range map[*access.Task]string{inSpace: `"space":"dev"`, inMain: ""} {
		b, err := json.Marshal(APITask{Task: task, Cn: wk.Content})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(b), `"space"`); want == "" && got != 0 || want != "" && (got != 1 || !strings.Contains(string(b), want)) {
			t.Errorf("%s: %s", task.Title, b)
		}
	}
	// A key of that name kept from a file is no second one.
	inSpace.Extra = map[string]json.RawMessage{"space": json.RawMessage(`"main"`)}
	if b, _ := json.Marshal(APITask{Task: inSpace, Cn: wk.Content}); strings.Count(string(b), `"space"`) != 1 || !strings.Contains(string(b), `"space":"dev"`) {
		t.Errorf("with a space in the file: %s", b)
	}
}

// general is one per place: a space's made for its tasks leaves the main
// space its own, and the other way round. Each takes its own place's
// tasks, from a delete or a restore; a member of the space names the
// space's as dev/general, and who isn't in it never sees it.
func TestEachPlaceHasItsOwnGeneral(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	makeGeneral(t, wk, taskmodel.SharedOwner) // the main space's, as most wikis have it
	if _, err := wk.CreateListOp(access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	inDev := newTestTask(t, wk, "alice", "In the space", false, "list", "dev/devplans")
	if _, err := wk.DeleteListOp(access.AsUser("alice"), "dev/devplans", "", false, "", ""); err != nil {
		t.Fatalf("dev's list, no list named, with a main space's general: %v", err)
	}
	dev := taskmodel.SpaceOwner("dev")
	if got := openByID(wk, "alice")[inDev.ID]; got == nil || got.List != tasksyntax.GeneralListName || got.Owner != dev {
		t.Errorf("dev's task: %+v", got)
	}
	mustList(t, wk, "bob", "board", false)
	inMain := newTestTask(t, wk, "bob", "In the main space", false, "list", "board")
	if _, err := wk.DeleteListOp(access.AsUser("bob"), "board", "", false, "", ""); err != nil {
		t.Errorf("bob's main-space list, no list named: %v", err)
	}
	if got := openByID(wk, "bob")[inMain.ID]; got == nil || got.List != tasksyntax.GeneralListName || !got.Owner.Shared() {
		t.Errorf("bob's task: %+v", got)
	}
	// Restores: each to its own place's.
	for _, c := range []struct {
		user, snap string
		owner      access.Owner
	}{{"bob", `{"list":"gone"}`, taskmodel.SharedOwner}, {"alice", `{"list":"gone"}`, taskmodel.SharedOwner},
		{"alice", `{"list":"general"}`, taskmodel.SharedOwner}, {"alice", `{"list":"gone","space":"dev"}`, dev},
		{"alice", `{"list":"general","space":"dev"}`, dev}} {
		task := &access.Task{ID: "0123abcd-0000-0000-0000-000000000001", Title: "x"}
		snap := JSONObj{}
		if err := json.Unmarshal([]byte(c.snap), &snap); err != nil {
			t.Fatal(err)
		}
		general := wk.PlaceSnapshot(access.AsUser(c.user), task, snap, wk.TaskLists(access.AsUser(c.user)))
		if task.Owner != c.owner || task.List != tasksyntax.GeneralListName || general == strings.Contains(c.snap, `"general"`) {
			t.Errorf("%s %s: owner %q list %q general %v", c.user, c.snap, task.Owner, task.List, general)
		}
	}
	// alice sees both, by their refs; bob the main space's alone.
	lists := wk.TaskLists(access.AsUser("alice"))
	if l, ok := tasksyntax.ResolveList("general", lists); !ok || !l.Owner.Shared() {
		t.Errorf("alice's general: %+v", l)
	}
	if l, ok := tasksyntax.ResolveList("dev/general", lists); !ok || l.Owner != dev || tasksyntax.TaskListRef(openByID(wk, "alice")[inDev.ID], lists) != "dev/general" {
		t.Errorf("alice's dev/general: %+v", l)
	}
	for ref, l := range wk.TaskLists(access.AsUser("bob")) {
		if l.Owner == dev || strings.Contains(ref, "dev") {
			t.Errorf("bob sees %q", ref)
		}
	}
	// The space's general goes, and its pins; the main space's stays. A
	// general has no owners of its own: it is its space's owners' (alice,
	// made one here), not who deleted a list into it.
	if _, err := wk.DeleteListOp(access.AsUser("alice"), "dev/general", "devplans", false, "", ""); !refusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("dev/general deleted by who owns no space: %v", err)
	}
	writeSpace(t, wk, "dev", "members = @dev:writes, alice:owns\n")
	if err := wk.PinListOp(access.AsUser("alice"), "dev/general", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.CreateListOp(access.AsUser("alice"), "devlater", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.DeleteListOp(access.AsUser("alice"), "dev/general", "dev/devlater", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := refsOf(wk.PinnedLists(access.AsUser("alice"), wk.TaskLists(access.AsUser("alice")))); len(got) != 0 {
		t.Errorf("alice's pins: %v", got)
	}
	if wk.TaskFiles.ReadLists(taskmodel.SharedOwner).Find(tasksyntax.GeneralListName) == nil || wk.TaskFiles.ReadLists(dev).Find(tasksyntax.GeneralListName) != nil {
		t.Error("the wrong general went")
	}
}

// A list is named with its space: a plain name is the list of the space it
// is read in (the page's; the main space where there is no page) and never
// falls back to another space's, and a space's list read by who isn't in
// the space is no list, as a name no list has.
func TestAPlainNameIsOneSpacesList(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	if _, err := wk.CreateListOp(access.AsUser("alice"), "plans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	dev := taskmodel.SpaceOwner("dev")
	lists := wk.TaskLists(access.AsUser("alice"))
	if l, ok := tasksyntax.ResolveList("plans", lists); ok {
		t.Errorf("plans where there is no page is %q's", l.Owner)
	}
	if l, ok := tasksyntax.ResolveList("dev/plans", lists); !ok || l.Owner != dev || l.Ref != "dev/plans" {
		t.Errorf("dev/plans: %+v", l)
	}
	if l, ok := wk.ListOnPage("plans", "spaces/dev/notes", lists); !ok || l.Owner != dev {
		t.Errorf("plans on a page of dev: %+v", l)
	}
	if l, ok := wk.ListOnPage("plans", "index", lists); ok {
		t.Errorf("plans on the home page is %q's", l.Owner)
	}
	if l, ok := wk.ListOnPage("dev/plans", "index", lists); !ok || l.Owner != dev {
		t.Errorf("dev/plans on the home page: %+v", l)
	}
	mustList(t, wk, "alice", "board", false)
	if l, ok := wk.ListOnPage("main/board", "spaces/dev/notes", wk.TaskLists(access.AsUser("alice"))); !ok || !l.Owner.Shared() {
		t.Errorf("main/board on a page of dev: %+v", l)
	}
	if l, ok := wk.ListOnPage("board", "spaces/dev/notes", wk.TaskLists(access.AsUser("alice"))); ok {
		t.Errorf("board on a page of dev is %q's", l.Owner)
	}
	if _, ok := tasksyntax.ResolveList("dev/plans", wk.TaskLists(access.AsUser("bob"))); ok {
		t.Error("bob, not in dev, has dev/plans")
	}
	// A snapshot names its list by its address.
	task := &access.Task{ID: "0123abcd-0000-0000-0000-000000000001", Title: "x"}
	snap := JSONObj{}
	snap.Set("list", "dev/plans")
	if general := wk.PlaceSnapshot(access.AsUser("alice"), task, snap, lists); general || task.Owner != dev || task.List != "plans" {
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
	wk := importOpWiki(t)
	alice, dev := access.AsUser("alice"), taskmodel.SpaceOwner("dev")
	mustList(t, wk, "alice", "todo", false)
	if ref, err := wk.CreateListOp(alice, "todo", false, false, "dev", ""); err != nil || ref != "dev/todo" {
		t.Fatalf("dev's todo beside the main space's: %q, %v", ref, err)
	}
	if _, err := wk.CreateListOp(alice, "Todo", false, false, "dev", ""); !refusedWith(err, refusal.RefusedExists) {
		t.Errorf("a second todo in dev: %v", err)
	}
	if err := wk.CheckNewList(alice, "todo", false, ""); !refusedWith(err, refusal.RefusedExists) {
		t.Errorf("a second todo in the main space: %v", err)
	}
	inMain := newTestTask(t, wk, "alice", "In the main space", false, "list", "todo")
	inDev := newTestTask(t, wk, "alice", "In dev", false, "list", "dev/todo")
	if inMain.Owner != "" || inDev.Owner != dev || inDev.List != "todo" {
		t.Fatalf("the tasks: %+v, %+v", inMain, inDev)
	}
	for _, ref := range []string{"todo", "dev/todo"} {
		if err := wk.PinListOp(alice, ref, "1"); err != nil {
			t.Fatal(err)
		}
	}
	pages := map[string]string{
		"notes":            "# Notes\n\n[[tasks: list=todo]] [[tasks: list=dev/todo]] [go](/tasks?list=todo)\n",
		"spaces/dev/notes": "# Dev\n\n[[tasks: list=todo]] [[tasks: list=main/todo]] [go](/tasks?list=todo) [dev](/tasks?list=dev/todo)\n",
	}
	var paths []string
	for slug, text := range pages {
		path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(slug)+".md")
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	if err := wk.GitCommit("alice", "Pages that name the lists", paths...); err != nil {
		t.Fatal(err)
	}
	wk.PagesMu.Lock()
	done, err := wk.RenameListOp(alice, "dev/todo", "doing", "")
	wk.PagesMu.Unlock()
	if err != nil || done.Ref != "dev/doing" || done.Tasks != 1 {
		t.Fatalf("dev's rename: %+v, %v", done, err)
	}
	for slug, want := range map[string]string{
		"notes":            pages["notes"],
		"spaces/dev/notes": "# Dev\n\n[[tasks: list=doing]] [[tasks: list=main/todo]] [go](/tasks?list=todo) [dev](/tasks?list=dev/doing)\n",
	} {
		if text, _ := pagefiles.ReadText(wk.SafePath(slug)); text != want {
			t.Errorf("%s after dev's rename:\n%s", slug, text)
		}
	}
	if got := openByID(wk, "alice"); got[inMain.ID].List != "todo" || got[inDev.ID].List != "doing" {
		t.Errorf("the tasks after dev's rename: %q, %q", got[inMain.ID].List, got[inDev.ID].List)
	}
	if got := refsOf(wk.PinnedLists(alice, wk.TaskLists(alice))); !slices.Equal(got, []string{"todo", "dev/doing"}) {
		t.Errorf("her pins after dev's rename: %v", got)
	}
	// The main space's takes the name dev's has now.
	wk.PagesMu.Lock()
	done, err = wk.RenameListOp(alice, "todo", "doing", "")
	wk.PagesMu.Unlock()
	if err != nil || done.Ref != "doing" {
		t.Fatalf("the main space's rename: %+v, %v", done, err)
	}
	for slug, want := range map[string]string{
		"notes":            "# Notes\n\n[[tasks: list=doing]] [[tasks: list=dev/todo]] [go](/tasks?list=doing)\n",
		"spaces/dev/notes": "# Dev\n\n[[tasks: list=doing]] [[tasks: list=main/doing]] [go](/tasks?list=doing) [dev](/tasks?list=dev/doing)\n",
	} {
		if text, _ := pagefiles.ReadText(wk.SafePath(slug)); text != want {
			t.Errorf("%s after the main space's rename:\n%s", slug, text)
		}
	}
	// dev's goes, its task to dev's general; the main space's stays, and
	// so does its pin.
	if _, err := wk.DeleteListOp(alice, "dev/doing", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	lists := wk.TaskLists(alice)
	if _, ok := lists["doing"]; !ok {
		t.Error("the main space's doing went with dev's")
	}
	if got := openByID(wk, "alice"); got[inMain.ID].List != "doing" || got[inDev.ID].List != tasksyntax.GeneralListName || got[inDev.ID].Owner != dev {
		t.Errorf("the tasks after dev's delete: %+v, %+v", got[inMain.ID], got[inDev.ID])
	}
	if got := refsOf(wk.PinnedLists(alice, lists)); !slices.Equal(got, []string{"doing"}) {
		t.Errorf("her pins after dev's delete: %v", got)
	}
	// Shared into a space, a private list's name is refused only there.
	mustList(t, wk, "alice", "plans", true)
	if _, err := wk.CreateListOp(alice, "plans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.ShareListOp(alice, "private/plans", "dev", "", ""); !refusedWith(err, refusal.RefusedExists) {
		t.Errorf("shared into dev beside its plans: %v", err)
	}
	_, asked := wk.ShareListOp(alice, "private/plans", "", "", "")
	if ref, err := wk.ShareListOp(alice, "private/plans", "", askDigest(t, asked), ""); err != nil || ref != "plans" {
		t.Errorf("shared into the main space: %q, %v", ref, err)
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
	wk := importOpWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	mustList(t, wk, "alice", "board", false)
	text := "[go](/tasks?list=board) [[tasks: list=board]]"
	own := newTestTask(t, wk, "alice", "Own", false, "list", "board", "description", text)
	other := newTestTask(t, wk, "alice", "Other", false, "description", text)
	for _, who := range []access.Asker{alice, bob} {
		if err := wk.PinListOp(who, "board", "1"); err != nil {
			t.Fatal(err)
		}
		if _, err := wk.FollowListOp(who, "board", true); err != nil {
			t.Fatal(err)
		}
	}
	embed, link := "# P\n\n[[tasks: list=board]]\n", "# P\n\n[go](/tasks?list=board)\n"
	writeWikiFiles(t, wk, "Pages", "plans.md", embed, "spaces/dev/plans.md", "# P\n\n[[tasks: list=main/board]]\n",
		"spaces/~/alice/mine.md", link, "spaces/~/bob/mine.md", link)
	before := changesSay(wk, "bob")
	_, asked := wk.SetListPlaceOp(alice, "board", "dev", "", "")
	wk.PagesMu.Lock()
	ref, err := wk.SetListPlaceOp(alice, "board", "dev", askDigest(t, asked), "")
	wk.PagesMu.Unlock()
	if err != nil || ref != "dev/board" {
		t.Fatalf("the move: %q, %v", ref, err)
	}
	for slug, want := range map[string]string{
		"plans.md":               embed,
		"spaces/dev/plans.md":    "# P\n\n[[tasks: list=board]]\n",
		"spaces/~/alice/mine.md": "# P\n\n[go](/tasks?list=dev/board)\n",
		"spaces/~/bob/mine.md":   link,
	} {
		if got := fileText(t, filepath.Join(wk.Cfg.Data, slug)); got != want {
			t.Errorf("%s reads:\n%s", slug, got)
		}
	}
	want := "Re-point links and pins to a moved list\n\nspaces/~/alice/_tasks/lists.json\nspaces/~/alice/mine.md\n" +
		"Move list #board to the space dev\n\n_tasks/lists.json\nspaces/dev/_tasks/lists.json\n" +
		"spaces/dev/_tasks/lists/board/tasks.json\nspaces/dev/plans.md\n"
	if r := wk.RunGit("log", "-2", "--name-only", "--format=%s"); r.Stdout != want {
		t.Errorf("the commits:\n%s", r.Stdout)
	}
	if got := openByID(wk, "alice"); got[own.ID].Description != "[go](/tasks?list=dev/board) [[tasks: list=board]]" || got[other.ID].Description != text {
		t.Errorf("the tasks' text: %q, %q", got[own.ID].Description, got[other.ID].Description)
	}
	if got := refsOf(wk.PinnedLists(alice, wk.TaskLists(alice))); !slices.Contains(got, "dev/board") {
		t.Errorf("alice's pins: %v", got)
	}
	if reg := wk.TaskFiles.ReadLists(taskmodel.UserOwner("bob")); !slices.Contains(reg.Pinned, "board") {
		t.Errorf("bob's pins: %v", reg.Pinned)
	}
	if w := wk.WatchesOf("alice"); w.Lists[ListFollowKey(taskmodel.SpaceOwner("dev"), "board")] == "" {
		t.Errorf("alice follows %v", w.Lists)
	}
	if w := wk.WatchesOf("bob"); len(w.Lists) != 0 {
		t.Errorf("bob follows %v", w.Lists)
	}
	if said := changesSay(wk, "bob"); strings.Contains(said, "Re-point") || strings.Contains(said, "dev") {
		t.Errorf("bob's Changes, before:\n%s\nnow:\n%s", before, said)
	}
}

// A move whose re-pointing fails part way stops there, as a rename does:
// the list and its task stay in the main space, nothing of it is in dev,
// and what was re-pointed (the pages) is committed, as Zonewiki's: the
// move wasn't made, and they name no list until it is moved again.
// alice's own task file can't be written (a folder took its place after
// the plan was made).
func TestAMoveWhoseRePointingFailsMovesNothing(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	alice := access.AsUser("alice")
	mustList(t, wk, "alice", "board", false)
	task := newTestTask(t, wk, "alice", "Own", false, "list", "board")
	note := newTestTask(t, wk, "alice", "Note", true, "description", "[go](/tasks?list=board)")
	writeWikiFiles(t, wk, "Pages", "spaces/dev/plans.md", "# P\n\n[[tasks: list=main/board]]\n",
		"spaces/~/alice/mine.md", "# P\n\n[go](/tasks?list=board)\n")
	var notes string
	for _, f := range taskFilesOf(t, wk, []access.Owner{taskmodel.UserOwner("alice")}) {
		if strings.Contains(fileText(t, f.Path), note.ID) {
			notes = f.Path
		}
	}
	block := func([]string) error {
		if err := os.Remove(notes); err != nil {
			return err
		}
		return os.MkdirAll(filepath.Join(notes, "in-the-way"), 0o755)
	}
	_, asked := wk.SetListPlaceOp(alice, "board", "dev", "", "")
	wk.PagesMu.Lock()
	_, err := wk.SetListPlaceOp(alice, "board", "dev", askDigest(t, asked), "", block)
	wk.PagesMu.Unlock()
	if err == nil {
		t.Fatal("the move went on")
	}
	if wk.TaskFiles.ReadLists(taskmodel.SharedOwner).Find("board") == nil || wk.TaskFiles.ReadLists(taskmodel.SpaceOwner("dev")).Find("board") != nil {
		t.Error("the list moved")
	}
	if got := openByID(wk, "alice")[task.ID]; got == nil || got.Owner != taskmodel.SharedOwner {
		t.Errorf("its task: %+v", got)
	}
	if r := wk.RunGit("status", "--porcelain", "--", "spaces/dev", "spaces/~/alice/mine.md"); r.Stdout != "" {
		t.Errorf("left uncommitted:\n%s", r.Stdout)
	}
	if r := wk.RunGit("log", "-1", "--format=%an|%s"); strings.Contains(r.Stdout, "Move list") {
		t.Errorf("the last commit: %s", r.Stdout)
	}
}

// Text left unsaved on a page a list's move re-points is committed first,
// saying the move: "Save pages before moving list #board" (the list's
// name alone, which every reader of the page sees it by there).
func TestAMoveKeepsTextNotYetCommittedFirst(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	alice := access.AsUser("alice")
	mustList(t, wk, "alice", "board", false)
	writeWikiFiles(t, wk, "Pages", "spaces/dev/plans.md", "# P\n\n[[tasks: list=main/board]]\n")
	draft := "# P\n\n[[tasks: list=main/board]]\n\nA draft line\n"
	if err := pagefiles.WriteText(filepath.Join(wk.Cfg.Data, "spaces/dev/plans.md"), draft, false); err != nil {
		t.Fatal(err)
	}
	_, asked := wk.SetListPlaceOp(alice, "board", "dev", "", "")
	wk.PagesMu.Lock()
	_, err := wk.SetListPlaceOp(alice, "board", "dev", askDigest(t, asked), "")
	wk.PagesMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if r := wk.RunGit("log", "-1", "--skip=1", "--format=%s", "--", "spaces/dev/plans.md"); r.Stdout != "Save pages before moving list #board\n" {
		t.Errorf("the commit before the move: %q", r.Stdout)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "spaces/dev/plans.md")); got != strings.Replace(draft, "main/board", "board", 1) {
		t.Errorf("the page reads:\n%s", got)
	}
}

// A connection given only the main space renames the main space's board
// only where it sees: its page in the main space, not dev's page nor
// alice's own, which it wasn't given, though alice sees the list there.
func TestANarrowedConnectionRenamesAListOnlyWhereItSees(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	mustList(t, wk, "alice", "board", false)
	pages := []string{"plans.md", "# P\n\n[[tasks: list=board]]\n", "spaces/dev/plans.md", "# P\n\n[[tasks: list=main/board]]\n",
		"spaces/~/alice/mine.md", "# P\n\n[go](/tasks?list=board)\n"}
	writeWikiFiles(t, wk, "Pages", pages...)
	narrowed := access.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main"})
	wk.PagesMu.Lock()
	_, err := wk.RenameListOp(narrowed, "board", "plank", "")
	wk.PagesMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(pages); i += 2 {
		want := pages[i+1]
		if i == 0 {
			want = "# P\n\n[[tasks: list=plank]]\n"
		}
		if got := fileText(t, filepath.Join(wk.Cfg.Data, pages[i])); got != want {
			t.Errorf("%s reads:\n%s", pages[i], got)
		}
	}
}
