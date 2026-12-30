package tasks

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A rename changes the list's name on its tasks, in the pins, and where
// pages and tasks' text name it (on a personal page the main space's list
// is main/<name>); nothing else of that name. A name is refused only for a
// list of the same space.
func TestRenameList(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, map[string]string{
		"main/shopping":                  "# Shopping\n\n[[tasks: list=shop view=open]]\n\nAlso [here](/tasks?list=shop&view=open), `[[tasks: list=shop]]`.\n",
		"main/other":                     "# Other\n\n[[tasks: list=shopping tag=shop]]\n",
		layouttest.Own("alice", "gifts"): "# Mine\n\n[[tasks: list=gifts]] and [[tasks: list=main/shop]] and [[tasks: list=shop]]\n",
		layouttest.Own("bob", "gifts"):   "# Bob's\n\n[[tasks: list=gifts]]\n",
	})
	accesstest.Users(t, cn.Access, "alice", "bob")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "gifts", true)
	mustList(t, ph, cn, "bob", "gifts", true)
	mustList(t, ph, cn, "alice", "fair", false)
	milk := newTestTask(t, ph, cn, "alice", "Milk, see /tasks?list=shop", false, "list", "shop", "tags", "shop")
	cake := newTestTask(t, ph, cn, "alice", "Cake", false, "list", "private/gifts")
	bobs := newTestTask(t, ph, cn, "bob", "Bob's", false, "list", "private/gifts")
	for _, u := range []string{"alice", "bob"} {
		if err := cn.PinListOp(access.AsUser(u), "shop", "first"); err != nil {
			t.Fatal(err)
		}
	}
	if err := cn.PinListOp(access.AsUser("alice"), "private/gifts", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.RenameListOp(ph, access.AsUser("alice"), "shop", "fair", ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("renamed onto a list of its space: %v", err)
	}
	if _, err := cn.RenameListOp(ph, access.AsUser("bob"), "nope", "x", ""); !listsContentRefusedWith(err, refusal.RefusedNotFound) {
		t.Errorf("a list that isn't there: %v", err)
	}
	done, err := cn.RenameListOp(ph, access.AsUser("alice"), "shop", "Market", "")
	if err != nil {
		t.Fatal(err)
	}
	if done.Ref != "market" || done.Tasks != 1 || !slices.Equal(done.Pages, []string{"main/shopping", layouttest.Own("alice", "gifts")}) {
		t.Errorf("renamed: %+v", done)
	}
	got := openByID(cn, "alice")[milk.ID]
	if got.List != "market" || !slices.Equal(got.Tags, []string{"shop"}) || got.Title != "Milk, see /tasks?list=market" {
		t.Errorf("its task: %+v", got)
	}
	text, _ := accesstest.PageText(cn.Access, "main/shopping")
	if want := "# Shopping\n\n[[tasks: list=market view=open]]\n\nAlso [here](/tasks?list=market&view=open), `[[tasks: list=shop]]`.\n"; text != want {
		t.Errorf("the page:\n%s", text)
	}
	if text, _ := accesstest.PageText(cn.Access, "main/other"); !strings.Contains(text, "list=shopping tag=shop") {
		t.Errorf("another list's page: %s", text)
	}
	if text, _ := accesstest.PageText(cn.Access, layouttest.Own("alice", "gifts")); !strings.Contains(text, "[[tasks: list=gifts]] and [[tasks: list=main/market]] and [[tasks: list=shop]]") {
		t.Errorf("her page: %s", text)
	}
	for _, u := range []string{"alice", "bob"} {
		if pins := listsContentRefsOf(cn.PinnedLists(access.AsUser(u), cn.TaskLists(access.AsUser(u)))); len(pins) == 0 || pins[0] != "market" {
			t.Errorf("%s's pins %v", u, pins)
		}
	}
	// Her private list: only hers, her pages, her pin.
	if _, err := cn.RenameListOp(ph, access.AsUser("alice"), "private/gifts", "presents", ""); err != nil {
		t.Fatal(err)
	}
	if openByID(cn, "alice")[cake.ID].List != "presents" || openByID(cn, "bob")[bobs.ID].List != "gifts" {
		t.Error("the private rename's tasks")
	}
	if text, _ := accesstest.PageText(cn.Access, layouttest.Own("alice", "gifts")); !strings.Contains(text, "list=presents") {
		t.Errorf("her page: %s", text)
	}
	if text, _ := accesstest.PageText(cn.Access, layouttest.Own("bob", "gifts")); !strings.Contains(text, "list=gifts") {
		t.Errorf("bob's page: %s", text)
	}
	if got := listsContentRefsOf(cn.PinnedLists(access.AsUser("alice"), cn.TaskLists(access.AsUser("alice")))); !slices.Equal(got, []string{"market", "private/presents"}) {
		t.Errorf("her pins %v", got)
	}
}

