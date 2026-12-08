package wiki_test

import (
	"fmt"
	"maps"
	"os"
	pathpkg "path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/textsearch"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestAccessWithoutUsers(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	for _, slug := range []string{"index", "spaces/~/alice/diary", "spaces/~/x"} {
		if p := wk.PlaceOf(slug); p.User() != "" || !p.Shared() || !wk.CanSee(wiki.Asker{}, slug) || !wk.CanWrite(wiki.Asker{}, slug) {
			t.Errorf("%s: private without users", slug)
		}
	}
	if !wk.CanSeePath(wiki.Asker{}, "spaces/~/alice/_tasks/tasks.json") || !wk.CanSeePath(wiki.Asker{}, "spaces/~/alice/_assets/a.png") ||
		wk.CanSeePath(wiki.Asker{}, ".leaf/config") || wk.CanSeePath(wiki.Asker{}, ".zone/config") || wk.CanSeePath(wiki.Asker{}, ".zone/secret_key") {
		t.Error("paths")
	}
}

func TestAccessWithUsers(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "mary-ann")
	for _, c := range []struct {
		slug, owner string
		private     bool
		alice, bob  bool
	}{
		{"index", "", false, true, true},
		{"private", "", true, false, false}, // the name of a closed folder at the top: no one's, a page too
		{"spaces", "", true, false, false},
		{"privately/x", "", false, true, true},
		{"spacesx/~alice/x", "", false, true, true},
		{"notes/spaces/~/alice/x", "", false, true, true},
		{"spaces/~/alice/diary", "alice", true, true, false},
		{"Spaces/~/Alice/Diary", "alice", true, true, false},
		{"spaces/~/alice", "", true, false, false}, // a page beside the folders: no one's
		{"spaces/~/carol/x", "", true, false, false},
		{"spaces/~/mary-ann/x", "mary-ann", true, false, false},
		{"spaces/alice/x", "", true, false, false}, // a group's folder, of the group alice: no user's
		{"spaces/~", "", true, false, false},
		{"spaces/~/x", "", true, false, false},
		{"spaces/~/~alice/x", "", true, false, false},
		// The users' folders before they had their own folder in spaces/: no one's, no other spelling of hers.
		{"spaces/~alice/diary", "", true, false, false},
		{"Spaces/~Alice/Diary", "", true, false, false},
		{"spaces/~alice", "", true, false, false},
		{"spaces/~/alice/../../~alice/diary", "", true, false, false},
		{"spaces/%7Ealice/x", "", true, false, false}, // a path is judged as the file system names it: percent-encoding is a route's
		{"Spaces/~/ALICE/x", "alice", true, true, false},
		{"spaces//~/alice/diary", "alice", true, true, false},
		// Where a user's pages were kept before spaces/: no one's, whoever it names.
		{"private/alice/diary", "", true, false, false},
		{"Private/Alice/Diary", "", true, false, false},
		{"private/~alice/diary", "", true, false, false},
		{"groups/alice/diary", "", true, false, false},
		{"GROUPS/x", "", true, false, false},
		// Judged as SafePath opens them, cleaned.
		{"spaces/~/bob/../alice/diary", "alice", true, true, false},
		{"spaces/~/alice/../bob/x", "", true, false, false},
		{"spaces/~/alice/../../../private/alice/x", "", true, false, false},
		{"spaces/~/alice/./diary", "alice", true, true, false},
		{"notes/../spaces/~/alice/x", "alice", true, true, false},
		{"spaces/~/alice/../../../index", "", false, true, true},
		{"spaces/~/alice/../../index", "", true, false, false}, // spaces/index: a page beside the folders
	} {
		if p := wk.PlaceOf(c.slug); p.User() != c.owner || p.Shared() == c.private {
			t.Errorf("PlaceOf(%s) = %+v", c.slug, p)
		}
		if wk.CanSee(wiki.AsUser("alice"), c.slug) != c.alice || wk.CanSee(wiki.AsUser("bob"), c.slug) != c.bob || wk.CanWrite(wiki.AsUser("alice"), c.slug) != c.alice {
			t.Errorf("%s: alice %v bob %v", c.slug, wk.CanSee(wiki.AsUser("alice"), c.slug), wk.CanSee(wiki.AsUser("bob"), c.slug))
		}
		if wk.CanSee(wiki.Asker{}, c.slug) != !c.private {
			t.Errorf("%s: no user", c.slug)
		}
	}
	for path, want := range map[string]bool{
		"index.md": true, "spaces/~/alice/diary.md": true, "spaces/~/bob/x.md": false, "spaces/~/alice/img.png": true,
		"_assets/a.png": true, "spaces/~/alice/_assets/a.png": true, "spaces/~/mary-ann/_assets/a.png": false,
		"spaces/_assets/a.png": false, "_tasks/tasks.json": true, "spaces/~/alice/_tasks/tasks.json": true,
		"spaces/~/mary-ann/_tasks/tasks.json": false, "_tasks/users.json": true,
		"private/alice/diary.md": false, "private/alice/_assets/a.png": false, "private/alice/_tasks/tasks.json": false,
		"Private/alice/diary.md": false, "groups/x/a.md": false, "spaces/alice/a.md": false,
	} {
		if wk.CanSeePath(wiki.AsUser("alice"), path) != want {
			t.Errorf("CanSeePath(alice, %s) != %v", path, want)
		}
	}
}

func TestHiddenPageAndSharing(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"secret/x": "# X\n"}) // noshare secret/ (testWiki)
	wikitest.WithUsers(t, wk, "alice")
	alice, aliceSharing := &wiki.Req{User: wiki.AsUser("alice")}, &wiki.Req{User: wiki.AsUser("alice"), Sharing: true}
	if wk.HiddenPage(alice, "spaces/~/alice/x") || !wk.HiddenPage(&wiki.Req{User: wiki.AsUser("bob")}, "spaces/~/alice/x") {
		t.Error("private")
	}
	if wk.HiddenPage(alice, "secret/x") || !wk.HiddenPage(aliceSharing, "secret/x") || !wk.HiddenPage(aliceSharing, "spaces/~/bob/x") {
		t.Error("sharing")
	}
	if wk.HiddenPage(nil, "spaces/~/bob/x") {
		t.Error("no request (Zonewiki itself) sees everything")
	}
}

func TestStrayPrivate(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"spaces/~/alice/a": "# A\n", "spaces/~/carol/c": "# C\n", "spaces/~/loose": "# L\n"})
	if wk.StrayPrivate() != nil {
		t.Error("without users")
	}
	wikitest.WithUsers(t, wk, "alice")
	_ = os.WriteFile(filepath.Join(wk.Cfg.Data, place.SpacesDir, ".DS_Store"), nil, 0o666)
	if got := wk.StrayPrivate(); !slices.Equal(got, []string{"spaces/~/carol", "spaces/~/loose.md"}) {
		t.Errorf("%v", got)
	}
}

