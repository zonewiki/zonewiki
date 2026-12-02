package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/textsearch"
)

func withUsers(t *testing.T, wk *Wiki, names ...string) {
	t.Helper()
	wk.Settings().Users = map[string]*User{}
	for _, n := range names {
		wk.Settings().Users[n] = &User{Name: n}
	}
}

func TestAccessWithoutUsers(t *testing.T) {
	wk := testWiki(t, nil)
	for _, slug := range []string{"index", "private/alice/diary", "private/x"} {
		if p := wk.PlaceOf(slug); p.User() != "" || !p.Shared() || !wk.CanSee(Asker{}, slug) || !wk.CanWrite(Asker{}, slug) {
			t.Errorf("%s: private without users", slug)
		}
	}
	if !wk.CanSeePath(Asker{}, "private/alice/_tasks/tasks.json") || !wk.CanSeePath(Asker{}, "private/alice/_assets/a.png") ||
		wk.CanSeePath(Asker{}, ".leaf/config") || wk.CanSeePath(Asker{}, ".zone/config") || wk.CanSeePath(Asker{}, ".zone/secret_key") {
		t.Error("paths")
	}
}

func TestAccessWithUsers(t *testing.T) {
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice", "mary-ann")
	for _, c := range []struct {
		slug, owner string
		private     bool
		alice, bob  bool
	}{
		{"index", "", false, true, true},
		{"private", "", false, true, true}, // a page named private, not in the folder
		{"privately/x", "", false, true, true},
		{"notes/private/alice/x", "", false, true, true},
		{"private/alice/diary", "alice", true, true, false},
		{"Private/Alice/Diary", "alice", true, true, false},
		{"private/alice", "", true, false, false}, // a page beside the folders: no one's
		{"private/carol/x", "", true, false, false},
		{"private/mary-ann/x", "mary-ann", true, false, false},
		// Judged as SafePath opens them, cleaned.
		{"private/bob/../alice/diary", "alice", true, true, false},
		{"private/alice/../bob/x", "", true, false, false},
		{"private/alice/./diary", "alice", true, true, false},
		{"notes/../private/alice/x", "alice", true, true, false},
		{"private/alice/../../index", "", false, true, true},
	} {
		if p := wk.PlaceOf(c.slug); p.User() != c.owner || p.Shared() == c.private {
			t.Errorf("PlaceOf(%s) = %+v", c.slug, p)
		}
		if wk.CanSee(AsUser("alice"), c.slug) != c.alice || wk.CanSee(AsUser("bob"), c.slug) != c.bob || wk.CanWrite(AsUser("alice"), c.slug) != c.alice {
			t.Errorf("%s: alice %v bob %v", c.slug, wk.CanSee(AsUser("alice"), c.slug), wk.CanSee(AsUser("bob"), c.slug))
		}
		if wk.CanSee(Asker{}, c.slug) != !c.private {
			t.Errorf("%s: no user", c.slug)
		}
	}
	for path, want := range map[string]bool{
		"index.md": true, "private/alice/diary.md": true, "private/bob/x.md": false, "private/alice/img.png": true,
		"_assets/a.png": true, "private/alice/_assets/a.png": true, "private/mary-ann/_assets/a.png": false,
		"private/_assets/a.png": false, "_tasks/tasks.json": true, "private/alice/_tasks/tasks.json": true,
		"private/mary-ann/_tasks/tasks.json": false, "_tasks/users.json": true,
	} {
		if wk.CanSeePath(AsUser("alice"), path) != want {
			t.Errorf("CanSeePath(alice, %s) != %v", path, want)
		}
	}
}

func TestHiddenPageAndSharing(t *testing.T) {
	wk := testWiki(t, map[string]string{"secret/x": "# X\n"}) // noshare secret/ (testWiki)
	withUsers(t, wk, "alice")
	alice, aliceSharing := &Req{User: AsUser("alice")}, &Req{User: AsUser("alice"), Sharing: true}
	if wk.HiddenPage(alice, "private/alice/x") || !wk.HiddenPage(&Req{User: AsUser("bob")}, "private/alice/x") {
		t.Error("private")
	}
	if wk.HiddenPage(alice, "secret/x") || !wk.HiddenPage(aliceSharing, "secret/x") || !wk.HiddenPage(aliceSharing, "private/bob/x") {
		t.Error("sharing")
	}
	if wk.HiddenPage(nil, "private/bob/x") {
		t.Error("no request (Zonewiki itself) sees everything")
	}
}

func TestStrayPrivate(t *testing.T) {
	wk := testWiki(t, map[string]string{"private/alice/a": "# A\n", "private/carol/c": "# C\n", "private/loose": "# L\n"})
	if wk.StrayPrivate() != nil {
		t.Error("without users")
	}
	withUsers(t, wk, "alice")
	_ = os.WriteFile(filepath.Join(wk.Cfg.Data, PrivateDir, ".DS_Store"), nil, 0o666)
	if got := wk.StrayPrivate(); !slices.Equal(got, []string{"private/carol", "private/loose.md"}) {
		t.Errorf("%v", got)
	}
}

func TestQuicknoteNotesInPrivateFolders(t *testing.T) {
	wk := testWiki(t, nil)
	note := "private/alice/2026-10-27_12-00-00_idea"
	if !wk.IsQuicknote("2026-10-27_12-00-00_idea") || wk.IsQuicknote(note) {
		t.Error("without users only top-level notes are notes")
	}
	withUsers(t, wk, "alice")
	if !wk.IsQuicknote(note) || wk.IsQuicknote("private/carol/2026-10-27_12-00-00_idea") ||
		wk.IsQuicknote("private/alice/x/2026-10-27_12-00-00_idea") || wk.IsQuicknote("notes/2026-10-27_12-00-00_idea") {
		t.Error("with users: at the top of a user's folder")
	}
	if NoteDate(note) != "2026-10-27" || wk.PrivateFolder(AsUser("alice")) != "private/alice" || wk.PrivateFolder(Asker{}) != "" {
		t.Error("NoteDate, PrivateFolder")
	}
}

func TestInQuicknote(t *testing.T) {
	wk := testWiki(t, nil)
	old, mine, theirs := "2026-10-27_12-00-00_idea", "private/alice/2026-10-27_12-00-00_idea", "private/carol/2026-10-27_12-00-00_idea"
	if !wk.InQuicknote(Asker{}, old) || wk.InQuicknote(Asker{}, "notes") {
		t.Error("without users: the top-level notes")
	}
	withUsers(t, wk, "alice")
	if !wk.InQuicknote(AsUser("alice"), mine) || wk.InQuicknote(AsUser("alice"), old) || wk.InQuicknote(AsUser("alice"), theirs) || !wk.InQuicknote(Asker{}, old) {
		t.Error("with users: only the user's own; Zonewiki itself sees all")
	}
}

