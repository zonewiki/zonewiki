package spaces

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// makePrivateResumeState: what a Make private of shed leaves, said so two
// wikis can be compared: the pages under alice's Private and the made
// space (task folders and histories aside), the private space's title, alice's lists
// and where each is, each task's list, assignee and followers, what the
// made space still holds and whether it ended as one made private.
func makePrivateResumeState(t *testing.T, wk *spacesTestWiki) []string {
	t.Helper()
	alice := access.AsUser("alice")
	var out []string
	for _, dir := range []string{layouttest.Own("alice"), layouttest.Private("alice", "shed"), layouttest.Space("shed")} {
		root := filepath.Join(wk.Cfg.Data, dir)
		if makePrivateMissing(root) {
			continue
		}
		for p, text := range filesUnder(t, wk, root) {
			if p := filepath.ToSlash(p); !strings.Contains(p, "/_tasks/") && !strings.Contains(p, "/.git") {
				rel, _ := filepath.Rel(wk.Cfg.Data, p)
				out = append(out, "page "+filepath.ToSlash(rel)+": "+text)
			}
		}
	}
	out = append(out, fmt.Sprintf("private %v %q", wk.ownPrivateSpace(alice, "shed"), wk.PrivateSpaceTitle(alice, "shed")))
	for ref, l := range wk.TaskLists(alice) {
		out = append(out, "list "+ref+" of "+l.Owner.String())
	}
	for _, owner := range []access.Owner{shedOwner, shedPrivate} {
		for id, task := range shedTasks(t, wk, owner) {
			out = append(out, fmt.Sprintf("task %s of %s in %s: %q %v", id, owner, task.List, task.Assignee, task.Followers))
		}
	}
	held, err := wk.OwnerHolds(shedOwner)
	sp, _ := wk.Space("shed")
	out = append(out, fmt.Sprintf("made space holds %+v %v, ended %v private %v", held, err, sp.Ended, sp.EndedPrivate))
	slices.Sort(out)
	return out
}

// makePrivateBefore: the made space shed as a Make private of an earlier
// Zonewiki, which moved page by page, left it where it stopped before
// its first list: shed's pages in alice's private space shed, its file
// there, the links to them following, shed's lists still shed's. A wiki
// brought to format 4 keeps such a stop, and Make private again is what
// finishes it (makePrivateAgain).
func makePrivateBefore(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	spacesWriteSpace(t, wk, "~alice/shed", "title = The shed\n")
	for _, name := range []string{"beds.md", "plan.md"} {
		text := spacesTextOf(t, wk, layouttest.Space("shed", name))
		spacesByHand(t, wk, layouttest.Private("alice", "shed", name), strings.ReplaceAll(text, "[[/shed/", "[[/~/alice/shed/"))
		spacesGoneByHand(t, wk, layouttest.Space("shed", name))
	}
	notes := layouttest.Own("alice", "notes.md")
	spacesByHand(t, wk, notes, strings.ReplaceAll(spacesTextOf(t, wk, notes), "[[/shed/", "[[/~/alice/shed/"))
	endFilesCommitted(t, wk)
}

// makePrivateResumeStopAt: Make private of shed (makePrivateBefore) said
// yes to and stopped at its k-th list (a task added to it under the task
// lock, so the yes no longer stands for it; taken out again after the
// stop, so what is left is the stop alone); the stop's error.
func makePrivateResumeStopAt(t *testing.T, wk *spacesTestWiki, k int) error {
	t.Helper()
	alice := access.AsUser("alice")
	makePrivateBefore(t, wk)
	yes := wk.MakePrivateYes(alice, "shed")
	carrying := 0
	listCarrying = func(n string) {
		if carrying++; carrying == k {
			open, _, _ := wk.TaskFiles.OwnerTasksStrict(shedOwner)
			spacesWriteTasks(t, wk, shedOwner, append(open, &access.Task{ID: "s5", Title: "late", List: n, Owner: shedOwner})...)
		}
	}
	defer func() { listCarrying = nil }()
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.MakePrivateOp(ph, alice, "shed", yes)
	})
	open, _, _ := wk.TaskFiles.OwnerTasksStrict(shedOwner)
	spacesWriteTasks(t, wk, shedOwner, slices.DeleteFunc(open, func(task *access.Task) bool { return task.ID == "s5" })...)
	return err
}

