package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// namingWiki: a wiki with git and its first commit, at format (0: no
// .zone-format), with the user alice where users, without the main
// space's file, and a shared task in no list (as a wiki without users
// keeps its Inbox's).
func namingWiki(t *testing.T, format int, users bool) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	text := ""
	if users {
		text = "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
	}
	wk, _ := configWiki(t, text)
	if err := os.RemoveAll(wk.Store.StatePath(people.SpaceFilesDir)); err != nil || os.Remove(wk.Store.StatePath(people.SpacesLogName)) != nil {
		t.Fatal("the spaces' files are still there")
	}
	wk.Access.TakeSpacesNow()
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if format != 0 {
		if _, err := wk.Store.WriteWikiFormat(format); err != nil {
			t.Fatal(err)
		}
		gitIn(t, wk, "add", "-A")
		gitIn(t, wk, "commit", "-q", "-m", "A wiki")
	}
	writeTasks(t, wk, taskmodel.SharedOwner(), &access.Task{ID: "x1", Title: "Stray", Owner: taskmodel.SharedOwner()})
	return wk
}

// namingStart: what a start does up to the naming (startKind, NameAtStart),
// as StartFromSettings and MakeReady do it, the kind it found and its
// error.
func namingStart(wk *Wiki) (store.StartKind, error) {
	format, kind, err := wk.startKind()
	if err != nil {
		return kind, err
	}
	return kind, wk.Spaces.NameAtStart(format, kind)
}

// namingNamed: wk is named as a naming leaves it: format committed by
// Zonewiki (the naming's 2, or 3 where the start's step to format 3
// followed it), the main space's first list in effect, the Inbox's task
// in general.
func namingNamed(t *testing.T, wk *Wiki, format int) {
	t.Helper()
	if got, want := fileText(t, wk.Store.FormatPath()), strconv.Itoa(format)+"\n"; got != want {
		t.Errorf(".zone-format: %q, want %q", got, want)
	}
	if got := gitIn(t, wk, "status", "--porcelain", "--", store.FormatFileName); got != "" {
		t.Errorf(".zone-format uncommitted: %q", got)
	}
	if got := gitIn(t, wk, "log", "-1", "--format=%an %s", "--", store.FormatFileName); !strings.HasSuffix(got, "Note the format of the wiki's files") {
		t.Errorf("its commit: %q", got)
	}
	if text := fileText(t, wk.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); !strings.Contains(text, "members") {
		t.Errorf("the main space's file: %q", text)
	}
	if !wk.Spaces.ManagesSpace(access.AsUser("alice"), place.MainSpaceFile) {
		t.Error("the main space's file isn't in effect: alice, an admin, doesn't manage it")
	}
	for _, f := range taskFilesOf(t, wk, []access.Owner{taskmodel.SharedOwner()}) {
		tasks, err := wk.Access.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range tasks {
			if task.List == "" {
				t.Errorf("task %s in no list", task.ID)
			}
		}
	}
}

// A start that finds users in a wiki of format 0 or 1 without a sign of
// users before names it: the main space's file, the Inbox's tasks in
// general, format 2 in a commit of its own; the start after finds it
// named and commits nothing.
func TestNamingAtStart(t *testing.T) {
	t.Parallel()
	for _, format := range []int{0, 1} {
		wk := namingWiki(t, format, true)
		if kind, err := namingStart(wk); kind != store.NameNow || err != nil {
			t.Fatalf("format %d: %v %v", format, kind, err)
		}
		namingNamed(t, wk, store.SpacesFormat)
		head := gitIn(t, wk, "rev-parse", "HEAD")
		if kind, err := namingStart(wk); kind != store.Named || err != nil || gitIn(t, wk, "rev-parse", "HEAD") != head {
			t.Errorf("format %d, the start after: %v %v", format, kind, err)
		}
	}
}

