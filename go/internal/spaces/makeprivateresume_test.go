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
	"zonewiki/internal/content"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
)

// makePrivateResumeState: what a Make private of shed leaves, said so two
// wikis can be compared: the pages under alice's Private and the made
// space (task folders aside), the private space's title, alice's lists
// and where each is, each task's list, assignee and followers, what the
// made space still holds and whether it ended as one made private.
func makePrivateResumeState(t *testing.T, wk *spacesTestWiki) []string {
	t.Helper()
	alice := access.AsUser("alice")
	var out []string
	for _, dir := range []string{"spaces/~/alice", "spaces/shed"} {
		root := filepath.Join(wk.Cfg.Data, dir)
		if makePrivateMissing(root) {
			continue
		}
		for p, text := range filesUnder(t, root) {
			if !strings.Contains(filepath.ToSlash(p), "/_tasks/") {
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

// makePrivateResumeStopAt: Make private of shed said yes to and stopped
// at its k-th list (a task added to it under the task lock, so the yes no
// longer stands for it; taken out again after the stop, so what is left
// is the stop alone); the stop's error.
func makePrivateResumeStopAt(t *testing.T, wk *spacesTestWiki, k int) error {
	t.Helper()
	alice := access.AsUser("alice")
	yes := wk.MakePrivateYes(alice, "shed")
	carrying := 0
	listCarrying = func(n string) {
		if carrying++; carrying == k {
			open, _, _ := wk.TaskFiles.OwnerTasksStrict(shedOwner)
			spacesWriteTasks(t, wk, shedOwner, append(open, &access.Task{ID: "s5", Title: "late", List: n, Owner: shedOwner})...)
		}
	}
	defer func() { listCarrying = nil }()
	wk.PagesMu.Lock()
	err := wk.MakePrivateOp(alice, "shed", yes)
	wk.PagesMu.Unlock()
	open, _, _ := wk.TaskFiles.OwnerTasksStrict(shedOwner)
	spacesWriteTasks(t, wk, shedOwner, slices.DeleteFunc(open, func(task *access.Task) bool { return task.ID == "s5" })...)
	return err
}

// A Make private stopped after its pages moved (the private space's file
// can't be written), after the file (no list moved) or partway through
// the lists (general moved, later and todo not) says Make private again
// finishes it, and Make private again asks anew, saying the pages are
// there already and naming the lists still to go: the first question's
// yes doesn't answer it. Its yes leaves what one Make private leaves.
func TestMakePrivateAgainFinishesAStoppedOne(t *testing.T) {
	whole := shedWithLists(t)
	if err := makePrivateNow(t, whole, access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	want := makePrivateResumeState(t, whole)
	for _, c := range []struct {
		name string
		stop func(t *testing.T, wk *spacesTestWiki) error
		left string
	}{
		{"after the pages", func(t *testing.T, wk *spacesTestWiki) error {
			lock := wk.StatePath(people.SpaceFilesDir, "~alice", ".shed.lock")
			if err := os.MkdirAll(lock, 0o700); err != nil {
				t.Fatal(err)
			}
			defer os.Remove(lock)
			wk.PagesMu.Lock()
			defer wk.PagesMu.Unlock()
			return wk.MakePrivateOp(access.AsUser("alice"), "shed", wk.MakePrivateYes(access.AsUser("alice"), "shed"))
		}, "#general, #later, #todo"},
		{"after the file", func(t *testing.T, wk *spacesTestWiki) error { return makePrivateResumeStopAt(t, wk, 1) }, "#general, #later, #todo"},
		{"partway through the lists", func(t *testing.T, wk *spacesTestWiki) error { return makePrivateResumeStopAt(t, wk, 2) }, "#later, #todo"},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := shedWithLists(t)
			alice := access.AsUser("alice")
			first := wk.MakePrivateYes(alice, "shed")
			if err := c.stop(t, wk); err == nil || !strings.Contains(err.Error(), "Make private again finishes it") {
				t.Fatalf("the stop: %v", err)
			}
			var ask *content.AskError
			if err := wk.MakePrivateOp(alice, "shed", ""); !errors.As(err, &ask) ||
				!strings.Contains(ask.Text(), "already") || !strings.Contains(ask.Text(), "Its task lists "+c.left+" go into it") {
				t.Fatalf("asked again: %v", err)
			}
			wk.PagesMu.Lock()
			err := wk.MakePrivateOp(alice, "shed", first)
			wk.PagesMu.Unlock()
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

// A list of the same name in the made space and in the private space it
// was going to refuses Make private again before anything moves: two
// lists are never merged.
func TestMakePrivateAgainRefusesAListOnBothSides(t *testing.T) {
	wk := shedWithLists(t)
	alice := access.AsUser("alice")
	if err := makePrivateResumeStopAt(t, wk, 1); err == nil {
		t.Fatal("didn't stop")
	}
	if _, err := wk.CreateListOp(alice, "todo", true, false, "shed", ""); err != nil {
		t.Fatal(err)
	}
	made, private := filesUnder(t, wk.TaskFiles.Dir(shedOwner)), filesUnder(t, wk.TaskFiles.Dir(shedPrivate))
	err := wk.MakePrivateOp(alice, "shed", "")
	var ask *content.AskError
	if err == nil || errors.As(err, &ask) || !strings.Contains(err.Error(), "has a list #todo, and so has the space.") {
		t.Fatalf("made private again: %v", err)
	}
	if !maps.Equal(made, filesUnder(t, wk.TaskFiles.Dir(shedOwner))) || !maps.Equal(private, filesUnder(t, wk.TaskFiles.Dir(shedPrivate))) {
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
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), []byte("[]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := wk.MakePrivateOp(access.AsUser("alice"), "shed", "")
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
	if _, err := wk.CreateListOp(alice, "tools", false, false, "shed", ""); err != nil {
		t.Fatal(err)
	}
	spacesWriteTasks(t, wk, shedOwner, &access.Task{ID: "t1", Title: "rake", List: "tools", Owner: shedOwner})
	if _, err := wk.MakePrivateSpaceOp(alice, "shed", "My shed"); err != nil {
		t.Fatal(err)
	}
	spacesWriteTestPage(t, wk, "spaces/~/alice/shed/hay.md")
	var ask *content.AskError
	if err := wk.MakePrivateOp(alice, "shed", ""); !errors.As(err, &ask) ||
		!strings.Contains(ask.Text(), "your private space My shed is in your Private already") || !strings.Contains(ask.Text(), "#tools go into it") {
		t.Fatalf("the question: %v", err)
	}
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
		t.Fatal(err)
	}
	if task := shedTasks(t, wk, shedPrivate)["t1"]; task == nil || task.List != "tools" {
		t.Errorf("t1: %+v", task)
	}
	if text, _ := pagefiles.ReadText(wk.SafePath("spaces/~/alice/shed/hay")); text != "# P\n" || wk.PrivateSpaceTitle(alice, "shed") != "My shed" {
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
	if _, err := wk.CreateListOp(alice, "tools", false, false, "shed", ""); err != nil {
		t.Fatal(err)
	}
	spacesMustList(t, wk, "alice", "errands", true)
	spacesMustList(t, wk, "alice", "tools", true)
	spacesWriteTestPage(t, wk, "spaces/~/alice/shed/mine.md")
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "spaces/~/alice/shed/mine.md"), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	return wk
}

// A folder of alice's own in her Private, with no file, beside the empty
// made space of its name, whose page embeds her personal list errands by
// its plain name: Make private again refuses it before the question,
// naming errands and the ways out, nothing written, and the embed still
// shows her list. After the way out, Only me of shed (which a made space
// shed doesn't refuse), Make private again carries the space's list into
// the private space there, and the embed still shows her personal list.
func TestMakePrivateAgainRefusesAFolderWhosePlainNamesAreHers(t *testing.T) {
	wk := makePrivateResumeOwnFolder(t, "# Mine\n\n[[tasks: list=errands]]\n")
	alice, page := access.AsUser("alice"), "spaces/~/alice/shed/mine"
	before := filesUnder(t, filepath.Join(wk.Cfg.Data, "spaces"))
	err := wk.MakePrivateOp(alice, "shed", "")
	var ask *content.AskError
	if err == nil || errors.As(err, &ask) || !strings.Contains(err.Error(), "#errands") || !strings.Contains(err.Error(), "private/errands") ||
		!strings.Contains(err.Error(), "Only me") {
		t.Fatalf("made private again: %v", err)
	}
	if !maps.Equal(before, filesUnder(t, filepath.Join(wk.Cfg.Data, "spaces"))) || !makePrivateMissing(wk.StatePath(people.SpaceFilesDir, privateSpaceFile("alice", "shed"))) {
		t.Error("something was written")
	}
	if got := shownList(wk, "errands", page); got != "alice:errands" {
		t.Errorf("the embed shows %q", got)
	}
	if _, err := wk.MakePrivateSpaceOp(alice, "shed", ""); err != nil {
		t.Fatalf("Only me: %v", err)
	}
	if err := wk.MakePrivateOp(alice, "shed", ""); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "your private space shed is in your Private already") {
		t.Fatalf("the question after Only me: %v", err)
	}
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
		t.Fatal(err)
	}
	if reg, err := wk.TaskFiles.ReadListsStrict(shedPrivate); err != nil || reg.Find("tools") == nil {
		t.Errorf("tools wasn't carried: %v", err)
	}
	text, _ := pagefiles.ReadText(wk.SafePath(page))
	if ref := embedListRE.FindStringSubmatch(text); ref == nil || shownList(wk, ref[1], page) != "alice:errands" {
		t.Errorf("the embed %v shows %q", ref, shownList(wk, ref[1], page))
	}
}

// A folder whose plain names are a list being carried in (tools, though
// alice has a personal tools too) or no list resumes as before, nothing
// rewritten: tools then shows the carried list.
func TestMakePrivateAgainResumesAFolderOfCarriedOrNoLists(t *testing.T) {
	text := "# Mine\n\n[[tasks: list=tools]]\n\n[[tasks: list=nothing]]\n"
	wk := makePrivateResumeOwnFolder(t, text)
	if err := makePrivateNow(t, wk, access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	page := "spaces/~/alice/shed/mine"
	if got, _ := pagefiles.ReadText(wk.SafePath(page)); got != text {
		t.Errorf("rewritten: %q", got)
	}
	if got := shownList(wk, "tools", page); got != shedPrivate.String()+":tools" {
		t.Errorf("tools shows %q", got)
	}
}

// makePrivateMissing: nothing is at the path on disk (what can't be
// looked at is there).
func makePrivateMissing(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}
