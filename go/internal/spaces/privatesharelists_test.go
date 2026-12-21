package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	taskspkg "zonewiki/internal/tasks"

	"zonewiki/internal/access"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// journalToShare: sharedJournal with two lists of the journal's own,
// todo (j1 open, commented, with a file; j0 closed in an archive of
// January 2025) and reading (j3), its page day showing todo by its plain
// name and alice's personal page plans by its address.
func journalToShare(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := sharedJournal(t)
	dir := wk.TaskFiles.Dir(journalOwner)
	reg := &taskfiles.Registry{Lists: []*taskfiles.List{{Name: "todo", Owner: journalOwner}, {Name: "reading", Owner: journalOwner}}}
	wk.TaskFiles.Lock()
	_, err := pendingListsLanded(wk.TaskFiles, journalOwner, reg)
	wk.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	j1 := &access.Task{ID: "j1", Title: "write", List: "todo", CreatedAt: "2026-01-01T10:00:00",
		Comments: []taskspkg.Comment{{ID: "c1", At: "2026-01-02T10:00:00", By: "alice", Text: "a note"}}}
	j0 := &access.Task{ID: "j0", Title: "read old", List: "todo", CreatedAt: "2025-01-01T10:00:00", ClosedAt: "2025-01-10T10:00:00"}
	j3 := &access.Task{ID: "j3", Title: "a book", List: "reading", CreatedAt: "2026-01-01T10:00:00"}
	for file, tasks := range map[string][]*access.Task{
		"lists/todo/tasks.json": {j1}, "lists/todo/closed-2025-01.json": {j0}, "lists/reading/tasks.json": {j3},
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o777); err != nil {
			t.Fatal(err)
		}
		spacesTasksByHand(t, wk, filepath.Join(dir, file), tasks...)
	}
	writeFiles(t, wk, map[string]string{
		layouttest.Private("alice", "journal", "_tasks/files/j1/_assets/a.txt"): "attached",
		layouttest.Private("alice", "journal", "day.md"):                        "# Day\n\n[[tasks: list=todo]]\n",
		layouttest.Own("alice", "plans.md"):                                     "# Plans\n\n[[~/alice/journal/day]]\n\n[[tasks: list=private/journal/todo]]\n",
	})
	return wk
}

// WriteFiles: each file at its path in the wiki, with its text.
func writeFiles(t *testing.T, wk *spacesTestWiki, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		spacesByHand(t, wk, rel, text)
	}
}

// askShare: Share… of alice's journal into the made space journal, bob
// writing, asked first: its question.
func askShare(t *testing.T, ph shared.PagesHeld, wk *spacesTestWiki) *shared.AskError {
	t.Helper()
	ask := (*shared.AskError)(nil)
	if _, err := wk.SharePrivateOp(ph, access.AsUser("alice"), "journal", "journal", "", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, ""); !errors.As(err, &ask) {
		t.Fatalf("not asked: %v", err)
	}
	return ask
}

// shareYes: Share… of askShare's with the yes, as the route runs it.
func shareYes(wk *spacesTestWiki, yes string) (err error) {
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.SharePrivateOp(ph, access.AsUser("alice"), "journal", "journal", "", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, yes)
	})
	return err
}

// spaceTask: the task id of owner, read strictly, or nil.
func spaceTask(t *testing.T, wk *spacesTestWiki, owner access.Owner, id string) *access.Task {
	t.Helper()
	open, closed, err := wk.TaskFiles.OwnerTasksStrict(owner)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range slices.Concat(open, closed) {
		if x.ID == id {
			return x
		}
	}
	return nil
}

