package access

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// accessRestNotDir: a file, for a folder that is one: nothing under it
// can be listed or made.
func accessRestNotDir(t *testing.T) string {
	t.Helper()
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return notDir
}

// An undo takes a task's file along with its task only for who sees the
// task, and only from a commit that changed the task files too.
func TestCarriedWithTakesATasksFileOnlyAlongWithItsTask(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	writeTasks(t, ac, taskmodel.SpaceOwner("garden"), &Task{ID: "t-water", Title: "Water"})
	rel := "garden/_tasks/files/t-water/plan.png"
	withTasks := []history.FileChange{{Path: rel}, {Path: "garden/_tasks/tasks.json"}}
	pageOnly := []history.FileChange{{Path: rel}, {Path: "garden/beds.md"}}
	if !ac.CarriedWith(AsUser("alice"), rel, withTasks) {
		t.Error("alice, who sees the task: not carried")
	}
	if ac.CarriedWith(AsUser("gus"), rel, withTasks) {
		t.Error("gus, who doesn't see the task: carried")
	}
	if ac.CarriedWith(AsUser("alice"), rel, pageOnly) {
		t.Error("a commit that changed no task file: carried")
	}
	if ac.CarriedWith(AsUser("alice"), "garden/beds.md", withTasks) {
		t.Error("a page: carried")
	}
}

// A guide at a place that is no one's (a user's folder of no user, a
// folder no space can be named as) is written by no one, an admin
// neither; at her own place its user writes it.
func TestAGuideAtNoOnesPlaceIsRefusedToEveryone(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	dana := AsUser("dana") // an admin
	for _, slug := range []string{"~/ghost/home/CLAUDE", "x_y/AGENTS"} {
		if !ac.GuidePage(slug) || !ac.GuideRefused(dana, slug) || !ac.GuideRefused(AsUser("alice"), slug) {
			t.Errorf("%s: a guide %v, written", slug, ac.GuidePage(slug))
		}
	}
	if ac.GuideRefused(AsUser("alice"), "~/alice/home/CLAUDE") {
		t.Error("alice's own guide refused to her")
	}
}

// Where the connections' folder can't be made or looked at, every read
// and change of them is an error, never "no connections": none lets a
// token in, none is made.
func TestGrantsWhereTheirFolderIsAFile(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	tok, _ := grantsCoverMake(t, ac, "alice", "C", Less{})
	dir := filepath.Dir(ac.GrantsPath())
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if g, err := ac.ReadGrants(); err == nil {
		t.Errorf("read: %v", g)
	}
	if err := ac.ChangeGrants(func(g []Grant) ([]Grant, error) { return g, nil }); err == nil {
		t.Error("changed")
	}
	if g := ac.GrantOf(tok.Access); g != nil {
		t.Errorf("let in: %+v", g)
	}
	if _, _, err := ac.NewGrant("alice", "D", people.HashToken("D-id"), "client.example", Less{}, func(string) bool { return true }); err == nil {
		t.Error("a connection made")
	}
}

