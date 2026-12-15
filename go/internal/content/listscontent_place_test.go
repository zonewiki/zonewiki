package content

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
)

// A space's list deleted with no list named for its tasks: they stay in the
// space, in its own list general, made there for them; never in the main
// space's, where everyone in the main space reads them. The commit, which
// writes nothing outside the space, is no change of an outsider's.
func TestASpacesListDeletedKeepsItsTasksInItsSpace(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	if _, err := cn.CreateListOp(access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	task := newTestTask(t, cn, "alice", "Buy the quokkazeph company", false, "list", "dev/devplans")
	if _, err := cn.DeleteListOp(access.AsUser("alice"), "dev/devplans", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	dev := taskmodel.SpaceOwner("dev")
	if got := openByID(cn, "alice")[task.ID]; got == nil || got.Owner != dev || got.List != tasksyntax.GeneralListName {
		t.Errorf("the task after its list went: %+v", got)
	}
	if got := openByID(cn, "bob")[task.ID]; got != nil {
		t.Errorf("bob, outside the space, sees its task in list %q of owner %q", got.List, got.Owner)
	}
	if cn.TaskFiles.ReadLists(dev).Find(tasksyntax.GeneralListName) == nil || cn.TaskFiles.ReadLists(taskmodel.SharedOwner).Find(tasksyntax.GeneralListName) != nil {
		t.Error("general is made in the main space, or not in the space")
	}
	if l, ok := cn.TaskLists(access.AsUser("alice"))["dev/general"]; !ok || l.Owner != dev {
		t.Errorf("alice's general: %+v", l)
	}
	for _, e := range must(cn.WikiChanges(access.AsUser("bob"), history.ChangesOf{}, 100)) {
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
	if _, err := cn.CreateListOp(access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, cn, "alice", "board", false)
	task := newTestTask(t, cn, "alice", "Plan the year", false, "list", "dev/devplans")
	_, asked := cn.DeleteListOp(access.AsUser("alice"), "dev/devplans", "board", false, "", "")
	if _, err := cn.DeleteListOp(access.AsUser("alice"), "dev/devplans", "board", false, askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "bob")[task.ID]; got == nil || got.List != "board" {
		t.Fatalf("the task in board: %+v", got)
	}
	seen := false
	for _, e := range must(cn.WikiChanges(access.AsUser("bob"), history.ChangesOf{}, 100)) {
		if strings.Contains(e.Msg, "devplans") {
			t.Errorf("bob's Changes say %q", e.Msg)
		}
		seen = seen || strings.Contains(e.Msg, "list")
	}
	if !seen {
		t.Error("bob's Changes have no word of the list")
	}
	found := false
	for _, e := range must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{}, 100)) {
		found = found || strings.Contains(e.Msg, "Delete list #devplans")
	}
	if !found {
		t.Error("alice, in the space, isn't told the list's name")
	}
}

// A task's snapshot (an undo after a delete, an import) whose list is gone
// goes to its own space's general, as the snapshot names the space, or
// nowhere, where the restorer doesn't write there; never to the main
// space's.
func TestASnapshotWhoseListIsGoneGoesToItsSpace(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	if _, err := cn.CreateListOp(access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	place := func(user, snapshot string) (*access.Task, bool, bool) {
		task := &access.Task{ID: "0123abcd-0000-0000-0000-000000000000", Title: "x", Assignee: "alice"}
		snap := jsonobj.Obj{}
		if err := json.Unmarshal([]byte(snapshot), &snap); err != nil {
			t.Fatal(err)
		}
		return task, cn.PlaceSnapshot(access.AsUser(user), task, snap, cn.TaskLists(access.AsUser(user))), false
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
		if inbox || task.Owner.Shared() || task.Owner.Personal() || cn.MayPutAt(access.AsUser(c.user), task.Owner) == nil {
			t.Errorf("%s, %s: owner %q, list %q (general %v, inbox %v)", c.user, c.snap, task.Owner, task.List, general, inbox)
		}
	}
	// Where the restorer may put it, MayPutAt lets it.
	if err := cn.MayPutAt(access.AsUser("alice"), dev); err != nil {
		t.Errorf("alice may not put a task in dev: %v", err)
	}
	// A main space's task: the main space's general, as before.
	if task, general, inbox := place("bob", `{"list":"gone"}`); !general || inbox || task.Owner != taskmodel.SharedOwner || task.List != tasksyntax.GeneralListName {
		t.Errorf("a main space's task: owner %q, list %q", task.Owner, task.List)
	}
	// With general a list of the main space, the space's is its own all the same.
	listsContentMakeGeneral(t, cn, taskmodel.SharedOwner)
	if task, general, _ := place("alice", `{"list":"gone","space":"dev"}`); !general || task.Owner != dev {
		t.Errorf("with the main space's general there: owner %q, list %q", task.Owner, task.List)
	}
}

// The API's task says its space, for a space's task: what a snapshot of it
// carries back.
func TestAnAPITaskSaysItsSpace(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	if _, err := cn.CreateListOp(access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	inSpace := newTestTask(t, cn, "alice", "In the space", false, "list", "dev/devplans")
	inMain := newTestTask(t, cn, "alice", "In the main space", false)
	for task, want := range map[*access.Task]string{inSpace: `"space":"dev"`, inMain: ""} {
		b, err := json.Marshal(tasks.APITask{Task: task, Cn: cn.Tasks})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(b), `"space"`); want == "" && got != 0 || want != "" && (got != 1 || !strings.Contains(string(b), want)) {
			t.Errorf("%s: %s", task.Title, b)
		}
	}
	// A key of that name kept from a file is no second one.
	inSpace.Extra = map[string]json.RawMessage{"space": json.RawMessage(`"main"`)}
	if b, _ := json.Marshal(tasks.APITask{Task: inSpace, Cn: cn.Tasks}); strings.Count(string(b), `"space"`) != 1 || !strings.Contains(string(b), `"space":"dev"`) {
		t.Errorf("with a space in the file: %s", b)
	}
}

// general is one per place: a space's made for its tasks leaves the main
// space its own, and the other way round. Each takes its own place's
// tasks, from a delete or a restore; a member of the space names the
// space's as dev/general, and who isn't in it never sees it.
func TestEachPlaceHasItsOwnGeneral(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	listsContentMakeGeneral(t, cn, taskmodel.SharedOwner) // the main space's, as most wikis have it
	if _, err := cn.CreateListOp(access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	inDev := newTestTask(t, cn, "alice", "In the space", false, "list", "dev/devplans")
	if _, err := cn.DeleteListOp(access.AsUser("alice"), "dev/devplans", "", false, "", ""); err != nil {
		t.Fatalf("dev's list, no list named, with a main space's general: %v", err)
	}
	dev := taskmodel.SpaceOwner("dev")
	if got := openByID(cn, "alice")[inDev.ID]; got == nil || got.List != tasksyntax.GeneralListName || got.Owner != dev {
		t.Errorf("dev's task: %+v", got)
	}
	mustList(t, cn, "bob", "board", false)
	inMain := newTestTask(t, cn, "bob", "In the main space", false, "list", "board")
	if _, err := cn.DeleteListOp(access.AsUser("bob"), "board", "", false, "", ""); err != nil {
		t.Errorf("bob's main-space list, no list named: %v", err)
	}
	if got := openByID(cn, "bob")[inMain.ID]; got == nil || got.List != tasksyntax.GeneralListName || !got.Owner.Shared() {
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
		snap := jsonobj.Obj{}
		if err := json.Unmarshal([]byte(c.snap), &snap); err != nil {
			t.Fatal(err)
		}
		general := cn.PlaceSnapshot(access.AsUser(c.user), task, snap, cn.TaskLists(access.AsUser(c.user)))
		if task.Owner != c.owner || task.List != tasksyntax.GeneralListName || general == strings.Contains(c.snap, `"general"`) {
			t.Errorf("%s %s: owner %q list %q general %v", c.user, c.snap, task.Owner, task.List, general)
		}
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
	if _, err := cn.DeleteListOp(access.AsUser("alice"), "dev/general", "devplans", false, "", ""); !listsContentRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("dev/general deleted by who owns no space: %v", err)
	}
	writeSpace(t, cn, "dev", "members = @dev:writes, alice:owns\n")
	if err := cn.PinListOp(access.AsUser("alice"), "dev/general", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.CreateListOp(access.AsUser("alice"), "devlater", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.DeleteListOp(access.AsUser("alice"), "dev/general", "dev/devlater", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := listsContentRefsOf(cn.PinnedLists(access.AsUser("alice"), cn.TaskLists(access.AsUser("alice")))); len(got) != 0 {
		t.Errorf("alice's pins: %v", got)
	}
	if cn.TaskFiles.ReadLists(taskmodel.SharedOwner).Find(tasksyntax.GeneralListName) == nil || cn.TaskFiles.ReadLists(dev).Find(tasksyntax.GeneralListName) != nil {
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
	if _, err := cn.CreateListOp(access.AsUser("alice"), "plans", false, false, "dev", ""); err != nil {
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
	if l, ok := cn.ListOnPage("plans", "spaces/dev/notes", lists); !ok || l.Owner != dev {
		t.Errorf("plans on a page of dev: %+v", l)
	}
	if l, ok := cn.ListOnPage("plans", "index", lists); ok {
		t.Errorf("plans on the home page is %q's", l.Owner)
	}
	if l, ok := cn.ListOnPage("dev/plans", "index", lists); !ok || l.Owner != dev {
		t.Errorf("dev/plans on the home page: %+v", l)
	}
	mustList(t, cn, "alice", "board", false)
	if l, ok := cn.ListOnPage("main/board", "spaces/dev/notes", cn.TaskLists(access.AsUser("alice"))); !ok || !l.Owner.Shared() {
		t.Errorf("main/board on a page of dev: %+v", l)
	}
	if l, ok := cn.ListOnPage("board", "spaces/dev/notes", cn.TaskLists(access.AsUser("alice"))); ok {
		t.Errorf("board on a page of dev is %q's", l.Owner)
	}
	if _, ok := tasksyntax.ResolveList("dev/plans", cn.TaskLists(access.AsUser("bob"))); ok {
		t.Error("bob, not in dev, has dev/plans")
	}
	// A snapshot names its list by its address.
	task := &access.Task{ID: "0123abcd-0000-0000-0000-000000000001", Title: "x"}
	snap := jsonobj.Obj{}
	snap.Set("list", "dev/plans")
	if general := cn.PlaceSnapshot(access.AsUser("alice"), task, snap, lists); general || task.Owner != dev || task.List != "plans" {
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
	mustList(t, cn, "alice", "todo", false)
	if ref, err := cn.CreateListOp(alice, "todo", false, false, "dev", ""); err != nil || ref != "dev/todo" {
		t.Fatalf("dev's todo beside the main space's: %q, %v", ref, err)
	}
	if _, err := cn.CreateListOp(alice, "Todo", false, false, "dev", ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("a second todo in dev: %v", err)
	}
	if err := cn.CheckNewList(alice, "todo", false, ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("a second todo in the main space: %v", err)
	}
	inMain := newTestTask(t, cn, "alice", "In the main space", false, "list", "todo")
	inDev := newTestTask(t, cn, "alice", "In dev", false, "list", "dev/todo")
	if inMain.Owner != "" || inDev.Owner != dev || inDev.List != "todo" {
		t.Fatalf("the tasks: %+v, %+v", inMain, inDev)
	}
	for _, ref := range []string{"todo", "dev/todo"} {
		if err := cn.PinListOp(alice, ref, "1"); err != nil {
			t.Fatal(err)
		}
	}
	pages := map[string]string{
		"notes":            "# Notes\n\n[[tasks: list=todo]] [[tasks: list=dev/todo]] [go](/tasks?list=todo)\n",
		"spaces/dev/notes": "# Dev\n\n[[tasks: list=todo]] [[tasks: list=main/todo]] [go](/tasks?list=todo) [dev](/tasks?list=dev/todo)\n",
	}
	texts := map[string]string{}
	for slug, text := range pages {
		texts[slug+".md"] = text
	}
	storeLand(t, cn, "alice", "Pages that name the lists", texts)
	cn.PagesMu.Lock()
	done, err := cn.RenameListOp(alice, "dev/todo", "doing", "")
	cn.PagesMu.Unlock()
	if err != nil || done.Ref != "dev/doing" || done.Tasks != 1 {
		t.Fatalf("dev's rename: %+v, %v", done, err)
	}
	for slug, want := range map[string]string{
		"notes":            pages["notes"],
		"spaces/dev/notes": "# Dev\n\n[[tasks: list=doing]] [[tasks: list=main/todo]] [go](/tasks?list=todo) [dev](/tasks?list=dev/doing)\n",
	} {
		if text, _ := x1PageText(cn, slug); text != want {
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
	cn.PagesMu.Lock()
	done, err = cn.RenameListOp(alice, "todo", "doing", "")
	cn.PagesMu.Unlock()
	if err != nil || done.Ref != "doing" {
		t.Fatalf("the main space's rename: %+v, %v", done, err)
	}
	for slug, want := range map[string]string{
		"notes":            "# Notes\n\n[[tasks: list=doing]] [[tasks: list=dev/todo]] [go](/tasks?list=doing)\n",
		"spaces/dev/notes": "# Dev\n\n[[tasks: list=doing]] [[tasks: list=main/doing]] [go](/tasks?list=doing) [dev](/tasks?list=dev/doing)\n",
	} {
		if text, _ := x1PageText(cn, slug); text != want {
			t.Errorf("%s after the main space's rename:\n%s", slug, text)
		}
	}
	// dev's goes, its task to dev's general; the main space's stays, and
	// so does its pin.
	if _, err := cn.DeleteListOp(alice, "dev/doing", "", false, "", ""); err != nil {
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
	mustList(t, cn, "alice", "plans", true)
	if _, err := cn.CreateListOp(alice, "plans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.ShareListOp(alice, "private/plans", "dev", "", ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("shared into dev beside its plans: %v", err)
	}
	_, asked := cn.ShareListOp(alice, "private/plans", "", "", "")
	if ref, err := cn.ShareListOp(alice, "private/plans", "", askDigest(t, asked), ""); err != nil || ref != "plans" {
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
	cn := importOpContent(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	mustList(t, cn, "alice", "board", false)
	text := "[go](/tasks?list=board) [[tasks: list=board]]"
	own := newTestTask(t, cn, "alice", "Own", false, "list", "board", "description", text)
	other := newTestTask(t, cn, "alice", "Other", false, "description", text)
	for _, who := range []access.Asker{alice, bob} {
		if err := cn.PinListOp(who, "board", "1"); err != nil {
			t.Fatal(err)
		}
		if _, err := cn.FollowListOp(who, "board", true); err != nil {
			t.Fatal(err)
		}
	}
	embed, link := "# P\n\n[[tasks: list=board]]\n", "# P\n\n[go](/tasks?list=board)\n"
	listsContentWriteWikiFiles(t, cn, "Pages", "plans.md", embed, "spaces/dev/plans.md", "# P\n\n[[tasks: list=main/board]]\n",
		"spaces/~/alice/mine.md", link, "spaces/~/bob/mine.md", link)
	before := listsContentChangesSay(cn, "bob")
	_, asked := cn.SetListPlaceOp(alice, "board", "dev", "", "")
	cn.PagesMu.Lock()
	ref, err := cn.SetListPlaceOp(alice, "board", "dev", askDigest(t, asked), "")
	cn.PagesMu.Unlock()
	if err != nil || ref != "dev/board" {
		t.Fatalf("the move: %q, %v", ref, err)
	}
	for slug, want := range map[string]string{
		"plans.md":               embed,
		"spaces/dev/plans.md":    "# P\n\n[[tasks: list=board]]\n",
		"spaces/~/alice/mine.md": "# P\n\n[go](/tasks?list=dev/board)\n",
		"spaces/~/bob/mine.md":   link,
	} {
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, slug)); got != want {
			t.Errorf("%s reads:\n%s", slug, got)
		}
	}
	want := "Re-point links and pins to a moved list\n\nspaces/~/alice/_tasks/lists.json\nspaces/~/alice/mine.md\n" +
		"Move list #board to the space dev\n\n_tasks/lists.json\nspaces/dev/_tasks/lists.json\n" +
		"spaces/dev/_tasks/lists/board/tasks.json\nspaces/dev/plans.md\n"
	if store.OpenStore != nil { // the moved task file by both its names: git names a rename by its new one alone
		want = strings.Replace(want, "_tasks/lists.json\nspaces/dev", "_tasks/lists.json\n_tasks/lists/board/tasks.json\nspaces/dev", 1)
	}
	if got := x1LogNames(t, cn, 2); got != want {
		t.Errorf("the commits:\n%s", got)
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
	if said := listsContentChangesSay(cn, "bob"); strings.Contains(said, "Re-point") || strings.Contains(said, "dev") {
		t.Errorf("bob's Changes, before:\n%s\nnow:\n%s", before, said)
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
	mustList(t, cn, "alice", "board", false)
	task := newTestTask(t, cn, "alice", "Own", false, "list", "board")
	note := newTestTask(t, cn, "alice", "Note", true, "description", "[go](/tasks?list=board)")
	listsContentWriteWikiFiles(t, cn, "Pages", "spaces/dev/plans.md", "# P\n\n[[tasks: list=main/board]]\n",
		"spaces/~/alice/mine.md", "# P\n\n[go](/tasks?list=board)\n")
	block := func([]string) error {
		x1InTheWay(t, cn, "spaces/dev/_tasks/lists/board/tasks.json")
		return nil
	}
	_, asked := cn.SetListPlaceOp(alice, "board", "dev", "", "")
	cn.PagesMu.Lock()
	_, err := cn.SetListPlaceOp(alice, "board", "dev", askDigest(t, asked), "", block)
	cn.PagesMu.Unlock()
	if err == nil {
		t.Fatal("the move went on")
	}
	if cn.TaskFiles.ReadLists(taskmodel.SharedOwner).Find("board") == nil || cn.TaskFiles.ReadLists(taskmodel.SpaceOwner("dev")).Find("board") != nil {
		t.Error("the list moved")
	}
	if got := openByID(cn, "alice")[task.ID]; got == nil || got.Owner != taskmodel.SharedOwner {
		t.Errorf("its task: %+v", got)
	}
	if got := openByID(cn, "alice")[note.ID]; got == nil || got.Description != "[go](/tasks?list=board)" {
		t.Errorf("alice's note: %+v", got)
	}
	if got := x1Pending(t, cn, "spaces/dev/plans.md", "spaces/~/alice"); got != "" {
		t.Errorf("left uncommitted:\n%s", got)
	}
	if got := x1Subjects(t, cn); strings.Contains(got, "Move list") || strings.Contains(got, "Re-point") {
		t.Errorf("committed:\n%s", got)
	}
	for rel, want := range map[string]string{"spaces/dev/plans.md": "main/board", "spaces/~/alice/mine.md": "list=board)"} {
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); !strings.Contains(got, want) {
			t.Errorf("%s re-pointed: %q", rel, got)
		}
	}
}

// Text left unsaved on a page a list's move re-points is committed first,
// saying the move: "Save pages before moving list #board" (the list's
// name alone, which every reader of the page sees it by there).
func TestAMoveKeepsTextNotYetCommittedFirst(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	mustList(t, cn, "alice", "board", false)
	listsContentWriteWikiFiles(t, cn, "Pages", "spaces/dev/plans.md", "# P\n\n[[tasks: list=main/board]]\n")
	draft := "# P\n\n[[tasks: list=main/board]]\n\nA draft line\n"
	if store.OpenStore == nil {
		if err := pagefiles.WriteText(filepath.Join(cn.Cfg.Data, "spaces/dev/plans.md"), draft, false); err != nil {
			t.Fatal(err)
		}
	} else { // no text stays out of a version there but a draft: Zonewiki's own
		x1LandDraft(t, cn, "spaces/dev/plans.md", "", draft)
	}
	_, asked := cn.SetListPlaceOp(alice, "board", "dev", "", "")
	cn.PagesMu.Lock()
	_, err := cn.SetListPlaceOp(alice, "board", "dev", askDigest(t, asked), "")
	cn.PagesMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if got := x1SubjectsOf(t, cn, "spaces/dev/plans.md"); len(got) < 2 || got[1] != "Save pages before moving list #board" {
		t.Errorf("the commits before the move: %q", got)
	}
	if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, "spaces/dev/plans.md")); got != strings.Replace(draft, "main/board", "board", 1) {
		t.Errorf("the page reads:\n%s", got)
	}
}

// A connection given only the main space renames the main space's board
// only where it sees: its page in the main space, not dev's page nor
// alice's own, which it wasn't given, though alice sees the list there.
func TestANarrowedConnectionRenamesAListOnlyWhereItSees(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	mustList(t, cn, "alice", "board", false)
	pages := []string{"plans.md", "# P\n\n[[tasks: list=board]]\n", "spaces/dev/plans.md", "# P\n\n[[tasks: list=main/board]]\n",
		"spaces/~/alice/mine.md", "# P\n\n[go](/tasks?list=board)\n"}
	listsContentWriteWikiFiles(t, cn, "Pages", pages...)
	narrowed := access.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main"})
	cn.PagesMu.Lock()
	_, err := cn.RenameListOp(narrowed, "board", "plank", "")
	cn.PagesMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(pages); i += 2 {
		want := pages[i+1]
		if i == 0 {
			want = "# P\n\n[[tasks: list=plank]]\n"
		}
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, pages[i])); got != want {
			t.Errorf("%s reads:\n%s", pages[i], got)
		}
	}
}
