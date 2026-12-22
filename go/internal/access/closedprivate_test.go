package access

import (
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// closedPrivateAccess: a wiki of alice, bob and dana, an admin, with a page
// in main and in alice's home, and her private space journal, its file
// saying ended (a line, "" for an open one), a page and a list there.
func closedPrivateAccess(t *testing.T, ended string) *Access {
	t.Helper()
	ac := testAccess(t, map[string]string{"main/a": "# A\n", "~/alice/home/a": "# A\n"})
	configAccessTake(t, ac, entriesUser("alice", "")+entriesUser("bob", "")+entriesUser("dana", "role = admin\n"))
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
	say("history", ac.CanSeeInHistory(user, page+".md") || ac.CanSeeInHistoryAt(user, page+".md", "x") || ac.PastSeer(user).At(page+".md", "x"))
	say("own past", ac.SeesOwnPast(user, page+".md"))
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
	say("message", strings.Contains(ac.HideNames(user, "Write ~/alice/journal/day, https://h/uploads/~alice/journal/a", nil), "journal"))
	return open
}

// closedPrivateCheck: while the space is closed, or its file can't be read,
// no door opens to anyone, its owner neither; reopened, all do to her.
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
		for _, user := range all {
			if got := closedPrivateDoors(ac, user); got != nil {
				t.Errorf("ended = %s: open to %s: %q", ended, user.Name, got)
			}
		}
		for _, p := range []place.Place{ac.PlaceOf("~/alice/journal/day"), ac.HistoryPlaceOf("~/alice/journal/day.md")} {
			if p.Kind != place.OfNoOne {
				t.Errorf("ended = %s: its page is of %+v", ended, p)
			}
		}
		if !ac.CanSee(all[0], "~/alice/home/a") || !ac.CanSeeInHistory(all[0], "~/alice/home/a.md") {
			t.Errorf("ended = %s: alice's home closed with it", ended)
		}
		if got := ac.EveryPrivateSpace("alice"); len(got) > 0 {
			t.Errorf("ended = %s: Zonewiki goes over the tasks of %q", ended, got)
		}
		if there, err := ac.SpaceFileThere("~alice/journal"); !there || err != nil || !ac.Settings().Names("~/alice/journal") {
			t.Errorf("ended = %s: its name is free (%v)", ended, err)
		}
	}
	writeSpace(t, ac, "~alice/journal", "title = Quillwort\n")
	if got := closedPrivateDoors(ac, all[0]); !slices.Equal(got, was) {
		t.Errorf("reopened, alice gets %q, before %q", got, was)
	}
}

// Nobody reads a closed private space, its owner neither, by any question
// a door asks; nor one whose file says ended with a word it can't have.
func TestNobodyReadsAClosedPrivateSpace(t *testing.T) { closedPrivateCheck(t) }

// The same on SQLite, whose one store keeps the space's past at its name.
func TestOnSQLiteNobodyReadsAClosedPrivateSpace(t *testing.T) {
	if store.OpenerInUse() == nil {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	closedPrivateCheck(t)
}

// A private space whose file is gone keeps its past its user's, as before:
// only a file that is there closes it.
func TestAPrivateSpacesPastWithoutItsFileStaysItsUsers(t *testing.T) {
	ac := closedPrivateAccess(t, "ended = yes\n")
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "~alice/journal")))
	ac.TakeSpacesNow()
	if !ac.CanSeeInHistory(AsUser("alice"), "~/alice/journal/day.md") || ac.CanSeeInHistory(AsUser("bob"), "~/alice/journal/day.md") {
		t.Error("the past of a space without its file isn't its user's alone")
	}
}

// A closed private space with the name of a made one counts among those
// whose lists' names are hidden, with a folder or by its file alone; its
// owner, who doesn't see the list, is told of it no more than anyone.
func TestAClosedPrivateSpaceStillHidesItsListNames(t *testing.T) {
	ac := closedPrivateAccess(t, "ended = yes\n")
	writeSpace(t, ac, "journal", "members = alice:owns\nended = private\n")
	everMadeShown(t, ac, "closed", "attic", false, AsUser("alice"), AsUser("bob"), AsUser("dana"))
	writeSpaceFile(t, ac, "~bob/journal", "title = J\nended = yes\n") // no folder
	holders, err := ac.privateHolders(ac.Settings())
	if err != nil || !slices.Equal(holders["journal"], []string{"alice", "bob"}) {
		t.Errorf("holders %q, %v", holders["journal"], err)
	}
}

// The format files a closed private space's pages as that space's, never in
// its user's home, where they would be read.
func TestTheFormatKeepsAClosedPrivateSpaceApart(t *testing.T) {
	t.Parallel()
	s := spacesKeptSettings(t, map[string]string{"~alice/journal": "title = J\nended = yes\n"})
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	if got := OneStorePlaceOf(s, "spaces/~/alice/journal/day.md"); got != journal {
		t.Errorf("its page is filed as %+v", got)
	}
	if !slices.Contains(SpacesKept(s), journal) {
		t.Errorf("not among the spaces kept: %+v", SpacesKept(s))
	}
	if got := SpaceStoresPlaceOf(s, "~/alice/journal/day.md"); got.Kind != place.OfNoOne {
		t.Errorf("once filed it is of %+v", got)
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

// A URL naming a made space whose file was deleted by hand, its folder
// still there, is hidden as a word of it is; one naming no folder stays.
func TestAURLOfASpaceWithoutItsFileIsHidden(t *testing.T) {
	accessOnDiskOnly(t, "the folder of a space without its file is told on disk")
	ac := closedPrivateAccess(t, "")
	writeSpace(t, ac, "garden", "members = alice:owns\n")
	putTestFile(t, ac, "garden/a.md", "# A\n")
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "garden")))
	ac.TakeSpacesNow()
	if _, err := ac.StartStores(ac.Settings()); err != nil {
		t.Fatal(err)
	}
	if got := ac.HideNames(AsUser("alice"), "See https://h.example/garden", nil); strings.Contains(got, "garden") {
		t.Errorf("shown: %q", got)
	}
	if msg := "See https://h.example/meadow"; ac.HideNames(AsUser("alice"), msg, nil) != msg {
		t.Errorf("no space's: %q", ac.HideNames(AsUser("alice"), msg, nil))
	}
}
