package access

import (
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A wiki not named yet has no users: a place is what its path says
// (spaces/ no one's but a made space's folder, which has no file, so no
// one is in it either), and the main space is as its file says (here
// everyone, as testAccess writes it).
func TestAccessNotNamedYet(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	if !ac.CanSee(Asker{}, "main/index") || !ac.CanWrite(Asker{}, "main/index") || !ac.CanSeePath(Asker{}, "main/notes/_assets/a.png") {
		t.Error("the main space isn't as its file says")
	}
	for slug, kind := range map[string]place.PlaceKind{"~/alice/home/diary": place.OfNoOne, "~/x/home": place.OfNoOne, "dev/x": place.OfSpace} {
		if p := ac.PlaceOf(slug); p.Kind != kind || ac.CanSee(Asker{}, slug) || ac.CanWrite(Asker{}, slug) || ac.CanSee(AsUser("alice"), slug) {
			t.Errorf("%s: %+v, seen or written", slug, p)
		}
	}
	for _, rel := range []string{"~/alice/home/_tasks/tasks.json", "~/alice/home/_assets/a.png", ".zone/config"} {
		if ac.CanSeePath(Asker{}, rel) {
			t.Errorf("%s seen", rel)
		}
	}
}

func TestAccessWithUsers(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withUsers(t, ac, "alice", "mary-ann")
	for _, c := range []struct {
		slug, owner string
		private     bool
		alice, bob  bool
	}{
		{"main/index", "", false, true, true},
		{"main/private", "", false, true, true}, // a page of the name of 0.7's folder: the main space's
		{"~", "", true, false, false},
		{"main/privately/x", "", false, true, true},
		{"main/spacesx/~alice/x", "", false, true, true},
		{"main/notes/~/alice/home/x", "", false, true, true},
		{"~/alice/home/diary", "alice", true, true, false},
		{"~/Alice/Home/Diary", "", true, false, false}, // a store's key is exact: another case is no one's
		{"~/alice/home", "", true, false, false},       // a page beside the folders: no one's
		{"~/alice", "", true, false, false},
		{"~/carol/home/x", "", true, false, false},
		{"~/mary-ann/home/x", "mary-ann", true, false, false},
		{"alice/x", "", true, false, false}, // a space alice that isn't: no user's
		{"~/x/home", "", true, false, false},
		{"~/~alice/home/x", "", true, false, false},
		// The users' folders before they had their own folder under ~/: no one's, no other spelling of hers.
		{"~alice/diary", "", true, false, false},
		{"~Alice/Diary", "", true, false, false},
		{"~alice", "", true, false, false},
		{"~/alice/home/../../~alice/diary", "", true, false, false},
		{"~/alice/home/../../../~alice/diary", "", true, false, false},
		{"%7Ealice/x", "", true, false, false}, // a path is judged as the file system names it: percent-encoding is a route's
		{"~/ALICE/home/x", "", true, false, false},
		{"~/alice/home//diary", "", true, false, false}, // unclean: no one's (below)
		// Where Zonewiki 0.7 kept a user's pages, and where 0.8 kept spaces: the main space's as any folder, whoever it names.
		{"main/private/alice/diary", "", false, true, true},
		{"main/Private/Alice/Diary", "", false, true, true},
		{"main/private/~alice/diary", "", false, true, true},
		{"main/groups/alice/diary", "", false, true, true},
		{"main/GROUPS/x", "", false, true, true},
		{"main/spaces/~/alice/diary", "", false, true, true},
		// An unclean rel is no one's at PlaceOf (place.StoreOf), whatever it
		// would clean to: never another's, never everyone's.
		{"~/bob/../alice/home/diary", "", true, false, false},
		{"~/bob/home/../alice/diary", "", true, false, false},
		{"~/alice/../bob/home/x", "", true, false, false},
		{"~/alice/home/../../../main/private/alice/x", "", true, false, false},
		{"~/alice/home/./diary", "", true, false, false},
		{"main/notes/../../~/alice/home/x", "", true, false, false},
		{"~/alice/home/../../../main/index", "", true, false, false},
		{"~/alice/home/../../../index", "", true, false, false},
	} {
		if p := ac.PlaceOf(c.slug); p.User() != c.owner || p.Shared() == c.private {
			t.Errorf("PlaceOf(%s) = %+v", c.slug, p)
		}
		if ac.CanSee(AsUser("alice"), c.slug) != c.alice || ac.CanSee(AsUser("bob"), c.slug) != c.bob || ac.CanWrite(AsUser("alice"), c.slug) != c.alice {
			t.Errorf("%s: alice %v bob %v", c.slug, ac.CanSee(AsUser("alice"), c.slug), ac.CanSee(AsUser("bob"), c.slug))
		}
		if ac.CanSee(Asker{}, c.slug) != !c.private {
			t.Errorf("%s: no user", c.slug)
		}
	}
	for path, want := range map[string]bool{
		"main/index.md": true, "~/alice/home/diary.md": true, "~/bob/home/x.md": false, "~/alice/home/img.png": true,
		"main/_assets/a.png": true, "~/alice/home/_assets/a.png": true, "~/mary-ann/home/_assets/a.png": false,
		"~/_assets/a.png": false, "main/_tasks/tasks.json": true, "~/alice/home/_tasks/tasks.json": true,
		"~/mary-ann/home/_tasks/tasks.json": false, "main/_tasks/users.json": true,
		"main/private/alice/diary.md": true, "main/private/alice/_assets/a.png": true, "main/private/alice/_tasks/tasks.json": true, // the main space's
		"main/Private/alice/diary.md": true, "main/groups/x/a.md": true, "alice/a.md": false, "index.md": false, "_assets/a.png": false,
	} {
		if ac.CanSeePath(AsUser("alice"), path) != want {
			t.Errorf("CanSeePath(alice, %s) != %v", path, want)
		}
	}
}

// What lies in ~/ under a name of no user is stray, a user's own and
// private spaces' folders never: not named yet (no users) every folder
// there is listed, once each; a file there is no store's folder on disk,
// so not listed, but one the store that keeps every space holds is.
func TestStrayPrivate(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	for _, rel := range []string{"~/alice/home/a.md", "~/alice/journal/j.md", "~/carol/home/c.md", "~/carol/journal/d.md", "~/loose.md"} {
		accessByHand(t, ac, rel, ptr("# X\n"))
	}
	var loose []string
	if storetest.KeptWhole() {
		loose = []string{"~/loose.md"}
	}
	if got, err := ac.StrayPrivate(); err != nil || !slices.Equal(got, append([]string{"~/alice", "~/carol"}, loose...)) {
		t.Errorf("not named yet, every folder is no one's: %v %v", got, err)
	}
	withUsers(t, ac, "alice")
	_ = os.WriteFile(filepath.Join(ac.Cfg.Data, place.UserMark, ".DS_Store"), nil, 0o666)
	if got, err := ac.StrayPrivate(); err != nil || !slices.Equal(got, append([]string{"~/carol"}, loose...)) {
		t.Errorf("%v %v", got, err)
	}
}

// WalkMainPages hands on IterPages' pages of the main space alone: each
// page of its folder, so every page its place
// lists that anyone finds, and, until page ends it, no other.
func TestWalkMainPagesLeavesSpacesOut(t *testing.T) {
	ac := testAccess(t, map[string]string{"main/index": "", "main/recipes/bread": "", "main/spacesuit/a": "", "main/zoo": "",
		"dev/a": "", "~/alice/home/a": ""})
	withUsers(t, ac, "alice")
	ac.Settings().Users["alice"].Role = people.RoleAdmin
	writeSpace(t, ac, "dev", "members = alice\n")
	var got []string
	before := ac.PageWalks.Load()
	ac.WalkMainPages(func(p pagefiles.PageFile) bool { got = append(got, p.Slug); return true })
	if n := ac.PageWalks.Load() - before; n != 0 {
		t.Errorf("counted as %d walks of the whole wiki", n)
	}
	var want []string
	main := ac.PlaceOf("main/index")
	for _, p := range ac.IterPages() {
		if main.Lists(ac.PlaceOf(p.Slug)) && ac.CanFind(AsUser("alice"), p.Slug) {
			want = append(want, p.Slug)
		}
	}
	if !slices.Equal(got, want) || len(want) != 4 {
		t.Errorf("walked %q, the main space's are %q", got, want)
	}
	calls := 0
	ac.WalkMainPages(func(pagefiles.PageFile) bool { calls++; return false })
	if calls != 1 {
		t.Errorf("%d pages handed on after the end", calls)
	}
}

// A "~" where no page's name may hold one (UserMarkPlaced) is named for the
// start's warning, by its path as on disk: a page's, a folder's that holds
// pages (once, not what lies in it), one in a user's folder, one in
// main's folder private/; with users or without. A user's folder
// itself isn't, nor what lies in Zonewiki's own folders, nor a folder of
// no page. A long list is cut; no earlier Zonewiki is named, as none
// opens the wiki.
func TestStrayMarks(t *testing.T) {
	// On another store StrayMarks lists nothing: its rules (pageRules,
	// UserMarkPlaced) refuse a "~" out of place, so none is ever landed
	// there.
	accessOnDiskOnly(t, "StrayMarks walks the disk (StartWalk); another store refuses a \"~\" out of place")
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/index": "# Home\n", "main/notes/a~b": "# A\n", "main/~drafts/x": "# X\n", "main/~drafts/y": "# Y\n",
		"~/alice/home/x": "# X\n", "~/alice/home/~scratch": "# S\n", "main/private/alice/~scratch": "# S\n", "main/deep/~sub/more/z": "# Z\n"})
	for _, rel := range []string{"main/_assets/~x.md", ".zone/~x.md", "main/_tasks/~y/z.md", "main/~empty/note.txt", "main/notes/~x.txt", "main/.~hidden/x.md"} {
		p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte("# X\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"main/deep/~sub/", "main/notes/a~b.md", "main/private/alice/~scratch.md", "main/~drafts/", "~/alice/home/~scratch.md"}
	if got := ac.StrayMarks(); !slices.Equal(got, want) {
		t.Errorf("without users: %v", got)
	}
	line := ac.StrayMarksLine(ac.StrayMarks())
	for _, w := range append(slices.Clone(want), `without the "~"`, "by hand") {
		if !strings.Contains(line, w) {
			t.Errorf("the line doesn't say %q: %s", w, line)
		}
	}
	if strings.Contains(line, "~/alice/home/x") || strings.Contains(line, "# ") || strings.Contains(line, "earlier Zonewiki") {
		t.Errorf("the line names more than the paths: %s", line)
	}
	withUsers(t, ac, "alice")
	if got := ac.StrayMarks(); !slices.Equal(got, want) {
		t.Errorf("with users: %v", got)
	}
	var many []string
	for i := range 25 {
		many = append(many, fmt.Sprintf("n%02d~.md", i))
	}
	if line := ac.StrayMarksLine(many); !strings.Contains(line, "n19~.md, and 5 more") || strings.Contains(line, "n20~.md") {
		t.Errorf("a long list: %s", line)
	}
	if ac.StrayMarksLine(nil) != "" {
		t.Error("a line for none")
	}
}

// A space's folder at the top that no one sees (no file makes it a
// space) is StraySpaces', a user's folder never among it, nor main's own
// private/ and groups/, which are the main space's.
func TestStrayGroups(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"~/alice/home/a": "# A\n", "main/loose": "# L\n",
		"main/private/alice/a": "# A\n", "main/Groups/dev/x": "# X\n", "main/notes/private/x": "# X\n"})
	for _, rel := range []string{"dev/x.md", "~/carol/home/c.md", "nobody/x.md"} { // put by hand, dev a space only later
		accessByHand(t, ac, rel, ptr("# X\n"))
	}
	if got, err := ac.StraySpaces(); err != nil || !slices.Equal(got, []string{"dev", "nobody"}) {
		t.Errorf("not named yet, no space has a file: %v %v", got, err)
	}
	withGroups(t, ac, nil, "alice:dev")
	if got, err := ac.StraySpaces(); err != nil || !slices.Equal(got, []string{"nobody"}) {
		t.Errorf("StraySpaces: %v %v", got, err)
	}
}

