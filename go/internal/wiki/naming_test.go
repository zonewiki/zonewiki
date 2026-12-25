package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// namingWiki: a new wiki's folder with its settings file alone, naming
// alice, an admin, where users, before its first start (namingStart),
// which makes main/ and names the wiki.
func namingWiki(t *testing.T, users bool) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	text := ""
	if users {
		text = "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
	}
	return namingOpen(t, t.TempDir(), text)
}

// namingOpen: the wiki in dir with the settings text, not started, with
// git on as a start finds it.
func namingOpen(t *testing.T, dir, text string) *Wiki {
	t.Helper()
	wk, err := NewWikiIn(dir, nil, text)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wk.Settle)
	wk.Store.Cfg.Caps.History = true
	return wk
}

// namingNext: wk's folder opened by the next process, wk's having ended.
func namingNext(t *testing.T, wk *Wiki) *Wiki {
	t.Helper()
	wk.Settle()
	return namingOpen(t, wk.Store.Cfg.Data, plaintest.FileText(t, wk.Store.ConfigPath()))
}

// namingStart: wk's start as main makes it after its folder is opened;
// what it found the wiki to be.
func namingStart(wk *Wiki) store.StartKind {
	kind := wk.StartFromSettings(wk.Store.Settings())
	wk.MakeReady(kind)
	return kind
}

// namingMain: the path of the main space's file.
func namingMain(wk *Wiki) string {
	return wk.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile)
}

// namingThere: path is there.
func namingThere(path string) bool { _, err := os.Lstat(path); return err == nil }

// namingNamed: wk is named as a naming leaves it: in format 4, the main
// space's first list in effect.
func namingNamed(t *testing.T, wk *Wiki) {
	t.Helper()
	if got := plaintest.FileText(t, wk.Store.FormatPath()); got != "4\n" {
		t.Errorf("the format file: %q, want 4", got)
	}
	if !namingThere(namingMain(wk)) {
		t.Error("the main space has no file")
	}
	alice := access.AsUser("alice")
	if !wk.Spaces.ManagesSpace(alice, place.MainSpaceFile) || !wk.Access.CanSee(alice, "main/index") {
		t.Error("the main space is no one's: alice, an admin, doesn't manage it or see its home page")
	}
}

// A new wiki without users is made in format 4 and not named, as its
// format file says: no main space's file. Its next start finds it the same, and commits nothing.
func TestNamingAtStartWithoutUsers(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, false)
	head := ""
	for _, start := range []string{"the first start", "the next"} {
		if kind := namingStart(wk); kind != store.NotNamed {
			t.Fatalf("%s: %v", start, kind)
		}
		if got := plaintest.FileText(t, wk.Store.FormatPath()); got != "4 unnamed\n" || namingThere(namingMain(wk)) {
			t.Errorf("%s: the format file %q, the main space's file there: %v", start, got, namingThere(namingMain(wk)))
		}
		now := storetest.HeadSHA(t, wk.Store, "main")
		if head != "" && now != head {
			t.Errorf("%s committed in main", start)
		}
		head = now
		wk = namingNext(t, wk)
	}
}

// namingUncommitted: what git says is uncommitted in the store key.
func namingUncommitted(t *testing.T, wk *Wiki, key string) string {
	t.Helper()
	r := storetest.GitIn(t, wk.Store, key, "status", "--porcelain", "--untracked-files=all")
	if r.Code != 0 {
		t.Fatalf("git status in %s: %s", key, r.Stderr)
	}
	return r.Stdout
}

// The start after a naming finds the wiki named, and commits nothing: not
// in main, nor in alice's own space.
func TestNamingIsFoundDoneByTheNextStart(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, true)
	if kind := namingStart(wk); kind != store.NameNow {
		t.Fatalf("the first start: %v", kind)
	}
	namingNamed(t, wk)
	heads := map[string]string{}
	for _, key := range []string{"main", "~/alice/home"} {
		heads[key] = storetest.HeadSHA(t, wk.Store, key)
	}
	list := plaintest.FileText(t, namingMain(wk))
	for _, start := range []string{"the next start", "the one after"} {
		wk = namingNext(t, wk)
		if kind := namingStart(wk); kind != store.Named {
			t.Errorf("%s: %v, want the wiki named", start, kind)
		}
		namingNamed(t, wk)
		if got := plaintest.FileText(t, namingMain(wk)); got != list {
			t.Errorf("%s: the main space's file %q, was %q", start, got, list)
		}
		for key, head := range heads {
			if now, left := storetest.HeadSHA(t, wk.Store, key), namingUncommitted(t, wk, key); now != head || left != "" {
				t.Errorf("%s: %s at %s, was %s; uncommitted %q", start, key, now, head, left)
			}
		}
	}
}

