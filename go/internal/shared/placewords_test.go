package shared

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/textsearch"
)

// What a place answers, of each kind of place, with users and before them:
// what code outside the access code asks instead of the kind.
func TestWhatAPlaceAnswers(t *testing.T) {
	t.Parallel()
	cn := testShared(t, nil)
	privateLink := [2]string{"wikilink wikilink-private", ` title="Links to a private page: others see plain text"`}
	shared := placeAnswers{from: "private", listsOwner: taskmodel.SharedOwner(), home: "index", uploads: "_assets", who: "everyone who uses this wiki",
		opens: "everyone who uses the wiki can open it", name: textsearch.PlaceMain, homeText: "# Home\n\n",
		uploadRel: "_assets/a b.png", uploadURL: "/_assets/a%20b.png", uploadDir: "_assets",
		linkClass: privateLink[0], linkTitle: privateLink[1]}
	task := placeAnswers{from: "private", listsOwner: taskmodel.SharedOwner(), uploads: "_tasks/files/t1/_assets", who: "nobody", opens: "the task's: who sees the task can open it",
		homeText: "# Home\n\n", uploadRel: "_tasks/files/t1/_assets/a b.png", uploadURL: "/_tasks/files/t1/_assets/a%20b.png",
		uploadDir: "_tasks/files/t1/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	noOne := placeAnswers{from: "private", listsOwner: taskmodel.SharedOwner(), who: "nobody", opens: "no one can open it", homeText: "# Home\n\n",
		linkClass: privateLink[0], linkTitle: privateLink[1]}
	check := func(when, what string, p place.Place, user access.Asker, dir string, want placeAnswers) {
		t.Helper()
		if want.label == "" {
			want.label = dir
		}
		if got := answersOf(cn, p, user, dir); got != want {
			t.Errorf("%s, %s:\n got %+v\nwant %+v", when, what, got, want)
		}
	}

	// Not named yet: outside spaces/ the main space, a task's files and the place nobody named as ever.
	alice := access.AsUser("alice")
	check("not named yet", "notes/x", cn.PlaceOf("notes/x"), alice, "notes", shared)
	check("not named yet", "a task's files", place.PlaceOfTask("t1"), alice, "notes", task)
	check("not named yet", "place{}", place.Place{}, alice, "notes", noOne)
	for _, slug := range []string{"spaces/~/alice/x", "spaces/~/zed/x"} {
		check("not named yet", slug, cn.PlaceOf(slug), alice, "notes", noOne)
	}

	withGroups(t, cn, nil, "alice:dev", "bob:ops", "dana:dev")
	own := placeAnswers{personal: true, author: "alice", listsOwner: taskmodel.UserOwner("alice"), from: "private", home: "spaces/~/alice/index",
		uploads: "spaces/~/alice/_assets", who: "only alice", opens: "private: only alice can open it", name: textsearch.PlacePrivate,
		icon: "🔒", mark: [2]string{"🔒", "Private: only you see this page"}, private: true, label: "🔒 Private/notes",
		crumb: access.Crumb{Label: "🔒 Private"}, homeText: access.PrivateHomeText, uploadRel: "spaces/~/alice/_assets/a b.png",
		uploadURL: "/spaces/~alice/_assets/a%20b.png", uploadDir: "spaces/~/alice/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	check("with users", "alice's own", cn.PlaceOf("spaces/~/alice/x"), alice, "spaces/~/alice/notes", own)
	check("with users", "alice's tasks", cn.OwnerPlace(taskmodel.UserOwner("alice")), alice, "spaces/~/alice/notes", own)
	bobs := placeAnswers{personal: true, author: "bob", listsOwner: taskmodel.UserOwner("bob"), from: "private", home: "spaces/~/bob/index",
		uploads: "spaces/~/bob/_assets", who: "only bob", opens: "private: only bob can open it", name: textsearch.PlacePrivate,
		icon: "🔒", mark: [2]string{"🔒", "Private: only you see this page"}, private: true, label: "🔒 Private/notes",
		homeText: access.PrivateHomeText, uploadRel: "spaces/~/bob/_assets/a b.png", uploadURL: "/spaces/~bob/_assets/a%20b.png",
		uploadDir: "spaces/~/bob/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	check("with users", "bob's, to alice", cn.PlaceOf("spaces/~/bob/x"), alice, "spaces/~/bob/notes", bobs)
	check("with users", "alice's own, to a connection without it", cn.PlaceOf("spaces/~/alice/x"), access.Asker{Name: "alice", NoPrivate: true},
		"spaces/~/alice/notes", func() placeAnswers { a := own; a.crumb = access.Crumb{}; return a }())
	dev := placeAnswers{forMembers: true, listsOwner: taskmodel.SpaceOwner("dev"), from: "group:dev", home: "spaces/dev/index", uploads: "spaces/dev/_assets", indexName: "dev",
		who: "@dev (alice, dana)", opens: "the group's: only who is in @dev can open it", name: "dev", icon: "👥",
		mark: [2]string{"👥", "dev: alice and dana see this page"}, group: "dev", label: "👥 dev/specs",
		crumb: access.Crumb{Label: "👥 dev"}, homeText: access.GroupHomeText("dev"), uploadRel: "spaces/dev/_assets/a b.png",
		uploadURL: "/spaces/dev/_assets/a%20b.png", uploadDir: "spaces/dev/_assets",
		linkClass: "wikilink wikilink-group", linkTitle: ` title="Links to a page of @dev: others see plain text"`}
	check("with users", "dev's, alice's group", cn.PlaceOf("spaces/dev/x"), alice, "spaces/dev/specs", dev)
	check("with users", "dev's tasks", cn.OwnerPlace(taskmodel.SpaceOwner("dev")), alice, "spaces/dev/specs", dev)
	check("with users", "dev's, to a connection given only ops", cn.PlaceOf("spaces/dev/x"), alice.WithSpaces([]string{"main", "ops"}),
		"spaces/dev/specs", func() placeAnswers { a := dev; a.crumb = access.Crumb{}; return a }())
	ops := placeAnswers{forMembers: true, listsOwner: taskmodel.SpaceOwner("ops"), from: "group:ops", home: "spaces/ops/index", uploads: "spaces/ops/_assets", indexName: "ops",
		who: "@ops (bob)", opens: "the group's: only who is in @ops can open it", name: "ops", icon: "👥",
		mark: [2]string{"👥", "ops: bob sees this page"}, group: "ops", label: "👥 ops", homeText: access.GroupHomeText("ops"),
		uploadRel: "spaces/ops/_assets/a b.png", uploadURL: "/spaces/ops/_assets/a%20b.png", uploadDir: "spaces/ops/_assets",
		linkClass: "wikilink wikilink-group", linkTitle: ` title="Links to a page of @ops: others see plain text"`}
	check("with users", "ops's, a group alice isn't in", cn.PlaceOf("spaces/ops/x"), alice, "spaces/ops", ops)
	check("with users", "everyone's", cn.PlaceOf("notes/x"), alice, "notes", shared)
	check("with users", "a shared list's tasks", cn.OwnerPlace(taskmodel.SharedOwner()), alice, "notes", shared)
	check("with users", "a task's files", place.PlaceOfTask("t1"), alice, "notes", task)
	for _, slug := range []string{"spaces/~/zed/x", "spaces/~/x", "spaces/x", "spaces/Not_A_Group/x", "spaces/~/x", "spaces/~/dev/x",
		"spaces"} {
		check("with users", "no one's: "+slug, cn.PlaceOf(slug), alice, "private", noOne)
	}
	// Where Zonewiki 0.7 kept a user's and a group's pages: the main space's.
	for _, slug := range []string{"private/alice/x", "groups/dev/x", "private"} {
		check("with users", "everyone's: "+slug, cn.PlaceOf(slug), alice, "notes", shared)
	}
	check("with users", "the tasks of what can be no group", cn.OwnerPlace(taskmodel.SpaceOwner("Not_A_Group")), alice, "private", noOne)
	check("with users", "place{}", place.Place{}, alice, "private", noOne)
	check("with users", "place{}, to a visitor", place.Place{}, access.AsUser(store.Visitor), "private", noOne)

	// PlaceAt: a place by its folder exactly as spelled, else no one's.
	for folder, want := range map[string]place.Place{"spaces/~/alice": cn.PlaceOf("spaces/~/alice/x"), "spaces/dev": cn.PlaceOf("spaces/dev/x"),
		"spaces/nobody":  cn.PlaceOf("spaces/nobody/x"), // a group's name, nobody in it: its folder all the same
		"spaces/~/Alice": {}, "Spaces/dev": {}, "spaces/~/zed": {}, "spaces/Not_A_Group": {}, "spaces/dev/x": {}, "private": {},
		"groups": {}, "notes": {}, "": {}, "spaces/../spaces/dev": {}, "spaces/./dev": {}, "_tasks/files/t1": {},
		"spaces/alice":  cn.PlaceOf("spaces/alice/x"), // the group alice's, never the user's
		"private/alice": {}, "groups/dev": {}, "spaces/~/dev": {}, "spaces": {}, "spaces/%7Ealice": {}} {
		p, ok := cn.PlaceAt(folder)
		if p != want || ok != (want != place.Place{}) {
			t.Errorf("PlaceAt(%q) = %+v, %v; want %+v", folder, p, ok, want)
		}
	}
	// GroupPlace: a group's place by the group's name, never a user's folder.
	for name, want := range map[string]place.Place{"dev": cn.PlaceOf("spaces/dev/x"), "nobody": cn.PlaceOf("spaces/nobody/x"),
		"alice": cn.PlaceOf("spaces/alice/x"), "~alice": {}, "%7Ealice": {}, "~": {}, "Dev": {}, "Not_A_Group": {}, "": {}, "dev/x": {}, "../~alice": {}} {
		if p, ok := cn.GroupPlace(name); p != want || ok != (want != place.Place{}) {
			t.Errorf("GroupPlace(%q) = %+v, %v; want %+v", name, p, ok, want)
		}
	}
}

// A private space's place keeps its pages, home and uploads in its own
// folder in its user's, and an address names it by the personal space's
// name and its own (~alice/journal), both ways; its user is the personal
// space's, its lists its own. PlaceAt knows no private space's folder that PlaceOf
// doesn't find (none without the space's file).
func TestAPrivateSpacesPlaceIsItsFolder(t *testing.T) {
	t.Parallel()
	cn := testShared(t, nil)
	withGroups(t, cn, nil, "alice", "bob")
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	uploads, _ := place.OneStore.Uploads(journal)
	folder, _ := place.OneStore.Folder(journal)
	address, _ := journal.AddressFolder()
	got := []string{folder, place.OneStore.Home(journal), uploads, address, pagefiles.UploadRel(place.OneStore, journal, "a b.png"),
		pagefiles.UploadURL(journal, "a b.png"), cn.UploadDir(journal), journal.User(), journal.Author(), journal.ListsOwner().String()}
	want := []string{"spaces/~/alice/journal", "spaces/~/alice/journal/index", "spaces/~/alice/journal/_assets", "spaces/~alice/journal",
		"spaces/~/alice/journal/_assets/a b.png", "/spaces/~alice/journal/_assets/a%20b.png",
		filepath.Join(cn.Cfg.Data, "spaces/~/alice/journal/_assets"), "alice", "alice", "alice/journal"}
	if !slices.Equal(got, want) {
		t.Errorf("alice's journal:\n got %q\nwant %q", got, want)
	}
	if f, ok := place.OneStore.AddressedFolder("~alice/journal"); !ok || f != folder {
		t.Errorf("AddressedFolder(~alice/journal) = %q, want its folder", f)
	}
	if p, ok := cn.PlaceAt(folder); ok || p != (place.Place{}) || cn.PlaceOf(folder+"/x") != (place.Place{Kind: place.OfUser, Name: "alice"}) {
		t.Errorf("PlaceAt(%q) = %+v, %v: a folder PlaceOf finds as the personal space's is no place's folder", folder, p, ok)
	}
}
