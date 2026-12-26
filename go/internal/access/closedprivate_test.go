package access

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// closedPrivateAccess: a wiki of alice, bob and dana, an admin, with a page
// in main and in alice's home, and her private space journal, its file
// saying ended (a line, "" for an open one), a page and a list there.
func closedPrivateAccess(t *testing.T, ended string) *Access {
	t.Helper()
	ac := testAccess(t, map[string]string{"main/a": "# A\n", "~/alice/home/a": "# A\n"})
	configAccessTake(t, ac, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("dana", "role = admin\n"))
	putTestFile(t, ac, "~/alice/journal/day.md", "# Day\n")
	putTestFile(t, ac, "~/alice/journal/_tasks/lists.json", `{"lists": [{"name": "attic"}]}`+"\n")
	writeSpace(t, ac, "~alice/journal", "title = Quillwort\n"+ended)
	return ac
}

// closedPrivateDoors: what each question the doors ask answers user of
// alice's journal, by its name: every yes, or anything named of it.
func closedPrivateDoors(ac *Access, user Asker) (open []string) {
	const page, file = "~/alice/journal/day", "~/alice/journal/_assets/a.png"
	owner := taskmodel.PrivateSpaceOwner("alice", "journal")
	say := func(what string, yes bool) {
		if yes {
			open = append(open, what)
		}
	}
	say("page", ac.CanSee(user, page) || ac.CanFind(user, page) || ac.CanSeePath(user, page+".md"))
	say("write", ac.CanWrite(user, page))
	say("history", ac.CanSeeInHistory(user, page+".md") || ac.PastSeer(user).At(page+".md"))
	say("store", ac.PastSeer(user).ReadsStore("~/alice/journal"))
	say("clone", ac.clonesStore(user, "~/alice/journal").Verdict != CloneAnswer{}.Verdict)
	_, _, upload := ac.UploadAt("/uploads/~alice/journal/a.png")
	say("upload", upload || ac.CanSeePath(user, file))
	say("folder", ac.SeesIn(user, "~/alice/journal"))
	say("task", ac.CanSeeTask(user, &Task{ID: "j1", Owner: owner}))
	say("list", ac.CanSeeList(user, tasksyntax.ListInfo{Owner: owner, Name: "attic"}))
	say("put", ac.MayPutAt(user, owner) == nil)
	say("task spaces", len(ac.TaskPrivateSpaces(user)) > 0 || slices.Contains(ac.TaskFiles.Owners(user), owner) || slices.Contains(ac.OwnersWritten(user), owner))
	say("spaces", len(ac.PrivateSpaces(user)) > 0 || ac.PrivateSpaceTitle(user, "journal") != "" || len(ac.PrivatePlaces(user)) > 1)
	say("new page", strings.Contains(ac.privateOffered(user, "private:journal"), "journal"))
	say("message", strings.Contains(ac.HideCommitNames(user, hidePrivateNamesCommit, "Write ~/alice/journal/day, https://h/uploads/~alice/journal/a", nil), "journal"))
	return open
}

// closedPrivateShut: alice's journal, its file as how says, opens to none of
// all, its owner neither, while her home stays open and its name taken.
// named: the settings name the space alone; false where her whole folder of
// private spaces' files can't be told.
func closedPrivateShut(t *testing.T, ac *Access, how string, all []Asker, named bool) {
	t.Helper()
	for _, user := range all {
		if got := closedPrivateDoors(ac, user); got != nil {
			t.Errorf("%s: open to %s: %q", how, user.Name, got)
		}
	}
	for _, p := range []place.Place{ac.PlaceOf("~/alice/journal/day"), ac.HistoryPlaceOf("~/alice/journal/day.md")} {
		if p.Kind != place.OfNoOne {
			t.Errorf("%s: its page is of %+v", how, p)
		}
	}
	if alice := AsUser("alice"); !ac.CanSee(alice, "~/alice/home/a") || !ac.CanSeeInHistory(alice, "~/alice/home/a.md") {
		t.Errorf("%s: alice's home closed with it", how)
	}
	if got := ac.EveryPrivateSpace("alice"); len(got) > 0 {
		t.Errorf("%s: Zonewiki goes over the tasks of %q", how, got)
	}
	if there, err := ac.SpaceFileThere("~alice/journal"); !there || ac.Settings().Names("~/alice/journal") != named {
		t.Errorf("%s: its name is free (%v)", how, err)
	}
}

