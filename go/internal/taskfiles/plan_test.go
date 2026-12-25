package taskfiles

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// planLockedRename: PlanLocked's change that titles the task o1 title.
func planLockedRename(title string) func(*Task) bool {
	return func(t *Task) bool {
		if t.ID != "o1" {
			return false
		}
		t.Title = title
		return true
	}
}

// planLockedLand: PlanLocked of the shared tasks by user, o1 retitled, landed by the test in one
// landing with a page's text beside the task files (as a move lands its
// pages with them), Settle called; the plan's error, the landing's.
func planLockedLand(t *testing.T, f *fixture, user, title string, expect []storage.Expect) (TaskLanding, error, error) {
	t.Helper()
	f.Lock()
	defer f.Unlock()
	tl, err := f.PlanLocked(asker.User(user), []Owner{taskmodel.SharedOwner()}, planLockedRename(title))
	if err != nil {
		return tl, err, nil
	}
	page := "# Page\n"
	d, lerr := f.lander.Land(context.Background(), storage.Landing{User: user, Message: "Move",
		Writes: append(slices.Clone(tl.Writes), storage.Write{Rel: "page.md", Text: &page}),
		Expect: append(append(slices.Clone(tl.Expect), storage.Expect{Rel: "page.md"}), expect...), Placing: tl.Placing})
	tl.Settle(d, lerr)
	return tl, nil, lerr
}

// A planned task write lands in the caller's landing with its own files,
// all in one: the task file changed, nothing of it written before the
// landing, the tasks it changes named (Touched), and what is read after
// it (the parse cache settled) the new text.
func TestAPlannedTaskWriteLandsWithTheCallersFiles(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
	before := f.text(t, "main/_tasks/tasks.json")
	f.Lock()
	tl, err := f.PlanLocked(asker.User("alice"), []Owner{taskmodel.SharedOwner()}, planLockedRename("Renamed"))
	if err != nil || f.text(t, "main/_tasks/tasks.json") != before || !slices.Equal(tl.Touched.IDs(), []string{"o1"}) || len(tl.Writes) != 1 || len(tl.Expect) != 1 {
		t.Fatalf("planned: %v, touched %q, %d writes, the file %q", err, tl.Touched, len(tl.Writes), f.text(t, "main/_tasks/tasks.json"))
	}
	f.Unlock()
	if _, perr, lerr := planLockedLand(t, f, "alice", "Renamed", nil); perr != nil || lerr != nil {
		t.Fatal(perr, lerr)
	}
	if got := f.Open(asker.User("alice")); len(got) != 1 || got[0].Title != "Renamed" || f.text(t, "page.md") != "# Page\n" {
		t.Errorf("after the landing: %+v, page %q", got, f.text(t, "page.md"))
	}
}

// A plan user may not make is refused whole, nothing planned; one whose
// landing is refused (the caller's Expect) leaves the task file as it
// was, and what is read after it is the file's text, not the plan's.
func TestAPlannedTaskWriteRefusedLeavesTheFiles(t *testing.T) {
	f := newStore(t, "alice", "bob")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
	f.viewer = "bob"
	if tl, perr, _ := planLockedLand(t, f, "bob", "Bob's", nil); perr == nil || len(tl.Writes) != 0 {
		t.Errorf("a viewer's plan: %v, %d writes", perr, len(tl.Writes))
	}
	f.put(t, "other.md", "by hand\n")
	_, perr, lerr := planLockedLand(t, f, "alice", "Renamed", []storage.Expect{{Rel: "other.md"}})
	if perr != nil || !errors.Is(lerr, storage.ErrChanged) {
		t.Fatalf("refused landing: %v, %v", perr, lerr)
	}
	if got := f.Open(asker.User("alice")); len(got) != 1 || got[0].Title != "Task o1" || f.text(t, "page.md") != "" {
		t.Errorf("after a refused landing: %+v, page %q", got, f.text(t, "page.md"))
	}
}

