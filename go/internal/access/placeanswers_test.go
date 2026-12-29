package access

import (
	"slices"
	"testing"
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
	ac := testAccess(t, nil)
	privateLink := [2]string{"wikilink wikilink-private", ` title="Links to a private page: others see plain text"`}
	shared := placeAnswers{from: "private", listsOwner: taskmodel.SharedOwner(), home: "main/index", uploads: "main/_assets", who: "everyone who uses this wiki",
		opens: "everyone who uses the wiki can open it", name: textsearch.PlaceMain, homeText: "# Home\n\n",
		uploadRel: "main/_assets/a b.png", uploadURL: "/_assets/a%20b.png", kept: "main/_assets",
		linkClass: privateLink[0], linkTitle: privateLink[1]}
	task := placeAnswers{from: "private", listsOwner: taskmodel.SharedOwner(), who: "nobody", opens: "the task's: who sees the task can open it",
		homeText: "# Home\n\n", uploadURL: "/_tasks/files/t1/_assets/a%20b.png",
		kept: "main/_tasks/files/t1/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	noOne := placeAnswers{from: "private", listsOwner: taskmodel.SharedOwner(), who: "nobody", opens: "no one can open it", homeText: "# Home\n\n",
		linkClass: privateLink[0], linkTitle: privateLink[1]}
	check := func(when, what string, p place.Place, user Asker, dir string, want placeAnswers) {
		t.Helper()
		if want.label == "" {
			want.label = dir
		}
		if got := answersOf(ac, p, user, dir); got != want {
			t.Errorf("%s, %s:\n got %+v\nwant %+v", when, what, got, want)
		}
	}

	// Not named yet: main/ the main space, a task's files and the place nobody named as ever.
	alice := AsUser("alice")
	check("not named yet", "main/notes/x", ac.PlaceOf("main/notes/x"), alice, "main/notes", shared)
	check("not named yet", "a task's files", place.PlaceOfTask("t1", taskmodel.SharedOwner()), alice, "main/notes", task)
	check("not named yet", "place{}", place.Place{}, alice, "main/notes", noOne)
	for _, slug := range []string{"~/alice/home/x", "~/zed/home/x"} {
		check("not named yet", slug, ac.PlaceOf(slug), alice, "main/notes", noOne)
	}

	withGroups(t, ac, nil, "alice:dev", "bob:ops", "dana:dev")
	own := placeAnswers{personal: true, author: "alice", listsOwner: taskmodel.UserOwner("alice"), from: "private", home: "~/alice/home/index",
		uploads: "~/alice/home/_assets", who: "only alice", opens: "private: only alice can open it", name: textsearch.PlacePrivate,
		icon: "private", mark: [2]string{"🔒", "Private: only you see this page"}, private: true, label: "Private/notes",
		crumb: Crumb{Label: "Private", Sign: "private"}, homeText: PrivateHomeText("Private"), uploadRel: "~/alice/home/_assets/a b.png",
		uploadURL: "/spaces/~alice/_assets/a%20b.png", kept: "~/alice/home/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	check("with users", "alice's own", ac.PlaceOf("~/alice/home/x"), alice, "~/alice/home/notes", own)
	check("with users", "alice's tasks", ac.OwnerPlace(taskmodel.UserOwner("alice")), alice, "~/alice/home/notes", own)
	bobs := placeAnswers{personal: true, author: "bob", listsOwner: taskmodel.UserOwner("bob"), from: "private", home: "~/bob/home/index",
		uploads: "~/bob/home/_assets", who: "only bob", opens: "private: only bob can open it", name: textsearch.PlacePrivate,
		icon: "private", mark: [2]string{"🔒", "Private: only you see this page"}, private: true, label: "Private/notes",
		homeText: PrivateHomeText("Private"), uploadRel: "~/bob/home/_assets/a b.png", uploadURL: "/spaces/~bob/_assets/a%20b.png",
		kept: "~/bob/home/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	check("with users", "bob's, to alice", ac.PlaceOf("~/bob/home/x"), alice, "~/bob/home/notes", bobs)
	check("with users", "alice's own, to a connection without it", ac.PlaceOf("~/alice/home/x"), Asker{Name: "alice", NoPrivate: true},
		"~/alice/home/notes", func() placeAnswers { a := own; a.crumb = Crumb{}; return a }())
	dev := placeAnswers{forMembers: true, listsOwner: taskmodel.SpaceOwner("dev"), from: "group:dev", home: "dev/index", uploads: "dev/_assets", indexName: "dev",
		who: "@dev (alice, dana)", opens: "the group's: only who is in @dev can open it", name: "dev", icon: "people",
		mark: [2]string{"👥", "dev: alice and dana see this page"}, group: "dev", label: "dev/specs",
		crumb: Crumb{Label: "dev", Sign: "people"}, homeText: GroupHomeText("dev"), uploadRel: "dev/_assets/a b.png",
		uploadURL: "/spaces/dev/_assets/a%20b.png", kept: "dev/_assets",
		linkClass: "wikilink wikilink-group", linkTitle: ` title="Links to a page of @dev: others see plain text"`}
	check("with users", "dev's, alice's group", ac.PlaceOf("dev/x"), alice, "dev/specs", dev)
	check("with users", "dev's tasks", ac.OwnerPlace(taskmodel.SpaceOwner("dev")), alice, "dev/specs", dev)
	check("with users", "dev's, to a connection given only ops", ac.PlaceOf("dev/x"), alice.WithSpaces([]string{"main", "ops"}),
		"dev/specs", func() placeAnswers { a := dev; a.crumb = Crumb{}; return a }())
	ops := placeAnswers{forMembers: true, listsOwner: taskmodel.SpaceOwner("ops"), from: "group:ops", home: "ops/index", uploads: "ops/_assets", indexName: "ops",
		who: "@ops (bob)", opens: "the group's: only who is in @ops can open it", name: "ops", icon: "people",
		mark: [2]string{"👥", "ops: bob sees this page"}, group: "ops", label: "ops", homeText: GroupHomeText("ops"),
		uploadRel: "ops/_assets/a b.png", uploadURL: "/spaces/ops/_assets/a%20b.png", kept: "ops/_assets",
		linkClass: "wikilink wikilink-group", linkTitle: ` title="Links to a page of @ops: others see plain text"`}
	check("with users", "ops's, a group alice isn't in", ac.PlaceOf("ops/x"), alice, "ops", ops)
	check("with users", "everyone's", ac.PlaceOf("main/notes/x"), alice, "main/notes", shared)
	check("with users", "a shared list's tasks", ac.OwnerPlace(taskmodel.SharedOwner()), alice, "main/notes", shared)
	check("with users", "a task's files", place.PlaceOfTask("t1", taskmodel.SharedOwner()), alice, "main/notes", task)
	for _, slug := range []string{"~/zed/home/x", "~/alice/x", "~/alice/nospace/x", "~/x", "x", "Not_A_Group/x", "~", "main", "dev",
		"spaces/dev/x", "private/alice/x"} { // the old layouts' folders too: no space's
		check("with users", "no one's: "+slug, ac.PlaceOf(slug), alice, "private", noOne)
	}
	check("with users", "the tasks of what can be no group", ac.OwnerPlace(taskmodel.SpaceOwner("Not_A_Group")), alice, "private", noOne)
	check("with users", "place{}", place.Place{}, alice, "private", noOne)
	check("with users", "place{}, to a visitor", place.Place{}, AsUser(store.Visitor), "private", noOne)

	// PlaceAt: a place by its folder exactly as spelled, else no one's.
	for folder, want := range map[string]place.Place{"~/alice/home": ac.PlaceOf("~/alice/home/x"), "dev": ac.PlaceOf("dev/x"), "main": {},
		"nobody":       ac.PlaceOf("nobody/x"), // a group's name, nobody in it: its folder all the same
		"~/Alice/home": {}, "~/alice/Home": {}, "Dev": {}, "Main": {}, "~/zed/home": {}, "Not_A_Group": {}, "dev/x": {}, "~/alice": {},
		"main/notes": {}, "": {}, "../dev": {}, "./dev": {}, "main/_tasks/files/t1": {}, "~/alice/nospace": {},
		"alice": ac.PlaceOf("alice/x"), // the group alice's, never the user's
		"~":     {}, "~/dev/home": {}, "%7Ealice": {}, "~alice": {}, "spaces/dev": {}, "private/alice": {}} {
		p, ok := ac.PlaceAt(folder)
		if p != want || ok != (want != place.Place{}) {
			t.Errorf("PlaceAt(%q) = %+v, %v; want %+v", folder, p, ok, want)
		}
	}
	// GroupPlace: a group's place by the group's name, never a user's folder.
	for name, want := range map[string]place.Place{"dev": ac.PlaceOf("dev/x"), "nobody": ac.PlaceOf("nobody/x"),
		"alice": ac.PlaceOf("alice/x"), "~alice": {}, "%7Ealice": {}, "~": {}, "Dev": {}, "Not_A_Group": {}, "": {}, "dev/x": {}, "../~alice": {}} {
		if p, ok := ac.GroupPlace(name); p != want || ok != (want != place.Place{}) {
			t.Errorf("GroupPlace(%q) = %+v, %v; want %+v", name, p, ok, want)
		}
	}

	// With a title alice's own is said by it, and is where and what it was.
	writeSpace(t, ac, "~alice/home", "title = Diary\n")
	own.mark[1], own.label, own.crumb.Label, own.homeText = "Diary: only you see this page", "Diary/notes", "Diary", PrivateHomeText("Diary")
	check("titled", "alice's own", ac.PlaceOf("~/alice/home/x"), alice, "~/alice/home/notes", own)
	check("titled", "alice's tasks", ac.OwnerPlace(taskmodel.UserOwner("alice")), alice, "~/alice/home/notes", own)
	own.crumb = Crumb{}
	for name, who := range map[string]Asker{"bob": AsUser("bob"), "a connection without it": {Name: "alice", NoPrivate: true}} {
		check("titled", "alice's own, to "+name, ac.PlaceOf("~/alice/home/x"), who, "~/alice/home/notes", own)
		if got := ac.PageMark("~/alice/home/x", who); got != (Mark{}) {
			t.Errorf("the mark of alice's page, to %s: %+v", name, got)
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
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice", "bob")
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	uploads, _ := journal.Uploads()
	folder, _ := journal.Folder()
	address, _ := journal.AddressFolder()
	kept, _ := ac.KeptFolder(journal)
	got := []string{folder, journal.Home(), uploads, address, pagefiles.UploadRel(journal, "a b.png"),
		pagefiles.UploadURL(journal, "a b.png"), kept, journal.User(), journal.Author(), journal.ListsOwner().String()}
	want := []string{"~/alice/journal", "~/alice/journal/index", "~/alice/journal/_assets", "spaces/~alice/journal",
		"~/alice/journal/_assets/a b.png", "/spaces/~alice/journal/_assets/a%20b.png",
		"~/alice/journal/_assets", "alice", "alice", "alice/journal"}
	if !slices.Equal(got, want) {
		t.Errorf("alice's journal:\n got %q\nwant %q", got, want)
	}
	if f, ok := place.AddressedFolder("~alice/journal"); !ok || f != folder {
		t.Errorf("AddressedFolder(~alice/journal) = %q, want its folder", f)
	}
	if p, ok := ac.PlaceAt(folder); ok || p != (place.Place{}) || ac.PlaceOf(folder+"/x") != (place.Place{}) {
		t.Errorf("PlaceAt(%q) = %+v, %v: a folder without its space's file is no place's", folder, p, ok)
	}
}

// placeAnswers: what a place answers, each question of place in place.go,
// membership.go and access.go
// that code outside the access code asks, every function of placewords.go
// that takes a place (PageSeenBy and PageMark, which take a slug, are
// TestWhoSeesAPageInWords'), and the uploads' paths, for one asker where
// the answer is theirs (PlaceCrumb).
type placeAnswers struct {
	personal, forMembers   bool
	author                 string
	listsOwner             Owner
	from                   string // NewFrom
	home                   string
	uploads                string // "": it keeps none
	indexName              string
	who, opens, name, icon string
	mark                   [2]string
	private                bool // MarkedAs
	group                  string
	linkClass, linkTitle   string
	label                  string // FolderLabel of the folder dir
	crumb                  Crumb  // PlaceCrumb's; Label "": none
	homeText               string
	uploadRel, uploadURL   string
	kept                   string // KeptFolder: its uploads' folder, a task's files'
}

// answersOf: what p answers user, its label that of the folder dir.
func answersOf(ac *Access, p place.Place, user Asker, dir string) placeAnswers {
	a := placeAnswers{personal: p.Personal(), forMembers: p.ForMembers(), author: p.Author(), listsOwner: p.ListsOwner(),
		from: NewFrom(p), home: p.Home(), indexName: p.IndexName(), who: ac.PlaceWho(p).String(), opens: ac.WhoOpens(p, AsUser("alice")),
		name: PlaceName(p), icon: PlaceSign(p), label: ac.FolderLabel(p, dir, user), homeText: ac.HomeText(p),
		uploadRel: pagefiles.UploadRel(p, "a b.png"), uploadURL: pagefiles.UploadURL(p, "a b.png")}
	if folder, ok := p.Uploads(); ok {
		a.uploads = folder
	}
	a.mark[0], a.mark[1] = ac.PlaceMark(p)
	a.private, a.group, _ = MarkedAs(p)
	a.linkClass, a.linkTitle = LinkMark(p)
	if c, ok := ac.PlaceCrumb(p, user); ok {
		a.crumb = c
	}
	if folder, ok := ac.KeptFolder(p); ok {
		a.kept = folder
	}
	return a
}