// closedPrivateAway: what makes a private space's file (at file, in the
// folder dir) one that is there but can't be looked at, or no file.
var closedPrivateAway = []struct {
	how   string
	named bool
	away  func(t *testing.T, dir, file string)
}{
	{"a folder that can't be searched", true, func(t *testing.T, dir, _ string) {
		if !modetest.FolderModeHolds(t) {
			t.Skip("a folder's mode holds back nobody here")
		}
		mustDo(t, os.Chmod(dir, 0o400))
	}},
	{"a link to the file", true, func(t *testing.T, _, file string) { closedPrivateLink(t, file) }},
	{"a folder at the file's name", true, func(t *testing.T, _, file string) {
		mustDo(t, os.Remove(file))
		mustDo(t, os.Mkdir(file, 0o700))
	}},
	{"a link to the user's folder", false, func(t *testing.T, dir, _ string) { closedPrivateLink(t, dir) }},
	{"a file at the user's folder", false, func(t *testing.T, dir, _ string) {
		mustDo(t, os.Rename(dir, dir+"-away"))
		mustDo(t, os.WriteFile(dir, nil, 0o600))
	}},
}

// closedPrivateLink: path moved beside itself (closedPrivateMoved), a link to it in its place.
func closedPrivateLink(t *testing.T, path string) {
	t.Helper()
	mustDo(t, os.Rename(path, closedPrivateMoved(path)))
	mustDo(t, os.Symlink(closedPrivateMoved(path), path))
}

// closedPrivateMoved: where closedPrivateLink moves path: a name no space
// can have, so that a space's file there is none of another space's.
func closedPrivateMoved(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+"-away")
}

// closedPrivateCheck: while the space is closed, or its file can't be read
// or looked at, no door opens to anyone, its owner neither; reopened, all
// do to her.
func closedPrivateCheck(t *testing.T) {
	t.Helper()
	all := []Asker{AsUser("alice"), AsUser("bob"), AsUser("dana"), AsUser(store.Visitor), Less{NoPrivate: true}.Asker("alice")}
	ac := closedPrivateAccess(t, "")
	was := closedPrivateDoors(ac, all[0])
	for _, door := range []string{"page", "write", "history", "upload", "folder", "task", "list", "put", "task spaces", "spaces", "new page", "message"} {
		if !slices.Contains(was, door) {
			t.Errorf("open, alice doesn't get: %s", door)
		}
	}
	for _, ended := range []string{"yes", "private", "erased", "yess"} {
		writeSpace(t, ac, "~alice/journal", "title = Quillwort\nended = "+ended+"\n")
		closedPrivateShut(t, ac, "ended = "+ended, all, true)
	}
	writeSpace(t, ac, "~alice/journal", "title = Quillwort\n")
	if got := closedPrivateDoors(ac, all[0]); !slices.Equal(got, was) {
		t.Errorf("reopened, alice gets %q, before %q", got, was)
	}
	t.Run("an open space's folder that can't be searched, and can again", func(t *testing.T) {
		if !modetest.FolderModeHolds(t) {
			t.Skip("a folder's mode holds back nobody here")
		}
		ac := closedPrivateAccess(t, "")
		dir := ac.StatePath(people.SpaceFilesDir, "~alice")
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		mustDo(t, os.Chmod(dir, 0o400))
		ac.TakeSpacesNow()
		closedPrivateShut(t, ac, "its folder 0400", all, true)
		mustDo(t, os.Chmod(dir, 0o700))
		ac.TakeSpacesNow()
		if got := closedPrivateDoors(ac, all[0]); !slices.Equal(got, was) {
			t.Errorf("0700 again, alice gets %q, before %q", got, was)
		}
	})
	for _, c := range closedPrivateAway {
		t.Run(c.how, func(t *testing.T) {
			ac := closedPrivateAccess(t, "ended = yes\n")
			dir := ac.StatePath(people.SpaceFilesDir, "~alice")
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			c.away(t, dir, filepath.Join(dir, "journal"))
			ac.TakeSpacesNow()
			closedPrivateShut(t, ac, c.how, all, c.named)
			s := ac.Settings()
			if ac.TakeSpacesNow(); ac.Settings() != s {
				t.Error("taken up as changed though nothing did")
			}
		})
	}
}

