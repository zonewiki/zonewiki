package tasks

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// ownListTabsSaveShown: user's own tabs of the list ref, as their page
// shows them (OwnListTabs of their registry).
func ownListTabsSaveShown(cn *Tasks, user, ref string) []tasksyntax.TaskTab {
	return tasksyntax.OwnListTabs(cn.TaskFiles.ReadLists(taskmodel.UserOwner(user)), ref, "")
}

// ownListTabsSaveSet: own tabs (no Open), the first named first.
func ownListTabsSaveSet(first string) []tasksyntax.TaskTab {
	return tabsStoreSet(first)[1:]
}

// ownListTabsSaveFiles: the text of each registry of paths.
func ownListTabsSaveFiles(t *testing.T, cn *Tasks, paths []string) []string {
	t.Helper()
	var texts []string
	for _, p := range paths {
		texts = append(texts, accesstest.File(t, cn.Access, p))
	}
	return texts
}

// One's own tabs of a list are their registry's, under the list's key:
// who reads its space alone may save them (bob), and his save touches no
// other registry (alice's own of the same list, the space's, the shared
// one). A save from a page before is refused, an Open tab too, the same
// tabs again write nothing, and none take the key out (and list_tabs, the
// last key gone).
func TestOwnListTabsSaveByWhoSeesIt(t *testing.T) {
	t.Parallel()
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "read", "members = alice:owns, bob:reads\n")
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	ph := sharedtest.HoldPages(t, cn)
	ref, err := cn.CreateListOp(ph, alice, "readlist", false, false, "read", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.SetOwnListTabs(alice, ref, nil, ownListTabsSaveSet("Hers")); err != nil {
		t.Fatal(err)
	}
	others := []string{cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice")), cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("read")), cn.TaskFiles.ListsPath(taskmodel.SharedOwner())}
	before := ownListTabsSaveFiles(t, cn, others)
	if err := cn.SetOwnListTabs(bob, ref, nil, ownListTabsSaveSet("His")); err != nil {
		t.Fatalf("bob, who reads its space: %v", err)
	}
	path := cn.TaskFiles.ListsPath(taskmodel.UserOwner("bob"))
	text := accesstest.File(t, cn.Access, path)
	if !strings.Contains(text, `"list_tabs": {`) || !slices.Equal(ownListTabsSaveShown(cn, "bob", ref), ownListTabsSaveSet("His")) {
		t.Errorf("his registry:\n%s", text)
	}
	if !slices.Equal(ownListTabsSaveFiles(t, cn, others), before) || !slices.Equal(ownListTabsSaveShown(cn, "alice", ref), ownListTabsSaveSet("Hers")) {
		t.Errorf("another registry written:\n%s", strings.Join(ownListTabsSaveFiles(t, cn, others), "\n"))
	}
	if err := cn.SetOwnListTabs(bob, ref, ownListTabsSaveSet("His"), ownListTabsSaveSet("His")); err != nil || accesstest.File(t, cn.Access, path) != text {
		t.Errorf("the same tabs again: %v", err)
	}
	if err := cn.SetOwnListTabs(bob, ref, nil, ownListTabsSaveSet("Other")); !listsContentRefusedWith(err, refusal.RefusedConflict) || accesstest.File(t, cn.Access, path) != text {
		t.Errorf("a save from a page before: %v", err)
	}
	if err := cn.SetOwnListTabs(bob, ref, ownListTabsSaveSet("His"), tabsStoreSet("Open")); !listsContentRefusedWith(err, refusal.RefusedInvalid) || accesstest.File(t, cn.Access, path) != text {
		t.Errorf("an Open tab: %v", err)
	}
	if err := cn.SetOwnListTabs(bob, ref, ownListTabsSaveSet("His"), nil); err != nil || strings.Contains(accesstest.File(t, cn.Access, path), "list_tabs") {
		t.Errorf("none: %v\n%s", err, accesstest.File(t, cn.Access, path))
	}
	if !slices.Equal(ownListTabsSaveFiles(t, cn, others), before) {
		t.Error("another registry written after")
	}
}

// Who has no own registry (the nameless asker, a connection not given it)
// is refused before any list is read, a viewer and a read-only connection
// too; then a list one doesn't see and one there is none of (the Inbox
// among them) are the same refusal, in the same words. No registry is
// written.
func TestOwnListTabsSaveRefused(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "journal", true)
	dev, err := cn.CreateListOp(ph, access.AsUser("alice"), "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{cn.TaskFiles.ListsPath(taskmodel.SharedOwner()), cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice")), cn.TaskFiles.ListsPath(taskmodel.UserOwner("bob")),
		cn.TaskFiles.ListsPath(taskmodel.UserOwner("dana")), cn.TaskFiles.ListsPath(taskmodel.UserOwner("vera")), cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev"))}
	before := ownListTabsSaveFiles(t, cn, paths)
	for _, c := range []struct {
		who  access.Asker
		ref  string
		kind refusal.Refusal
		said string
	}{
		{access.Asker{}, "shop", refusal.RefusedInvalid, MsgTaskNoInbox.With().String()},
		{access.Asker{Name: "dana", NoPrivate: true}, "shop", refusal.RefusedInvalid, access.MsgNoPrivate.With().String()},
		{access.AsUser("vera"), "shop", refusal.RefusedReadOnly, ""},
		{access.Asker{Name: "alice", ReadOnly: true}, "shop", refusal.RefusedReadOnly, ""},
		{access.AsUser("bob"), dev, refusal.RefusedNotFound, shared.MsgNoList.With(tasksyntax.CleanList(dev)).String()},
		{access.AsUser("bob"), "alice/journal", refusal.RefusedNotFound, shared.MsgNoList.With("alice/journal").String()},
		{access.AsUser("bob"), "nope", refusal.RefusedNotFound, shared.MsgNoList.With("nope").String()},
		{access.AsUser("alice"), "inbox", refusal.RefusedNotFound, shared.MsgNoList.With("inbox").String()},
	} {
		err := cn.SetOwnListTabs(c.who, c.ref, nil, ownListTabsSaveSet("x"))
		if !listsContentRefusedWith(err, c.kind) || c.said != "" && err.Error() != c.said {
			t.Errorf("%+v of %s: %v", c.who, c.ref, err)
		}
	}
	if !slices.Equal(ownListTabsSaveFiles(t, cn, paths), before) {
		t.Errorf("written:\n%s", strings.Join(ownListTabsSaveFiles(t, cn, paths), "\n"))
	}
}