// A "~" where no page's name may hold one (UserMarkPlaced) is named for the
// start's warning, by its path as on disk: a page's, a folder's that holds
// pages (once, not what lies in it), one in a user's folder, one in
// private/ of the earlier layout; with users or without. A user's folder
// itself isn't, nor what lies in Zonewiki's own folders, nor a folder of
// no page. A long list is cut; an earlier Zonewiki is named only where it
// still opens the wiki (its format before 2).
func TestStrayMarks(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"index": "# Home\n", "notes/a~b": "# A\n", "~drafts/x": "# X\n", "~drafts/y": "# Y\n",
		"spaces/~/alice/x": "# X\n", "spaces/~/alice/~scratch": "# S\n", "private/alice/~scratch": "# S\n", "deep/~sub/more/z": "# Z\n"})
	for _, rel := range []string{"_assets/~x.md", ".zone/~x.md", "_tasks/~y/z.md", "~empty/note.txt", "notes/~x.txt", ".~hidden/x.md"} {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte("# X\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"deep/~sub/", "notes/a~b.md", "private/alice/~scratch.md", "spaces/~/alice/~scratch.md", "~drafts/"}
	if got := wk.StrayMarks(); !slices.Equal(got, want) {
		t.Errorf("without users: %v", got)
	}
	line := wk.StrayMarksLine(wk.StrayMarks())
	for _, w := range append(slices.Clone(want), `without the "~"`, "by hand", "earlier Zonewiki") {
		if !strings.Contains(line, w) {
			t.Errorf("the line doesn't say %q: %s", w, line)
		}
	}
	if strings.Contains(line, "spaces/~/alice/x") || strings.Contains(line, "# ") {
		t.Errorf("the line names more than the paths: %s", line)
	}
	wikitest.WithUsers(t, wk, "alice")
	if got := wk.StrayMarks(); !slices.Equal(got, want) {
		t.Errorf("with users: %v", got)
	}
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, store.FormatFileName), []byte("2\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if line := wk.StrayMarksLine(want); strings.Contains(line, "earlier Zonewiki") {
		t.Errorf("in format 2 an earlier Zonewiki is named: %s", line)
	}
	var many []string
	for i := range 25 {
		many = append(many, fmt.Sprintf("n%02d~.md", i))
	}
	if line := wk.StrayMarksLine(many); !strings.Contains(line, "n19~.md, and 5 more") || strings.Contains(line, "n20~.md") {
		t.Errorf("a long list: %s", line)
	}
	if wk.StrayMarksLine(nil) != "" {
		t.Error("a line for none")
	}
}

// What lies in spaces/ outside the users' folders that no one sees is
// StraySpaces', a user's folder never among it; and private/ and groups/ at
// the wiki's top are named for a warning with users, as they are no one's.
func TestStrayGroupsAndClosedFolders(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"spaces/~/alice/a": "# A\n", "spaces/~/carol/c": "# C\n", "spaces/dev/x": "# X\n",
		"spaces/nobody/x": "# X\n", "spaces/Not_A_Group/x": "# X\n", "spaces/loose": "# L\n", "private/alice/a": "# A\n",
		"Groups/dev/x": "# X\n", "notes/private/x": "# X\n"})
	if wk.StraySpaces() != nil || wk.ClosedFolders() != nil {
		t.Error("without users")
	}
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	if got := wk.StraySpaces(); !slices.Equal(got, []string{"spaces/Not_A_Group", "spaces/loose.md", "spaces/nobody"}) {
		t.Errorf("StraySpaces: %v", got)
	}
	if got := wk.ClosedFolders(); !slices.Equal(got, []string{"Groups", "private"}) {
		t.Errorf("ClosedFolders: %v", got)
	}
}

func TestQuicknoteNotesInPrivateFolders(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	note := "spaces/~/alice/2026-10-27_12-00-00_idea"
	if !wk.IsQuicknote("2026-10-27_12-00-00_idea") || wk.IsQuicknote(note) {
		t.Error("without users only top-level notes are notes")
	}
	wikitest.WithUsers(t, wk, "alice")
	if !wk.IsQuicknote(note) || wk.IsQuicknote("spaces/~/carol/2026-10-27_12-00-00_idea") ||
		wk.IsQuicknote("spaces/~/alice/x/2026-10-27_12-00-00_idea") || wk.IsQuicknote("notes/2026-10-27_12-00-00_idea") {
		t.Error("with users: at the top of a user's folder")
	}
	if wiki.NoteDate(note) != "2026-10-27" || wk.PrivateFolder(wiki.AsUser("alice")) != "spaces/~/alice" || wk.PrivateFolder(wiki.Asker{}) != "" {
		t.Error("NoteDate, PrivateFolder")
	}
}

func TestInQuicknote(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	old, mine, theirs := "2026-10-27_12-00-00_idea", "spaces/~/alice/2026-10-27_12-00-00_idea", "spaces/~/carol/2026-10-27_12-00-00_idea"
	if !wk.InQuicknote(wiki.Asker{}, old) || wk.InQuicknote(wiki.Asker{}, "notes") {
		t.Error("without users: the top-level notes")
	}
	wikitest.WithUsers(t, wk, "alice")
	if !wk.InQuicknote(wiki.AsUser("alice"), mine) || wk.InQuicknote(wiki.AsUser("alice"), old) || wk.InQuicknote(wiki.AsUser("alice"), theirs) || !wk.InQuicknote(wiki.Asker{}, old) {
		t.Error("with users: only the user's own; Zonewiki itself sees all")
	}
}

