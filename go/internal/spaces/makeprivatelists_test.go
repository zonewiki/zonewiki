package spaces

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/tasksyntax"

	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

var shedOwner, shedPrivate = taskmodel.SpaceOwner("shed"), taskmodel.PrivateSpaceOwner("alice", "shed")

// shedWithLists: makePrivateWiki with alice's personal list todo and the
// space shed's lists todo, later and general, its plan page showing todo
// by its plain name; s1 in todo assigned to bob, followed by bob and
// carol, s2 in later, s3 in general, s4 closed in todo.
func shedWithLists(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := makePrivateWiki(t)
	spacesPathByHand(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("shed", "plan.md")), "# Plan\n\n[[tasks: list=todo]]\n", 0o666)
	alice := access.AsUser("alice")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		spacesMustList(ph, t, wk, "alice", "todo", true)
		for _, l := range []string{"todo", "later"} {
			if _, err := wk.CreateListOp(ph, alice, l, false, false, "shed", ""); err != nil {
				t.Fatal(err)
			}
		}
	})
	wk.TaskFiles.Lock()
	path, err := wk.EnsureGeneralLocked(shedOwner)
	if err == nil && path != "" { // pending till it lands
		err = wk.TaskFiles.CommitFilesLocked(access.Asker{}, "Set up lists", false, path)
	}
	wk.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	spacesWriteTasks(t, wk, shedOwner,
		&access.Task{ID: "s1", Title: "dig", List: "todo", Owner: shedOwner, Assignee: "bob", Followers: []string{"bob", "carol"}},
		&access.Task{ID: "s2", Title: "paint", List: "later", Owner: shedOwner},
		&access.Task{ID: "s3", Title: "sweep", List: "general", Owner: shedOwner})
	spacesPathByHand(t, wk, wk.TaskFiles.Dir(shedOwner)+"/closed.json", `[{"id":"s4","title":"plant","list":"todo","assignee":"bob","done":true,"closed_at":"2026-12-01T10:00:00"}]`, 0o600)
	return wk
}

// makePrivateLeftover: a file name in dir (made with its parents), as a
// removed private space may have left in its task folder.
func makePrivateLeftover(t *testing.T, wk *spacesTestWiki, dir, name string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		spacesPathByHand(t, wk, filepath.Join(dir, name), "left\n", 0o600)
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("left\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// shedTasks: the tasks of owner by id, open and closed.
func shedTasks(t *testing.T, wk *spacesTestWiki, owner access.Owner) map[string]*access.Task {
	t.Helper()
	open, closed, err := wk.TaskFiles.OwnerTasksStrict(owner)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]*access.Task{}
	for _, task := range slices.Concat(open, closed) {
		byID[task.ID] = task
	}
	return byID
}

// Make private of a space with lists asks naming them, counting their
// tasks and saying who is assigned and follows is taken off; then the
// lists are the private space's (general a plain list of it), their tasks
// with no assignee or followers and no shared line, the made space ended
// with nothing left in its task folder, bob seeing none of them, and the
// plan page's plain todo showing the moved list, not alice's own.
func TestMakePrivateCarriesTheListsWithoutAssigneesOrFollowers(t *testing.T) {
	wk := shedWithLists(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.MakePrivateOp(ph, alice, "shed", ""); !errors.As(err, &ask) ||
			!strings.Contains(ask.Text(), "#general, #later, #todo") || !strings.Contains(ask.Text(), "4 tasks") || !strings.Contains(ask.Text(), "assigned") {
			t.Fatalf("the question: %v", err)
		}
	})
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
		t.Fatal(err)
	}
	if got := wk.TaskFiles.Dir(shedPrivate); got != filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "shed", "_tasks")) {
		t.Fatalf("the private space's task folder: %s", got)
	}
	tasks := shedTasks(t, wk, shedPrivate)
	if len(tasks) != 4 {
		t.Fatalf("moved: %v", tasks)
	}
	for id, task := range tasks {
		if task.Assignee != "" || len(task.Followers) > 0 {
			t.Errorf("%s keeps %q %v", id, task.Assignee, task.Followers)
		}
		for _, h := range task.History {
			if h.Event == "shared" || h.Event == "assigned" {
				t.Errorf("%s: %+v", id, h)
			}
		}
	}
	lists := wk.TaskLists(alice)
	for _, n := range []string{"todo", "later", "general"} {
		if l, ok := lists["private/shed/"+n]; !ok || l.Owner != shedPrivate {
			t.Errorf("%s isn't the private space's: %+v", n, l)
		}
	}
	if held, err := wk.OwnerHolds(shedOwner); err != nil || held.Any() {
		t.Errorf("left in the made space: %+v %v", held, err)
	}
	if sp, _ := wk.Space("shed"); !sp.Ended || !sp.EndedPrivate {
		t.Errorf("the made space: %+v", sp)
	}
	for _, task := range wk.TaskFiles.All(bob) {
		if strings.HasPrefix(task.ID, "s") {
			t.Errorf("bob sees %s", task.ID)
		}
	}
	if wk.CanSeeTask(bob, tasks["s1"]) {
		t.Error("bob sees s1")
	}
	for ref, l := range wk.TaskLists(bob) {
		if l.Owner == shedOwner || l.Owner == shedPrivate {
			t.Errorf("bob has the list %s", ref)
		}
	}
	plan := layouttest.Private("alice", "shed", "plan")
	if l, ok := wk.ListOnPage("todo", plan, lists); !ok || l.Owner != shedPrivate {
		t.Errorf("the plan's todo shows %+v %v", l, ok)
	}
	if text, _ := spacesPageText(t, wk, plan); !strings.Contains(text, "[[tasks: list=todo]]") {
		t.Errorf("the plan: %s", text)
	}
}