// Share… of a journal with two lists asks for them by name, with their
// tasks counted, and bob sees none of them before the yes; with it, both
// lists, their open and archived tasks and a task's file are in the made
// space's folder, each task shared by alice with its comments kept, bob
// sees them, the private space's file is gone, the journal's page keeps
// its plain name (the made space's list now) and alice's address on her
// own page follows to the made space's list.
func TestSharePrivateCarriesItsListsWithTheirTasks(t *testing.T) {
	wk := journalToShare(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		ask = askShare(t, ph, wk)
	})
	if got := ask.Text(); !strings.Contains(got, "The task lists #reading, #todo of Journal go along: 3 tasks, each with its comments and history.") {
		t.Errorf("the question: %s", got)
	}
	if _, ok := wk.TaskLists(bob)["journal/todo"]; ok || wk.CanSeeTask(bob, spaceTask(t, wk, journalOwner, "j1")) {
		t.Fatal("bob sees the list before the yes")
	}
	if err := shareYes(wk, ask.Digest()); err != nil {
		t.Fatalf("shared: %v", err)
	}
	space := taskmodel.SpaceOwner("journal")
	for _, f := range []string{"lists.json", "lists/todo/tasks.json", "lists/todo/closed-2025-01.json", "lists/reading/tasks.json", "files/j1/_assets/a.txt"} {
		if !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Tasks(layouttest.Space("journal")), f)) {
			t.Errorf("not in the made space: %s", f)
		}
	}
	if spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "_tasks/files/j1"))) {
		t.Error("the task's file is left behind")
	}
	j1 := spaceTask(t, wk, space, "j1")
	if j1 == nil || len(j1.Comments) != 1 || !slices.ContainsFunc(j1.History, func(h taskspkg.HistoryEntry) bool { return h.Event == "shared" && h.By == "alice" }) {
		t.Fatalf("j1 in the made space: %+v", j1)
	}
	if j0 := spaceTask(t, wk, space, "j0"); j0 == nil || j0.List != "todo" {
		t.Errorf("the archived task: %+v", j0)
	}
	for _, ref := range []string{"journal/todo", "journal/reading"} {
		if _, ok := wk.TaskLists(bob)[ref]; !ok {
			t.Errorf("bob doesn't see %s", ref)
		}
	}
	if !wk.CanSeeTask(bob, j1) || wk.PrivateSpaceTitle(alice, "journal") != "" {
		t.Error("bob doesn't see j1, or the private space is left")
	}
	if text := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("journal", "day.md"))); !strings.Contains(text, "[[tasks: list=todo]]") {
		t.Errorf("the moved page: %s", text)
	}
	if text := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Own("alice", "plans.md"))); !strings.Contains(text, "[[tasks: list=journal/todo]]") {
		t.Errorf("alice's own page: %s", text)
	}
}

// A yes to the question asked before a task came into one of the lists
// asks again, and nothing is written.
func TestSharePrivateAsksAgainWhenItsListsChanged(t *testing.T) {
	wk := journalToShare(t)
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		ask = askShare(t, ph, wk)
	})
	dir := wk.TaskFiles.Dir(journalOwner)
	j3 := &access.Task{ID: "j3", Title: "a book", List: "reading", CreatedAt: "2026-01-01T10:00:00"}
	j4 := &access.Task{ID: "j4", Title: "another", List: "reading", CreatedAt: "2026-01-01T10:00:00"}
	spacesTasksByHand(t, wk, filepath.Join(dir, "lists/reading/tasks.json"), []*access.Task{j3, j4}...)
	again := (*shared.AskError)(nil)
	if err := shareYes(wk, ask.Digest()); !errors.As(err, &again) || !strings.Contains(again.Text(), "4 tasks") {
		t.Fatalf("not asked again: %v", err)
	}
	if wk.SpaceNameTaken("journal") || wk.PrivateSpaceTitle(access.AsUser("alice"), "journal") == "" {
		t.Error("written on a stale yes")
	}
}

