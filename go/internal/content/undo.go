// Undo from Changes, where pages and tasks meet: the operation
// (UndoChangesOp), its check (CheckUndo), its plan (PlanUndo: the pages'
// and uploads' half with the tasks' half, TaskUndoPlan in taskundo.go) and
// its landing in one commit (ApplyUndo, landUndo, with the tasks put back
// under the task files' lock, TaskUndoLocked). What an undo asks and
// refuses of pages and uploads, and its plan's type, are pageopsundo.go's.

package content

import (
	"cmp"
	"errors"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	taskspkg "zonewiki/internal/tasks"
)

// UndoChangesOp undoes changes of the wiki, commits by their versions:
// every page they changed is as it was before them, and every task, in one
// commit ("Undo <version>: <what it said>", "Undo N changes: …"), which is
// a change like any other and can be undone too. Its uploads too: one it
// added is taken away, one it replaced or deleted written back, byte for
// byte (OpenAt). A change is undone whole or not at all, and only where
// that loses nothing and is the user's to do:
//   - it changed only pages, uploads (UploadOf) and tasks' files
//     (taskfiles.Store.FileOwner; not a task's files, and of a list's
//     registry only a tag's name in its settings, which alone goes back:
//     TagSettingsUndoPlan),
//     each one user sees (a change user doesn't see all of is no change to
//     them: refused as missing; so is one with no file of its own, an
//     empty commit or a merge), each page one they may write, each upload
//     one they may upload there (MayUndoUpload);
//   - it moved no page (a rename is undone by renaming back, which asks
//     who may: Pages.checkReaders);
//   - it is among its store's latest history.UndoWindow commits, as Changes offers
//     it (UndoRefusal says these rules, for both);
//   - no page or upload it changed was changed since by a commit that
//     isn't among those undone, or holds what isn't committed yet: the undo
//     would take that along;
//   - what the uploads written back add fits the wiki (CheckRoom);
//   - each task it changed is as the changes left it, and is the user's to
//     put back (TaskUndoLocked, MayUndoTask), each setting likewise
//     (TagSettingsUndoLocked).
//
// check, when given, is asked with the pages before anything is written
// (the MCP tool's guides).
func (cn *Content) UndoChangesOp(ph shared.PagesHeld, user access.Asker, versions []storage.VersionAt, suffix commitwords.Subject, check func(slugs []string) error) (*history.Undone, error) {
	if err := cn.CheckHeld(ph, "UndoChangesOp"); err != nil {
		return nil, err
	}
	plan, err := cn.undoPlanOf(user, versions)
	if err != nil {
		return nil, err
	}
	if check != nil {
		if err := check(plan.Done.Pages()); err != nil {
			return nil, err
		}
	}
	if err := cn.CheckRoom(plan.Grows); err != nil {
		return nil, err
	}
	return cn.ApplyUndo(ph, user, plan, suffix)
}

// undoPlanOf: what undoing the changes versions name takes, as user asks
// it (undoAsked, planUndo), or why it can't be done.
func (cn *Content) undoPlanOf(user access.Asker, versions []storage.VersionAt) (*pages.UndoPlan, error) {
	if !cn.Cfg.Caps.History {
		return nil, refusal.RefuseAs(refusal.RefusedNotFound, pages.MsgPageNoHistory)
	}
	if len(versions) == 0 || len(versions) > pages.UndoMost {
		return nil, refusal.Refuse(pages.MsgUndoHowMany, pages.UndoMost)
	}
	asked, err := cn.UndoAsked(user, versions)
	if err != nil {
		return nil, err
	}
	return cn.PlanUndo(asked)
}

// CheckUndo: why UndoChangesOp of the same changes would be refused now,
// nil when it would go on; nothing is written. Changes says an undo's
// refusal again from it, of the changes' versions alone.
func (cn *Content) CheckUndo(user access.Asker, versions []storage.VersionAt) error {
	plan, err := cn.undoPlanOf(user, versions)
	if err != nil {
		return err
	}
	if err := cn.CheckRoom(plan.Grows); err != nil {
		return err
	}
	if len(plan.Tasks)+len(plan.Lists) > 0 {
		cn.TaskFiles.Lock()
		defer cn.TaskFiles.Unlock()
		_, err := cn.undoTasksLocked(user, plan)
		return err
	}
	return nil
}