// Nobody reads a closed private space, its owner neither, by any question
// a door asks; nor one whose file says ended with a word it can't have.
func TestNobodyReadsAClosedPrivateSpace(t *testing.T) { closedPrivateCheck(t) }

// The same on SQLite, whose one store keeps the space's past at its name.
func TestOnSQLiteNobodyReadsAClosedPrivateSpace(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	closedPrivateCheck(t)
}

// A private space whose file is gone is nobody's, its past neither, as a
// closed one: no question a door asks says yes of it, on SQLite too, whose
// one store keeps that past at its name. Its file there again, it is as
// before.
func TestAPrivateSpaceWithoutItsFileIsNobodysOnSQLiteToo(t *testing.T) {
	ac := closedPrivateAccess(t, "")
	was := closedPrivateDoors(ac, AsUser("alice"))
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "~alice", "journal")))
	everMadeTake(t, ac)
	for _, user := range []Asker{AsUser("alice"), AsUser("bob"), AsUser("dana"), AsUser(store.Visitor), {}, Less{NoPrivate: true}.Asker("alice")} {
		if got := closedPrivateDoors(ac, user); got != nil {
			t.Errorf("open to %q: %q", user.Name, got)
		}
	}
	if p := ac.HistoryPlaceOf("~/alice/journal/day.md"); p.Kind != place.OfNoOne {
		t.Errorf("its past is of %+v", p)
	}
	if !ac.CanSeeInHistory(AsUser("alice"), "~/alice/home/a.md") {
		t.Error("alice's home's past went with it")
	}
	err := ac.MayPutAt(AsUser("alice"), taskmodel.PrivateSpaceOwner("alice", "journal"))
	if r, ok := refusal.RefusalOf(err); !ok || r.Text() != "You have no private space called journal" || r.Unlisted().String() != "You have no private space called (hidden)" {
		t.Errorf("a task put there: %v", err)
	}
	writeSpace(t, ac, "~alice/journal", "title = Quillwort\n")
	if got := closedPrivateDoors(ac, AsUser("alice")); !slices.Equal(got, was) {
		t.Errorf("its file there again, alice gets %q, before %q", got, was)
	}
}

// A closed private space's list hides no message by its name, that of a
// made space's name neither: its commits' files are nobody's to read.
func TestAClosedPrivateSpacesListNamesHideNoMessageOnSQLiteToo(t *testing.T) {
	ac := closedPrivateAccess(t, "ended = yes\n")
	writeSpace(t, ac, "journal", "members = alice:owns\nended = private\n")
	everMadeRegistry(t, ac, "journal", "left")
	everMadeTake(t, ac)
	everMadeShown(t, ac, "the closed made space's", "left", false, AsUser("alice"), AsUser("bob"), AsUser("dana"))
	everMadeShown(t, ac, "the closed private space's", "attic", true, AsUser("alice"), AsUser("bob"), AsUser("dana"))
	for _, user := range []Asker{AsUser("alice"), AsUser("bob"), AsUser("dana")} {
		if ac.CanSeeInHistory(user, "~/alice/journal/_tasks/lists.json") {
			t.Errorf("%s reads its lists' past", user.Name)
		}
	}
}

// A closed private space's pages in its folder are no one's, never its
// user's home's.
func TestAClosedPrivateSpacesPagesAreNoOnes(t *testing.T) {
	t.Parallel()
	s := spacesKeptSettings(t, map[string]string{"~alice/journal": "title = J\nended = yes\n"})
	if got, _ := settingsPlaceOf(s, "~/alice/journal/day.md"); got.Kind != place.OfNoOne {
		t.Errorf("it is of %+v", got)
	}
}