// What the journal's task folder holds that can't be read, or that no
// list would carry, refuses Share… before anything is written: an
// unreadable registry (named), her own task file unreadable (which each
// list's move reads), its lists/ a link, a task in no list, a list
// folder its registry doesn't name.
func TestSharePrivateRefusesTaskFilesItCantCarry(t *testing.T) {
	dir := func(wk *spacesTestWiki) string { return wk.TaskFiles.Dir(journalOwner) }
	for name, spoil := range map[string]func(t *testing.T, wk *spacesTestWiki) string{
		"unreadable registry": func(t *testing.T, wk *spacesTestWiki) string {
			spacesOnDiskOnly(t, "a file or folder whose mode keeps it from being read")
			unreadable(t, filepath.Join(dir(wk), "lists.json"))
			return "lists.json can't be read"
		},
		"a task in no list": func(t *testing.T, wk *spacesTestWiki) string {
			spacesWriteTasks(t, wk, journalOwner, &access.Task{ID: "j9", Title: "loose", CreatedAt: "2026-01-01T10:00:00"})
			return "1 task in no list"
		},
		"her own task file unreadable": func(t *testing.T, wk *spacesTestWiki) string {
			spacesOnDiskOnly(t, "a file or folder whose mode keeps it from being read")
			writeFiles(t, wk, map[string]string{layouttest.TasksFile(layouttest.Own("alice")): "{"})
			return "Nothing was done to Journal: ~/alice/home/_tasks/ can't be read"
		},
		"its lists folder a link": func(t *testing.T, wk *spacesTestWiki) string {
			spacesOnDiskOnly(t, "a link in a task folder")
			away := filepath.Join(t.TempDir(), "lists")
			if err := os.Rename(filepath.Join(dir(wk), "lists"), away); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(away, filepath.Join(dir(wk), "lists")); err != nil {
				t.Fatal(err)
			}
			return "_tasks/lists/ can't be read"
		},
		"a list folder without its entry": func(t *testing.T, wk *spacesTestWiki) string {
			spacesOnDiskOnly(t, "a stray file in a task folder's lists/, which the store's rules refuse")
			if err := os.MkdirAll(filepath.Join(dir(wk), "lists/stray"), 0o777); err != nil {
				t.Fatal(err)
			}
			// One that holds something, as git keeps folders.
			if err := os.WriteFile(filepath.Join(dir(wk), "lists/stray/note.md"), nil, 0o666); err != nil {
				t.Fatal(err)
			}
			return "a list folder stray"
		},
	} {
		t.Run(name, func(t *testing.T) {
			wk := journalToShare(t)
			want := spoil(t, wk)
			var err error
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				_, err = wk.SharePrivateOp(ph, access.AsUser("alice"), "journal", "journal", "", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, "")
			})
			if err == nil || errors.As(err, new(*shared.AskError)) || !strings.Contains(err.Error(), want) {
				t.Fatalf("not refused with %q: %v", want, err)
			}
			if wk.SpaceNameTaken("journal") || !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "day.md"))) {
				t.Error("something written")
			}
		})
	}
}

// stopBeforeLists: listCarrying set to stop for the test, before the
// first list's move.
func stopBeforeLists(t *testing.T, stop func()) {
	once := sync.OnceFunc(stop)
	listCarrying = func(string) { once() }
	t.Cleanup(func() { listCarrying = nil })
}

// A stop once the pages are in the made space (here alice's own task file
// can't be read from then on, which every list's move reads): the journal
// keeps its lists, which alice alone reaches and bob doesn't, and its
// file; the error says the pages moved, which lists are left and what to
// do. The first list's move re-pointed the moved page's plain name before
// it stopped, so the page names the made space's list, none until Make
// shared…. Make shared… of each list with the made space then carries it
// (listShareAsked takes a private space's list).
func TestSharePrivateStoppedAfterThePagesLeavesTheListsHers(t *testing.T) {
	wk := journalToShare(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		ask = askShare(t, ph, wk)
	})
	own := wk.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))
	stopBeforeLists(t, func() { writeFiles(t, wk, map[string]string{layouttest.TasksFile(layouttest.Own("alice")): "{"}) })
	err := shareYes(wk, ask.Digest())
	if err == nil || !strings.Contains(err.Error(), "The pages are in Journal, but the private space of that name still holds task lists #todo, #reading (2 open tasks)") {
		t.Fatalf("the stop: %v", err)
	}
	if text := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("journal", "day.md"))); !strings.Contains(text, "[[tasks: list=todo]]") {
		t.Errorf("the moved page after the stop: %s", text)
	}
	if !wk.CanSee(bob, layouttest.Space("journal", "day")) {
		t.Fatal("the pages didn't move")
	}
	if wk.PrivateSpaceTitle(alice, "journal") == "" {
		t.Error("the private space's file went with its lists left")
	}
	for _, n := range []string{"todo", "reading"} {
		if _, ok := wk.TaskLists(alice)["private/journal/"+n]; !ok {
			t.Errorf("alice lost %s", n)
		}
		if _, ok := wk.TaskLists(bob)["journal/"+n]; ok {
			t.Errorf("bob sees %s", n)
		}
	}
	if j1 := spaceTask(t, wk, journalOwner, "j1"); j1 == nil || wk.CanSeeTask(bob, j1) {
		t.Errorf("j1: %+v", j1)
	}
	spacesGoneByHand(t, wk, spacesRelOf(t, wk, own))
	ph := sharedtest.HoldPages(t, wk)
	err = wk.CheckShareList(alice, "private/journal/todo", "journal")
	again := (*shared.AskError)(nil)
	if !errors.As(err, &again) {
		t.Fatalf("Make shared… of the journal's list: %v", err)
	}
	if _, err := wk.ShareListOp(ph, alice, "private/journal/todo", "journal", again.Digest(), ""); err != nil {
		t.Fatalf("Make shared…: %v", err)
	}
	if _, ok := wk.TaskLists(bob)["journal/todo"]; !ok {
		t.Error("bob doesn't see the list made shared")
	}
}

