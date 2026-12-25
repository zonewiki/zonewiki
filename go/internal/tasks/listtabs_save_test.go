package tasks

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// listTabsSaveShown: the shared tabs of the list ref as user's page shows
// them (ListTabsOf).
func listTabsSaveShown(cn *Tasks, user, ref string) []tasksyntax.TaskTab {
	return tasksyntax.ListTabsOf(cn.TaskLists(access.AsUser(user))[ref])
}

// A list's shared tabs are its entry's, one tab per line, written from the
// set the page showed (the one stored when the list was made, Open alone)
// in a commit by its owner; its settings stay. The same set
// again writes nothing and commits nothing; a save from a page before is
// refused and writes nothing.
func TestListTabsSaveWritesTheEntry(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	if err := cn.SetListSettingsOp(alice, "shop", map[string]string{"keep": "1", "new": "food"}); err != nil {
		t.Fatal(err)
	}
	def := listTabsSaveShown(cn, "alice", "shop")
	if want := tasksyntax.DefaultTabs(); !slices.Equal(def, want) {
		t.Fatalf("the default: %+v", def)
	}
	if err := cn.SetListTabs(alice, "shop", def, tabsStoreSet("Next")); err != nil {
		t.Fatal(err)
	}
	path := cn.TaskFiles.ListsPath(taskmodel.SharedOwner())
	text := accesstest.File(t, cn.Access, path)
	if !strings.Contains(text, "\"tabs\": [\n      {\"name\": \"Open\", \"open\": \"1\"},\n      {\"name\": \"Next\", \"filter\": \"by:+2 #work\", \"group\": \"day\", \"sort\": \"due\", \"limit\": \"8\"}\n    ]") ||
		!strings.Contains(text, `"keep": "1", "new": "food"`) {
		t.Errorf("the registry:\n%s", text)
	}
	if got := listTabsSaveShown(cn, "alice", "shop"); !slices.Equal(got, tabsStoreSet("Next")) {
		t.Errorf("shown after: %+v", got)
	}
	if err := cn.SetListTabs(alice, "shop", tabsStoreSet("Next"), tabsStoreSet("Next")); err != nil || accesstest.File(t, cn.Access, path) != text {
		t.Errorf("the same set again: %v", err)
	}
	if err := cn.SetListTabs(alice, "shop", def, tabsStoreSet("Other")); !listsContentRefusedWith(err, refusal.RefusedConflict) ||
		err.Error() != msgTabsChangedText() || accesstest.File(t, cn.Access, path) != text {
		t.Errorf("a save from a page before: %v", err)
	}
	if err := cn.SetListTabs(alice, "shop", tabsStoreSet("Next"), tabsStoreSet("Next")[1:]); !listsContentRefusedWith(err, refusal.RefusedInvalid) || accesstest.File(t, cn.Access, path) != text {
		t.Errorf("no Open: %v", err)
	}
}

// A save is a commit by who saved, of the list's name; the same set again
// is none.
func TestListTabsSaveCommits(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	if err := cn.SetListTabs(alice, "shop", listTabsSaveShown(cn, "alice", "shop"), tabsStoreSet("Next")); err != nil {
		t.Fatal(err)
	}
	head := accesstest.Head(t, cn.Access)
	if got := x1HeadCommit(t, cn); got != "alice\n"+commitwords.ListTabsChanged.Words("shop") {
		t.Errorf("the commit: %q", got)
	}
	if err := cn.SetListTabs(alice, "shop", tabsStoreSet("Next"), tabsStoreSet("Next")); err != nil || accesstest.Head(t, cn.Access) != head {
		t.Errorf("the same set again: %v, %s", err, storeGitMain(t, cn, "log", "-1", "--format=%s").Stdout)
	}
}

// Only who may manage a list changes its shared tabs: a member who may
// write its tasks but doesn't own it is refused (bob), a viewer too
// (vera), one who doesn't see it finds no list (bob, of the dev group's
// and of alice's private one), nor does anyone a list that isn't there;
// the registries stay as they were.
func TestListTabsSaveOnlyByItsManagers(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "journal", true)
	dev, err := cn.CreateListOp(ph, access.AsUser("alice"), "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{cn.TaskFiles.ListsPath(taskmodel.SharedOwner()), cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice")), cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev"))}
	var before []string
	for _, p := range paths {
		before = append(before, accesstest.File(t, cn.Access, p))
	}
	def := tasksyntax.DefaultTabs()
	for _, c := range []struct {
		who, ref string
		kind     refusal.Refusal
	}{
		{"bob", "shop", refusal.RefusedReadOnly},
		{"vera", "shop", refusal.RefusedReadOnly},
		{"bob", dev, refusal.RefusedNotFound},
		{"bob", "alice/journal", refusal.RefusedNotFound},
		{"dana", "alice/journal", refusal.RefusedNotFound},
		{"alice", "nope", refusal.RefusedNotFound},
	} {
		if err := cn.SetListTabs(access.AsUser(c.who), c.ref, def, tabsStoreSet("x")); !listsContentRefusedWith(err, c.kind) {
			t.Errorf("%s of %s: %v", c.who, c.ref, err)
		}
	}
	for i, p := range paths {
		if accesstest.File(t, cn.Access, p) != before[i] {
			t.Errorf("%s written:\n%s", p, accesstest.File(t, cn.Access, p))
		}
	}
	if err := cn.SetListTabs(access.AsUser("alice"), dev, listTabsSaveShown(cn, "alice", dev), tabsStoreSet("Dev")); err != nil {
		t.Errorf("alice, the dev list's owner: %v", err)
	}
}

// A registry that can't be read refuses the save and stays as it is,
// never read as no lists and written over; a member that is no set of
// tabs (a hand edit) reads as the default, and a save from it replaces it.
func TestListTabsSaveOfACorruptRegistry(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	path := cn.TaskFiles.ListsPath(taskmodel.SharedOwner())
	def := listTabsSaveShown(cn, "alice", "shop")
	text := accesstest.File(t, cn.Access, path)
	bad := strings.Replace(text, `"name": "shop"`, `"name": "shop", "tabs": "garbage"`, 1)
	if bad == text {
		t.Fatalf("no shop in:\n%s", text)
	}
	accesstest.ByHandAt(t, cn.Access, path, bad)
	if got := listTabsSaveShown(cn, "alice", "shop"); !slices.Equal(got, def) {
		t.Errorf("a hand-edited member: %+v", got)
	}
	if err := cn.SetListTabs(alice, "shop", def, tabsStoreSet("Fixed")); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, path); strings.Contains(got, "garbage") || !slices.Equal(listTabsSaveShown(cn, "alice", "shop"), tabsStoreSet("Fixed")) {
		t.Errorf("not replaced:\n%s", got)
	}
	accesstest.ByHandAt(t, cn.Access, path, `{"lists": [`)
	if err := cn.SetListTabs(alice, "shop", tabsStoreSet("Fixed"), tabsStoreSet("x")); err == nil || accesstest.File(t, cn.Access, path) != `{"lists": [` {
		t.Errorf("a corrupt registry: %v\n%s", err, accesstest.File(t, cn.Access, path))
	}
}
