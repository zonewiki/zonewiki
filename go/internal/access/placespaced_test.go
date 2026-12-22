package access

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// placeSpacedAccess: spacesWiki (alice in dev, bob, a group dev) with
// alice's private space journal (its file written), the wiki then put on
// SpaceStores (main, dev, ~/alice/home, ~/alice/journal; a test's split,
// as historybyrel_test.go makes one).
func placeSpacedAccess(t *testing.T) *Access {
	t.Helper()
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", "~/alice/home", "~/alice/journal"})
	return ac
}

// placeSpacedNoOnes: section 2's rels that are no one's under SpaceStores
// (design-R7), never main's: unclean, at the top or in no store's folder,
// a folded case, a user or a private space there isn't.
var placeSpacedNoOnes = []string{
	"dev/../main/x", "main//x", "/main/x", "~/alice/home/../journal/x", "main/./x", "main/x/", "main/",
	"x", "x.md", "main", "main.md", "dev", "spaces/dev/x", "spaces/~/alice/x", "_tasks/tasks.json", "_tasks/files/t1/_assets/a.png",
	"_assets/a.png", "Dev/x", "MAIN/x", "Main/x", "~/Alice/home/x", "~/alice/Home/x", "~/ghost/home/x", "~/alice/x",
	"~alice/x", "~/alice", "~/alice/home", "~/alice/index/x", "~/alice/journaſ/x", "~/bob/journal/x", "ſpaces/dev/x",
	"spaces/x", "~", "~/", "", ".", "..", "../main/x", "~/alice/../bob/home/x", "~alice/journal/x", "_visitor/x",
}

// Section 2's rel table under SpaceStores: each rel read as spelled, a
// store's only where clean and StoreOf answers, then its owner's place;
// every other no one's, never the main space's.
func TestPlaceSpacedRelTable(t *testing.T) {
	ac := placeSpacedAccess(t)
	alice := place.Place{Kind: place.OfUser, Name: "alice"}
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	dev := place.Place{Kind: place.OfSpace, Name: "dev"}
	guide := place.Place{Kind: place.OfGuide}
	for rel, want := range map[string]place.Place{
		"main/x": place.Everyone(), "main/a/b.md": place.Everyone(), "main/index": place.Everyone(),
		"main/wiki-guide": guide, "main/wiki-guide.md": guide, "main/AGENTS.md": guide, "main/CLAUDE.md": guide,
		"main/notes/wiki-guide": place.Everyone(), "main/_tasks/tasks.json": place.Everyone(),
		"dev/x": dev, "dev/_assets/a.png": dev, "dev/_tasks/files/t1/_assets/a.png": dev,
		"~/alice/home/x": alice, "~/alice/home/journal/x": alice, // the book is not asked below home
		"~/alice/journal/x": journal, "~/alice/journal/a/b.md": journal,
		"~/bob/home/x": {Kind: place.OfUser, Name: "bob"},
		"ops/x":        {Kind: place.OfSpace, Name: "ops"}, // a made space with no file: its file says who (none)
	} {
		if got := ac.PlaceOf(rel); got != want {
			t.Errorf("PlaceOf(%q) = %+v, want %+v", rel, got, want)
		}
	}
	for _, rel := range placeSpacedNoOnes {
		if got := ac.PlaceOf(rel); got.Kind != place.OfNoOne {
			t.Errorf("PlaceOf(%q) = %+v, want no one's", rel, got)
		}
		if got := ac.placeApart(rel); got.Kind != place.OfNoOne {
			t.Errorf("placeApart(%q) = %+v, want no one's", rel, got)
		}
	}
	// Without its file (or with one that can't be read) a private space
	// is no one's, never its user's personal space as under OneStore.
	writeSpace(t, ac, "~alice/journal", "title = \"broken\n[\n")
	if got := ac.PlaceOf("~/alice/journal/x"); got.Kind != place.OfNoOne {
		t.Errorf("a private space whose file can't be read: %+v", got)
	}
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "~alice/journal")))
	ac.TakeSpacesNow()
	if got := ac.PlaceOf("~/alice/journal/x"); got.Kind != place.OfNoOne {
		t.Errorf("a private space without its file: %+v", got)
	}
}

// placeSpacedProbeRels: every rel R7a's probe table (place/testdata)
// names, each also with "/x" after it, and section 2's no one's.
func placeSpacedProbeRels(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("../place/testdata/folders.json")
	mustDo(t, err)
	var table struct {
		Rows []struct {
			In []string `json:"in"`
		} `json:"rows"`
	}
	mustDo(t, json.Unmarshal(raw, &table))
	rels := append([]string{"main/x", "dev/x", "~/alice/home/x", "~/alice/journal/x", "main/wiki-guide"}, placeSpacedNoOnes...)
	for _, row := range table.Rows {
		for _, in := range row.In {
			if !strings.Contains(in, "|") {
				rels = append(rels, in, in+"/x")
			}
		}
	}
	return rels
}

