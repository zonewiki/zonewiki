package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// importInboxLists: in newGeneralContent's wiki cn the main space's list
// shop, alice's private list gifts and garden's list beds.
func importInboxLists(t *testing.T, ph shared.PagesHeld, cn *Tasks) {
	t.Helper()
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "gifts", true)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "beds", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
}

// importInboxReader: garden's list beds made, and frank reads garden without
// writing there, so he sees a list he may put no task in; the refusal he gets.
func importInboxReader(t *testing.T, ph shared.PagesHeld, cn *Tasks) error {
	t.Helper()
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "beds", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	accesstest.WriteSpace(t, cn.Access, "garden", "members = alice, bob, frank:reads\n")
	want := cn.MayPutAt(access.AsUser("frank"), taskmodel.SpaceOwner("garden"))
	if want == nil {
		t.Fatal("frank may put a task in garden")
	}
	return want
}

// importInboxOne: what user's import of one task with fields (JSON members,
// "" none) into the view list did, and the task.
func importInboxOne(t *testing.T, cn *Tasks, ph shared.PagesHeld, user, list, fields string) (Imported, *access.Task) {
	t.Helper()
	if fields != "" {
		fields = ", " + fields
	}
	got, err := cn.ImportTasksOp(ph, access.AsUser(user), json.RawMessage(`[{"title": "Milk", "assignee": "alice"`+fields+`}]`), list, "", "", "")
	if err != nil || len(got.IDs) != 1 {
		t.Fatalf("%s's import of {%s} into %q: %+v, %v", user, fields, list, got, err)
	}
	return got, openByID(cn, user)[got.IDs[0]]
}

// importInboxCheck: the one task imported is in list of owner, and tagged
// and counted as sent to the Inbox where diverted says so; its assignee,
// lost everywhere but in a shared list, is said once: with the Inbox's
// tasks, or as unassigned.
func importInboxCheck(t *testing.T, what string, got Imported, task *access.Task, list string, owner access.Owner, diverted bool) {
	t.Helper()
	if task == nil || task.List != list || task.Owner != owner {
		t.Errorf("%s: %+v, want it in %q of %v", what, task, list, owner)
		return
	}
	want := 0
	if diverted {
		want = 1
	}
	if got.Inbox != want || slices.Contains(task.Tags, importedTag) != diverted {
		t.Errorf("%s: inbox %d, tags %v; want diverted %v", what, got.Inbox, task.Tags, diverted)
	}
	lost := 0
	if owner.Personal() && !diverted {
		lost = 1
	}
	if (task.Assignee == "") != owner.Personal() || got.Unassigned != lost {
		t.Errorf("%s: assignee %q, unassigned %d, want %d", what, task.Assignee, got.Unassigned, lost)
	}
}

// In a view of no list a task goes into the list it names, where the
// importer sees it and it is as private as the task, else into the
// importer's Inbox, tagged unless that is what it asked for. No list
// general is made, and no registry changes.
func TestAnImportWithoutItsListGoesToTheInbox(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	importInboxLists(t, ph, cn)
	main, garden := taskmodel.SharedOwner(), taskmodel.SpaceOwner("garden")
	registries := func() string {
		return plaintest.FileText(t, cn.TaskFiles.ListsPath(main)) + plaintest.FileText(t, cn.TaskFiles.ListsPath(garden))
	}
	before := registries()
	for _, fields := range []string{
		``, `"space": "garden"`, `"list": ""`, `"list": null`, `"list": 5`, `"list": "#"`,
		`"list": "mine"`, `"list": "all"`,
		`"list": "gone"`, `"list": "gone", "space": "garden"`, `"list": "garden/gone"`, `"list": "general"`, `"list": "general", "space": "garden"`,
		`"list": "nosuch/shop"`, `"list": "shop", "space": "nosuch"`, `"list": "shop", "space": "garden"`,
		`"list": "gifts"`, `"list": "private/gifts"`, `"list": "private/gifts", "private": false`,
		`"list": "shop", "space": "~/ann/home"`, `"list": "shop", "space": "~/alice/home"`, `"list": "shop", "space": 5`, `"list": "shop", "space": {}`,
		`"private": true, "list": "gone"`, `"private": true, "list": "garden/gone"`, `"private": true, "list": "main/shop"`,
		`"private": true, "list": "garden/beds"`, `"private": true, "list": 5`,
	} {
		got, task := importInboxOne(t, cn, ph, "alice", "", fields)
		importInboxCheck(t, "{"+fields+"}", got, task, "", taskmodel.UserOwner("alice"), true)
		if cn.CanSeeTask(access.Asker{Name: "alice", NoPrivate: true}, task) {
			t.Errorf("{%s}: her connection without her private place sees it", fields)
		}
	}
	for _, fields := range []string{
		`"list": "inbox"`, `"list": "none"`, `"list": "Inbox", "space": "garden"`,
		`"private": true`, `"private": true, "list": null`, `"private": true, "list": ""`, `"private": true, "list": "#"`, `"private": true, "list": "inbox"`,
	} {
		got, task := importInboxOne(t, cn, ph, "alice", "", fields)
		importInboxCheck(t, "{"+fields+"}", got, task, "", taskmodel.UserOwner("alice"), false)
	}
	for _, c := range []struct {
		fields, list string
		owner        access.Owner
	}{
		{`"list": "shop"`, "shop", main}, {`"list": " Shop "`, "shop", main}, {`"list": "shop", "private": null`, "shop", main},
		{`"list": "shop", "space": ""`, "shop", main}, {`"list": "shop", "space": null`, "shop", main}, {`"list": "shop", "space": "main"`, "shop", main},
		{`"list": "beds", "space": "garden"`, "beds", garden}, {`"list": "garden/beds"`, "beds", garden},
		{`"list": "gifts", "private": true`, "gifts", taskmodel.UserOwner("alice")},
	} {
		got, task := importInboxOne(t, cn, ph, "alice", "", c.fields)
		importInboxCheck(t, "{"+c.fields+"}", got, task, c.list, c.owner, false)
	}
	if after := registries(); after != before {
		t.Errorf("the registries: %s\nwere: %s", after, before)
	}
}

