package main

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/textsearch"
)

// placeAnswers: what a place answers, each question of place in place.go,
// membership.go and access.go
// that code outside the access code asks, every function of placewords.go
// that takes a place (pageSeenBy and groupTitle, which take a slug, are
// TestWhoSeesAPageInWords'), and the uploads' paths, for one asker where
// the answer is theirs (placeCrumb).
type placeAnswers struct {
	personal, forMembers   bool
	author                 string
	listsOwner             Owner
	from                   string // newFrom
	home                   string
	uploads                string // "": it keeps none
	indexName              string
	who, opens, name, icon string
	mark                   [2]string
	private                bool // markedAs
	group                  string
	linkClass, linkTitle   string
	label                  string // folderLabel of the folder dir
	crumb                  crumb  // placeCrumb's; Label "": none
	homeText               string
	uploadRel, uploadURL   string
	uploadDir              string // relative to the wiki
}

func answersOf(wk *Wiki, p place, user asker, dir string) placeAnswers {
	a := placeAnswers{personal: p.personal(), forMembers: p.forMembers(), author: p.author(), listsOwner: p.listsOwner(),
		from: newFrom(p), home: p.home(), indexName: p.indexName(), who: wk.placeWho(p).String(), opens: whoOpens(p),
		name: placeName(p), icon: placeIcon(p), label: folderLabel(p, dir), homeText: homeText(p),
		uploadRel: uploadRel(p, "a b.png"), uploadURL: uploadURL(p, "a b.png")}
	if folder, ok := p.uploads(); ok {
		a.uploads = folder
	}
	a.mark[0], a.mark[1] = wk.placeMark(p)
	a.private, a.group = markedAs(p)
	a.linkClass, a.linkTitle = linkMark(p)
	if c, ok := wk.placeCrumb(p, user); ok {
		a.crumb = c
	}
	if d := wk.uploadDir(p); d != "" {
		rel, _ := filepath.Rel(wk.cfg.Data, d)
		a.uploadDir = filepath.ToSlash(rel)
	}
	return a
}