func TestInQuicknote(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	old, mine, theirs := "2026-10-27_12-00-00_idea", "~/alice/home/2026-10-27_12-00-00_idea", "~/carol/home/2026-10-27_12-00-00_idea"
	if ac.InQuicknote(Asker{}, old) || ac.InQuicknote(Asker{}, mine) || ac.InQuicknote(AsUser("alice"), old) {
		t.Error("not named yet: no one's notes, a top-level dated page is no note")
	}
	withUsers(t, ac, "alice")
	if !ac.InQuicknote(AsUser("alice"), mine) || ac.InQuicknote(AsUser("alice"), old) || ac.InQuicknote(AsUser("alice"), theirs) {
		t.Error("only the user's own")
	}
	for _, nameless := range []Asker{{}, AsUser(store.Visitor)} {
		if ac.InQuicknote(nameless, old) || ac.InQuicknote(nameless, mine) {
			t.Errorf("%q has no notes, not anyone's", nameless.Name)
		}
	}
}

func TestHideNames(t *testing.T) {
	t.Parallel()
	// alice's and bob's stores hold a page each, as a commit naming one
	// of their pages has them: a word of no store is hidden from all.
	ac := testAccess(t, map[string]string{"~/alice/home/index": "# A\n", "~/bob/home/index": "# B\n"})
	msg := "Promote ~/alice/home/2026-10-27_12-00-00_idea to main/idea (MCP)"
	if got := ac.HideCommitNames(AsUser("bob"), hidePrivateNamesCommit, msg, nil); got != "Promote a private page" {
		t.Errorf("not named yet, a user's folder's name is told: %q", got)
	}
	withUsers(t, ac, "alice", "bob")
	for user, want := range map[string]string{
		"alice": msg,
		"bob":   "Promote a private page",
	} {
		if got := ac.HideCommitNames(AsUser(user), hidePrivateNamesCommit, msg, nil); got != want {
			t.Errorf("%s: %q", user, got)
		}
	}
	// Someone's own commit: a folder without its "/", and in another case.
	files := []string{"~/alice/home/how to quit/a.md", "~/alice/home/how to quit/deep and down/b.md"}
	for msg, want := range map[string]string{
		"moved ~/alice/home/how to quit into main/notes":        "moved a private page into main/notes",
		"~/alice/home/how to quitting stays as the pattern has": "a private page",
		// Letters whose small form takes fewer bytes, or more, leave every place where it is.
		"İ moved ~/alice/home/how to quit into main/notes Ⱥ": "İ moved a private page into main/notes Ⱥ",
		"Ⱥ moved ~/alice/home/how to quit into main/notes ẞ": "Ⱥ moved a private page into main/notes ẞ",
	} {
		if got := ac.HideCommitNames(AsUser("bob"), hidePrivateNamesCommit, msg, files); got != want {
			t.Errorf("%q: %q, want %q", msg, got, want)
		}
		if got := ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, msg, files); got != msg {
			t.Errorf("alice reads her own: %q", got)
		}
	}
	// alice's folder spelt in another case is no store's key (a store's
	// key is exact): hidden from bob, and from alice too, as no one's.
	for msg, want := range map[string]string{
		"Move ~/Alice/Home/how to quit/ to main/notes/x/":            "Move a private page to main/notes/x/",
		"moved ~/ALICE/home/how to quit/deep and down to main/notes": "moved a private page to main/notes",
		"Ⱥ moved ~/ALICE/home/how to quit into main/notes ẞ":         "Ⱥ moved a private page into main/notes ẞ",
	} {
		if got := ac.HideCommitNames(AsUser("bob"), hidePrivateNamesCommit, msg, files); got != want {
			t.Errorf("%q: %q, want %q", msg, got, want)
		}
	}
	if got := ReplaceName("İ é~/alice/home/x (1)  Ⱥ", "~/alice/home/x (1)", "a private page"); got != "İ é~/alice/home/x (1)  Ⱥ" {
		t.Errorf("a name that doesn't stand whole: %q", got)
	}
	// A folder of the reader's own stays named, whatever else of it is hidden (a file no one is shown).
	own := "Move ~/bob/home/x y/ to ~/bob/home/z/"
	if got := ac.HideCommitNames(AsUser("bob"), hidePrivateNamesCommit, own, []string{"~/bob/home/x y/.DS_Store", "~/bob/home/x y/a.md"}); got != own {
		t.Errorf("bob's own folder: %q", got)
	}
	for msg, want := range map[string]string{
		"Rename ~/bob/home/a to ~/alice/home/b.": "Rename ~/bob/home/a to a private page",
		// Only a path that starts there; a shown word holding a store's
		// word bob doesn't see is hidden with it (hideStoreWords).
		"Rename main/notspaces/x to main/archive/x": "Rename main/notspaces/x to main/archive/x",
		"Edit main/notes/~/alice/home/x":            "Edit a private page",
		"Upload ~/alice/home/_assets/photo.png":     "Upload a private page",
		"Move (~/alice/home/a) to main/x":           "Move (a private page",
		"~/alice/home/a, ~/bob/home/b":              "a private page",
		// A folder made by hand in another case is the same user's (PlaceOf).
		"Rename ~/alice/Home/a to main/x": "Rename a private page",
		// A name in any script, with spaces: hidden with the rest of its line.
		"Rename ~/alice/home/gehälter-übersicht to main/notes":   "Rename a private page",
		"Upload ~/alice/home/_assets/Arztbrief März.pdf":         "Upload a private page",
		"Upload ~/alice/home/_assets/Arztbrief März.pdf (MCP)":   "Upload a private page",
		"Move ~/alice/home/a b/ to ~/alice/home/c d/":            "Move a private page",
		"Rename ~/alice/home/a to main/notes, then ~/bob/home/b": "Rename a private page",
		// A task's file in a space bob isn't in (a task no one has, made
		// yet or any more, among them): its id and its name are that
		// space's past.
		"Upload ~/alice/home/_tasks/files/0a1b2c3d-0000-4000-8000-00000000abcd/_assets/scan.png": "Upload a task's file",
		"Upload main/x_tasks/files/0a1b/_assets/scan.png":                                        "Upload main/x_tasks/files/0a1b/_assets/scan.png",
	} {
		if got := ac.HideCommitNames(AsUser("bob"), hidePrivateNamesCommit, msg, nil); got != want {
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
		{"Upload ~/alice/home/_assets/Brief to Mom (Kopie).pdf", []string{"~/alice/home/_assets/Brief to Mom (Kopie).pdf"},
			"Upload a private page"},
		{"Rename ~/alice/home/Brief, 1 to main/brief", []string{"~/alice/home/Brief, 1.md"}, "Rename a private page to main/brief"},
		{"Rename ~/alice/home/ab to ~/alice/home/a", []string{"~/alice/home/a.md"}, "Rename a private page"},
		{"Share dev/plan (alt) to main/plan", []string{"dev/plan (alt).md"}, "Share a group's page to main/plan"},
		// A folder such a file is in, as a message writes one, reads as a
		// page does: whole too, the folders in it as well, and for several
		// files in one message.
		{"Move ~/alice/home/how to quit/ to main/notes/x/ (MCP)",
			[]string{"~/alice/home/how to quit/a.md", "~/alice/home/how to quit/sub, two/b.md"}, "Move a private page to main/notes/x/ (MCP)"},
		{"Move dev/how to quit/ to main/notes/x/", []string{"dev/how to quit/a.md"}, "Move a group's page to main/notes/x/"},
		{"Move dev/a, b (c)/ to dev/“d” and 'é'/", []string{"dev/a, b (c)/x.md", "dev/“d” and 'é'/x.md", "dev/“d” and 'é'/y.md"},
			"Move a group's page to a group's page"},
		{"Save ~/alice/home/how to quit/sub, two/", []string{"~/alice/home/how to quit/sub, two/b.md"}, "Save a private page"},
		{"Move ~/alice/home/in a/ to ~/alice/home/in a/b and c/", []string{"~/alice/home/in a/x.md", "~/alice/home/in a/b and c/x.md"},
			"Move a private page to a private page"},
		// Not the folder of a file that is everyone's; one behind a letter is
		// no whole name, but its store's word is hidden wherever it starts.
		{"Move main/notes/how to/ to ~/alice/home/x/", []string{"main/notes/how to/a.md", "~/alice/home/x/a.md"}, "Move main/notes/how to/ to a private page"},
		{"Move x~/alice/home/a b/ to main/notes/", []string{"~/alice/home/a b/x.md"}, "Move xa private page"},
		// A place's own folder is its user's or group's name: by the pattern.
		{"The group dev is called ops: dev/ is ops/", []string{"dev/a.md", "ops/a.md"},
			"The group dev is called ops: a group's page"},
		{"Save 2 files in ~/alice/home", []string{"~/alice/home/a b.md", "~/alice/home/c.md"}, "Save 2 files in a private page"},
	} {
		if got := ac.HideCommitNames(AsUser("bob"), hidePrivateNamesCommit, c.msg, c.hidden); got != c.want {
			t.Errorf("%q, %q: %q", c.msg, c.hidden, got)
		}
	}
	// Whose folder it is reads its name, a file of it that a list leaves
	// out (the watched changes' list) among those hidden too.
	msg, photo := "Move ~/alice/home/how to quit/ to main/notes/x/", "~/alice/home/how to quit/photo.png"
	if got := ac.HideCommitNames(AsUser("alice"), storage.VersionAt{}, msg, []string{photo}, photo); got != msg {
		t.Errorf("alice's own folder: %q", got)
	}
	if got := place.FoldersWithin("~/alice/home/a b/c/d.md"); !slices.Equal(got, []string{"~/alice/home/a b/", "~/alice/home/a b/c/"}) || place.FoldersWithin("~/alice/home/d.md") != nil {
		t.Errorf("FoldersWithin: %q", got)
	}
	// A path in private/ or groups/ is read as any main-space path: its name
	// in a message is no place's to hide, from alice or bob alike.
	for _, msg := range []string{"Create main/private/alice/plan", "Move main/PRIVATE/alice/plans/ to main/notes/", "Rename main/groups/dev/roadmap to main/roadmap",
		"Edit main/notes/private/alice/x"} {
		for _, user := range []string{"alice", "bob"} {
			if got := ac.HideCommitNames(AsUser(user), hidePrivateNamesCommit, msg, nil); got != msg {
				t.Errorf("%s: %q: %q", user, msg, got)
			}
		}
	}
	// One a reader outside the main space may not see (the commit's own
	// files) is named as a main-space path is, groups/ too.
	for _, rel := range []string{"main/groups/dev/plan.md", "main/Groups/Dev/plan.md", "main/notes/plan.md"} {
		if got := place.HiddenAs(rel); got != "a private page" {
			t.Errorf("%s is said as %q", rel, got)
		}
	}
	// alice sees her own names.
	if msg := "Upload ~/alice/home/_assets/Arztbrief März.pdf"; ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, msg, nil) != msg {
		t.Error("alice's own upload")
	}
}