// A space deleted for good is there to no door, an admin's neither, its
// name taken still.
func TestAnErasedSpaceIsThereToNoOne(t *testing.T) {
	ac := closedPrivateAccess(t, "")
	writeSpace(t, ac, "garden", "ended = erased\ntitle = Secret\nmembers = alice:owns\n")
	if sp, there := ac.Space("garden"); there {
		t.Errorf("there: %+v", sp)
	}
	if there, err := ac.SpaceFileThere("garden"); !there || err != nil || !ac.Settings().Names("garden") {
		t.Errorf("its name is free (%v)", err)
	}
	for _, name := range []string{"alice", "dana"} {
		if ac.Sees(SpacePlace("garden"), AsUser(name)) || ac.CanSeeInHistory(AsUser(name), "garden/a.md") || len(ac.EndedPlaces(AsUser(name))) > 0 {
			t.Errorf("%s sees it", name)
		}
	}
}

// closedURLHidden: a wiki with the made space garden, its file taken away
// by away; a URL into it is hidden from its owner and from another, as a
// word of it is, and one naming no folder stays.
func closedURLHidden(t *testing.T, away func(t *testing.T, file string)) {
	t.Helper()
	ac := closedPrivateAccess(t, "")
	writeSpace(t, ac, "garden", "members = alice:owns\n")
	putTestFile(t, ac, "garden/a.md", "# A\n")
	away(t, ac.StatePath(people.SpaceFilesDir, "garden"))
	ac.TakeSpacesNow()
	if _, err := ac.StartStores(ac.Settings()); err != nil {
		t.Fatal(err)
	}
	for _, msg := range []string{"See https://h.example/garden", "See https://h.example/garden/wombat", "See garden/wombat"} {
		for _, user := range []string{"alice", "bob"} {
			if got := ac.HideCommitNames(AsUser(user), hidePrivateNamesCommit, msg, nil); strings.Contains(got, "garden") {
				t.Errorf("shown to %s: %q", user, got)
			}
		}
	}
	if msg := "See https://h.example/meadow"; ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, msg, nil) != msg {
		t.Errorf("no space's: %q", ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, msg, nil))
	}
}

// A URL naming a made space whose file was deleted by hand, its folder
// still there, is hidden, on SQLite too, which has no folder on disk.
func TestAURLOfASpaceWithoutItsFileIsHiddenOnSQLiteToo(t *testing.T) {
	closedURLHidden(t, func(t *testing.T, file string) { mustDo(t, os.Remove(file)) })
}

// So is one naming a made space whose file is a link.
func TestAURLOfASpaceWhoseFileIsALinkIsHidden(t *testing.T) { closedURLHidden(t, closedPrivateLink) }

// The ids of a closed private space's tasks are taken, in whatever way it
// is shut: reopened, it has them again.
// Where its task file can't be read, which ids are free can't be told.
func TestAClosedPrivateSpacesTaskIDsAreTaken(t *testing.T) {
	ac := closedPrivateAccess(t, "")
	taken := func(how string) {
		t.Helper()
		ac.TaskFiles.Lock()
		defer ac.TaskFiles.Unlock()
		if ids, err := ac.TaskFiles.IDsLocked(); err != nil || !ids["t1"] {
			t.Errorf("%s: ids %v, %v; want t1 taken", how, ids, err)
		}
		if ids, err := ac.TaskFiles.TakenLocked([]string{"t1", "t2"}); err != nil || !ids["t1"] || ids["t2"] {
			t.Errorf("%s: of t1 and t2 taken %v, %v; want t1", how, ids, err)
		}
	}
	putTestFile(t, ac, "~/alice/journal/_tasks/tasks.json", oneTaskJSON)
	taken("open")
	writeSpace(t, ac, "~alice/journal", "title = J\nended = yes\n")
	taken("closed")
	writeSpace(t, ac, "~alice/journal", "title = J\nended = maybe\n")
	taken("unreadable")
	writeSpace(t, ac, "~alice/journal", "title = J\nended = yes\n")
	putTestFile(t, ac, "~/alice/journal/_tasks/tasks.json", "[{")
	ac.TaskFiles.Lock()
	defer ac.TaskFiles.Unlock()
	if ids, err := ac.TaskFiles.IDsLocked(); err == nil {
		t.Errorf("its task file can't be read: ids %v", ids)
	}
	if ids, err := ac.TaskFiles.TakenLocked([]string{"t1"}); err == nil {
		t.Errorf("its task file can't be read: of t1 taken %v, and no error", ids)
	}
}

