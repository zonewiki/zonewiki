package tasks

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// listTabsFollowShared: the shared set of tabs the tests give a list.
const listTabsFollowShared = "[\n      {\"name\": \"Open\", \"open\": \"1\"},\n      {\"name\": \"Work\", \"filter\": \"#work\"}\n    ]"

// listTabsFollowSetShared gives owner's list name the shared set
// listTabsFollowShared, in its entry, committed.
func listTabsFollowSetShared(t *testing.T, cn *Tasks, owner access.Owner, name string) {
	t.Helper()
	reg, err := cn.TaskFiles.ReadListsStrict(owner)
	if err != nil || reg.Find(name) == nil {
		t.Fatalf("no list %s: %v", name, err)
	}
	if reg.Find(name).Extra == nil {
		reg.Find(name).Extra = map[string]json.RawMessage{}
	}
	reg.Find(name).Extra["tabs"] = json.RawMessage(listTabsFollowShared)
	listTabsFollowWrite(t, cn, owner, reg.Encode())
}

// listTabsFollowWrite writes owner's registry as text, committed.
func listTabsFollowWrite(t *testing.T, cn *Tasks, owner access.Owner, text string) {
	t.Helper()
	rel, err := filepath.Rel(cn.Cfg.Data, cn.TaskFiles.ListsPath(owner))
	if err != nil {
		t.Fatal(err)
	}
	listsContentWriteWikiFiles(t, cn, "Registry", filepath.ToSlash(rel), text)
}

// listTabsFollowText: owner's registry as the file has it.
func listTabsFollowText(t *testing.T, cn *Tasks, owner access.Owner) string {
	t.Helper()
	return accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(owner))
}

// listTabsFollowOwn: a user's registry of no pins whose list_tabs holds
// own tabs of key and, beside it, a key whose value is no set of tabs.
func listTabsFollowOwn(key string) string {
	return "{\n  \"lists\": [],\n  \"list_tabs\": {\n    \"zz/hand\": {\"a\" :1,  \"b\":[ ]} ,\n    \"" + key +
		"\": [{\"name\": \"Mine\", \"filter\": \"@me\"}]\n  }\n}\n"
}

// A rename keeps the list's shared set in its entry, and renames the key
// of bob's own tabs of it, who has no pin of it: his registry changed in
// its tabs alone and is written, in Zonewiki's commit, the hand-written
// key beside it byte for byte.
func TestARenameKeepsAListsTabsAndFollowsOwnTabs(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "board", false)
	listTabsFollowSetShared(t, cn, taskmodel.SharedOwner(), "board")
	bob := taskmodel.UserOwner("bob")
	listTabsFollowWrite(t, cn, bob, listTabsFollowOwn("board"))
	if _, err := cn.RenameListOp(ph, access.AsUser("alice"), "board", "plank", ""); err != nil {
		t.Fatal(err)
	}
	if l, ok := tasksyntax.ResolveList("plank", cn.TaskLists(access.AsUser("alice"))); !ok || string(l.Tabs) != listTabsFollowShared ||
		!slices.Equal(tasksyntax.ListTabsOf(l), []tasksyntax.TaskTab{{Name: "Open", Open: true}, {Name: "Work", Filter: "#work"}}) {
		t.Errorf("plank: %+v %v", l, ok)
	}
	want := "\"zz/hand\": {\"a\" :1,  \"b\":[ ]},\n    \"plank\": [{\"name\": \"Mine\", \"filter\": \"@me\"}]\n  }"
	if got := listTabsFollowText(t, cn, bob); !strings.Contains(got, want) || strings.Contains(got, "board") {
		t.Errorf("bob's registry:\n%s", got)
	}
	// bob's registry is in his own store.
	if subject, files := x5CommitIn(t, cn, "~/bob/home", 0); subject != "Re-point links and pins to a renamed list" || !slices.Equal(files, []string{"~/bob/home/_tasks/lists.json"}) {
		t.Errorf("the tabs' commit: %q %v", subject, files)
	}
}

// A move into dev takes the list's shared set with its entry; alice's own
// tabs of it (no pin) follow it to dev/board; bob's, who isn't in dev,
// stay under the old ref, his registry untouched, as his pins would.
func TestAMoveKeepsAListsTabsAndFollowsOwnTabs(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice, bob := access.AsUser("alice"), taskmodel.UserOwner("bob")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "board", false)
	listTabsFollowSetShared(t, cn, taskmodel.SharedOwner(), "board")
	listTabsFollowWrite(t, cn, taskmodel.UserOwner("alice"), listTabsFollowOwn("board"))
	listTabsFollowWrite(t, cn, bob, listTabsFollowOwn("board"))
	bobWas := listTabsFollowText(t, cn, bob)
	_, asked := cn.SetListPlaceOp(ph, alice, "board", "dev", "", "")
	var ref string
	var err error
	ref, err = cn.SetListPlaceOp(ph, alice, "board", "dev", sharedtest.AskDigest(t, asked), "")
	if err != nil || ref != "dev/board" {
		t.Fatalf("the move: %q, %v", ref, err)
	}
	if reg := cn.TaskFiles.ReadLists(taskmodel.SpaceOwner("dev")); reg.Find("board") == nil || string(reg.Find("board").Extra["tabs"]) != listTabsFollowShared {
		t.Errorf("dev's registry:\n%s", reg.Encode())
	}
	reg := cn.TaskFiles.ReadLists(taskmodel.UserOwner("alice"))
	if got := tasksyntax.OwnListTabs(reg, "dev/board", ""); !slices.Equal(got, []tasksyntax.TaskTab{{Name: "Mine", Filter: "@me"}}) ||
		!strings.Contains(string(reg.Raw("list_tabs")), "\"zz/hand\": {\"a\" :1,  \"b\":[ ]}") {
		t.Errorf("alice's list_tabs: %s", reg.Raw("list_tabs"))
	}
	if got := listTabsFollowText(t, cn, bob); got != bobWas {
		t.Errorf("bob's registry:\n%s", got)
	}
}