// What isn't a clean path, as git names a file with -z, is no one's to
// see: git's quoting of a name it printed without -z (which named no
// private folder), a backslash, a control character, a "." or ".." part.
func TestCanSeePathOnlyOfCleanPaths(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withUsers(t, ac, "alice", "bob")
	for path, want := range map[string]bool{
		"~/alice/home/_assets/Arztbrief März.pdf": true, "~/alice/home/notes/": true, "main/notes/a b.md": true,
		`main/_assets/Offer "final".pdf`: true, `"notes".md`: false,
		`"~/alice/home/_assets/Arztbrief M\303\244rz.pdf"`: false, `"main/notes/K\303\274che.md"`: false,
		`main/notes/a\b.md`: false, "main/notes/a\nb.md": false, "main/notes/a\x1eb.md": false, "main/notes/../~/alice/home/x.md": false,
		"main/notes/./x.md": false, "/notes/x.md": false, "main/notes//x.md": false, "": false,
	} {
		if got := ac.CanSeePath(AsUser("alice"), path); got != want {
			t.Errorf("CanSeePath(alice, %q) = %v", path, got)
		}
		if strings.HasPrefix(path, "~/alice/home") && ac.CanSeePath(AsUser("bob"), path) {
			t.Errorf("CanSeePath(bob, %q)", path)
		}
	}
}