// Who isn't in a space is told the same of its lists, there or not, and of
// a space that isn't there: their task is in their own Inbox.
func TestAnImportTellsNothingOfAListNotSeen(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	importInboxLists(t, ph, cn)
	for _, fields := range []string{`"list": "garden/beds"`, `"list": "garden/gone"`, `"list": "nosuch/beds"`, `"list": "beds", "space": "garden"`, `"space": "garden"`} {
		got, task := importInboxOne(t, cn, ph, "frank", "", fields)
		importInboxCheck(t, "frank's {"+fields+"}", got, task, "", taskmodel.UserOwner("frank"), true)
		if got.Skipped+got.Elsewhere+got.Private != 0 {
			t.Errorf("{%s}: %+v", fields, got)
		}
	}
}

// On a list's view every task goes into that list; a private one, if the
// list is shared, into the Inbox, tagged whatever it names. On the Inbox's
// view and a private list's none is tagged.
func TestAnImportOnAListsViewTagsWhatItSendsToTheInbox(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	importInboxLists(t, ph, cn)
	mine := taskmodel.UserOwner("alice")
	for _, fields := range []string{`"private": true`, `"private": true, "list": "inbox"`, `"private": true, "list": "gifts"`} {
		got, task := importInboxOne(t, cn, ph, "alice", "shop", fields)
		importInboxCheck(t, "on shop, {"+fields+"}", got, task, "", mine, true)
		got, task = importInboxOne(t, cn, ph, "alice", "inbox", fields)
		importInboxCheck(t, "on the Inbox, {"+fields+"}", got, task, "", mine, false)
		got, task = importInboxOne(t, cn, ph, "alice", "private/gifts", fields)
		importInboxCheck(t, "on gifts, {"+fields+"}", got, task, "gifts", mine, false)
	}
	for _, fields := range []string{``, `"list": "gone"`} {
		got, task := importInboxOne(t, cn, ph, "alice", "shop", fields)
		importInboxCheck(t, "on shop, {"+fields+"}", got, task, "shop", taskmodel.SharedOwner(), false)
		got, task = importInboxOne(t, cn, ph, "alice", "inbox", fields)
		importInboxCheck(t, "on the Inbox, {"+fields+"}", got, task, "", mine, false)
	}
}

// The tag imported comes after the view's and the importer's own; a task
// that has it in another case keeps its spelling and gets no second.
func TestAnImportsTagIsPutOnOnce(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	importInboxLists(t, ph, cn)
	got, err := cn.ImportTasksOp(ph, access.AsUser("alice"), json.RawMessage(`[{"title": "Milk", "tags": ["Imported"]}, {"title": "Bread", "tags": ["food"]}]`), "", "", "week", "anna")
	if err != nil || len(got.IDs) != 2 || got.Inbox != 2 {
		t.Fatalf("import: %+v, %v", got, err)
	}
	open := openByID(cn, "alice")
	for i, want := range [][]string{{"Imported", "week", "anna"}, {"food", "week", "anna", "imported"}} {
		if task := open[got.IDs[i]]; task == nil || !slices.Equal(task.Tags, want) {
			t.Errorf("%+v, want the tags %v", task, want)
		}
	}
}