// The rule (design-R7 section 2) on every probe rel: a rel is somebody's
// only where it is clean and place.StoreOf answers, and the layout's
// folder of its place is that store's key and the rel's prefix; its
// history's place is somebody's on the same terms, the user's own where
// the store is a user's.
func TestPlaceSpacedRuleOnEveryProbe(t *testing.T) {
	ac := placeSpacedAccess(t)
	l := place.SpaceStores
	somebody := 0
	for _, rel := range placeSpacedProbeRels(t) {
		_, clean := place.FromPage(l, rel)
		key, _, stored := place.StoreOf(l, rel)
		if p := ac.PlaceOf(rel); p.Kind != place.OfNoOne {
			somebody++
			folder, ok := l.Folder(p)
			if !clean || !stored || !ok || folder != key || !strings.HasPrefix(rel, key+"/") {
				t.Errorf("PlaceOf(%q) = %+v: folder %q %v, store %q %v, clean %v", rel, p, folder, ok, key, stored, clean)
			}
		}
		if p := ac.HistoryPlaceOf(rel); p.Kind != place.OfNoOne {
			folder, ok := l.Folder(p)
			owner, _ := l.FolderOwner(key)
			u, user := owner.User()
			if !clean || !stored || !ok || folder != key && !(user && p.Kind == place.OfUser && p.Name == u && p.Space == "") {
				t.Errorf("HistoryPlaceOf(%q) = %+v: folder %q %v, store %q %v, clean %v", rel, p, folder, ok, key, stored, clean)
			}
		}
	}
	if somebody < 5 {
		t.Errorf("only %d probe rels somebody's: the probes don't reach the stores", somebody)
	}
}

// Before the settings load every rel is no one's under SpaceStores too,
// main's among them (and HistoryPlaceOf's, KeptNowhere says nothing).
func TestPlaceSpacedNoSettingsMakeEveryPathNoOnes(t *testing.T) {
	t.Parallel()
	ac := NewAccess(store.New(func(store.Commit) {}, func() {}, func(old, s *people.Settings) {}),
		func([]string) error { return nil }, func([]taskfiles.Moved) ([]storage.Write, []storage.Expect, error) { return nil, nil, nil })
	ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	for _, rel := range []string{"main/x", "main/wiki-guide", "dev/x", "~/alice/home/x"} {
		if p := ac.PlaceOf(rel); p.Kind != place.OfNoOne {
			t.Errorf("PlaceOf(%q): %+v", rel, p)
		}
		if p := ac.HistoryPlaceOf(rel); p.Kind != place.OfNoOne {
			t.Errorf("HistoryPlaceOf(%q): %+v", rel, p)
		}
		if ac.KeptNowhere(rel) {
			t.Errorf("KeptNowhere(%q) before the settings", rel)
		}
	}
}

// The history under SpaceStores: a user's store is the user's, a private
// space's while its file is there, no one's without it; a rename between two
// stores starts a new history, alice's home and journal too, and a rel no
// store holds is in one past with nothing.
func TestPlaceSpacedHistoryAndOnePast(t *testing.T) {
	ac := placeSpacedAccess(t)
	alice := place.Place{Kind: place.OfUser, Name: "alice"}
	for rel, want := range map[string]place.Place{
		"~/alice/journal/x.md": alice, "~/alice/home/x.md": alice, "~/alice/trips/x.md": {Kind: place.OfNoOne},
		"main/x.md": place.Everyone(), "dev/x.md": {Kind: place.OfSpace, Name: "dev"},
		"~/ghost/home/x.md": {Kind: place.OfNoOne}, "Dev/x.md": {Kind: place.OfNoOne}, "main//x.md": {Kind: place.OfNoOne},
		"spaces/~/alice/x.md": {Kind: place.OfNoOne}, "x.md": {Kind: place.OfNoOne},
	} {
		if got := ac.HistoryPlaceOf(rel); got != want {
			t.Errorf("HistoryPlaceOf(%q) = %+v, want %+v", rel, got, want)
		}
	}
	for _, c := range []struct {
		a, b string
		one  bool
	}{
		{"~/alice/home/a.md", "~/alice/home/b/c.md", true},
		{"main/a.md", "main/b.md", true},
		{"dev/a.md", "dev/b.md", true},
		{"~/alice/home/a.md", "~/alice/journal/a.md", false},
		{"~/alice/journal/a.md", "~/alice/trips/a.md", false},
		{"main/a.md", "dev/a.md", false},
		{"main/a.md", "main//a.md", false},
		{"x.md", "y.md", false},
		{"Dev/a.md", "Dev/b.md", false},
	} {
		if got := ac.OnePast(c.a, c.b); got != c.one {
			t.Errorf("OnePast(%q, %q) = %v, want %v", c.a, c.b, got, c.one)
		}
	}
}