// A place and the places within it: who sees one sees the other.
func TestPlaceWithin(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withUsers(t, ac, "alice", "bob")
	shared, alice, bob, none := ac.PlaceOf("main/notes/x"), ac.PlaceOf("~/alice/home/x"), ac.PlaceOf("~/bob/home/x"), ac.PlaceOf("~/carol/home/x")
	if !shared.Shared() || alice.User() != "alice" || !ac.Own(alice, AsUser("alice")) || ac.Own(alice, AsUser("bob")) || none.User() != "" || none.Shared() ||
		ac.Sees(none, AsUser("alice")) || ac.Sees(none, Asker{}) || ac.Own(shared, AsUser("alice")) {
		t.Errorf("places %+v %+v %+v", shared, alice, none)
	}
	for _, c := range []struct {
		name string
		p, q place.Place
		want bool
	}{
		{"shared in shared", shared, shared, true}, {"alice in shared", alice, shared, true}, {"no one's in shared", none, shared, true},
		{"alice in alice", alice, ac.PlaceOf("~/alice/home/deep/y"), true},
		{"shared in alice", shared, alice, false}, {"alice in bob", alice, bob, false}, {"alice in no one's", alice, none, false},
		{"shared in no one's", shared, none, false},
	} {
		if got := ac.Within(c.p, c.q); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// A group's folder (docs/spec/users.md, Group pages): <group>/ at the top is
// its members', whoever they are now, as it is spelled; what lies in no
// space's folder is no one's.
func TestGroupFolders(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"dev/roadmap": "# R\n"}) // dev has its store
	withGroups(t, ac, map[string][]string{"product": {"dev", "design"}}, "alice:dev", "bob:design", "carol", "dana:ops", "eve:dev")
	ac.Settings().Users["dana"].Role = people.RoleAdmin
	ac.Settings().Users["eve"].Disabled = true
	for _, c := range []struct {
		slug               string
		kind               place.PlaceKind
		group              string
		alice, bob, others bool
	}{
		{"dev/roadmap", place.OfSpace, "dev", true, false, false},
		{"Dev/Roadmap", place.OfNoOne, "", false, false, false}, // in another case no space's
		{"spaces/dev/roadmap", place.OfNoOne, "", false, false, false},
		{"dev/deep/down/x", place.OfSpace, "dev", true, false, false},
		{"design/x", place.OfSpace, "design", false, true, false},
		{"product/x", place.OfSpace, "product", true, true, false}, // by way of dev, of design
		{"nobody/x", place.OfSpace, "nobody", false, false, false}, // a group nobody is in: its folder all the same
		{"dev", place.OfNoOne, "", false, false, false},            // a page beside the folders
		{"Not_A_Group/x", place.OfNoOne, "", false, false, false},
		{"ops/../dev/x", place.OfNoOne, "", false, false, false}, // unclean
		{"dev/../main/index", place.OfNoOne, "", false, false, false},
		{"main/index", place.OfEveryone, "", true, true, true},
		{"main/groups", place.OfEveryone, "", true, true, true}, // a page at the top of the name of 0.7's folder: the main space's
		{"spaces", place.OfNoOne, "", false, false, false},
		{"main/notes/dev/x", place.OfEveryone, "", true, true, true},
		{"~/home/dev/x", place.OfNoOne, "", false, false, false},
		{"~/dev/home/x", place.OfNoOne, "", false, false, false}, // a user's folder, of no user: never the group's
		{"dev//x", place.OfNoOne, "", false, false, false},
		{"dev/~x/y", place.OfSpace, "dev", true, false, false},
		// Where Zonewiki 0.7 kept a group's pages: the main space's as any folder.
		{"main/groups/dev/roadmap", place.OfEveryone, "", true, true, true},
		{"main/Groups/Dev/Roadmap", place.OfEveryone, "", true, true, true},
		{"main/private/groups/dev/x", place.OfEveryone, "", true, true, true},
	} {
		p := ac.PlaceOf(c.slug)
		if p.Kind != c.kind || p.Group() != c.group || p.User() != "" {
			t.Errorf("PlaceOf(%s) = %+v", c.slug, p)
		}
		if ac.CanSee(AsUser("alice"), c.slug) != c.alice || ac.CanSee(AsUser("bob"), c.slug) != c.bob {
			t.Errorf("%s: alice %v bob %v", c.slug, ac.CanSee(AsUser("alice"), c.slug), ac.CanSee(AsUser("bob"), c.slug))
		}
		// carol is in no group, dana an admin in another, a visitor and
		// Zonewiki's own "" in none; eve, disabled, is in no space, the
		// main space neither.
		for _, who := range []string{"carol", "dana", "eve", store.Visitor, "", "nobody"} {
			others := c.others && who != "eve"
			if ac.CanSee(AsUser(who), c.slug) != others || ac.CanWrite(AsUser(who), c.slug) && !others {
				t.Errorf("%s: %q sees %v", c.slug, who, ac.CanSee(AsUser(who), c.slug))
			}
		}
	}
	for path, want := range map[string]bool{
		"dev/roadmap.md": true, "dev/_assets/a.png": true, "design/_assets/a.png": false,
		"spaces/_assets/a.png": false, "product/x.md": true, "nobody/x.md": false, "loose.md": false,
	} {
		if ac.CanSeePath(AsUser("alice"), path) != want {
			t.Errorf("CanSeePath(alice, %s) != %v", path, want)
		}
		if ac.CanSeePath(AsUser("carol"), path) || ac.CanSeePath(AsUser(store.Visitor), path) {
			t.Errorf("%s: seen by someone in no group", path)
		}
	}
	// Whoever sees one place sees the other: to more people, never to fewer.
	shared, hers, dev, design, product, ops := ac.PlaceOf("main/x"), ac.PlaceOf("~/alice/home/x"), ac.PlaceOf("dev/x"), ac.PlaceOf("design/x"),
		ac.PlaceOf("product/x"), ac.PlaceOf("ops/x")
	for _, c := range []struct {
		name string
		p, q place.Place
		want bool
	}{
		{"hers in her group's", hers, dev, true}, {"hers in a group that includes hers", hers, product, true},
		{"hers in a group she isn't in", hers, design, false}, {"hers in shared", hers, shared, true},
		{"dev in shared", dev, shared, true}, {"dev in dev", dev, ac.PlaceOf("dev/sub/y"), true},
		{"dev in product", dev, product, true}, {"design in product", design, product, true},
		{"product in dev", product, dev, false}, {"dev in design", dev, design, false}, {"dev in ops", dev, ops, false},
		{"dev in hers", dev, hers, false}, {"shared in dev", shared, dev, false}, {"shared in product", shared, product, false},
		{"no one's in dev", ac.PlaceOf("loose"), dev, false},
	} {
		if got := ac.Within(c.p, c.q); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	// A commit message names no page of a group to who isn't in it.
	msg := "Rename dev/roadmap to main/roadmap, and main/notes/x"
	if got := ac.HideCommitNames(AsUser("carol"), hidePrivateNamesCommit, msg, nil); got != "Rename a group's page" {
		t.Errorf("HideCommitNames for carol: %q", got)
	}
	if got := ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, msg, nil); got != msg {
		t.Errorf("HideCommitNames for alice: %q", got)
	}
	// A space's guide is its owners'; the others in it read it, an admin
	// among them, and an admin outside it doesn't see it.
	withGroups(t, ac, nil, "alice:dev", "dana:dev", "erin:dev", "frank")
	if err := ac.SetSpaceMembers("", "dev", []people.SpaceEntry{{Who: "@dev", Role: people.SpaceWrites}, {Who: "erin", Role: people.SpaceOwns}}); err != nil {
		t.Fatal(err)
	}
	ac.Settings().Users["dana"].Role, ac.Settings().Users["frank"].Role = people.RoleAdmin, people.RoleAdmin
	for who, want := range map[string]bool{"alice": false, "dana": false, "erin": true, "frank": false} {
		if ac.CanWrite(AsUser(who), "dev/AGENTS") != want || ac.CanWrite(AsUser(who), "dev/sub/claude") != want {
			t.Errorf("%s writes the space's guide: %v", who, !want)
		}
	}
	if !ac.CanSee(AsUser("alice"), "dev/AGENTS") || !ac.ReadOnly(AsUser("alice"), "dev/AGENTS") || !ac.ReadOnly(AsUser("dana"), "dev/AGENTS") ||
		!ac.CanWrite(AsUser("alice"), "dev/roadmap") || ac.ReadOnlyWhy(AsUser("alice"), "dev/AGENTS").String() != MsgSpaceGuide.With("dev").String() {
		t.Error("the space's guide for a member who doesn't own it")
	}
	if got, want := ac.ReadOnlyWhy(AsUser("alice"), "dev/AGENTS").Unlisted().String(), MsgSpaceGuide.With("(hidden)").String(); got != want {
		t.Errorf("the space's guide, no space named: %q", got)
	}
	// Without users spaces/ is spaces/ all the same: dev's, and no one in it.
	ac.Settings().Users = nil
	if p := ac.PlaceOf("dev/x"); p != SpacePlace("dev") || ac.CanSee(AsUser("alice"), "dev/x") {
		t.Error("spaces/ without users")
	}
}