// A save changes its own key alone: the keys of lists that aren't there,
// of other spellings, of a list whose space's registry can't be read (so
// TaskLists doesn't give it) and one whose value is no set stay byte for
// byte, never pruned.
func TestOwnListTabsSaveKeepsEveryOtherKey(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	dev, err := cn.CreateListOp(ph, alice, "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.SetOwnListTabs(alice, dev, nil, ownListTabsSaveSet("Dev")); err != nil {
		t.Fatal(err)
	}
	path := cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))
	text := accesstest.File(t, cn.Access, path)
	kept := `"gone": [{"name": "Old", "filter": "#old"}], "SHOP": "garbage", `
	hand := strings.Replace(text, `"list_tabs": {`, `"list_tabs": {`+kept, 1)
	if hand == text {
		t.Fatalf("no list_tabs in:\n%s", text)
	}
	accesstest.ByHandAt(t, cn.Access, path, hand)
	devPath := cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev"))
	accesstest.ByHandAt(t, cn.Access, devPath, `{"lists": [`)
	if _, ok := cn.TaskLists(alice)[dev]; ok {
		t.Fatal("the dev list still given")
	}
	if err := cn.SetOwnListTabs(alice, "shop", nil, ownListTabsSaveSet("Shop")); err != nil {
		t.Fatal(err)
	}
	got := accesstest.File(t, cn.Access, path)
	if !strings.Contains(got, `"gone": [{"name": "Old", "filter": "#old"}],`) || !strings.Contains(got, `"SHOP": "garbage",`) || !slices.Equal(ownListTabsSaveShown(cn, "alice", dev), ownListTabsSaveSet("Dev")) ||
		!slices.Equal(ownListTabsSaveShown(cn, "alice", "shop"), ownListTabsSaveSet("Shop")) {
		t.Errorf("her registry:\n%s", got)
	}
	if accesstest.File(t, cn.Access, devPath) != `{"lists": [` {
		t.Error("the dev registry written")
	}
	// The key of shop holding no set reads as none; none saved takes it out.
	hand = strings.Replace(got, `"shop": [`, `"shop": "garbage", "old": [`, 1)
	accesstest.ByHandAt(t, cn.Access, path, hand)
	if err := cn.SetOwnListTabs(alice, "shop", nil, nil); err != nil || strings.Contains(accesstest.File(t, cn.Access, path), `"shop"`) {
		t.Errorf("a malformed key, none saved: %v\n%s", err, accesstest.File(t, cn.Access, path))
	}
	got = accesstest.File(t, cn.Access, path)
	for _, kept := range []string{`"SHOP": "garbage",`, `"gone": [`, `"old": [`} {
		if !strings.Contains(got, kept) {
			t.Errorf("%s not kept:\n%s", kept, got)
		}
	}
}