// What holds stores, a space's top, a private space's top and what
// nothing is kept at, under SpaceStores, by the names as spelled.
func TestPlaceSpacedFoldersByName(t *testing.T) {
	ac := placeSpacedAccess(t)
	for folder, want := range map[string][3]bool{ // holdsFolders, SpaceTopByName, privateTop
		"": {true, true, false}, "~": {true, true, false}, "~/alice": {true, true, false}, "~/ghost": {true, true, false},
		"~/Alice": {false, false, false}, "~/_x": {false, false, false},
		"main": {false, true, false}, "dev": {false, true, false}, "ops": {false, true, false},
		"~/alice/home": {false, true, false}, "~/alice/journal": {false, true, true}, "~/alice/trips": {false, true, false},
		"~/Alice/journal": {false, false, false}, "Dev": {false, false, false}, "main/x": {false, false, false},
		"spaces": {false, false, false}, "spaces/~": {false, false, false}, "~/alice/journal/x": {false, false, false},
	} {
		got := [3]bool{ac.holdsFolders(folder), ac.SpaceTopByName(folder), ac.privateTop(folder)}
		if got != want {
			t.Errorf("%q: holdsFolders, SpaceTopByName, privateTop = %v, want %v", folder, got, want)
		}
	}
	for rel, want := range map[string]bool{
		"x": true, "main": true, "main.md": true, "spaces/x": true, "main//x": true, "Dev/x": true, "_tasks/x": true,
		"main/x": false, "dev/x": false, "~/ghost/home/x": false, "~/alice/journal/x": false,
	} {
		if got := ac.KeptNowhere(rel); got != want {
			t.Errorf("KeptNowhere(%q) = %v, want %v", rel, got, want)
		}
	}
}

// Whose lists a page names, an address's and an owner's place under
// SpaceStores: a private space by its own store; no one's lists on a
// page of no one's (a private space whose file is gone among them),
// never the shared ones; an address only of a space's store, "~alice/"
// refused as OneStore refuses it; the visitor's and a private space
// home's owners no one's.
func TestPlaceSpacedListsAddressesAndOwners(t *testing.T) {
	ac := placeSpacedAccess(t)
	for rel, want := range map[string]Owner{
		"main/x": taskmodel.SharedOwner(), "dev/x": taskmodel.SpaceOwner("dev"), "~/alice/home/x": taskmodel.UserOwner("alice"),
		"~/alice/home/journal/x": taskmodel.UserOwner("alice"), "~/alice/journal/x": taskmodel.PrivateSpaceOwner("alice", "journal"),
		"x": {}, "main//x": {}, "~/alice/trips/x": {}, "Dev/x": {},
	} {
		if got := ac.ListsOwnerAt(rel); got != want {
			t.Errorf("ListsOwnerAt(%q) = %q, want %q", rel, got, want)
		}
	}
	alice := place.Place{Kind: place.OfUser, Name: "alice"}
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	dev := place.Place{Kind: place.OfSpace, Name: "dev"}
	for folder, want := range map[string]place.Place{
		"": place.Everyone(), "spaces/~alice": alice, "spaces/~alice/journal": journal, "spaces/dev": dev,
	} {
		if got, ok := ac.AddressedPlace(folder); !ok || got != want {
			t.Errorf("AddressedPlace(%q) = %+v %v, want %+v", folder, got, ok, want)
		}
	}
	for _, folder := range []string{"spaces/main", "spaces/~alice/home", "spaces/~alice/", "spaces/~alice//", "spaces/~Alice",
		"spaces/Dev", "spaces/~ghost", "spaces/~alice/trips", "spaces/~alice/..", "dev", "~/alice/home", "spaces/~/alice"} {
		if got, ok := ac.AddressedPlace(folder); ok || got != (place.Place{}) {
			t.Errorf("AddressedPlace(%q) = %+v %v, want none", folder, got, ok)
		}
	}
	for addr, want := range map[string]place.Place{
		"/uploads/main/a.png": place.Everyone(), "/uploads/~alice/a.png": alice, "/uploads/~alice/journal/a.png": journal,
		"/uploads/dev/a.png": dev, "/uploads/_tasks/0123abcd/a.png": place.PlaceOfTask("0123abcd"),
	} {
		if got, file, ok := ac.UploadAt(addr); !ok || got != want || file != "a.png" {
			t.Errorf("UploadAt(%q) = %+v %q %v, want %+v", addr, got, file, ok, want)
		}
	}
	for _, addr := range []string{"/uploads/~alice/home/a.png", "/uploads/~Alice/a.png", "/uploads/~ghost/a.png",
		"/uploads/~alice/trips/a.png", "/uploads/Dev/a.png", "/uploads/x_y/a.png"} {
		if got, _, ok := ac.UploadAt(addr); ok || got != (place.Place{}) {
			t.Errorf("UploadAt(%q) = %+v %v, want none", addr, got, ok)
		}
	}
	for owner, want := range map[Owner]place.Place{
		taskmodel.SharedOwner(): place.Everyone(), taskmodel.UserOwner("alice"): alice,
		taskmodel.PrivateSpaceOwner("alice", "journal"): journal, taskmodel.SpaceOwner("dev"): dev,
		taskmodel.UserOwner(store.Visitor): {}, taskmodel.PrivateSpaceOwner("alice", "home"): {}, {}: {},
	} {
		if got := ac.OwnerPlace(owner); got != want {
			t.Errorf("OwnerPlace(%q) = %+v, want %+v", owner, got, want)
		}
	}
}