// A new wiki without users is noted as format 1 at its start, in a
// commit; one in format 1 is left as it is, unnamed, its Inbox kept.
func TestNamingAtStartWithoutUsers(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, 0, false)
	if kind, err := namingStart(wk); kind != store.NotNamed || err != nil {
		t.Fatalf("%v %v", kind, err)
	}
	if got := fileText(t, wk.Store.FormatPath()); got != "1\n" || gitIn(t, wk, "status", "--porcelain", "--", store.FormatFileName) != "" {
		t.Errorf(".zone-format %q, uncommitted %q", got, gitIn(t, wk, "status", "--porcelain"))
	}
	head := gitIn(t, wk, "rev-parse", "HEAD")
	if kind, err := namingStart(wk); kind != store.NotNamed || err != nil || gitIn(t, wk, "rev-parse", "HEAD") != head {
		t.Errorf("the start after: %v %v", kind, err)
	}
	if namingThere(wk.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile)) {
		t.Error("a main space's file written without users")
	}
}

// A start of a wiki not named yet sets up its tasks as any start does
// (SetUpTasks: its stray shared task goes to #general, in a commit by
// Zonewiki, before the main space's file is there); the first users then
// name it cleanly at the next start, and nothing is left in no list.
func TestNamingAfterANotNamedStartFiledAStray(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, 1, false)
	if kind, err := namingStart(wk); kind != store.NotNamed || err != nil {
		t.Fatalf("%v %v", kind, err)
	}
	wk.Tasks.SetUpTasks()
	var stray *access.Task
	for _, f := range taskFilesOf(t, wk, []access.Owner{taskmodel.SharedOwner()}) {
		tasks, err := wk.Access.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range tasks {
			if task.ID == "x1" {
				stray = task
			}
		}
	}
	if stray == nil || stray.List != tasksyntax.GeneralListName {
		t.Fatalf("the stray after a not-named start: %+v", stray)
	}
	if got := gitIn(t, wk, "status", "--porcelain"); got != "" {
		t.Errorf("left uncommitted: %q", got)
	}
	path := wk.Store.ConfigPath()
	if err := settingsfile.Write(path, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n"); err != nil {
		t.Fatal(err)
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.Store.StartSettings(s)
	if kind, err := namingStart(wk); kind != store.NameNow || err != nil {
		t.Fatalf("with users: %v %v", kind, err)
	}
	namingNamed(t, wk, store.SpacesFormat)
	if got := openByID(wk, "alice")["x1"]; got == nil || got.List != tasksyntax.GeneralListName || got.Owner != taskmodel.SharedOwner() {
		t.Errorf("the stray once named: %+v", got)
	}
}

// namingThere: path is there.
func namingThere(path string) bool { _, err := os.Lstat(path); return err == nil }

// What a naming cut off at each of its writes leaves, the next start
// finishes: the main space's file cut off empty (written again), the
// Inbox's tasks filed with format 1 still on disk, the format written but
// not committed (named, left for the next commit), a temp file of its
// write (dropped). The main space's file written before users came is
// kept by a start without them.
func TestNamingCutOffIsFinishedByTheNextStart(t *testing.T) {
	t.Parallel()
	main := func(wk *Wiki) string { return wk.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile) }
	wk := namingWiki(t, 1, false)
	if err := wk.Access.WriteMainSpaceAtStart("", false); err != nil {
		t.Fatal(err)
	}
	if kind, err := namingStart(wk); kind != store.NotNamed || err != nil || !strings.Contains(fileText(t, main(wk)), "members") {
		t.Errorf("the main space's file before users: %v %v %q", kind, err, fileText(t, main(wk)))
	}

	wk = namingWiki(t, 1, true)
	if err := os.MkdirAll(filepath.Dir(main(wk)), 0o700); err != nil || os.WriteFile(main(wk), nil, 0o600) != nil {
		t.Fatal("can't write the main space's file")
	}
	if kind, err := namingStart(wk); kind != store.NameNow || err != nil {
		t.Fatalf("the main space's file cut off: %v %v", kind, err)
	}
	namingNamed(t, wk, store.SpacesFormat)

	wk = namingWiki(t, 1, true)
	if err := wk.Tasks.FileInGeneral(); err != nil {
		t.Fatal(err)
	}
	if kind, err := namingStart(wk); kind != store.NameNow || err != nil {
		t.Fatalf("the Inbox filed: %v %v", kind, err)
	}
	namingNamed(t, wk, store.SpacesFormat)

	wk = namingWiki(t, 1, true)
	if _, err := wk.Store.WriteWikiFormat(2); err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(wk.Store.Cfg.Data, "."+store.FormatFileName+".tmp-7")
	if err := os.WriteFile(temp, []byte("2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if kind, err := namingStart(wk); kind != store.Named || err != nil {
		t.Errorf("format 2 written, not committed: %v %v", kind, err)
	}
	if namingThere(temp) {
		t.Error("the format's temp file is left")
	}
}