// A list_tabs that is no object refuses the save (ErrCorrupt) and stays
// as it is, even for no tabs; a registry that can't be read refuses and
// stays, never read as none and written over.
func TestOwnListTabsSaveOfACorruptRegistry(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	if err := cn.changeRegistry(alice, taskmodel.UserOwner("alice"), "Hand edit", func(reg *taskfiles.Registry) error {
		reg.SetRaw("list_tabs", []byte(`"x"`))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	path := cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))
	text := accesstest.File(t, cn.Access, path)
	for _, c := range [][2][]tasksyntax.TaskTab{{nil, ownListTabsSaveSet("x")}, {nil, nil}, {ownListTabsSaveSet("x"), nil}} {
		if err := cn.SetOwnListTabs(alice, "shop", c[0], c[1]); !errors.Is(err, taskfiles.ErrCorrupt) || accesstest.File(t, cn.Access, path) != text {
			t.Errorf("list_tabs \"x\", from %d tabs to %d: %v\n%s", len(c[0]), len(c[1]), err, accesstest.File(t, cn.Access, path))
		}
	}
	accesstest.ByHandAt(t, cn.Access, path, `{"lists": [`)
	if err := cn.SetOwnListTabs(alice, "shop", nil, ownListTabsSaveSet("x")); err == nil || accesstest.File(t, cn.Access, path) != `{"lists": [` {
		t.Errorf("a corrupt registry: %v\n%s", err, accesstest.File(t, cn.Access, path))
	}
}

// A save is a commit by who saved, of the list's name; the same tabs
// again are none.
func TestOwnListTabsSaveCommits(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	if err := cn.SetOwnListTabs(alice, "shop", nil, ownListTabsSaveSet("Mine")); err != nil {
		t.Fatal(err)
	}
	// Her own tabs are in her registry, in her own store.
	c := storeChangeIn(t, cn, "~/alice/home", 0)
	if subject, _, _ := strings.Cut(c.Message, "\n"); c.Author+"\n"+subject != "alice\n"+commitwords.OwnListTabsChanged.Words("shop") {
		t.Errorf("the commit: %q %q", c.Author, subject)
	}
	if err := cn.SetOwnListTabs(alice, "shop", ownListTabsSaveSet("Mine"), ownListTabsSaveSet("Mine")); err != nil || storeChangeIn(t, cn, "~/alice/home", 0).ID != c.ID {
		t.Errorf("the same tabs again: %v", err)
	}
}

// A private list's tabs are the list's alone: own tabs of it stored before
// (from before it was made private) are neither drawn (ListTabs) nor saved
// over (SetOwnListTabs refuses, the save of none too), and are left where
// they are; a shared list's own tabs are drawn and saved beside it.
func TestOwnListTabsOfAPrivateList(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "journal", true)
	alice := access.AsUser("alice")
	owner := taskmodel.UserOwner("alice")
	stale := ownListTabsSaveSet("Stale")
	reg := cn.TaskFiles.ReadLists(owner)
	if err := tasksyntax.SetOwnListTabs(reg, "private/journal", stale); err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.PendingListsLanded(cn.TaskFiles, owner, reg); err != nil {
		t.Fatal(err)
	}
	if err := cn.SetOwnListTabs(alice, "shop", nil, ownListTabsSaveSet("Hers")); err != nil {
		t.Fatalf("her own of a shared list: %v", err)
	}
	lists := cn.TaskLists(alice)
	for ref, want := range map[string][]tasksyntax.TaskTab{"private/journal": nil, "shop": ownListTabsSaveSet("Hers")} {
		l, ok := tasksyntax.ResolveList(ref, lists)
		if !ok {
			t.Fatalf("alice doesn't see %s", ref)
		}
		if _, own := cn.ListTabs(alice, l); !slices.Equal(own, want) || (own == nil) != (want == nil) {
			t.Errorf("%s: own drawn %+v", ref, own)
		}
	}
	path := cn.TaskFiles.ListsPath(owner)
	before := accesstest.File(t, cn.Access, path)
	for _, was := range [][]tasksyntax.TaskTab{nil, stale} {
		for _, tabs := range [][]tasksyntax.TaskTab{nil, ownListTabsSaveSet("New")} {
			if err := cn.SetOwnListTabs(alice, "private/journal", was, tabs); !listsContentRefusedWith(err, refusal.RefusedInvalid) || accesstest.File(t, cn.Access, path) != before {
				t.Errorf("own tabs of a private list saved (was %v, tabs %v): %v", was, tabs, err)
			}
		}
	}
	if got := tasksyntax.OwnListTabs(cn.TaskFiles.ReadLists(owner), "private/journal", ""); !slices.Equal(got, stale) {
		t.Errorf("the stored own tabs: %v", got)
	}
}