// A list's rename is asked, planned and done in three steps, and the first
// two write nothing: the plan says which task files it would write with
// their tasks renamed, which pages with what text (those of the places
// whose readers all see the list: another user's personal page that names
// the main space's list too), and what the rename will say it did. Only
// ApplyListRename writes, in one commit, and the other user's page in
// Zonewiki's right after.
func TestAListRenamesPlanWritesNothing(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	milk := newTestTask(t, ph, cn, "alice", "Milk", false, "list", "shop")
	pages := map[string]string{
		"main/shopping":                "# Shopping\n\n[[tasks: list=shop view=open]]\n",
		layouttest.Own("bob", "notes"): "# Notes\n\nSee [the shop](/tasks?list=shop&view=open).\n",
		"main/other":                   "# Other\n\n[[tasks: list=shopping]]\n",
	}
	var paths []string
	for slug, text := range pages {
		paths = append(paths, accesstest.WriteOnDisk(t, cn.Access, slug+".md", text))
	}
	if err := storeCommit(t, cn, "alice", "Pages that name the list", paths...); err != nil {
		t.Fatal(err)
	}
	untouched := x5Untouched(t, cn)

	l, name, err := cn.ListRenameAsked(alice, "shop", "Market")
	if err != nil {
		t.Fatal(err)
	}
	if l.Name != "shop" || name != "market" {
		t.Fatalf("asked: %+v, %q", l, name)
	}
	cn.TaskFiles.Lock()
	plan, err := cn.PlanListRename(alice, l, name)
	if err != nil {
		cn.TaskFiles.Unlock()
		t.Fatal(err)
	}
	if len(plan.Tasks) != 1 || len(plan.Tasks[0].Tasks) != 1 || plan.Tasks[0].Tasks[0].ID != milk.ID || plan.Tasks[0].Tasks[0].List != "market" {
		t.Errorf("the task files: %+v", plan.Tasks)
	}
	texts := map[string]string{}
	for _, p := range plan.Pages {
		texts[p.Slug] = p.Text
	}
	if want := map[string]string{
		"main/shopping":                "# Shopping\n\n[[tasks: list=market view=open]]\n",
		layouttest.Own("bob", "notes"): "# Notes\n\nSee [the shop](/tasks?list=market&view=open).\n",
	}; !maps.Equal(texts, want) {
		t.Errorf("the pages: %v", texts)
	}
	if plan.Done.Ref != "market" || plan.Done.Tasks != 1 || !slices.Equal(plan.Done.Pages, []string{"main/shopping"}) {
		t.Errorf("what it will say: %+v", plan.Done)
	}
	// Nothing is written yet.
	if !untouched() {
		t.Error("planning wrote something")
	}
	if _, ok := cn.TaskLists(alice)["shop"]; !ok || openByID(cn, "alice")[milk.ID].List != "shop" {
		t.Error("the list was renamed by planning")
	}

	done, err := cn.ApplyListRename(ph, alice, plan, " (test)")
	cn.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if done != plan.Done || done.Ref != "market" {
		t.Errorf("the rename says something else than its plan: %+v", done)
	}
	for slug, want := range texts {
		if got, _ := accesstest.Read(cn.Access, slug+".md"); got != want {
			t.Errorf("%s after the rename: %q", slug, got)
		}
	}
	if got, _ := accesstest.Read(cn.Access, "main/other.md"); got != pages["main/other"] {
		t.Errorf("other, which the rename doesn't write: %q", got)
	}
	if _, ok := cn.TaskLists(alice)["market"]; !ok || openByID(cn, "alice")[milk.ID].List != "market" {
		t.Error("the list or its task wasn't renamed")
	}
	// Zonewiki's commit of bob's page lands in his own store; the rename's in main's.
	if subject, files := x5CommitIn(t, cn, "~/bob/home", 0); subject != "Re-point links and pins to a renamed list" || !slices.Equal(files, []string{layouttest.Own("bob", "notes.md")}) {
		t.Errorf("Zonewiki's commit: %q %v", subject, files)
	}
	if subject, files := x5CommitIn(t, cn, "main", 0); subject != "Rename list #shop to #market (test)" || !slices.Contains(files, "main/shopping.md") || slices.ContainsFunc(files, func(f string) bool { return strings.Contains(f, "bob") }) {
		t.Errorf("the rename's commit: %q %v", subject, files)
	}
	if plaintest.Must(cn.IsUncommitted(filepath.Join(cn.Cfg.Data, "main", "shopping.md"))) {
		t.Error("a page the rename wrote isn't committed")
	}
}