// What would stop a list's move refuses before anything moves: a task
// file or registry that can't be read (named), the space's or one of
// alice's own that the move reads, a list folder its registry
// doesn't name, a task in no list, and a list of the same name kept in the
// private space's folder from a Remove.
func TestMakePrivateRefusesWhatWouldStopAListsMove(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, wk *spacesTestWiki){
		"lists.json unreadable": func(t *testing.T, wk *spacesTestWiki) {
			spacesOnDiskOnly(t, "a file whose mode keeps it from being read")
			unreadable(t, wk.TaskFiles.ListsPath(shedOwner))
		},
		"tasks.json unreadable": func(t *testing.T, wk *spacesTestWiki) {
			spacesOnDiskOnly(t, "a file whose mode keeps it from being read")
			// Written past the store, so its parse of the file as it was isn't taken for it.
			p := wk.TaskFiles.OpenPath(shedOwner)
			if err := os.WriteFile(p, []byte(spacesFileText(t, wk, p)+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			unreadable(t, p)
		},
		"her own tasks unreadable": func(t *testing.T, wk *spacesTestWiki) {
			spacesOnDiskOnly(t, "a file whose mode keeps it from being read")
			p := wk.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))
			if err := os.WriteFile(p, []byte(`[{"id":"a1","title":"mine","list":"todo"}]`), 0o600); err != nil {
				t.Fatal(err)
			}
			unreadable(t, p)
		},
		"a list folder": func(t *testing.T, wk *spacesTestWiki) { // one that holds something, as git keeps folders
			spacesOnDiskOnly(t, "a stray file in a task folder, which the store's rules refuse")
			makePrivateLeftover(t, wk, filepath.Join(wk.TaskFiles.Dir(shedOwner), "lists", "stray"), "note.md")
		},
		"a task in no list": func(t *testing.T, wk *spacesTestWiki) {
			spacesWriteTasks(t, wk, shedOwner, &access.Task{ID: "s1", Title: "dig", List: "todo", Owner: shedOwner}, &access.Task{ID: "s9", Title: "lost", Owner: shedOwner})
		},
		"a kept list of the name": func(t *testing.T, wk *spacesTestWiki) {
			reg := &taskfiles.Registry{Lists: []*taskfiles.List{{Name: "later", Owner: shedPrivate}}}
			if _, err := pendingListsLanded(wk.TaskFiles, shedPrivate, reg); err != nil {
				t.Fatal(err)
			}
		},
		// What a private space of the name she removed left in its folder,
		// which a list's move would fail on or merge with after the pages moved.
		"her removed space's tasks.json unreadable": func(t *testing.T, wk *spacesTestWiki) {
			spacesOnDiskOnly(t, "a file whose mode keeps it from being read")
			p := wk.TaskFiles.OpenPath(shedPrivate) // written past the store, which would take its parse for it
			makePrivateLeftover(t, wk, filepath.Dir(p), filepath.Base(p))
			unreadable(t, p)
		},
		"her removed space's file lists/todo": func(t *testing.T, wk *spacesTestWiki) {
			spacesOnDiskOnly(t, "a stray file in a task folder, which the store's rules refuse")
			makePrivateLeftover(t, wk, filepath.Join(wk.TaskFiles.Dir(shedPrivate), "lists"), "todo")
		},
		"her removed space's folder lists/todo": func(t *testing.T, wk *spacesTestWiki) {
			spacesOnDiskOnly(t, "a stray file in a task folder, which the store's rules refuse")
			makePrivateLeftover(t, wk, filepath.Join(wk.TaskFiles.Dir(shedPrivate), "lists", "todo"), "note.md")
		},
	} {
		t.Run(name, func(t *testing.T) {
			wk := shedWithLists(t)
			alice := access.AsUser("alice")
			yes := wk.MakePrivateYes(alice, "shed")
			spoil(t, wk)
			registries := func() string { // "" for one that can't be read
				made, _ := spacesReadFile(t, wk, wk.TaskFiles.ListsPath(shedOwner))
				kept, _ := spacesReadFile(t, wk, wk.TaskFiles.ListsPath(shedPrivate))
				return string(made) + "\n" + string(kept)
			}
			head, before := storetest.HeadSHA(t, wk.Store, "shed"), registries()
			var err error
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				err = wk.MakePrivateOp(ph, alice, "shed", yes)
			})
			if err == nil || errors.As(err, new(*shared.AskError)) || wk.MakePrivateYes(alice, "shed") != "" {
				t.Fatalf("made private: %v", err)
			}
			if storetest.HeadSHA(t, wk.Store, "shed") != head || registries() != before {
				t.Error("a commit was made or a registry changed")
			}
			if want := "Only me"; strings.HasPrefix(name, "her removed") || name == "a kept list of the name" {
				if strings.Contains(name, "unreadable") || strings.Contains(name, "file lists/todo") {
					want = "~/alice/shed/_tasks/"
				}
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal doesn't say %q: %v", want, err)
				}
			}
			if strings.Contains(name, "unreadable") && !strings.Contains(err.Error(), "/_tasks") {
				t.Errorf("the refusal names no file: %v", err)
			}
			if sp, _ := wk.Space("shed"); sp.Ended || !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("shed", "plan.md"))) || wk.ownPrivateSpace(alice, "shed") {
				t.Error("something moved, ended or was made")
			}
		})
	}
}