// A Make private stopped before its lists (none moved) or partway
// through them (general moved, later and todo not) says Make private
// again finishes it, and Make private again asks anew, saying the pages
// are there already and naming the lists still to go: the first
// question's yes doesn't answer it. Its yes leaves what one Make private
// leaves.
func TestMakePrivateAgainFinishesAStoppedOne(t *testing.T) {
	whole := shedWithLists(t)
	if err := makePrivateNow(t, whole, access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	want := makePrivateResumeState(t, whole)
	for _, c := range []struct {
		name string
		at   int
		left string
	}{
		{"after the file", 1, "#general, #later, #todo"},
		{"partway through the lists", 2, "#later, #todo"},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := shedWithLists(t)
			alice := access.AsUser("alice")
			first := wk.MakePrivateYes(alice, "shed")
			if err := makePrivateResumeStopAt(t, wk, c.at); err == nil || !strings.Contains(err.Error(), "Make private again finishes it") {
				t.Fatalf("the stop: %v", err)
			}
			var ask *shared.AskError
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if err := wk.MakePrivateOp(ph, alice, "shed", ""); !errors.As(err, &ask) ||
					!strings.Contains(ask.Text(), "already") || !strings.Contains(ask.Text(), "Its task lists "+c.left+" go into it") {
					t.Fatalf("asked again: %v", err)
				}
			})
			var err error
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				err = wk.MakePrivateOp(ph, alice, "shed", first)
			})
			if !errors.As(err, &ask) {
				t.Fatalf("the first yes answered it: %v", err)
			}
			if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
				t.Fatal(err)
			}
			if got := makePrivateResumeState(t, wk); !slices.Equal(got, want) {
				t.Errorf("left\n%s\nwhere one Make private leaves\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// Make private again too asks the list as stored, under its file's lock:
// bob added since the question (written to the file, not yet in effect)
// refuses it, no list or task of the space moved out of his reach and the
// space not ended.
func TestMakePrivateAgainIsRefusedForAMemberAddedInBetween(t *testing.T) {
	wk := shedWithLists(t)
	alice := access.AsUser("alice")
	makePrivateBefore(t, wk)
	yes := wk.MakePrivateYes(alice, "shed")
	if yes == "" {
		t.Fatal("not offered")
	}
	made := filesUnder(t, wk, wk.TaskFiles.Dir(shedOwner))
	if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir, "shed"), []byte("title = The shed\nmembers = alice:owns, bob\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.MakePrivateOp(ph, alice, "shed", yes)
	})
	if !spacesRefusedWith(err, refusal.RefusedConflict) || !strings.Contains(err.Error(), "alone") {
		t.Errorf("made private again: %v", err)
	}
	if held, err := wk.OwnerHolds(shedPrivate); err != nil || held.Any() || !maps.Equal(made, filesUnder(t, wk, wk.TaskFiles.Dir(shedOwner))) {
		t.Errorf("a list moved: %+v, %v", held, err)
	}
	wk.TakeSpacesNow()
	if sp, _ := wk.Space("shed"); sp.Ended || !strings.Contains(spacesMembersOf(t, wk, "shed"), "bob") {
		t.Errorf("ended, or bob is out: %+v", sp)
	}
}

// A list of the same name in the made space and in the private space it
// was going to refuses Make private again before anything moves: two
// lists are never merged.
func TestMakePrivateAgainRefusesAListOnBothSides(t *testing.T) {
	wk := shedWithLists(t)
	alice := access.AsUser("alice")
	if err := makePrivateResumeStopAt(t, wk, 1); err == nil {
		t.Fatal("didn't stop")
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.CreateListOp(ph, alice, "todo", true, false, "shed", ""); err != nil {
			t.Fatal(err)
		}
	})
	made, private := filesUnder(t, wk, wk.TaskFiles.Dir(shedOwner)), filesUnder(t, wk, wk.TaskFiles.Dir(shedPrivate))
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.MakePrivateOp(ph, alice, "shed", "")
	})
	var ask *shared.AskError
	if err == nil || errors.As(err, &ask) || !strings.Contains(err.Error(), "has a list #todo, and so has the space.") {
		t.Fatalf("made private again: %v", err)
	}
	if !maps.Equal(made, filesUnder(t, wk, wk.TaskFiles.Dir(shedOwner))) || !maps.Equal(private, filesUnder(t, wk, wk.TaskFiles.Dir(shedPrivate))) {
		t.Error("something moved")
	}
	if sp, _ := wk.Space("shed"); sp.Ended {
		t.Error("ended")
	}
}