// A "~" in a page's name is only the users' folder at the top (~/,
// alice's ~/alice/home/), with users or without: SafePath opens no other
// such name (~alice/, spelt as the users' folders were before, among
// them), IterPages lists none, and place.Slug makes none, so no
// page's name looks like a user's folder where it isn't one. A group's name
// never starts with "~", so no group's folder is a user's, and a user's
// name is never a group's folder: alice/ is the group alice's.
func TestATildeIsOnlyAUsersFolders(t *testing.T) {
	t.Parallel()
	for _, users := range []bool{false, true} {
		pages := map[string]string{"main/notes/a": "# A\n"}
		want := []string{"main/notes/a"}
		if users {
			pages["~/alice/home/diary"] = "# Diary\n"
			want = append(want, "~/alice/home/diary")
		}
		ac := testAccess(t, pages)
		if users {
			withUsers(t, ac, "alice")
		}
		// mark: UserMarkPlaced; alices: the page would be in alice's own
		// store, which opens only once she is a user (a store of no user
		// opens nothing). A store that keeps every space (SQLite) has a name
		// for any user's page, ghost's too: whose it is, PlaceOf says.
		for _, c := range []struct {
			slug         string
			mark, alices bool
		}{
			{"~/alice/home/diary", true, true}, {"~/alice/home/new", true, true}, {"~/alice/home/sub/x", true, true},
			{"~/Alice/Home/x", true, false}, {"~/ghost/home/x", true, false}, {"~", true, false}, {"~/x", true, false},
			{"main/notes/~x", false, false}, {"~alice", false, false}, {"~alice/x", false, false}, {"dev/~x", false, false},
			{"~/alice/home/~x", false, false}, {"~/~alice/home/x", false, false}, {"a~b/x", false, false},
			{"~/alice/home/x~", false, false}, {"main/x/~/alice/home/y", false, false}, {"~/alice/home/../../../dev/~x", false, false},
			{"~Alice/x", false, false}, {"~~/alice/home/x", false, false}, {"~/alice/home/~", false, false},
		} {
			opens := c.mark && c.alices && users
			if storetest.KeptWhole() {
				_, _, opens = place.CleanStoreOf(c.slug)
				opens = opens && c.mark
			}
			if p := ac.PlaceOf(c.slug); c.mark && (p != place.Place{Kind: place.OfNoOne}) != (c.alices && users) {
				t.Errorf("users %v: PlaceOf(%q) = %+v", users, c.slug, p)
			}
			if got := accessOpens(ac, c.slug); got != opens {
				t.Errorf("users %v: SafePath(%q) opens: %v", users, c.slug, got)
			}
			if place.UserMarkPlaced(pathpkg.Clean(c.slug)) != c.mark {
				t.Errorf("users %v: UserMarkPlaced(%q): %v", users, c.slug, !c.mark)
			}
		}
		for _, rel := range []string{"main/notes/~x.md", "~top.md", "dev/~x/y.md", "~/alice/home/~x.md", "main/notes~/x.md"} {
			if storetest.KeptWhole() {
				break // another store's rules refuse a "~" out of place: no such page there
			}
			if err := os.MkdirAll(filepath.Join(ac.Cfg.Data, filepath.Dir(rel)), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(ac.Cfg.Data, rel), []byte("# X\n"), 0o666); err != nil {
				t.Fatal(err)
			}
		}
		var slugs []string
		for _, p := range ac.IterPages() {
			slugs = append(slugs, p.Slug)
		}
		if slices.Sort(slugs); !slices.Equal(slugs, want) {
			t.Errorf("users %v: IterPages %q", users, slugs)
		}
	}
	// The names of the two kinds can't be taken for each other, and no
	// user's name leads out of ~/<name>/ or is another's spelled
	// in other letters.
	for _, name := range []string{"~alice", "~", "~dev"} {
		if place.GroupNameRE.MatchString(name) || place.UserNameRE.MatchString(name) {
			t.Errorf("%q is a group's or a user's name", name)
		}
	}
	for _, name := range []string{"", ".", "..", "a/b", "../alice", "Alice", "_x", ".x"} {
		if place.UserNameRE.MatchString(name) {
			t.Errorf("%q is a user's name", name)
		}
	}
	if place.UserFolder("alice") == place.SpaceFolder("alice") || !place.InUserFolder(place.UserFolder("alice")) || place.InUserFolder(place.SpaceFolder("alice")) ||
		!place.InSpaceFolder(place.SpaceFolder("alice")) || place.InSpaceFolder(place.UserFolder("alice")) {
		t.Errorf("a user's folder %s and a group's %s of the same name", place.UserFolder("alice"), place.SpaceFolder("alice"))
	}
	if got := place.Slug(place.UserFolder("alice") + "/My Notes"); got != place.UserFolder("alice")+"/my-notes" {
		t.Errorf("Slug and UserFolder spell a user's folder apart: %q", got)
	}
	for _, name := range []string{"~alice/x", "~", "~/x", "dev/~x", "main/x/~/alice/home/y", "~/alice/home/~x", "~/alice/home/x~"} {
		if got := place.Slug(name); got != "" && !place.UserMarkPlaced(got) {
			t.Errorf("Slug(%q) = %q, a \"~\" out of place", name, got)
		}
	}
}

// The users' folder hides no name that would be refused without it: in
// ~/ a name that starts with "_" or "." (Zonewiki's own folders, as
// main/_x/ is no page's folder) is no page's name, with users or
// without: SafePath opens none (~_visitor/x was a visitor's way to a
// private folder when a user's folder was spaces/~<user>/), IterPages
// lists none, and mdtext.ToSlug makes no such name it doesn't make
// without the "~" (_x it keeps, for a note's timestamp, as everywhere).
func TestATildeHidesNoRefusedName(t *testing.T) {
	t.Parallel()
	for _, users := range []bool{false, true} {
		pages := map[string]string{}
		var want []string
		if users {
			pages["~/alice/home/diary"] = "# Diary\n"
			want = []string{"~/alice/home/diary"}
		}
		ac := testAccess(t, pages)
		if users {
			withUsers(t, ac, "alice")
		}
		for _, slug := range []string{"~/_visitor/home/x", "~/_visitor", "~/.git/x", "~/.zone", "~_visitor/x", "~.git/x", "~/_x/y",
			"~/alice/home/../../~_x/y", "~/alice/home/../../_x/y"} {
			if ac.SafePath(slug) != "" || place.UserMarkPlaced(pathpkg.Clean(slug)) {
				t.Errorf("users %v: %q opens", users, slug)
			}
		}
		for _, slug := range []string{"~/alice/_x/y", "~/alice/.git/x", "~/alice/home/.git/config", "~/alice/home/_x/y"} {
			if ac.SafePath(slug) != "" {
				t.Errorf("users %v: %q opens", users, slug)
			}
		}
		for _, rel := range []string{"~/_x/home/y.md", "~/.x/home/y.md", "~_x/y.md", "~/_top.md", "~/.top.md", "~alice/y.md",
			"~/alice/.x/y.md", "~/alice/home/.x/y.md"} {
			if storetest.KeptWhole() {
				break // another store keeps no file outside its stores' folders
			}
			writeTestPage(t, ac, rel)
		}
		var slugs []string
		for _, p := range ac.IterPages() {
			slugs = append(slugs, p.Slug)
		}
		if !slices.Equal(slugs, want) {
			t.Errorf("users %v: IterPages %q", users, slugs)
		}
		// A hidden folder is no one's to see, in the users' folder too, as .git/ is.
		for rel, sees := range map[string]bool{"~/.git/config": false, "~/.zone/config": false, "main/notes/.git/config": false,
			"~/alice/home/_assets/a.png": users, "~/alice/home/.x/y": false, "~/alice/.git/config": false, "~/alice/home/.git/config": false} {
			if ac.CanSeePath(AsUser("alice"), rel) != sees {
				t.Errorf("users %v: CanSeePath(%q): %v", users, rel, !sees)
			}
		}
	}
	// Nor does the task store read such a folder as a user's.
	for folder, ok := range map[string]bool{"~/alice/home": true, "~/_visitor/home": false, "~/.x/home": false, "~": false, "~/alice": false} {
		if _, got := place.FolderOwner(folder); got != ok {
			t.Errorf("FolderOwner(%q): %v", folder, got)
		}
	}
	for _, name := range []string{"~/.x/y", "~/y", "~ /y", "~/-x/y"} {
		if s := mdtext.ToSlug(name); !place.UserMarkPlaced(s) && !strings.Contains(s, "/_") {
			t.Errorf("mdtext.ToSlug(%q) = %q", name, s)
		}
	}
}