// A list's move refused partway (a task added to the second list after
// the yes) leaves the space unended with its task folder and the lists
// not moved, the moved ones in the private space, and says which are left.
func TestMakePrivateStoppedPartwayKeepsTheSpaceAndItsLists(t *testing.T) {
	wk := shedWithLists(t)
	alice := access.AsUser("alice")
	yes := wk.MakePrivateYes(alice, "shed")
	moving := 0
	listCarrying = func(n string) {
		if moving++; moving == 2 {
			open, _, _ := wk.TaskFiles.OwnerTasksStrict(shedOwner)
			spacesWriteTasks(t, wk, shedOwner, append(open, &access.Task{ID: "s5", Title: "late", List: n, Owner: shedOwner})...)
		}
	}
	t.Cleanup(func() { listCarrying = nil })
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.MakePrivateOp(ph, alice, "shed", yes)
	})
	if err == nil || !strings.Contains(err.Error(), "#later, #todo") || !strings.Contains(err.Error(), "has changed since you said yes") {
		t.Fatalf("made private: %v", err)
	}
	if sp, _ := wk.Space("shed"); sp.Ended {
		t.Error("the space ended with lists in it")
	}
	if held, err := wk.OwnerHolds(shedOwner); err != nil || !slices.Equal(slices.Sorted(slices.Values(held.Lists)), []string{"later", "todo"}) {
		t.Errorf("left in the made space: %+v %v", held, err)
	}
	if _, ok := wk.TaskLists(alice)["private/shed/general"]; !ok || !wk.ownPrivateSpace(alice, "shed") {
		t.Error("general isn't in the private space")
	}
}