func TestHideNames(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	msg := "Promote spaces/~/alice/2026-10-27_12-00-00_idea to idea (MCP)"
	if wk.HideNames(wiki.AsUser("bob"), msg, nil) != msg {
		t.Error("without users nothing is private")
	}
	wikitest.WithUsers(t, wk, "alice", "bob")
	for user, want := range map[string]string{
		"alice": msg,
		"bob":   "Promote a private page to idea (MCP)",
	} {
		if got := wk.HideNames(wiki.AsUser(user), msg, nil); got != want {
			t.Errorf("%s: %q", user, got)
		}
	}
	// Someone's own commit: a folder without its "/", and in another case.
	files := []string{"spaces/~/alice/how to quit/a.md", "spaces/~/alice/how to quit/deep and down/b.md"}
	for msg, want := range map[string]string{
		"moved spaces/~/alice/how to quit into notes":             "moved a private page into notes",
		"Move SPACES/~/Alice/how to quit/ to notes/x/":            "Move a private page to notes/x/",
		"moved SPACES/~/alice/how to quit/deep and down to notes": "moved a private page to notes",
		"spaces/~/alice/how to quitting stays as the pattern has": "a private page to quitting stays as the pattern has",
		// Letters whose small form takes fewer bytes, or more, leave every place where it is.
		"İ moved spaces/~/alice/how to quit into notes Ⱥ": "İ moved a private page into notes Ⱥ",
		"Ⱥ moved SPACES/~/alice/how to quit into notes ẞ": "Ⱥ moved a private page into notes ẞ",
	} {
		if got := wk.HideNames(wiki.AsUser("bob"), msg, files); got != want {
			t.Errorf("%q: %q, want %q", msg, got, want)
		}
		if got := wk.HideNames(wiki.AsUser("alice"), msg, files); got != msg {
			t.Errorf("alice reads her own: %q", got)
		}
	}
	if got := wiki.ReplaceName("İ éspaces/~/alice/x (1)  Ⱥ", "spaces/~/alice/x (1)", "a private page"); got != "İ éspaces/~/alice/x (1)  Ⱥ" {
		t.Errorf("a name that doesn't stand whole: %q", got)
	}
	// A folder of the reader's own stays named, whatever else of it is hidden (a file no one is shown).
	own := "Move spaces/~/bob/x y/ to spaces/~/bob/z/"
	if got := wk.HideNames(wiki.AsUser("bob"), own, []string{"spaces/~/bob/x y/.DS_Store", "spaces/~/bob/x y/a.md"}); got != own {
		t.Errorf("bob's own folder: %q", got)
	}
	for msg, want := range map[string]string{
		"Rename spaces/~/bob/a to spaces/~/alice/b.": "Rename spaces/~/bob/a to a private page.",
		// Only a path that starts there.
		"Rename notspaces/x to archive/x":         "Rename notspaces/x to archive/x",
		"Edit notes/spaces/~/alice/x":             "Edit notes/spaces/~/alice/x",
		"Upload spaces/~/alice/_assets/photo.png": "Upload a private page",
		"Move (spaces/~/alice/a) to x":            "Move (a private page) to x",
		"spaces/~/alice/a, spaces/~/bob/b":        "a private page, spaces/~/bob/b",
		// A folder made by hand in another case is the same user's (PlaceOf).
		"Rename Spaces/~/alice/a to x": "Rename a private page to x",
		// A name in any script, with spaces: hidden whole, up to what goes on
		// with the message.
		"Rename spaces/~/alice/gehälter-übersicht to notes":      "Rename a private page to notes",
		"Upload spaces/~/alice/_assets/Arztbrief März.pdf":       "Upload a private page",
		"Upload spaces/~/alice/_assets/Arztbrief März.pdf (MCP)": "Upload a private page (MCP)",
		"Move spaces/~/alice/a b/ to spaces/~/alice/c d/":        "Move a private page to a private page",
		"Rename spaces/~/alice/a to notes, then spaces/~/bob/b":  "Rename a private page to notes, then spaces/~/bob/b",
		// A task's file in a space bob isn't in (a task no one has, made
		// yet or any more, among them): its id and its name are that
		// space's past.
		"Upload spaces/~/alice/_tasks/files/0a1b2c3d-0000-4000-8000-00000000abcd/_assets/scan.png": "Upload a task's file",
		"Upload x_tasks/files/0a1b/_assets/scan.png":                                               "Upload x_tasks/files/0a1b/_assets/scan.png",
	} {
		if got := wk.HideNames(wiki.AsUser("bob"), msg, nil); got != want {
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
		{"Upload spaces/~/alice/_assets/Brief to Mom (Kopie).pdf", []string{"spaces/~/alice/_assets/Brief to Mom (Kopie).pdf"},
			"Upload a private page"},
		{"Rename spaces/~/alice/Brief, 1 to brief", []string{"spaces/~/alice/Brief, 1.md"}, "Rename a private page to brief"},
		{"Rename spaces/~/alice/ab to spaces/~/alice/a", []string{"spaces/~/alice/a.md"}, "Rename a private page to a private page"},
		{"Share spaces/dev/plan (alt) to plan", []string{"spaces/dev/plan (alt).md"}, "Share a group's page to plan"},
		// A folder such a file is in, as a message writes one, reads as a
		// page does: whole too, the folders in it as well, and for several
		// files in one message.
		{"Move spaces/~/alice/how to quit/ to notes/x/ (MCP)",
			[]string{"spaces/~/alice/how to quit/a.md", "spaces/~/alice/how to quit/sub, two/b.md"}, "Move a private page to notes/x/ (MCP)"},
		{"Move spaces/dev/how to quit/ to notes/x/", []string{"spaces/dev/how to quit/a.md"}, "Move a group's page to notes/x/"},
		{"Move spaces/dev/a, b (c)/ to spaces/dev/“d” and 'é'/", []string{"spaces/dev/a, b (c)/x.md", "spaces/dev/“d” and 'é'/x.md", "spaces/dev/“d” and 'é'/y.md"},
			"Move a group's page to a group's page"},
		{"Save spaces/~/alice/how to quit/sub, two/", []string{"spaces/~/alice/how to quit/sub, two/b.md"}, "Save a private page"},
		{"Move spaces/~/alice/in a/ to spaces/~/alice/in a/b and c/", []string{"spaces/~/alice/in a/x.md", "spaces/~/alice/in a/b and c/x.md"},
			"Move a private page to a private page"},
		// Not the folder of a file that is everyone's, nor a part of a path.
		{"Move notes/how to/ to spaces/~/alice/x/", []string{"notes/how to/a.md", "spaces/~/alice/x/a.md"}, "Move notes/how to/ to a private page"},
		{"Move xspaces/~/alice/a b/ to notes/", []string{"spaces/~/alice/a b/x.md"}, "Move xspaces/~/alice/a b/ to notes/"},
		// A place's own folder is its user's or group's name: by the pattern.
		{"The group dev is called ops: spaces/dev/ is spaces/ops/", []string{"spaces/dev/a.md", "spaces/ops/a.md"},
			"The group dev is called ops: a group's page"},
		{"Save 2 files in spaces/~/alice", []string{"spaces/~/alice/a b.md", "spaces/~/alice/c.md"}, "Save 2 files in a private page"},
	} {
		if got := wk.HideNames(wiki.AsUser("bob"), c.msg, c.hidden); got != c.want {
			t.Errorf("%q, %q: %q", c.msg, c.hidden, got)
		}
	}
	// Whose folder it is reads its name, also where the list of files holds
	// one of theirs (the watched changes' list: what they don't list).
	if msg := "Move spaces/~/alice/how to quit/ to notes/x/"; wk.HideNames(wiki.AsUser("alice"), msg, []string{"spaces/~/alice/how to quit/photo.png"}) != msg {
		t.Error("alice's own folder")
	}
	if got := wiki.FoldersWithin("spaces/~/alice/a b/c/d.md"); !slices.Equal(got, []string{"spaces/~/alice/a b/", "spaces/~/alice/a b/c/"}) || wiki.FoldersWithin("spaces/~/alice/d.md") != nil {
		t.Errorf("FoldersWithin: %q", got)
	}
	// A path in private/ or groups/, where users' and groups' pages were
	// kept before spaces/, is named as the history names it to who is in
	// the place it became (HistoryPlaceOf: alice's own, in any case), and
	// to no one else; a group's there to no one here, who is in none.
	for msg, want := range map[string]string{
		"Create private/alice/plan":            "Create a private page",
		"Move PRIVATE/alice/plans/ to notes/":  "Move a private page to notes/",
		"Rename groups/dev/roadmap to roadmap": "Rename a group's page to roadmap",
		"Edit notes/private/alice/x":           "Edit notes/private/alice/x",
	} {
		for _, user := range []string{"alice", "bob"} {
			want := want
			if user == "alice" && strings.Contains(strings.ToLower(msg), " private/alice/") {
				want = msg
			}
			if got := wk.HideNames(wiki.AsUser(user), msg, nil); got != want {
				t.Errorf("%s: %q: %q, want %q", user, msg, got, want)
			}
		}
	}
	// alice sees her own names.
	if msg := "Upload spaces/~/alice/_assets/Arztbrief März.pdf"; wk.HideNames(wiki.AsUser("alice"), msg, nil) != msg {
		t.Error("alice's own upload")
	}
}

// What isn't a clean path, as git names a file with -z, is no one's to
// see: git's quoting of a name it printed without -z (which named no
// private folder), a backslash, a control character, a "." or ".." part.
func TestCanSeePathOnlyOfCleanPaths(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	for path, want := range map[string]bool{
		"spaces/~/alice/_assets/Arztbrief März.pdf": true, "spaces/~/alice/notes/": true, "notes/a b.md": true,
		`_assets/Offer "final".pdf`: true, `"notes".md`: false,
		`"spaces/~/alice/_assets/Arztbrief M\303\244rz.pdf"`: false, `"notes/K\303\274che.md"`: false,
		`notes/a\b.md`: false, "notes/a\nb.md": false, "notes/a\x1eb.md": false, "notes/../spaces/~/alice/x.md": false,
		"notes/./x.md": false, "/notes/x.md": false, "notes//x.md": false, "": false,
	} {
		if got := wk.CanSeePath(wiki.AsUser("alice"), path); got != want {
			t.Errorf("CanSeePath(alice, %q) = %v", path, got)
		}
		if strings.HasPrefix(path, "spaces/~/alice") && wk.CanSeePath(wiki.AsUser("bob"), path) {
			t.Errorf("CanSeePath(bob, %q)", path)
		}
	}
}

// A place and the places within it: who sees one sees the other.
func TestPlaceWithin(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	shared, alice, bob, none := wk.PlaceOf("notes/x"), wk.PlaceOf("spaces/~/alice/x"), wk.PlaceOf("spaces/~/bob/x"), wk.PlaceOf("spaces/~/carol/x")
	if !shared.Shared() || alice.User() != "alice" || !wk.Own(alice, wiki.AsUser("alice")) || wk.Own(alice, wiki.AsUser("bob")) || none.User() != "" || none.Shared() ||
		wk.Sees(none, wiki.AsUser("alice")) || wk.Sees(none, wiki.Asker{}) || wk.Own(shared, wiki.AsUser("alice")) {
		t.Errorf("places %+v %+v %+v", shared, alice, none)
	}
	for _, c := range []struct {
		name string
		p, q wiki.Place
		want bool
	}{
		{"shared in shared", shared, shared, true}, {"alice in shared", alice, shared, true}, {"no one's in shared", none, shared, true},
		{"alice in alice", alice, wk.PlaceOf("spaces/~/alice/deep/y"), true},
		{"shared in alice", shared, alice, false}, {"alice in bob", alice, bob, false}, {"alice in no one's", alice, none, false},
		{"shared in no one's", shared, none, false},
	} {
		if got := wk.Within(c.p, c.q); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// A group's folder (docs/spec/users.md, Group pages): spaces/<group>/ is
// its members', whoever they are now; anything else in spaces/ no one's.
func TestGroupFolders(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, map[string][]string{"product": {"dev", "design"}}, "alice:dev", "bob:design", "carol", "dana:ops", "eve:dev")
	wk.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Settings().Users["eve"].Disabled = true
	for _, c := range []struct {
		slug               string
		kind               wiki.PlaceKind
		group              string
		alice, bob, others bool
	}{
		{"spaces/dev/roadmap", place.OfSpace, "dev", true, false, false},
		{"Spaces/Dev/Roadmap", place.OfSpace, "dev", true, false, false},
		{"spaces/dev/deep/down/x", place.OfSpace, "dev", true, false, false},
		{"spaces/design/x", place.OfSpace, "design", false, true, false},
		{"spaces/product/x", place.OfSpace, "product", true, true, false}, // by way of dev, of design
		{"spaces/nobody/x", place.OfSpace, "nobody", false, false, false}, // a group nobody is in: its folder all the same
		{"spaces/dev", place.OfNoOne, "", false, false, false},            // a page beside the folders
		{"spaces/Not_A_Group/x", place.OfNoOne, "", false, false, false},
		{"spaces/ops/../dev/x", place.OfSpace, "dev", true, false, false}, // judged as it is opened, cleaned
		{"spaces/dev/../../index", place.OfEveryone, "", true, true, true},
		{"groups", place.OfNoOne, "", false, false, false}, // the name of a closed folder at the top: no one's, a page too
		{"spaces", place.OfNoOne, "", false, false, false},
		{"notes/spaces/dev/x", place.OfEveryone, "", true, true, true},
		{"spaces/~/spaces/dev/x", place.OfNoOne, "", false, false, false},
		{"spaces/~/dev/x", place.OfNoOne, "", false, false, false}, // a user's folder, of no user: never the group's
		{"spaces//dev/x", place.OfSpace, "dev", true, false, false},
		{"spaces/dev/~x/y", place.OfSpace, "dev", true, false, false},
		// Where a group's pages were kept before spaces/: no one's.
		{"groups/dev/roadmap", place.OfNoOne, "", false, false, false},
		{"Groups/Dev/Roadmap", place.OfNoOne, "", false, false, false},
		{"private/groups/dev/x", place.OfNoOne, "", false, false, false},
	} {
		p := wk.PlaceOf(c.slug)
		if p.Kind != c.kind || p.Group() != c.group || p.User() != "" {
			t.Errorf("PlaceOf(%s) = %+v", c.slug, p)
		}
		if wk.CanSee(wiki.AsUser("alice"), c.slug) != c.alice || wk.CanSee(wiki.AsUser("bob"), c.slug) != c.bob {
			t.Errorf("%s: alice %v bob %v", c.slug, wk.CanSee(wiki.AsUser("alice"), c.slug), wk.CanSee(wiki.AsUser("bob"), c.slug))
		}
		// carol is in no group, dana an admin in another, a visitor and
		// Zonewiki's own "" in none; eve, disabled, is in no space, the
		// main space neither.
		for _, who := range []string{"carol", "dana", "eve", store.Visitor, "", "nobody"} {
			others := c.others && who != "eve"
			if wk.CanSee(wiki.AsUser(who), c.slug) != others || wk.CanWrite(wiki.AsUser(who), c.slug) && !others {
				t.Errorf("%s: %q sees %v", c.slug, who, wk.CanSee(wiki.AsUser(who), c.slug))
			}
		}
	}
	for path, want := range map[string]bool{
		"spaces/dev/roadmap.md": true, "spaces/dev/_assets/a.png": true, "spaces/design/_assets/a.png": false,
		"spaces/_assets/a.png": false, "spaces/product/x.md": true, "spaces/nobody/x.md": false, "spaces/loose.md": false,
	} {
		if wk.CanSeePath(wiki.AsUser("alice"), path) != want {
			t.Errorf("CanSeePath(alice, %s) != %v", path, want)
		}
		if wk.CanSeePath(wiki.AsUser("carol"), path) || wk.CanSeePath(wiki.AsUser(store.Visitor), path) {
			t.Errorf("%s: seen by someone in no group", path)
		}
	}
	// Whoever sees one place sees the other: to more people, never to fewer.
	shared, hers, dev, design, product, ops := wk.PlaceOf("x"), wk.PlaceOf("spaces/~/alice/x"), wk.PlaceOf("spaces/dev/x"), wk.PlaceOf("spaces/design/x"),
		wk.PlaceOf("spaces/product/x"), wk.PlaceOf("spaces/ops/x")
	for _, c := range []struct {
		name string
		p, q wiki.Place
		want bool
	}{
		{"hers in her group's", hers, dev, true}, {"hers in a group that includes hers", hers, product, true},
		{"hers in a group she isn't in", hers, design, false}, {"hers in shared", hers, shared, true},
		{"dev in shared", dev, shared, true}, {"dev in dev", dev, wk.PlaceOf("spaces/dev/sub/y"), true},
		{"dev in product", dev, product, true}, {"design in product", design, product, true},
		{"product in dev", product, dev, false}, {"dev in design", dev, design, false}, {"dev in ops", dev, ops, false},
		{"dev in hers", dev, hers, false}, {"shared in dev", shared, dev, false}, {"shared in product", shared, product, false},
		{"no one's in dev", wk.PlaceOf("spaces/loose"), dev, false},
	} {
		if got := wk.Within(c.p, c.q); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	// A commit message names no page of a group to who isn't in it.
	msg := "Rename spaces/dev/roadmap to roadmap, and notspaces/dev/x"
	if got := wk.HideNames(wiki.AsUser("carol"), msg, nil); got != "Rename a group's page to roadmap, and notspaces/dev/x" {
		t.Errorf("HideNames for carol: %q", got)
	}
	if got := wk.HideNames(wiki.AsUser("alice"), msg, nil); got != msg {
		t.Errorf("HideNames for alice: %q", got)
	}
	// A space's guide is its owners'; the others in it read it, an admin
	// among them, and an admin outside it doesn't see it.
	wikitest.WithGroups(t, wk, nil, "alice:dev", "dana:dev", "erin:dev", "frank")
	if err := wk.SetSpaceMembers("", "dev", []wiki.SpaceEntry{{Who: "@dev", Role: people.SpaceWrites}, {Who: "erin", Role: people.SpaceOwns}}); err != nil {
		t.Fatal(err)
	}
	wk.Settings().Users["dana"].Role, wk.Settings().Users["frank"].Role = people.RoleAdmin, people.RoleAdmin
	for who, want := range map[string]bool{"alice": false, "dana": false, "erin": true, "frank": false} {
		if wk.CanWrite(wiki.AsUser(who), "spaces/dev/AGENTS") != want || wk.CanWrite(wiki.AsUser(who), "spaces/dev/sub/claude") != want {
			t.Errorf("%s writes the space's guide: %v", who, !want)
		}
	}
	if !wk.CanSee(wiki.AsUser("alice"), "spaces/dev/AGENTS") || !wk.ReadOnly(wiki.AsUser("alice"), "spaces/dev/AGENTS") || !wk.ReadOnly(wiki.AsUser("dana"), "spaces/dev/AGENTS") ||
		!wk.CanWrite(wiki.AsUser("alice"), "spaces/dev/roadmap") || wk.ReadOnlyWhy(wiki.AsUser("alice"), "spaces/dev/AGENTS").String() != wiki.MsgSpaceGuide.With("dev").String() {
		t.Error("the space's guide for a member who doesn't own it")
	}
	// Without users spaces/ is an ordinary folder.
	wk.Settings().Users = nil
	if p := wk.PlaceOf("spaces/dev/x"); !p.Shared() || !wk.CanSee(wiki.Asker{}, "spaces/dev/x") {
		t.Error("spaces/ without users")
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
	// to a name its mover could have named: alice's watch of spaces/ and of
	// ops's folder stay when one given dev alone moves spaces/ away, and
	// what it reaches follows; she herself carries all that moved.
	keys := func() string {
		got := slices.Sorted(maps.Keys(wk.WatchesOf("alice").Watch))
		return strings.Join(got, " ")
	}
	for _, key := range []string{"spaces/", "spaces/dev/", "spaces/ops/"} {
		wk.SetWatch(alice, key, true)
	}
	onlyDev := alice.WithSpaces([]string{"main", "dev"})
	moved := map[string]string{"spaces/dev/roadmap": "z/dev/roadmap"}
	if wk.WatchesMoved(onlyDev, moved, "spaces", "z", false); keys() != "spaces/ spaces/ops/ z/dev/" {
		t.Errorf("after one given dev moved spaces/ to z/: %s", keys())
	}
	back := map[string]string{"z/dev/roadmap": "spaces/dev/roadmap"}
	if wk.WatchesMoved(onlyDev, back, "z", "spaces", false); keys() != "spaces/ spaces/dev/ spaces/ops/" {
		t.Errorf("and back: %s", keys())
	}
	if wk.WatchesMoved(alice, moved, "spaces", "z", false); keys() != "spaces/ops/ z/ z/dev/" {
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

// A "~" in a page's name is only the users' folder in spaces/ (spaces/~/,
// alice's spaces/~/alice/), with users or without: SafePath opens no other
// such name (spaces/~alice/, where the users' folders were before, among
// them), IterPages lists none, and mdtext.ToSlug makes none, so no
// page's name looks like a user's folder where it isn't one. A group's name
// never starts with "~", so no group's folder is a user's, and a user's
// name is never a group's folder: spaces/alice/ is the group alice's.
func TestATildeIsOnlyAUsersFolders(t *testing.T) {
	t.Parallel()
	for _, users := range []bool{false, true} {
		wk := wikitest.New(t, map[string]string{"spaces/~/alice/diary": "# Diary\n", "notes/a": "# A\n"})
		if users {
			wikitest.WithUsers(t, wk, "alice")
		}
		for slug, opens := range map[string]bool{
			"spaces/~/alice/diary": true, "spaces/~/alice/new": true, "Spaces/~/Alice/x": true, "spaces/~/ghost/x": true,
			"spaces//~/alice/x": true, "spaces/~/bob/../alice/x": true, "spaces/~/alice/sub/x": true,
			"notes/~x": false, "~alice": false, "~alice/x": false, "spaces/dev/~x": false, "spaces/~/alice/~x": false,
			"spaces/~/~alice/x": false, "spaces/a~b/x": false, "spaces/~/alice/x~": false, "x/spaces/~/alice/y": false,
			"spaces/~/alice/../dev/~x": false, "spaces/~": true, "spaces/~/x": true,
			"spaces/~alice/x": false, "spaces/~alice": false, "Spaces/~Alice/x": false, "spaces/~~/alice/x": false, "spaces/~/alice/~": false,
		} {
			if got := wk.SafePath(slug) != ""; got != opens {
				t.Errorf("users %v: SafePath(%q) opens: %v", users, slug, got)
			}
			if place.UserMarkPlaced(pathpkg.Clean(slug)) != opens {
				t.Errorf("users %v: UserMarkPlaced(%q): %v", users, slug, !opens)
			}
		}
		for _, rel := range []string{"notes/~x.md", "~top.md", "spaces/dev/~x/y.md", "spaces/~/alice/~x.md", "notes~/x.md"} {
			if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, filepath.Dir(rel)), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(wk.Cfg.Data, rel), []byte("# X\n"), 0o666); err != nil {
				t.Fatal(err)
			}
		}
		var slugs []string
		for _, p := range wk.IterPages() {
			slugs = append(slugs, p.Slug)
		}
		if slices.Sort(slugs); !slices.Equal(slugs, []string{"notes/a", "spaces/~/alice/diary"}) {
			t.Errorf("users %v: IterPages %q", users, slugs)
		}
	}
	// The names of the two kinds can't be taken for each other, and no
	// user's name leads out of spaces/~/<name>/ or is another's spelled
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
	if mdtext.ToSlug(place.UserFolder("alice")+"/My Notes") != place.UserFolder("alice")+"/my-notes" {
		t.Error("mdtext.ToSlug and UserFolder spell a user's folder apart")
	}
}

// The users' folder hides no name that would be refused without it: in
// spaces/~/ a name that starts with "_" or "." (Zonewiki's own folders, as
// spaces/_x/ is no page's folder) is no page's name, with users or
// without: SafePath opens none (spaces/~_visitor/x was a visitor's way to
// a private folder when a user's folder was spaces/~<user>/, as
// private/_visitor/x was refused), IterPages lists none, and mdtext.ToSlug
// makes no such name it doesn't make without the "~" (_x it keeps, for a
// note's timestamp, as everywhere).
func TestATildeHidesNoRefusedName(t *testing.T) {
	t.Parallel()
	for _, users := range []bool{false, true} {
		wk := wikitest.New(t, map[string]string{"spaces/~/alice/diary": "# Diary\n"})
		if users {
			wikitest.WithUsers(t, wk, "alice")
		}
		for _, slug := range []string{"spaces/~/_visitor/x", "spaces/~/_visitor", "spaces/~/.git/x", "spaces/~/.zone",
			"spaces/~_visitor/x", "spaces/~.git/x", "Spaces/~/_x/y", "spaces/~/alice/../~_x/y", "spaces/~/alice/../_x/y"} {
			if wk.SafePath(slug) != "" || place.UserMarkPlaced(pathpkg.Clean(slug)) {
				t.Errorf("users %v: %q opens", users, slug)
			}
		}
		for _, rel := range []string{"spaces/~/_x/y.md", "spaces/~/.x/y.md", "spaces/~_x/y.md", "spaces/~/_top.md", "spaces/~/.top.md",
			"spaces/~alice/y.md"} {
			wikitest.WritePage(t, wk, rel)
		}
		var slugs []string
		for _, p := range wk.IterPages() {
			slugs = append(slugs, p.Slug)
		}
		if !slices.Equal(slugs, []string{"spaces/~/alice/diary"}) {
			t.Errorf("users %v: IterPages %q", users, slugs)
		}
		// A hidden folder is no one's to see, in the users' folder too, as .git/ is.
		for rel, sees := range map[string]bool{"spaces/~/.git/config": false, "Spaces/~/.zone/config": false, "notes/.git/config": false,
			"spaces/~/alice/_assets/a.png": true, "spaces/~/alice/.x/y": false} {
			if wk.CanSeePath(wiki.AsUser("alice"), rel) != sees {
				t.Errorf("users %v: CanSeePath(%q): %v", users, rel, !sees)
			}
		}
	}
	// Nor does the task store read such a folder as a user's.
	for folder, ok := range map[string]bool{"spaces/~/alice": true, "spaces/~/_visitor": false, "spaces/~/.x": false, "spaces/~": false} {
		if _, got := place.FolderOwner(folder); got != ok {
			t.Errorf("FolderOwner(%q): %v", folder, got)
		}
	}
	for _, name := range []string{"spaces/~/.x/y", "spaces/~/y", "spaces/~ /y", "spaces/~/-x/y"} {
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
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"notes/a": "# A\n", "spaces/~/alice/diary": "# Diary\n", "odd./x": "# Odd\n", "dots.": "# Dots\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	root := wk.Cfg.Data
	for link, target := range map[string]string{
		"leak.md": filepath.Join(root, "spaces/~/alice/diary.md"), "peek": filepath.Join(root, "spaces/~/alice"),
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
		"notes//a": "notes/a.md", "spaces/~/alice/./diary": "spaces/~/alice/diary.md", "spaces/~/alice/../..": "spaces.md"} {
		if p := wk.SafePath(slug); p != filepath.Join(root, filepath.FromSlash(file)) {
			t.Errorf("SafePath(%q) = %q, want %s", slug, p, file)
		}
	}
	// What a slug ending in .. opens (spaces.md, beside the folders) is what it is judged as.
	if p := wk.PlaceOf("spaces/~/alice/../.."); p != wk.PlaceOf("spaces") || p.Shared() || p.Folder() != "" {
		t.Error("spaces/~/alice/../.. is judged other than the page it opens")
	}
	var slugs []string
	for _, p := range wk.IterPages() {
		slugs = append(slugs, p.Slug)
	}
	if slices.Sort(slugs); !slices.Equal(slugs, []string{"notes/a", "spaces/~/alice/diary"}) {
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
	for rel, want := range map[string]wiki.Place{"SPACES/~/alice/x": {Kind: place.OfUser, Name: "alice"}, "Spaces/~/Alice/x": {Kind: place.OfUser, Name: "alice"},
		"Spaces/Dev/x": {Kind: place.OfSpace, Name: "dev"}, "spaceſ/dev/x": {Kind: place.OfSpace, Name: "dev"}, "spacesſ/~alice/x": place.Everyone(),
		"PRIVATE/alice/x": {}, "privateſ/alice/x": place.Everyone(), "groupſ/dev/x": {}, "Groups/Dev/x": {}} {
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
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"notes/a": "# A\n", "nul": "# Nul\n", "aux/x": "# X\n", "notes/10:30": "# Time\n", "COM1.old": "# Port\n"})
	wikitest.WithUsers(t, wk, "alice")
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
		if got := pagefiles.UploadNamed(name); got != want {
			t.Errorf("UploadNamed(%q) = %v", name, got)
		}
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
	if _, err := wk.RenameGroupOp(alice, "ops", "apollo"); err != nil {
		t.Fatal(err)
	}
	limits()
	if err := wk.RemoveGroupOp(alice, "dev"); err != nil {
		t.Fatal(err)
	}
	limits()
	if _, err := wk.MakeGroupOp(alice, "dev", ""); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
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
// by such a place, no asker sees it, with users and without, and it is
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
		noTask, _ := wk.TaskUploadPlace(wiki.AsUser("alice"), "no task's id")
		noUpload, _, _ := wk.UploadOf("notes/x.md")
		return map[string]wiki.Place{
			"place{}":                    {},
			"a variable":                 unset,
			"a key a map doesn't have":   map[string]wiki.Place{"_assets/a.png": place.Everyone()}["_assets/b.png"],
			"a field":                    wiki.ImportInto{}.Up,
			"a DocPlace":                 wiki.DocPlace{}.Place,
			"a DocPlace of tasks":        wiki.DocPlace{Tasks: true}.Place,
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
		if who, name := wk.PlaceWho(p).String(), wiki.PlaceName(p); who != "nobody" || name != "" || len(wk.PlaceSeers(p)) != 0 {
			t.Errorf("%s: for %s, in:%s, seen by %v", how, who, name, wk.PlaceSeers(p))
		}
		if path, ok := wk.UploadPath(p, "a.png"); ok {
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
		if !p.Shared() || p != place.Everyone() || p == (wiki.Place{}) || p.Folder() != "" || wiki.PlaceName(p) != textsearch.PlaceMain ||
			!wk.Within(p, place.Everyone()) || !wk.Within(wk.PlaceOf("spaces/~/alice/x"), p) {
			t.Errorf("%s: %+v isn't everyone's", how, p)
		}
		if path, ok := wk.UploadPath(p, "a.png"); !ok || path != filepath.Join(root, "_assets/a.png") {
			t.Errorf("%s: its upload is %q, %v", how, path, ok)
		}
	}
	sharedUploads := func(how string, user wiki.Asker) {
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
	for _, slug := range []string{"index", "notes/x", "notes/deep/down/x", "private", "groups", "spaces", "spaces/~/alice/diary", "spaces/~/x", "spaces/dev/x", "spaces/x",
		"private/alice/diary", "groups/dev/x"} {
		everyones("without users, "+slug, wk.PlaceOf(slug))
		everyones("without users, the doc "+slug, wk.PlaceOfDoc(&wiki.SearchDoc{Slug: slug}).Place)
		if !wk.CanSee(wiki.Asker{}, slug) || !wk.CanWrite(wiki.Asker{}, slug) || !wk.CanSeePath(wiki.Asker{}, slug+".md") || !wk.PlaceOfDoc(&wiki.SearchDoc{Slug: slug}).Shared() {
			t.Errorf("without users, %s isn't everyone's", slug)
		}
	}
	for _, owner := range []wiki.Owner{"", "alice", "@dev"} {
		everyones("without users, the tasks of "+strconv.Quote(owner.String()), wk.OwnerPlace(owner))
		if !wk.CanSeeTask(wiki.Asker{}, &wiki.Task{ID: "t1", Owner: owner}) || !wk.CanSeeList(wiki.Asker{}, wiki.ListInfo{Name: "l", Owner: owner}) {
			t.Errorf("without users, the tasks of %q aren't everyone's", owner)
		}
	}
	if p, ok := wk.TaskUploadPlace(wiki.Asker{}, "t1"); !ok {
		t.Error("without users, no upload for a task")
	} else {
		everyones("without users, a task's uploads", p)
	}
	sharedUploads("without users", wiki.Asker{})

	// With users.
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob", "dana", "vera")
	wk.Settings().Users["dana"].Role, wk.Settings().Users["vera"].Role = people.RoleAdmin, people.RoleViewer
	for how, p := range unnamed() {
		noOnes(how, p)
	}
	if p, ok := wk.UploadPlace(wiki.AsUser("bob"), "spaces/~/alice/x"); ok {
		t.Error("bob uploads for alice's page")
	} else {
		noOnes("an upload that is refused", p)
	}
	// A path that names no place is no one's, as it was.
	for _, slug := range []string{"spaces/~/x", "spaces/~/carol/x", "spaces/~/alice", "spaces/~/spaces/dev/x", "spaces/~/x/y", "spaces/dev",
		"spaces/Not_A_Group/x", "spaces/~/alice/../../bob/../x", "spaces", "spaces/x.md", "private", "groups", "private/x", "private/alice/diary",
		"private/groups/dev/x", "groups/x", "groups/dev/x", "groups/Not_A_Group/x"} {
		noOnes(slug, wk.PlaceOf(slug))
		noOnes("the doc "+slug, wk.PlaceOfDoc(&wiki.SearchDoc{Slug: slug}).Place)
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
	// And what is everyone's still is.
	for _, slug := range []string{"index", "notes/x", "notes/deep/down/x", "notes/spaces/~/alice/x", "notes/private/alice/x", "privately/x", "spacesx/~alice/x"} {
		everyones(slug, wk.PlaceOf(slug))
		everyones("the doc "+slug, wk.PlaceOfDoc(&wiki.SearchDoc{Slug: slug}).Place)
		for _, user := range askers() {
			if !wk.CanSee(user, slug) || !wk.CanSeePath(user, slug+".md") {
				t.Errorf("%s: not seen by %+v", slug, user)
			}
		}
		if !wk.CanWrite(wiki.AsUser("alice"), slug) || !wk.PlaceOfDoc(&wiki.SearchDoc{Slug: slug}).Shared() {
			t.Errorf("%s: not alice's to write, or not among the shared docs", slug)
		}
	}
	everyones("a shared list's tasks", wk.OwnerPlace(""))
	everyones("the readers of a shared list's tasks", wk.TaskReaders(""))
	for _, name := range []string{"alice", "bob", "dana", "vera"} {
		if user := wiki.AsUser(name); !wk.CanSeeTask(user, &wiki.Task{ID: "t1"}) || !wk.CanSeeList(user, wiki.ListInfo{Name: "l"}) {
			t.Errorf("a shared list's tasks: not seen by %s", name)
		}
		sharedUploads(name, wiki.AsUser(name))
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
	wk := wikitest.New(t, map[string]string{"plans": "# Plans\n", "spaces/~/alice/diary": "# Diary\n", "spaces/~/bob/own": "# Own\n",
		"spaces/dev/roadmap": "# Roadmap\n", "spaces/ops/runbook": "# Runbook\n"})
	places := []struct {
		what string
		p    func() wiki.Place
	}{
		{"everyone's", place.Everyone},
		{"alice's own", func() wiki.Place { return wk.PlaceOf("spaces/~/alice/diary") }},
		{"bob's own", func() wiki.Place { return wk.PlaceOf("spaces/~/bob/own") }},
		{"the group dev's", func() wiki.Place { return wk.PlaceOf("spaces/dev/roadmap") }},
		{"the group ops's", func() wiki.Place { return wk.PlaceOf("spaces/ops/runbook") }},
		{"a shared list's", func() wiki.Place { return wk.OwnerPlace("") }},
		{"alice's tasks'", func() wiki.Place { return wk.OwnerPlace("alice") }},
		{"the group dev's tasks'", func() wiki.Place { return wk.OwnerPlace("@dev") }},
		{"a task's files'", func() wiki.Place { return place.PlaceOfTask("t1") }},
		{"no one's", func() wiki.Place { return wk.PlaceOf("spaces/~/nobody/x") }},
		{"no one's, unnamed", func() wiki.Place { return wiki.Place{} }},
	}
	type who struct {
		what   string
		user   wiki.Asker
		writes bool   // Writes, in every place they see
		tasks  string // MayWriteTasksAt's refusal, in every place; "": none where they see
	}
	check := func(when string, askers []who) {
		t.Helper()
		for _, a := range askers {
			for _, pl := range places {
				p := pl.p()
				sees := wk.Sees(p, a.user)
				if got := wk.Writes(p, a.user); got != (a.writes && sees) {
					t.Errorf("%s, %s at %s place: writes %v, want %v", when, a.what, pl.what, got, a.writes && sees)
				}
				err := wk.MayWriteTasksAt(a.user, p)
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
				if alone := wk.MayWriteTasks(a.user); (alone == nil) != (err == nil) || alone != nil && alone.Error() != err.Error() {
					t.Errorf("%s, %s at %s place: tasks: %v, of the user alone %v", when, a.what, pl.what, err, alone)
				}
				if wk.Writes(p, a.user) && wk.ChangesNothing(a.user) {
					t.Errorf("%s, %s at %s place: writes, and changes nothing", when, a.what, pl.what)
				}
			}
		}
	}

	// Without users: everyone writes everywhere.
	check("without users", []who{{"the wiki's one user", wiki.Asker{}, true, ""}})
	for _, slug := range []string{"plans", "spaces/~/alice/diary", "spaces/dev/roadmap"} {
		if !wk.CanWrite(wiki.Asker{}, slug) {
			t.Errorf("without users, %s isn't written", slug)
		}
	}
	if !wk.CanWriteList(wiki.Asker{}, wiki.ListInfo{Name: "l", Owner: "alice"}) {
		t.Error("without users, a list isn't written")
	}

	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:ops", "dana", "vera:dev")
	wk.Settings().Users["dana"].Role, wk.Settings().Users["vera"].Role = people.RoleAdmin, people.RoleViewer
	alice := wiki.AsUser("alice")
	users := []who{
		{"an editor", alice, true, ""},
		{"an admin", wiki.AsUser("dana"), true, ""},
		{"a viewer", wiki.AsUser("vera"), false, wiki.MsgReadOnly.With().String()},
		{"a connection that only reads", wiki.Asker{Name: "alice", ReadOnly: true}, false, wiki.MsgReadOnlyConnection.With().String()},
		{"a viewer's connection that only reads", wiki.Asker{Name: "vera", ReadOnly: true}, false, wiki.MsgReadOnly.With().String()},
		{"a connection without the private place", wiki.Asker{Name: "alice", NoPrivate: true}, true, ""},
		{"a connection without a group", wiki.Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"main"}}, true, ""},
	}
	check("with users", users)
	// A visitor, who is there only in a public wiki: of pages by how it is
	// public, of tasks never.
	wk.Cfg.Public = store.PublicView
	check("public to read", append(users, who{"a visitor", wiki.AsUser(store.Visitor), false, wiki.MsgVisitor.With().String()}))
	wk.Cfg.Public = store.PublicEdit
	check("public to edit", append(users, who{"a visitor", wiki.AsUser(store.Visitor), true, wiki.MsgVisitor.With().String()}))
	wk.Cfg.Public = ""

	// Asked beside who sees the place: CanWrite and CanWriteList are both.
	for _, c := range []struct {
		user  wiki.Asker
		slug  string     // a page
		owner wiki.Owner // the owner of a list in the same place
		sees  bool
	}{
		{alice, "plans", "", true},
		{alice, "spaces/~/alice/diary", "alice", true},
		{alice, "spaces/~/bob/own", "bob", false},
		{alice, "spaces/dev/roadmap", "@dev", true},
		{alice, "spaces/ops/runbook", "@ops", false},
		{wiki.AsUser("dana"), "spaces/dev/roadmap", "@dev", false},
		{wiki.AsUser("vera"), "plans", "", true},
		{wiki.AsUser("vera"), "spaces/dev/roadmap", "@dev", true},
		{wiki.Asker{Name: "alice", ReadOnly: true}, "spaces/~/alice/diary", "alice", true},
		{wiki.Asker{Name: "alice", NoPrivate: true}, "spaces/~/alice/diary", "alice", false},
		{wiki.Asker{Name: "alice", NoPrivate: true}, "plans", "", true},
		{wiki.Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"main"}}, "spaces/dev/roadmap", "@dev", false},
	} {
		p, l := wk.PlaceOf(c.slug), wiki.ListInfo{Name: "l", Owner: c.owner}
		if wk.CanSee(c.user, c.slug) != c.sees || wk.CanSeeList(c.user, l) != c.sees {
			t.Errorf("%+v sees %s and the list of %q: want %v", c.user, c.slug, c.owner, c.sees)
		}
		if got, want := wk.CanWrite(c.user, c.slug), c.sees && wk.Writes(p, c.user); got != want {
			t.Errorf("%+v writes %s: %v, want %v (sees it, and writes there)", c.user, c.slug, got, want)
		}
		if got, want := wk.CanWriteList(c.user, l), c.sees && wk.MayWriteTasksAt(c.user, wk.OwnerPlace(c.owner)) == nil; got != want {
			t.Errorf("%+v writes the list of %q: %v, want %v (sees it, and writes tasks there)", c.user, c.owner, got, want)
		}
		if c.sees && !wk.Writes(p, c.user) && !wk.ReadOnly(c.user, c.slug) {
			t.Errorf("%+v, who sees %s and writes nothing there: not read-only", c.user, c.slug)
		}
	}
	// A visitor edits what is everyone's, and no task.
	wk.Cfg.Public = store.PublicEdit
	if v := wiki.AsUser(store.Visitor); !wk.CanWrite(v, "plans") || wk.CanWrite(v, "spaces/dev/roadmap") || wk.CanWriteList(v, wiki.ListInfo{Name: "l"}) {
		t.Error("a visitor of a wiki public to edit: the shared page, and nothing else")
	}
	wk.Cfg.Public = store.PublicView
	if v := wiki.AsUser(store.Visitor); wk.CanWrite(v, "plans") || !wk.ReadOnly(v, "plans") || wk.ReadOnlyWhy(v, "plans").String() != wiki.MsgVisitor.With().String() || wk.CanWriteList(v, wiki.ListInfo{Name: "l"}) {
		t.Error("a visitor of a wiki public to read")
	}
}

// A guide pulls in only pages of its own place, and only a guide someone
// sees does: one no one sees (private/<user>/, groups/<group>/, a user's
// folder of no user, a page in spaces/ itself) steers no assistant, and a
// space's guide (a made space's, a personal one's) pulls in nothing of the
// main space, so what they name there stays every editor's to write. A
// guide of the main space's folder makes what it pulls in there its
// owners'.
func TestOnlyAGuideOthersFollowMakesPagesAnAdmins(t *testing.T) {
	t.Parallel()
	const pull = "# Guide\n\n@../../notes/%s.md\n"
	wk := wikitest.New(t, map[string]string{
		"notes/a": "# A\n", "notes/b": "# B\n", "notes/c": "# C\n", "notes/d": "# D\n", "notes/e": "# E\n",
		"notes/f": "# F\n", "notes/g": "# G\n", "notes/h": "# H\n",
		"private/alice/AGENTS": fmt.Sprintf(pull, "a"), "groups/dev/CLAUDE": fmt.Sprintf(pull, "b"),
		"spaces/~/ghost/AGENTS": fmt.Sprintf(pull, "c"), "spaces/~/alice/AGENTS": fmt.Sprintf(pull, "d"),
		"spaces/Not_A_Group/AGENTS": fmt.Sprintf(pull, "e"), "Private/alice/AGENTS": fmt.Sprintf(pull, "h"),
		"spaces/dev/AGENTS": fmt.Sprintf(pull, "f"), "team/x/AGENTS": fmt.Sprintf(pull, "g"),
	})
	_ = os.WriteFile(filepath.Join(wk.Cfg.Data, "spaces", "AGENTS.md"), []byte("# G\n\n@../notes/h.md\n"), 0o666)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	bob := wiki.AsUser("bob")
	for slug, want := range map[string]bool{"notes/a": true, "notes/b": true, "notes/c": true, "notes/d": true, "notes/e": true,
		"notes/h": true, "notes/f": true, "notes/g": false} {
		if got := wk.CanWrite(bob, slug); got != want {
			t.Errorf("bob writes %s: %v, want %v", slug, got, want)
		}
	}
}

// A path's first names are read as PlaceOf reads them, in any case as
// EqualFold folds it, where ſ is s and the Kelvin sign K is k: a commit
// message that spells a hidden path so is hidden all the same (place.NamesKeptDir
// once lower-cased it with strings.ToLower, which keeps ſ, and showed such
// a message whole), its words say which kind of place it was, and a task's
// files spelled so are the task's (CanSeePath).
func TestAPathsFolderIsReadInAnyCaseAsPlaceOfFolds(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	const kelvin = "K"
	id := "0a1b2c3d-0000-4000-8000-00000000abcd"
	for _, c := range []struct {
		msg    string
		hidden []string
		want   string
	}{
		{"Move ſpaces/~alice/secret plan to notes/x", []string{"ſpaces/~alice/secret plan.md"}, "Move a private page to notes/x"},
		{"Move ſpaces/~alice/secret plan to notes/x", nil, "Move a private page to notes/x"},
		{"Move ſPACES/~alice/plan to notes/x", nil, "Move a private page to notes/x"},
		{"Rename ſpaces/dev/plan to plan", nil, "Rename a group's page to plan"},
		{"Rename groupſ/dev/plan to plan", nil, "Rename a group's page to plan"},
		{"Rename GROUPſ/dev/plan to plan", []string{"GROUPſ/dev/plan.md"}, "Rename a group's page to plan"},
		{"Rename PRIVATE/alice/plan to plan", nil, "Rename a private page to plan"},
		{"Upload spaces/~/alice/_taſks/files/" + id + "/_assets/scan.png", nil, "Upload a task's file"},
		{"Upload spaces/~/alice/_tas" + kelvin + "s/files/" + id + "/_assets/scan.png", nil, "Upload a task's file"},
		{"Upload spaces/~/alice/_tasks/fileſ/" + id + "/_assets/scan.png", nil, "Upload a task's file"},
	} {
		if got := wk.HideNames(wiki.AsUser("bob"), c.msg, c.hidden); got != c.want {
			t.Errorf("%q: %q, want %q", c.msg, got, c.want)
		}
	}
	for _, rel := range []string{"ſpaces/~alice/x.md", "_taſks/files/" + id + "/_assets/scan.png", "_tas" + kelvin + "s/files/" + id + "/_assets/scan.png",
		"_TASKS/FILES/" + id + "/_assets/scan.png", "groupſ/dev/x.md"} {
		if wk.CanSeePath(wiki.AsUser("bob"), rel) {
			t.Errorf("bob sees %s", rel)
		}
	}
	if wk.CanSeePath(wiki.AsUser(store.Visitor), "_TASKS/tasks.json") {
		t.Error("a visitor sees a task file spelled in capitals")
	}
}