// undoTasks: what an undo writes under the task files' lock: the tasks put
// back (nil: none are), and the settings (nil likewise).
type undoTasks struct {
	tasks    *tasklogic.TaskUndoWrite
	settings *taskspkg.TagSettings
}

// undoTasksLocked: the tasks and settings of plan put back, checked under
// the task files' lock, which the caller holds, nothing written; refused
// where one can't be, and where plan has nothing left to put back.
func (cn *Content) undoTasksLocked(user access.Asker, plan *pages.UndoPlan) (*undoTasks, error) {
	w, n := &undoTasks{}, len(plan.Steps)
	var err error
	if len(plan.Tasks) > 0 {
		if w.tasks, err = cn.TaskUndoLocked(user, plan.Tasks); err != nil {
			return nil, err
		}
		n += len(w.tasks.Back) + len(w.tasks.Gone) + len(w.tasks.Returned)
	}
	if len(plan.Lists) > 0 {
		if w.settings, err = cn.TagSettingsUndoLocked(user, plan.Lists); err != nil {
			return nil, err
		}
		n += w.settings.Changed
	}
	if n == 0 {
		return nil, refusal.RefuseAs(refusal.RefusedUnchanged, pages.MsgUndoAlreadyPagesAndTasks)
	}
	return w, nil
}

// planUndo: what undoing the changes asked for takes, store by store in
// key order: each page and upload as it was before the oldest of them
// that changed it, where nothing but these changes changed it since and
// it holds nothing uncommitted; each task as before the first of them
// that changed it, read from the history (TaskUndoPlan), and each setting
// a tag's rename changed (TagSettingsUndoPlan). Refused where
// there is nothing left to put back, and where uploads' bytes go back in
// more than one store (UploadsInOneStore). Nothing is written.
func (cn *Content) PlanUndo(a *pages.UndoAsk) (*pages.UndoPlan, error) {
	plan := &pages.UndoPlan{Commits: a.Commits, Done: &history.Undone{}}
	for _, key := range a.Stores() {
		if err := plan.Files(cn.Pages, a, key); err != nil {
			return nil, err
		}
	}
	if err := plan.UploadsInOneStore(); err != nil {
		return nil, err
	}
	var err error
	if len(a.Tasks) > 0 {
		if plan.Tasks, err = cn.TaskUndoPlan(a.Changing(a.Tasks), a.Tasks); err != nil {
			return nil, err
		}
	}
	if len(a.Lists) > 0 {
		if plan.Lists, err = cn.TagSettingsUndoPlan(a.Changing(a.Lists), a.Lists); err != nil {
			return nil, err
		}
	}
	if len(plan.Steps)+len(plan.Tasks)+len(plan.Lists) == 0 {
		if len(a.Tasks) > 0 {
			return nil, refusal.RefuseAs(refusal.RefusedUnchanged, pages.MsgUndoAlreadyPagesAndTasks)
		}
		return nil, refusal.RefuseAs(refusal.RefusedUnchanged, pages.MsgUndoAlreadyPages)
	}
	return plan, nil
}