// A private space's file that can't be written (a folder where its lock
// goes) moves no list: the space isn't ended, its task files as they
// were, and the words name the lists left.
func TestMakePrivateWithoutItsFileMovesNoList(t *testing.T) {
	wk := shedWithLists(t)
	alice := access.AsUser("alice")
	yes := wk.MakePrivateYes(alice, "shed")
	before := filesUnder(t, wk, wk.TaskFiles.Dir(shedOwner))
	if err := os.MkdirAll(wk.StatePath(people.SpaceFilesDir, "~alice", ".shed.lock"), 0o700); err != nil {
		t.Fatal(err)
	}
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.MakePrivateOp(ph, alice, "shed", yes)
	})
	if err == nil || !strings.Contains(err.Error(), "#general, #later, #todo") {
		t.Fatalf("made private: %v", err)
	}
	if sp, _ := wk.Space("shed"); sp.Ended || !maps.Equal(before, filesUnder(t, wk, wk.TaskFiles.Dir(shedOwner))) {
		t.Error("ended, or its task files changed")
	}
}

// The yes stands for the tasks whatever order their files keep them in:
// open s9 before s3, and the closed s1 before both by id.
func TestMakePrivateTakesTasksStoredOutOfOrder(t *testing.T) {
	wk := makePrivateWiki(t)
	alice := access.AsUser("alice")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.CreateListOp(ph, alice, "todo", false, false, "shed", ""); err != nil {
			t.Fatal(err)
		}
	})
	spacesWriteTasks(t, wk, shedOwner,
		&access.Task{ID: "s9", Title: "late", List: "todo", Owner: shedOwner},
		&access.Task{ID: "s3", Title: "early", List: "todo", Owner: shedOwner})
	spacesPathByHand(t, wk, wk.TaskFiles.Dir(shedOwner)+"/closed.json", `[{"id":"s1","title":"done","list":"todo","done":true,"closed_at":"2026-12-01T10:00:00"}]`, 0o600)
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
		t.Fatal(err)
	}
	if got := len(shedTasks(t, wk, shedPrivate)); got != 3 {
		t.Errorf("moved %d tasks", got)
	}
}

// A space made private with its general, then shared again by Share…
// of the private space: the list general goes along, with its task, as
// any list does.
func TestShareCarriesTheGeneralOfASpaceMadePrivate(t *testing.T) {
	wk := shedWithLists(t)
	alice := access.AsUser("alice")
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
		t.Fatal(err)
	}
	if wk.TaskFiles.ReadLists(shedPrivate).Find(tasksyntax.GeneralListName) == nil {
		t.Fatal("Make private left general behind")
	}
	share := func(yes string) (err error) {
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err = wk.SharePrivateOp(ph, alice, "shed", "barn", "", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, yes)
		})
		return err
	}
	err := share("")
	if !errors.As(err, new(*shared.AskError)) {
		t.Fatalf("Share… with general: %v", err)
	}
	if err := share(spacesAskDigest(t, err)); err != nil {
		t.Fatal(err)
	}
	barn := taskmodel.SpaceOwner("barn")
	if wk.TaskFiles.ReadLists(barn).Find(tasksyntax.GeneralListName) == nil {
		t.Error("barn has no general")
	}
	if got := spacesOpenByID(wk, "alice")["s3"]; got == nil || got.Owner != barn || got.List != tasksyntax.GeneralListName {
		t.Errorf("general's task: %+v", got)
	}
}