func TestHideNames(t *testing.T) {
	wk := testWiki(t, nil)
	msg := "Promote private/alice/2026-10-27_12-00-00_idea to idea (MCP)"
	if wk.HideNames(AsUser("bob"), msg, nil) != msg {
		t.Error("without users nothing is private")
	}
	withUsers(t, wk, "alice", "bob")
	for user, want := range map[string]string{
		"alice": msg,
		"bob":   "Promote a private page to idea (MCP)",
	} {
		if got := wk.HideNames(AsUser(user), msg, nil); got != want {
			t.Errorf("%s: %q", user, got)
		}
	}
	// Someone's own commit: a folder without its "/", and in another case.
	files := []string{"private/alice/how to quit/a.md", "private/alice/how to quit/deep and down/b.md"}
	for msg, want := range map[string]string{
		"moved private/alice/how to quit into notes":             "moved a private page into notes",
		"Move PRIVATE/Alice/how to quit/ to notes/x/":            "Move a private page to notes/x/",
		"moved PRIVATE/alice/how to quit/deep and down to notes": "moved a private page to notes",
		"private/alice/how to quitting stays as the pattern has": "a private page to quitting stays as the pattern has",
		// Letters whose small form takes fewer bytes, or more, leave every place where it is.
		"İ moved private/alice/how to quit into notes Ⱥ": "İ moved a private page into notes Ⱥ",
		"Ⱥ moved PRIVATE/alice/how to quit into notes ẞ": "Ⱥ moved a private page into notes ẞ",
	} {
		if got := wk.HideNames(AsUser("bob"), msg, files); got != want {
			t.Errorf("%q: %q, want %q", msg, got, want)
		}
		if got := wk.HideNames(AsUser("alice"), msg, files); got != msg {
			t.Errorf("alice reads her own: %q", got)
		}
	}
	if got := ReplaceName("İ éprivate/alice/x (1)  Ⱥ", "private/alice/x (1)", "a private page"); got != "İ éprivate/alice/x (1)  Ⱥ" {
		t.Errorf("a name that doesn't stand whole: %q", got)
	}
	// A folder of the reader's own stays named, whatever else of it is hidden (a file no one is shown).
	own := "Move private/bob/x y/ to private/bob/z/"
	if got := wk.HideNames(AsUser("bob"), own, []string{"private/bob/x y/.DS_Store", "private/bob/x y/a.md"}); got != own {
		t.Errorf("bob's own folder: %q", got)
	}
	for msg, want := range map[string]string{
		"Rename private/bob/a to private/alice/b.": "Rename private/bob/a to a private page.",
		// Only a path that starts there.
		"Rename notprivate/x to archive/x":       "Rename notprivate/x to archive/x",
		"Edit notes/private/alice/x":             "Edit notes/private/alice/x",
		"Upload private/alice/_assets/photo.png": "Upload a private page",
		"Move (private/alice/a) to x":            "Move (a private page) to x",
		"private/alice/a, private/bob/b":         "a private page, private/bob/b",
		// A folder made by hand in another case is the same user's (PlaceOf).
		"Rename Private/alice/a to x": "Rename a private page to x",
		// A name in any script, with spaces: hidden whole, up to what goes on
		// with the message.
		"Rename private/alice/gehälter-übersicht to notes":      "Rename a private page to notes",
		"Upload private/alice/_assets/Arztbrief März.pdf":       "Upload a private page",
		"Upload private/alice/_assets/Arztbrief März.pdf (MCP)": "Upload a private page (MCP)",
		"Move private/alice/a b/ to private/alice/c d/":         "Move a private page to a private page",
		"Rename private/alice/a to notes, then private/bob/b":   "Rename a private page to notes, then private/bob/b",
		// A task's file, of a task no one has (made yet, or any more): its
		// id and its name are no one's to read.
		"Upload _tasks/files/0a1b2c3d-0000-4000-8000-00000000abcd/_assets/scan.png": "Upload a task's file",
		"Upload x_tasks/files/0a1b/_assets/scan.png":                                "Upload x_tasks/files/0a1b/_assets/scan.png",
	} {
		if got := wk.HideNames(AsUser("bob"), msg, nil); got != want {
			t.Errorf("%q: %q", msg, got)
		}
	}
	// The commit's own files that bob may not see are taken out whole,
	// whatever their names hold; a longer name isn't cut by a shorter one.
	for _, c := range []struct {
		msg    string
		hidden []string
		want   string
	}{
		{"Upload private/alice/_assets/Brief to Mom (Kopie).pdf", []string{"private/alice/_assets/Brief to Mom (Kopie).pdf"},
			"Upload a private page"},
		{"Rename private/alice/Brief, 1 to brief", []string{"private/alice/Brief, 1.md"}, "Rename a private page to brief"},
		{"Rename private/alice/ab to private/alice/a", []string{"private/alice/a.md"}, "Rename a private page to a private page"},
		{"Share groups/dev/plan (alt) to plan", []string{"groups/dev/plan (alt).md"}, "Share a group's page to plan"},
		// A folder such a file is in, as a message writes one, reads as a
		// page does: whole too, the folders in it as well, and for several
		// files in one message.
		{"Move private/alice/how to quit/ to notes/x/ (MCP)",
			[]string{"private/alice/how to quit/a.md", "private/alice/how to quit/sub, two/b.md"}, "Move a private page to notes/x/ (MCP)"},
		{"Move groups/dev/how to quit/ to notes/x/", []string{"groups/dev/how to quit/a.md"}, "Move a group's page to notes/x/"},
		{"Move groups/dev/a, b (c)/ to groups/dev/“d” and 'é'/", []string{"groups/dev/a, b (c)/x.md", "groups/dev/“d” and 'é'/x.md", "groups/dev/“d” and 'é'/y.md"},
			"Move a group's page to a group's page"},
		{"Save private/alice/how to quit/sub, two/", []string{"private/alice/how to quit/sub, two/b.md"}, "Save a private page"},
		{"Move private/alice/in a/ to private/alice/in a/b and c/", []string{"private/alice/in a/x.md", "private/alice/in a/b and c/x.md"},
			"Move a private page to a private page"},
		// Not the folder of a file that is everyone's, nor a part of a path.
		{"Move notes/how to/ to private/alice/x/", []string{"notes/how to/a.md", "private/alice/x/a.md"}, "Move notes/how to/ to a private page"},
		{"Move xprivate/alice/a b/ to notes/", []string{"private/alice/a b/x.md"}, "Move xprivate/alice/a b/ to notes/"},
		// A place's own folder is its user's or group's name: by the pattern.
		{"The group dev is called ops: groups/dev/ is groups/ops/", []string{"groups/dev/a.md", "groups/ops/a.md"},
			"The group dev is called ops: a group's page"},
		{"Save 2 files in private/alice", []string{"private/alice/a b.md", "private/alice/c.md"}, "Save 2 files in a private page"},
	} {
		if got := wk.HideNames(AsUser("bob"), c.msg, c.hidden); got != c.want {
			t.Errorf("%q, %q: %q", c.msg, c.hidden, got)
		}
	}
	// Whose folder it is reads its name, also where the list of files holds
	// one of theirs (the watched changes' list: what they don't list).
	if msg := "Move private/alice/how to quit/ to notes/x/"; wk.HideNames(AsUser("alice"), msg, []string{"private/alice/how to quit/photo.png"}) != msg {
		t.Error("alice's own folder")
	}
	if got := FoldersWithin("private/alice/a b/c/d.md"); !slices.Equal(got, []string{"private/alice/a b/", "private/alice/a b/c/"}) || FoldersWithin("private/alice/d.md") != nil {
		t.Errorf("FoldersWithin: %q", got)
	}
	// alice sees her own names.
	if msg := "Upload private/alice/_assets/Arztbrief März.pdf"; wk.HideNames(AsUser("alice"), msg, nil) != msg {
		t.Error("alice's own upload")
	}
}

