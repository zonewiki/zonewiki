package content

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A rename changes the list's name on its tasks, in the pins, and where
// pages and tasks' text name it (on a personal page the main space's list
// is main/<name>); nothing else of that name. A name is refused only for a
// list of the same space.
func TestRenameList(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{
		"shopping":             "# Shopping\n\n[[tasks: list=shop view=open]]\n\nAlso [here](/tasks?list=shop&view=open), `[[tasks: list=shop]]`.\n",
		"other":                "# Other\n\n[[tasks: list=shopping tag=shop]]\n",
		"spaces/~/alice/gifts": "# Mine\n\n[[tasks: list=gifts]] and [[tasks: list=main/shop]] and [[tasks: list=shop]]\n",
		"spaces/~/bob/gifts":   "# Bob's\n\n[[tasks: list=gifts]]\n",
	})
	withUsers(t, cn, "alice", "bob")
	mustList(t, cn, "alice", "shop", false)
	mustList(t, cn, "alice", "gifts", true)
	mustList(t, cn, "bob", "gifts", true)
	mustList(t, cn, "alice", "fair", false)
	milk := newTestTask(t, cn, "alice", "Milk, see /tasks?list=shop", false, "list", "shop", "tags", "shop")
	cake := newTestTask(t, cn, "alice", "Cake", false, "list", "private/gifts")
	bobs := newTestTask(t, cn, "bob", "Bob's", false, "list", "private/gifts")
	for _, u := range []string{"alice", "bob"} {
		if err := cn.PinListOp(access.AsUser(u), "shop", "first"); err != nil {
			t.Fatal(err)
		}
	}
	if err := cn.PinListOp(access.AsUser("alice"), "private/gifts", "1"); err != nil {
		t.Fatal(err)
	}
	cn.PagesMu.Lock()
	defer cn.PagesMu.Unlock()
	if _, err := cn.RenameListOp(access.AsUser("alice"), "shop", "fair", ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("renamed onto a list of its space: %v", err)
	}
	if _, err := cn.RenameListOp(access.AsUser("bob"), "nope", "x", ""); !listsContentRefusedWith(err, refusal.RefusedNotFound) {
		t.Errorf("a list that isn't there: %v", err)
	}
	done, err := cn.RenameListOp(access.AsUser("alice"), "shop", "Market", "")
	if err != nil {
		t.Fatal(err)
	}
	if done.Ref != "market" || done.Tasks != 1 || !slices.Equal(done.Pages, []string{"shopping", "spaces/~/alice/gifts"}) {
		t.Errorf("renamed: %+v", done)
	}
	got := openByID(cn, "alice")[milk.ID]
	if got.List != "market" || !slices.Equal(got.Tags, []string{"shop"}) || got.Title != "Milk, see /tasks?list=market" {
		t.Errorf("its task: %+v", got)
	}
	text, _ := pagefiles.ReadText(cn.SafePath("shopping"))
	if want := "# Shopping\n\n[[tasks: list=market view=open]]\n\nAlso [here](/tasks?list=market&view=open), `[[tasks: list=shop]]`.\n"; text != want {
		t.Errorf("the page:\n%s", text)
	}
	if text, _ := pagefiles.ReadText(cn.SafePath("other")); !strings.Contains(text, "list=shopping tag=shop") {
		t.Errorf("another list's page: %s", text)
	}
	if text, _ := pagefiles.ReadText(cn.SafePath("spaces/~/alice/gifts")); !strings.Contains(text, "[[tasks: list=gifts]] and [[tasks: list=main/market]] and [[tasks: list=shop]]") {
		t.Errorf("her page: %s", text)
	}
	for _, u := range []string{"alice", "bob"} {
		if pins := listsContentRefsOf(cn.PinnedLists(access.AsUser(u), cn.TaskLists(access.AsUser(u)))); len(pins) == 0 || pins[0] != "market" {
			t.Errorf("%s's pins %v", u, pins)
		}
	}
	// Her private list: only hers, her pages, her pin.
	if _, err := cn.RenameListOp(access.AsUser("alice"), "private/gifts", "presents", ""); err != nil {
		t.Fatal(err)
	}
	if openByID(cn, "alice")[cake.ID].List != "presents" || openByID(cn, "bob")[bobs.ID].List != "gifts" {
		t.Error("the private rename's tasks")
	}
	if text, _ := pagefiles.ReadText(cn.SafePath("spaces/~/alice/gifts")); !strings.Contains(text, "list=presents") {
		t.Errorf("her page: %s", text)
	}
	if text, _ := pagefiles.ReadText(cn.SafePath("spaces/~/bob/gifts")); !strings.Contains(text, "list=gifts") {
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
	mustList(t, cn, "alice", "shop", false)
	milk := newTestTask(t, cn, "alice", "Milk", false, "list", "shop")
	pages := map[string]string{
		"shopping":           "# Shopping\n\n[[tasks: list=shop view=open]]\n",
		"spaces/~/bob/notes": "# Notes\n\nSee [the shop](/tasks?list=shop&view=open).\n",
		"other":              "# Other\n\n[[tasks: list=shopping]]\n",
	}
	var paths []string
	for slug, text := range pages {
		path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug)+".md")
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	if err := cn.GitCommit("alice", "Pages that name the list", paths...); err != nil {
		t.Fatal(err)
	}
	before, sha := listsContentOnDisk(t, cn), headSHA(t, cn)

	cn.PagesMu.Lock()
	defer cn.PagesMu.Unlock()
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
		"shopping":           "# Shopping\n\n[[tasks: list=market view=open]]\n",
		"spaces/~/bob/notes": "# Notes\n\nSee [the shop](/tasks?list=market&view=open).\n",
	}; !maps.Equal(texts, want) {
		t.Errorf("the pages: %v", texts)
	}
	if plan.Done.Ref != "market" || plan.Done.Tasks != 1 || !slices.Equal(plan.Done.Pages, []string{"shopping"}) {
		t.Errorf("what it will say: %+v", plan.Done)
	}
	// Nothing is written yet.
	if after := listsContentOnDisk(t, cn); !maps.Equal(after, before) || headSHA(t, cn) != sha {
		t.Error("planning wrote something")
	}
	if _, ok := cn.TaskLists(alice)["shop"]; !ok || openByID(cn, "alice")[milk.ID].List != "shop" {
		t.Error("the list was renamed by planning")
	}

	done, err := cn.ApplyListRename(alice, plan, " (test)")
	cn.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if done != plan.Done || done.Ref != "market" {
		t.Errorf("the rename says something else than its plan: %+v", done)
	}
	for slug, want := range texts {
		if got, _ := listsContentDataFile(t, cn, slug+".md"); got != want {
			t.Errorf("%s after the rename: %q", slug, got)
		}
	}
	if got, _ := listsContentDataFile(t, cn, "other.md"); got != pages["other"] {
		t.Errorf("other, which the rename doesn't write: %q", got)
	}
	if _, ok := cn.TaskLists(alice)["market"]; !ok || openByID(cn, "alice")[milk.ID].List != "market" {
		t.Error("the list or its task wasn't renamed")
	}
	if subject, files := listsContentHeadCommit(t, cn); subject != "Re-point links and pins to a renamed list" || !slices.Equal(files, []string{"spaces/~/bob/notes.md"}) {
		t.Errorf("Zonewiki's commit: %q %v", subject, files)
	}
	r := cn.RunGit("show", "--name-only", "--format=%s", "HEAD~1")
	if !strings.HasPrefix(r.Stdout, "Rename list #shop to #market (test)\n") || !strings.Contains(r.Stdout, "\nshopping.md") || strings.Contains(r.Stdout, "~bob") {
		t.Errorf("the rename's commit: %q", r.Stdout)
	}
	if cn.IsUncommitted(filepath.Join(cn.Cfg.Data, "shopping.md")) {
		t.Error("a page the rename wrote isn't committed")
	}
}