// A plan of some owners' tasks reads and writes their files alone: a
// file of another owner's user sees that can't be read doesn't stop it
// and isn't written, nor is an owner user doesn't see planned; one of
// the owners' own that can't be read refuses the plan, nothing planned.
func TestAPlannedTaskWriteIsOfItsOwnersFilesAlone(t *testing.T) {
	f := newStore(t, "alice", "bob")
	mine := taskmodel.UserOwner("alice")
	f.write(t, "alice", []*Task{task("o1", mine, ""), task("s1", taskmodel.SharedOwner(), "")}, nil, "Make")
	f.put(t, "main/_tasks/tasks.json", "{not json\n")
	f.Lock()
	tl, err := f.PlanLocked(asker.User("alice"), []Owner{mine}, planLockedRename("Renamed"))
	f.Unlock()
	if err != nil || len(tl.Writes) != 1 || tl.Writes[0].Rel != "~/alice/home/_tasks/tasks.json" {
		t.Fatalf("planned: %v, %+v", err, tl.Writes)
	}
	f.Lock()
	tl, err = f.PlanLocked(asker.User("bob"), []Owner{mine}, planLockedRename("Bob's"))
	f.Unlock()
	if err != nil || len(tl.Writes) != 0 {
		t.Errorf("an owner bob doesn't see: %v, %+v", err, tl.Writes)
	}
	f.Lock()
	tl, err = f.PlanLocked(asker.User("alice"), []Owner{taskmodel.SharedOwner(), mine}, planLockedRename("Renamed"))
	f.Unlock()
	if err == nil || len(tl.Writes) != 0 {
		t.Errorf("a bad file of the owners': %v, %+v", err, tl.Writes)
	}
}

// planFilesLand: PlanFilesLocked of every file of owners, o1 retitled
// title, then (between the plan and the landing) between, then the plan
// landed by Zonewiki, Settle called; the plan's error, the landing's.
func planFilesLand(t *testing.T, f *fixture, owners []Owner, title string, between func()) (TaskLanding, error, error) {
	t.Helper()
	f.Lock()
	defer f.Unlock()
	files, err := f.Files(owners)
	if err != nil {
		t.Fatal(err)
	}
	tl, unread, err := f.PlanFilesLocked(files, func(_ Owner, t *Task) bool { return planLockedRename(title)(t) })
	if err = errors.Join(unread, err); len(tl.Writes) == 0 {
		return tl, err, nil
	}
	between()
	d, lerr := f.lander.Land(context.Background(), storage.Landing{Message: "Re-point links to x", Quiet: true, Writes: tl.Writes, Expect: tl.Expect, Placing: tl.Placing})
	tl.Settle(d, lerr)
	return tl, err, lerr
}

// Zonewiki's plan of a place's task files rewrites each where it is: the
// file whose task changes written, the other not, whoever may write
// them; a hand edit after its read refuses the landing, the edit kept;
// a file that can't be read is named and left as it lies, never written
// from "no tasks", the others planned all the same.
func TestAPlannedRewriteOfFilesIsRefusedPastAHandEdit(t *testing.T) {
	f := newStore(t, "alice", "bob")
	mine := taskmodel.UserOwner("alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), ""), task("p1", mine, "")}, nil, "Make")
	f.viewer = "alice"
	owners := []Owner{taskmodel.SharedOwner(), mine}
	tl, perr, lerr := planFilesLand(t, f, owners, "Renamed", func() {})
	if perr != nil || lerr != nil || len(tl.Writes) != 1 || tl.Writes[0].Rel != "main/_tasks/tasks.json" || !slices.Equal(tl.Touched.IDs(), []string{"o1"}) {
		t.Fatalf("planned: %v, %v, %+v, touched %q", perr, lerr, tl.Writes, tl.Touched)
	}
	if got := f.Open(asker.User("alice")); len(got) != 2 || got[0].Title != "Renamed" && got[1].Title != "Renamed" {
		t.Errorf("after the landing: %+v", got)
	}
	if tl, perr, _ := planFilesLand(t, f, []Owner{mine}, "Renamed", func() {}); perr != nil || len(tl.Writes) != 0 {
		t.Errorf("a plan that changes nothing: %v, %+v", perr, tl.Writes)
	}
	_, perr, lerr = planFilesLand(t, f, owners, "Again", func() { f.put(t, "main/_tasks/tasks.json", "[]\n") })
	if perr != nil || !errors.Is(lerr, storage.ErrChanged) || f.text(t, "main/_tasks/tasks.json") != "[]\n" {
		t.Errorf("past a hand edit: %v, %v, the file %q", perr, lerr, f.text(t, "main/_tasks/tasks.json"))
	}
	f.viewer = ""
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), ""), task("p1", mine, "")}, nil, "Again")
	f.put(t, "~/alice/home/_tasks/tasks.json", "{not json\n")
	tl, perr, lerr = planFilesLand(t, f, owners, "Third", func() {})
	if perr == nil || !strings.Contains(perr.Error(), "~/alice/home/_tasks/tasks.json") || lerr != nil || len(tl.Writes) != 1 || f.text(t, "~/alice/home/_tasks/tasks.json") != "{not json\n" {
		t.Errorf("a file that can't be read: %v, %v, %+v", perr, lerr, tl.Writes)
	}
}

