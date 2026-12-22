// A space's tasks after its folder was renamed with its repository
// (Share… of a private space into a made one, Make private the reverse):
// their files and lists are where they were, now another owner's; what
// that changes in them, the mark of the task files, and who follows its
// lists.

package tasks

import (
	"errors"
	"os"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
)

// SpaceRenamedTasksLocked: what the rename changes in the tasks and lists
// of owner (the space's owner now), planned for user's one commit of
// the rename (the caller lands it with that commit's pages, Placing and
// Settle as for PlanLocked, under the task lock it holds). Into a made
// space (Share…): each of lists (the private space's lists, as its
// move's intent noted them before the rename) with no owners has user as
// its owner, and each task in such a list is shared by user (sharedBy:
// its history says so, and it is user's to do where no one's), as a list
// made shared gives them; a list made in the made space since (general,
// made by a member's task) is no list of the private space's and stays
// as it is. Into a private space (Make private): no list has owners,
// no task is anyone's to do or followed (lists unused). Each task's
// title and description given rewrite's text (the space's own addresses
// re-pointed; nil: none). Each judged from the files as they are, so a
// run after the commit landed plans nothing; the orders stay as they
// are, as the tasks did not change space. A registry or task file that
// can't be read refuses it, never read as none.
func (tk *Tasks) SpaceRenamedTasksLocked(user access.Asker, owner access.Owner, lists []string, rewrite func(string) string) (taskfiles.TaskLanding, error) {
	reg, err := tk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return taskfiles.TaskLanding{}, err
	}
	private := owner.Personal()
	sharing := spaceRenamedListOwners(reg, user, private, lists)
	regs, err := tk.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return taskfiles.TaskLanding{}, err
	}
	tl, err := tk.TaskFiles.PlanLocked(user, []access.Owner{owner}, func(t *access.Task) bool {
		return t.Owner == owner && tk.spaceRenamedTask(t, user, private, sharing, rewrite)
	})
	if err != nil {
		return taskfiles.TaskLanding{}, err
	}
	return tk.TaskFiles.WithPendingLocked(tl, regs...)
}

// spaceRenamedListOwners: reg's lists given their owners after the
// rename (SpaceRenamedTasksLocked): into a made space each of lists with
// none has user, into a private one none has any; the lists made shared,
// whose tasks are shared with them.
func spaceRenamedListOwners(reg *taskfiles.Registry, user access.Asker, private bool, lists []string) map[string]bool {
	sharing := map[string]bool{}
	for _, l := range reg.Lists {
		switch {
		case !private && len(l.Owners()) == 0 && slices.Contains(lists, l.Name):
			l.SetOwners([]string{user.Name})
			sharing[l.Name] = true
		case private && len(l.Owners()) > 0:
			l.SetOwners(nil)
		}
	}
	return sharing
}

// spaceRenamedTask: t changed by the rename (SpaceRenamedTasksLocked):
// its title and description given rewrite's text; shared by user where
// its list is made shared (sharing), or no one's to do or followed into
// a private space. Whether it changed.
func (tk *Tasks) spaceRenamedTask(t *access.Task, user access.Asker, private bool, sharing map[string]bool, rewrite func(string) string) bool {
	changed := false
	if rewrite != nil {
		for _, field := range []*string{&t.Title, &t.Description} {
			if n := rewrite(*field); *field != "" && n != *field {
				*field, changed = n, true
			}
		}
	}
	switch {
	case !private:
		if sharing[t.List] {
			tk.sharedBy(t, user.Name, true)
		}
		return sharing[t.List] || changed
	case t.Assignee == "" && len(t.Followers) == 0:
		return changed
	}
	t.Assignee, t.Followers = "", nil
	return true
}

// RekeyTasksMark: the mark of the task files (tasksUnchecked) names the
// store to where it named from, the commit kept: a repository renamed
// with its folder is where it was, its task files as a start left them;
// so does the commit the mark is to follow next (NoteTaskCommit). A mark
// without from's line is left as it is; one that can't be read is taken
// away, so the next start reads every task file, as without a mark.
func (tk *Tasks) RekeyTasksMark(from, to storage.StoreKey) {
	tk.tasksSetUp.Lock()
	defer tk.tasksSetUp.Unlock()
	if v, ok := tk.tasksSetUp.commits[from]; ok {
		delete(tk.tasksSetUp.commits, from)
		tk.tasksSetUp.commits[to] = v
	}
	b, err := os.ReadFile(tk.TasksCheckedPath())
	switch {
	case errors.Is(err, os.ErrNotExist):
		return
	case err != nil:
		_ = os.Remove(tk.TasksCheckedPath())
		return
	}
	heads := TasksMarkHeads(string(b))
	v, ok := heads[from]
	if !ok {
		return
	}
	delete(heads, from)
	heads[to] = v
	tk.writeTasksMark(heads)
}

// SpaceListFollowsMoved: every list of from is to's now, by the same name
// (a space's folder renamed with its repository): who followed one
// follows it there where they see to's place, and lets go of it where
// they don't, as listFollowsMoved has it for one list. Read from the
// follows themselves, not from a registry, so none is left on from.
// After the settings are swapped (PlaceSeers reads those in effect:
// before, no one sees to's place and every follow would be dropped). A
// user whose follows can't be read keeps theirs on from, said in the
// log: a key of a place no longer there grants nothing. ok false then.
func (tk *Tasks) SpaceListFollowsMoved(from, to access.Owner) (ok bool) {
	if from == to {
		return true
	}
	prefix := shared.ListFollowKey(from, "")
	seers := tk.PlaceSeers(tk.OwnerPlace(to))
	ok = true
	for _, user := range tk.Watchers() {
		done := tk.ChangeWatches(user, func(w *shared.Watched) bool {
			changed := false
			for key, since := range w.Lists {
				name, ok := strings.CutPrefix(key, prefix)
				if !ok {
					continue
				}
				delete(w.Lists, key)
				if slices.Contains(seers, user) {
					w.Lists[shared.ListFollowKey(to, name)] = since
				}
				changed = true
			}
			return changed
		})
		if !done {
			oplog.Logf("%s's follows of the lists of %s couldn't be read or written: kept as they were", user, from)
		}
		ok = ok && done
	}
	return ok
}