// What SafePath opens is the file the slug names, which PlaceOf judged: no
// symlink on the way to it (a shared name linking to a private page, a
// folder linking to a private folder, a link out of the wiki), no name a
// file system reads as another (Windows' '\', its dropped trailing '.' and
// ' ', its ':' and its devices' names: TestWindowsReadsNoNameAsAnother);
// IterPages lists none of those; and PlaceOf folds the case of
// spaces/ (and of private/ and groups/) as a case-insensitive volume does.
func TestSafePathOpensWhatPlaceOfJudged(t *testing.T) {
	accessOnDiskOnly(t, "links in the wiki's folder only a disk has")
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/notes/a": "# A\n", "~/alice/home/diary": "# Diary\n", "main/odd./x": "# Odd\n", "main/dots.": "# Dots\n"})
	withUsers(t, ac, "alice", "bob")
	root := ac.Cfg.Data
	for link, target := range map[string]string{
		"leak.md": filepath.Join(root, "~/alice/home/diary.md"), "peek": filepath.Join(root, "~/alice/home"),
		"notes/passwd.md": "/etc/passwd", "state": filepath.Join(root, ".zone"), "dangling.md": filepath.Join(root, "nowhere.md"),
	} {
		if err := os.Symlink(target, filepath.Join(root, "main", link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range []string{"main/leak", "main/peek/diary", "main/peek/new", "main/notes/passwd", "main/state/config", "main/dangling",
		`main\notes\a`, "main/notes./a", "main/notes /a", "main/odd./x", "main/dots.", "main/notes/a ",
		"", ".", "..", "../x", "main/notes/../../x", "/etc/passwd", "~/alice/home/../..", "~/alice/home/../../main/notes/a"} {
		if p := ac.SafePath(slug); p != "" {
			t.Errorf("SafePath(%q) = %s", slug, p)
		}
	}
	for slug, file := range map[string]string{"main/notes/a": "main/notes/a.md", "main/notes/new": "main/notes/new.md", "main/notes/": "main/notes.md",
		"main/notes//a": "main/notes/a.md", "~/alice/home/./diary": "~/alice/home/diary.md"} {
		if p := ac.SafePath(slug); p != filepath.Join(root, filepath.FromSlash(file)) {
			t.Errorf("SafePath(%q) = %q, want %s", slug, p, file)
		}
	}
	// A slug ending in .. names the wiki's top (~), no store's: it opens
	// nothing and is judged no one's, as ~ is.
	if p := ac.PlaceOf("~/alice/home/../.."); p != ac.PlaceOf("~") || p.Shared() || p != (place.Place{}) {
		t.Error("~/alice/home/../.. is judged other than the page it opens")
	}
	var slugs []string
	for _, p := range ac.IterPages() {
		slugs = append(slugs, p.Slug)
	}
	if slices.Sort(slugs); !slices.Equal(slugs, []string{"main/notes/a", "~/alice/home/diary"}) {
		t.Errorf("IterPages: %q", slugs)
	}
	// A wiki whose folder is a symlink finds its pages all the same.
	link := filepath.Join(t.TempDir(), "wiki")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	ac.Cfg.Data = link
	if p := ac.SafePath("main/notes/a"); p != filepath.Join(root, "main/notes/a.md") {
		t.Errorf("through a linked wiki folder: %q", p)
	}
	ac.Cfg.Data = root
	// A store's key in another case or with a letter that folds to one is
	// no store's, so no one's (the router opens no store for it): never
	// alice's or main's. Nor is the old spaces/ spelling anyone's.
	alice := place.Place{Kind: place.OfUser, Name: "alice"}
	for rel, want := range map[string]place.Place{"main/x": place.Everyone(), "~/alice/home/x": alice,
		"MAIN/x": {}, "Main/x": {}, "~/Alice/home/x": {}, "~/alice/HOME/x": {}, "~/aliceſ/home/x": {}, "Dev/x": {},
		"spaces/~/alice/x": {}, "SPACES/~/alice/x": {}, "private/alice/x": {}} {
		if p := ac.PlaceOf(rel); p != want {
			t.Errorf("PlaceOf(%q) = %+v, want %+v", rel, p, want)
		}
	}
}

// A name Windows would read as another file, a stream or a device is no
// page's or folder's on any system (a wiki's files are copied and cloned):
// SafePath opens none, IterPages lists none. An upload may have a ':'
// (a screenshot named by the time), but no device's name.
func TestWindowsReadsNoNameAsAnother(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/notes/a": "# A\n", "main/nul": "# Nul\n", "main/aux/x": "# X\n", "main/notes/10:30": "# Time\n", "main/COM1.old": "# Port\n"})
	withUsers(t, ac, "alice")
	for _, slug := range []string{"nul", "NUL", "con", "prn", "aux", "aux/x", "notes/aux", "com1", "COM9", "lpt0", "com¹", "conin$", "CONOUT$",
		"nul.old", "notes/con.backup", "nul .x", "notes/10:30", "a:b", "notes:x/a", "notes/a:$DATA"} {
		if accessOpens(ac, "main/"+slug) {
			t.Errorf("SafePath(%q) opens", slug)
		}
	}
	// Names that only look like one.
	for _, slug := range []string{"console", "nulls", "com", "com10", "lpt", "auxiliary", "notes/con-artists", "icon", "x.nul", "com1x"} {
		if !accessOpens(ac, "main/"+slug) {
			t.Errorf("SafePath(%q) refused", slug)
		}
	}
	var slugs []string
	for _, p := range ac.IterPages() {
		slugs = append(slugs, p.Slug)
	}
	if !slices.Equal(slugs, []string{"main/notes/a"}) {
		t.Errorf("IterPages: %q", slugs)
	}
	for name, want := range map[string]bool{"shot 10:30.png": true, "console.log": true, "nul": false, "NUL.png": false, "aux.tar.gz": false, "com3.txt": false} {
		if got := pagefiles.UploadNamed(name); got != want {
			t.Errorf("UploadNamed(%q) = %v", name, got)
		}
	}
}

// Who writes at a place (Writes; of its tasks, MayWriteTasksAt): who
// is in it to write, capped by the account's role and what a connection was
// let do, so no one writes where they don't see; still asked beside who
// sees the place (CanWrite, CanWriteList), never instead. Asked here of
// each kind of place as each kind of asker: one the cap holds writes
// nothing anywhere and is told so wherever they ask; anyone else writes
// where they see, none of these places taking anyone in to read alone.
func TestWhoWritesAtAPlace(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/plans": "# Plans\n", "~/alice/home/diary": "# Diary\n", "~/bob/home/own": "# Own\n",
		"dev/roadmap": "# Roadmap\n", "ops/runbook": "# Runbook\n"})
	places := []struct {
		what string
		p    func() place.Place
	}{
		{"everyone's", place.Everyone},
		{"alice's own", func() place.Place { return ac.PlaceOf("~/alice/home/diary") }},
		{"bob's own", func() place.Place { return ac.PlaceOf("~/bob/home/own") }},
		{"the group dev's", func() place.Place { return ac.PlaceOf("dev/roadmap") }},
		{"the group ops's", func() place.Place { return ac.PlaceOf("ops/runbook") }},
		{"a shared list's", func() place.Place { return ac.OwnerPlace(taskmodel.SharedOwner()) }},
		{"alice's tasks'", func() place.Place { return ac.OwnerPlace(taskmodel.UserOwner("alice")) }},
		{"the group dev's tasks'", func() place.Place { return ac.OwnerPlace(taskmodel.SpaceOwner("dev")) }},
		{"a task's files'", func() place.Place { return place.PlaceOfTask("t1") }},
		{"no one's", func() place.Place { return ac.PlaceOf("~/nobody/home/x") }},
		{"no one's, unnamed", func() place.Place { return place.Place{} }},
	}
	type who struct {
		what   string
		user   Asker
		writes bool   // Writes, in every place they see
		tasks  string // MayWriteTasksAt's refusal, in every place; "": none where they see
	}
	check := func(when string, askers []who) {
		t.Helper()
		for _, a := range askers {
			for _, pl := range places {
				p := pl.p()
				sees := ac.Sees(p, a.user)
				if got := ac.Writes(p, a.user); got != (a.writes && sees) {
					t.Errorf("%s, %s at %s place: writes %v, want %v", when, a.what, pl.what, got, a.writes && sees)
				}
				err := ac.MayWriteTasksAt(a.user, p)
				if a.tasks == "" {
					if (err == nil) != sees {
						t.Errorf("%s, %s at %s place (sees it: %v): tasks refused: %v", when, a.what, pl.what, sees, err)
					}
					if !sees {
						continue
					}
				} else if rf, ok := refusal.RefusalOf(err); !ok || rf.Kind != refusal.RefusedReadOnly || rf.Text() != a.tasks {
					t.Errorf("%s, %s at %s place: tasks: %v, want refused read-only with %q", when, a.what, pl.what, err, a.tasks)
				}
				// The same as asked of the user alone, where there is no place.
				if alone := ac.MayWriteTasks(a.user); (alone == nil) != (err == nil) || alone != nil && alone.Error() != err.Error() {
					t.Errorf("%s, %s at %s place: tasks: %v, of the user alone %v", when, a.what, pl.what, err, alone)
				}
				if ac.Writes(p, a.user) && ac.ChangesNothing(a.user) {
					t.Errorf("%s, %s at %s place: writes, and changes nothing", when, a.what, pl.what)
				}
			}
		}
	}

	// Not named yet: no one writes in spaces/ (the main space is as its file says).
	for _, slug := range []string{"~/alice/home/diary", "dev/roadmap"} {
		if ac.CanWrite(Asker{}, slug) || ac.CanWrite(AsUser("alice"), slug) {
			t.Errorf("not named yet, %s is written", slug)
		}
	}
	if ac.CanWriteList(Asker{}, tasksyntax.ListInfo{Name: "l", Owner: taskmodel.UserOwner("alice")}) || ac.CanWriteList(Asker{}, tasksyntax.ListInfo{Name: "l", Owner: taskmodel.SpaceOwner("dev")}) {
		t.Error("not named yet, a list is written")
	}

	withGroups(t, ac, nil, "alice:dev", "bob:ops", "dana", "vera:dev")
	ac.Settings().Users["dana"].Role, ac.Settings().Users["vera"].Role = people.RoleAdmin, people.RoleViewer
	alice := AsUser("alice")
	users := []who{
		{"an editor", alice, true, ""},
		{"an admin", AsUser("dana"), true, ""},
		{"a viewer", AsUser("vera"), false, MsgReadOnly.With().String()},
		{"a connection that only reads", Asker{Name: "alice", ReadOnly: true}, false, MsgReadOnlyConnection.With().String()},
		{"a viewer's connection that only reads", Asker{Name: "vera", ReadOnly: true}, false, MsgReadOnly.With().String()},
		{"a connection without the private place", Asker{Name: "alice", NoPrivate: true}, true, ""},
		{"a connection without a group", Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"main"}}, true, ""},
	}
	check("with users", users)
	reading := Asker{Name: "alice", ReadOnly: true}
	for _, slug := range []string{"main/plans", "~/alice/home/diary"} {
		if !ac.CanSee(reading, slug) || !ac.CanWrite(alice, slug) {
			t.Errorf("%s: alice writes it, and reading she sees it", slug)
		}
		if ac.CanWrite(reading, slug) || !ac.ReadOnly(reading, slug) {
			t.Errorf("%s: written by an asker that only reads", slug)
		}
		if why := ac.ReadOnlyWhy(reading, slug).String(); why != MsgReadOnlyConnection.With().String() {
			t.Errorf("%s: an asker that only reads is told %q", slug, why)
		}
	}
	if ac.CanSee(reading, "~/bob/home/own") {
		t.Error("reading, alice sees bob's page")
	}
	if !ac.ChangesNothing(reading) || ac.ChangesNothing(alice) {
		t.Error("ChangesNothing")
	}
	// A visitor, who is there only in a public wiki: of pages by how it is
	// public, of tasks never.
	ac.Cfg.Public = store.PublicView
	check("public to read", append(users, who{"a visitor", AsUser(store.Visitor), false, MsgVisitor.With().String()}))
	ac.Cfg.Public = store.PublicEdit
	check("public to edit", append(users, who{"a visitor", AsUser(store.Visitor), true, MsgVisitor.With().String()}))
	ac.Cfg.Public = ""

	// Asked beside who sees the place: CanWrite and CanWriteList are both.
	for _, c := range []struct {
		user  Asker
		slug  string // a page
		owner Owner  // the owner of a list in the same place
		sees  bool
	}{
		{alice, "main/plans", taskmodel.SharedOwner(), true},
		{alice, "~/alice/home/diary", taskmodel.UserOwner("alice"), true},
		{alice, "~/bob/home/own", taskmodel.UserOwner("bob"), false},
		{alice, "dev/roadmap", taskmodel.SpaceOwner("dev"), true},
		{alice, "ops/runbook", taskmodel.SpaceOwner("ops"), false},
		{AsUser("dana"), "dev/roadmap", taskmodel.SpaceOwner("dev"), false},
		{AsUser("vera"), "main/plans", taskmodel.SharedOwner(), true},
		{AsUser("vera"), "dev/roadmap", taskmodel.SpaceOwner("dev"), true},
		{Asker{Name: "alice", ReadOnly: true}, "~/alice/home/diary", taskmodel.UserOwner("alice"), true},
		{Asker{Name: "alice", NoPrivate: true}, "~/alice/home/diary", taskmodel.UserOwner("alice"), false},
		{Asker{Name: "alice", NoPrivate: true}, "main/plans", taskmodel.SharedOwner(), true},
		{Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"main"}}, "dev/roadmap", taskmodel.SpaceOwner("dev"), false},
	} {
		p, l := ac.PlaceOf(c.slug), tasksyntax.ListInfo{Name: "l", Owner: c.owner}
		if ac.CanSee(c.user, c.slug) != c.sees || ac.CanSeeList(c.user, l) != c.sees {
			t.Errorf("%+v sees %s and the list of %q: want %v", c.user, c.slug, c.owner, c.sees)
		}
		if got, want := ac.CanWrite(c.user, c.slug), c.sees && ac.Writes(p, c.user); got != want {
			t.Errorf("%+v writes %s: %v, want %v (sees it, and writes there)", c.user, c.slug, got, want)
		}
		if got, want := ac.CanWriteList(c.user, l), c.sees && ac.MayWriteTasksAt(c.user, ac.OwnerPlace(c.owner)) == nil; got != want {
			t.Errorf("%+v writes the list of %q: %v, want %v (sees it, and writes tasks there)", c.user, c.owner, got, want)
		}
		if c.sees && !ac.Writes(p, c.user) && !ac.ReadOnly(c.user, c.slug) {
			t.Errorf("%+v, who sees %s and writes nothing there: not read-only", c.user, c.slug)
		}
	}
	// A visitor edits what is everyone's, and no task.
	ac.Cfg.Public = store.PublicEdit
	if v := AsUser(store.Visitor); !ac.CanWrite(v, "main/plans") || ac.CanWrite(v, "dev/roadmap") || ac.CanWriteList(v, tasksyntax.ListInfo{Name: "l", Owner: taskmodel.SharedOwner()}) {
		t.Error("a visitor of a wiki public to edit: the shared page, and nothing else")
	}
	ac.Cfg.Public = store.PublicView
	if v := AsUser(store.Visitor); ac.CanWrite(v, "main/plans") || !ac.ReadOnly(v, "main/plans") || ac.ReadOnlyWhy(v, "main/plans").String() != MsgVisitor.With().String() || ac.CanWriteList(v, tasksyntax.ListInfo{Name: "l", Owner: taskmodel.SharedOwner()}) {
		t.Error("a visitor of a wiki public to read")
	}
}