// PlanBothLocked plans the write WriteBothLocked makes, nothing written
// before the caller's landing: the open tasks as handed in, the tasks it
// changes named; a viewer's is refused, nothing planned; one that changes
// no file plans no writes.
func TestAPlannedWriteOfBothLandsWithTheCallersFiles(t *testing.T) {
	f := newStore(t, "alice", "bob")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
	before := f.text(t, "main/_tasks/tasks.json")
	f.lockRead("alice")
	defer f.Unlock()
	same, err := f.PlanBothLocked(asker.User("alice"), []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil)
	if err != nil || len(same.Writes) != 0 {
		t.Errorf("a plan that changes nothing: %v, %d writes", err, len(same.Writes))
	}
	changed := task("o1", taskmodel.SharedOwner(), "")
	changed.Title = "Back"
	tl, err := f.PlanBothLocked(asker.User("alice"), []*Task{changed}, nil)
	if err != nil || len(tl.Writes) != 1 || !slices.Equal(tl.Touched.IDs(), []string{"o1"}) || f.text(t, "main/_tasks/tasks.json") != before {
		t.Fatalf("planned: %v, %d writes, touched %q", err, len(tl.Writes), tl.Touched)
	}
	d, lerr := f.lander.Land(context.Background(), storage.Landing{User: "alice", Message: "Undo", Writes: tl.Writes, Expect: tl.Expect, Placing: tl.Placing})
	tl.Settle(d, lerr)
	if got := f.Open(asker.User("alice")); lerr != nil || len(got) != 1 || got[0].Title != "Back" {
		t.Errorf("after the landing: %v, %+v", lerr, got)
	}
	f.viewer = "bob"
	if tl, err := f.PlanBothLocked(asker.User("bob"), []*Task{changed}, nil); err == nil || len(tl.Writes) != 0 {
		t.Errorf("a viewer's plan: %v, %d writes", err, len(tl.Writes))
	}
}

// StopEach's stop is asked before a planned write's task file: a stop
// there refuses the plan, nothing planned and the file as it was; a nil
// stop plans it again.
func TestAPlannedTaskWriteStoppedPlansNothing(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
	before := f.text(t, "main/_tasks/tasks.json")
	stop := errors.New("stopped")
	var asked []string
	f.StopEach(func(path string) error { asked = append(asked, path); return stop })
	f.Lock()
	tl, err := f.PlanLocked(asker.User("alice"), []Owner{taskmodel.SharedOwner()}, planLockedRename("Renamed"))
	f.Unlock()
	if !errors.Is(err, stop) || len(tl.Writes) != 0 || len(asked) != 1 || !strings.HasSuffix(asked[0], "main/_tasks/tasks.json") || f.text(t, "main/_tasks/tasks.json") != before {
		t.Fatalf("a stopped plan: %v, %d writes, asked %q", err, len(tl.Writes), asked)
	}
	f.StopEach(nil)
	if _, perr, lerr := planLockedLand(t, f, "alice", "Renamed", nil); perr != nil || lerr != nil {
		t.Fatal(perr, lerr)
	}
	if got := f.Open(asker.User("alice")); len(got) != 1 || got[0].Title != "Renamed" {
		t.Errorf("after the stop is gone: %+v", got)
	}
}