// A naming whose writes fail stops the start, the format still before 2:
// the main space's file (.zone/spaces not a folder), the format file (a
// folder in its place). And a naming, at any door, refuses a wiki whose
// private/ or groups/ hold a folder, writing nothing.
func TestNamingStopsWhereItCantWrite(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, 1, true)
	if err := os.WriteFile(wk.Store.StatePath(people.SpaceFilesDir), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := namingStart(wk); err == nil || fileText(t, wk.Store.FormatPath()) != "1\n" {
		t.Errorf("the main space's file can't be written: %v, format %q", err, fileText(t, wk.Store.FormatPath()))
	}

	wk = namingWiki(t, 0, true)
	if err := os.Mkdir(wk.Store.FormatPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := wk.Spaces.NameAtStart(0, store.NameNow); err == nil {
		t.Error("the format file can't be written")
	}

	wk = namingWiki(t, 0, false)
	if err := os.Mkdir(wk.Store.FormatPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := wk.Spaces.NameAtStart(0, store.NotNamed); err == nil {
		t.Error("format 1 can't be noted")
	}

	wk = namingWiki(t, 1, true)
	if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, "groups", "dev"), 0o700); err != nil || os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "groups", "dev", "p.md"), nil, 0o600) != nil {
		t.Fatal("groups/dev/p.md")
	}
	if err := wk.Spaces.NameAtStart(0, store.NameNow); err == nil || !strings.Contains(err.Error(), "Zonewiki 0.8") || !strings.Contains(err.Error(), "rename") {
		t.Errorf("groups/dev/: %v", err)
	}
	if fileText(t, wk.Store.FormatPath()) != "1\n" || namingThere(wk.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile)) {
		t.Error("written before the old folders were seen")
	}
}

// A move into spaces/ that Zonewiki 0.8 began and a kill cut off (its
// journal there, the format already 2, folders still in private/ and
// groups/) isn't started on as named: the start is refused, sent to 0.8,
// which finishes the move. So is a journal that can't be looked at.
func TestNamingRefusesACutOffMove(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, 2, true)
	if err := os.WriteFile(wk.spacesJournal(), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := namingStart(wk); err == nil || !strings.Contains(err.Error(), "Zonewiki 0.8") || strings.Contains(err.Error(), "0.7") {
		t.Errorf("a journal: %v", err)
	}
	_ = os.Remove(wk.spacesJournal())
	// .zone/ a file for the moment: the journal's path can't be looked at
	// (not "isn't there"), and the settings are taken already.
	state := wk.Store.StatePath()
	if err := os.Rename(state, state+"-aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := namingStart(wk)
	if err == nil || !strings.Contains(err.Error(), "can't be looked at") {
		t.Errorf("a journal that can't be looked at: %v", err)
	}
	if err := os.Remove(state); err != nil || os.Rename(state+"-aside", state) != nil {
		t.Fatal("the state folder isn't back")
	}
}

// A start that names the wiki ends every user's connection and admin link
// it finds: the wiki had no user before, so one left from a time it had
// (its users' file lost, the wiki run without users after) doesn't come
// alive again for a user named the same now (users.md). Before the
// naming, so a naming cut off and finished by the next start, as named,
// can't keep them.
func TestNamingAtStartEndsTheConnectionsAndLinksFromBefore(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, 1, true)
	if _, _, err := wk.Access.NewGrant("alice", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", "carol", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	if format, kind := wk.StartFromSettings(wk.Store.Settings()); kind != store.NameNow || format != 1 {
		t.Fatalf("the start: format %d, %v", format, kind)
	}
	if grants, _ := wk.Access.ReadGrants(); len(grants) != 0 {
		t.Errorf("connections left: %+v", grants)
	}
	if links, _ := wk.Spaces.ReadLinks(); len(links) != 0 {
		t.Errorf("links left: %+v", links)
	}
}