// A delete drops bob's own tabs of the list, who has no pin of it, and
// writes his registry for it; the key beside it stays.
func TestADeleteDropsOwnTabs(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "board", false)
	bob := taskmodel.UserOwner("bob")
	listTabsFollowWrite(t, cn, bob, listTabsFollowOwn("board"))
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "board", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	want := "\"list_tabs\": {\n    \"zz/hand\": {\"a\" :1,  \"b\":[ ]}\n  }"
	if got := listTabsFollowText(t, cn, bob); !strings.Contains(got, want) || strings.Contains(got, "board") {
		t.Errorf("bob's registry:\n%s", got)
	}
}

// The delete of a list in alice's private space drops her pin and her own
// tabs of it, kept in her own registry (not the space's); her other keys
// stay.
func TestADeleteInAPrivateSpaceReachesItsUsersRegistry(t *testing.T) {
	t.Parallel()
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	storetest.GitOn(t, cn.Store, "~/alice/home") // her registry committed by hand below
	listsContentJournalList(t, cn, "todo")
	alice := taskmodel.UserOwner("alice")
	listTabsFollowWrite(t, cn, alice, "{\n  \"lists\": [],\n  \"pinned\": [\"private/journal/todo\", \"x\"],\n"+
		"  \"list_tabs\": {\n    \"private/journal/todo\": [{\"name\": \"A\"}],\n    \"x\": [{\"name\": \"B\"}]\n  }\n}\n")
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "private/journal/todo", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	reg := cn.TaskFiles.ReadLists(alice)
	if !slices.Equal(reg.Pinned, []string{"x"}) || string(reg.Raw("list_tabs")) != "{\n    \"x\": [{\"name\": \"B\"}]\n  }" {
		t.Errorf("alice's registry:\n%s", reg.Encode())
	}
}

// A connection narrowed to the main space renames a list's key of own
// tabs in no registry it doesn't reach: not bob's, nor alice's own (her
// private space isn't given it); the list's shared set goes with it.
func TestANarrowedRenameWritesNoOwnTabsOutsideItsReach(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "board", false)
	listTabsFollowSetShared(t, cn, taskmodel.SharedOwner(), "board")
	owners := []access.Owner{taskmodel.UserOwner("alice"), taskmodel.UserOwner("bob")}
	var was []string
	for _, o := range owners {
		listTabsFollowWrite(t, cn, o, listTabsFollowOwn("board"))
		was = append(was, listTabsFollowText(t, cn, o))
	}
	narrowed := access.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main"})
	var err error
	_, err = cn.RenameListOp(ph, narrowed, "board", "plank", "")
	if err != nil {
		t.Fatal(err)
	}
	for i, o := range owners {
		if got := listTabsFollowText(t, cn, o); got != was[i] {
			t.Errorf("%s's registry:\n%s", o, got)
		}
	}
	if reg := cn.TaskFiles.ReadLists(taskmodel.SharedOwner()); reg.Find("plank") == nil || string(reg.Find("plank").Extra["tabs"]) != listTabsFollowShared {
		t.Errorf("the shared registry:\n%s", reg.Encode())
	}
}

// ListTabs draws a list's shared set for each who sees it, and beside it
// one's own tabs of it from one's own registry alone: bob's to bob, none to
// alice, nil to a connection not given bob's private place; who may save
// own tabs is OwnRegistryRefused's: not a read-only connection nor one not
// given that place.
func TestListTabsDrawnAreOnesOwn(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "board", false)
	listTabsFollowSetShared(t, cn, taskmodel.SharedOwner(), "board")
	listTabsFollowWrite(t, cn, taskmodel.UserOwner("bob"), listTabsFollowOwn("board"))
	l, ok := tasksyntax.ResolveList("board", cn.TaskLists(access.AsUser("bob")))
	if !ok {
		t.Fatal("bob doesn't see board")
	}
	shared := []tasksyntax.TaskTab{{Name: "Open", Open: true}, {Name: "Work", Filter: "#work"}}
	for _, c := range []struct {
		who     access.Asker
		own     []tasksyntax.TaskTab
		refused bool
	}{
		{access.AsUser("bob"), []tasksyntax.TaskTab{{Name: "Mine", Filter: "@me"}}, false},
		{access.AsUser("alice"), []tasksyntax.TaskTab{}, false},
		{access.Asker{Name: "bob", NoPrivate: true}, nil, true},
		{access.Asker{Name: "bob", ReadOnly: true}, []tasksyntax.TaskTab{{Name: "Mine", Filter: "@me"}}, true},
	} {
		gotShared, gotOwn := cn.ListTabs(c.who, l)
		if !slices.Equal(gotShared, shared) || !slices.Equal(gotOwn, c.own) || (gotOwn == nil) != (c.own == nil) {
			t.Errorf("%+v: shared %+v, own %+v", c.who, gotShared, gotOwn)
		}
		if err := cn.OwnRegistryRefused(c.who); (err != nil) != c.refused {
			t.Errorf("%+v: refused %v", c.who, err)
		}
	}
}
