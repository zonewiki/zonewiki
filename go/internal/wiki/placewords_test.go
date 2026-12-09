package wiki

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/textsearch"
)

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
	uploadDir              string // relative to the wiki
}

func answersOf(wk *Wiki, p Place, user Asker, dir string) placeAnswers {
	a := placeAnswers{personal: p.Personal(), forMembers: p.ForMembers(), author: p.Author(), listsOwner: p.ListsOwner(),
		from: NewFrom(p), home: p.Home(), indexName: p.IndexName(), who: wk.PlaceWho(p).String(), opens: wk.WhoOpens(p),
		name: PlaceName(p), icon: PlaceIcon(p), label: wk.FolderLabel(p, dir), homeText: HomeText(p),
		uploadRel: pagefiles.UploadRel(p, "a b.png"), uploadURL: pagefiles.UploadURL(p, "a b.png")}
	if folder, ok := p.Uploads(); ok {
		a.uploads = folder
	}
	a.mark[0], a.mark[1] = wk.placeMark(p)
	a.private, a.group, _ = MarkedAs(p)
	a.linkClass, a.linkTitle = LinkMark(p)
	if c, ok := wk.PlaceCrumb(p, user); ok {
		a.crumb = c
	}
	if d := wk.uploadDir(p); d != "" {
		rel, _ := filepath.Rel(wk.Cfg.Data, d)
		a.uploadDir = filepath.ToSlash(rel)
	}
	return a
}