// A start that names the wiki says noshare's folders in private/ and
// groups/ in spaces/ too (noshareToSpaces), as a naming at /setup does
// (noshareInFile): else sharing mode showed the users' new folders that
// noshare hid (before format 2: TestNamingAtStartSaysNoshareInSpacesBeforeFormat2).
func TestNamingAtStartSaysNoshareInSpaces(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, 1, true)
	path := wk.Store.ConfigPath()
	text := "noshare = #noshare, private/\n" + fileText(t, path)
	if err := settingsfile.Write(path, text); err != nil {
		t.Fatal(err)
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.Store.StartSettings(s)
	if _, err := namingStart(wk); err != nil {
		t.Fatal(err)
	}
	if got := wk.Store.Settings().NoshareFolder; !slices.Contains(got, "spaces/") || !slices.Contains(got, "private/") {
		t.Errorf("noshare in effect: %v", got)
	}
	if text := fileText(t, path); !strings.Contains(text, "noshare = #noshare, private/, spaces/") {
		t.Errorf("the settings file: %q", text)
	}
}

// noshare says spaces/ before format 2 is written: a naming cut off
// between the two (here format 2 can't be written) has hidden the users'
// folders already, else the next start found the wiki named and never said
// them in noshare.
func TestNamingAtStartSaysNoshareInSpacesBeforeFormat2(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, 1, true)
	path := wk.Store.ConfigPath()
	if err := settingsfile.Write(path, "noshare = private/\n"+fileText(t, path)); err != nil {
		t.Fatal(err)
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.Store.StartSettings(s)
	format, kind, err := wk.startKind()
	if err != nil || kind != store.NameNow {
		t.Fatalf("the start: %v %v", kind, err)
	}
	if err := os.Remove(wk.Store.FormatPath()); err != nil { // a folder in its place: format 2 can't be written
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wk.Store.FormatPath(), "x"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := wk.Spaces.NameAtStart(format, kind); err == nil {
		t.Fatal("format 2 was written")
	}
	if text := fileText(t, path); !strings.Contains(text, "noshare = private/, spaces/") {
		t.Errorf("the settings file: %q", text)
	}
}

// A start that names the wiki stops where its sweep of the connections or
// the admin links from before fails (a file that can't be read), before
// format 2: else every later start was a named one's, which sweeps only
// who went while it was down, and an old bob's connection or link opened
// for a new bob.
func TestNamingAtStartStopsWhereItsSweepFails(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"connections", "links"} {
		t.Run(file, func(t *testing.T) {
			wk := namingWiki(t, 1, true)
			path := map[string]string{"connections": wk.Access.GrantsPath(), "links": wk.Store.StatePath("links")}[file]
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
			wk.Settle()
			if out, err := startKindChildRun(wk.Store.Cfg.Data); err == nil || !strings.Contains(out, "the wiki is named at this start, which first ends every connection") {
				t.Fatalf("the start isn't stopped: %v\n%s", err, out)
			}
			if got := fileText(t, wk.Store.FormatPath()); got != "1\n" {
				t.Errorf(".zone-format: %q", got)
			}
		})
	}
}

// A start refuses a wiki whose format was cut off in its switch, its
// tombstone (.zone-format 4) or its journal lost: the journal past the
// stage beside format 3, or format 4 with the stage there and no journal;
// never a start on a half-switched folder (store.FormatCutOffIn).
func TestStartRefusesAFormatCutOff(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, format, journal string }{
		{"tombstone lost, switch", "3\n", `{"step":"switch"}`},
		{"tombstone lost, done", "3\n", `{"step":"done"}`},
		{"journal lost", "4\n", ""},
	} {
		wk := namingWiki(t, 3, true)
		if err := os.WriteFile(wk.Store.FormatPath(), []byte(c.format), 0o666); err != nil {
			t.Fatal(err)
		}
		if c.journal != "" {
			if err := os.WriteFile(wk.Store.StatePath(store.FormatJournalName), []byte(c.journal), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.MkdirAll(wk.Store.StatePath(store.FormatStageDirName, "new"), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := namingStart(wk); err == nil || !strings.Contains(err.Error(), "cut off in its switch") {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