// applyUndo does what plan says, in one commit: the tasks (and settings) checked and put
// back under the task files' lock, the uploads checked once more under
// theirs, then every page and upload written.
func (cn *Content) ApplyUndo(ph shared.PagesHeld, user access.Asker, plan *pages.UndoPlan, suffix commitwords.Subject) (*history.Undone, error) {
	if err := cn.CheckHeld(ph, "ApplyUndo"); err != nil {
		return nil, err
	}
	done := plan.Done
	var tw *undoTasks
	if len(plan.Tasks)+len(plan.Lists) > 0 {
		// The task files' lock before the first page is written (the page lock,
		// then TaskFiles.Lock, then CommitMu): the tasks are checked
		// exactly, and the pages go into the tasks' commit.
		cn.TaskFiles.Lock()
		defer cn.TaskFiles.Unlock()
		var err error
		if tw, err = cn.undoTasksLocked(user, plan); err != nil {
			return nil, err
		}
		if t := tw.tasks; t != nil {
			done.TasksBack, done.TasksGone, done.TasksReturned = t.Back, t.Gone, t.Returned
		}
		if tw.settings != nil {
			done.Settings = tw.settings.Changed
		}
	}
	if len(done.FilesBack)+len(done.FilesGone) > 0 {
		// Each upload still as these changes left it in the history (one
		// changed since by a commit, or holding what isn't committed, is
		// refused); its write rests on the plan's stamp of it, under the
		// store's lock, so one uploaded meanwhile isn't overwritten.
		if err := cn.UploadsAsLeft(plan); err != nil {
			return nil, err
		}
	}
	// The undo's commit as git named it when it made it, under CommitMu:
	// HEAD by now may be another's commit, made right after.
	key, sha, rest, err := cn.landUndo(ph, user, plan, tw, suffix)
	done.Rest = rest
	if err == nil && sha != "" {
		done.Sha, _, _ = cn.CommitOf(storage.VersionAt{Store: key, ID: storage.Version(sha)})
	}
	return done, err
}

// landUndo: the plan's pages and uploads written or taken away by user,
// and the tasks and settings of tw put back (nil: none; planned under the
// task files' lock the caller holds, planUndoTasks), in one landing (LandFiles): all
// or none, each resting on the plan's read of it, so one changed since is
// not written over (refused as changed since, nothing written); an
// upload's bytes streamed from the history (its body). Nothing is
// written outside the store. Its message: the plan's, with the door's
// suffix. Where the files lie in several stores, a sequence
// (store.SequenceUndo): a part per store, each saying the changes made
// there (MessageIn) and the tasks of its files (undoPartTasks); every
// Expect read before the first. The version made: the first part's,
// with its store. Where a later part wasn't made (pending for the start,
// left as changed, or written and not committed) after the first was, the
// undo is made: no error, and what becomes of the rest (Undone's Rest;
// what the parts left would have undone in Undone's Left, out of its
// lists), the error logged; where a part made isn't committed either, that
// error too.
func (cn *Content) landUndo(ph shared.PagesHeld, user access.Asker, plan *pages.UndoPlan, tw *undoTasks, suffix commitwords.Subject) (storage.StoreKey, string, history.UndoRest, error) {
	files := make([]shared.FileLand, len(plan.Steps))
	for i, s := range plan.Steps {
		files[i] = shared.FileLand{Path: s.Path, Text: s.Text, Body: s.Body, Size: s.Size, At: s.At}
	}
	var tasks taskfiles.TaskLanding
	if tw != nil {
		var err error
		if tasks, err = cn.planUndoTasks(user, tw); err != nil {
			return "", "", "", tasksChangedMeanwhile(err)
		}
		if len(files)+len(tasks.Writes) == 0 {
			return "", "", "", nil
		}
	}
	partTasks := cn.undoPartTasks(tasks, plan.Tasks)
	seq := &store.Sequence{Kind: store.SequenceUndo, Say: func(p store.SequencePart) commitwords.Subject { return plan.MessageIn(p.Key) }, Tasks: partTasks}
	written, landed, err := cn.LandFiles(ph, files, shared.FileWrites{Tasks: tasks, Sequence: seq}, store.Landing{User: user.Name, Message: plan.Message() + suffix, AsksNoRoom: true})
	if tasks.Settle != nil {
		tasks.Settle(landed.D, err)
	}
	if len(written) > 0 {
		cn.ForgetUsage()
	}
	plan.Done.Written = cn.seenWritten(user, landed.D)
	if cn.ChangedMeanwhile(err) {
		return "", "", "", cn.undoChangedRefusal(plan, tw)
	}
	if err != nil && plan.Unread != "" && !pagefiles.WrittenAnyway(err) {
		return "", "", "", refusal.RefuseAs(refusal.RefusedConflict, pages.MsgUndoFileUnreadable, plan.Unread) // logged by the landing
	}
	key := plan.Commits[0].Sha.Store // landed as one: in the changes' one store
	if landed.Sequence.ID != "" && len(landed.D.Written) > 0 {
		key, _, _ = cn.HistoryOfRel(landed.D.Written[0]) // the first part's first file
	}
	if rest := undoRest(landed.Sequence, landed.Version, err); rest != "" { // a part made, its rest not (yet): done
		oplog.Logf("an undo by %s made in part: %v", user.Name, err)
		if rest != history.UndoRestUnfinished {
			plan.Done.Left = cn.undoLeftOut(plan, tasks, partTasks, landed.D.Written, landed.Sequence.Pending)
			cn.undoSettingsLeft(plan, tasks, tw, landed.D.Written, landed.Sequence.Pending)
		}
		return key, landed.Version, rest, partUncommitted(landed.Sequence, err)
	}
	return key, landed.Version, "", err
}