// A guide pulls in only pages of its own place, and only a guide someone
// sees does: one no one sees (a user's folder of no user, a page in
// spaces/ itself) steers no assistant, and a
// space's guide (a made space's, a personal one's) pulls in nothing of the
// main space, so what they name there stays every editor's to write. A
// guide of the main space's folder (private/<user>/ and groups/<group>/,
// where 0.7 kept a user's and a group's pages, too) makes what it pulls in
// there its owners'.
func TestOnlyAGuideOthersFollowMakesPagesAnAdmins(t *testing.T) {
	t.Parallel()
	const pull = "# Guide\n\n@%snotes/%s.md\n"
	ac := testAccess(t, map[string]string{
		"main/notes/a": "# A\n", "main/notes/b": "# B\n", "main/notes/c": "# C\n", "main/notes/d": "# D\n", "main/notes/e": "# E\n",
		"main/notes/f": "# F\n", "main/notes/g": "# G\n", "main/notes/h": "# H\n",
		"main/private/alice/AGENTS": fmt.Sprintf(pull, "../../", "a"), "main/groups/dev/CLAUDE": fmt.Sprintf(pull, "../../", "b"),
		"~/alice/home/AGENTS":       fmt.Sprintf(pull, "../../../main/", "d"),
		"main/Private/alice/AGENTS": fmt.Sprintf(pull, "../../", "h"),
		"dev/AGENTS":                fmt.Sprintf(pull, "../main/", "f"), "main/team/x/AGENTS": fmt.Sprintf(pull, "../../", "g"),
	})
	// Guides in no store's folder: a user's of no user, a folder at the top
	// no space is, and the top itself.
	_ = os.MkdirAll(filepath.Join(ac.Cfg.Data, "~", "ghost", "home"), 0o777)
	_ = os.WriteFile(filepath.Join(ac.Cfg.Data, "~", "ghost", "home", "AGENTS.md"), []byte(fmt.Sprintf(pull, "../../../main/", "c")), 0o666)
	_ = os.MkdirAll(filepath.Join(ac.Cfg.Data, "Not_A_Group"), 0o777)
	_ = os.WriteFile(filepath.Join(ac.Cfg.Data, "Not_A_Group", "AGENTS.md"), []byte(fmt.Sprintf(pull, "../main/", "e")), 0o666)
	_ = os.WriteFile(filepath.Join(ac.Cfg.Data, "AGENTS.md"), []byte(fmt.Sprintf(pull, "main/", "e")), 0o666)
	withGroups(t, ac, nil, "alice:dev", "bob")
	bob := AsUser("bob")
	for slug, want := range map[string]bool{"main/notes/a": false, "main/notes/b": false, "main/notes/c": true, "main/notes/d": true, "main/notes/e": true,
		"main/notes/h": false, "main/notes/f": true, "main/notes/g": false} {
		if got := ac.CanWrite(bob, slug); got != want {
			t.Errorf("bob writes %s: %v, want %v", slug, got, want)
		}
	}
}

// What git holds in main's private/ and groups/, where Zonewiki 0.7
// kept a user's and a group's pages, is the main space's as any path
// there: who is in the main space reads it, and its names in a commit's
// message, whoever the folder names; who isn't (a connection given dev
// alone) reads neither. But a space's own word in such a path ("dev/plan"
// in "main/groups/dev/plan") is hidden from who doesn't see that space, as
// anywhere in a message (docs/spec/security.md). A task registry there is
// the main space's, whose list names are hidden from who doesn't see the
// main space's tasks.
func TestTheOldFoldersPastIsTheMainSpaces(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice:dev", "bob")
	storetest.GitOn(t, ac.Store, "main", "dev") // dev a store of the history's
	devOnly := Less{Spaces: &[]string{"dev"}}.Asker("alice")
	for _, rel := range []string{"main/private/alice/plan.md", "main/groups/dev/plan.md", "main/PRIVATE/Alice/plan.md", "main/groupſ/dev/plan.md", "main/groups/gone/plan.md"} {
		msg := "Rename " + strings.TrimSuffix(rel, ".md") + " to main/notes/plan"
		hidden := []string{rel, "main/notes/plan.md"}
		for _, who := range []Asker{AsUser("bob"), AsUser("alice")} {
			if p := ac.HistoryPlaceOf(rel); p != ac.PlaceOf(rel) || !p.Shared() {
				t.Errorf("HistoryPlaceOf(%s) = %+v", rel, p)
			}
			if !ac.CanSeeInHistory(who, rel) || !ac.CanSeePath(who, rel) {
				t.Errorf("%s doesn't read %s", who.Name, rel)
			}
			want := msg
			if who.Name == "bob" && strings.Contains(rel, "/dev/") {
				want = "Rename a private page" // with the rest of its line
			}
			if got := ac.HideCommitNames(who, hidePrivateNamesCommit, msg, hidden); got != want {
				t.Errorf("%s: %q, want %q", who.Name, got, want)
			}
		}
		if ac.CanSeeInHistory(devOnly, rel) {
			t.Errorf("a connection given dev alone reads %s", rel)
		}
		if got := ac.HideCommitNames(devOnly, hidePrivateNamesCommit, msg, hidden); strings.Contains(strings.ToLower(got), "plan") {
			t.Errorf("a connection given dev alone: %q", got)
		}
	}
	mainOwner, _ := place.Everyone().TasksOwner()
	for _, rel := range []string{"main/groups/dev/_tasks/tasks.json", "main/private/alice/_tasks/tasks.json"} {
		if got := ac.unseenTaskOwners(devOnly, []string{rel}); !slices.Equal(got, []Owner{mainOwner}) {
			t.Errorf("%s: the owners unseen by a connection given dev alone: %v", rel, got)
		}
		if got := ac.unseenTaskOwners(AsUser("bob"), []string{rel}); got != nil {
			t.Errorf("%s: the owners unseen by bob: %v", rel, got)
		}
	}
}

