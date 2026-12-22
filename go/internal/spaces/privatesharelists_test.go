package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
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

// shareStopped: Share… of askShare's with the yes, stopped once it
// reached stage, spoil done there first (nil: nothing); its error, which
// is the stop's own where spoil is nil.
func shareStopped(t *testing.T, wk *spacesTestWiki, stage string, spoil func()) error {
	t.Helper()
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) { ask = askShare(t, ph, wk) })
	stop := errors.New("stopped by the test")
	spaceMoving = func(at string) error {
		switch {
		case at != stage:
			return nil
		case spoil != nil:
			spoil()
			return nil
		}
		return stop
	}
	defer func() { spaceMoving = nil }()
	err := shareYes(wk, ask.Digest())
	if err == nil || spoil == nil && !errors.Is(err, stop) {
		t.Fatalf("not stopped at %s: %v", stage, err)
	}
	return err
}

// shareTaskFile: where journalToShare has each task, in _tasks/.
var shareTaskFile = map[string]string{"j1": "lists/todo/tasks.json", "j0": "lists/todo/closed-2025-01.json", "j3": "lists/reading/tasks.json"}

// shareFinished: the start finishes the Share… left open, and the
// journal is shared whole: its page, both lists alice's, their three
// tasks shared by her with the comment and the file, seen by bob, and
// nothing of it private any more.
func shareFinished(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	alice, bob, journal := access.AsUser("alice"), access.AsUser("bob"), taskmodel.SpaceOwner("journal")
	wk.WithPagesLocked(wk.FinishSpaceMove)
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Fatalf("the start left it open: %+v, %v", open, err)
	}
	if !wk.CanSee(bob, layouttest.Space("journal", "day")) || wk.PrivateSpaceTitle(alice, "journal") != "" {
		t.Error("not shared after the start")
	}
	reg, err := wk.TaskFiles.ReadListsStrict(journal)
	if err != nil || len(reg.Lists) != 2 {
		t.Fatalf("the journal's lists: %+v, %v", reg, err)
	}
	for _, l := range reg.Lists {
		if !slices.Equal(l.Owners(), []string{"alice"}) {
			t.Errorf("%s's owners: %v", l.Name, l.Owners())
		}
		if _, ok := wk.TaskLists(bob)["journal/"+l.Name]; !ok {
			t.Errorf("bob doesn't see %s", l.Name)
		}
	}
	for _, id := range []string{"j1", "j0", "j3"} {
		task := spaceTask(t, wk, journal, id)
		if task == nil || !wk.CanSeeTask(bob, task) {
			t.Errorf("%s after the start: %+v", id, task)
		} else if shares := slices.IndexFunc(task.History, func(e taskspkg.HistoryEntry) bool { return e.Event == "shared" && e.By == "alice" }); shares < 0 {
			t.Errorf("%s isn't shared by alice: %+v", id, task.History)
		} else if id == "j1" && (len(task.Comments) != 1 || task.Comments[0].Text != "a note") {
			t.Errorf("j1's comments: %+v", task.Comments)
		}
	}
	if got := spacesTextOf(t, wk, layouttest.Space("journal", "_tasks/files/j1/_assets/a.txt")); got != "attached" {
		t.Errorf("j1's file: %q", got)
	}
}

