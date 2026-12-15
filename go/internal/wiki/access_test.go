package wiki_test

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/textsearch"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestHiddenPageAndSharing(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"secret/x": "# X\n"}) // noshare secret/ (testWiki)
	wikitest.WithUsers(t, wk, "alice")
	alice, aliceSharing := &shared.Req{User: wiki.AsUser("alice")}, &shared.Req{User: wiki.AsUser("alice"), Sharing: true}
	if wk.Pages.HiddenPage(alice, "spaces/~/alice/x") || !wk.Pages.HiddenPage(&shared.Req{User: wiki.AsUser("bob")}, "spaces/~/alice/x") {
		t.Error("private")
	}
	if wk.Pages.HiddenPage(alice, "secret/x") || !wk.Pages.HiddenPage(aliceSharing, "secret/x") || !wk.Pages.HiddenPage(aliceSharing, "spaces/~/bob/x") {
		t.Error("sharing")
	}
	if wk.Pages.HiddenPage(nil, "spaces/~/bob/x") {
		t.Error("no request (Zonewiki itself) sees everything")
	}
}

func TestQuicknoteNotesInPrivateFolders(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	note := "spaces/~/alice/2026-10-27_12-00-00_idea"
	if wk.IsQuicknote("2026-10-27_12-00-00_idea") {
		t.Error("not named yet: a top-level dated page is no note")
	}
	wikitest.WithUsers(t, wk, "alice")
	if !wk.IsQuicknote(note) || wk.IsQuicknote("2026-10-27_12-00-00_idea") || wk.IsQuicknote("spaces/~/carol/2026-10-27_12-00-00_idea") ||
		wk.IsQuicknote("spaces/~/alice/x/2026-10-27_12-00-00_idea") || wk.IsQuicknote("notes/2026-10-27_12-00-00_idea") {
		t.Error("with users: at the top of a user's folder")
	}
	if pages.NoteDate(note) != "2026-10-27" || wk.PrivateFolder(wiki.AsUser("alice")) != "spaces/~/alice" || wk.PrivateFolder(wiki.Asker{}) != "" {
		t.Error("NoteDate, PrivateFolder")
	}
}