// A list's delete is worked out before anything is written: where its
// tasks go, which registries change (its owner's, and a user's who pinned
// it), the list gone from them. Applying the plan writes it in one commit.
func TestAListDeletesPlanWritesNothing(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "market", false)
	milk := newTestTask(t, ph, cn, "alice", "Milk", false, "list", "shop")
	if err := cn.PinListOp(access.AsUser("bob"), "shop", "1"); err != nil {
		t.Fatal(err)
	}
	alice := access.AsUser("alice")
	untouched := x5Untouched(t, cn)

	cn.TaskFiles.Lock()
	if _, _, err := cn.ListDeleteAsked(alice, "shop", "shop"); err == nil {
		t.Error("asked to move its tasks into itself")
	}
	l, target, err := cn.ListDeleteAsked(alice, "shop", "market")
	if err != nil || l.Name != "shop" || target == nil || target.Name != "market" {
		cn.TaskFiles.Unlock()
		t.Fatalf("asked: %+v, %+v, %v", l, target, err)
	}
	plan, err := cn.PlanListDelete(alice, l, target, false, "")
	if err != nil {
		cn.TaskFiles.Unlock()
		t.Fatal(err)
	}
	if plan.Moved != 1 || !slices.Equal(plan.Writes, []access.Owner{taskmodel.SharedOwner(), taskmodel.UserOwner("bob")}) {
		t.Errorf("moves %d, writes the registries of %v", plan.Moved, plan.Writes)
	}
	if plan.Regs[taskmodel.SharedOwner()].Find("shop") != nil || plan.Regs[taskmodel.SharedOwner()].Find("market") == nil {
		t.Error("the plan's shared registry still has the list, or lost another")
	}
	moved := slices.IndexFunc(plan.Active, func(x *access.Task) bool { return x.ID == milk.ID })
	if moved < 0 || plan.Active[moved].List != "market" {
		t.Errorf("the task in the plan: %d", moved)
	}
	if !untouched() {
		t.Error("planning the delete wrote something")
	}

	n, err := cn.ApplyListDelete(ph, alice, plan, " (test)")
	cn.TaskFiles.Unlock()
	if err != nil || n != 1 {
		t.Fatalf("apply: %d, %v", n, err)
	}
	if _, ok := cn.TaskLists(alice)["shop"]; ok || openByID(cn, "bob")[milk.ID].List != "market" {
		t.Error("shop is still there, or its task didn't move")
	}
	if got := cn.PinnedLists(access.AsUser("bob"), cn.TaskLists(access.AsUser("bob"))); len(got) != 0 {
		t.Errorf("bob still pins it: %v", listsContentRefsOf(got))
	}
	// bob's pin goes in Zonewiki's commit of his own registry, in his own
	// store; the delete's is main's last.
	pin, _ := x5CommitIn(t, cn, "~/bob/home", 0)
	deleted, _ := x5CommitIn(t, cn, "main", 0)
	if subjects := pin + "\n" + deleted + "\n"; subjects != "Unpin a deleted list\nDelete list #shop (test)\n" {
		t.Errorf("the delete's commits: %q", subjects)
	}
}