// Connections changed to none are written as an empty list, a file read
// back as none.
func TestNoConnectionsAreWrittenAsAnEmptyList(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	grantsCoverMake(t, ac, "alice", "C", Less{})
	if err := ac.ChangeGrants(func([]Grant) ([]Grant, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(fileText(t, ac.GrantsPath())); got != "[]" {
		t.Errorf("file: %q", got)
	}
	if got := grantsCoverClients(t, ac); got != "" {
		t.Errorf("connections: %q", got)
	}
}

// Where the connections can be read but not locked, a client's end of
// its connection and the end of a gone user's are errors, and the
// connection stays (to be ended at the next try), never "ended".
func TestAnEndThatCantBeWrittenIsAnError(t *testing.T) {
	ac, _ := configAccess(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	tok, _ := grantsCoverMake(t, ac, "alice", "C", Less{})
	lock := ac.GrantsPath() + ".lock"
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ac.EndGrantOf(tok.Access, ""); err == nil {
		t.Error("the client's end: no error")
	}
	without, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	var endErr error
	stderrOf(t, func() { endErr = ac.EndGoneUsersGrants(nil, without) })
	if endErr == nil {
		t.Error("a gone user's end: no error")
	}
	if got := grantsCoverClients(t, ac); got != "C" {
		t.Errorf("connections: %q", got)
	}
}

// Of the people in a space before and after its list changes, who wrote
// and will read only is lowered, who read and will write raised; a viewer
// (who writes nowhere), whoever leaves, and whoever keeps a role is
// neither.
func TestRoleChangesLowersAndRaises(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withUsers(t, ac, "alice", "bob", "cat", "dan", "vic")
	ac.Settings().Users["vic"].Role = people.RoleViewer
	entries := func(words ...string) []people.SpaceEntry {
		var out []people.SpaceEntry
		for _, w := range words {
			e, ok := people.ParseSpaceEntry(w)
			if !ok {
				t.Fatalf("no entry: %q", w)
			}
			out = append(out, e)
		}
		return out
	}
	was := ac.ListPeople("garden", entries("alice:writes", "bob:reads", "cat:writes", "dan:reads", "vic:reads"))
	after := ac.ListPeople("garden", entries("alice:reads", "bob:writes", "dan:reads", "vic:writes"))
	lowered, raised := ac.RoleChanges(was, after)
	if !slices.Equal(lowered, []string{"alice"}) || !slices.Equal(raised, []string{"bob"}) {
		t.Errorf("lowered %v, raised %v", lowered, raised)
	}
}

// Before there are settings, KeptNowhere says nothing is kept nowhere
// (a refusal it would give can't be told yet); with them, every rel no
// store holds as spelled (at the top, a folded case, the old spaces/), but
// not a user's folder of no user (that depends on who the users are).
func TestKeptNowhereBeforeAndWithSettings(t *testing.T) {
	ac := testAccess(t, nil)
	for rel, want := range map[string]bool{"Spaces.md": true, "x": true, "Main/x": true, "spaces/~/alice/x": true,
		"main/x": false, "~/ghost/home/x": false} {
		if got := ac.KeptNowhere(rel); got != want {
			t.Errorf("with settings: KeptNowhere(%q) = %v", rel, got)
		}
	}
	s := ac.Store.Current.Load()
	ac.Store.Current.Store(nil)
	t.Cleanup(func() { ac.Store.Current.Store(s) })
	if ac.KeptNowhere("spaces") || ac.KeptNowhere("x") {
		t.Error("before settings: kept nowhere")
	}
}

// Where the folders that may hold task files can't be listed, a task's
// folder counts as there: never "nothing there" from a list that failed.
func TestATaskFolderIsAnywhereWhereTheFoldersCantBeListed(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/x": "# X\n"})
	if ac.TaskFolderAnywhere("t-none") {
		t.Fatal("an id of no task's files is somewhere")
	}
	ac.Cfg.Data = accessRestNotDir(t)
	if !ac.TaskFolderAnywhere("t-none") {
		t.Error("a list that failed: nowhere")
	}
}

// accessRestOtherStore: the wiki's pages answered through another store's
// path (store.OpenerInUse() set): the store already opened stands in for
// it, so strayEntries and madeSpaces read what that store holds, not the
// disk. Not parallel: the opener is the process's.
func accessRestOtherStore(t *testing.T, ac *Access) {
	t.Helper()
	ac.wikiPages() // opened now, kept for the folder
	before := store.OpenerInUse()
	store.UseStore(&store.Opener{Open: func(string, storage.NameRules, bool) (storage.Store, error) {
		return nil, errors.New("opened again")
	}})
	t.Cleanup(func() { store.UseStore(before) })
}

// In another store, what lies stray in spaces/ and the made spaces are
// read from the store (its folders, the files lying directly there): a
// user's folder of no user, a loose file, a space of no one's; where it
// can't be opened, each is the error, never "none".
func TestStrayAndMadeSpacesInAnotherStore(t *testing.T) {
	ac := testAccess(t, map[string]string{"spaces/~/carol/c": "# C\n", "spaces/garden/x": "# X\n", "spaces/~/alice/a": "# A\n"})
	withUsers(t, ac, "alice")
	if err := os.WriteFile(filepath.Join(ac.Cfg.Data, "spaces", "loose.md"), []byte("# Loose\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ac.Cfg.Data, "spaces", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	accessRestOtherStore(t, ac)
	if got, err := ac.StrayPrivate(); err != nil || !slices.Equal(got, []string{"spaces/~/carol"}) {
		t.Errorf("StrayPrivate: %v, %v", got, err)
	}
	if got, err := ac.StraySpaces(); err != nil || !slices.Equal(got, []string{"spaces/garden", "spaces/loose.md"}) {
		t.Errorf("StraySpaces: %v, %v", got, err)
	}
	if got, err := ac.madeSpaces(); err != nil || !slices.Equal(got, []string{"garden"}) {
		t.Errorf("madeSpaces: %v, %v", got, err)
	}
	ac.Cfg.Data = t.TempDir() // opened again on another folder: refused
	if got, err := ac.StrayPrivate(); err == nil {
		t.Errorf("StrayPrivate: none stray, %v", got)
	}
	if got, err := ac.madeSpaces(); err == nil {
		t.Errorf("madeSpaces: none, %v", got)
	}
}