// An export of one's own Inbox comes back as it was: no tag, not counted.
func TestAnInboxsOwnExportComesBackUnchanged(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	importInboxLists(t, ph, cn)
	task, err := newGeneralTask(cn, access.AsUser("alice"), "Diary", "inbox")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(cn.APITaskFor(access.Asker{}, task))
	if err != nil {
		t.Fatal(err)
	}
	id := tasklogic.UUID4()
	got, err := cn.ImportTasksOp(ph, access.AsUser("alice"), json.RawMessage("["+strings.ReplaceAll(string(b), task.ID, id)+"]"), "", "", "", "")
	if err != nil || !slices.Equal(got.IDs, []string{id}) || got.Inbox != 0 || got.Unassigned != 0 {
		t.Fatalf("import: %+v, %v", got, err)
	}
	if back := openByID(cn, "alice")[id]; back == nil || back.List != "" || back.Owner != taskmodel.UserOwner("alice") || len(back.Tags) != 0 {
		t.Errorf("back: %+v", back)
	}
}

// importInboxRefused: user's import of the tasks into no list is refused,
// and nothing of it written; its error.
func importInboxRefused(t *testing.T, cn *Tasks, ph shared.PagesHeld, user access.Asker, tasks string) error {
	t.Helper()
	keys := []string{"garden", "~/alice/home"}
	sha := headSHA(t, cn, "main", keys...)
	got, err := cn.ImportTasksOp(ph, user, json.RawMessage(tasks), "", "", "", "")
	if err == nil || got.IDs != nil {
		t.Errorf("the import of %s: %+v, %v; want it refused", tasks, got, err)
	}
	if headSHA(t, cn, "main", keys...) != sha {
		t.Errorf("the refused import of %s committed", tasks)
	}
	return err
}

// A file whose private is neither true, false nor null, or whose private or
// space is written in another case, is refused whole: who may see the task
// can't be told.
func TestAnImportRefusesAFileThatHidesWhoSeesATask(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	importInboxLists(t, ph, cn)
	importInboxOne(t, cn, ph, "alice", "", `"private": true`) // her store is there
	for _, field := range []string{`"private": "yes"`, `"private": "true"`, `"private": 1`, `"private": []`, `"Private": true`, `"PRIVATE": false`, `"private": false, "Private": true`,
		`"Space": "garden"`, `"SPACE": "garden"`, `"space": "main", "Space": "garden"`, `"space": "garden", "Space": "garden"`} {
		err := importInboxRefused(t, cn, ph, access.AsUser("alice"), `[{"title": "Milk", "list": "shop"}, {"title": "Gift", "list": "shop", `+field+`}]`)
		if err != nil && err.Error() != msgTaskNotExport.With().String() {
			t.Errorf("{%s}: %v", field, err)
		}
	}
}

// What can't be read is never taken for gone: with the registry of a named
// list, the importer's own tasks or a whole space's folder unreadable the
// file is refused whole, its tasks of other lists too, and nothing goes to
// the Inbox.
func TestAnImportTakesNothingUnreadForGone(t *testing.T) {
	const file = `[{"title": "Milk", "list": "shop"}, {"title": "Weed", "list": "garden/beds"}, {"title": "Stray"}]`
	alice, garden := access.AsUser("alice"), taskmodel.SpaceOwner("garden")
	for what, spoil := range map[string]func(cn *Tasks){
		"garden's lists": func(cn *Tasks) { accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.ListsPath(garden), "not JSON") },
		"garden's tasks": func(cn *Tasks) { accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.OpenPath(garden), "not JSON") },
		"her own tasks": func(cn *Tasks) {
			accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.OpenPath(taskmodel.UserOwner("alice")), "not JSON")
		},
		"the main tasks'": func(cn *Tasks) {
			accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.OpenPath(taskmodel.SharedOwner()), "not JSON")
		},
	} {
		cn := newGeneralContent(t)
		ph := sharedtest.HoldPages(t, cn)
		importInboxLists(t, ph, cn)
		newTestTask(t, ph, cn, "alice", "Her own", true)
		spoil(cn)
		if err := importInboxRefused(t, cn, ph, alice, file); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// A space whose folder is away (a disk not mounted) shows no lists: its
// tasks are refused with the whole file, never put into the Inbox as those
// of a list that is gone.
func TestAnImportWaitsForASpaceWhoseFolderIsAway(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("a store in one file has no folder to be away")
	}
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	importInboxLists(t, ph, cn)
	newTestTask(t, ph, cn, "alice", "Her own", true) // her store is there
	folder := filepath.Dir(filepath.Dir(cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("garden"))))
	sha := headSHA(t, cn, "main", "~/alice/home")
	if err := os.Rename(folder, folder+"-away"); err != nil {
		t.Fatal(err)
	}
	got, err := cn.ImportTasksOp(ph, access.AsUser("alice"), json.RawMessage(`[{"title": "Milk", "list": "shop"}, {"title": "Weed", "list": "garden/beds"}]`), "", "", "", "")
	if err == nil || got.IDs != nil {
		t.Errorf("the import: %+v, %v; want it refused", got, err)
	}
	if headSHA(t, cn, "main", "~/alice/home") != sha {
		t.Error("the refused import committed")
	}
}