// A list's delete is worked out before anything is written: where its
// tasks go, which registries change (its owner's, and a user's who pinned
// it), the list gone from them. Applying the plan writes it in one commit.
func TestAListDeletesPlanWritesNothing(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	mustList(t, cn, "alice", "shop", false)
	mustList(t, cn, "alice", "market", false)
	milk := newTestTask(t, cn, "alice", "Milk", false, "list", "shop")
	if err := cn.PinListOp(access.AsUser("bob"), "shop", "1"); err != nil {
		t.Fatal(err)
	}
	alice := access.AsUser("alice")
	before, sha := listsContentOnDisk(t, cn), headSHA(t, cn)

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
	if plan.Moved != 1 || !slices.Equal(plan.Writes, []access.Owner{taskmodel.SharedOwner, taskmodel.UserOwner("bob")}) {
		t.Errorf("moves %d, writes the registries of %v", plan.Moved, plan.Writes)
	}
	if plan.Regs[taskmodel.SharedOwner].Find("shop") != nil || plan.Regs[taskmodel.SharedOwner].Find("market") == nil {
		t.Error("the plan's shared registry still has the list, or lost another")
	}
	moved := slices.IndexFunc(plan.Active, func(x *access.Task) bool { return x.ID == milk.ID })
	if moved < 0 || plan.Active[moved].List != "market" {
		t.Errorf("the task in the plan: %d", moved)
	}
	if after := listsContentOnDisk(t, cn); !maps.Equal(after, before) || headSHA(t, cn) != sha {
		t.Error("planning the delete wrote something")
	}

	n, err := cn.ApplyListDelete(alice, plan, " (test)")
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
	// bob's pin goes in Zonewiki's commit of his own registry, right after the delete's.
	if subjects := cn.RunGit("log", "-2", "--format=%s").Stdout; subjects != "Unpin a deleted list\nDelete list #shop (test)\n" {
		t.Errorf("the delete's commits: %q", subjects)
	}
}