// A list folder in the private space that no list of it names, of the
// name of a list still to go, refuses Make private again naming it as a
// folder, not as a list to rename.
func TestMakePrivateAgainNamesAListFolderThereAsAFolder(t *testing.T) {
	wk := shedWithLists(t)
	if err := makePrivateResumeStopAt(t, wk, 1); err == nil {
		t.Fatal("didn't stop")
	}
	dir := filepath.Join(wk.TaskFiles.Dir(shedPrivate), "lists", "later")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	spacesPathByHand(t, wk, filepath.Join(dir, "tasks.json"), "[]\n", 0o600)
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.MakePrivateOp(ph, access.AsUser("alice"), "shed", "")
	})
	if err == nil || !strings.Contains(err.Error(), "a list folder later that no list of it names") {
		t.Fatalf("made private again: %v", err)
	}
}

// A made space with no pages whose owner has a private space of its name
// with pages of its own: Make private says its lists go into that private
// space, there already, and moves them in, its pages and title as they
// were; the made space ends.
func TestMakePrivateIntoTheOwnersPrivateSpaceOfItsName(t *testing.T) {
	wk := spacesSpacesWiki(t)
	alice := access.AsUser("alice")
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.CreateListOp(ph, alice, "tools", false, false, "shed", ""); err != nil {
			t.Fatal(err)
		}
	})
	spacesWriteTasks(t, wk, shedOwner, &access.Task{ID: "t1", Title: "rake", List: "tools", Owner: shedOwner})
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "shed", "My shed"); err != nil {
			t.Fatal(err)
		}
	})
	spacesWriteTestPage(t, wk, layouttest.Private("alice", "shed", "hay.md"))
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.MakePrivateOp(ph, alice, "shed", ""); !errors.As(err, &ask) ||
			!strings.Contains(ask.Text(), "your private space My shed is in your Private already") || !strings.Contains(ask.Text(), "#tools go into it") {
			t.Fatalf("the question: %v", err)
		}
	})
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
		t.Fatal(err)
	}
	if task := shedTasks(t, wk, shedPrivate)["t1"]; task == nil || task.List != "tools" {
		t.Errorf("t1: %+v", task)
	}
	if text, _ := spacesPageText(t, wk, layouttest.Private("alice", "shed", "hay")); text != "# P\n" || wk.PrivateSpaceTitle(alice, "shed") != "My shed" {
		t.Errorf("the private space changed: %q %q", text, wk.PrivateSpaceTitle(alice, "shed"))
	}
	if sp, _ := wk.Space("shed"); !sp.Ended || !sp.EndedPrivate {
		t.Errorf("the made space: %+v", sp)
	}
}

// makePrivateResumeOwnFolder: a made space shed of alice alone with no
// pages and a list tools, alice's personal lists errands and tools, and a
// folder shed in her Private with no file and a page holding text.
func makePrivateResumeOwnFolder(t *testing.T, text string) *spacesTestWiki {
	t.Helper()
	wk := spacesSpacesWiki(t)
	alice := access.AsUser("alice")
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.CreateListOp(ph, alice, "tools", false, false, "shed", ""); err != nil {
			t.Fatal(err)
		}
		spacesMustList(ph, t, wk, "alice", "errands", true)
		spacesMustList(ph, t, wk, "alice", "tools", true)
	})
	spacesWriteTestPage(t, wk, layouttest.Private("alice", "shed", "mine.md"))
	spacesPathByHand(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "shed", "mine.md")), text, 0o666)
	return wk
}

// A folder in alice's Private with no private space's file, beside the
// empty made space of its name, is no one's: no stop leaves one, and she
// doesn't see its pages. Make private refuses it before its question,
// nothing written, whatever lists its pages name: her personal errands by
// its plain name, which would mean the space's own list after the yes, or
// a list going into the space, or none. On disk the host has to move it;
// on SQLite, whose store holds its pages, Only me makes it hers, and Make
// private again then finds that space.
func TestMakePrivateAgainRefusesAFolderNoSpaceKeeps(t *testing.T) {
	for name, text := range map[string]string{
		"her own list":     "# Mine\n\n[[tasks: list=errands]]\n",
		"carried and none": "# Mine\n\n[[tasks: list=tools]]\n\n[[tasks: list=nothing]]\n",
	} {
		t.Run(name, func(t *testing.T) {
			wk := makePrivateResumeOwnFolder(t, text)
			alice, folder := access.AsUser("alice"), layouttest.Private("alice", "shed")
			files := func() string { // the space's folder and her own, where Make private writes
				return fmt.Sprint(filesUnder(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("shed"))), filesUnder(t, wk, filepath.Join(wk.Cfg.Data, "~", "alice")))
			}
			before := files()
			err := makePrivateNow(t, wk, alice, "shed")
			if !spacesRefusedWith(err, refusal.RefusedExists) || !strings.Contains(err.Error(), makePrivateNoSpacesSaid(folder)) || wk.MakePrivateYes(alice, "shed") != "" {
				t.Errorf("a folder with no private space's file: %v; want refused, naming it", err)
			}
			if sp, _ := wk.Space("shed"); sp.Ended || before != files() || !makePrivateMissing(wk.StatePath(people.SpaceFilesDir, privateSpaceFile("alice", "shed"))) {
				t.Fatalf("something was written; ended %v", sp.Ended)
			}
			if store.OpenerInUse() == nil {
				return
			}
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if _, err := wk.MakePrivateSpaceOp(ph, alice, "shed", ""); err != nil {
					t.Fatalf("Only me: %v", err)
				}
				var ask *shared.AskError
				if err := wk.MakePrivateOp(ph, alice, "shed", ""); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "your private space shed is in your Private already") {
					t.Errorf("the question after Only me: %v", err)
				}
			})
		})
	}
}

