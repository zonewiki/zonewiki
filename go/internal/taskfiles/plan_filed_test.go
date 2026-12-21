package taskfiles

import (
	"context"
	"errors"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// planFiledLand: PlanFiledLocked of owners with mend, the registries regs
// taken along (WithPendingLocked), landed by the test as one landing and
// settled; the plan's error, the landing's.
func planFiledLand(t *testing.T, f *fixture, owners []Owner, mend func(*Task), regs ...string) (TaskLanding, error, error) {
	t.Helper()
	tl, err := f.PlanFiledLocked(owners, mend)
	if err == nil {
		tl, err = f.WithPendingLocked(tl, regs...)
	}
	if err != nil {
		return tl, err, nil
	}
	if len(tl.Writes) == 0 {
		return tl, nil, nil
	}
	d, lerr := f.lander.Land(context.Background(), storage.Landing{User: "alice", Message: "Rename", Writes: tl.Writes, Expect: tl.Expect, Placing: tl.Placing})
	tl.Settle(d, lerr)
	return tl, nil, lerr
}

// planFiledRetitle: a mend that titles every task title.
func planFiledRetitle(title string) func(*Task) {
	return func(t *Task) { t.Title = title }
}

// PlanFiledLocked plans the filing of owners' tasks with what mend
// changes, nothing written before the caller's landing, the registry
// pended beside it landed first and no longer pending; a plan that
// changes nothing writes nothing.
func TestAPlannedFilingLandsWithTheRegistries(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
	f.Lock()
	defer f.Unlock()
	if tl, perr, lerr := planFiledLand(t, f, []Owner{taskmodel.SharedOwner()}, nil); perr != nil || lerr != nil || len(tl.Writes) != 0 {
		t.Errorf("a filing that changes nothing: %v, %v, %+v", perr, lerr, tl.Writes)
	}
	reg := f.ReadLists(taskmodel.SharedOwner())
	reg.Pinned = append(reg.Pinned, "board")
	regs, err := f.WriteListsOf(taskmodel.SharedOwner(), reg)
	if err != nil || len(regs) != 1 {
		t.Fatal(regs, err)
	}
	before := f.text(t, "main/_tasks/tasks.json")
	tl, err := f.PlanFiledLocked([]Owner{taskmodel.SharedOwner()}, planFiledRetitle("Filed"))
	if err != nil || len(tl.Writes) != 1 || f.text(t, "main/_tasks/tasks.json") != before {
		t.Fatalf("planned: %v, %+v", err, tl.Writes)
	}
	tl, err = f.WithPendingLocked(tl, regs...)
	if err != nil || len(tl.Writes) != 2 || tl.Writes[0].Rel != "main/_tasks/lists.json" || !tl.Writes[0].Durable {
		t.Fatalf("with the registry: %v, %+v", err, tl.Writes)
	}
	d, lerr := f.lander.Land(context.Background(), storage.Landing{User: "alice", Message: "Rename", Writes: tl.Writes, Expect: tl.Expect, Placing: tl.Placing})
	tl.Settle(d, lerr)
	if got := f.Open(asker.User("alice")); lerr != nil || len(got) != 1 || got[0].Title != "Filed" || f.Pending(regs...) {
		t.Errorf("after the landing: %v, %+v, still pending %v", lerr, got, f.Pending(regs...))
	}
}

// An owner whose files can't be read refuses the filing whole: nothing
// planned of the others either, never a filing without it.
func TestAPlannedFilingRefusesAnUnreadableOwner(t *testing.T) {
	f := newStore(t, "alice")
	mine := taskmodel.UserOwner("alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), ""), task("p1", mine, "")}, nil, "Make")
	f.put(t, "~/alice/home/_tasks/tasks.json", "{not json\n")
	f.Lock()
	defer f.Unlock()
	tl, perr, lerr := planFiledLand(t, f, []Owner{taskmodel.SharedOwner(), mine}, planFiledRetitle("Filed"))
	if perr == nil || lerr != nil || len(tl.Writes) != 0 || f.Open(asker.User("alice"))[0].Title == "Filed" {
		t.Errorf("an unreadable owner: %v, %v, %+v", perr, lerr, tl.Writes)
	}
}

// A path handed to WithPendingLocked that is no pending registry
// refuses it, nothing taken along as it lies; a registry pended whose
// landing is refused stays pending (dropped at Unlock).
func TestPendingRegistriesAreTheOnlyOnesTakenAlong(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
	f.Lock()
	defer f.Unlock()
	if tl, err := f.WithPendingLocked(TaskLanding{}, f.ListsPath(taskmodel.SharedOwner())); err == nil || len(tl.Writes) != 0 {
		t.Errorf("a registry not pending: %v, %+v", err, tl.Writes)
	}
	reg := f.ReadLists(taskmodel.SharedOwner())
	reg.Pinned = append(reg.Pinned, "board")
	regs, err := f.WriteListsOf(taskmodel.SharedOwner(), reg)
	if err != nil {
		t.Fatal(err)
	}
	f.put(t, "main/_tasks/lists.json", "{}\n")
	_, perr, lerr := planFiledLand(t, f, nil, nil, regs...)
	if perr != nil || !errors.Is(lerr, storage.ErrChanged) || !f.Pending(regs...) || f.text(t, "main/_tasks/lists.json") != "{}\n" {
		t.Errorf("refused: %v, %v, pending %v", perr, lerr, f.Pending(regs...))
	}
}