// Deleting a list moves its tasks, never drops them; a private list's go
// to a shared list only when the delete says share, and with no list named
// to their user's Inbox; a shared list's then go to #general.
func TestDeleteList(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	withUsers(t, cn, "alice", "bob")
	for _, l := range []struct {
		name    string
		private bool
	}{{"shop", false}, {"market", false}, {"gifts", true}, {"wishes", true}} {
		mustList(t, cn, "alice", l.name, l.private)
	}
	milk := newTestTask(t, cn, "alice", "Milk", false, "list", "shop")
	cake := newTestTask(t, cn, "alice", "Cake", false, "list", "private/gifts")
	if err := cn.PinListOp(access.AsUser("bob"), "shop", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.DeleteListOp(access.AsUser("alice"), "shop", "private/gifts", false, "", ""); err == nil {
		t.Error("shared tasks moved into a private list")
	}
	if _, err := cn.DeleteListOp(access.AsUser("alice"), "shop", "shop", false, "", ""); err == nil {
		t.Error("moved into itself")
	}
	if _, err := cn.DeleteListOp(access.AsUser("bob"), "private/gifts", "", false, "", ""); !listsContentRefusedWith(err, refusal.RefusedNotFound) {
		t.Errorf("bob deleted alice's list: %v", err)
	}
	if n, err := cn.DeleteListOp(access.AsUser("alice"), "shop", "market", false, "", ""); err != nil || n != 1 {
		t.Fatalf("delete: %d, %v", n, err)
	}
	if _, ok := cn.TaskLists(access.AsUser("alice"))["shop"]; ok || openByID(cn, "bob")[milk.ID].List != "market" {
		t.Error("shop is still there, or its task didn't move")
	}
	if got := cn.PinnedLists(access.AsUser("bob"), cn.TaskLists(access.AsUser("bob"))); len(got) != 0 {
		t.Errorf("bob still pins it: %v", listsContentRefsOf(got))
	}
	// Her private list: to another of hers, no listsContentQuestion.
	if _, err := cn.DeleteListOp(access.AsUser("alice"), "private/gifts", "private/wishes", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "alice")[cake.ID]; got.List != "wishes" || got.Owner != "alice" {
		t.Errorf("cake %+v", got)
	}
	// To no list: her Inbox. Its tasks stay hers alone, share or not.
	if _, err := cn.DeleteListOp(access.AsUser("alice"), "private/wishes", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "alice")[cake.ID]; got == nil || got.List != "" || got.Owner != "alice" || openByID(cn, "bob")[cake.ID] != nil {
		t.Errorf("cake after the delete: %+v", got)
	}
	if !strings.Contains(fileText(t, cn.TaskFiles.OpenPath("alice")), "Cake") || strings.Contains(fileText(t, cn.TaskFiles.OpenPath("")), "Cake") {
		t.Error("cake left her file")
	}
	if _, ok := cn.TaskLists(access.AsUser("alice"))["private/wishes"]; ok {
		t.Error("wishes is still there")
	}
	// A private list's tasks into a shared one: asked first, as a move to
	// another space is, and made with the yes to the listsContentQuestion.
	mustList(t, cn, "alice", "plans", true)
	plan := newTestTask(t, cn, "alice", "Plan", false, "list", "private/plans")
	_, asked := cn.DeleteListOp(access.AsUser("alice"), "private/plans", "market", false, "", "")
	if asked == nil {
		t.Fatal("private tasks shared without asking")
	}
	if _, err := cn.DeleteListOp(access.AsUser("alice"), "private/plans", "market", false, askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "bob")[plan.ID]; got == nil || got.List != "market" || got.Owner != "" || got.History[len(got.History)-2].Event != "shared" || got.Assignee != "alice" {
		t.Errorf("plan after the delete: %+v", got)
	}
	// A shared list with no list named, by who made it (bob, who didn't,
	// manages none of the main space's lists in a wiki without an admin):
	// its tasks go to #general, made for them.
	if n, err := cn.DeleteListOp(access.AsUser("alice"), "market", "", false, "", ""); err != nil || n != 2 {
		t.Fatalf("delete market: %d, %v", n, err)
	}
	if l, ok := cn.TaskLists(access.AsUser("alice"))[tasksyntax.GeneralListName]; !ok || l.Private() {
		t.Errorf("#general: %+v", cn.TaskLists(access.AsUser("alice")))
	}
	for _, id := range []string{milk.ID, plan.ID} {
		if got := openByID(cn, "alice")[id]; got == nil || got.List != tasksyntax.GeneralListName || got.Owner != "" {
			t.Errorf("after market went: %+v", got)
		}
	}
	// #general itself, while it has tasks, needs a list named; another takes
	// them. It has no owners of its own: it is the main space's owners',
	// whose first list makes the admins so (admins:owns).
	if _, err := cn.DeleteListOp(access.AsUser("alice"), tasksyntax.GeneralListName, "team", false, "", ""); !listsContentRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("#general deleted by who owns no space: %v", err)
	}
	cn.Settings().Users["alice"].Role = people.RoleAdmin
	if _, err := cn.DeleteListOp(access.AsUser("alice"), tasksyntax.GeneralListName, "", false, "", ""); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("#general deleted into itself: %v", err)
	}
	mustList(t, cn, "alice", "team", false)
	if _, err := cn.DeleteListOp(access.AsUser("alice"), tasksyntax.GeneralListName, "team", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "bob")[milk.ID]; got.List != "team" {
		t.Errorf("milk %+v", got)
	}
	// An empty #general goes without a list named.
	listsContentMakeGeneral(t, cn, taskmodel.SharedOwner)
	if _, err := cn.DeleteListOp(access.AsUser("alice"), tasksyntax.GeneralListName, "", false, "", ""); err != nil {
		t.Errorf("an empty #general: %v", err)
	}
}