// A task's file under SpaceStores: <key>/_tasks/files/<id>/… of any store
// as spelled; the main space's only in main; a visitor's refusal of the
// tasks' folders taken for any rel no store holds.
func TestPlaceSpacedTaskFiles(t *testing.T) {
	ac := placeSpacedAccess(t)
	for rel, want := range map[string]string{
		"dev/_tasks/files/t1/_assets/a.png": "t1", "main/_tasks/files/t2/a": "t2", "~/alice/journal/_tasks/files/t3/x": "t3",
		"dev/_tasks/files/t1": "", "_tasks/files/t1/x": "", "Dev/_tasks/files/t1/x": "", "dev/_TASKS/files/t1/x": "",
		"dev//_tasks/files/t1/x": "", "spaces/dev/_tasks/files/t1/x": "", "dev/x/_tasks/files/t1/y": "",
	} {
		if id, ok := ac.taskFileIn(rel); id != want || ok != (want != "") || ac.isTaskFile(rel) != ok {
			t.Errorf("taskFileIn(%q) = %q %v, want %q", rel, id, ok, want)
		}
	}
	for rel, want := range map[string]bool{
		"main/_tasks/files/t1/x": true, "dev/_tasks/files/t1/x": false, "_tasks/files/t1/x": false, "Main/_tasks/files/t1/x": false,
	} {
		if got := ac.isMainTaskFile(rel); got != want {
			t.Errorf("isMainTaskFile(%q) = %v, want %v", rel, got, want)
		}
	}
	for rel, want := range map[string]bool{
		"main/_tasks/tasks.json": true, "dev/_tasks/files/t1/x": true, "main//_tasks/x": true, "_tasks/tasks.json": true,
		"main/x": false, "main/_tasksx/y": false, "dev/a/_tasks/b": false,
	} {
		if got := ac.inTasksFolder(rel); got != want {
			t.Errorf("inTasksFolder(%q) = %v, want %v", rel, got, want)
		}
	}
	if ac.CanSeePath(AsUser(store.Visitor), "main/_tasks/tasks.json") || !ac.CanSeePath(AsUser(store.Visitor), "main/x.md") {
		t.Error("a visitor sees main's task file, or not its page")
	}
}

// A commit message naming a path is never shown whole under SpaceStores
// by NamesKeptDir's shortcut: every space's folder is at the top beside
// main's, so a message holding "/" is read for the hidden names, to a
// reader in the main space too.
func TestPlaceSpacedHideNamesTakesNoShortcut(t *testing.T) {
	ac := placeSpacedAccess(t)
	got := ac.HideNames(AsUser("bob"), "Edit ~/alice/home/plan", []string{"~/alice/home/plan.md"})
	if strings.Contains(got, "~/alice/home/plan") {
		t.Errorf("bob is shown %q", got)
	}
	if got := ac.HideNames(AsUser("bob"), "Edit plan", nil); got != "Edit plan" {
		t.Errorf("a message naming no path: %q", got)
	}
}