// planUndoTasks: the landing of w's tasks and settings, the registries
// last (withTagSettings), what a hand left in those files committed first
// in its writer's name.
func (cn *Content) planUndoTasks(user access.Asker, w *undoTasks) (tasks taskfiles.TaskLanding, err error) {
	if w.tasks != nil {
		if tasks, err = cn.TaskFiles.PlanBothLocked(user, w.tasks.Active, w.tasks.Closed); err != nil {
			return tasks, err
		}
	}
	if w.settings == nil {
		return tasks, nil
	}
	if tasks, err = cn.withTagSettings(user, w.settings, tasks); err != nil {
		return tasks, err
	}
	if err = cn.CatchUpTaskFiles(tasks); err != nil {
		tasks.Settle(storage.Landed{}, err) // what the plan noted of tasks put back, no longer
	}
	return tasks, err
}

// undoSettingsLeft: the settings an undo would have put back in the parts
// of a sequence that were left (undoLeftOut's), counted in Done's Left and
// taken out of what it says was undone.
func (cn *Content) undoSettingsLeft(plan *pages.UndoPlan, tasks taskfiles.TaskLanding, tw *undoTasks, written []string, pending []storage.StoreKey) {
	if tw == nil || tw.settings == nil {
		return
	}
	n := 0
	for _, w := range tasks.Writes {
		owner, isLists := cn.TaskFiles.ListsOwner(w.Rel)
		if key, _, err := cn.HistoryOfRel(w.Rel); isLists && err == nil && !slices.Contains(written, w.Rel) && !slices.Contains(pending, key) {
			n += tw.settings.ChangedOf(owner)
		}
	}
	if n > 0 {
		plan.Done.Settings -= n
		plan.Done.Left = append(plan.Done.Left, history.SettingsCount(n))
	}
}

// seenWritten: the files a landing wrote that user sees, from the wiki's
// folder: what a door may name to them and ask git of (Shared.GitIgnored).
func (cn *Content) seenWritten(user access.Asker, d storage.Landed) []string {
	return slices.DeleteFunc(slices.Clone(d.Written), func(rel string) bool { return !cn.CanSeePath(user, rel) })
}

// partUncommitted: err, the answer of a sequence s made in part (an undo's, a
// tag's rename's), where a part of it, whichever, is in place and not
// committed, which is said beside what isn't made; nil where every part made
// has its version, and where every part is in place.
func partUncommitted(s store.SequenceLanded, err error) error {
	if s.InPart(err) && errors.Is(err, storage.ErrNotCommitted) {
		return err
	}
	return nil
}

// leftUnsure: err ended the sequence s (an undo's, a tag's rename's) at a
// later part that gains, written but not known to be there for good
// (storage.ErrUnsure): its files hold the change, uncommitted, and none is
// known to be changed. Not where a loss alone is so, which is in place.
func leftUnsure(s store.SequenceLanded, err error) bool {
	return len(s.Left) == 0 && errors.Is(err, storage.ErrChanged) && errors.Is(err, storage.ErrUnsure)
}