// Pins are the user's own (without users the wiki's): one who set none has
// none, whatever anyone else pinned.
func TestPins(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	withUsers(t, cn, "alice", "bob")
	mustList(t, cn, "alice", "shop", false)
	mustList(t, cn, "alice", "work", false)
	mustList(t, cn, "alice", "gifts", true)
	// One with no private folder has no pins: the shared registry holds
	// no one's, and nothing is written there.
	shared := fileText(t, cn.TaskFiles.ListsPath(""))
	if err := cn.PinListOp(access.Asker{}, "shop", "1"); err == nil || err.Error() != MsgTaskNoInbox.With().String() {
		t.Errorf("a nameless asker's pin: %v", err)
	}
	if err := cn.PinOrderOp(access.Asker{}, []string{"shop"}); err == nil || err.Error() != MsgTaskNoInbox.With().String() {
		t.Errorf("a nameless asker's pin order: %v", err)
	}
	if got := listsContentRefsOf(cn.PinnedLists(access.Asker{}, cn.TaskLists(access.Asker{}))); len(got) != 0 || fileText(t, cn.TaskFiles.ListsPath("")) != shared {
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
	cn := testContent(t, nil)
	pins := func(u string) []string {
		return listsContentRefsOf(cn.PinnedLists(access.AsUser(u), cn.TaskLists(access.AsUser(u))))
	}
	make := func(user, name string, private bool) {
		t.Helper()
		if _, err := cn.CreateListOp(access.AsUser(user), name, private, true, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	withUsers(t, cn, "alice", "bob")
	make("alice", "team", false)
	make("alice", "gifts", true)
	mustList(t, cn, "alice", "quiet", false)
	if got := pins("alice"); !slices.Equal(got, []string{"team", "private/gifts"}) {
		t.Errorf("alice: %v", got)
	}
	if got := pins("bob"); len(got) != 0 {
		t.Errorf("bob has pins he didn't set: %v", got)
	}
}

// The pinned lists in another order: those named first, the rest as they
// were; nothing is pinned or unpinned by it, and the same order writes nothing.
func TestPinOrder(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	withUsers(t, cn, "alice", "bob", "vera")
	for _, n := range []string{"a", "b", "c", "d"} {
		if _, err := cn.CreateListOp(access.AsUser("alice"), n, false, n != "d", "", ""); err != nil {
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

// A shared task is always in a list: a start that reads the task files
// puts the shared tasks without one, open and closed, in #general, made
// for them (pinned for no one: pins are each user's own), and files them in
// its folder (a wiki from before its first user, a file edited by hand). A
// user's own tasks without a list are their Inbox and stay.
func TestSharedTasksWithoutAListGoToGeneral(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	writeRegistry(t, cn, "", `{"lists": [{"name": "work"}], "pinned": ["work"]}`)
	listsContentWriteTasks(t, cn, "", listsContentOldTask("1", "Loose"), listsContentInList("work", listsContentOldTask("2", "Report"))[0])
	if err := taskfiles.Write(cn.TaskFiles.ClosedPath(""), []*access.Task{{ID: "3", Title: "Done", ClosedAt: "2026-02-01T10:00:00", CreatedAt: "2026-01-01T10:00:00"}}, false); err != nil {
		t.Fatal(err)
	}
	withUsers(t, cn, "alice", "bob")
	listsContentWriteTasks(t, cn, "alice", listsContentOldTask("a1", "Hers"))
	if err := cn.FileInGeneral(); err != nil {
		t.Fatal(err)
	}
	a := openByID(cn, "alice")
	if a["1"].List != tasksyntax.GeneralListName || a["1"].Owner != "" || a["2"].List != "work" || a["a1"].List != "" || a["a1"].Owner != "alice" {
		t.Errorf("the tasks: %+v %+v %+v", a["1"], a["2"], a["a1"])
	}
	general := ""
	for _, f := range listsContentTaskFilesOf(t, cn, []access.Owner{""}) {
		if filepath.Dir(f.Path) == filepath.Dir(cn.TaskFiles.PathIn("", tasksyntax.GeneralListName, "tasks.json")) {
			general += fileText(t, f.Path)
		}
	}
	if !strings.Contains(general, `"title": "Done"`) || !strings.Contains(general, `"title": "Loose"`) {
		t.Errorf("the tasks aren't filed in #general's folder:\n%s", general)
	}
	if text := fileText(t, cn.TaskFiles.OpenPath("")); strings.Contains(text, "Loose") {
		t.Errorf("the open task is still in no list's file:\n%s", text)
	}
	if l, ok := cn.TaskLists(access.AsUser("bob"))[tasksyntax.GeneralListName]; !ok || l.Private() || l.LeftOut() {
		t.Errorf("#general: %+v", l)
	}
	if got := cn.TaskFiles.ReadLists("").Pinned; !slices.Equal(got, []string{"work"}) {
		t.Errorf("the shared registry's pins %v", got)
	}
	listsContentStartAgain(t, cn)
	// A stray that turns up later (a file edited by hand) goes there too;
	// the list is there.
	listsContentWriteTasks(t, cn, "", listsContentOldTask("9", "Stray"))
	if err := cn.FileInGeneral(); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "bob")["9"]; got == nil || got.List != tasksyntax.GeneralListName {
		t.Errorf("the stray: %+v", got)
	}
	if got := cn.TaskFiles.ReadLists("").Pinned; !slices.Equal(got, []string{"work"}) {
		t.Errorf("#general was pinned again: %v", got)
	}
	listsContentStartAgain(t, cn)
}

// A shared task file that can't be read stops the start's #general before
// anything is written, and the start leaves no mark, so the next one reads
// the task files again.
func TestGeneralStopsAtAFileItCantRead(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	withUsers(t, cn, "alice")
	listsContentWriteTasks(t, cn, "", listsContentOldTask("1", "Loose"))
	broken := cn.TaskFiles.PathIn("", "work", "tasks.json")
	if err := os.MkdirAll(filepath.Dir(broken), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("[ half"), 0o666); err != nil {
		t.Fatal(err)
	}
	before := fileText(t, cn.TaskFiles.OpenPath(""))
	if err := cn.FileInGeneral(); err == nil || !strings.Contains(err.Error(), broken) {
		t.Errorf("the error: %v", err)
	}
	if fileText(t, cn.TaskFiles.OpenPath("")) != before || pagefiles.Exists(cn.TaskFiles.ListsPath("")) {
		t.Error("something was written")
	}
	cn.SetUpTasks()
	if pagefiles.Exists(cn.TasksCheckedPath()) {
		t.Error("the start left its mark")
	}
}

// A lists folder that can't be listed hides its lists' tasks from a
// start: the start says so and leaves no mark, so the next one reads the
// task files again, rather than taking them for filed.
func TestAStartLeavesNoMarkWhereAListsFolderCantBeListed(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root lists any folder")
	}
	cn := testContent(t, nil)
	withUsers(t, cn, "alice")
	mustList(t, cn, "alice", "work", false)
	newTestTask(t, cn, "alice", "Report", false, "list", "work")
	lists := filepath.Join(cn.TaskFiles.Dir(""), taskfiles.ListsDirName)
	if err := os.Chmod(lists, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(lists, 0o755) })
	cn.SetUpTasks()
	if pagefiles.Exists(cn.TasksCheckedPath()) {
		t.Error("the start left its mark")
	}
	if err := os.Chmod(lists, 0o755); err != nil {
		t.Fatal(err)
	}
	cn.SetUpTasks()
	if !pagefiles.Exists(cn.TasksCheckedPath()) {
		t.Error("no mark once the folder can be listed")
	}
}

// A lists folder that can't be listed, whether it can be entered or not:
// a write that reads all of its owner's tasks (a list's deletion, here) is
// refused as an listsContentUnreadable task file is, with the retry, and so are a new
// task in one of its lists and a task moved into one, which would rewrite
// that list's file without the tasks it holds; a task of another place's
// still goes on.
func TestAWriteStopsWhereAListsFolderCantBeListed(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root lists any folder")
	}
	for _, mode := range []os.FileMode{0o000, 0o111, 0o311} {
		cn := testContent(t, nil)
		withUsers(t, cn, "alice")
		mustList(t, cn, "alice", "work", false)
		newTestTask(t, cn, "alice", "Report", false, "list", "work")
		own := newTestTask(t, cn, "alice", "Own", true)
		lists := filepath.Join(cn.TaskFiles.Dir(""), taskfiles.ListsDirName)
		if err := os.Chmod(lists, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(lists, 0o755) })
		if err := cn.CheckListDelete(access.AsUser("alice"), "work", "", false); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a list's deletion: %v", mode, err)
		}
		data := jsonobj.Obj{}
		data.Set("title", "More")
		data.Set("list", "work")
		if _, err := cn.CreateTask(access.AsUser("alice"), data, commitwords.TaskCreated.Say()); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a new task in the list: %v", mode, err)
		}
		err := moveTask(cn, "alice", own.ID, "work", "")
		if listsContentQuestion(err) != "" {
			err = moveTask(cn, "alice", own.ID, "work", confirmOf(t, err, "work"))
		}
		if !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a task moved into the list: %v", mode, err)
		}
		newTestTask(t, cn, "alice", "Mine", true)
		if err := os.Chmod(lists, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := fileText(t, cn.TaskFiles.PathIn("", "work", "tasks.json")); !strings.Contains(got, "Report") || strings.Contains(got, "More") || strings.Contains(got, "Own") {
			t.Errorf("%o: the list's file: %s", mode, got)
		}
	}
}