// Share… with lists stopped at any of its stages loses none of them, and
// the next start finishes it. Until the settings with the made space in
// are in effect (at "files" they aren't yet) bob sees no page, list or
// task of the journal's; from then on he sees what the yes said he would.
func TestSharePrivateStoppedAfterThePagesLeavesTheListsHers(t *testing.T) {
	spacesOnDiskOnly(t, "a space's folder renamed with its repository")
	for _, stage := range []string{store.SpaceStageFiles, store.SpaceStageRenamed, store.SpaceStageOwn} {
		t.Run(stage, func(t *testing.T) {
			wk := journalToShare(t)
			bob := access.AsUser("bob")
			shareStopped(t, wk, stage, nil)
			in := stage != store.SpaceStageFiles
			if wk.CanSee(bob, layouttest.Space("journal", "day")) != in {
				t.Errorf("bob sees the page: %v, want %v", !in, in)
			}
			for _, n := range []string{"todo", "reading"} {
				if _, ok := wk.TaskLists(bob)["journal/"+n]; ok != in {
					t.Errorf("bob sees %s: %v, want %v", n, ok, in)
				}
			}
			for _, id := range []string{"j1", "j0", "j3"} {
				if file := shareTaskFile[id]; !strings.Contains(spacesTextOf(t, wk, layouttest.Tasks(layouttest.Space("journal"), file)), `"`+id+`"`) {
					t.Errorf("%s is lost", id)
				}
			}
			for _, task := range wk.TaskFiles.All(bob) {
				if !in && strings.HasPrefix(task.ID, "j") {
					t.Errorf("bob sees the task %s", task.ID)
				}
			}
			shareFinished(t, wk)
		})
	}
}

// Share…'s question says that the journal's earlier versions go along,
// and they do: bob's Changes then tell its past, a list's old name among
// it, as alice wrote it. A personal list of hers made shared with the
// space after brings none of its past: bob is told that it was shared,
// never of what it held before (its task, its making).
// In the SQLite store the past stays at the old place, alice's alone, and
// the question says so (docs/spec/spaces.md, "The past stays at the old
// place"): bob reads of the move on, and of nothing before it.
func TestSharePrivateShowsTheListsPastAsMakeSharedDoes(t *testing.T) {
	t.Parallel()
	wk := spacesImportOpWiki(t)
	alice := access.AsUser("alice")
	do := func(op func(ph shared.PagesHeld) error) {
		t.Helper()
		var err error
		wk.WithPagesLocked(func(ph shared.PagesHeld) { err = op(ph) })
		if err != nil {
			t.Fatal(err)
		}
	}
	do(func(ph shared.PagesHeld) error {
		_, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "Journal")
		return err
	})
	do(func(ph shared.PagesHeld) error {
		_, err := wk.CreateListOp(ph, alice, "hideout", true, false, "journal", "")
		return err
	})
	do(func(ph shared.PagesHeld) error {
		spacesNewTestTask(ph, t, wk, "alice", "Hidden plan", false, "list", "private/journal/hideout")
		_, err := wk.RenameListOp(ph, alice, "private/journal/hideout", "todo", "")
		return err
	})
	writeFiles(t, wk, map[string]string{layouttest.Private("alice", "journal", "day.md"): "# Day\n"})
	if err := spacesCommitAs(t, wk, "alice", "Add day", filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "day.md"))); err != nil {
		t.Fatal(err)
	}
	if said := spacesChangesSay(wk, "bob"); strings.Contains(said, "hideout") || strings.Contains(said, "Add day") {
		t.Fatalf("bob's Changes before Share…:\n%s", said)
	}
	var ask *shared.AskError
	do(func(ph shared.PagesHeld) error { ask = askShare(t, ph, wk); return nil })
	past := "earlier versions and Deleted Pages go along"
	if store.OpenerInUse() != nil {
		past = "earlier versions stay with"
	}
	if !strings.Contains(ask.Text(), past) {
		t.Errorf("the question doesn't say %q: %s", past, ask.Text())
	}
	if err := shareYes(wk, ask.Digest()); err != nil {
		t.Fatal(err)
	}
	do(func(ph shared.PagesHeld) error {
		spacesMustList(ph, t, wk, "alice", "errands", true)
		spacesNewTestTask(ph, t, wk, "alice", "Secret errand", false, "list", "private/errands")
		return nil
	})
	do(func(ph shared.PagesHeld) error {
		_, err := wk.ShareListOp(ph, alice, "private/errands", "journal", spacesAskDigest(t, wk.CheckShareList(alice, "private/errands", "journal")), "")
		return err
	})
	want := "Share list #errands with the group journal\nShare this space\nAdd day\nRename list #hideout to #todo\nCreate task\nCreate list #hideout"
	if store.OpenerInUse() != nil {
		// One version writes both places there, hers too: said in Zonewiki's words.
		want = "Change tasks\nShare this space\nMoved in from another space; Change tasks\nBy hand"
	}
	if said := spacesChangesSay(wk, "bob"); said != want {
		t.Errorf("bob's Changes:\n%s\nwant\n%s", said, want)
	}
	if said := spacesChangesSay(wk, "alice"); !strings.Contains(said, "Rename list #hideout to #todo") || !strings.Contains(said, "Create list #hideout") {
		t.Errorf("alice's Changes lost the journal's past:\n%s", said)
	}
}