// Where a made space's file is there and can't be told apart (a link, a
// folder), or is gone though its folder is there, or the spaces' files can't
// be listed, which task ids are free
// can't be told, a group of the space's name in the settings or not; its
// tasks' ids are taken again once it can be read. One whose file has a
// line that can't be read is told: its tasks are read.
func TestAMadeSpacesTaskIDsCantBeToldWithoutItsFile(t *testing.T) {
	for how, group := range map[string]string{"": "", ", a group of its name": "groups = garden\n"} {
		ac := closedPrivateAccess(t, "")
		configAccessTake(t, ac, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", group))
		writeSpace(t, ac, "garden", "members = alice:owns\n")
		putTestFile(t, ac, "garden/_tasks/tasks.json", oneTaskJSON)
		dir := ac.StatePath(people.SpaceFilesDir)
		file := filepath.Join(dir, "garden")
		check := func(what string, told bool) {
			t.Helper()
			ac.TakeSpacesNow()
			if _, err := ac.StartStores(ac.Settings()); err != nil && told {
				t.Fatal(err)
			}
			ac.TaskFiles.ForgetParsed()
			ac.TaskFiles.Lock()
			defer ac.TaskFiles.Unlock()
			if ids, err := ac.TaskFiles.IDsLocked(); told && (err != nil || !ids["t1"]) || !told && !errors.Is(err, taskfiles.ErrCorrupt) {
				t.Errorf("%s%s: ids %v, %v; told: %v", what, how, ids, err, told)
			}
			if ids, err := ac.TaskFiles.TakenLocked([]string{"t1"}); told && (err != nil || !ids["t1"]) || !told && !errors.Is(err, taskfiles.ErrCorrupt) {
				t.Errorf("%s%s: of t1 taken %v, %v; told: %v", what, how, ids, err, told)
			}
		}
		check("open", true)
		closedPrivateLink(t, file)
		check("a link", false)
		mustDo(t, os.Remove(file))
		mustDo(t, os.Mkdir(file, 0o700))
		check("a folder", false)
		mustDo(t, os.Remove(file))
		check("gone", false)
		writeSpace(t, ac, "garden", "ended = maybe\n")
		check("a line that can't be read", true)
		mustDo(t, os.Rename(dir, dir+"-away"))
		mustDo(t, os.WriteFile(dir, nil, 0o600))
		check("the spaces' files no folder", false)
	}
}

// A space made after the settings were read is no lost folder: its tasks'
// ids are taken, its store in the table already, as a server has it, or its
// folder there alone. With its file gone again the same question is refused.
func TestASpaceMadeMeanwhileIsNoFolderWithoutItsFile(t *testing.T) {
	for _, made := range []bool{true, false} {
		t.Run(fmt.Sprintf("made %v", made), func(t *testing.T) {
			ac := closedPrivateAccess(t, "")
			before, every := ac.Settings(), ac.TaskFiles.EveryOwner()
			writeSpace(t, ac, "garden", "members = alice:owns\n")
			if !made {
				storetest.Unmade(t, ac.Store, "garden") // its folder made by hand
			}
			putTestFile(t, ac, "garden/_tasks/tasks.json", oneTaskJSON)
			if got, err := ac.madeTaskSpacesLeft(before, every); err != nil || !slices.Contains(got, taskmodel.SpaceOwner("garden")) {
				t.Errorf("garden made meanwhile: %v, %v; want it among them", got, err)
			}
			mustDo(t, os.Remove(filepath.Join(ac.StatePath(people.SpaceFilesDir), "garden")))
			ac.TakeSpacesNow()
			if _, err := ac.StartStores(ac.Settings()); err != nil {
				t.Fatal(err)
			}
			if got, err := ac.madeTaskSpacesLeft(before, every); err == nil {
				t.Errorf("garden's file gone: %v, no error", got)
			}
		})
	}
}

// A private space reopened while the taken ids are read still has its
// tasks' ids taken: which spaces are open is asked once for one answer.
func TestASpaceReopenedMeanwhileKeepsItsTaskIDs(t *testing.T) {
	ac := closedPrivateAccess(t, "")
	putTestFile(t, ac, "~/alice/journal/_tasks/tasks.json", oneTaskJSON)
	writeSpace(t, ac, "~alice/journal", "title = J\nended = yes\n")
	open, reopened := ac.TaskFiles.EverySpace, false
	ac.TaskFiles.EverySpace = func(name string) []string {
		was := open(name)
		if !reopened {
			reopened = true
			writeSpace(t, ac, "~alice/journal", "title = J\n")
		}
		return was
	}
	ac.TaskFiles.Lock()
	defer ac.TaskFiles.Unlock()
	if ids, err := ac.TaskFiles.IDsLocked(); err != nil || !ids["t1"] || !reopened {
		t.Errorf("ids %v, %v; want t1 taken", ids, err)
	}
}

// Where the wiki's top can't be listed, whether a URL's word is a space's
// folder can't be told: hidden.
func TestAURLIsHiddenWhereTheSpacesFoldersCantBeTold(t *testing.T) {
	accessOnDiskOnly(t, "the folder of a space without its file is told on disk")
	ac := closedPrivateAccess(t, "")
	modetest.Unreadable(t, ac.Cfg.Data)
	if _, err := ac.UnlistedSpaces(); err == nil {
		t.Fatal("the top is listed")
	}
	if got := ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, "See https://h.example/meadow", nil); strings.Contains(got, "meadow") {
		t.Errorf("shown: %q", got)
	}
}

