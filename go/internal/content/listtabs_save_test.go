package content

import (
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// listTabsSaveShown: the shared tabs of the list ref as user's page shows
// them (ListTabsOf).
func listTabsSaveShown(cn *Content, user, ref string) []tasksyntax.TaskTab {
	return tasksyntax.ListTabsOf(cn.TaskLists(access.AsUser(user))[ref])
}

// A list's shared tabs are its entry's, one tab per line, written from the
// set the page showed (the default, of the list's labels and limit, until
// one is saved) in a commit by its owner; its settings stay. The same set
// again writes nothing and commits nothing; a save from a page before is
// refused and writes nothing.
func TestListTabsSaveWritesTheEntry(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	alice := access.AsUser("alice")
	mustList(t, cn, "alice", "shop", false)
	if err := cn.SetListSettingsOp(alice, "shop", map[string]string{"labels": "Basket", "limit": "4"}); err != nil {
		t.Fatal(err)
	}
	def := listTabsSaveShown(cn, "alice", "shop")
	if want := []tasksyntax.TaskTab{{Name: "Basket", Open: true}, {Name: "Today", Filter: "by:today", Limit: "4"}}; !slices.Equal(def, want) {
		t.Fatalf("the default: %+v", def)
	}
	if err := cn.SetListTabs(alice, "shop", def, tabsStoreSet("Next")); err != nil {
		t.Fatal(err)
	}
	path := cn.TaskFiles.ListsPath(taskmodel.SharedOwner)
	text := fileText(t, path)
	if !strings.Contains(text, "\"tabs\": [\n      {\"name\": \"Open\", \"open\": \"1\"},\n      {\"name\": \"Next\", \"filter\": \"by:+2 #work\", \"group\": \"day\", \"sort\": \"due\", \"limit\": \"8\"}\n    ]") ||
		!strings.Contains(text, `"limit": "4", "labels": "Basket"`) {
		t.Errorf("the registry:\n%s", text)
	}
	if got := listTabsSaveShown(cn, "alice", "shop"); !slices.Equal(got, tabsStoreSet("Next")) {
		t.Errorf("shown after: %+v", got)
	}
	if err := cn.SetListTabs(alice, "shop", tabsStoreSet("Next"), tabsStoreSet("Next")); err != nil || fileText(t, path) != text {
		t.Errorf("the same set again: %v", err)
	}
	if err := cn.SetListTabs(alice, "shop", def, tabsStoreSet("Other")); !listsContentRefusedWith(err, refusal.RefusedConflict) ||
		err.Error() != msgTabsChangedText() || fileText(t, path) != text {
		t.Errorf("a save from a page before: %v", err)
	}
	if err := cn.SetListTabs(alice, "shop", tabsStoreSet("Next"), tabsStoreSet("Next")[1:]); !listsContentRefusedWith(err, refusal.RefusedInvalid) || fileText(t, path) != text {
		t.Errorf("no Open: %v", err)
	}
}

// A save is a commit by who saved, of the list's name; the same set again
// is none.
func TestListTabsSaveCommits(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	mustList(t, cn, "alice", "shop", false)
	if err := cn.SetListTabs(alice, "shop", listTabsSaveShown(cn, "alice", "shop"), tabsStoreSet("Next")); err != nil {
		t.Fatal(err)
	}
	head := cn.RunGit("rev-parse", "HEAD").Stdout
	if got := catchUpCommit(cn, "HEAD"); got != "alice\n"+commitwords.ListTabsChanged.Say("shop") {
		t.Errorf("the commit: %q", got)
	}
	if err := cn.SetListTabs(alice, "shop", tabsStoreSet("Next"), tabsStoreSet("Next")); err != nil || cn.RunGit("rev-parse", "HEAD").Stdout != head {
		t.Errorf("the same set again: %v, %s", err, cn.RunGit("log", "-1", "--format=%s").Stdout)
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
	mustList(t, cn, "alice", "shop", false)
	mustList(t, cn, "alice", "journal", true)
	dev, err := cn.CreateListOp(access.AsUser("alice"), "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{cn.TaskFiles.ListsPath(taskmodel.SharedOwner), cn.TaskFiles.ListsPath("alice"), cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev"))}
	var before []string
	for _, p := range paths {
		before = append(before, fileText(t, p))
	}
	def := tasksyntax.DefaultTabs(tasksyntax.ParseTasksParams(""))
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
		if fileText(t, p) != before[i] {
			t.Errorf("%s written:\n%s", p, fileText(t, p))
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
	mustList(t, cn, "alice", "shop", false)
	path := cn.TaskFiles.ListsPath(taskmodel.SharedOwner)
	def := listTabsSaveShown(cn, "alice", "shop")
	text := fileText(t, path)
	bad := strings.Replace(text, `"name": "shop"`, `"name": "shop", "tabs": "garbage"`, 1)
	if bad == text {
		t.Fatalf("no shop in:\n%s", text)
	}
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := listTabsSaveShown(cn, "alice", "shop"); !slices.Equal(got, def) {
		t.Errorf("a hand-edited member: %+v", got)
	}
	if err := cn.SetListTabs(alice, "shop", def, tabsStoreSet("Fixed")); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, path); strings.Contains(got, "garbage") || !slices.Equal(listTabsSaveShown(cn, "alice", "shop"), tabsStoreSet("Fixed")) {
		t.Errorf("not replaced:\n%s", got)
	}
	if err := os.WriteFile(path, []byte(`{"lists": [`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cn.SetListTabs(alice, "shop", tabsStoreSet("Fixed"), tabsStoreSet("x")); err == nil || fileText(t, path) != `{"lists": [` {
		t.Errorf("a corrupt registry: %v\n%s", err, fileText(t, path))
	}
}