// A layout that is neither: every rel no one's, every answer the closed
// one (no lists, no folders, kept nowhere, a visitor refused).
func TestPlaceSpacedUnknownLayoutIsNoOnes(t *testing.T) {
	ac := spacesWiki(t)
	ac.SplitStores(place.StoreLayout(9), nil)
	for _, rel := range []string{"index", "main/x", "spaces/dev/x", "dev/x", "_tasks/files/t1/x", "main/_tasks/files/t1/x"} {
		if p := ac.PlaceOf(rel); p.Kind != place.OfNoOne {
			t.Errorf("PlaceOf(%q): %+v", rel, p)
		}
		if p := ac.HistoryPlaceOf(rel); p.Kind != place.OfNoOne {
			t.Errorf("HistoryPlaceOf(%q): %+v", rel, p)
		}
		if o := ac.ListsOwnerAt(rel); o != (Owner{}) {
			t.Errorf("ListsOwnerAt(%q): %q", rel, o)
		}
		if !ac.KeptNowhere(rel) || ac.isTaskFile(rel) || ac.isMainTaskFile(rel) || !ac.inTasksFolder(rel) {
			t.Errorf("%q: kept somewhere, a task's file, or a visitor's", rel)
		}
	}
	if ac.holdsFolders("spaces") || ac.SpaceTopByName("") || ac.privateTop("spaces/~/alice/journal") {
		t.Error("a folder that holds places, or a space's top")
	}
	if p := ac.OwnerPlace(taskmodel.UserOwner("alice")); p != (place.Place{}) {
		t.Errorf("OwnerPlace: %+v", p)
	}
	if _, ok := ac.AddressedPlace("spaces/dev"); ok {
		t.Error("AddressedPlace: a place")
	}
}

// The layout is read on every call, never kept: one Access put back on
// OneStore after SpaceStores answers today's places again.
func TestPlaceSpacedFlippedBackAnswersOneStore(t *testing.T) {
	ac := placeSpacedAccess(t)
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	if ac.PlaceOf("main/x") != place.Everyone() || ac.PlaceOf("dev/x").Kind != place.OfSpace || !ac.holdsFolders("~") ||
		ac.ListsOwnerAt("x") != (Owner{}) {
		t.Fatal("SpaceStores' answers not given before the flip")
	}
	ac.SplitStores(place.OneStore, nil)
	for rel, want := range map[string]place.Place{
		"main/x": place.Everyone(), "dev/x": place.Everyone(), "x": place.Everyone(),
		"spaces/dev/x": {Kind: place.OfSpace, Name: "dev"}, "spaces/~/alice/journal/x": journal,
		"~/alice/home/x": place.Everyone(), "Spaces/~/Alice/x": {Kind: place.OfUser, Name: "alice"},
	} {
		if got := ac.PlaceOf(rel); got != want {
			t.Errorf("after the flip PlaceOf(%q) = %+v, want %+v", rel, got, want)
		}
	}
	for folder, want := range map[string]bool{"spaces": true, "spaces/~": true, "Spaces": true, "~": false, "": false, "~/alice": false} {
		if got := ac.holdsFolders(folder); got != want {
			t.Errorf("after the flip holdsFolders(%q) = %v, want %v", folder, got, want)
		}
	}
	for rel, want := range map[string]Owner{
		"x": taskmodel.SharedOwner(), "main//x": taskmodel.SharedOwner(), "spaces/dev/x": taskmodel.SpaceOwner("dev"),
		"spaces/~/alice/journal/x": taskmodel.PrivateSpaceOwner("alice", "journal"), "spaces/~/alice/x": taskmodel.UserOwner("alice"),
	} {
		if got := ac.ListsOwnerAt(rel); got != want {
			t.Errorf("after the flip ListsOwnerAt(%q) = %q, want %q", rel, got, want)
		}
	}
}

// A private space whose file can't be parsed names no one's lists under
// SpaceStores (the zero Owner), never its user's nor the shared ones.
func TestPlaceSpacedBrokenPrivateSpaceListsNoOnes(t *testing.T) {
	ac := placeSpacedAccess(t)
	if got := ac.ListsOwnerAt("~/alice/journal/x"); got != taskmodel.PrivateSpaceOwner("alice", "journal") {
		t.Fatalf("with its file: %q", got)
	}
	writeSpace(t, ac, "~alice/journal", "title = \"broken\n[\n")
	for _, rel := range []string{"~/alice/journal/x", "~/alice/journal/a/b.md"} {
		if got := ac.ListsOwnerAt(rel); got != (Owner{}) {
			t.Errorf("ListsOwnerAt(%q) with a broken file = %q, want no one's", rel, got)
		}
	}
}