// An asker that was given less than its user sees: not their private place,
// or only some of their groups. Each only ever takes away.
func TestANarrowedAskerSeesLess(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"plans": "# Plans\n", "spaces/~/alice/diary": "# Diary\n",
		"spaces/dev/roadmap": "# Roadmap\n", "spaces/ops/runbook": "# Runbook\n", "spaces/hr/files": "# Files\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "bob")
	alice := wiki.AsUser("alice")
	sees := func(user wiki.Asker) string {
		var out []string
		for _, slug := range []string{"plans", "spaces/~/alice/diary", "spaces/dev/roadmap", "spaces/ops/runbook", "spaces/hr/files"} {
			if wk.CanSee(user, slug) != wk.CanWrite(user, slug) {
				t.Errorf("%s: seen and written differ for %+v", slug, user)
			}
			if wk.CanSee(user, slug) != wk.CanSeePath(user, slug+".md") {
				t.Errorf("%s: CanSee and CanSeePath differ for %+v", slug, user)
			}
			if wk.CanSee(user, slug) {
				out = append(out, slug)
			}
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		user wiki.Asker
		want string
	}{
		{alice, "plans spaces/~/alice/diary spaces/dev/roadmap spaces/ops/runbook"},
		{wiki.Asker{Name: "alice", NoPrivate: true}, "plans spaces/dev/roadmap spaces/ops/runbook"},
		{alice.WithSpaces([]string{"main", "dev"}), "plans spaces/~/alice/diary spaces/dev/roadmap"},
		{alice.WithSpaces([]string{"main"}), "plans spaces/~/alice/diary"},
		{alice.WithSpaces([]string{"main", "hr", "dev"}), "plans spaces/~/alice/diary spaces/dev/roadmap"}, // given a group she isn't in: nothing
		{wiki.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main"}), "plans"},
	} {
		if got := sees(c.user); got != c.want {
			t.Errorf("%+v sees %q, want %q", c.user, got, c.want)
		}
	}
	narrowed := wiki.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main", "dev"})
	if got := wk.SpacesFor(narrowed); !reflect.DeepEqual(got, []string{"dev"}) {
		t.Errorf("SpacesFor: %v", got)
	}
	if !wk.LacksPrivate(narrowed) || wk.LacksPrivate(alice) || wk.Own(wk.PlaceOf("spaces/~/alice/diary"), narrowed) {
		t.Error("the private place of an asker that wasn't given it")
	}
	// A folder's watch (WatchKey): who was given less than its user sees
	// names only a folder it reaches, whichever groups it was given (also
	// all its user is in, or where they are in none); anyone else any folder.
	for _, c := range []struct {
		user    wiki.Asker
		folders string // of the six below, those it names
	}{
		{alice, "plans spaces/~/alice spaces/dev spaces/ops spaces/hr spaces/~/bob"},
		{wiki.AsUser("bob"), "plans spaces/~/alice spaces/dev spaces/ops spaces/hr spaces/~/bob"},
		{wiki.Asker{Name: "alice", ReadOnly: true}, "plans spaces/~/alice spaces/dev spaces/ops spaces/hr spaces/~/bob"},
		{wiki.Asker{Name: "alice", NoPrivate: true}, "plans spaces/dev spaces/ops"},
		{alice.WithSpaces([]string{"main", "dev"}), "plans spaces/~/alice spaces/dev"},
		{alice.WithSpaces([]string{"main", "ops", "dev"}), "plans spaces/~/alice spaces/dev spaces/ops"},
		{alice.WithSpaces([]string{"main", "dev", "ops", "hr"}), "plans spaces/~/alice spaces/dev spaces/ops"},
		{alice.WithSpaces([]string{"main"}), "plans spaces/~/alice"},
		{narrowed, "plans spaces/dev"},
		{wiki.Asker{Name: "bob", NoPrivate: true}, "plans"},
		{wiki.AsUser("bob").WithSpaces([]string{"main"}), "plans spaces/~/bob"},
	} {
		var got []string
		for _, folder := range []string{"plans", "spaces/~/alice", "spaces/dev", "spaces/ops", "spaces/hr", "spaces/~/bob"} {
			if key := wk.News.WatchKey(c.user, "", folder); key == folder+"/" {
				got = append(got, folder)
			} else if key != "" {
				t.Errorf("WatchKey(%+v, %q) = %q", c.user, folder, key)
			}
		}
		if strings.Join(got, " ") != c.folders {
			t.Errorf("the folders %+v names to watch: %q, want %q", c.user, strings.Join(got, " "), c.folders)
		}
	}
	// A folder's move (WatchesMoved) carries a folder's watch only from and
	// to a name its mover could have named: alice's watch of spaces/ and of
	// ops's folder stay when one given dev alone moves spaces/ away, and
	// what it reaches follows; she herself carries all that moved.
	keys := func() string {
		got := slices.Sorted(maps.Keys(wk.Shared.WatchesOf("alice").Watch))
		return strings.Join(got, " ")
	}
	for _, key := range []string{"spaces/", "spaces/dev/", "spaces/ops/"} {
		wk.News.SetWatch(alice, key, true)
	}
	onlyDev := alice.WithSpaces([]string{"main", "dev"})
	moved := map[string]string{"spaces/dev/roadmap": "z/dev/roadmap"}
	if wk.Shared.WatchesMoved(onlyDev, moved, "spaces", "z", false); keys() != "spaces/ spaces/ops/ z/dev/" {
		t.Errorf("after one given dev moved spaces/ to z/: %s", keys())
	}
	back := map[string]string{"z/dev/roadmap": "spaces/dev/roadmap"}
	if wk.Shared.WatchesMoved(onlyDev, back, "z", "spaces", false); keys() != "spaces/ spaces/dev/ spaces/ops/" {
		t.Errorf("and back: %s", keys())
	}
	if wk.Shared.WatchesMoved(alice, moved, "spaces", "z", false); keys() != "spaces/ops/ z/ z/dev/" {
		t.Errorf("after alice moved spaces/ to z/: %s", keys())
	}
	// Lists and tasks follow the places: a private one with the private
	// place, a group's with the group, a shared one always.
	private, ofDev, ofOps, shared := wiki.ListInfo{Name: "own", Owner: "alice"}, wiki.ListInfo{Name: "d", Owner: "@dev"},
		wiki.ListInfo{Name: "o", Owner: "@ops"}, wiki.ListInfo{Name: "s"}
	if wk.CanSeeList(narrowed, private) || !wk.CanSeeList(narrowed, ofDev) || wk.CanSeeList(narrowed, ofOps) || !wk.CanSeeList(narrowed, shared) {
		t.Error("lists for a narrowed asker")
	}
	if !wk.CanSeeList(alice, ofOps) {
		t.Error("a group's list for one of its members")
	}
	if wk.CanSeeTask(narrowed, &wiki.Task{ID: "x", Owner: "alice"}) || !wk.CanSeeTask(alice, &wiki.Task{ID: "x", Owner: "alice"}) {
		t.Error("a private task for an asker without the private place")
	}
	if !wk.CanSeeTask(narrowed, &wiki.Task{ID: "x", Owner: "@dev"}) || wk.CanSeeTask(narrowed, &wiki.Task{ID: "x", Owner: "@ops"}) {
		t.Error("a group's task for a narrowed asker")
	}
}

// A connection given only some spaces keeps them by name (in .zone/grants,
// and an open authorization code in memory): a group's rename and end
// change no limit, as a group is people and a limit names spaces. Ended,
// the group leaves the space dev's list; made again by alice, it is in no
// space by its name, so neither she nor a connection reaches dev by it.
func TestAGroupsEndAndRenameLeaveTheConnectionsAsTheyAre(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("p")+"\ngroups = dev, ops\nrole = admin\n")
	wikitest.WritePage(t, wk, "spaces/dev/plan.md")
	alice := wiki.AsUser("alice")
	only := func(g ...string) wiki.Less { return wiki.Less{Spaces: &g} }
	for client, l := range map[string]wiki.Less{"dev": only("dev"), "both": only("dev", "ops"), "ops": only("ops"), "all": {NoPrivate: true}} {
		if _, _, err := wk.NewGrant("alice", client, people.HashToken(client), "example.org", l, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	wk.AuthCodes.ByHash["code"] = wiki.AuthCode{User: "alice", Less: only("dev")}
	want := map[string][]string{"dev": {"dev"}, "both": {"dev", "ops"}, "ops": {"ops"}}
	limits := func() {
		t.Helper()
		grants, err := wk.ReadGrants()
		if err != nil || len(grants) != 4 {
			t.Fatalf("%v, %v", grants, err)
		}
		for _, g := range grants {
			w, limited := want[g.Client]
			if limited != (g.Spaces != nil) || limited && !slices.Equal(*g.Spaces, w) {
				t.Errorf("%s: %v, want %q", g.Client, g.Spaces, w)
			}
		}
		if c := wk.AuthCodes.ByHash["code"].Less; c.Spaces == nil || !slices.Equal(*c.Spaces, want["dev"]) {
			t.Errorf("the open code: %v", c.Spaces)
		}
	}
	if _, err := wk.Spaces.RenameGroupOp(alice, "ops", "apollo"); err != nil {
		t.Fatal(err)
	}
	limits()
	if err := wk.Spaces.RemoveGroupOp(alice, "dev"); err != nil {
		t.Fatal(err)
	}
	limits()
	if _, err := wk.Spaces.MakeGroupOp(alice, "dev", ""); err != nil {
		t.Fatal(err)
	}
	wk.Spaces.ReloadSettings()
	dev, _ := wk.PlaceAt(place.SpaceFolder("dev"))
	if !wk.Settings().MemberOf("alice", "dev") || wk.Sees(dev, alice) {
		t.Error("alice, in the new group dev, is in the space dev by its name alone")
	}
	grants, _ := wk.ReadGrants()
	for _, g := range grants {
		if wk.Sees(dev, g.Less.Asker("alice")) {
			t.Errorf("%s reaches the space dev", g.Client)
		}
	}
}

// A place nobody named is no one's (place's zero value), so code that
// forgets whose something is shows it to nobody: in each way the code comes
// by such a place, no asker sees it, with users and before them, and it is
// nothing a shared place is. The paths that name no place are no one's as
// they were, and what is everyone's still is: it says so (everyone).
func TestAPlaceNobodyNamedIsNoOnes(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	root := wk.Cfg.Data
	if err := os.MkdirAll(filepath.Join(root, "_assets"), 0o777); err != nil {
		t.Fatal(err)
	}
	askers := func() []wiki.Asker {
		alice := wiki.AsUser("alice")
		return []wiki.Asker{alice, wiki.AsUser("bob"), wiki.AsUser("dana"), wiki.AsUser("vera"), wiki.AsUser(store.Visitor), wiki.AsUser("carol"), {},
			{Name: "alice", NoPrivate: true}, {Name: "alice", ReadOnly: true}, alice.WithSpaces([]string{"main"}), alice.WithSpaces([]string{"main", "dev"})}
	}
	// Unnamed, each way there is.
	var unset wiki.Place
	unnamed := func() map[string]wiki.Place {
		noTask, _ := wk.Shared.TaskUploadPlace(wiki.AsUser("alice"), "no task's id")
		noUpload, _, _ := wk.Shared.UploadOf("notes/x.md")
		return map[string]wiki.Place{
			"place{}":                    {},
			"a variable":                 unset,
			"a key a map doesn't have":   map[string]wiki.Place{"_assets/a.png": place.Everyone()}["_assets/b.png"],
			"a field":                    pages.ImportInto{}.Up,
			"a DocPlace":                 search.DocPlace{}.Place,
			"a DocPlace of tasks":        search.DocPlace{Tasks: true}.Place,
			"a task's upload, of no id":  noTask,
			"a file that is no upload's": noUpload,
		}
	}
	noOnes := func(how string, p wiki.Place) {
		t.Helper()
		for _, user := range askers() {
			if wk.Sees(p, user) || wk.Own(p, user) || wk.Theirs(p, user) {
				t.Errorf("%s: seen by %+v", how, user)
			}
		}
		if p.Shared() || p.Folder() != "" || p.User() != "" || p.Group() != "" || p == place.Everyone() {
			t.Errorf("%s: shared %v, folder %q, user %q, group %q", how, p.Shared(), p.Folder(), p.User(), p.Group())
		}
		if who, name := wk.PlaceWho(p).String(), access.PlaceName(p); who != "nobody" || name != "" || len(wk.PlaceSeers(p)) != 0 {
			t.Errorf("%s: for %s, in:%s, seen by %v", how, who, name, wk.PlaceSeers(p))
		}
		if path, ok := wk.Shared.UploadPath(p, "a.png"); ok {
			t.Errorf("%s: its upload is %s", how, path)
		}
		for _, q := range []wiki.Place{place.Everyone(), wk.PlaceOf("spaces/~/alice/x"), wk.PlaceOf("spaces/dev/x"), place.PlaceOfTask("t1"), p} {
			if wk.Within(q, p) {
				t.Errorf("%s: %+v is within it", how, q)
			}
		}
	}
	// What is everyone's: every asker sees it, and it is not the place nobody named.
	everyones := func(how string, p wiki.Place) {
		t.Helper()
		for _, user := range askers() {
			if !wk.Sees(p, user) {
				t.Errorf("%s: not seen by %+v", how, user)
			}
		}
		if !p.Shared() || p != place.Everyone() || p == (wiki.Place{}) || p.Folder() != "" || access.PlaceName(p) != textsearch.PlaceMain ||
			!wk.Within(p, place.Everyone()) || !wk.Within(wk.PlaceOf("spaces/~/alice/x"), p) {
			t.Errorf("%s: %+v isn't everyone's", how, p)
		}
		if path, ok := wk.Shared.UploadPath(p, "a.png"); !ok || path != "_assets/a.png" {
			t.Errorf("%s: its upload is %q, %v", how, path, ok)
		}
	}
	sharedUploads := func(how string, user wiki.Asker) {
		t.Helper()
		if p, ok := wk.Shared.UploadPlace(user, "notes/x"); !ok {
			t.Errorf("%s: no upload for a shared page", how)
		} else {
			everyones(how+": a shared page's uploads", p)
		}
		if p, name, ok := wk.Shared.UploadOf("_assets/a.png"); !ok || name != "a.png" {
			t.Errorf("%s: _assets/a.png is no upload", how)
		} else {
			everyones(how+": the wiki's uploads", p)
		}
		if !wk.CanSeePath(user, "_assets/a.png") {
			t.Errorf("%s: %+v doesn't see the wiki's uploads", how, user)
		}
	}

	// Not named yet: outside spaces/ everyone's (as the main space's file
	// says), spaces/ as its path says, and a place nobody named still no one's.
	for how, p := range unnamed() {
		noOnes("not named yet, "+how, p)
	}
	for _, slug := range []string{"index", "notes/x", "notes/deep/down/x", "private", "groups", "private/alice/diary", "groups/dev/x"} {
		everyones("not named yet, "+slug, wk.PlaceOf(slug))
		everyones("not named yet, the doc "+slug, wk.Search.PlaceOfDoc(&search.SearchDoc{Slug: slug}).Place)
		if !wk.CanSee(wiki.Asker{}, slug) || !wk.CanWrite(wiki.Asker{}, slug) || !wk.CanSeePath(wiki.Asker{}, slug+".md") || !wk.Search.PlaceOfDoc(&search.SearchDoc{Slug: slug}).Shared() {
			t.Errorf("not named yet, %s isn't everyone's", slug)
		}
	}
	for _, slug := range []string{"spaces", "spaces/~/alice/diary", "spaces/~/x", "spaces/dev/x", "spaces/x"} {
		if p := wk.PlaceOf(slug); p.Shared() || wk.CanSee(wiki.Asker{}, slug) || wk.CanSee(wiki.AsUser("alice"), slug) || wk.CanSeePath(wiki.Asker{}, slug+".md") {
			t.Errorf("not named yet, %s is seen: %+v", slug, p)
		}
	}
	everyones("not named yet, the shared tasks", wk.OwnerPlace(""))
	for _, owner := range []wiki.Owner{"alice", "@dev"} {
		if wk.CanSeeTask(wiki.Asker{}, &wiki.Task{ID: "t1", Owner: owner}) || wk.CanSeeList(wiki.Asker{}, wiki.ListInfo{Name: "l", Owner: owner}) {
			t.Errorf("not named yet, the tasks of %q are seen", owner)
		}
	}
	sharedUploads("not named yet", wiki.Asker{})
	// A nameless asker sees no task files: no upload place for a task,
	// named or not yet (SeesTaskFiles, ClaimUnsaved).
	if p, ok := wk.Shared.TaskUploadPlace(wiki.Asker{}, "t1"); ok {
		t.Errorf("not named yet, a nameless asker uploads for a task: %+v", p)
	}

	// With users.
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob", "dana", "vera")
	wk.Settings().Users["dana"].Role, wk.Settings().Users["vera"].Role = people.RoleAdmin, people.RoleViewer
	if p, ok := wk.Shared.TaskUploadPlace(wiki.Asker{}, "t1"); ok {
		t.Errorf("a nameless asker uploads for a task: %+v", p)
	}
	for how, p := range unnamed() {
		noOnes(how, p)
	}
	if p, ok := wk.Shared.UploadPlace(wiki.AsUser("bob"), "spaces/~/alice/x"); ok {
		t.Error("bob uploads for alice's page")
	} else {
		noOnes("an upload that is refused", p)
	}
	// A path that names no place is no one's, as it was.
	for _, slug := range []string{"spaces/~/x", "spaces/~/carol/x", "spaces/~/alice", "spaces/~/spaces/dev/x", "spaces/~/x/y", "spaces/dev",
		"spaces/Not_A_Group/x", "spaces/~/alice/../../bob/../x", "spaces", "spaces/x.md"} {
		noOnes(slug, wk.PlaceOf(slug))
		noOnes("the doc "+slug, wk.Search.PlaceOfDoc(&search.SearchDoc{Slug: slug}).Place)
		for _, user := range askers() {
			if wk.CanSee(user, slug) || wk.CanWrite(user, slug) || wk.CanSeePath(user, slug+".md") {
				t.Errorf("%s: seen by %+v", slug, user)
			}
		}
	}
	noOnes("the tasks of what can be no group", wk.OwnerPlace("@Not_A_Group"))
	for _, user := range askers() {
		if wk.CanSeeTask(user, &wiki.Task{ID: "t1", Owner: "@Not_A_Group"}) || wk.CanSeeList(user, wiki.ListInfo{Name: "l", Owner: "@Not_A_Group"}) {
			t.Errorf("the tasks of what can be no group: seen by %+v", user)
		}
	}
	// And what is everyone's still is, where Zonewiki 0.7 kept a user's and a
	// group's pages (private/, groups/) too.
	for _, slug := range []string{"index", "notes/x", "notes/deep/down/x", "notes/spaces/~/alice/x", "notes/private/alice/x", "privately/x", "spacesx/~alice/x",
		"private", "groups", "private/x", "private/alice/diary", "private/groups/dev/x", "groups/x", "groups/dev/x", "groups/Not_A_Group/x"} {
		everyones(slug, wk.PlaceOf(slug))
		everyones("the doc "+slug, wk.Search.PlaceOfDoc(&search.SearchDoc{Slug: slug}).Place)
		for _, user := range askers() {
			if !wk.CanSee(user, slug) || !wk.CanSeePath(user, slug+".md") {
				t.Errorf("%s: not seen by %+v", slug, user)
			}
		}
		if !wk.CanWrite(wiki.AsUser("alice"), slug) || !wk.Search.PlaceOfDoc(&search.SearchDoc{Slug: slug}).Shared() {
			t.Errorf("%s: not alice's to write, or not among the shared docs", slug)
		}
	}
	everyones("a shared list's tasks", wk.OwnerPlace(""))
	everyones("the readers of a shared list's tasks", wk.Pages.TaskReaders(""))
	for _, name := range []string{"alice", "bob", "dana", "vera"} {
		if user := wiki.AsUser(name); !wk.CanSeeTask(user, &wiki.Task{ID: "t1"}) || !wk.CanSeeList(user, wiki.ListInfo{Name: "l"}) {
			t.Errorf("a shared list's tasks: not seen by %s", name)
		}
		sharedUploads(name, wiki.AsUser(name))
	}
}
