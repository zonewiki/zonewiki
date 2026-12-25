// This file: a task write planned for a landing another package makes:
// a move's landing takes the task files whose links it re-points with
// its pages (PlanLocked), and Zonewiki's landing of another place takes
// that place's task files, rewritten where they lie (PlanFilesLocked),
// as a tag's rename takes those of the places the user writes in.

package taskfiles

import (
	"errors"
	"fmt"
	"slices"
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
)

// TaskLanding: a task write planned (PlanLocked), for a landing the
// caller makes with its own writes: the task files' writes in their
// order, barriers kept (Durable), with what goes along with the tasks
// filed under another owner (Carry) after them; the stamps they rest on;
// Placing, the landing's (the view held while the store places them);
// Settle, called once with what the landing returned (the parse cache
// and the read basis after it); and the tasks it changes, each with its
// files' rels, for the commit's trailers (Touched: a landing across
// stores names in each part only the tasks of its files, Touches.In).
type TaskLanding struct {
	Writes  []storage.Write
	Expect  []storage.Expect
	Placing func() (placed func())
	Settle  func(d storage.Landed, err error)
	Touched Touches
}

// PlanLocked plans the write of the tasks of owners (of user's) that
// change makes changes to, not landing it: owners' open and closed tasks
// read for a write (ReadForWriteLocked's read, of owners alone), change
// called on each (true: it changed it), then written as WriteBothLocked
// writes them (writeLocked, refused whole where user doesn't write in a
// space whose files it changes), only owners' files planned: a file of
// another owner's is neither read nor written. The caller lands
// TaskLanding's writes with its own, in one landing whose Placing is
// TaskLanding's, then calls Settle, all under Lock. A view held is given
// back first, as landTasks does. No task changed, or a write that
// changes no file, gives no writes; a file of owners' that can't be read
// refuses the plan (err), never read as no tasks.
func (s *Store) PlanLocked(user asker.Asker, owners []Owner, change func(*Task) bool) (TaskLanding, error) {
	if err := s.mayWrite(user); err != nil {
		return TaskLanding{}, err
	}
	mine := s.Owners(user)
	owners = slices.DeleteFunc(slices.Clone(owners), func(o Owner) bool { return !slices.Contains(mine, o) })
	active, closed, err := s.readForWrite(user, owners)
	if err != nil {
		return TaskLanding{}, err
	}
	changed := false
	for _, t := range slices.Concat(active, closed) {
		changed = change(t) || changed
	}
	if !changed {
		return TaskLanding{}, nil
	}
	tl, err := s.writeLocked(user, active, closed, true)
	return s.plannedLanding(tl, err)
}

// PlanBothLocked plans, not landing it, the write WriteBothLocked makes
// (user's open tasks and every closed task, as they are to be, filed by
// owner and month, writeLocked over Owners(user)): an undo with tasks,
// whose pages and uploads land with them (content's ApplyUndo). The
// caller lands, Placing and Settle as for PlanLocked, under Lock; a write
// that changes no file gives no writes.
func (s *Store) PlanBothLocked(user asker.Asker, active, closed []*Task) (TaskLanding, error) {
	if err := s.mayWrite(user); err != nil {
		return TaskLanding{}, err
	}
	tl, err := s.writeLocked(user, active, closed, true)
	return s.plannedLanding(tl, err)
}

// plannedLanding: tl, planned by writeLocked (err: refused), as the
// TaskLanding the caller lands: a view held given back, StopEach's stop
// asked before each task file (stopped: refused there, nothing planned),
// the files the tasks moved carry along after its writes (carry); the
// tasks it puts back where an open move took them from given back
// (giveBack: refused where that can't be noted), and no longer where
// the caller's landing was refused whole (Settle: backRefused); a move
// whose files it took over closed after (Settle: closeGivenBack), as
// landBack does.
func (s *Store) plannedLanding(tl *taskLanding, err error) (TaskLanding, error) {
	if err != nil {
		s.Touched()
		return TaskLanding{}, err
	}
	s.Release()
	moved := s.moved()
	if err := s.stopped(tl); err != nil {
		s.Touched()
		return TaskLanding{}, err
	}
	carried, carriedExpect, err := s.carry(tl, moved)
	touched := s.touches()
	if err == nil {
		err = s.giveBack(tl.back, true) // the caller lands it next, under Lock
	}
	if err != nil {
		return TaskLanding{}, err
	}
	writes, expect := tl.with(carried, carriedExpect)
	return TaskLanding{
		Writes:  writes,
		Expect:  expect,
		Placing: s.placing(tl),
		Settle: func(d storage.Landed, err error) {
			s.settle(tl, d, err)
			s.backRefused(tl, "a planned task write", d, err)
			if placedSome(err) {
				s.closeGivenBack(storage.Landing{Writes: writes, Expect: expect})
			}
		},
		Touched: touched,
	}, nil
}

