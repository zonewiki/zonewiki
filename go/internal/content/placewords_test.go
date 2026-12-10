package content

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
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
	listsOwner             access.Owner
	from                   string // access.NewFrom
	home                   string
	uploads                string // "": it keeps none
	indexName              string
	who, opens, name, icon string
	mark                   [2]string
	private                bool // access.MarkedAs
	group                  string
	linkClass, linkTitle   string
	label                  string       // FolderLabel of the folder dir
	crumb                  access.Crumb // PlaceCrumb's; Label "": none
	homeText               string
	uploadRel, uploadURL   string
	uploadDir              string // relative to the wiki
}

func answersOf(cn *Content, p place.Place, user access.Asker, dir string) placeAnswers {
	a := placeAnswers{personal: p.Personal(), forMembers: p.ForMembers(), author: p.Author(), listsOwner: p.ListsOwner(),
		from: access.NewFrom(p), home: p.Home(), indexName: p.IndexName(), who: cn.PlaceWho(p).String(), opens: cn.WhoOpens(p),
		name: access.PlaceName(p), icon: access.PlaceIcon(p), label: cn.FolderLabel(p, dir), homeText: access.HomeText(p),
		uploadRel: pagefiles.UploadRel(p, "a b.png"), uploadURL: pagefiles.UploadURL(p, "a b.png")}
	if folder, ok := p.Uploads(); ok {
		a.uploads = folder
	}
	a.mark[0], a.mark[1] = cn.PlaceMark(p)
	a.private, a.group, _ = access.MarkedAs(p)
	a.linkClass, a.linkTitle = access.LinkMark(p)
	if c, ok := cn.PlaceCrumb(p, user); ok {
		a.crumb = c
	}
	if d := cn.uploadDir(p); d != "" {
		rel, _ := filepath.Rel(cn.Cfg.Data, d)
		a.uploadDir = filepath.ToSlash(rel)
	}
	return a
}