// The journal's past stays alice's: after Share…, bob's Changes say the
// list's move as they say a personal list's Make shared… with the space
// (Change tasks: the commit wrote alice's files too), and nothing of the
// commits made while the list was hers (its old name, its task made
// there).
func TestSharePrivateShowsTheListsPastAsMakeSharedDoes(t *testing.T) {
	t.Parallel()
	wk := spacesImportOpWiki(t)
	alice := access.AsUser("alice")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "Journal"); err != nil {
			t.Fatal(err)
		}
	})
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.CreateListOp(ph, alice, "hideout", true, false, "journal", ""); err != nil {
			t.Fatal(err)
		}
	})
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		spacesNewTestTask(ph, t, wk, "alice", "Hidden plan", false, "list", "private/journal/hideout")
	})
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.RenameListOp(ph, alice, "private/journal/hideout", "todo", "")
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, wk, map[string]string{layouttest.Private("alice", "journal", "day.md"): "# Day\n"})
	if err := spacesCommitAs(t, wk, "alice", "Add day", filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "day.md"))); err != nil {
		t.Fatal(err)
	}
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) { ask = askShare(t, ph, wk) })
	if err := shareYes(wk, ask.Digest()); err != nil {
		t.Fatal(err)
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		spacesMustList(ph, t, wk, "alice", "errands", true)
	})
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.CheckShareList(alice, "private/errands", "journal")
		if _, err = wk.ShareListOp(ph, alice, "private/errands", "journal", spacesAskDigest(t, err), ""); err != nil {
			t.Fatal(err)
		}
	})
	said := spacesChangesSay(wk, "bob")
	if strings.Count(said, "Change tasks") != 2 || strings.Contains(said, "hideout") || strings.Contains(said, "Hidden") {
		t.Errorf("bob's Changes:\n%s", said)
	}
}

// While Share… runs, as the route runs it, bob reads again and again: he
// sees the journal's lists in the made space with all their tasks once he
// sees the space, and none of them before.
func TestSharePrivateListsAreSeenWholeOrNotAtAll(t *testing.T) {
	wk := journalToShare(t)
	bob := access.AsUser("bob")
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		ask = askShare(t, ph, wk)
	})
	done, seen := make(chan struct{}), make(chan string, 1)
	go func() {
		defer close(seen)
		for {
			wk.BeginRequest()
			wk.ReloadSettings()
			lists := wk.TaskLists(bob)
			_, todo := lists["journal/todo"]
			_, reading := lists["journal/reading"]
			if in := wk.Sees(wk.PlaceOf(layouttest.Space("journal", "x")), bob); todo != in || reading != in {
				select {
				case seen <- "bob sees the space " + map[bool]string{true: "without", false: "not, but"}[in] + " its lists":
				default:
				}
			}
			wk.EndRequest()
			select {
			case <-done:
				return
			default:
			}
		}
	}()
	wk.BeginRequest()
	err := shareYes(wk, ask.Digest())
	wk.EndRequest()
	close(done)
	if msg, ok := <-seen; ok {
		t.Error(msg)
	}
	if _, ok := wk.TaskLists(bob)["journal/todo"]; err != nil || !ok {
		t.Fatalf("not shared: %v", err)
	}
}