// What isn't a clean path, as git names a file with -z, is no one's to
// see: git's quoting of a name it printed without -z (which named no
// private folder), a backslash, a control character, a "." or ".." part.
func TestCanSeePathOnlyOfCleanPaths(t *testing.T) {
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice", "bob")
	for path, want := range map[string]bool{
		"private/alice/_assets/Arztbrief März.pdf": true, "private/alice/notes/": true, "notes/a b.md": true,
		`_assets/Offer "final".pdf`: true, `"notes".md`: false,
		`"private/alice/_assets/Arztbrief M\303\244rz.pdf"`: false, `"notes/K\303\274che.md"`: false,
		`notes/a\b.md`: false, "notes/a\nb.md": false, "notes/a\x1eb.md": false, "notes/../private/alice/x.md": false,
		"notes/./x.md": false, "/notes/x.md": false, "notes//x.md": false, "": false,
	} {
		if got := wk.CanSeePath(AsUser("alice"), path); got != want {
			t.Errorf("CanSeePath(alice, %q) = %v", path, got)
		}
		if strings.HasPrefix(path, "private/alice") && wk.CanSeePath(AsUser("bob"), path) {
			t.Errorf("CanSeePath(bob, %q)", path)
		}
	}
}

// Only a shared page taken into a private folder goes to fewer people.
func TestNarrowedBy(t *testing.T) {
	wk := testWiki(t, map[string]string{})
	withUsers(t, wk, "alice", "bob")
	for _, c := range []struct {
		from, to string
		want     bool
	}{
		{"ideas", "private/alice/ideas", true},
		{"ideas", "notes/ideas", false},
		{"private/alice/x", "private/alice/y", false},
		{"private/alice/x", "shared/x", false},
		{"ideas", "private/carol/ideas", true}, // no one's: hidden from everyone
	} {
		if got := len(wk.NarrowedBy(map[string]string{c.from: c.to})) > 0; got != c.want {
			t.Errorf("%s → %s: %v", c.from, c.to, got)
		}
	}
	wk.Settings().Users = nil
	if len(wk.NarrowedBy(map[string]string{"ideas": "private/alice/ideas"})) > 0 {
		t.Error("without users private/ is an ordinary folder")
	}
}

// A visit to Private whose home is there doesn't wait for a page write.
func TestPrivateHomeDoesntWaitForWrites(t *testing.T) {
	wk := testWiki(t, map[string]string{"private/alice/index": "# Alice\n"})
	s := *wk.Settings()
	s.Users = map[string]*User{"alice": {Name: "alice"}}
	wk.Current.Store(&s)
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
	done := make(chan int)
	go func() {
		mux := http.NewServeMux()
		web(wk).pageRoutes(mux) // as the route is registered
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, withUser(httptest.NewRequest("GET", "/private", nil), "alice"))
		done <- w.Code
	}()
	select {
	case code := <-done:
		if code != http.StatusFound {
			t.Errorf("%d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waited for PagesMu")
	}
}