// A wiki with users that never had a list or a registry: its shared tasks
// without a list go to #general at start all the same.
func TestGeneralInAWikiWithoutARegistry(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	withUsers(t, cn, "alice")
	if err := os.MkdirAll(cn.TaskFiles.Dir(""), 0o777); err != nil {
		t.Fatal(err)
	}
	listsContentWriteTasks(t, cn, "", listsContentOldTask("1", "Loose"))
	if err := cn.FileInGeneral(); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "alice")["1"]; got == nil || got.List != tasksyntax.GeneralListName || got.Owner != "" {
		t.Errorf("the task: %+v", got)
	}
	if text := fileText(t, cn.TaskFiles.ListsPath("")); strings.Contains(text, "version") || strings.Contains(text, "pinned") || !strings.Contains(text, `"name": "general"`) {
		t.Errorf("the registry:\n%s", text)
	}
	listsContentStartAgain(t, cn)
}

// The made spaces' list names, kept as read, take in a space that comes
// after they were read (here by hand) whatever spaces/ itself looks like
// then: a folder made within one tick of the file system's clock, or
// while the names were read, leaves spaces/ with the time it had, and here
// with its size too (one folder gone, one of a name as long come), and
// its lists' names would be shown to everyone for good.
func TestAMadeSpacesListNamesTakeInANewSpace(t *testing.T) {
	t.Parallel()
	cn, _ := configContent(t, entriesUser("owner", "")+entriesUser("outsider", ""))
	folder := filepath.Join(cn.Cfg.Data, place.SpacesDir)
	for _, dir := range []string{"lone", "temp"} {
		if err := os.MkdirAll(filepath.Join(folder, dir), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	writeSpace(t, cn, "frsh", "members = owner:owns\n")
	msg := "Rename #newplan to x"
	if got := cn.HideNames(access.AsUser("outsider"), msg, nil); got != msg { // the names read now
		t.Fatalf("a list no space has is hidden: %q", got)
	}
	st, err := os.Stat(folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(folder, "temp")); err != nil {
		t.Fatal(err)
	}
	reg := cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("frsh"))
	if err := os.MkdirAll(filepath.Dir(reg), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reg, []byte(`{"lists": [{"name": "newplan"}]}`+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(folder, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if now, err := os.Stat(folder); err != nil || now.Size() != st.Size() || !now.ModTime().Equal(st.ModTime()) {
		t.Skipf("spaces/ doesn't look as it did here: %v", err)
	}
	if got := cn.HideNames(access.AsUser("outsider"), msg, nil); got == msg {
		t.Errorf("the new space's list is named to an outsider: %q", got)
	}
	if got := cn.HideNames(access.AsUser("owner"), msg, nil); got != msg {
		t.Errorf("hidden from frsh's owner: %q", got)
	}
}

// The main space's lists are named in a commit message only to who sees
// its tasks, as a made space's are: to someone outside a narrowed main
// space a commit about one reads as Zonewiki's words, a list made after
// the names were first read too.
func TestTheMainSpacesListsAreNamedOnlyToWhoSeesThem(t *testing.T) {
	t.Parallel()
	cn, _ := configContent(t, entriesUser("owner", "")+entriesUser("outsider", ""))
	writeSpace(t, cn, place.MainSpaceFile, "members = owner:owns\n")
	owner, outsider := access.AsUser("owner"), access.AsUser("outsider")
	for i, name := range []string{"secretplan", "laterplan"} {
		if _, err := cn.CreateListOp(owner, name, false, false, "", ""); err != nil {
			t.Fatal(err)
		}
		msg := "Rename #" + name + " to x"
		if got := cn.HideNames(outsider, msg, nil); got == msg || strings.Contains(got, name) {
			t.Errorf("list %d: the main space's list is named to an outsider: %q", i, got)
		}
		if got := cn.HideNames(owner, msg, nil); got != msg {
			t.Errorf("list %d: hidden from the main space's owner: %q", i, got)
		}
	}
}

// The start's log counts the shared tasks it put in #general in words
// that fit the count.
func TestGeneralLogSaysOneTask(t *testing.T) {
	cn := testContent(t, nil)
	listsContentWriteTasks(t, cn, "", listsContentOldTask("1", "Loose"))
	out := stderrOf(t, func() {
		if err := cn.FileInGeneral(); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "lists: 1 shared task without a list is in #general") {
		t.Errorf("the log: %q", out)
	}
}