// A task alice (or her assistant) adds to a list after the yes, before its
// move: that list stays hers with it, named as left, the task unseen by
// bob, the file kept.
func TestSharePrivateKeepsAListWhoseTasksChangedAfterTheYes(t *testing.T) {
	wk := journalToShare(t)
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		ask = askShare(t, ph, wk)
	})
	stopBeforeLists(t, func() {
		j3 := &access.Task{ID: "j3", Title: "a book", List: "reading", CreatedAt: "2026-01-01T10:00:00"}
		j5 := &access.Task{ID: "j5", Title: "unasked", List: "reading", CreatedAt: "2026-01-01T10:00:00"}
		spacesTasksByHand(t, wk, filepath.Join(wk.TaskFiles.Dir(journalOwner), "lists/reading/tasks.json"), []*access.Task{j3, j5}...)
	})
	err := shareYes(wk, ask.Digest())
	if err == nil || !strings.Contains(err.Error(), "#reading") || !strings.Contains(err.Error(), "Why it stopped: #reading has changed since you said yes") {
		t.Fatalf("the stop: %v", err)
	}
	if j5 := spaceTask(t, wk, journalOwner, "j5"); j5 == nil || wk.CanSeeTask(access.AsUser("bob"), j5) {
		t.Errorf("j5: %+v", j5)
	}
	if wk.PrivateSpaceTitle(access.AsUser("alice"), "journal") == "" {
		t.Error("the private space's file went with a list left")
	}
}

// A list whose tasks aren't stored in id order (reading: open j9, then
// j3) is shared whole, as todo is (open j1, closed j0).
func TestSharePrivateCarriesAListWhoseTasksArentInIdOrder(t *testing.T) {
	wk := journalToShare(t)
	j9 := &access.Task{ID: "j9", Title: "another book", List: "reading", CreatedAt: "2026-01-01T10:00:00"}
	j3 := &access.Task{ID: "j3", Title: "a book", List: "reading", CreatedAt: "2026-01-01T10:00:00"}
	spacesTasksByHand(t, wk, filepath.Join(wk.TaskFiles.Dir(journalOwner), "lists/reading/tasks.json"), []*access.Task{j9, j3}...)
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) { ask = askShare(t, ph, wk) })
	if err := shareYes(wk, ask.Digest()); err != nil {
		t.Fatalf("not shared: %v", err)
	}
	if j9 := spaceTask(t, wk, taskmodel.SpaceOwner("journal"), "j9"); j9 == nil {
		t.Error("j9 isn't in the made space")
	}
}

// A journal's task folder that can't be read once the pages moved (its
// registry spoilt) keeps the file, said as it is: the pages are in the
// made space, not "nothing was done".
func TestSharePrivateSaysThePagesMovedWhenItsTasksCantBeReadAfter(t *testing.T) {
	wk := journalToShare(t)
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		ask = askShare(t, ph, wk)
	})
	stopBeforeLists(t, func() {
		writeFiles(t, wk, map[string]string{layouttest.Private("alice", "journal", "_tasks/lists.json"): "{"})
	})
	err := shareYes(wk, ask.Digest())
	if err == nil || !strings.Contains(err.Error(), "The pages are in Journal, but ~/alice/journal/_tasks/lists.json can't be read") {
		t.Fatalf("the stop: %v", err)
	}
	if wk.PrivateSpaceTitle(access.AsUser("alice"), "journal") == "" {
		t.Error("the private space's file went")
	}
}

// A journal without lists is shared though alice's own task file can't
// be read: no list's move reads it.
func TestSharePrivateWithoutListsDoesntReadHerOtherTasks(t *testing.T) {
	wk := sharedJournal(t)
	writeFiles(t, wk, map[string]string{layouttest.TasksFile(layouttest.Own("alice")): "{"})
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) { ask = askShare(t, ph, wk) })
	if err := shareYes(wk, ask.Digest()); err != nil {
		t.Fatalf("not shared: %v", err)
	}
}