// Deleting a list moves its tasks, never drops them; a private list's go
// to a shared list only when the delete says share, and with no list named
// to their user's Inbox; a shared list's then go to #general.
func TestDeleteList(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob")
	storetest.GitOn(t, cn.Store) // a move between spaces kept apart needs their history
	ph := sharedtest.HoldPages(t, cn)
	for _, l := range []struct {
		name    string
		private bool
	}{{"shop", false}, {"market", false}, {"gifts", true}, {"wishes", true}} {
		mustList(t, ph, cn, "alice", l.name, l.private)
	}
	milk := newTestTask(t, ph, cn, "alice", "Milk", false, "list", "shop")
	cake := newTestTask(t, ph, cn, "alice", "Cake", false, "list", "private/gifts")
	if err := cn.PinListOp(access.AsUser("bob"), "shop", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "shop", "private/gifts", false, "", ""); err == nil {
		t.Error("shared tasks moved into a private list")
	}
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "shop", "shop", false, "", ""); err == nil {
		t.Error("moved into itself")
	}
	if _, err := cn.DeleteListOp(ph, access.AsUser("bob"), "private/gifts", "", false, "", ""); !listsContentRefusedWith(err, refusal.RefusedNotFound) {
		t.Errorf("bob deleted alice's list: %v", err)
	}
	if n, err := cn.DeleteListOp(ph, access.AsUser("alice"), "shop", "market", false, "", ""); err != nil || n != 1 {
		t.Fatalf("delete: %d, %v", n, err)
	}
	if _, ok := cn.TaskLists(access.AsUser("alice"))["shop"]; ok || openByID(cn, "bob")[milk.ID].List != "market" {
		t.Error("shop is still there, or its task didn't move")
	}
	if got := cn.PinnedLists(access.AsUser("bob"), cn.TaskLists(access.AsUser("bob"))); len(got) != 0 {
		t.Errorf("bob still pins it: %v", listsContentRefsOf(got))
	}
	// Her private list: to another of hers, no listsContentQuestion.
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "private/gifts", "private/wishes", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "alice")[cake.ID]; got.List != "wishes" || got.Owner != taskmodel.UserOwner("alice") {
		t.Errorf("cake %+v", got)
	}
	// To no list: her Inbox. Its tasks stay hers alone, share or not.
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "private/wishes", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "alice")[cake.ID]; got == nil || got.List != "" || got.Owner != taskmodel.UserOwner("alice") || openByID(cn, "bob")[cake.ID] != nil {
		t.Errorf("cake after the delete: %+v", got)
	}
	if !strings.Contains(accesstest.File(t, cn.Access, cn.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))), "Cake") || strings.Contains(accesstest.File(t, cn.Access, cn.TaskFiles.OpenPath(taskmodel.SharedOwner())), "Cake") {
		t.Error("cake left her file")
	}
	if _, ok := cn.TaskLists(access.AsUser("alice"))["private/wishes"]; ok {
		t.Error("wishes is still there")
	}
	// A private list's tasks into a shared one: asked first, as a move to
	// another space is, and made with the yes to the listsContentQuestion.
	mustList(t, ph, cn, "alice", "plans", true)
	plan := newTestTask(t, ph, cn, "alice", "Plan", false, "list", "private/plans")
	_, asked := cn.DeleteListOp(ph, access.AsUser("alice"), "private/plans", "market", false, "", "")
	if asked == nil {
		t.Fatal("private tasks shared without asking")
	}
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "private/plans", "market", false, sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "bob")[plan.ID]; got == nil || got.List != "market" || got.Owner != taskmodel.SharedOwner() || got.History[len(got.History)-3].Event != "shared" || got.Assignee != "alice" {
		t.Errorf("plan after the delete: %+v", got)
	}
	// A shared list with no list named, by who made it (bob, who didn't,
	// manages none of the main space's lists in a wiki without an admin):
	// its tasks go to #general, made for them.
	if n, err := cn.DeleteListOp(ph, access.AsUser("alice"), "market", "", false, "", ""); err != nil || n != 2 {
		t.Fatalf("delete market: %d, %v", n, err)
	}
	if l, ok := cn.TaskLists(access.AsUser("alice"))[tasksyntax.GeneralListName]; !ok || l.Private() {
		t.Errorf("#general: %+v", cn.TaskLists(access.AsUser("alice")))
	}
	for _, id := range []string{milk.ID, plan.ID} {
		if got := openByID(cn, "alice")[id]; got == nil || got.List != tasksyntax.GeneralListName || got.Owner != taskmodel.SharedOwner() {
			t.Errorf("after market went: %+v", got)
		}
	}
	// #general itself, while it has tasks, needs a list named; another takes
	// them. It has no owners of its own: it is the main space's owners',
	// whose first list makes the admins so (admins:owns).
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), tasksyntax.GeneralListName, "team", false, "", ""); !listsContentRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("#general deleted by who owns no space: %v", err)
	}
	cn.Settings().Users["alice"].Role = people.RoleAdmin
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), tasksyntax.GeneralListName, "", false, "", ""); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("#general deleted into itself: %v", err)
	}
	mustList(t, ph, cn, "alice", "team", false)
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), tasksyntax.GeneralListName, "team", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "bob")[milk.ID]; got.List != "team" {
		t.Errorf("milk %+v", got)
	}
	// An empty #general goes without a list named.
	listsContentMakeGeneral(t, cn, taskmodel.SharedOwner())
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), tasksyntax.GeneralListName, "", false, "", ""); err != nil {
		t.Errorf("an empty #general: %v", err)
	}
}