// undoRest: of an undo's sequence seq whose first part made the version
// made ("": in place, not committed), and whose landing answered err, what
// becomes of the parts not made, or made without a version beside one that
// has (Undone's Rest); "" where all were, or none.
func undoRest(seq store.SequenceLanded, made string, err error) history.UndoRest {
	switch {
	case !seq.InPart(err) && (seq.ID == "" || made == "" || !pagefiles.WrittenAnyway(err)):
		return ""
	case leftUnsure(seq, err):
		return history.UndoRestUnsure
	case len(seq.Left) > 0 || errors.Is(err, storage.ErrChanged): // a loss left, or a gain (and what came after it)
		return history.UndoRestLeft
	}
	return history.UndoRestUnfinished
}

// undoPartTasks: the tasks a sequence's part of an undo names in its
// trailers (store.Sequence's Tasks), of those tasks touched: each where
// the part writes its owner's task file, as undo has it (the owner it
// puts it back to, or that it takes it from: both, where they differ);
// nil where it puts back no task.
func (cn *Content) undoPartTasks(tasks taskfiles.TaskLanding, undo []*tasklogic.TaskUndo) func(rels []string) []string {
	if len(tasks.Touched) == 0 {
		return nil
	}
	owners := map[string][]taskfiles.Owner{}
	for _, u := range undo {
		for _, t := range []*taskmodel.Task{u.To, u.Left} {
			if t != nil {
				owners[u.ID] = append(owners[u.ID], t.Owner)
			}
		}
	}
	return func(rels []string) []string {
		var ids []string
		for _, rel := range rels {
			o, ok := cn.TaskFiles.FileOwner(rel)
			if !ok {
				continue
			}
			for _, id := range tasks.Touched.IDs() {
				if slices.Contains(owners[id], o) && !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
		}
		return ids
	}
}

// undoLeftOut: what plan would have undone in the parts of a sequence
// that were left (as a file there changed meanwhile), by name: the
// pages, uploads and task files not written whose store isn't pending
// (finished at the next start), and of the task files their tasks
// (partTasks; "the task" and its title), each taken out of what plan's
// Done says was undone.
func (cn *Content) undoLeftOut(plan *pages.UndoPlan, tasks taskfiles.TaskLanding, partTasks func([]string) []string, written []string, pending []storage.StoreKey) []string {
	left := func(key storage.StoreKey, rel string) bool {
		return !slices.Contains(written, rel) && !slices.Contains(pending, key)
	}
	names := plan.LeftOut(left)
	if partTasks == nil {
		return names
	}
	var rels []string
	for _, w := range tasks.Writes {
		if key, _, err := cn.HistoryOfRel(w.Rel); err == nil && left(key, w.Rel) {
			rels = append(rels, w.Rel)
		}
	}
	ids, d := partTasks(rels), plan.Done
	for _, u := range plan.Tasks {
		if title := u.Title().String(); slices.Contains(ids, u.ID) {
			names = append(names, "the task "+title)
			not := func(list []string) []string {
				return slices.DeleteFunc(list, func(t string) bool { return t == title })
			}
			d.TasksBack, d.TasksGone, d.TasksReturned = not(d.TasksBack), not(d.TasksGone), not(d.TasksReturned)
		}
	}
	return names
}

// undoChangedRefusal: an undo the store found a file of not as the plan
// read it, nothing written: refused as changed since, naming the first
// page whose stamp isn't the plan's; where none is seen to differ now and
// it puts tasks or settings back (tw), a file of theirs changed since it was read
// (errTasksChangedMeanwhile); else the first page.
func (cn *Content) undoChangedRefusal(plan *pages.UndoPlan, tw *undoTasks) error {
	first := ""
	for _, s := range plan.Steps {
		first = cmp.Or(first, s.Slug)
		if at, err := cn.UndoStampNow(s); err != nil && !errors.Is(err, storage.ErrNotExist) || at != s.At {
			return refusal.RefuseAs(refusal.RefusedConflict, pages.MsgUndoChangedSince, s.Slug)
		}
	}
	if tw != nil {
		return errTasksChangedMeanwhile
	}
	return refusal.RefuseAs(refusal.RefusedConflict, pages.MsgUndoChangedSince, first)
}
