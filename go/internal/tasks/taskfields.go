// What a write's fields do to a task: its text, tags, dates, list, assignee
// and followers, as they are read, checked and logged; and who is told of
// the write (followersTold, toldRoles).

package tasks

import (
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// applyTaskFields applies the field changes in data (not completion); fresh:
// t is a task being created, the only time it may go into a private list.
// own: what is kept in user's own files once t is written.
func (tk *Tasks) applyTaskFields(user access.Asker, t *access.Task, data jsonobj.Obj, fresh bool) (own Own, err error) {
	oldDue, oldStart, oldRec, oldDesc := t.DueDate, t.StartDate, t.Recurrence, t.Description
	if oldRec == nil {
		oldRec = &Recurrence{}
	}
	// In this order: the history logs a due date's change before a start
	// date's, and the recurrence goes by both.
	steps := []func() error{
		func() error { return applyText(t, data) },
		func() error { return tk.applyDate(user, t, data, "due_date", "due", &t.DueDate) },
		func() error { return tasklogic.ApplyOrder(t, data) },
		func() error { return tk.applyList(user, t, data, fresh) },
		func() error { return tk.ApplyAssignee(user, t, data) },               // after its list: a private task has none
		func() error { own, err = tk.applyFollow(user, t, data); return err }, // after its list too: only a shared task is followed
		func() error { return tk.applyDate(user, t, data, "last_done", "", &t.LastDone) },
		func() error { return tk.applyDate(user, t, data, "start_date", "start", &t.StartDate) },
		func() error { return tasklogic.ApplyRecurrence(t, data, oldDue, oldStart, oldRec) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, err
		}
	}
	// Keep and Repeat answer the same question: a keep task never repeats.
	if t.Keep {
		t.Recurrence = nil
	}
	tk.logDescribed(user, t, oldDesc)
	return own, nil
}

// logDescribed logs "described" when a write changed a shared task's
// description: news for who has to do with the task (NewsFor).
// Several in a row by one user are one entry, at the latest: a description
// reworked in three saves is one change to tell. A new task's history
// starts after its fields (CreateTask), so its first description is none.
func (tk *Tasks) logDescribed(user access.Asker, t *access.Task, old string) {
	if t.Description == old || t.Private() {
		return
	}
	if l := len(t.History) - 1; l >= 0 && t.History[l].Event == "described" && t.History[l].By == user.Name {
		t.History = slices.Clone(t.History)
		t.History[l].At = tk.Now().Format("2006-01-02T15:04")
		return
	}
	tk.LogEvent(t, user.Name, "described", "", "")
}

// applyText: a write's title, description, tags (the whole list, or
// add_tags and remove_tags on those t has). Its comments are no field of a
// write: each is added, changed, deleted and put back by itself.
func applyText(t *access.Task, data jsonobj.Obj) error {
	if data.Has("comments") {
		return refusal.Refuse(msgTaskCommentsNotSet)
	}
	if data.Has("title") {
		s, err := tasklogic.AsStr(data["title"], "title")
		if err != nil {
			return err
		}
		if s = strings.TrimSpace(s); s == "" {
			return refusal.Refuse(msgTaskTitleEmpty)
		}
		t.Title = s
	}
	if data.Has("description") {
		t.Description = ""
		if !data.Null("description") {
			s, err := tasklogic.AsStr(data["description"], "description")
			if err != nil {
				return err
			}
			t.Description = strings.TrimSpace(s)
		}
	}
	if data.Has("tags") {
		t.Tags = []string{}
		if !data.Null("tags") {
			tags, err := tasklogic.AsStrList(data["tags"], "tags")
			if err != nil {
				return err
			}
			t.Tags = taskmodel.CleanTags(tags)
		}
	}
	return retagged(t, data)
}

// retagged: a write's add_tags put on t and its remove_tags taken off, as
// TagTasks does: on the tags t has as the write reads it, so that writes at
// once each keep the other's.
func retagged(t *access.Task, data jsonobj.Obj) error {
	var change [2][]string
	for i, k := range []string{"add_tags", "remove_tags"} {
		if data.Has(k) && !data.Null(k) {
			tags, err := tasklogic.AsStrList(data[k], k)
			if err != nil {
				return err
			}
			change[i] = taskmodel.CleanTags(tags)
		}
	}
	if len(change[0])+len(change[1]) > 0 {
		t.Tags = tasksyntax.Retag(t.Tags, change[0], change[1])
	}
	return nil
}

// applyDate: a write's date key into field; a change is logged as event
// ("": not logged).
func (tk *Tasks) applyDate(user access.Asker, t *access.Task, data jsonobj.Obj, key, event string, field *string) error {
	if !data.Has(key) {
		return nil
	}
	d, err := tasklogic.ValidateDate(data[key])
	if err != nil {
		return err
	}
	old := *field
	*field = d
	if event != "" && d != old {
		tk.LogEvent(t, user.Name, event, old, d)
	}
	return nil
}

// applyList: a write's list: the list the task is in, as user names it (a
// ref), or none ("", null, "inbox"): the Inbox. Where a task is kept
// follows its list: in a private list or in its user's Inbox it is theirs
// alone, in a shared list shared. A new task that names no list is in its
// maker's Inbox; it may start in any list. A shared task never goes into a
// private list nor into an Inbox (a shared task is always in a list), and
// one with no Inbox (inboxRefused) puts no task in none. A move to a list of another space (a private task's to a shared
// list too) is made only once it was asked and said yes to
// (TaskMoveAsked), by whoever writes in both. Only a change is checked.
// private is no field of a write: a task is private by its list.
//
//zone:complex 32
func (tk *Tasks) applyList(user access.Asker, t *access.Task, data jsonobj.Obj, fresh bool) error {
	if data.Has("private") {
		return refusal.Refuse(msgTaskPrivateNotSet)
	}
	if !data.Has("list") {
		if !fresh {
			return nil
		}
		// A new task: in its maker's Inbox, which one with none can't
		// write (inboxRefused); a refused new task is written nowhere.
		return tk.intoInbox(user, t)
	}
	ref := ""
	if !data.Null("list") {
		s, err := tasklogic.AsStr(data["list"], "list")
		if err != nil {
			return err
		}
		ref = tasksyntax.CleanList(s)
	}
	l, ok := tk.listWritten(user, ref, fresh)
	if !ok {
		if err := tk.ListUnread(user, ref); err != nil {
			return err // it may be there
		}
		return refusal.Refuse(shared.MsgNoList, ref)
	}
	if l.Name != "" {
		if err := tk.MayWriteTasksAt(user, tk.OwnerPlace(l.Owner)); err != nil {
			return err // said as who it refuses: a viewer, one who reads its space alone
		}
	}
	name, owner := l.Name, l.Owner
	if !fresh && name == t.List && owner == t.Owner {
		return nil
	}
	if name == "" || owner.Personal() {
		// The Inbox, or a private list: user's own, which they have
		// (inboxRefused), never the shared owner's no list.
		if err := tk.inboxRefused(user); err != nil {
			return err
		}
	}
	// A shared task is everyone's or a group's (the place of its list).
	toPrivate, fromPrivate := owner.Personal(), t.Owner.Personal()
	switch {
	case fresh:
	case toPrivate && !fromPrivate && name == "":
		return tasksyntax.ErrSharedListed
	case toPrivate && !fromPrivate:
		return tasksyntax.ErrSharedStays
	}
	if !fresh {
		given, err := tasklogic.WrittenAssignee(user, t, data)
		if err != nil {
			return err
		}
		if err := tk.TaskMoveAsked(user, t, data, tasksyntax.ListInfo{Ref: tasksyntax.ListRef(owner, name), Name: name, Owner: owner}, given); err != nil {
			return err
		}
	}
	// Before t's owner is set, which says where its files are; after the
	// question, so only who writes there is told what is in the way.
	if err := tk.mayFileTaskFiles(t, fresh, owner, name); err != nil {
		return err
	}
	if fresh {
		t.List, t.Owner = name, owner
		return nil
	}
	// Its history says the move, whatever else the write changes.
	tk.changesPlace(t, user.Name, owner, !data.Has("assignee"))
	t.List = name
	tk.logListed(t, user.Name)
	return nil
}

// changesPlace: the task t goes to a list of owner's, by user, alone or with
// its list: where that changes its space, its history says so ("shared",
// takes: sharedBy; "moved"), not where from: who sees it now may not see the
// space it left.
func (tk *Tasks) changesPlace(t *access.Task, user string, owner access.Owner, takes bool) {
	from := t.Owner
	t.Owner = owner
	switch {
	case from.Personal() && !owner.Personal():
		tk.sharedBy(t, user, takes)
	case tk.otherSpace(from, owner):
		tk.LogEvent(t, user, "moved", "", "")
	}
}

// logListed logs "listed": user put the task t, made before, into the shared
// list it is in now, whatever way: news for who follows the list
// (tasklogic.NewsAllIn). It names no list and no space, as "moved" doesn't.
// Not for a task whose list moved with it, which came into none, nor for a
// private one, whose list nobody follows.
func (tk *Tasks) logListed(t *access.Task, user string) {
	if !t.Owner.Personal() {
		tk.LogEvent(t, user, "listed", "", "")
	}
}

// writtenList: the list a write's list ref names among lists
// (ResolveList); for a new task (fresh), where there is none, the list
// general of the place ref addresses, which isn't there yet: a space's
// page's embed starts its new tasks there (buildTasksEmbed), and CreateTask
// makes it with the task (writeNewTaskLocked), with no owners. Its name there
// is tasklogic.GeneralNameIn's (a list that looks like general is it).
// Never for a user's own place or private space; false for any other ref,
// which names no list, as before. Who may put the task there is
// applyList's to ask, as for any list.
func (tk *Tasks) writtenList(user access.Asker, ref string, lists map[string]tasksyntax.ListInfo, fresh bool) (tasksyntax.ListInfo, bool) {
	if l, ok := tasksyntax.ResolveList(ref, lists); ok || !fresh {
		return l, ok
	}
	owner, name, ok := tasksyntax.AddressedList(ref, taskmodel.SharedOwner(), tk.InboxOwner(user))
	if !ok || !tasksyntax.IsGeneral(name) || owner.Personal() {
		return tasksyntax.ListInfo{}, false
	}
	name = tasklogic.GeneralNameIn(owner, lists)
	return tasksyntax.ListInfo{Ref: tasksyntax.ListRef(owner, name), Name: name, Owner: owner}, true
}

// sharedBy: the private task t (its Owner set to none already) is shared
// now, by user: its history says so, and, when the write says nothing of
// who has it (takes), it is given to them: what was theirs stays in their
// My tasks, whatever door shared it (the dialog, a move, a list made shared
// or deleted into a shared one, an assistant). A write that names an
// assignee, or says none, decides for itself (applyAssignee runs next).
func (tk *Tasks) sharedBy(t *access.Task, user string, takes bool) {
	tk.LogEvent(t, user, "shared", "", "")
	if takes && t.Assignee == "" && tk.Settings().Assignable(user) {
		tk.LogEvent(t, user, "assigned", "", user)
		t.Assignee = user
	}
}

// applyAssignee: a write's assignee: a user who can be assigned
// (assignable), "me" for whoever writes, or none ("", null, "none"). Only a
// change is checked, so a task keeps a name that no longer can be assigned
// through every other edit. A private task is its user's own and keeps no
// name: theirs is taken as what it is, anyone else's needs a shared list
// in the same write (applyList runs first). A name the task had
// before (its history says so) is taken back as it is, so an undo of the
// change that replaced a former assignee goes through. An asker with no
// name gives a task to no one.
func (tk *Tasks) ApplyAssignee(user access.Asker, t *access.Task, data jsonobj.Obj) error {
	if !data.Has("assignee") {
		return nil
	}
	name, err := tasklogic.WrittenAssignee(user, t, data)
	if err != nil {
		return err
	}
	if name == t.Assignee {
		return nil
	}
	s := tk.Settings()
	switch {
	case name == "":
	case user.Name == "":
		return refusal.Refuse(msgTaskNamelessAssigns) // nobody to check it for: fail closed
	case t.Owner.Personal() && name == user.Name:
		return nil // its user's own already: a private task is theirs, and no name is written
	case t.Owner.Personal():
		return refusal.Refuse(msgTaskPrivateNotGiven, name)
	case !s.Assignable(name) && !tasklogic.HadAssignee(t, name):
		return refusal.RefuseSaid(refusal.RefusedInvalid, s.NotAssignable(name))
	case !tasklogic.HadAssignee(t, name):
		if err := tk.givenRefused(user, t, name); err != nil {
			return err
		}
	}
	tk.LogEvent(t, user.Name, "assigned", t.Assignee, name)
	t.Assignee = name
	return nil
}

// givenRefused: why user can't give the shared task t to name, nil when
// they can: a task is given only to one who writes in its list's space
// (WritesIn: anyone else wouldn't see it, or couldn't change it), the
// space said by its label, as user, who sees the list, knows it and their
// page calls it (MarkLabel). Who name
// is there, the label and that user sees the space are of one set of
// settings (UnderOneSet); one who doesn't (any more) is told neither.
func (tk *Tasks) givenRefused(user access.Asker, t *access.Task, name string) (err error) {
	p := tk.OwnerPlace(t.Owner)
	tk.UnderOneSet(user, func(s *people.Settings) {
		switch {
		case !tk.SeesTasksAt(user, p):
			err = refusal.RefuseSaid(refusal.RefusedReadOnly, tk.WriteRefused(user, p))
		case tk.WritesIn(s, p, name):
			err = nil
		case len(tk.SeersAmong(s, p, []string{name})) > 0:
			err = refusal.Refuse(MsgTaskAssigneeReads, name, tk.MarkLabel(p, user), t.List)
		default:
			err = refusal.Refuse(MsgTaskAssigneeNotInGroup, name, tk.MarkLabel(p, user), t.List)
		}
	})
	return err
}

// applyFollow: a write's follow: true, who writes follows the task from now
// on; false, no longer. To follow a task is to be told of its news as who
// made it is (NewsFor, tellComment), without it being one's own to do: it
// is in no My tasks for it. Only oneself, as nobody writes under another's
// name (taskby.go): the write names no one. Only a shared task:
// a private one has nobody else. Who follows is the task's (Followers, in
// its file): the news' rule and the mail read the task alone.
//
// Following is a look at the task: what was said before is no news to who
// starts to follow now, so their look is noted (MarkSeen), which writes no
// task. Nothing in the history: that someone follows is news to no one.
// Both are kept once the task is written (own), not here.
func (tk *Tasks) applyFollow(user access.Asker, t *access.Task, data jsonobj.Obj) (own Own, err error) {
	if !data.Has("follow") {
		return nil, nil
	}
	follow, err := tasklogic.AsBool(data["follow"], "follow")
	if err != nil {
		return nil, err
	}
	has := slices.Contains(t.Followers, user.Name)
	// A task in a list the user follows is followed with it: Unfollow is of
	// the task alone (setTaskUnfollowed, in their watch file), and Follow
	// takes that back; the task's followers don't change for it. An Unfollow
	// asks that file only as it writes it: one that can't be read now may
	// say that they follow the list.
	if byList := tk.followsListOf(t, user.Name); byList || !follow && t.List != "" && !t.Private() && user.Name != "" {
		own = Own{func() error { return tk.setTaskUnfollowed(user.Name, t, !follow) }}
		if follow {
			return own, nil
		}
	}
	switch {
	case follow == has:
	case !follow:
		t.Followers = slices.DeleteFunc(slices.Clone(t.Followers), func(n string) bool { return n == user.Name })
		if len(t.Followers) == 0 {
			t.Followers = nil
		}
	case user.Name == "":
		return nil, refusal.Refuse(msgTaskNamelessFollows)
	case t.Owner.Personal():
		return nil, refusal.Refuse(msgTaskPrivateNotFollowed)
	default:
		t.Followers = append(slices.Clone(t.Followers), user.Name)
		own = Own{func() error { tk.MarkSeen(user.Name, t); return nil }}
	}
	return own, nil
}

// followersTold: of the task's followers those who write in its space and
// see it (WritesIn, CanSeeTask): who is told of its news, and whose names
// are shown. One who no longer does (a list narrowed, a group left, a
// space they only read now, where they couldn't let the task go, which
// writes it) stays in the file and is told nothing until they do again,
// as an assignee for whom the task counts as no one's (AssigneeGone).
func (tk *Tasks) followersTold(t *access.Task) []string {
	var out []string
	s := tk.Settings()
	for _, name := range t.Followers {
		if tk.followerTold(s, t, name) {
			out = append(out, name)
		}
	}
	return out
}

// followerTold: the follower of that name is told of the task under the
// settings s (FollowersTold's rule for one name): a user who writes in its
// space and sees it.
func (tk *Tasks) followerTold(s *people.Settings, t *access.Task, name string) bool {
	return s.Users[name] != nil && tk.WritesIn(s, tk.OwnerPlace(t.Owner), name) && tk.CanSeeTask(access.AsUser(name), t)
}

// FollowedBy: the user of that name follows the task and is told of it
// (FollowersTold): what says to them that they follow it.
func (tk *Tasks) FollowedBy(t *access.Task, name string) bool {
	return slices.Contains(t.Followers, name) && tk.followerTold(tk.Settings(), t, name)
}

// TaskAsTold: the task as its mail reads who has it and who follows it
// (tellComment): an assignee for whom it counts as no one's is no one, and
// only the followers who are told (FollowersTold). The news asks the same
// of its reader alone (toldRoles).
func (tk *Tasks) TaskAsTold(t *access.Task) *access.Task {
	if t.Private() {
		return t
	}
	told := *t
	told.Followers = tk.followersTold(t)
	if tk.AssigneeGone(t) {
		told.Assignee = ""
	}
	return &told
}

// toldRoles: whether the user of that name is told of the shared task t
// as who has it and as who made it or follows it: TaskAsTold's answer for one
// name, asked only where the name is on the task, under one load of the
// settings (NewsAll reads every open task).
func (tk *Tasks) toldRoles(t *access.Task, name string) (has, made bool) {
	s := tk.Settings()
	has = t.Assignee == name && !tk.assigneeGoneIn(s, t)
	made = t.CreatedBy == name || slices.Contains(t.Followers, name) && tk.followerTold(s, t, name)
	return has, made
}

// AssignedOpen: how many open tasks of the main space each name is
// assigned, read from the file (the user commands have no running
// Zonewiki); an error where a task file there can't be read. Other spaces'
// aren't counted: the admin told of the count may not see them.
func (tk *Tasks) AssignedOpen() (map[string]int, error) {
	open, err := tk.TaskFiles.OpenOf(taskmodel.SharedOwner())
	if err != nil {
		return nil, err
	}
	n := map[string]int{}
	for _, t := range open {
		if t.Assignee != "" && t.IsOpen() {
			n[t.Assignee]++
		}
	}
	return n, nil
}

// HandOnNote: what disabling or removing name says of the open tasks
// they are assigned (AssignedOpen): how many in the main space, none
// there too. An error that says so where they couldn't be counted.
func (tk *Tasks) HandOnNote(name string) (string, error) {
	assigned, err := tk.AssignedOpen()
	if err != nil {
		return "", fmt.Errorf("The open tasks in the main space couldn't be counted, as a task file can't be read: some may be assigned to %s", name)
	}
	const elsewhere = "Tasks in other spaces aren't counted"
	switch n := assigned[name]; n {
	case 0:
		return fmt.Sprintf("No open task in the main space is assigned to %s. %s", name, elsewhere), nil
	case 1:
		return fmt.Sprintf("1 open task in the main space is assigned to %s and now counts as no one's (the filter @none): hand it on at /tasks?assignee=%s. %s", name, name, elsewhere), nil
	default:
		return fmt.Sprintf("%d open tasks in the main space are assigned to %s and now count as no one's (the filter @none): hand them on at /tasks?assignee=%s. %s", n, name, name, elsewhere), nil
	}
}
