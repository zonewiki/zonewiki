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
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	taskspkg "zonewiki/internal/tasks"
)

// UndoChangesOp undoes changes of the wiki, commits by their versions:
// every page they changed is as it was before them, and every task, in one
// commit ("Undo <version>: <what it said>", "Undo N changes: …"), which is
// a change like any other and can be undone too. Its uploads too: one it
// added is taken away, one it replaced or deleted written back, byte for
// byte (OpenAt). Several changes are of one space: of more, refused before
// anything is planned (UndoAsked). A change is undone whole or not at all,
// and only where that loses nothing and is the user's to do:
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

// planUndo: what undoing the changes asked for takes: each page and upload
// as it was before the oldest of them that changed it, where nothing but
// these changes changed it since and it holds nothing uncommitted; each
// task as before the first of them that changed it, read from the history
// (TaskUndoPlan), and each setting a tag's rename changed
// (TagSettingsUndoPlan). Refused where there is nothing left to put back.
// Nothing is written.
func (cn *Content) PlanUndo(a *pages.UndoAsk) (*pages.UndoPlan, error) {
	plan := &pages.UndoPlan{Commits: a.Commits, Done: &history.Undone{}}
	if err := plan.Files(cn.Pages, a); err != nil {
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
	sha, err := cn.landUndo(ph, user, plan, tw, suffix)
	if err == nil && sha != "" {
		done.Sha, _, _ = cn.CommitOf(storage.VersionAt{Store: plan.Commits[0].Sha.Store, ID: storage.Version(sha)})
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
// suffix. The version made, "" for none. Its files lie in the changes' one
// store: a landing that reached another would be refused, nothing written
// (storage.ErrAcrossStores). The pages are written first (FilesFirst): a
// line cut from a page and made a task, both undone, is back on the page
// before its task goes, should the server be killed between. The mirror, a
// task's words moved to a page, would need the other order: one can't
// serve both.
func (cn *Content) landUndo(ph shared.PagesHeld, user access.Asker, plan *pages.UndoPlan, tw *undoTasks, suffix commitwords.Subject) (string, error) {
	files := make([]shared.FileLand, len(plan.Steps))
	for i, s := range plan.Steps {
		files[i] = shared.FileLand{Path: s.Path, Text: s.Text, Body: s.Body, Size: s.Size, At: s.At}
	}
	var tasks taskfiles.TaskLanding
	if tw != nil {
		var err error
		if tasks, err = cn.planUndoTasks(user, tw); err != nil {
			return "", tasksChangedMeanwhile(err)
		}
		if len(files)+len(tasks.Writes) == 0 {
			return "", nil
		}
	}
	written, landed, err := cn.LandFiles(ph, files, shared.FileWrites{Tasks: tasks, FilesFirst: true}, store.Landing{User: user.Name, Message: plan.Message() + suffix, AsksNoRoom: true, Restores: true})
	if tasks.Settle != nil {
		tasks.Settle(landed.D, err)
	}
	if len(written) > 0 {
		cn.ForgetUsage()
	}
	plan.Done.Written = cn.seenWritten(user, landed.D)
	if err == nil {
		plan.Done.Lost = lostOf(landed.D, plan.Done.Written)
	}
	if cn.ChangedMeanwhile(err) {
		return "", cn.undoChangedRefusal(plan, tw)
	}
	if err != nil && plan.Unread != "" && !pagefiles.WrittenAnyway(err) {
		return "", refusal.RefuseAs(refusal.RefusedConflict, pages.MsgUndoFileUnreadable, plan.Unread) // logged by the landing
	}
	return landed.Version, cn.IgnoredSaid(user, err)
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
		tasks.Settle(storage.Landed{}, err) // the read is spent
	}
	return tasks, err
}

// seenWritten: the files a landing wrote that user sees, from the wiki's
// folder: what a door may name to them and ask git of (Shared.GitIgnored).
func (cn *Content) seenWritten(user access.Asker, d storage.Landed) []string {
	return slices.DeleteFunc(slices.Clone(d.Written), func(rel string) bool { return !cn.CanSeePath(user, rel) })
}

// lostOf: those of written, files d's landing wrote, that it took away though
// its version doesn't name them: git didn't track them, ignored or not.
// Read off the landing, as git status can't tell of a file that is gone
// (Shared.GitIgnored). None without a history, whose landings name every file.
func lostOf(d storage.Landed, written []string) (lost []string) {
	for _, rel := range written {
		if _, there := d.At[rel]; !there && !slices.Contains(d.Changed, rel) {
			lost = append(lost, rel)
		}
	}
	return lost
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
