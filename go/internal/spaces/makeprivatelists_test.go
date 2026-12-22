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

	"zonewiki/internal/refusal"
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

// shedRemoved: what Remove leaves of a private space shed of alice's:
// its folder, a repository no space names.
func shedRemoved(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	spacesWriteSpace(t, wk, "~alice/shed", "title = Mine\n")
	privateFileGone(t, wk, "shed")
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
// doesn't name, a task in no list, and a private space's folder a Remove
// left, whatever its task folder holds (the folder named: no space's).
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
			spacesWriteSpace(t, wk, "~alice/shed", "title = Mine\n")
			reg := &taskfiles.Registry{Lists: []*taskfiles.List{{Name: "later", Owner: shedPrivate}}}
			if _, err := pendingListsLanded(wk.TaskFiles, shedPrivate, reg); err != nil {
				t.Fatal(err)
			}
			privateFileGone(t, wk, "shed")
		},
		// What a private space of the name she removed left in its folder,
		// which a list's move would fail on or merge with after the pages moved.
		"her removed space's tasks.json unreadable": func(t *testing.T, wk *spacesTestWiki) {
			spacesOnDiskOnly(t, "a file whose mode keeps it from being read")
			shedRemoved(t, wk)
			p := wk.TaskFiles.OpenPath(shedPrivate) // written past the store, which would take its parse for it
			makePrivateLeftover(t, wk, filepath.Dir(p), filepath.Base(p))
			unreadable(t, p)
		},
		"her removed space's file lists/todo": func(t *testing.T, wk *spacesTestWiki) {
			spacesOnDiskOnly(t, "a stray file in a task folder, which the store's rules refuse")
			shedRemoved(t, wk)
			makePrivateLeftover(t, wk, filepath.Join(wk.TaskFiles.Dir(shedPrivate), "lists"), "todo")
		},
		"her removed space's folder lists/todo": func(t *testing.T, wk *spacesTestWiki) {
			spacesOnDiskOnly(t, "a stray file in a task folder, which the store's rules refuse")
			shedRemoved(t, wk)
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
			// What a removed private space left is no space's: its folder is
			// named, whatever is in it; a file of a space's own is named itself.
			if strings.HasPrefix(name, "her removed") || name == "a kept list of the name" {
				if want := makePrivateNoSpacesSaid("~/alice/shed"); !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal doesn't say %q: %v", want, err)
				}
			} else if strings.Contains(name, "unreadable") && !strings.Contains(err.Error(), "/_tasks") {
				t.Errorf("the refusal names no file: %v", err)
			}
			if sp, _ := wk.Space("shed"); sp.Ended || !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("shed", "plan.md"))) || wk.ownPrivateSpace(alice, "shed") {
				t.Error("something moved, ended or was made")
			}
		})
	}
}