// While the folder of a space Zonewiki made a repository for is away (a
// disk not mounted), closed or open, private or made, which task ids are
// free can't be told; its tasks' ids are taken again once it is back.
func TestTaskIDsCantBeToldWhileASpacesFolderIsAway(t *testing.T) {
	accessOnDiskOnly(t, "a space's folder")
	for _, c := range []struct{ file, folder, text string }{
		{"~alice/journal", "~/alice/journal", "title = J\nended = yes\n"}, {"garden", "garden", "ended = yes\n"}, {"garden", "garden", "members = alice:owns\n"},
	} {
		ac := closedPrivateAccess(t, "")
		writeSpace(t, ac, c.file, "title = J\n") // open first: a closed space takes no file
		putTestFile(t, ac, c.folder+"/_tasks/tasks.json", oneTaskJSON)
		writeSpace(t, ac, c.file, c.text)
		for _, key := range []string{"main", "~/alice/home", c.folder} {
			mustDo(t, store.ListRepos(ac.Cfg.Data, false, store.RepoMade{Key: key, How: store.RepoByFormat}))
		}
		check := func(what string, told bool) {
			t.Helper()
			ac.TakeSpacesNow()
			if _, err := ac.StartStores(ac.Settings()); err != nil {
				t.Fatal(err)
			}
			ac.TaskFiles.ForgetParsed()
			ac.TaskFiles.Lock()
			defer ac.TaskFiles.Unlock()
			if ids, err := ac.TaskFiles.IDsLocked(); told && (err != nil || !ids["t1"]) || !told && !errors.Is(err, taskfiles.ErrCorrupt) {
				t.Errorf("%s (%q) %s: ids %v, %v; told: %v", c.folder, c.text, what, ids, err, told)
			}
		}
		check("there", true)
		dir, away := filepath.Join(ac.Cfg.Data, filepath.FromSlash(c.folder)), filepath.Join(t.TempDir(), "away")
		mustDo(t, os.Rename(dir, away))
		check("away", false)
		mustDo(t, os.Rename(away, dir))
		check("back", true)
	}
}