// The way out the kept-lists refusal says works: alice's removed private
// space shed left a list jobs (an open task, a closed one, an archived
// month's) and an open task in its Inbox; she makes shed again with Only
// me, moves the Inbox's task to her todo, deletes jobs with its tasks
// moved there (closed and archived ones along), and removes the space
// again; Make private then asks, no longer refused with that message.
func TestMakePrivateAsksOnceTheKeptListsAreEmptied(t *testing.T) {
	wk := shedWithLists(t)
	alice := access.AsUser("alice")
	reg := &taskfiles.Registry{Lists: []*taskfiles.List{{Name: "jobs", Owner: shedPrivate}}}
	if _, err := pendingListsLanded(wk.TaskFiles, shedPrivate, reg); err != nil {
		t.Fatal(err)
	}
	spacesWriteTasks(t, wk, shedPrivate, &access.Task{ID: "p1", Title: "fix", List: "jobs", Owner: shedPrivate},
		&access.Task{ID: "p4", Title: "loose", Owner: shedPrivate})
	dir := wk.TaskFiles.Dir(shedPrivate)
	for file, text := range map[string]string{"closed.json": `[{"id":"p2","title":"oil","list":"jobs","done":true,"closed_at":"2026-12-01T10:00:00"}]`,
		"closed-2026-10.json": `[{"id":"p3","title":"saw","list":"jobs","done":true,"closed_at":"2026-10-03T10:00:00"}]`} {
		spacesPathByHand(t, wk, filepath.Join(dir, file), text, 0o600)
	}
	if held, err := wk.OwnerHolds(shedPrivate); err != nil || held.Tasks != 4 {
		t.Fatalf("the removed space holds %+v, %v; want 4 tasks", held, err)
	}
	kept := msgMakePrivateListsKept.With("shed", "shed").String()
	if err := makePrivateNow(t, wk, alice, "shed"); err == nil || err.Error() != kept {
		t.Fatalf("not refused as kept: %v", err)
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "shed", ""); err != nil {
			t.Fatal(err)
		}
	})
	var ask *shared.AskError
	inbox := jsonobj.Obj{}
	inbox.Set("list", "private/todo")
	if _, err := wk.UpdateTask(alice, "p4", inbox, ""); errors.As(err, &ask) {
		inbox.Set("confirm", ask.Yes())
		_, err = wk.UpdateTask(alice, "p4", inbox, "")
		if err != nil {
			t.Fatal(err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	jobs := ""
	for _, l := range wk.TaskLists(alice) {
		if l.Owner == shedPrivate && l.Name == "jobs" {
			jobs = l.Ref
		}
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.DeleteListOp(ph, alice, jobs, "private/todo", false, "", ""); errors.As(err, &ask) {
			_, err = wk.DeleteListOp(ph, alice, jobs, "private/todo", false, ask.Digest(), "")
			if err != nil {
				t.Fatal(err)
			}
		} else if err != nil {
			t.Fatalf("delete %q: %v", jobs, err)
		}
	})
	mine := shedTasks(t, wk, taskmodel.UserOwner("alice"))
	for _, id := range []string{"p1", "p2", "p3", "p4"} {
		if mine[id] == nil || mine[id].List != "todo" {
			t.Errorf("%s isn't in her todo: %+v", id, mine[id])
		}
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.RemovePrivateSpaceOp(ph, alice, "shed", removeYes(ph, wk, alice, "shed")); err != nil {
			t.Fatal(err)
		}
	})
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.MakePrivateOp(ph, alice, "shed", "")
	})
	if !errors.As(err, &ask) {
		t.Fatalf("Make private doesn't ask: %v", err)
	}
}