// What a place answers, of each kind of place, with users and without:
// what code outside the access code asks instead of the kind.
func TestWhatAPlaceAnswers(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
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
	check := func(when, what string, p place.Place, user access.Asker, dir string, want placeAnswers) {
		t.Helper()
		if want.label == "" {
			want.label = dir
		}
		if got := answersOf(cn, p, user, dir); got != want {
			t.Errorf("%s, %s:\n got %+v\nwant %+v", when, what, got, want)
		}
	}

	// Without users everything is everyone's but a task's files and the place nobody named.
	alice := access.AsUser("alice")
	for _, slug := range []string{"notes/x", "spaces/~/alice/x", "spaces/dev/x", "spaces/~/zed/x"} {
		check("without users", slug, cn.PlaceOf(slug), alice, "notes", shared)
	}
	check("without users", "a shared list's tasks", cn.OwnerPlace("alice"), alice, "notes", shared)
	check("without users", "a task's files", place.PlaceOfTask("t1"), alice, "notes", task)
	check("without users", "place{}", place.Place{}, alice, "notes", noOne)
	for _, folder := range []string{"spaces/~/alice", "spaces/dev", "notes", ""} {
		if p, ok := cn.PlaceAt(folder); ok || p != (place.Place{}) {
			t.Errorf("without users, PlaceAt(%q) = %+v, %v", folder, p, ok)
		}
	}

	withGroups(t, cn, nil, "alice:dev", "bob:ops", "dana:dev")
	own := placeAnswers{personal: true, author: "alice", listsOwner: "alice", from: "private", home: "spaces/~/alice/index",
		uploads: "spaces/~/alice/_assets", who: "only alice", opens: "private: only alice can open it", name: textsearch.PlacePrivate,
		icon: "🔒", mark: [2]string{"🔒", "Private: only you see this page"}, private: true, label: "🔒 Private/notes",
		crumb: access.Crumb{Label: "🔒 Private"}, homeText: access.PrivateHomeText, uploadRel: "spaces/~/alice/_assets/a b.png",
		uploadURL: "/spaces/~alice/_assets/a%20b.png", uploadDir: "spaces/~/alice/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	check("with users", "alice's own", cn.PlaceOf("spaces/~/alice/x"), alice, "spaces/~/alice/notes", own)
	check("with users", "alice's tasks", cn.OwnerPlace("alice"), alice, "spaces/~/alice/notes", own)
	bobs := placeAnswers{personal: true, author: "bob", listsOwner: "bob", from: "private", home: "spaces/~/bob/index",
		uploads: "spaces/~/bob/_assets", who: "only bob", opens: "private: only bob can open it", name: textsearch.PlacePrivate,
		icon: "🔒", mark: [2]string{"🔒", "Private: only you see this page"}, private: true, label: "🔒 Private/notes",
		homeText: access.PrivateHomeText, uploadRel: "spaces/~/bob/_assets/a b.png", uploadURL: "/spaces/~bob/_assets/a%20b.png",
		uploadDir: "spaces/~/bob/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	check("with users", "bob's, to alice", cn.PlaceOf("spaces/~/bob/x"), alice, "spaces/~/bob/notes", bobs)
	check("with users", "alice's own, to a connection without it", cn.PlaceOf("spaces/~/alice/x"), access.Asker{Name: "alice", NoPrivate: true},
		"spaces/~/alice/notes", func() placeAnswers { a := own; a.crumb = access.Crumb{}; return a }())
	dev := placeAnswers{forMembers: true, listsOwner: "@dev", from: "group:dev", home: "spaces/dev/index", uploads: "spaces/dev/_assets", indexName: "dev",
		who: "@dev (alice, dana)", opens: "the group's: only who is in @dev can open it", name: "dev", icon: "👥",
		mark: [2]string{"👥", "dev: alice and dana see this page"}, group: "dev", label: "👥 dev/specs",
		crumb: access.Crumb{Label: "👥 dev"}, homeText: access.GroupHomeText("dev"), uploadRel: "spaces/dev/_assets/a b.png",
		uploadURL: "/spaces/dev/_assets/a%20b.png", uploadDir: "spaces/dev/_assets",
		linkClass: "wikilink wikilink-group", linkTitle: ` title="Links to a page of @dev: others see plain text"`}
	check("with users", "dev's, alice's group", cn.PlaceOf("spaces/dev/x"), alice, "spaces/dev/specs", dev)
	check("with users", "dev's tasks", cn.OwnerPlace("@dev"), alice, "spaces/dev/specs", dev)
	check("with users", "dev's, to a connection given only ops", cn.PlaceOf("spaces/dev/x"), alice.WithSpaces([]string{"main", "ops"}),
		"spaces/dev/specs", func() placeAnswers { a := dev; a.crumb = access.Crumb{}; return a }())
	ops := placeAnswers{forMembers: true, listsOwner: "@ops", from: "group:ops", home: "spaces/ops/index", uploads: "spaces/ops/_assets", indexName: "ops",
		who: "@ops (bob)", opens: "the group's: only who is in @ops can open it", name: "ops", icon: "👥",
		mark: [2]string{"👥", "ops: bob sees this page"}, group: "ops", label: "👥 ops", homeText: access.GroupHomeText("ops"),
		uploadRel: "spaces/ops/_assets/a b.png", uploadURL: "/spaces/ops/_assets/a%20b.png", uploadDir: "spaces/ops/_assets",
		linkClass: "wikilink wikilink-group", linkTitle: ` title="Links to a page of @ops: others see plain text"`}
	check("with users", "ops's, a group alice isn't in", cn.PlaceOf("spaces/ops/x"), alice, "spaces/ops", ops)
	check("with users", "everyone's", cn.PlaceOf("notes/x"), alice, "notes", shared)
	check("with users", "a shared list's tasks", cn.OwnerPlace(""), alice, "notes", shared)
	check("with users", "a task's files", place.PlaceOfTask("t1"), alice, "notes", task)
	for _, slug := range []string{"spaces/~/zed/x", "spaces/~/x", "spaces/x", "spaces/Not_A_Group/x", "spaces/~/x", "spaces/~/dev/x",
		"spaces"} {
		check("with users", "no one's: "+slug, cn.PlaceOf(slug), alice, "private", noOne)
	}
	// Where Zonewiki 0.7 kept a user's and a group's pages: the main space's.
	for _, slug := range []string{"private/alice/x", "groups/dev/x", "private"} {
		check("with users", "everyone's: "+slug, cn.PlaceOf(slug), alice, "notes", shared)
	}
	check("with users", "the tasks of what can be no group", cn.OwnerPlace("@Not_A_Group"), alice, "private", noOne)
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
	cn := testContent(t, nil)
	withGroups(t, cn, nil, "alice", "bob")
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	uploads, _ := journal.Uploads()
	got := []string{journal.Folder(), journal.Home(), uploads, journal.AddressFolder(), pagefiles.UploadRel(journal, "a b.png"),
		pagefiles.UploadURL(journal, "a b.png"), cn.uploadDir(journal), journal.User(), journal.Author(), string(journal.ListsOwner())}
	want := []string{"spaces/~/alice/journal", "spaces/~/alice/journal/index", "spaces/~/alice/journal/_assets", "spaces/~alice/journal",
		"spaces/~/alice/journal/_assets/a b.png", "/spaces/~alice/journal/_assets/a%20b.png",
		filepath.Join(cn.Cfg.Data, "spaces/~/alice/journal/_assets"), "alice", "alice", "alice/journal"}
	if !slices.Equal(got, want) {
		t.Errorf("alice's journal:\n got %q\nwant %q", got, want)
	}
	if f := place.AddressedFolder("~alice/journal"); f != journal.Folder() {
		t.Errorf("AddressedFolder(~alice/journal) = %q, want its folder", f)
	}
	if p, ok := cn.PlaceAt(journal.Folder()); ok || p != (place.Place{}) || cn.PlaceOf(journal.Folder()+"/x") != (place.Place{Kind: place.OfUser, Name: "alice"}) {
		t.Errorf("PlaceAt(%q) = %+v, %v: a folder PlaceOf finds as the personal space's is no place's folder", journal.Folder(), p, ok)
	}
}

// What every reader of a place sees of the tasks a page there names
// (TasksEveryReaderSees, for the search index): a private page's
// user's own alone, never by way of a space, the main space neither (a
// connection of theirs may be given their private place alone); a page of
// the main space the shared ones; a made space's none (a connection given
// it alone may lack the main space); without users all.
func TestWhatEveryReaderOfAPlaceSees(t *testing.T) {
	t.Parallel()
	slugs := []string{"notes/x", "spaces/~/alice/x", "Spaces/~/Alice/x", "spaces/~/bob/x", "spaces/~/zed/x", "spaces/~/x",
		"spaces/dev/x", "spaces/ops/x", "spaces/nobody/x", "spaces/Not_A_Group/x"}
	seen := func(cn *Content, slug string, tasks []*access.Task) []string {
		refs := make([]string, 0, 2*len(tasks)+1)
		for _, task := range tasks {
			refs = append(refs, task.ID, task.ID[:8])
		}
		got := []string{}
		for ref, task := range cn.TasksEveryReaderSees(cn.PlaceOf(slug), append(refs, "ffffffffffff")) {
			if task == nil {
				continue // what it names isn't seen, or isn't there
			}
			got = append(got, task.Title+" by "+map[bool]string{true: "id", false: "start"}[len(ref) > 8])
		}
		slices.Sort(got)
		return got
	}

	t.Run("without users", func(t *testing.T) {
		cn := testContent(t, nil)
		tasks := []*access.Task{newTestTask(t, cn, "alice", "A task", false), newTestTask(t, cn, "bob", "Another", false)}
		for _, slug := range slugs {
			if got, want := seen(cn, slug, tasks), []string{"A task by id", "A task by start", "Another by id", "Another by start"}; !slices.Equal(got, want) {
				t.Errorf("%s: %v, want %v", slug, got, want)
			}
		}
	})
	t.Run("with users", func(t *testing.T) {
		cn := testContent(t, nil)
		withGroups(t, cn, nil, "alice:dev", "bob:ops", "carol:dev")
		devList, err := cn.CreateListOp(access.AsUser("alice"), "devwork", false, false, "dev", "")
		if err != nil {
			t.Fatal(err)
		}
		opsList, err := cn.CreateListOp(access.AsUser("bob"), "opswork", false, false, "ops", "")
		if err != nil {
			t.Fatal(err)
		}
		tasks := []*access.Task{newTestTask(t, cn, "alice", "Shared", false), newTestTask(t, cn, "alice", "Alice's", true),
			newTestTask(t, cn, "bob", "Bob's", true), newTestTask(t, cn, "alice", "Dev's", false, "list", devList),
			newTestTask(t, cn, "bob", "Ops's", false, "list", opsList)}
		alices := []string{"Alice's by id", "Alice's by start"}
		want := map[string][]string{"notes/x": {"Shared by id", "Shared by start"}, "spaces/~/alice/x": alices, "Spaces/~/Alice/x": alices,
			"spaces/~/bob/x": {"Bob's by id", "Bob's by start"}}
		for _, when := range []string{"alice in dev", "alice in no group"} {
			if when == "alice in no group" {
				withGroups(t, cn, nil, "alice", "bob:ops", "carol:dev")
			}
			for _, slug := range slugs {
				w := want[slug]
				if w == nil {
					w = []string{}
				}
				if got := seen(cn, slug, tasks); !slices.Equal(got, w) {
					t.Errorf("%s, %s: %v, want %v", when, slug, got, w)
				}
			}
		}
	})
}

// The three answers of what every reader of a place sees of the tasks a
// page there names (TasksEveryReaderSees), pinned case by case as they were
// before access kept only who asks (EveryReaderAsk) and the tasks the rest:
// a personal place its user's own private tasks, asked as that user given no
// space (not the shared task, not their group's list's); the main space and
// the guide the shared task alone, while every reader there is in the main
// space, and the guide none once the main space is narrowed; any other place
// (a made space, no one's) none.
func TestTasksEveryReaderSeesByPlaceKind(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	withGroups(t, cn, nil, "alice:dev", "bob:ops", "dana:admins")
	devList, err := cn.CreateListOp(access.AsUser("alice"), "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	tasks := []*access.Task{newTestTask(t, cn, "alice", "Shared", false), newTestTask(t, cn, "alice", "Alice's", true),
		newTestTask(t, cn, "bob", "Bob's", true), newTestTask(t, cn, "alice", "Dev's", false, "list", devList)}
	refs := []string{}
	for _, task := range tasks {
		refs = append(refs, task.ID)
	}
	seen := func(slug string) string {
		got := []string{}
		for _, task := range cn.TasksEveryReaderSees(cn.PlaceOf(slug), refs) {
			if task != nil {
				got = append(got, task.Title)
			}
		}
		slices.Sort(got)
		return strings.Join(got, "|")
	}
	if !cn.PlaceOf("wiki-guide").WikiGuide() {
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
		if c.when == "narrowed" && cn.Within(cn.PlaceOf("wiki-guide"), place.Everyone()) {
			writeSpace(t, cn, place.MainSpaceFile, "members = @dev, admins:owns\n")
		}
		if got := seen(c.slug); got != c.want {
			t.Errorf("%s, %s: %q, want %q", c.when, c.slug, got, c.want)
		}
	}
}