// Make private again (makePrivateBefore) whose second list's move is
// refused (a task added to it after the yes) leaves the space unended
// with its task folder and the lists not moved, the moved one in the
// private space, and says which are left.
func TestMakePrivateStoppedPartwayKeepsTheSpaceAndItsLists(t *testing.T) {
	wk := shedWithLists(t)
	alice := access.AsUser("alice")
	makePrivateBefore(t, wk)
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

// A private space's file that can't be written stops Make private with
// the space's task files as they were, at their new place, its tasks
// still bob's and carol's, and the space not ended; bob sees none of
// them. The next start finishes it: the same tasks and lists are the
// private space's, no one's to do or follow.
func TestMakePrivateWithoutItsFileMovesNoList(t *testing.T) {
	spacesOnDiskOnly(t, "a space's folder renamed with its repository")
	wk := shedWithLists(t)
	bob := access.AsUser("bob")
	taskFiles := func(owner access.Owner) map[string]string {
		dir, out := wk.TaskFiles.Dir(owner), map[string]string{}
		for p, text := range filesUnder(t, wk, dir) {
			out[strings.TrimPrefix(p, dir)] = text
		}
		return out
	}
	before := taskFiles(shedOwner)
	_, start := makePrivateFileStopped(t, wk)
	if sp, _ := wk.Space("shed"); sp.Ended || !maps.Equal(before, taskFiles(shedPrivate)) {
		t.Error("ended, or its task files changed")
	}
	none := func(when string) {
		t.Helper()
		for ref, l := range wk.TaskLists(bob) {
			if l.Owner == shedPrivate {
				t.Errorf("%s: bob has the list %s", when, ref)
			}
		}
		for _, task := range wk.TaskFiles.All(bob) {
			if strings.HasPrefix(task.ID, "s") {
				t.Errorf("%s: bob sees %s", when, task.ID)
			}
		}
	}
	none("stopped")
	start()
	none("finished")
	tasks := shedTasks(t, wk, shedPrivate)
	if len(tasks) != 4 {
		t.Errorf("the private space's tasks: %v", tasks)
	}
	for id, task := range tasks {
		if task.Assignee != "" || len(task.Followers) > 0 {
			t.Errorf("%s keeps %q %v", id, task.Assignee, task.Followers)
		}
	}
	if held, err := wk.OwnerHolds(shedPrivate); err != nil || len(held.Lists) != 3 {
		t.Errorf("the private space's lists: %+v, %v", held, err)
	}
}

// The yes is to the tasks asked, not to their number: one taken away and
// another put there since, the question's words the same, is asked again,
// nothing moved.
func TestMakePrivateAsksAgainForAnotherTaskInItsPlace(t *testing.T) {
	wk := shedWithLists(t)
	alice := access.AsUser("alice")
	var ask, again *shared.AskError
	makePrivate := func(yes string) (err error) {
		wk.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.MakePrivateOp(ph, alice, "shed", yes) })
		return err
	}
	if err := makePrivate(""); !errors.As(err, &ask) {
		t.Fatalf("not asked: %v", err)
	}
	spacesWriteTasks(t, wk, shedOwner,
		&access.Task{ID: "s1", Title: "dig", List: "todo", Owner: shedOwner},
		&access.Task{ID: "s9", Title: "unasked", List: "later", Owner: shedOwner},
		&access.Task{ID: "s3", Title: "sweep", List: "general", Owner: shedOwner})
	if err := makePrivate(ask.Digest()); !errors.As(err, &again) || again.Text() != ask.Text() {
		t.Errorf("the yes to s2 took s9: %v", err)
	}
	if sp, _ := wk.Space("shed"); sp.Ended || shedTasks(t, wk, shedOwner)["s9"] == nil {
		t.Error("ended, or s9 moved")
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

// Make private refused for what a private space shed alice removed left,
// its list attic alone, says what to do, and doing it works: shed made again with Only
// me brings attic back, the made space's pages move into it, and Make
// private again takes its lists along beside attic and ends it. On SQLite alone:
// on git the removed space's folder is in the way first, the host's to
// move.
func TestSQLiteMakePrivateOverKeptListsByItsAdvice(t *testing.T) {
	if store.OpenerInUse() == nil {
		t.Skip("on git a removed space's folder is the host's to move")
	}
	wk := shedWithLists(t)
	alice := access.AsUser("alice")
	spacesWriteSpace(t, wk, "~alice/shed", "title = Mine\n")
	if _, err := pendingListsLanded(wk.TaskFiles, shedPrivate, &taskfiles.Registry{Lists: []*taskfiles.List{{Name: "attic", Owner: shedPrivate}}}); err != nil {
		t.Fatal(err)
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.RemovePrivateSpaceOp(ph, alice, "shed", removeYes(ph, wk, alice, "shed")); err != nil {
			t.Fatal(err)
		}
	})
	err := makePrivateNow(t, wk, alice, "shed")
	if !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Fatalf("made private over the lists kept: %v", err)
	}
	if step := "make it your private space with Only me under Make a space first"; !strings.Contains(err.Error(), step) {
		t.Errorf("the refusal doesn't say %q: %v", step, err)
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "shed", ""); err != nil {
			t.Fatal(err)
		}
		for _, page := range []string{"beds", "plan"} {
			from, to := layouttest.Space("shed", page), layouttest.Private("alice", "shed", page)
			_, _, err := wk.RenamePageOp(ph, alice, from, to, "", "")
			if ask, ok := errors.AsType[*shared.AskError](err); ok {
				_, _, err = wk.RenamePageOp(ph, alice, from, to, "", ask.Digest())
			}
			if err != nil {
				t.Fatalf("%s moved: %v", page, err)
			}
		}
	})
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
		t.Fatalf("Make private again: %v", err)
	}
	for _, list := range []string{"attic", "general", "later", "todo"} {
		if wk.TaskFiles.ReadLists(shedPrivate).Find(list) == nil {
			t.Errorf("the private space has no list %s", list)
		}
	}
	if sp, _ := wk.Space("shed"); !sp.EndedPrivate {
		t.Errorf("the made space isn't ended: %+v", sp)
	}
}

// A space made private with its general, then shared again by Share…
// of the private space: the list general goes along, with its task, as
// any list does. In the SQLite store no one takes the ended name again
// (docs/spec/spaces.md, "A name made private isn't taken back"), and Share…
// asks no other: refused there, general and its task still alice's.
func TestShareCarriesTheGeneralOfASpaceMadePrivate(t *testing.T) {
	wk := shedWithLists(t)
	if err := makePrivateNow(t, wk, access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	if wk.TaskFiles.ReadLists(shedPrivate).Find(tasksyntax.GeneralListName) == nil {
		t.Fatal("Make private left general behind")
	}
	err := spaceMoveShareWith(t, wk, "shed", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}})
	if store.OpenerInUse() != nil {
		if !spacesRefusedWith(err, refusal.RefusedExists) || wk.TaskFiles.ReadLists(shedPrivate).Find(tasksyntax.GeneralListName) == nil {
			t.Errorf("the ended name taken back on SQLite, or general went: %v", err)
		}
		if got := spacesOpenByID(wk, "alice")["s3"]; got == nil || got.Owner != shedPrivate || spacesOpenByID(wk, "bob")["s3"] != nil {
			t.Errorf("general's task after the refusal: %+v, or bob sees it", got)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if wk.TaskFiles.ReadLists(shedOwner).Find(tasksyntax.GeneralListName) == nil {
		t.Error("shed has no general")
	}
	for _, who := range []string{"alice", "bob"} {
		if got := spacesOpenByID(wk, who)["s3"]; got == nil || got.Owner != shedOwner || got.List != tasksyntax.GeneralListName {
			t.Errorf("general's task, asked by %s: %+v", who, got)
		}
	}
}