// Pins are the user's own (without users the wiki's): one who set none has
// none, whatever anyone else pinned.
func TestPins(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob")
	storetest.GitOn(t, cn.Store, "~/alice/home")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "work", false)
	mustList(t, ph, cn, "alice", "gifts", true)
	// One with no private folder has no pins: the shared registry holds
	// no one's, and nothing is written there.
	shared := accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.SharedOwner()))
	if err := cn.PinListOp(access.Asker{}, "shop", "1"); err == nil || err.Error() != MsgTaskNoInbox.With().String() {
		t.Errorf("a nameless asker's pin: %v", err)
	}
	if err := cn.PinOrderOp(access.Asker{}, []string{"shop"}); err == nil || err.Error() != MsgTaskNoInbox.With().String() {
		t.Errorf("a nameless asker's pin order: %v", err)
	}
	if got := listsContentRefsOf(cn.PinnedLists(access.Asker{}, cn.TaskLists(access.Asker{}))); len(got) != 0 || accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.SharedOwner())) != shared {
		t.Errorf("a nameless asker's pins: %v", got)
	}
	// A connection not given alice's private place: her pins and My tasks
	// are refused alike, as the rest of the task API refuses it the place.
	narrow := access.Asker{Name: "alice", NoPrivate: true}
	for what, err := range map[string]error{
		"pin":       cn.PinListOp(narrow, "shop", "1"),
		"pin order": cn.PinOrderOp(narrow, []string{"shop"}),
		"My tasks'": cn.SetMineParams(narrow, cn.MineParams(narrow).Src.Raw, nil),
	} {
		if !listsContentRefusedWith(err, refusal.RefusedInvalid) || err.Error() != access.MsgNoPrivate.With().String() {
			t.Errorf("a narrowed connection's %s: %v", what, err)
		}
	}
	pins := func(u string) []string {
		return listsContentRefsOf(cn.PinnedLists(access.AsUser(u), cn.TaskLists(access.AsUser(u))))
	}
	if got := pins("bob"); len(got) != 0 {
		t.Errorf("bob has pins he didn't set: %v", got)
	}
	if err := cn.PinListOp(access.AsUser("alice"), "private/gifts", "1"); err != nil {
		t.Fatal(err)
	}
	if err := cn.PinListOp(access.AsUser("alice"), "shop", "1"); err != nil {
		t.Fatal(err)
	}
	if err := cn.PinListOp(access.AsUser("alice"), "work", "first"); err != nil {
		t.Fatal(err)
	}
	if got := pins("alice"); !slices.Equal(got, []string{"work", "private/gifts", "shop"}) {
		t.Errorf("alice's pins %v", got)
	}
	head := headSHA(t, cn, "~/alice/home")
	if err := cn.PinListOp(access.AsUser("alice"), "work", "1"); err != nil || headSHA(t, cn, "~/alice/home") != head {
		t.Errorf("a list pinned already, pinned again: %v, wrote %v", err, headSHA(t, cn, "~/alice/home") != head)
	}
	if err := cn.PinListOp(access.AsUser("alice"), "shop", "0"); err != nil {
		t.Fatal(err)
	}
	if got := pins("alice"); !slices.Equal(got, []string{"work", "private/gifts"}) || len(pins("bob")) != 0 {
		t.Errorf("after her unpin: alice %v, bob %v", got, pins("bob"))
	}
	for _, r := range []string{"private/gifts", "work"} {
		if err := cn.PinListOp(access.AsUser("alice"), r, "0"); err != nil {
			t.Fatal(err)
		}
	}
	if got := pins("alice"); len(got) != 0 {
		t.Errorf("she unpinned everything, and has %v", got)
	}
	// That is a choice, her own: not bob's, nor one a connection without her private place is told of, nor is
	// what the shared registry has from before anyone's.
	accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.SharedOwner()), `{"lists": [{"name": "shop"}, {"name": "work"}], "pinned": ["shop"]}`)
	for _, c := range []struct {
		who  access.Asker
		want bool
	}{{access.AsUser("alice"), true}, {access.AsUser("bob"), false}, {narrow, false}, {access.Asker{}, false}} {
		if got := cn.PinsChosen(c.who); got != c.want {
			t.Errorf("%+v has chosen: %v, want %v", c.who, got, c.want)
		}
	}
	if err := cn.PinListOp(access.AsUser("bob"), "private/gifts", "1"); !listsContentRefusedWith(err, refusal.RefusedNotFound) {
		t.Errorf("bob pinned alice's list: %v", err)
	}
	if err := cn.PinListOp(access.AsUser("alice"), "work", "maybe"); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("pin=maybe: %v", err)
	}
}