// A shared task in no list, put in by hand, that a start of a wiki
// without users files in general is there still, and shared, once a start
// with the first user names the wiki; neither leaves anything uncommitted.
func TestNamingKeepsAStrayFiledBeforeInGeneral(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, false)
	namingStart(wk)
	wk = namingNext(t, wk)
	open := filepath.Join(wk.Store.Cfg.Data, "main", "_tasks", "tasks.json")
	if err := os.MkdirAll(filepath.Dir(open), 0o777); err != nil {
		t.Fatal(err)
	}
	text, err := taskmodel.Encode([]*access.Task{{ID: "loose1", Title: "Loose", CreatedAt: "2026-01-01T10:00:00"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(open, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	filed := func(when string) {
		t.Helper()
		if path := wk.Tasks.TaskFiles.OpenPath(taskmodel.SharedOwner()); path != open {
			t.Fatalf("the shared open tasks are in %s, the test's in %s", path, open)
		}
		tasks, _, err := wk.Tasks.TaskFiles.OwnerTasksStrict(taskmodel.SharedOwner())
		if err != nil || len(tasks) != 1 || tasks[0].ID != "loose1" || tasks[0].List != tasksyntax.GeneralListName || tasks[0].Owner != taskmodel.SharedOwner() {
			t.Errorf("%s: %+v, %v; want loose1 in %s, shared", when, tasks, err, tasksyntax.GeneralListName)
		}
		if left := namingUncommitted(t, wk, "main"); left != "" {
			t.Errorf("%s: uncommitted in main: %q", when, left)
		}
	}
	if kind := namingStart(wk); kind != store.NotNamed {
		t.Fatalf("the start without users: %v", kind)
	}
	filed("the start without users")
	wk.Settle()
	wk = namingOpen(t, wk.Store.Cfg.Data, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	if kind := namingStart(wk); kind != store.NameNow {
		t.Fatalf("the start with the first users: %v", kind)
	}
	namingNamed(t, wk)
	filed("the naming")
	if l, ok := wk.Tasks.TaskLists(access.AsUser("bob"))[tasksyntax.GeneralListName]; !ok || l.Private() {
		t.Errorf("general, as bob sees it: %+v, there %v; want it shared", l, ok)
	}
}

// Nothing a start leaves in a wiki that never had a user speaks for one:
// its format file lost and given a 4, the refused start still says the
// way on of such a wiki.
func TestNamingNeverHadAUserIsStillSaid(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, false)
	namingStart(wk)
	wk = namingNext(t, wk)
	namingStart(wk)
	if err := store.WriteFormatIn(wk.Store.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Store.StartKind(); err == nil || !strings.Contains(err.Error(), `write "4 unnamed" into .zone/format`) {
		t.Errorf("the start: %v", err)
	}
}

// A start that names the wiki writes the main space's file again where a
// write cut off left it empty, and leaves one that says something as it
// is: a narrower list never becomes everyone's.
func TestNamingAtStartMendsAnEmptyMainSpaceAlone(t *testing.T) {
	t.Parallel()
	for _, was := range []string{"", "members = alice:owns\n"} {
		wk := namingWiki(t, true)
		if err := os.MkdirAll(filepath.Dir(namingMain(wk)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(namingMain(wk), []byte(was), 0o600); err != nil {
			t.Fatal(err)
		}
		wk = namingNext(t, wk)
		if kind := namingStart(wk); kind != store.NameNow {
			t.Fatalf("the main space's file %q: %v", was, kind)
		}
		namingNamed(t, wk)
		if got := plaintest.FileText(t, namingMain(wk)); was != "" && got != was {
			t.Errorf("the main space's file %q became %q", was, got)
		}
	}
}

// A first start with users killed once the wiki's format is written and
// before the naming's writes (StartFromSettings done, MakeReady not
// begun) is finished by the next start: the main space has its first
// list, else it is no one's and nobody opens a page of it.
func TestNamingCutOffIsFinishedByTheNextStart(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, true)
	if kind := wk.StartFromSettings(wk.Store.Settings()); kind != store.NameNow {
		t.Fatalf("the first start: %v", kind)
	}
	wk = namingNext(t, wk)
	namingStart(wk)
	namingNamed(t, wk)
}

// A start whose naming fails (a shared task file that can't be read) has
// made nothing of the user's: once the user is taken out again, the wiki
// is one not named yet, not one that lost its users' file.
func TestNamingThatFailsLeavesNoUsersSpace(t *testing.T) {
	t.Parallel()
	if storetest.KeptWhole() {
		t.Skip("a wiki kept whole makes no repositories")
	}
	wk := namingWiki(t, false)
	namingStart(wk)
	wk.Settle()
	dir := wk.Store.Cfg.Data
	wk = namingOpen(t, dir, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	open := wk.Tasks.TaskFiles.OpenPath(taskmodel.SharedOwner())
	if err := os.MkdirAll(filepath.Dir(open), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(open, []byte("{"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.Settle()
	if out, err := startKindChildRun(dir); err == nil || !strings.Contains(out, "as the wiki's naming does") {
		t.Fatalf("the start isn't stopped at its naming: %v\n%s", err, out)
	}
	if namingThere(filepath.Join(dir, "~")) {
		t.Error("the stopped start made the users' folder")
	}
	wk = namingOpen(t, dir, "")
	wk.Settle()
	if out, err := startKindChildRun(dir); err != nil {
		t.Errorf("the start without the user: %v\n%s", err, out)
	}
	if got := plaintest.FileText(t, wk.Store.FormatPath()); got != "4 unnamed\n" {
		t.Errorf("the format file %q, want the wiki not named yet", got)
	}
}

// A move into spaces/ that Zonewiki 0.8 began and a kill cut off (its
// journal there) refuses the start, whatever else the folder holds: only
// 0.8 finishes the move. So does a journal that can't be looked at.
func TestNamingRefusesACutOffMove(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, true)
	if err := os.WriteFile(wk.spacesJournal(), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := wk.folderError(); err == nil || !strings.Contains(err.Error(), "only Zonewiki 0.8 finishes it") || !strings.Contains(err.Error(), "there is no upgrade") {
		t.Errorf("a journal: %v", err)
	}
	if err := os.Remove(wk.spacesJournal()); err != nil {
		t.Fatal(err)
	}
	if err := wk.folderError(); err != nil {
		t.Fatalf("no journal: %v", err)
	}
	// .zone/ a file for the moment: the journal's path can't be looked at
	// (not "isn't there"), and the settings are taken already.
	state := wk.Store.StatePath()
	if err := os.Rename(state, state+"-aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := wk.folderError(); err == nil || !strings.Contains(err.Error(), "can't be looked at") {
		t.Errorf("a journal that can't be looked at: %v", err)
	}
	if err := os.Remove(state); err != nil || os.Rename(state+"-aside", state) != nil {
		t.Fatal("the state folder isn't back")
	}
}

// namingOldAccess: a connection of alice's and an admin link in wk's
// folder, left from a time the wiki had users.
func namingOldAccess(t *testing.T, wk *Wiki) {
	t.Helper()
	if _, _, err := wk.Access.NewGrant("alice", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", "carol", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
}

// namingNoOldAccess: none of namingOldAccess's is left in wk's folder.
func namingNoOldAccess(t *testing.T, wk *Wiki) {
	t.Helper()
	if grants, err := wk.Access.ReadGrants(); len(grants) != 0 || err != nil {
		t.Errorf("connections left: %+v, %v", grants, err)
	}
	if links, err := wk.Spaces.ReadLinks(); len(links) != 0 || err != nil {
		t.Errorf("links left: %+v, %v", links, err)
	}
}

// A start that names the wiki ends every user's connection and admin link
// it finds: the wiki had no user before, so one left from a time it had
// (its users' file lost, the wiki run without users after) doesn't come
// alive again for a user named the same now (users.md).
func TestNamingAtStartEndsTheConnectionsAndLinksFromBefore(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, true)
	namingOldAccess(t, wk)
	if kind := wk.StartFromSettings(wk.Store.Settings()); kind != store.NameNow {
		t.Fatalf("the start: %v", kind)
	}
	namingNoOldAccess(t, wk)
}

// namingSweepStopped: a new wiki's first start stopped in a child process
// as its sweep of file ("connections" or "links") fails, a folder in the
// file's place, and the file then back as it was, namingOldAccess in it.
func namingSweepStopped(t *testing.T, file string) *Wiki {
	t.Helper()
	wk := namingWiki(t, true)
	namingOldAccess(t, wk)
	path := map[string]string{"connections": wk.Access.GrantsPath(), "links": wk.Store.StatePath("links")}[file]
	if err := os.Rename(path, path+"-aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	wk.Settle()
	if out, err := startKindChildRun(wk.Store.Cfg.Data); err == nil || !strings.Contains(out, "the wiki is named at this start, which first ends every connection") {
		t.Fatalf("the start isn't stopped: %v\n%s", err, out)
	}
	if err := os.Remove(path); err != nil || os.Rename(path+"-aside", path) != nil {
		t.Fatal("the file isn't back")
	}
	return wk
}

// A start that names the wiki stops where its sweep of the connections or
// the admin links from before fails (a file that can't be read), before
// the wiki is served or named: else an old alice's connection or link
// opened for a new alice.
func TestNamingAtStartStopsWhereItsSweepFails(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"connections", "links"} {
		t.Run(file, func(t *testing.T) {
			if wk := namingSweepStopped(t, file); namingThere(namingMain(wk)) {
				t.Error("the stopped start named the wiki")
			}
		})
	}
}

// The start after one stopped at its sweep, the file mended as its words
// say, ends the connections and links from before: taken as a named
// wiki's start, it sweeps only who went while it was down.
func TestNamingStoppedAtItsSweepIsDoneByTheNextStart(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"connections", "links"} {
		t.Run(file, func(t *testing.T) {
			wk := namingNext(t, namingSweepStopped(t, file))
			wk.StartFromSettings(wk.Store.Settings())
			namingNoOldAccess(t, wk)
		})
	}
}

// A wiki that ran without users and was stopped, its first user then put
// in its settings by hand with a connection and an admin link from a time
// it had users still there: the next start names it, ending both, however
// long it ran unnamed.
func TestNamingAfterARunWithoutUsersSweepsAndNames(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, false)
	if kind := namingStart(wk); kind != store.NotNamed {
		t.Fatalf("the start without users: %v", kind)
	}
	wk.Settle()
	wk = namingOpen(t, wk.Store.Cfg.Data, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	namingOldAccess(t, wk)
	if kind := namingStart(wk); kind != store.NameNow {
		t.Errorf("the start with the first user: %v", kind)
	}
	namingNoOldAccess(t, wk)
	namingNamed(t, wk)
}

// So does one that can't remove the host's reset link for a password from
// before, the one record that connections made with it may be left: the
// other sweeps pass such a link over.
func TestNamingAtStartStopsWhereAnOldResetCantBeFinished(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, true)
	before, err := people.LoadSettings(plaintest.Must(people.ParseConfig("[user alice]\npassword = " + people.HashPassword("alice-before") + "\nrole = admin\n")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Spaces.MakeLink(before, "reset", "alice", "", ""); err != nil {
		t.Fatal(err)
	}
	lock := wk.Store.StatePath("links.lock")
	if err := os.Remove(lock); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	wk.Settle()
	if out, err := startKindChildRun(wk.Store.Cfg.Data); err == nil || !strings.Contains(out, "the wiki is named at this start, which first ends every connection") {
		t.Fatalf("the start isn't stopped: %v\n%s", err, out)
	}
	if namingThere(namingMain(wk)) {
		t.Error("the stopped start named the wiki")
	}
}