// What a place answers, of each kind of place, with users and without:
// what code outside the access code asks instead of the kind.
func TestWhatAPlaceAnswers(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	privateLink := [2]string{"wikilink wikilink-private", ` title="Links to a private page: others see plain text"`}
	shared := placeAnswers{from: "private", home: "index", uploads: "_assets", who: "everyone who uses this wiki",
		opens: "everyone who uses the wiki can open it", name: textsearch.PlaceMain, homeText: "# Home\n\n",
		uploadRel: "_assets/a b.png", uploadURL: "/_assets/a%20b.png", uploadDir: "_assets",
		linkClass: privateLink[0], linkTitle: privateLink[1]}
	task := placeAnswers{from: "private", uploads: "_tasks/files/t1/_assets", who: "nobody", opens: "the task's: who sees the task can open it",
		homeText: "# Home\n\n", uploadRel: "_tasks/files/t1/_assets/a b.png", uploadURL: "/_tasks/files/t1/_assets/a%20b.png",
		uploadDir: "_tasks/files/t1/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	noOne := placeAnswers{from: "private", who: "nobody", opens: "no one can open it", homeText: "# Home\n\n",
		linkClass: privateLink[0], linkTitle: privateLink[1]}
	check := func(when, what string, p Place, user Asker, dir string, want placeAnswers) {
		t.Helper()
		if want.label == "" {
			want.label = dir
		}
		if got := answersOf(wk, p, user, dir); got != want {
			t.Errorf("%s, %s:\n got %+v\nwant %+v", when, what, got, want)
		}
	}

	// Without users everything is everyone's but a task's files and the place nobody named.
	alice := AsUser("alice")
	for _, slug := range []string{"notes/x", "spaces/~/alice/x", "spaces/dev/x", "spaces/~/zed/x"} {
		check("without users", slug, wk.PlaceOf(slug), alice, "notes", shared)
	}
	check("without users", "a shared list's tasks", wk.OwnerPlace("alice"), alice, "notes", shared)
	check("without users", "a task's files", place.PlaceOfTask("t1"), alice, "notes", task)
	check("without users", "place{}", Place{}, alice, "notes", noOne)
	for _, folder := range []string{"spaces/~/alice", "spaces/dev", "notes", ""} {
		if p, ok := wk.PlaceAt(folder); ok || p != (Place{}) {
			t.Errorf("without users, PlaceAt(%q) = %+v, %v", folder, p, ok)
		}
	}

	withGroups(t, wk, nil, "alice:dev", "bob:ops", "dana:dev")
	own := placeAnswers{personal: true, author: "alice", listsOwner: "alice", from: "private", home: "spaces/~/alice/index",
		uploads: "spaces/~/alice/_assets", who: "only alice", opens: "private: only alice can open it", name: textsearch.PlacePrivate,
		icon: "🔒", mark: [2]string{"🔒", "Private: only you see this page"}, private: true, label: "🔒 Private/notes",
		crumb: Crumb{Label: "🔒 Private"}, homeText: PrivateHomeText, uploadRel: "spaces/~/alice/_assets/a b.png",
		uploadURL: "/spaces/~alice/_assets/a%20b.png", uploadDir: "spaces/~/alice/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	check("with users", "alice's own", wk.PlaceOf("spaces/~/alice/x"), alice, "spaces/~/alice/notes", own)
	check("with users", "alice's tasks", wk.OwnerPlace("alice"), alice, "spaces/~/alice/notes", own)
	bobs := placeAnswers{personal: true, author: "bob", listsOwner: "bob", from: "private", home: "spaces/~/bob/index",
		uploads: "spaces/~/bob/_assets", who: "only bob", opens: "private: only bob can open it", name: textsearch.PlacePrivate,
		icon: "🔒", mark: [2]string{"🔒", "Private: only you see this page"}, private: true, label: "🔒 Private/notes",
		homeText: PrivateHomeText, uploadRel: "spaces/~/bob/_assets/a b.png", uploadURL: "/spaces/~bob/_assets/a%20b.png",
		uploadDir: "spaces/~/bob/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	check("with users", "bob's, to alice", wk.PlaceOf("spaces/~/bob/x"), alice, "spaces/~/bob/notes", bobs)
	check("with users", "alice's own, to a connection without it", wk.PlaceOf("spaces/~/alice/x"), Asker{Name: "alice", NoPrivate: true},
		"spaces/~/alice/notes", func() placeAnswers { a := own; a.crumb = Crumb{}; return a }())
	dev := placeAnswers{forMembers: true, listsOwner: "@dev", from: "group:dev", home: "spaces/dev/index", uploads: "spaces/dev/_assets", indexName: "dev",
		who: "@dev (alice, dana)", opens: "the group's: only who is in @dev can open it", name: "dev", icon: "👥",
		mark: [2]string{"👥", "dev: alice and dana see this page"}, group: "dev", label: "👥 dev/specs",
		crumb: Crumb{Label: "👥 dev"}, homeText: GroupHomeText("dev"), uploadRel: "spaces/dev/_assets/a b.png",
		uploadURL: "/spaces/dev/_assets/a%20b.png", uploadDir: "spaces/dev/_assets",
		linkClass: "wikilink wikilink-group", linkTitle: ` title="Links to a page of @dev: others see plain text"`}
	check("with users", "dev's, alice's group", wk.PlaceOf("spaces/dev/x"), alice, "spaces/dev/specs", dev)
	check("with users", "dev's tasks", wk.OwnerPlace("@dev"), alice, "spaces/dev/specs", dev)
	check("with users", "dev's, to a connection given only ops", wk.PlaceOf("spaces/dev/x"), alice.WithSpaces([]string{"main", "ops"}),
		"spaces/dev/specs", func() placeAnswers { a := dev; a.crumb = Crumb{}; return a }())
	ops := placeAnswers{forMembers: true, listsOwner: "@ops", from: "group:ops", home: "spaces/ops/index", uploads: "spaces/ops/_assets", indexName: "ops",
		who: "@ops (bob)", opens: "the group's: only who is in @ops can open it", name: "ops", icon: "👥",
		mark: [2]string{"👥", "ops: bob sees this page"}, group: "ops", label: "👥 ops", homeText: GroupHomeText("ops"),
		uploadRel: "spaces/ops/_assets/a b.png", uploadURL: "/spaces/ops/_assets/a%20b.png", uploadDir: "spaces/ops/_assets",
		linkClass: "wikilink wikilink-group", linkTitle: ` title="Links to a page of @ops: others see plain text"`}
	check("with users", "ops's, a group alice isn't in", wk.PlaceOf("spaces/ops/x"), alice, "spaces/ops", ops)
	check("with users", "everyone's", wk.PlaceOf("notes/x"), alice, "notes", shared)
	check("with users", "a shared list's tasks", wk.OwnerPlace(""), alice, "notes", shared)
	check("with users", "a task's files", place.PlaceOfTask("t1"), alice, "notes", task)
	for _, slug := range []string{"spaces/~/zed/x", "spaces/~/x", "spaces/x", "spaces/Not_A_Group/x", "spaces/~/x", "spaces/~/dev/x",
		"private/alice/x", "groups/dev/x", "private", "spaces"} {
		check("with users", "no one's: "+slug, wk.PlaceOf(slug), alice, "private", noOne)
	}
	check("with users", "the tasks of what can be no group", wk.OwnerPlace("@Not_A_Group"), alice, "private", noOne)
	check("with users", "place{}", Place{}, alice, "private", noOne)
	check("with users", "place{}, to a visitor", Place{}, AsUser(store.Visitor), "private", noOne)

	// PlaceAt: a place by its folder exactly as spelled, else no one's.
	for folder, want := range map[string]Place{"spaces/~/alice": wk.PlaceOf("spaces/~/alice/x"), "spaces/dev": wk.PlaceOf("spaces/dev/x"),
		"spaces/nobody":  wk.PlaceOf("spaces/nobody/x"), // a group's name, nobody in it: its folder all the same
		"spaces/~/Alice": {}, "Spaces/dev": {}, "spaces/~/zed": {}, "spaces/Not_A_Group": {}, "spaces/dev/x": {}, "private": {},
		"groups": {}, "notes": {}, "": {}, "spaces/../spaces/dev": {}, "spaces/./dev": {}, "_tasks/files/t1": {},
		"spaces/alice":  wk.PlaceOf("spaces/alice/x"), // the group alice's, never the user's
		"private/alice": {}, "groups/dev": {}, "spaces/~/dev": {}, "spaces": {}, "spaces/%7Ealice": {}} {
		p, ok := wk.PlaceAt(folder)
		if p != want || ok != (want != Place{}) {
			t.Errorf("PlaceAt(%q) = %+v, %v; want %+v", folder, p, ok, want)
		}
	}
	// GroupPlace: a group's place by the group's name, never a user's folder.
	for name, want := range map[string]Place{"dev": wk.PlaceOf("spaces/dev/x"), "nobody": wk.PlaceOf("spaces/nobody/x"),
		"alice": wk.PlaceOf("spaces/alice/x"), "~alice": {}, "%7Ealice": {}, "~": {}, "Dev": {}, "Not_A_Group": {}, "": {}, "dev/x": {}, "../~alice": {}} {
		if p, ok := wk.GroupPlace(name); p != want || ok != (want != Place{}) {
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
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice", "bob")
	journal := Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	uploads, _ := journal.Uploads()
	got := []string{journal.Folder(), journal.Home(), uploads, journal.AddressFolder(), pagefiles.UploadRel(journal, "a b.png"),
		pagefiles.UploadURL(journal, "a b.png"), wk.uploadDir(journal), journal.User(), journal.Author(), string(journal.ListsOwner())}
	want := []string{"spaces/~/alice/journal", "spaces/~/alice/journal/index", "spaces/~/alice/journal/_assets", "spaces/~alice/journal",
		"spaces/~/alice/journal/_assets/a b.png", "/spaces/~alice/journal/_assets/a%20b.png",
		filepath.Join(wk.Cfg.Data, "spaces/~/alice/journal/_assets"), "alice", "alice", "alice/journal"}
	if !slices.Equal(got, want) {
		t.Errorf("alice's journal:\n got %q\nwant %q", got, want)
	}
	if f := place.AddressedFolder("~alice/journal"); f != journal.Folder() {
		t.Errorf("AddressedFolder(~alice/journal) = %q, want its folder", f)
	}
	if a := place.FolderAddress(journal.Folder() + "/_assets/x.png"); a != journal.AddressFolder()+"/_assets/x.png" {
		t.Errorf("FolderAddress of an upload of the journal = %q", a)
	}
	if p, ok := wk.PlaceAt(journal.Folder()); ok || p != (Place{}) || wk.PlaceOf(journal.Folder()+"/x") != (Place{Kind: place.OfUser, Name: "alice"}) {
		t.Errorf("PlaceAt(%q) = %+v, %v: a folder PlaceOf finds as the personal space's is no place's folder", journal.Folder(), p, ok)
	}
}

// What every reader of a place sees of the tasks a page there names
// (tasksEveryReaderSees, for the search index): a private page's
// user's own alone, never by way of a space, the main space neither (a
// connection of theirs may be given their private place alone); a page of
// the main space the shared ones; a made space's none (a connection given
// it alone may lack the main space); without users all.
func TestWhatEveryReaderOfAPlaceSees(t *testing.T) {
	t.Parallel()
	slugs := []string{"notes/x", "spaces/~/alice/x", "Spaces/~/Alice/x", "spaces/~/bob/x", "spaces/~/zed/x", "spaces/~/x",
		"spaces/dev/x", "spaces/ops/x", "spaces/nobody/x", "spaces/Not_A_Group/x"}
	seen := func(wk *Wiki, slug string, tasks []*Task) []string {
		refs := make([]string, 0, 2*len(tasks)+1)
		for _, task := range tasks {
			refs = append(refs, task.ID, task.ID[:8])
		}
		got := []string{}
		for ref, task := range wk.tasksEveryReaderSees(wk.PlaceOf(slug), append(refs, "ffffffffffff")) {
			if task == nil {
				continue // what it names isn't seen, or isn't there
			}
			got = append(got, task.Title+" by "+map[bool]string{true: "id", false: "start"}[len(ref) > 8])
		}
		slices.Sort(got)
		return got
	}

	t.Run("without users", func(t *testing.T) {
		wk := testWiki(t, nil)
		tasks := []*Task{newTestTask(t, wk, "alice", "A task", false), newTestTask(t, wk, "bob", "Another", false)}
		for _, slug := range slugs {
			if got, want := seen(wk, slug, tasks), []string{"A task by id", "A task by start", "Another by id", "Another by start"}; !slices.Equal(got, want) {
				t.Errorf("%s: %v, want %v", slug, got, want)
			}
		}
	})
	t.Run("with users", func(t *testing.T) {
		wk := testWiki(t, nil)
		withGroups(t, wk, nil, "alice:dev", "bob:ops", "carol:dev")
		devList, err := wk.CreateListOp(AsUser("alice"), "devwork", false, false, "dev", "")
		if err != nil {
			t.Fatal(err)
		}
		opsList, err := wk.CreateListOp(AsUser("bob"), "opswork", false, false, "ops", "")
		if err != nil {
			t.Fatal(err)
		}
		tasks := []*Task{newTestTask(t, wk, "alice", "Shared", false), newTestTask(t, wk, "alice", "Alice's", true),
			newTestTask(t, wk, "bob", "Bob's", true), newTestTask(t, wk, "alice", "Dev's", false, "list", devList),
			newTestTask(t, wk, "bob", "Ops's", false, "list", opsList)}
		alices := []string{"Alice's by id", "Alice's by start"}
		want := map[string][]string{"notes/x": {"Shared by id", "Shared by start"}, "spaces/~/alice/x": alices, "Spaces/~/Alice/x": alices,
			"spaces/~/bob/x": {"Bob's by id", "Bob's by start"}}
		for _, when := range []string{"alice in dev", "alice in no group"} {
			if when == "alice in no group" {
				withGroups(t, wk, nil, "alice", "bob:ops", "carol:dev")
			}
			for _, slug := range slugs {
				w := want[slug]
				if w == nil {
					w = []string{}
				}
				if got := seen(wk, slug, tasks); !slices.Equal(got, w) {
					t.Errorf("%s, %s: %v, want %v", when, slug, got, w)
				}
			}
		}
	})
}

// The three answers of what every reader of a place sees of the tasks a
// page there names (tasksEveryReaderSees), pinned case by case as they were
// before access kept only who asks (EveryReaderAsk) and the tasks the rest:
// a personal place its user's own private tasks, asked as that user given no
// space (not the shared task, not their group's list's); the main space and
// the guide the shared task alone, while every reader there is in the main
// space, and the guide none once the main space is narrowed; any other place
// (a made space, no one's) none.
func TestTasksEveryReaderSeesByPlaceKind(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:dev", "bob:ops", "dana:admins")
	devList, err := wk.CreateListOp(AsUser("alice"), "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	tasks := []*Task{newTestTask(t, wk, "alice", "Shared", false), newTestTask(t, wk, "alice", "Alice's", true),
		newTestTask(t, wk, "bob", "Bob's", true), newTestTask(t, wk, "alice", "Dev's", false, "list", devList)}
	refs := []string{}
	for _, task := range tasks {
		refs = append(refs, task.ID)
	}
	seen := func(slug string) string {
		got := []string{}
		for _, task := range wk.tasksEveryReaderSees(wk.PlaceOf(slug), refs) {
			if task != nil {
				got = append(got, task.Title)
			}
		}
		slices.Sort(got)
		return strings.Join(got, "|")
	}
	if !wk.PlaceOf("wiki-guide").WikiGuide() {
		t.Fatal("wiki-guide is not the guide's place")
	}
	for _, c := range []struct{ when, slug, want string }{
		{"open", "spaces/~/alice/x", "Alice's"},
		{"open", "spaces/~/bob/x", "Bob's"},
		{"open", "notes/x", "Shared"},
		{"open", "wiki-guide", "Shared"},
		{"open", "spaces/dev/x", ""},
		{"open", "spaces/nobody/x", ""},
		{"narrowed", "spaces/~/alice/x", "Alice's"},
		{"narrowed", "notes/x", "Shared"},
		{"narrowed", "wiki-guide", ""},
		{"narrowed", "spaces/dev/x", ""},
	} {
		if c.when == "narrowed" && wk.Within(wk.PlaceOf("wiki-guide"), place.Everyone()) {
			writeSpace(t, wk, place.MainSpaceFile, "members = @dev, admins:owns\n")
		}
		if got := seen(c.slug); got != c.want {
			t.Errorf("%s, %s: %q, want %q", c.when, c.slug, got, c.want)
		}
	}
}

// The private spaces a user has (PrivatePlaces): the personal space first,
// as one, for the user it is; none for a visitor, a connection not given
// Private, or a wiki without users. A private space is called as the
// personal one is (privateTitle): Private, another by its name, in its
// mark, its crumb and its folder's label alike.
func TestPrivatePlacesAndTheirTitle(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	if got := wk.PrivatePlaces(AsUser("alice")); got != nil {
		t.Errorf("without users: %+v, want none", got)
	}
	withGroups(t, wk, nil, "alice", "bob")
	personal := Place{Kind: place.OfUser, Name: "alice"}
	for _, c := range []struct {
		who  Asker
		want []Place
	}{
		{AsUser("alice"), []Place{personal}},
		{AsUser(store.Visitor), nil},
		{Asker{Name: "alice", NoPrivate: true}, nil},
	} {
		if got := wk.PrivatePlaces(c.who); !slices.Equal(got, c.want) {
			t.Errorf("PrivatePlaces(%+v) = %+v, want %+v", c.who, got, c.want)
		}
	}
	journal := Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	for p, want := range map[Place][]string{
		personal: {"Private", "Private: only you see this page", "🔒 Private", "🔒 Private/notes"},
		journal:  {"journal", "journal: only you see this page", "🔒 journal", "🔒 journal/notes"},
	} {
		_, mark := wk.placeMark(p)
		crumb, _ := wk.PlaceCrumb(p, AsUser("alice"))
		if got := []string{wk.SpaceTitle(p), mark, crumb.Label, wk.FolderLabel(p, p.Folder()+"/notes")}; !slices.Equal(got, want) {
			t.Errorf("%+v said as %q, want %q", p, got, want)
		}
	}
}