// The yes is to the tasks asked, not to their number: a list whose task
// was taken away and another put there since, the question's words the
// same, is asked again, nothing shared.
func TestSharePrivateAsksAgainForAnotherTaskInItsPlace(t *testing.T) {
	wk := journalToShare(t)
	var ask, again *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) { ask = askShare(t, ph, wk) })
	j5 := &access.Task{ID: "j5", Title: "unasked", List: "reading", CreatedAt: "2026-01-01T10:00:00"}
	spacesTasksByHand(t, wk, filepath.Join(wk.TaskFiles.Dir(journalOwner), "lists/reading/tasks.json"), j5)
	if err := shareYes(wk, ask.Digest()); !errors.As(err, &again) || again.Text() != ask.Text() {
		t.Errorf("the yes to j3 shared j5: %v", err)
	}
	if wk.PrivateSpaceTitle(access.AsUser("alice"), "journal") == "" || wk.CanSeeTask(access.AsUser("bob"), spaceTask(t, wk, journalOwner, "j5")) {
		t.Error("shared, or bob sees j5")
	}
}

// While Share… runs, as the route runs it, bob reads again and again: he
// sees none of the journal's lists while he doesn't see the space, and all
// of them once he does. His own look may straddle the settings' swap, the
// lists read before it and the place after (SwapSpacesNow swaps while
// requests run): the space without its lists is then asked once more in the
// same request, the settings read again, which waits for the move's locks.
func TestSharePrivateListsAreSeenWholeOrNotAtAll(t *testing.T) {
	wk := journalToShare(t)
	bob := access.AsUser("bob")
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		ask = askShare(t, ph, wk)
	})
	look := func() (in, some, all bool) {
		wk.ReloadSettings()
		lists := wk.TaskLists(bob)
		_, todo := lists["journal/todo"]
		_, reading := lists["journal/reading"]
		return wk.Sees(wk.PlaceOf(layouttest.Space("journal", "x")), bob), todo || reading, todo && reading
	}
	done, seen := make(chan struct{}), make(chan string, 1)
	go func() {
		defer close(seen)
		for {
			wk.BeginRequest()
			said := ""
			in, some, all := look()
			if some && !in {
				said = "bob sees lists of a space he doesn't see"
			} else if in && !all {
				if in, _, all = look(); !in || !all {
					said = "bob sees the space without its lists, asked again too"
				}
			}
			if said != "" {
				select {
				case seen <- said:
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

// A task alice (or her assistant) adds to a list after the yes, while
// Share… commits what is pending and before its locks, is not shown to
// bob unasked: Share… is refused, the journal hers with the task in it.
func TestSharePrivateKeepsAListWhoseTasksChangedAfterTheYes(t *testing.T) {
	spacesOnDiskOnly(t, "a space's folder renamed with its repository")
	wk := journalToShare(t)
	endFilesCommitted(t, wk)
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) { ask = askShare(t, ph, wk) })
	added := false
	was := wk.Content.Steps
	t.Cleanup(func() { wk.Content.Steps = was })
	spacesByHand(t, wk, layouttest.Private("alice", "journal", "day.md"), "# Day, edited\n")
	wk.Content.Steps = func(store.Step, store.Landing) error {
		if !added {
			added = true
			j3 := &access.Task{ID: "j3", Title: "a book", List: "reading", CreatedAt: "2026-01-01T10:00:00"}
			j5 := &access.Task{ID: "j5", Title: "unasked", List: "reading", CreatedAt: "2026-01-01T10:00:00"}
			spacesTasksByHand(t, wk, filepath.Join(wk.TaskFiles.Dir(journalOwner), "lists/reading/tasks.json"), j3, j5)
		}
		return nil
	}
	err := shareYes(wk, ask.Digest())
	if !added {
		t.Fatalf("nothing landed before the move: %v", err)
	}
	if err == nil {
		t.Error("shared with a task the question didn't count")
	}
	if j5 := spaceTask(t, wk, taskmodel.SpaceOwner("journal"), "j5"); j5 != nil && wk.CanSeeTask(access.AsUser("bob"), j5) {
		t.Errorf("bob sees the task added after the yes: %+v", j5)
	}
	if wk.PrivateSpaceTitle(access.AsUser("alice"), "journal") == "" {
		t.Error("the private space went")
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

// A journal's registry that can't be read once its folder is renamed
// stops Share… there: the registry stays as it lies, never written from
// an empty read, the move is kept open, and once the file is mended the
// next start finishes it.
func TestSharePrivateSaysThePagesMovedWhenItsTasksCantBeReadAfter(t *testing.T) {
	spacesOnDiskOnly(t, "a space's folder renamed with its repository")
	wk := journalToShare(t)
	lists := layouttest.Space("journal", "_tasks/lists.json")
	good := ""
	err := shareStopped(t, wk, store.SpaceStageRenamed, func() {
		good = spacesTextOf(t, wk, lists)
		spacesByHand(t, wk, lists, "{")
	})
	if strings.Contains(err.Error(), "Nothing was") {
		t.Errorf("said as if nothing moved: %v", err)
	}
	if open, oerr := wk.OpenSpaceIntents(); oerr != nil || len(open) != 1 || open[0].Stage != store.SpaceStageRenamed {
		t.Fatalf("after the stop: %+v, %v", open, oerr)
	}
	if got := spacesTextOf(t, wk, lists); got != "{" || good == "" {
		t.Errorf("the registry that can't be read was written: %q", got)
	}
	spacesByHand(t, wk, lists, good)
	shareFinished(t, wk)
}

// A journal without lists is shared though alice's own task file can't
// be read: only the links in it aren't followed, which the answer says
// (pages.LinksLeft) and the next start does once it can be read.
func TestSharePrivateWithoutListsDoesntReadHerOtherTasks(t *testing.T) {
	wk := sharedJournal(t)
	own := layouttest.TasksFile(layouttest.Own("alice"))
	writeFiles(t, wk, map[string]string{own: "{"})
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) { ask = askShare(t, ph, wk) })
	err := shareYes(wk, ask.Digest())
	if _, linksOnly := err.(*pages.LinksLeft); !linksOnly {
		t.Fatalf("shared, her links left: %v", err)
	}
	if !wk.CanSee(access.AsUser("bob"), layouttest.Space("journal", "day")) || spacesTextOf(t, wk, own) != "{" {
		t.Error("not shared, or her task file written")
	}
	spacesByHand(t, wk, own, `[{"id":"a1","title":"read [[/~/alice/journal/day]]","list":""}]`)
	wk.WithPagesLocked(wk.FinishSpaceMove)
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("the start left it open: %+v, %v", open, err)
	}
	if got := spacesTextOf(t, wk, own); !strings.Contains(got, "[[/journal/day]]") {
		t.Errorf("her task after the start: %s", got)
	}
}