// A new list is pinned for who made it, last (CreateListOp's pin): in their
// own registry; nobody else's.
func TestANewListIsPinnedForWhoMadeIt(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	pins := func(u string) []string {
		return listsContentRefsOf(cn.PinnedLists(access.AsUser(u), cn.TaskLists(access.AsUser(u))))
	}
	ph := sharedtest.HoldPages(t, cn)
	make := func(user, name string, private bool, shown ...[]string) {
		t.Helper()
		if _, err := cn.CreateListOp(ph, access.AsUser(user), name, private, true, "", "", shown...); err != nil {
			t.Fatal(err)
		}
	}
	accesstest.Users(t, cn.Access, "alice", "bob")
	make("alice", "team", false, nil)
	make("alice", "gifts", true)
	mustList(t, ph, cn, "alice", "quiet", false)
	if got := pins("alice"); !slices.Equal(got, []string{"team", "private/gifts"}) {
		t.Errorf("alice: %v", got)
	}
	if got := pins("bob"); len(got) != 0 {
		t.Errorf("bob has pins he didn't set: %v", got)
	}
	// While bob has no pin, a list made where his sidebar isn't known (an assistant) isn't pinned, as the
	// others would lose their lines; made in the web it is, with those that have one.
	make("bob", "seeds", false)
	make("bob", "own", true)
	if got := pins("bob"); len(got) != 0 {
		t.Errorf("bob's lists made elsewhere: %v", got)
	}
	make("bob", "shed", true, []string{"team", "private/own", "nope", "private/gifts"})
	make("bob", "fern", false)
	if got := pins("bob"); !slices.Equal(got, []string{"team", "private/own", "private/shed", "fern"}) {
		t.Errorf("bob's, with those that have a line: %v", got)
	}
}

// The pinned lists in another order: those named first, the rest as they
// were; nothing is pinned or unpinned by it, and the same order writes nothing.
func TestPinOrder(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob", "vera")
	ph := sharedtest.HoldPages(t, cn)
	for _, n := range []string{"a", "b", "c", "d"} {
		if _, err := cn.CreateListOp(ph, access.AsUser("alice"), n, false, n != "d", "", "", nil); err != nil {
			t.Fatal(err)
		}
	}
	pins := func(u string) []string {
		return listsContentRefsOf(cn.PinnedLists(access.AsUser(u), cn.TaskLists(access.AsUser(u))))
	}
	if err := cn.PinOrderOp(access.AsUser("alice"), []string{"c", "d", "nope", "a", "c"}); err != nil {
		t.Fatal(err)
	}
	if got := pins("alice"); !slices.Equal(got, []string{"c", "a", "b"}) || len(pins("bob")) != 0 {
		t.Errorf("alice %v, bob %v", got, pins("bob"))
	}
	if err := cn.PinOrderOp(access.AsUser("alice"), []string{"c", "a"}); err != nil {
		t.Errorf("the same order: %v", err)
	}
}