// What a place answers, of each kind of place, with users and without:
// what code outside the access code asks instead of the kind.
func TestWhatAPlaceAnswers(t *testing.T) {
	wk := testWiki(t, nil)
	privateLink := [2]string{"wikilink wikilink-private", ` title="Links to a private page: others see plain text"`}
	shared := placeAnswers{from: "private", home: "index", uploads: "_assets", who: "everyone who uses this wiki",
		opens: "everyone who uses the wiki can open it", name: textsearch.PlaceEveryone, homeText: "# Home\n\n",
		uploadRel: "_assets/a b.png", uploadURL: "/_assets/a%20b.png", uploadDir: "_assets",
		linkClass: privateLink[0], linkTitle: privateLink[1]}
	task := placeAnswers{from: "private", uploads: "_tasks/files/t1/_assets", who: "nobody", opens: "the task's: who sees the task can open it",
		homeText: "# Home\n\n", uploadRel: "_tasks/files/t1/_assets/a b.png", uploadURL: "/_tasks/files/t1/_assets/a%20b.png",
		uploadDir: "_tasks/files/t1/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	noOne := placeAnswers{from: "private", who: "nobody", opens: "no one can open it", homeText: "# Home\n\n",
		linkClass: privateLink[0], linkTitle: privateLink[1]}
	check := func(when, what string, p place, user asker, dir string, want placeAnswers) {
		t.Helper()
		if want.label == "" {
			want.label = dir
		}
		if got := answersOf(wk, p, user, dir); got != want {
			t.Errorf("%s, %s:\n got %+v\nwant %+v", when, what, got, want)
		}
	}

	// Without users everything is everyone's but a task's files and the place nobody named.
	alice := asUser("alice")
	for _, slug := range []string{"notes/x", "private/alice/x", "groups/dev/x", "private/zed/x"} {
		check("without users", slug, wk.placeOf(slug), alice, "notes", shared)
	}
	check("without users", "a shared list's tasks", wk.ownerPlace("alice"), alice, "notes", shared)
	check("without users", "a task's files", taskPlace("t1"), alice, "notes", task)
	check("without users", "place{}", place{}, alice, "notes", noOne)
	for _, folder := range []string{"private/alice", "groups/dev", "notes", ""} {
		if p, ok := wk.placeAt(folder); ok || p != (place{}) {
			t.Errorf("without users, placeAt(%q) = %+v, %v", folder, p, ok)
		}
	}

	withGroups(t, wk, nil, "alice:dev", "bob:ops", "dana:dev")
	own := placeAnswers{personal: true, author: "alice", listsOwner: "alice", from: "private", home: "private/alice/index",
		uploads: "private/alice/_assets", who: "only alice", opens: "private: only alice can open it", name: textsearch.PlacePrivate,
		icon: "🔒", mark: [2]string{"🔒", "Private: only you see this page"}, private: true, label: "🔒 Private/notes",
		crumb: crumb{"🔒 Private", "/private"}, homeText: privateHomeText, uploadRel: "private/alice/_assets/a b.png",
		uploadURL: "/private/alice/_assets/a%20b.png", uploadDir: "private/alice/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	check("with users", "alice's own", wk.placeOf("private/alice/x"), alice, "private/alice/notes", own)
	check("with users", "alice's tasks", wk.ownerPlace("alice"), alice, "private/alice/notes", own)
	bobs := placeAnswers{personal: true, author: "bob", listsOwner: "bob", from: "private", home: "private/bob/index",
		uploads: "private/bob/_assets", who: "only bob", opens: "private: only bob can open it", name: textsearch.PlacePrivate,
		icon: "🔒", mark: [2]string{"🔒", "Private: only you see this page"}, private: true, label: "🔒 Private/notes",
		homeText: privateHomeText, uploadRel: "private/bob/_assets/a b.png", uploadURL: "/private/bob/_assets/a%20b.png",
		uploadDir: "private/bob/_assets", linkClass: privateLink[0], linkTitle: privateLink[1]}
	check("with users", "bob's, to alice", wk.placeOf("private/bob/x"), alice, "private/bob/notes", bobs)
	check("with users", "alice's own, to a connection without it", wk.placeOf("private/alice/x"), asker{Name: "alice", NoPrivate: true},
		"private/alice/notes", func() placeAnswers { a := own; a.crumb = crumb{}; return a }())
	dev := placeAnswers{forMembers: true, from: "group:dev", home: "groups/dev/index", uploads: "groups/dev/_assets", indexName: "dev",
		who: "@dev (alice, dana)", opens: "the group's: only who is in @dev can open it", name: "dev", icon: "👥",
		mark: [2]string{"👥", "@dev: alice and dana see this page"}, group: "dev", label: "👥 dev/specs",
		crumb: crumb{"👥 dev", "/groups/dev"}, homeText: groupHomeText("dev"), uploadRel: "groups/dev/_assets/a b.png",
		uploadURL: "/groups/dev/_assets/a%20b.png", uploadDir: "groups/dev/_assets",
		linkClass: "wikilink wikilink-group", linkTitle: ` title="Links to a page of @dev: others see plain text"`}
	check("with users", "dev's, alice's group", wk.placeOf("groups/dev/x"), alice, "groups/dev/specs", dev)
	check("with users", "dev's tasks", wk.ownerPlace("@dev"), alice, "groups/dev/specs", dev)
	check("with users", "dev's, to a connection given only ops", wk.placeOf("groups/dev/x"), alice.WithGroups([]string{"ops"}),
		"groups/dev/specs", func() placeAnswers { a := dev; a.crumb = crumb{}; return a }())
	ops := placeAnswers{forMembers: true, from: "group:ops", home: "groups/ops/index", uploads: "groups/ops/_assets", indexName: "ops",
		who: "@ops (bob)", opens: "the group's: only who is in @ops can open it", name: "ops", icon: "👥",
		mark: [2]string{"👥", "@ops: bob sees this page"}, group: "ops", label: "👥 ops", homeText: groupHomeText("ops"),
		uploadRel: "groups/ops/_assets/a b.png", uploadURL: "/groups/ops/_assets/a%20b.png", uploadDir: "groups/ops/_assets",
		linkClass: "wikilink wikilink-group", linkTitle: ` title="Links to a page of @ops: others see plain text"`}
	check("with users", "ops's, a group alice isn't in", wk.placeOf("groups/ops/x"), alice, "groups/ops", ops)
	check("with users", "everyone's", wk.placeOf("notes/x"), alice, "notes", shared)
	check("with users", "a shared list's tasks", wk.ownerPlace(""), alice, "notes", shared)
	check("with users", "a task's files", taskPlace("t1"), alice, "notes", task)
	for _, slug := range []string{"private/zed/x", "private/x", "groups/x", "groups/Not_A_Group/x"} {
		check("with users", "no one's: "+slug, wk.placeOf(slug), alice, "private", noOne)
	}
	check("with users", "the tasks of what can be no group", wk.ownerPlace("@Not_A_Group"), alice, "private", noOne)
	check("with users", "place{}", place{}, alice, "private", noOne)
	check("with users", "place{}, to a visitor", place{}, asUser(visitor), "private", noOne)

	// placeAt: a place by its folder exactly as spelled, else no one's.
	for folder, want := range map[string]place{"private/alice": wk.placeOf("private/alice/x"), "groups/dev": wk.placeOf("groups/dev/x"),
		"groups/nobody": wk.placeOf("groups/nobody/x"), // a group's name, nobody in it: its folder all the same
		"private/Alice": {}, "Groups/dev": {}, "private/zed": {}, "groups/Not_A_Group": {}, "groups/dev/x": {}, "private": {},
		"groups": {}, "notes": {}, "": {}, "private/../groups/dev": {}, "groups/./dev": {}, "_tasks/files/t1": {}} {
		p, ok := wk.placeAt(folder)
		if p != want || ok != (want != place{}) {
			t.Errorf("placeAt(%q) = %+v, %v; want %+v", folder, p, ok, want)
		}
	}
}

// pageSeenBy and groupTitle, which say a page's place by its slug, for each
// kind of place and spelling, with users and without.
func TestWhoSeesAPageInWords(t *testing.T) {
	wk := testWiki(t, nil)
	slugs := []string{"notes/x", "index", "private/alice/x", "private/alice/index", "Private/Alice/x", "private/bob/../alice/x",
		"private/bob/x", "private/zed/x", "private/x", "private", "groups/dev/x", "groups/dev/index", "Groups/Dev/x",
		"groups/ops/../dev/x", "groups/ops/x", "groups/nobody/x", "groups/Not_A_Group/x", "groups/x", "groups",
		"_tasks/files/t1/_assets/a.png"}
	for _, slug := range slugs {
		if seen, title := wk.pageSeenBy(slug), wk.groupTitle(slug); seen != "" || title != "" {
			t.Errorf("without users, %s: %q, %q", slug, seen, title)
		}
	}

	withGroups(t, wk, nil, "alice:dev", "bob:ops", "carol:dev")
	const alices, devs = "\nseen by: only alice (a private page, in private/alice/)",
		"\nseen by: the group @dev only (alice and carol; its folder is groups/dev/). Not for a page or task outside the group"
	const devTitle = "@dev: alice and carol see this page"
	want := map[string][2]string{
		"private/alice/x": {alices, ""}, "private/alice/index": {alices, ""}, "Private/Alice/x": {alices, ""},
		"private/bob/../alice/x": {alices, ""},
		"private/bob/x":          {"\nseen by: only bob (a private page, in private/bob/)", ""},
		"groups/dev/x":           {devs, devTitle}, "groups/dev/index": {devs, devTitle}, "Groups/Dev/x": {devs, devTitle},
		"groups/ops/../dev/x": {devs, devTitle},
		"groups/ops/x": {"\nseen by: the group @ops only (bob; its folder is groups/ops/). Not for a page or task outside the group",
			"@ops: bob sees this page"},
		"groups/nobody/x": {"\nseen by: the group @nobody only (nobody; its folder is groups/nobody/). Not for a page or task outside the group",
			"@nobody: nobody sees this page"},
	}
	for _, slug := range slugs {
		if got := [2]string{wk.pageSeenBy(slug), wk.groupTitle(slug)}; got != want[slug] {
			t.Errorf("with users, %s: %q, want %q", slug, got, want[slug])
		}
	}
}

// What every reader of a place sees of the tasks a page there names
// (place.tasksEveryReaderSees, for the search index): a private page's
// user's own and the shared ones, never by way of a group; elsewhere the
// shared ones alone; without users all.
func TestWhatEveryReaderOfAPlaceSees(t *testing.T) {
	slugs := []string{"notes/x", "private/alice/x", "Private/Alice/x", "private/bob/x", "private/zed/x", "private/x",
		"groups/dev/x", "groups/ops/x", "groups/nobody/x", "groups/Not_A_Group/x"}
	seen := func(wk *Wiki, slug string, tasks []*Task) []string {
		refs := make([]string, 0, 2*len(tasks)+1)
		for _, task := range tasks {
			refs = append(refs, task.ID, task.ID[:8])
		}
		got := []string{}
		for ref, task := range wk.placeOf(slug).tasksEveryReaderSees(wk, append(refs, "ffffffffffff")) {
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
		devList, err := wk.createListOp(asUser("alice"), "devwork", false, false, "dev", "")
		if err != nil {
			t.Fatal(err)
		}
		opsList, err := wk.createListOp(asUser("bob"), "opswork", false, false, "ops", "")
		if err != nil {
			t.Fatal(err)
		}
		tasks := []*Task{newTestTask(t, wk, "alice", "Shared", false), newTestTask(t, wk, "alice", "Alice's", true),
			newTestTask(t, wk, "bob", "Bob's", true), newTestTask(t, wk, "alice", "Dev's", false, "list", devList),
			newTestTask(t, wk, "bob", "Ops's", false, "list", opsList)}
		shared := []string{"Shared by id", "Shared by start"}
		alices := []string{"Alice's by id", "Alice's by start", "Shared by id", "Shared by start"}
		want := map[string][]string{"private/alice/x": alices, "Private/Alice/x": alices,
			"private/bob/x": {"Bob's by id", "Bob's by start", "Shared by id", "Shared by start"}}
		for _, when := range []string{"alice in dev", "alice in no group"} {
			if when == "alice in no group" {
				withGroups(t, wk, nil, "alice", "bob:ops", "carol:dev")
			}
			for _, slug := range slugs {
				w := want[slug]
				if w == nil {
					w = shared
				}
				if got := seen(wk, slug, tasks); !slices.Equal(got, w) {
					t.Errorf("%s, %s: %v, want %v", when, slug, got, w)
				}
			}
		}
	})
}