// A made space whose file is mended (a link until then) between the two
// questions, which spaces are open and which are closed, is missed by
// neither: its tasks' ids are taken.
func TestASpaceMendedMeanwhileKeepsItsTaskIDs(t *testing.T) {
	ac := closedPrivateAccess(t, "")
	writeSpace(t, ac, "garden", "members = alice:owns\n")
	putTestFile(t, ac, "garden/_tasks/tasks.json", oneTaskJSON)
	file := filepath.Join(ac.StatePath(people.SpaceFilesDir), "garden")
	taken := func() {
		ac.TakeSpacesNow()
		if _, err := ac.StartStores(ac.Settings()); err != nil {
			t.Fatal(err)
		}
	}
	closedPrivateLink(t, file)
	taken()
	was, mended := ac.TaskFiles.ClosedSpaces, false
	ac.TaskFiles.ClosedSpaces = func(every []Owner) ([]Owner, error) {
		if !mended {
			mended = true
			mustDo(t, os.Remove(file))
			mustDo(t, os.Rename(closedPrivateMoved(file), file))
			taken()
		}
		return was(every)
	}
	ac.TaskFiles.Lock()
	defer ac.TaskFiles.Unlock()
	if ids, err := ac.TaskFiles.IDsLocked(); err != nil || !ids["t1"] || !mended {
		t.Errorf("ids %v, %v; want t1 taken", ids, err)
	}
}

// goingNow: the places' deletion for good is certain from now on.
func goingNow(ac *Access, places ...place.Place) {
	going := map[place.Place]string{}
	for _, p := range places {
		going[p] = "1"
	}
	s := ac.Settings()
	ac.Current.Store(s.WithSpaceBook(s.Spaces().WithGoing(going)))
}

// An open private space whose deletion for good is certain is as closed as a
// closed one to everyone, her other private place open.
func TestAPrivateSpaceGoingIsOpenToNoOne(t *testing.T) {
	ac := closedPrivateAccess(t, "")
	if got := closedPrivateDoors(ac, AsUser("alice")); len(got) < 10 {
		t.Fatalf("open to alice before: %q", got)
	}
	goingNow(ac, place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"})
	closedPrivateShut(t, ac, "going", []Asker{AsUser("alice"), AsUser("bob"), AsUser("dana"), AsUser(store.Visitor)}, true)
}

// A home whose deletion for good is certain is no one's, its pages, tasks,
// notes and past; its user's private spaces stay open to them, listed too.
func TestAHomeGoingIsOpenToNoOneItsSpacesStay(t *testing.T) {
	ac := closedPrivateAccess(t, "")
	alice, home := AsUser("alice"), taskmodel.UserOwner("alice")
	before := closedPrivateDoors(ac, alice)
	doors := func(user Asker) (open []string) {
		const page = "~/alice/home/a"
		for what, yes := range map[string]bool{
			"page":    ac.CanSee(user, page) || ac.CanFind(user, page) || ac.CanSeePath(user, page+".md") || ac.CanWrite(user, page),
			"history": ac.CanSeeInHistory(user, page+".md") || ac.PastSeer(user).At(page+".md"),
			"store":   ac.PastSeer(user).ReadsStore("~/alice/home"),
			"folder":  ac.SeesIn(user, "~/alice/home"),
			"private": user.Name == "alice" && (ac.HasPrivate(user) || ac.KeepsUnsaved(user)),
			"tasks":   ac.CanSeeTask(user, &Task{ID: "h1", Owner: home}) || slices.Contains(ac.TaskFiles.Owners(user), home) || ac.MayPutAt(user, home) == nil,
			"places":  slices.Contains(ac.PrivatePlaces(user), place.Place{Kind: place.OfUser, Name: "alice"}),
		} {
			if yes {
				open = append(open, what)
			}
		}
		return open
	}
	if got := doors(alice); len(got) < 6 { // the store is git's alone
		t.Fatalf("open to alice before: %q", got)
	}
	goingNow(ac, place.Place{Kind: place.OfUser, Name: "alice"})
	for _, name := range []string{"alice", "bob", "dana", store.Visitor} {
		if got := doors(AsUser(name)); got != nil {
			t.Errorf("open to %s: %q", name, got)
		}
	}
	// "spaces" asks for a second private place beside the home's.
	if got := closedPrivateDoors(ac, alice); !slices.Equal(got, before) {
		t.Errorf("her journal: %q, before %q", got, before)
	}
	if !ac.SeesIn(alice, "~/alice") || !slices.Contains(ac.ListSpacesReached(alice), "private/journal") {
		t.Error("her journal isn't reached")
	}
}