// A place and the places within it: who sees one sees the other.
func TestPlaceWithin(t *testing.T) {
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice", "bob")
	shared, alice, bob, none := wk.PlaceOf("notes/x"), wk.PlaceOf("private/alice/x"), wk.PlaceOf("private/bob/x"), wk.PlaceOf("private/carol/x")
	if !shared.Shared() || alice.User() != "alice" || !alice.Own(wk, AsUser("alice")) || alice.Own(wk, AsUser("bob")) || none.User() != "" || none.Shared() ||
		none.Sees(wk, AsUser("alice")) || none.Sees(wk, Asker{}) || shared.Own(wk, AsUser("alice")) {
		t.Errorf("places %+v %+v %+v", shared, alice, none)
	}
	for _, c := range []struct {
		name string
		p, q Place
		want bool
	}{
		{"shared in shared", shared, shared, true}, {"alice in shared", alice, shared, true}, {"no one's in shared", none, shared, true},
		{"alice in alice", alice, wk.PlaceOf("private/alice/deep/y"), true},
		{"shared in alice", shared, alice, false}, {"alice in bob", alice, bob, false}, {"alice in no one's", alice, none, false},
		{"shared in no one's", shared, none, false},
	} {
		if got := c.p.Within(wk, c.q); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// withGroups: users as "name" or "name:group,group", and the groups made of
// groups (group → what it includes), as a settings file would give them.
func withGroups(t *testing.T, wk *Wiki, includes map[string][]string, users ...string) {
	t.Helper()
	s := wk.Settings()
	s.Users, s.Includes = map[string]*User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &User{Name: name}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
}

// A group's folder (docs/spec/users.md, Group pages): groups/<group>/ is
// its members', whoever they are now; anything else in groups/ no one's.
func TestGroupFolders(t *testing.T) {
	wk := testWiki(t, nil)
	withGroups(t, wk, map[string][]string{"product": {"dev", "design"}}, "alice:dev", "bob:design", "carol", "dana:ops", "eve:dev")
	wk.Settings().Users["dana"].Role = RoleAdmin
	wk.Settings().Users["eve"].Disabled = true
	for _, c := range []struct {
		slug               string
		kind               PlaceKind
		group              string
		alice, bob, others bool
	}{
		{"groups/dev/roadmap", OfGroup, "dev", true, false, false},
		{"Groups/Dev/Roadmap", OfGroup, "dev", true, false, false},
		{"groups/dev/deep/down/x", OfGroup, "dev", true, false, false},
		{"groups/design/x", OfGroup, "design", false, true, false},
		{"groups/product/x", OfGroup, "product", true, true, false}, // by way of dev, of design
		{"groups/nobody/x", OfGroup, "nobody", false, false, false}, // a group nobody is in: its folder all the same
		{"groups/dev", OfNoOne, "", false, false, false},            // a page beside the folders
		{"groups/Not_A_Group/x", OfNoOne, "", false, false, false},
		{"groups/ops/../dev/x", OfGroup, "dev", true, false, false}, // judged as it is opened, cleaned
		{"groups/dev/../../index", OfEveryone, "", true, true, true},
		{"groups", OfEveryone, "", true, true, true}, // a page named groups
		{"notes/groups/dev/x", OfEveryone, "", true, true, true},
		{"private/groups/dev/x", OfNoOne, "", false, false, false},
	} {
		p := wk.PlaceOf(c.slug)
		if p.Kind != c.kind || p.Group() != c.group || p.User() != "" {
			t.Errorf("PlaceOf(%s) = %+v", c.slug, p)
		}
		if wk.CanSee(AsUser("alice"), c.slug) != c.alice || wk.CanSee(AsUser("bob"), c.slug) != c.bob {
			t.Errorf("%s: alice %v bob %v", c.slug, wk.CanSee(AsUser("alice"), c.slug), wk.CanSee(AsUser("bob"), c.slug))
		}
		// carol is in no group, dana an admin in another, eve disabled, a visitor and Zonewiki's own "" in none.
		for _, who := range []string{"carol", "dana", "eve", Visitor, "", "nobody"} {
			if wk.CanSee(AsUser(who), c.slug) != c.others || wk.CanWrite(AsUser(who), c.slug) && !c.others {
				t.Errorf("%s: %q sees %v", c.slug, who, wk.CanSee(AsUser(who), c.slug))
			}
		}
	}
	for path, want := range map[string]bool{
		"groups/dev/roadmap.md": true, "groups/dev/_assets/a.png": true, "groups/design/_assets/a.png": false,
		"groups/_assets/a.png": false, "groups/product/x.md": true, "groups/nobody/x.md": false, "groups/loose.md": false,
	} {
		if wk.CanSeePath(AsUser("alice"), path) != want {
			t.Errorf("CanSeePath(alice, %s) != %v", path, want)
		}
		if wk.CanSeePath(AsUser("carol"), path) || wk.CanSeePath(AsUser(Visitor), path) {
			t.Errorf("%s: seen by someone in no group", path)
		}
	}
	// Whoever sees one place sees the other: to more people, never to fewer.
	shared, hers, dev, design, product, ops := wk.PlaceOf("x"), wk.PlaceOf("private/alice/x"), wk.PlaceOf("groups/dev/x"), wk.PlaceOf("groups/design/x"),
		wk.PlaceOf("groups/product/x"), wk.PlaceOf("groups/ops/x")
	for _, c := range []struct {
		name string
		p, q Place
		want bool
	}{
		{"hers in her group's", hers, dev, true}, {"hers in a group that includes hers", hers, product, true},
		{"hers in a group she isn't in", hers, design, false}, {"hers in shared", hers, shared, true},
		{"dev in shared", dev, shared, true}, {"dev in dev", dev, wk.PlaceOf("groups/dev/sub/y"), true},
		{"dev in product", dev, product, true}, {"design in product", design, product, true},
		{"product in dev", product, dev, false}, {"dev in design", dev, design, false}, {"dev in ops", dev, ops, false},
		{"dev in hers", dev, hers, false}, {"shared in dev", shared, dev, false}, {"shared in product", shared, product, false},
		{"no one's in dev", wk.PlaceOf("groups/loose"), dev, false},
	} {
		if got := c.p.Within(wk, c.q); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	// A commit message names no page of a group to who isn't in it.
	msg := "Rename groups/dev/roadmap to roadmap, and notgroups/dev/x"
	if got := wk.HideNames(AsUser("carol"), msg, nil); got != "Rename a group's page to roadmap, and notgroups/dev/x" {
		t.Errorf("HideNames for carol: %q", got)
	}
	if got := wk.HideNames(AsUser("alice"), msg, nil); got != msg {
		t.Errorf("HideNames for alice: %q", got)
	}
	// A group's guide is an admin's who is in the group; the others in it read it.
	withGroups(t, wk, nil, "alice:dev", "dana:dev", "frank")
	wk.Settings().Users["dana"].Role, wk.Settings().Users["frank"].Role = RoleAdmin, RoleAdmin
	for who, want := range map[string]bool{"alice": false, "dana": true, "frank": false} {
		if wk.CanWrite(AsUser(who), "groups/dev/AGENTS") != want || wk.CanWrite(AsUser(who), "groups/dev/sub/claude") != want {
			t.Errorf("%s writes the group's guide: %v", who, !want)
		}
	}
	if !wk.CanSee(AsUser("alice"), "groups/dev/AGENTS") || !wk.ReadOnly(AsUser("alice"), "groups/dev/AGENTS") || wk.ReadOnly(AsUser("frank"), "groups/dev/AGENTS") ||
		!wk.CanWrite(AsUser("alice"), "groups/dev/roadmap") || wk.ReadOnlyWhy(AsUser("alice"), "groups/dev/AGENTS").String() != MsgGroupGuide.With().String() {
		t.Error("the group's guide for an editor in it")
	}
	// Without users groups/ is an ordinary folder.
	wk.Settings().Users = nil
	if p := wk.PlaceOf("groups/dev/x"); !p.Shared() || !wk.CanSee(Asker{}, "groups/dev/x") {
		t.Error("groups/ without users")
	}
}

// An asker that only reads (an assistant's read-only connection) sees what
// its user sees and changes nothing: the permission model says so itself,
// whichever door asks.
func TestAReadOnlyAskerChangesNothing(t *testing.T) {
	wk := testWiki(t, map[string]string{"plans": "# Plans\n", "private/alice/diary": "# Diary\n", "private/bob/own": "# Own\n"})
	withUsers(t, wk, "alice", "bob")
	alice, reading := AsUser("alice"), Asker{Name: "alice", ReadOnly: true}
	for _, slug := range []string{"plans", "private/alice/diary"} {
		if !wk.CanSee(reading, slug) || !wk.CanWrite(alice, slug) {
			t.Errorf("%s: alice writes it, and reading she sees it", slug)
		}
		if wk.CanWrite(reading, slug) || !wk.ReadOnly(reading, slug) {
			t.Errorf("%s: written by an asker that only reads", slug)
		}
		if why := wk.ReadOnlyWhy(reading, slug).String(); why != MsgReadOnlyConnection.With().String() {
			t.Errorf("%s: told %q", slug, why)
		}
	}
	if wk.CanSee(reading, "private/bob/own") {
		t.Error("reading, alice sees bob's page")
	}
	if wk.MayWriteTasks(alice) != nil {
		t.Error("alice may not write tasks")
	}
	if rf, ok := RefusalOf(wk.MayWriteTasks(reading)); !ok || rf.Kind != RefusedReadOnly || rf.Text() != MsgReadOnlyConnection.With().String() {
		t.Errorf("tasks for an asker that only reads: %v", wk.MayWriteTasks(reading))
	}
	if !wk.ChangesNothing(reading) || wk.ChangesNothing(alice) {
		t.Error("ChangesNothing")
	}
	// The operations refuse, not only the doors.
	if err := wk.CreatePageOp(reading, "new", "# New\n", ""); err == nil {
		t.Error("a page made by an asker that only reads")
	}
	if _, _, _, err := wk.ChangePageOp(reading, "plans", "Update", "", func(string) (string, error) { return "# Changed\n", nil }); err == nil {
		t.Error("a page changed by an asker that only reads")
	}
	if _, err := wk.CreateTask(reading, JSONObj{"title": json.RawMessage(`"x"`)}, "Create task"); err == nil {
		t.Error("a task made by an asker that only reads")
	}
	if _, err := wk.ReorderTasks(reading, nil, OrderPos{At: "top"}, "Reorder tasks"); !refusedWith(err, RefusedReadOnly) {
		t.Errorf("tasks moved in the manual order by an asker that only reads: %v", err)
	}
	for _, tool := range toolsFor(wk).toolList(reading) {
		if name := tool["name"].(string); writeTool(name) {
			t.Errorf("an asker that only reads is given %s", name)
		}
	}
}

// An asker that was given less than its user sees: not their private place,
// or only some of their groups. Each only ever takes away.
func TestANarrowedAskerSeesLess(t *testing.T) {
	wk := testWiki(t, map[string]string{"plans": "# Plans\n", "private/alice/diary": "# Diary\n",
		"groups/dev/roadmap": "# Roadmap\n", "groups/ops/runbook": "# Runbook\n", "groups/hr/files": "# Files\n"})
	withUsers(t, wk, "alice", "bob")
	wk.Settings().Users["alice"].In = []string{"dev", "ops"}
	alice := AsUser("alice")
	sees := func(user Asker) string {
		var out []string
		for _, slug := range []string{"plans", "private/alice/diary", "groups/dev/roadmap", "groups/ops/runbook", "groups/hr/files"} {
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
		user Asker
		want string
	}{
		{alice, "plans private/alice/diary groups/dev/roadmap groups/ops/runbook"},
		{Asker{Name: "alice", NoPrivate: true}, "plans groups/dev/roadmap groups/ops/runbook"},
		{alice.WithGroups([]string{"dev"}), "plans private/alice/diary groups/dev/roadmap"},
		{alice.WithGroups(nil), "plans private/alice/diary"},
		{alice.WithGroups([]string{"hr", "dev"}), "plans private/alice/diary groups/dev/roadmap"}, // given a group she isn't in: nothing
		{Asker{Name: "alice", NoPrivate: true}.WithGroups(nil), "plans"},
	} {
		if got := sees(c.user); got != c.want {
			t.Errorf("%+v sees %q, want %q", c.user, got, c.want)
		}
	}
	narrowed := Asker{Name: "alice", NoPrivate: true}.WithGroups([]string{"dev"})
	if got := wk.GroupsFor(narrowed); !reflect.DeepEqual(got, []string{"dev"}) {
		t.Errorf("GroupsFor: %v", got)
	}
	if !wk.LacksPrivate(narrowed) || wk.LacksPrivate(alice) || wk.PlaceOf("private/alice/diary").Own(wk, narrowed) {
		t.Error("the private place of an asker that wasn't given it")
	}
	// A folder's watch (WatchKey): who was given less than its user sees
	// names only a folder it reaches, whichever groups it was given (also
	// all its user is in, or where they are in none); anyone else any folder.
	for _, c := range []struct {
		user    Asker
		folders string // of the six below, those it names
	}{
		{alice, "plans private/alice groups/dev groups/ops groups/hr private/bob"},
		{AsUser("bob"), "plans private/alice groups/dev groups/ops groups/hr private/bob"},
		{Asker{Name: "alice", ReadOnly: true}, "plans private/alice groups/dev groups/ops groups/hr private/bob"},
		{Asker{Name: "alice", NoPrivate: true}, "plans groups/dev groups/ops"},
		{alice.WithGroups([]string{"dev"}), "plans private/alice groups/dev"},
		{alice.WithGroups([]string{"ops", "dev"}), "plans private/alice groups/dev groups/ops"},
		{alice.WithGroups([]string{"dev", "ops", "hr"}), "plans private/alice groups/dev groups/ops"},
		{alice.WithGroups(nil), "plans private/alice"},
		{narrowed, "plans groups/dev"},
		{Asker{Name: "bob", NoPrivate: true}, "plans"},
		{AsUser("bob").WithGroups(nil), "plans private/bob"},
	} {
		var got []string
		for _, folder := range []string{"plans", "private/alice", "groups/dev", "groups/ops", "groups/hr", "private/bob"} {
			if key := wk.WatchKey(c.user, "", folder); key == folder+"/" {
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
	// to a name its mover could have named: alice's watch of groups/ and of
	// ops's folder stay when one given dev alone moves groups/ away, and
	// what it reaches follows; she herself carries all that moved.
	keys := func() string {
		got := slices.Sorted(maps.Keys(wk.WatchesOf("alice").Watch))
		return strings.Join(got, " ")
	}
	for _, key := range []string{"groups/", "groups/dev/", "groups/ops/"} {
		wk.SetWatch(alice, key, true)
	}
	onlyDev := alice.WithGroups([]string{"dev"})
	moved := map[string]string{"groups/dev/roadmap": "z/dev/roadmap"}
	if wk.WatchesMoved(onlyDev, moved, "groups", "z", false); keys() != "groups/ groups/ops/ z/dev/" {
		t.Errorf("after one given dev moved groups/ to z/: %s", keys())
	}
	back := map[string]string{"z/dev/roadmap": "groups/dev/roadmap"}
	if wk.WatchesMoved(onlyDev, back, "z", "groups", false); keys() != "groups/ groups/dev/ groups/ops/" {
		t.Errorf("and back: %s", keys())
	}
	if wk.WatchesMoved(alice, moved, "groups", "z", false); keys() != "groups/ops/ z/ z/dev/" {
		t.Errorf("after alice moved groups/ to z/: %s", keys())
	}
	// Lists and tasks follow the places: a private one with the private
	// place, a group's with the group, a shared one always.
	private, ofDev, ofOps, shared := ListInfo{Name: "own", Owner: "alice"}, ListInfo{Name: "d", Owner: "@dev"},
		ListInfo{Name: "o", Owner: "@ops"}, ListInfo{Name: "s"}
	if wk.CanSeeList(narrowed, private) || !wk.CanSeeList(narrowed, ofDev) || wk.CanSeeList(narrowed, ofOps) || !wk.CanSeeList(narrowed, shared) {
		t.Error("lists for a narrowed asker")
	}
	if !wk.CanSeeList(alice, ofOps) {
		t.Error("a group's list for one of its members")
	}
	if wk.CanSeeTask(narrowed, &Task{ID: "x", Owner: "alice"}) || !wk.CanSeeTask(alice, &Task{ID: "x", Owner: "alice"}) {
		t.Error("a private task for an asker without the private place")
	}
	if !wk.CanSeeTask(narrowed, &Task{ID: "x", Owner: "@dev"}) || wk.CanSeeTask(narrowed, &Task{ID: "x", Owner: "@ops"}) {
		t.Error("a group's task for a narrowed asker")
	}
}

// What SafePath opens is the file the slug names, which PlaceOf judged: no
// symlink on the way to it (a shared name linking to a private page, a
// folder linking to a private folder, a link out of the wiki), no name a
// file system reads as another (Windows' '\', its dropped trailing '.' and
// ' ', its ':' and its devices' names: TestWindowsReadsNoNameAsAnother);
// IterPages lists none of those; and PlaceOf folds the case of
// private/ and groups/ as a case-insensitive volume does.
func TestSafePathOpensWhatPlaceOfJudged(t *testing.T) {
	wk := testWiki(t, map[string]string{"notes/a": "# A\n", "private/alice/diary": "# Diary\n", "odd./x": "# Odd\n", "dots.": "# Dots\n"})
	withUsers(t, wk, "alice", "bob")
	root := wk.Cfg.Data
	for link, target := range map[string]string{
		"leak.md": filepath.Join(root, "private/alice/diary.md"), "peek": filepath.Join(root, "private/alice"),
		"notes/passwd.md": "/etc/passwd", "state": filepath.Join(root, ".zone"), "dangling.md": filepath.Join(root, "nowhere.md"),
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range []string{"leak", "peek/diary", "peek/new", "notes/passwd", "state/config", "dangling",
		`private\alice\diary`, "private./alice/diary", "private /alice/diary", "odd./x", "dots.", "notes/a ",
		"", ".", "..", "../x", "notes/../../x", "/etc/passwd"} {
		if p := wk.SafePath(slug); p != "" {
			t.Errorf("SafePath(%q) = %s", slug, p)
		}
	}
	for slug, file := range map[string]string{"notes/a": "notes/a.md", "notes/new": "notes/new.md", "notes/": "notes.md",
		"notes//a": "notes/a.md", "private/alice/./diary": "private/alice/diary.md", "private/alice/..": "private.md"} {
		if p := wk.SafePath(slug); p != filepath.Join(root, filepath.FromSlash(file)) {
			t.Errorf("SafePath(%q) = %q, want %s", slug, p, file)
		}
	}
	// What a slug ending in .. opens (private.md, beside the folders) is what it is judged as.
	if !wk.PlaceOf("private/alice/..").Shared() {
		t.Error("private/alice/.. is judged other than the page it opens")
	}
	var slugs []string
	for _, p := range wk.IterPages() {
		slugs = append(slugs, p.Slug)
	}
	if slices.Sort(slugs); !slices.Equal(slugs, []string{"notes/a", "private/alice/diary"}) {
		t.Errorf("IterPages: %q", slugs)
	}
	// A wiki whose folder is a symlink finds its pages all the same.
	link := filepath.Join(t.TempDir(), "wiki")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	wk.Cfg.Data = link
	if p := wk.SafePath("notes/a"); p != filepath.Join(root, "notes/a.md") {
		t.Errorf("through a linked wiki folder: %q", p)
	}
	wk.Cfg.Data = root
	for rel, want := range map[string]Place{"PRIVATE/alice/x": {OfUser, "alice"}, "Private/Alice/x": {OfUser, "alice"},
		"Groups/Dev/x": {OfGroup, "dev"}, "groupſ/dev/x": {OfGroup, "dev"}, "privateſ/alice/x": Everyone()} {
		if p := wk.PlaceOf(rel); p != want {
			t.Errorf("PlaceOf(%q) = %+v, want %+v", rel, p, want)
		}
	}
}

// A name Windows would read as another file, a stream or a device is no
// page's or folder's on any system (a wiki's files are copied and cloned):
// SafePath opens none, IterPages lists none. An upload may have a ':'
// (a screenshot named by the time), but no device's name.
func TestWindowsReadsNoNameAsAnother(t *testing.T) {
	wk := testWiki(t, map[string]string{"notes/a": "# A\n", "nul": "# Nul\n", "aux/x": "# X\n", "notes/10:30": "# Time\n", "COM1.old": "# Port\n"})
	withUsers(t, wk, "alice")
	for _, slug := range []string{"nul", "NUL", "con", "prn", "aux", "aux/x", "notes/aux", "com1", "COM9", "lpt0", "com¹", "conin$", "CONOUT$",
		"nul.old", "notes/con.backup", "nul .x", "notes/10:30", "a:b", "notes:x/a", "notes/a:$DATA"} {
		if p := wk.SafePath(slug); p != "" {
			t.Errorf("SafePath(%q) = %s", slug, p)
		}
	}
	// Names that only look like one.
	for _, slug := range []string{"console", "nulls", "com", "com10", "lpt", "auxiliary", "notes/con-artists", "icon", "x.nul", "com1x"} {
		if wk.SafePath(slug) == "" {
			t.Errorf("SafePath(%q) refused", slug)
		}
	}
	var slugs []string
	for _, p := range wk.IterPages() {
		slugs = append(slugs, p.Slug)
	}
	if !slices.Equal(slugs, []string{"notes/a"}) {
		t.Errorf("IterPages: %q", slugs)
	}
	for name, want := range map[string]bool{"shot 10:30.png": true, "console.log": true, "nul": false, "NUL.png": false, "aux.tar.gz": false, "com3.txt": false} {
		if got := UploadNamed(name); got != want {
			t.Errorf("UploadNamed(%q) = %v", name, got)
		}
	}
}

// What UploadPath gives, for every door to an upload, is the file the name
// says in the place's uploads: no '\' (which leads out of the folder on
// Windows) or other name SafePath refuses, no file or folder reached
// through a symlink; validName refuses a '\' too.
func TestUploadPathIsTheNamesOwnFile(t *testing.T) {
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice", "bob")
	root := wk.Cfg.Data
	for _, dir := range []string{"_assets", "private/alice/_assets", "private/bob"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "private/alice/_assets/photo.png"), []byte("hers"), 0o666); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		"_assets/leak.png":    filepath.Join(root, "private/alice/_assets/photo.png"),
		"_assets/passwd.txt":  "/etc/passwd",
		"_assets/gone.png":    filepath.Join(root, "nowhere.png"),
		"private/bob/_assets": filepath.Join(root, "private/alice/_assets"),
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	shared, bob, alice := Everyone(), Place{OfUser, "bob"}, Place{OfUser, "alice"}
	for _, c := range []struct {
		p    Place
		name string
	}{
		{shared, "leak.png"}, {shared, "passwd.txt"}, {shared, "gone.png"}, {bob, "photo.png"}, {bob, "new.png"},
		{bob, `..\alice\_assets\photo.png`}, {shared, `a\..\..\private\alice\_assets\photo.png`},
		{shared, ".."}, {shared, ".git"}, {shared, "a/b.png"}, {shared, "pic."}, {shared, "pic "}, {shared, ""},
	} {
		if p, ok := wk.UploadPath(c.p, c.name); ok {
			t.Errorf("UploadPath(%v, %q) = %s", c.p, c.name, p)
		}
	}
	if p, ok := wk.UploadPath(alice, "photo.png"); !ok || p != filepath.Join(root, "private/alice/_assets/photo.png") {
		t.Errorf("her own upload: %q %v", p, ok)
	}
	if p, ok := wk.UploadPath(shared, "new.png"); !ok || p != filepath.Join(root, "_assets/new.png") {
		t.Errorf("a new shared upload: %q %v", p, ok)
	}
	if UploadName(`C:\Users\bob\pic.png`) != "" || UploadName("pic.") != "" || UploadName("dir/pic.png") != "pic.png" {
		t.Error("UploadName")
	}
	if validName(`..\..\etc\passwd`) {
		t.Error(`validName takes a '\'`)
	}
}

// A name a group went by is its own to take back, and no other group's: not
// a new group's, nor another's renamed, though the name's folder has no
// history yet. A group that went by a name and was renamed before it had a
// page left the name free, and took it back with the next group's past
// once that one had moved on. Two groups that went by one name (a wiki
// from before) take it back neither.
func TestANameAGroupWentByIsTakenForOthers(t *testing.T) {
	wk := testWiki(t, nil)
	s := wk.Settings()
	s.Was = map[string][]string{"zzz": {"finance"}}
	if !wk.GroupNameTaken(s, "finance", "") {
		t.Error("a new group takes a name zzz went by")
	}
	if !wk.GroupNameTaken(s, "finance", "people") {
		t.Error("another group's rename takes a name zzz went by")
	}
	if wk.GroupNameTaken(s, "finance", "zzz") {
		t.Error("zzz can't take its own name back")
	}
	if wk.GroupNameTaken(s, "fresh", "") {
		t.Error("a name nothing went by is taken")
	}
	s.Was["people"] = []string{"finance"}
	if !wk.GroupNameTaken(s, "finance", "zzz") || !wk.GroupNameTaken(s, "finance", "people") {
		t.Error("one of two groups that went by a name takes it back")
	}
}

// A place nobody named is no one's (place's zero value), so code that
// forgets whose something is shows it to nobody: in each way the code comes
// by such a place, no asker sees it, with users and without, and it is
// nothing a shared place is. The paths that name no place are no one's as
// they were, and what is everyone's still is: it says so (everyone).
func TestAPlaceNobodyNamedIsNoOnes(t *testing.T) {
	wk := testWiki(t, nil)
	root := wk.Cfg.Data
	if err := os.MkdirAll(filepath.Join(root, "_assets"), 0o777); err != nil {
		t.Fatal(err)
	}
	askers := func() []Asker {
		alice := AsUser("alice")
		return []Asker{alice, AsUser("bob"), AsUser("dana"), AsUser("vera"), AsUser(Visitor), AsUser("carol"), {},
			{Name: "alice", NoPrivate: true}, {Name: "alice", ReadOnly: true}, alice.WithGroups(nil), alice.WithGroups([]string{"dev"})}
	}
	// Unnamed, each way there is.
	var unset Place
	unnamed := func() map[string]Place {
		noTask, _ := wk.TaskUploadPlace(AsUser("alice"), "no task's id")
		noUpload, _, _ := wk.UploadOf("notes/x.md")
		return map[string]Place{
			"place{}":                    {},
			"a variable":                 unset,
			"a key a map doesn't have":   map[string]Place{"_assets/a.png": Everyone()}["_assets/b.png"],
			"a field":                    ImportInto{}.Up,
			"a DocPlace":                 DocPlace{}.Place,
			"a DocPlace of tasks":        DocPlace{Tasks: true}.Place,
			"a task's upload, of no id":  noTask,
			"a file that is no upload's": noUpload,
		}
	}
	noOnes := func(how string, p Place) {
		t.Helper()
		for _, user := range askers() {
			if p.Sees(wk, user) || p.Own(wk, user) || p.Theirs(wk, user) {
				t.Errorf("%s: seen by %+v", how, user)
			}
		}
		if p.Shared() || p.Folder() != "" || p.User() != "" || p.Group() != "" || p == Everyone() {
			t.Errorf("%s: shared %v, folder %q, user %q, group %q", how, p.Shared(), p.Folder(), p.User(), p.Group())
		}
		if who, name := wk.PlaceWho(p).String(), PlaceName(p); who != "nobody" || name != "" || len(wk.PlaceSeers(p)) != 0 {
			t.Errorf("%s: for %s, in:%s, seen by %v", how, who, name, wk.PlaceSeers(p))
		}
		if path, ok := wk.UploadPath(p, "a.png"); ok {
			t.Errorf("%s: its upload is %s", how, path)
		}
		for _, q := range []Place{Everyone(), wk.PlaceOf("private/alice/x"), wk.PlaceOf("groups/dev/x"), PlaceOfTask("t1"), p} {
			if q.Within(wk, p) {
				t.Errorf("%s: %+v is within it", how, q)
			}
		}
	}
	// What is everyone's: every asker sees it, and it is not the place nobody named.
	everyones := func(how string, p Place) {
		t.Helper()
		for _, user := range askers() {
			if !p.Sees(wk, user) {
				t.Errorf("%s: not seen by %+v", how, user)
			}
		}
		if !p.Shared() || p != Everyone() || p == (Place{}) || p.Folder() != "" || PlaceName(p) != textsearch.PlaceEveryone ||
			!p.Within(wk, Everyone()) || !wk.PlaceOf("private/alice/x").Within(wk, p) {
			t.Errorf("%s: %+v isn't everyone's", how, p)
		}
		if path, ok := wk.UploadPath(p, "a.png"); !ok || path != filepath.Join(root, "_assets/a.png") {
			t.Errorf("%s: its upload is %q, %v", how, path, ok)
		}
	}
	sharedUploads := func(how string, user Asker) {
		t.Helper()
		if p, ok := wk.UploadPlace(user, "notes/x"); !ok {
			t.Errorf("%s: no upload for a shared page", how)
		} else {
			everyones(how+": a shared page's uploads", p)
		}
		if p, name, ok := wk.UploadOf("_assets/a.png"); !ok || name != "a.png" {
			t.Errorf("%s: _assets/a.png is no upload", how)
		} else {
			everyones(how+": the wiki's uploads", p)
		}
		if !wk.CanSeePath(user, "_assets/a.png") {
			t.Errorf("%s: %+v doesn't see the wiki's uploads", how, user)
		}
	}

	// Without users everything is everyone's, and a place nobody named still no one's.
	for how, p := range unnamed() {
		noOnes("without users, "+how, p)
	}
	for _, slug := range []string{"index", "notes/x", "notes/deep/down/x", "private", "groups", "private/alice/diary", "private/x", "groups/dev/x", "groups/x"} {
		everyones("without users, "+slug, wk.PlaceOf(slug))
		everyones("without users, the doc "+slug, wk.PlaceOfDoc(&SearchDoc{Slug: slug}).Place)
		if !wk.CanSee(Asker{}, slug) || !wk.CanWrite(Asker{}, slug) || !wk.CanSeePath(Asker{}, slug+".md") || !wk.PlaceOfDoc(&SearchDoc{Slug: slug}).Shared() {
			t.Errorf("without users, %s isn't everyone's", slug)
		}
	}
	for _, owner := range []Owner{"", "alice", "@dev"} {
		everyones("without users, the tasks of "+strconv.Quote(owner.String()), wk.OwnerPlace(owner))
		if !wk.CanSeeTask(Asker{}, &Task{ID: "t1", Owner: owner}) || !wk.CanSeeList(Asker{}, ListInfo{Name: "l", Owner: owner}) {
			t.Errorf("without users, the tasks of %q aren't everyone's", owner)
		}
	}
	if p, ok := wk.TaskUploadPlace(Asker{}, "t1"); !ok {
		t.Error("without users, no upload for a task")
	} else {
		everyones("without users, a task's uploads", p)
	}
	sharedUploads("without users", Asker{})

	// With users.
	withGroups(t, wk, nil, "alice:dev", "bob", "dana", "vera")
	wk.Settings().Users["dana"].Role, wk.Settings().Users["vera"].Role = RoleAdmin, RoleViewer
	for how, p := range unnamed() {
		noOnes(how, p)
	}
	if p, ok := wk.UploadPlace(AsUser("bob"), "private/alice/x"); ok {
		t.Error("bob uploads for alice's page")
	} else {
		noOnes("an upload that is refused", p)
	}
	// A path that names no place is no one's, as it was.
	for _, slug := range []string{"private/x", "private/carol/x", "private/alice", "private/groups/dev/x", "groups/x", "groups/dev",
		"groups/Not_A_Group/x", "private/alice/../bob/../x"} {
		noOnes(slug, wk.PlaceOf(slug))
		noOnes("the doc "+slug, wk.PlaceOfDoc(&SearchDoc{Slug: slug}).Place)
		for _, user := range askers() {
			if wk.CanSee(user, slug) || wk.CanWrite(user, slug) || wk.CanSeePath(user, slug+".md") {
				t.Errorf("%s: seen by %+v", slug, user)
			}
		}
	}
	noOnes("the tasks of what can be no group", wk.OwnerPlace("@Not_A_Group"))
	for _, user := range askers() {
		if wk.CanSeeTask(user, &Task{ID: "t1", Owner: "@Not_A_Group"}) || wk.CanSeeList(user, ListInfo{Name: "l", Owner: "@Not_A_Group"}) {
			t.Errorf("the tasks of what can be no group: seen by %+v", user)
		}
	}
	// And what is everyone's still is.
	for _, slug := range []string{"index", "notes/x", "notes/deep/down/x", "private", "groups", "notes/private/alice/x", "privately/x"} {
		everyones(slug, wk.PlaceOf(slug))
		everyones("the doc "+slug, wk.PlaceOfDoc(&SearchDoc{Slug: slug}).Place)
		for _, user := range askers() {
			if !wk.CanSee(user, slug) || !wk.CanSeePath(user, slug+".md") {
				t.Errorf("%s: not seen by %+v", slug, user)
			}
		}
		if !wk.CanWrite(AsUser("alice"), slug) || !wk.PlaceOfDoc(&SearchDoc{Slug: slug}).Shared() {
			t.Errorf("%s: not alice's to write, or not among the shared docs", slug)
		}
	}
	everyones("a shared list's tasks", wk.OwnerPlace(""))
	everyones("the readers of a shared list's tasks", wk.TaskReaders(""))
	for _, name := range []string{"alice", "bob", "dana", "vera"} {
		if user := AsUser(name); !wk.CanSeeTask(user, &Task{ID: "t1"}) || !wk.CanSeeList(user, ListInfo{Name: "l"}) {
			t.Errorf("a shared list's tasks: not seen by %s", name)
		}
		sharedUploads(name, AsUser(name))
	}
}

// Who writes at a place (Place.Writes; of its tasks, MayWriteTasksAt): the
// account's role and what a connection was let do, the same in every place,
// also in one the asker doesn't see: it is asked beside who sees the place
// (CanWrite, CanWriteList), never instead. Asked here of each kind of place
// as each kind of asker: the answer is the asker's, whichever the place.
func TestWhoWritesAtAPlace(t *testing.T) {
	wk := testWiki(t, map[string]string{"plans": "# Plans\n", "private/alice/diary": "# Diary\n", "private/bob/own": "# Own\n",
		"groups/dev/roadmap": "# Roadmap\n", "groups/ops/runbook": "# Runbook\n"})
	places := []struct {
		what string
		p    func() Place
	}{
		{"everyone's", Everyone},
		{"alice's own", func() Place { return wk.PlaceOf("private/alice/diary") }},
		{"bob's own", func() Place { return wk.PlaceOf("private/bob/own") }},
		{"the group dev's", func() Place { return wk.PlaceOf("groups/dev/roadmap") }},
		{"the group ops's", func() Place { return wk.PlaceOf("groups/ops/runbook") }},
		{"a shared list's", func() Place { return wk.OwnerPlace("") }},
		{"alice's tasks'", func() Place { return wk.OwnerPlace("alice") }},
		{"the group dev's tasks'", func() Place { return wk.OwnerPlace("@dev") }},
		{"a task's files'", func() Place { return PlaceOfTask("t1") }},
		{"no one's", func() Place { return wk.PlaceOf("private/nobody/x") }},
		{"no one's, unnamed", func() Place { return Place{} }},
	}
	type who struct {
		what   string
		user   Asker
		writes bool   // Place.Writes, in every place
		tasks  string // MayWriteTasksAt's refusal, in every place; "": none
	}
	check := func(when string, askers []who) {
		t.Helper()
		for _, a := range askers {
			for _, pl := range places {
				p := pl.p()
				if got := p.Writes(wk, a.user); got != a.writes {
					t.Errorf("%s, %s at %s place: writes %v, want %v", when, a.what, pl.what, got, a.writes)
				}
				err := wk.MayWriteTasksAt(a.user, p)
				if a.tasks == "" {
					if err != nil {
						t.Errorf("%s, %s at %s place: tasks refused: %v", when, a.what, pl.what, err)
					}
				} else if rf, ok := RefusalOf(err); !ok || rf.Kind != RefusedReadOnly || rf.Text() != a.tasks {
					t.Errorf("%s, %s at %s place: tasks: %v, want refused read-only with %q", when, a.what, pl.what, err, a.tasks)
				}
				// The same as asked of the user alone, where there is no place.
				if alone := wk.MayWriteTasks(a.user); (alone == nil) != (err == nil) || alone != nil && alone.Error() != err.Error() {
					t.Errorf("%s, %s at %s place: tasks: %v, of the user alone %v", when, a.what, pl.what, err, alone)
				}
				if p.Writes(wk, a.user) == wk.ChangesNothing(a.user) {
					t.Errorf("%s, %s at %s place: writes, and changes nothing", when, a.what, pl.what)
				}
			}
		}
	}

	// Without users: everyone writes everywhere.
	check("without users", []who{{"the wiki's one user", Asker{}, true, ""}})
	for _, slug := range []string{"plans", "private/alice/diary", "groups/dev/roadmap"} {
		if !wk.CanWrite(Asker{}, slug) {
			t.Errorf("without users, %s isn't written", slug)
		}
	}
	if !wk.CanWriteList(Asker{}, ListInfo{Name: "l", Owner: "alice"}) {
		t.Error("without users, a list isn't written")
	}

	withGroups(t, wk, nil, "alice:dev", "bob:ops", "dana", "vera:dev")
	wk.Settings().Users["dana"].Role, wk.Settings().Users["vera"].Role = RoleAdmin, RoleViewer
	alice := AsUser("alice")
	users := []who{
		{"an editor", alice, true, ""},
		{"an admin", AsUser("dana"), true, ""},
		{"a viewer", AsUser("vera"), false, MsgReadOnly.With().String()},
		{"a connection that only reads", Asker{Name: "alice", ReadOnly: true}, false, MsgReadOnlyConnection.With().String()},
		{"a viewer's connection that only reads", Asker{Name: "vera", ReadOnly: true}, false, MsgReadOnly.With().String()},
		{"a connection without the private place", Asker{Name: "alice", NoPrivate: true}, true, ""},
		{"a connection without a group", Asker{Name: "alice", OnlyGroups: true}, true, ""},
	}
	check("with users", users)
	// A visitor, who is there only in a public wiki: of pages by how it is
	// public, of tasks never.
	wk.Cfg.Public = PublicView
	check("public to read", append(users, who{"a visitor", AsUser(Visitor), false, MsgVisitor.With().String()}))
	wk.Cfg.Public = PublicEdit
	check("public to edit", append(users, who{"a visitor", AsUser(Visitor), true, MsgVisitor.With().String()}))
	wk.Cfg.Public = ""

	// Asked beside who sees the place: CanWrite and CanWriteList are both.
	for _, c := range []struct {
		user  Asker
		slug  string // a page
		owner Owner  // the owner of a list in the same place
		sees  bool
	}{
		{alice, "plans", "", true},
		{alice, "private/alice/diary", "alice", true},
		{alice, "private/bob/own", "bob", false},
		{alice, "groups/dev/roadmap", "@dev", true},
		{alice, "groups/ops/runbook", "@ops", false},
		{AsUser("dana"), "groups/dev/roadmap", "@dev", false},
		{AsUser("vera"), "plans", "", true},
		{AsUser("vera"), "groups/dev/roadmap", "@dev", true},
		{Asker{Name: "alice", ReadOnly: true}, "private/alice/diary", "alice", true},
		{Asker{Name: "alice", NoPrivate: true}, "private/alice/diary", "alice", false},
		{Asker{Name: "alice", NoPrivate: true}, "plans", "", true},
		{Asker{Name: "alice", OnlyGroups: true}, "groups/dev/roadmap", "@dev", false},
	} {
		p, l := wk.PlaceOf(c.slug), ListInfo{Name: "l", Owner: c.owner}
		if wk.CanSee(c.user, c.slug) != c.sees || wk.CanSeeList(c.user, l) != c.sees {
			t.Errorf("%+v sees %s and the list of %q: want %v", c.user, c.slug, c.owner, c.sees)
		}
		if got, want := wk.CanWrite(c.user, c.slug), c.sees && p.Writes(wk, c.user); got != want {
			t.Errorf("%+v writes %s: %v, want %v (sees it, and writes there)", c.user, c.slug, got, want)
		}
		if got, want := wk.CanWriteList(c.user, l), c.sees && wk.MayWriteTasksAt(c.user, wk.OwnerPlace(c.owner)) == nil; got != want {
			t.Errorf("%+v writes the list of %q: %v, want %v (sees it, and writes tasks there)", c.user, c.owner, got, want)
		}
		if c.sees && !p.Writes(wk, c.user) && !wk.ReadOnly(c.user, c.slug) {
			t.Errorf("%+v, who sees %s and writes nothing there: not read-only", c.user, c.slug)
		}
	}
	// A visitor edits what is everyone's, and no task.
	wk.Cfg.Public = PublicEdit
	if v := AsUser(Visitor); !wk.CanWrite(v, "plans") || wk.CanWrite(v, "groups/dev/roadmap") || wk.CanWriteList(v, ListInfo{Name: "l"}) {
		t.Error("a visitor of a wiki public to edit: the shared page, and nothing else")
	}
	wk.Cfg.Public = PublicView
	if v := AsUser(Visitor); wk.CanWrite(v, "plans") || !wk.ReadOnly(v, "plans") || wk.ReadOnlyWhy(v, "plans").String() != MsgVisitor.With().String() || wk.CanWriteList(v, ListInfo{Name: "l"}) {
		t.Error("a visitor of a wiki public to read")
	}
}