// One with no Inbox, or whose connection wasn't given the private place,
// has the whole file refused as soon as a task needs it, never a shared
// list instead.
func TestAnImportThatNeedsAnInboxIsRefusedWithoutOne(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	importInboxLists(t, ph, cn)
	newTestTask(t, ph, cn, "alice", "Her own", true) // her store is there
	narrowed := access.Asker{Name: "alice", NoPrivate: true}
	for _, who := range []access.Asker{{}, narrowed} {
		err := importInboxRefused(t, cn, ph, who, `[{"title": "Milk", "list": "shop"}, {"title": "Stray"}]`)
		if want := cn.inboxRefused(who); err != nil && (want == nil || err.Error() != want.Error()) {
			t.Errorf("%+v: %v, want %v", who, err, want)
		}
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%+v: no refusal: %v", who, err)
		}
	}
}

// A task that is here already, in a list or another user's Inbox, is
// skipped and neither moved, tagged nor counted; one whose id has files in
// the main space's folder is left out, so the Inbox takes none of them up.
func TestAnImportSkipsBeforeItCountsTheInbox(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	importInboxLists(t, ph, cn)
	listed := newTestTask(t, ph, cn, "alice", "Listed", false, "list", "shop")
	bobs := newTestTask(t, ph, cn, "bob", "His own", true)
	left := tasklogic.UUID4()
	accesstest.ByHand(t, cn.Access, layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(taskmodel.SharedOwner()), left), "x.png"), plaintest.TextPtr("x"))
	files := func() string {
		return plaintest.FileText(t, cn.TaskFiles.OpenPath(taskmodel.SharedOwner())) + plaintest.FileText(t, cn.TaskFiles.OpenPath(taskmodel.UserOwner("bob")))
	}
	before := files()
	got, err := cn.ImportTasksOp(ph, access.AsUser("alice"), json.RawMessage(fmt.Sprintf(`[{"id": %q, "title": "A"}, {"id": %q, "title": "B"}, {"id": %q, "title": "C"}]`,
		listed.ID, strings.ToUpper(bobs.ID), left)), "", "", "", "")
	if err != nil || len(got.IDs) != 0 || got.Skipped != 2 || got.Elsewhere != 1 || got.Inbox != 0 {
		t.Errorf("import: %+v, %v", got, err)
	}
	if files() != before {
		t.Error("a skipped task changed")
	}
}

// Each space's commit says how many tasks came into it, not how many the
// importer brought in all.
func TestAnImportsCommitCountsItsOwnSpacesTasks(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	importInboxLists(t, ph, cn)
	got, err := cn.ImportTasksOp(ph, access.AsUser("alice"), json.RawMessage(`[{"title": "Milk", "list": "shop"}, {"title": "Bread", "list": "shop"}, {"title": "Weed", "list": "garden/beds"},
		{"title": "Diary"}, {"title": "Letter"}, {"title": "Gift"}]`), "", "", "", "")
	if err != nil || len(got.IDs) != 6 {
		t.Fatalf("import: %+v, %v", got, err)
	}
	for key, want := range map[string]string{"main": "Import 2 tasks", "garden": "Import 1 tasks", "~/alice/home": "Import 3 tasks"} {
		if said := strings.TrimSpace(storetest.GitIn(t, cn.Store, key, "log", "-1", "--format=%s").Stdout); said != want {
			t.Errorf("%s: %q, want %q", key, said, want)
		}
	}
}