// PlanFilesLocked plans the files given (its callers held by the root
// guard TestOnlyTheseReadEveryonesTasks: shared's LandPlace, as
// Zonewiki's own write of the links a move or a note's append re-points
// in another place, no user's rule asked; RenameTagOp, of the files of
// the owners the user writes in), each rewritten where it is by change (true: it changed
// the task; given the file's owner), not landing it: each file read for
// the write (basisPeek: its stamp is what the landing expects, so a hand
// edit after this read refuses it), only those whose tasks change
// written, no task moved to another file. A file that can't be read is
// left as it lies, never read as no tasks: unread names each (its path),
// the others planned all the same; so is one whose old copies of moved tasks
// can't be dropped now (mayDrop). err: a plan that failed, nothing
// planned. The caller lands, Placing and Settle as for PlanLocked,
// under Lock.
func (s *Store) PlanFilesLocked(files []File, change func(Owner, *Task) bool) (tl TaskLanding, unread, err error) {
	var plan []planned
	var all []*Task
	var errs []error
	for _, f := range files {
		held, err := s.basisPeek(f.Path)
		old := held
		if err == nil {
			old, err = s.withoutSuperseded(f.Path, held) // an old copy is no one's to rewrite
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.Path, err))
			continue
		}
		tasks, changed := make([]*Task, len(old)), false
		for i, t := range old {
			tasks[i] = t.Clone()
			changed = change(f.Owner, tasks[i]) || changed
		}
		if changed {
			if err := s.mayDrop(f.Path, held, old); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", f.Path, err))
				continue
			}
			plan, all = append(plan, planned{path: f.Path, owner: f.Owner, tasks: tasks, stays: true}), append(all, tasks...)
		}
	}
	unread = errors.Join(errs...)
	if len(plan) == 0 {
		return TaskLanding{}, unread, nil
	}
	w, err := s.writePlanned(plan, all, false, false)
	if err != nil {
		s.Touched()
		return TaskLanding{}, unread, err
	}
	return TaskLanding{
		Writes:  w.writes,
		Expect:  w.expect,
		Placing: s.placing(w),
		Settle:  func(d storage.Landed, err error) { s.settle(w, d, err) },
		Touched: s.touches(),
	}, unread, nil
}

// PlanFiledLocked plans, not landing it, what FileMendedLocked lands:
// every task of owners filed in the folder of its list (fileOwners), each
// first handed to mend (a copy, which it may change), from owners' files
// as read now (readOwnerStrict, as Everyone: content's list rename, held
// by the root guard TestOnlyTheseReadEveryonesTasks); a file whose tasks
// end as they were is not written. An owner whose files can't be read or
// listed refuses the plan whole (err), never planned without it. The
// caller lands, Placing and Settle as for PlanLocked, under Lock.
func (s *Store) PlanFiledLocked(owners []Owner, mend func(*Task)) (TaskLanding, error) {
	tl, err := s.fileOwners(owners, false, mend, nil)
	return s.plannedLanding(tl, err)
}

// WithPendingLocked: tl with the registries regs (paths of registries
// pending: WriteListsOf, WriteListsLocked) in the same landing, first,
// each a Durable write of its text expecting the file as it was when
// first pended; Settle also marks them landed where they were placed
// (landedRegistries; kept pending, for the drop at Unlock, where the
// landing was refused), Placing the view held where tl has none. A path
// of regs that is no pending registry refuses it (err): nothing is
// written above the store, so it is no file to take along as it is.
func (s *Store) WithPendingLocked(tl TaskLanding, regs ...string) (TaskLanding, error) {
	writes, expect, also, rels, err := s.alsoLanding(regs)
	if err == nil && len(also) > 0 {
		err = fmt.Errorf("task files: %s is no registry pending", also[0])
	}
	if err != nil || len(writes) == 0 {
		return tl, err
	}
	settle := tl.Settle
	tl.Writes, tl.Expect = slices.Concat(writes, tl.Writes), slices.Concat(expect, tl.Expect)
	if tl.Placing == nil {
		tl.Placing = s.placing(&taskLanding{})
	}
	tl.Settle = func(d storage.Landed, err error) {
		if settle != nil {
			settle(d, err)
		}
		s.landedRegistries(rels, d, err)
	}
	return tl, nil
}

// RegistriesLast: tl (WithPendingLocked's) with its registries written
// after its task files, the last of them alone Durable: one round of a
// landing across stores, so one version in each, every store's part
// synced whole (a Durable write syncs what is before it; a part whose
// round ends at one ends with one). Only for a landing where the order of
// registries and task files says nothing: no list and no task comes, goes
// or changes its name in it.
func (s *Store) RegistriesLast(tl TaskLanding) TaskLanding {
	var files, regs []storage.Write
	for _, w := range tl.Writes {
		if _, ok := s.ListsOwner(w.Rel); !ok {
			files = append(files, w)
			continue
		}
		w.Durable = false
		regs = append(regs, w)
	}
	if len(regs) > 0 {
		regs[len(regs)-1].Durable = true
	}
	tl.Writes = append(files, regs...)
	return tl
}