// A path in no store's folder as spelled (a space's or a user's folder in
// another case, with ſ for s or the Kelvin sign for k, or in the old
// spaces/) is no one's: a commit message that spells a hidden path so is
// hidden all the same, never shown for a word of no space, and a task's
// folder spelled so is seen by no one (CanSeePath). main's own folders
// private/ and groups/ are read as any of its paths, in any case, but for
// the word of a space in one, hidden from who doesn't see that space.
func TestAPathsFolderIsReadInAnyCaseAsPlaceOfFolds(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice:dev", "bob:desk")
	storetest.GitOn(t, ac.Store, "main", "dev") // dev a store of the history's
	const kelvin = "\u212a"
	id := "0a1b2c3d-0000-4000-8000-00000000abcd"
	for _, c := range []struct {
		msg    string
		hidden []string
		want   string
	}{
		{"Move ~/Alice/home/secret plan to main/x", []string{"~/Alice/home/secret plan.md"}, "Move a private page to main/x"},
		{"Move ~/Alice/home/secret plan to main/x", nil, "Move a private page"},
		{"Move ~/ALICE/home/secret to main/x", nil, "Move a private page"},
		{"Move ſpaces/~alice/secret plan to main/x", []string{"ſpaces/~alice/secret plan.md"}, "Move a private page to main/x"},
		{"Move ſpaces/~alice/secret plan to main/x", nil, "Move ſpaces/a private page"},
		{"Move ſPACES/~alice/secret to main/x", nil, "Move ſPACES/a private page"},
		{"Rename Dev/secret to main/x", nil, "Rename a group's page"},
		{"Rename DEV/secret to main/x", []string{"DEV/secret.md"}, "Rename a private page to main/x"},
		{"Rename spaces/dev/secret to main/x", nil, "Rename a group's page"},
		{"Upload ~/alice/home/_taſks/files/" + id + "/_assets/secret.png to main/x", nil, "Upload a task's file"},
		{"Upload ~/alice/home/_tas" + kelvin + "s/files/" + id + "/_assets/secret.png to main/x", nil, "Upload a task's file"},
		{"Upload ~/alice/home/_tasks/fileſ/" + id + "/_assets/secret.png to main/x", nil, "Upload a task's file"},
	} {
		if got := ac.HideCommitNames(AsUser("bob"), hidePrivateNamesCommit, c.msg, c.hidden); got != c.want {
			t.Errorf("%q, %q: %q, want %q", c.msg, c.hidden, got, c.want)
		}
	}
	for _, c := range []struct{ who, msg, want string }{
		{"bob", "Rename main/groupſ/desk/plan to main/plan", "Rename main/groupſ/desk/plan to main/plan"},
		{"bob", "Rename main/PRIVATE/alice/plan to main/plan", "Rename main/PRIVATE/alice/plan to main/plan"},
		{"alice", "Rename main/groupſ/dev/plan to main/plan", "Rename main/groupſ/dev/plan to main/plan"},
		{"bob", "Rename main/groupſ/dev/plan to main/plan", "Rename a private page"},
	} {
		if got := ac.HideCommitNames(AsUser(c.who), hidePrivateNamesCommit, c.msg, nil); got != c.want {
			t.Errorf("%s, %q: %q, want %q", c.who, c.msg, got, c.want)
		}
	}
	for _, rel := range []string{"~/Bob/home/x.md", "Des" + kelvin + "/x.md", "DESK/x.md", "ſpaces/~bob/x.md", "Main/x.md",
		"Main/_tasks/files/" + id + "/_assets/scan.png", "Desk/_tasks/files/" + id + "/_assets/scan.png"} {
		if ac.CanSeePath(AsUser("bob"), rel) {
			t.Errorf("bob sees %s", rel)
		}
	}
	for _, rel := range []string{"main/_tasks/tasks.json", "main/_TASKS/tasks.json", "Main/_tasks/tasks.json",
		"main/_TASKS/FILES/" + id + "/_assets/scan.png"} {
		if ac.CanSeePath(AsUser(store.Visitor), rel) {
			t.Errorf("a visitor sees %s", rel)
		}
	}
}

// No one's place is never the main space's: what lies in no store (the
// wiki's top, a user's folder of no user, a folded case, an unclean rel)
// has no folder (ok false), no PlaceAt and no history of the main
// space's, while a path in main/ is the main space's, in its folder
// (MainFolder). The rules that read "this is the main space's" by path
// (placeOf, HistoryPlaceOf, SpaceTopByName, KeptNowhere) all
// ask MainHolds.
func TestNoOnesPlaceIsNeverTheMainSpaces(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	for _, rel := range []string{"index", "spaces", "spaces.md", "Spaces", "spaces/x", "~", "~/ghost/home/x", "~ghost/x", "Main/x",
		"main/../index", "\u017fpaces/~/ghost/x"} {
		for how, p := range map[string]place.Place{"PlaceOf": ac.PlaceOf(rel), "HistoryPlaceOf": ac.HistoryPlaceOf(rel)} {
			if f, ok := p.Folder(); p != (place.Place{}) || ok || f != "" {
				t.Errorf("%s(%q) = %+v, folder %q %v: want no one's, with no folder", how, rel, p, f, ok)
			}
		}
		if p := ac.PlaceOf(rel); p.Lists(place.Everyone()) || place.Everyone().Lists(p) {
			t.Errorf("%q is listed with the main space's top", rel)
		}
	}
	for _, rel := range []string{"main/index", "main/docs/x", "main/private/alice/x", "main/groups/dev/x", "main/spaces/x", "main/spacesx/y"} {
		for how, p := range map[string]place.Place{"PlaceOf": ac.PlaceOf(rel), "HistoryPlaceOf": ac.HistoryPlaceOf(rel)} {
			if f, ok := p.Folder(); p != place.Everyone() || !ok || f != place.MainFolder() {
				t.Errorf("%s(%q) = %+v, folder %q %v: want the main space's", how, rel, p, f, ok)
			}
		}
	}
	// PlaceAt names a user's or a space's folder, never the main space's
	// nor no one's.
	for _, folder := range []string{place.MainFolder(), "", "spaces", "~", "~/ghost", "~/ghost/home", "~/Alice/home", "Main"} {
		if p, ok := ac.PlaceAt(folder); ok || p != (place.Place{}) {
			t.Errorf("PlaceAt(%q) = %+v, %v", folder, p, ok)
		}
	}
	if p, ok := ac.PlaceAt("dev"); !ok || p.Kind != place.OfSpace || p.Name != "dev" {
		t.Errorf("PlaceAt(dev) = %+v, %v", p, ok)
	}
	for folder, want := range map[string]bool{place.MainFolder(): true, "": true, "~": true, "~/alice": true, "dev": true,
		"~/alice/home": true, "dev/x": false, "main/x": false, "main/docs": false} {
		if got := ac.SpaceTopByName(folder); got != want {
			t.Errorf("SpaceTopByName(%q) = %v, want %v", folder, got, want)
		}
	}
	for rel, want := range map[string]bool{"spaces": true, "Spaces.md": true, "index": true, "Main/x": true, "main/../index": true,
		"main/index": false, "dev/x": false, "~/ghost/home/x": false} {
		if got := ac.KeptNowhere(rel); got != want {
			t.Errorf("KeptNowhere(%q) = %v, want %v", rel, got, want)
		}
	}
}

// StrayMarksLine names the users' folders where they are kept, in ~/ at
// the top, none in spaces/.
func TestR7hStrayMarksLineSaysTheLayoutsUsersFolder(t *testing.T) {
	ac := testAccess(t, nil)
	want := `where only a user's folder may start with one (~/<name>/home/)`
	if line := ac.StrayMarksLine([]string{"a~b.md"}); !strings.Contains(line, want) {
		t.Errorf("%s, want %q in it", line, want)
	}
}