// What Remove left of a private space shed of alice's (its folder, no
// file), beside the empty made space of its name: Make private, its yes
// said too, writes nothing over it. After Only me of shed (which a made
// space shed doesn't refuse) Make private again carries the space's list
// into the private space there, whose page stays as she wrote it.
func TestMakePrivateAgainRefusesAFolderWhosePlainNamesAreHers(t *testing.T) {
	spacesOnDiskOnly(t, "a folder of a store no space names, which only a disk keeps")
	text := "# Mine\n\n[[tasks: list=errands]]\n"
	wk := makePrivateResumeOwnFolder(t, text)
	alice, page := access.AsUser("alice"), layouttest.Private("alice", "shed", "mine")
	files := func() string { // the space's folder and hers, where Make private writes
		return fmt.Sprint(filesUnder(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("shed"))), filesUnder(t, wk, filepath.Join(wk.Cfg.Data, "~", "alice")))
	}
	before := files()
	if err := makePrivateNow(t, wk, alice, "shed"); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Fatalf("made private over her folder: %v", err)
	}
	if sp, _ := wk.Space("shed"); sp.Ended || before != files() || !makePrivateMissing(wk.StatePath(people.SpaceFilesDir, privateSpaceFile("alice", "shed"))) {
		t.Error("something was written")
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "shed", ""); err != nil {
			t.Fatalf("Only me: %v", err)
		}
	})
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.MakePrivateOp(ph, alice, "shed", ""); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "your private space shed is in your Private already") {
			t.Fatalf("the question after Only me: %v", err)
		}
	})
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
		t.Fatal(err)
	}
	if reg, err := wk.TaskFiles.ReadListsStrict(shedPrivate); err != nil || reg.Find("tools") == nil {
		t.Errorf("tools wasn't carried: %v", err)
	}
	if got, _ := spacesPageText(t, wk, page); got != text {
		t.Errorf("her page: %q", got)
	}
}

// Make private again into a private space of hers whose page names by
// its plain name a list being carried in (tools, though alice has a
// personal tools too) and no list: nothing is rewritten, and tools then
// shows the carried list.
func TestMakePrivateAgainResumesAFolderOfCarriedOrNoLists(t *testing.T) {
	text := "# Mine\n\n[[tasks: list=tools]]\n\n[[tasks: list=nothing]]\n"
	wk := makePrivateResumeOwnFolder(t, text)
	alice, page := access.AsUser("alice"), layouttest.Private("alice", "shed", "mine")
	spaceFileAlone(t, wk, "~alice/shed", "title = Mine\n")
	if got := shownList(wk, "tools", page); got != "" {
		t.Fatalf("tools shows %q before it is carried", got)
	}
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
		t.Fatal(err)
	}
	if got, _ := spacesPageText(t, wk, page); got != text {
		t.Errorf("rewritten: %q", got)
	}
	if got := shownList(wk, "tools", page); got != shedPrivate.String()+":tools" {
		t.Errorf("tools shows %q", got)
	}
}

// makePrivateNoSpacesSaid: what Make private says where folder, in its
// user's Private, is no space's: on disk the host's to move, in SQLite's
// store the user's to make a private space of.
func makePrivateNoSpacesSaid(folder string) string {
	if store.OpenerInUse() != nil {
		return "There is a folder " + folder + " that belongs to no space, so no one sees its pages: make it your private space with Only me"
	}
	return "What lies at " + folder + " on the server belongs to no space or can't be read, so you can't move it here: whoever runs the server has to move it first."
}

// makePrivateMissing: nothing is at the path on disk (what can't be
// looked at is there).
func makePrivateMissing(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}
