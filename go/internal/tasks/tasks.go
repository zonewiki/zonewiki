// Task writes: creating, changing, commenting on, tagging, moving in the
// manual order and deleting tasks, as functions the /api/tasks routes
// (tasksapi.go) and the MCP tools (mcptasks.go) share, and the reading of
// the values a write is given. Their undo from Changes is taskundo.go's.

package tasks

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/said"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// CreateTask: a new open task from the fields in data (as the API takes
// them); the MCP tools share it.
func (tk *Tasks) CreateTask(user access.Asker, data jsonobj.Obj, message commitwords.Subject) (*access.Task, error) {
	title := ""
	if data.Has("title") {
		var err error
		if title, err = tasklogic.AsStr(data["title"], "title"); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(title) == "" {
		return nil, refusal.Refuse(msgTaskTitleEmpty)
	}
	pos, positioned, err := tasklogic.PositionField(data)
	if err != nil {
		return nil, err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	t := tk.newTask()
	if data.Has("id") && !data.Null("id") {
		id, err := tasklogic.AsStr(data["id"], "id")
		if err != nil {
			return nil, err
		}
		if t.ID, err = tk.dialogIDLocked(user, id, t.ID); err != nil {
			return nil, err
		}
	}
	own, err := tk.applyTaskFields(user, t, data, true)
	if err != nil {
		return nil, err
	}
	t.History = []HistoryEntry{} // its first dates are not changes
	tk.LogEvent(t, user.Name, "created", "", "")
	t.CreatedBy = user.Name // who gave it, when it is someone else's to do
	named := tk.logMentions(t, user, "", t.Description)
	active, err := tk.TaskFiles.ReadOpenStrict(user)
	if err != nil {
		return nil, err
	}
	active = append(active, t)
	// position: where it goes in the manual order; without, at the top, as
	// a new task goes.
	if !positioned && t.SortOrder == nil {
		pos, positioned = tasklogic.OrderPos{At: "top"}, true
	}
	if positioned {
		if err := tasklogic.MoveTo(active, []string{t.ID}, pos); err != nil {
			return nil, err
		}
	}
	if err := tk.writeNewTaskLocked(user, t, active, message); err != nil {
		return t, own.KeepAfter(err)
	}
	notKept := own.Keep()
	tk.tellTaskWritten(TaskWrite{By: user.Name, Task: t, Named: named})
	return t, notKept
}

// dialogIDLocked: the id a new task of user's gets that was sent with the
// id its dialog made up, so that the files pasted there before it was saved
// are its files (TaskUploadPlace): that one, where it is of Zonewiki's
// form, no task has it, a closed private space's neither, and its folder, if it has one, is user's: the files
// they pasted (SeesTaskFiles), not another's nor a deleted task's; else the
// task is refused. While a space can't be read, an id found nowhere may be
// one of its tasks' (which a second task of that id would hide, or show its
// files), and so may one whose folder's uploader can't be told (UnsavedBy): then it stays only where user claimed it for this task, as no task
// has had it since (OwnUnsaved), and the task gets made, the server's own,
// otherwise. A create sent twice then may make two tasks. The caller holds
// the task files' lock.
func (tk *Tasks) dialogIDLocked(user access.Asker, id, made string) (string, error) {
	if !tasklogic.UUID4RE.MatchString(id) {
		return "", refusal.Refuse(msgTaskIdNotNew)
	}
	ids, err := tk.TaskFiles.TakenLocked([]string{id})
	taken := ids[id]
	if err == nil && !taken {
		var held bool
		if held, err = tk.TaskFolderHolds(id); held {
			_, err = tk.UnsavedBy(id)
			taken = err == nil && !tk.SeesTaskFiles(user, id)
		}
	}
	switch {
	case taken:
		return "", refusal.RefuseAs(refusal.RefusedExists, msgTaskIdExists)
	case err != nil && tk.OwnUnsaved(user, id):
		return id, nil
	case err != nil:
		oplog.Logf("whether the id of a new task is free can't be told, so it gets another: %v", err)
		return made, nil
	}
	return id, nil
}

// writeNewTaskLocked writes the open tasks active with the new task t in
// them, by user, in one commit with the registry written to make the list
// general of t's place where t starts it and it isn't there yet
// (writtenList). A registry that can't be read refuses the task, before
// anything is written. The caller holds the task files' lock.
func (tk *Tasks) writeNewTaskLocked(user access.Asker, t *access.Task, active []*access.Task, message commitwords.Subject) error {
	var made []string
	if !t.Owner.Personal() && tasksyntax.IsGeneral(t.List) {
		path, err := tk.EnsureGeneralLocked(t.Owner)
		if err != nil {
			return err
		}
		made = tasksyntax.NonEmpty([]string{path})
	}
	return tk.TaskFiles.WriteOpenLocked(user, active, message, made...)
}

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
// space said by its label, as user, who sees the list, knows it. Who name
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
			err = refusal.Refuse(MsgTaskAssigneeReads, name, said.SpaceName(tk.SpaceLabel(p)), t.List)
		default:
			err = refusal.Refuse(MsgTaskAssigneeNotInGroup, name, said.SpaceName(tk.SpaceLabel(p)), t.List)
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
// there too, or that they couldn't be counted.
func (tk *Tasks) HandOnNote(name string) string {
	assigned, err := tk.AssignedOpen()
	if err != nil {
		return fmt.Sprintf("The open tasks in the main space couldn't be counted, as a task file can't be read: some may be assigned to %s", name)
	}
	const elsewhere = "Tasks in other spaces aren't counted"
	switch n := assigned[name]; n {
	case 0:
		return fmt.Sprintf("No open task in the main space is assigned to %s. %s", name, elsewhere)
	case 1:
		return fmt.Sprintf("1 open task in the main space is assigned to %s and now counts as no one's (the filter @none): hand it on at /tasks?assignee=%s. %s", name, name, elsewhere)
	default:
		return fmt.Sprintf("%d open tasks in the main space are assigned to %s and now count as no one's (the filter @none): hand them on at /tasks?assignee=%s. %s", n, name, name, elsewhere)
	}
}

// findForWriteLocked: the task with id (404 when user sees none such), and
// what a write of it takes: the open tasks user sees and, when it is a
// closed one, the closed tasks of its file (TaskFiles.ReadTaskForWriteLocked):
// not every closed task of the wiki.
func (tk *Tasks) findForWriteLocked(user access.Asker, id string) (active, closed []*access.Task, task *access.Task, err error) {
	if active, closed, err = tk.TaskFiles.ReadTaskForWriteLocked(user, id); err != nil {
		return
	}
	for _, t := range slices.Concat(active, closed) {
		if t.ID == id {
			return active, closed, t, nil
		}
	}
	return nil, nil, nil, refusal.ErrNotFound
}

// UpdateTask: ChangeTask of fields alone: a task's fields and status (complete, won't do, skip,
// reopen) from data as the API takes it; suffix follows the commit message
// (the MCP tools' summary).
func (tk *Tasks) UpdateTask(user access.Asker, id string, data jsonobj.Obj, suffix commitwords.Subject) (*access.Task, error) {
	return tk.ChangeTask(user, id, tasklogic.TaskChange{Data: data, Suffix: suffix})
}

// ChangeTask makes the change c of the task id: UpdateTask with a comment
// or a place in My tasks beside the fields.
func (tk *Tasks) ChangeTask(user access.Asker, id string, c tasklogic.TaskChange) (*access.Task, error) {
	if c.Comment != nil {
		text, err := tasklogic.CommentText(*c.Comment)
		if err != nil {
			return nil, err
		}
		c.Comment = &text
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	return tk.updateTaskLocked(user, id, c)
}

// changeTaskFields: the fields in data on the task t, as every write that
// changes a task's fields makes them, one task's (updateTaskLocked) or
// several's (ChangeTasks): the text is the one the change started
// from (tasklogic.TextUnchanged: or it is a conflict), the closing an undo
// takes back the one the task has (tasklogic.UndoneClosing: likewise), the
// fields are applied, and who the description names now is logged. Returns
// them, to be told once the task is written (TaskWrite.Named), and what is
// kept then in user's own files (Own).
func (tk *Tasks) changeTaskFields(user access.Asker, t *access.Task, data jsonobj.Obj) (named []string, own Own, err error) {
	tk.rememberBy(t) // an undo sends its comments and history back (taskby.go)
	if err := tasklogic.TextUnchanged(t, data); err != nil {
		return nil, nil, err
	}
	if err := tasklogic.UndoneClosing(t, data, user.Name); err != nil {
		return nil, nil, err
	}
	described := t.Description
	if own, err = tk.applyTaskFields(user, t, data, false); err != nil {
		return nil, nil, err
	}
	return tk.logMentions(t, user, described, t.Description), own, nil
}

// sentBack: an undo sends the old history back with the old fields: of
// the entries Zonewiki has had for the task, with what others did since
// (knownHistory). Who made it is
// the task's created_by, which no history sent changes.
func (tk *Tasks) sentBack(user access.Asker, t *access.Task, data jsonobj.Obj) {
	if data.Has("history") {
		t.History = tk.knownHistory(user.Name, t, sentHistory(tasklogic.CleanHistory(data["history"]), t.History))
		tk.checkBy(user.Name, t)
	}
}

// AssignedBefore: who had each task (by id) before a write; a task the
// write made is not in it.
type AssignedBefore map[string]string

// TaskWrite: what a task write that went through tells the layer above it
// (Hooks.TaskWritten): By wrote Task (as written); Before, who had it
// before, by id (nil for a new task); Named, who its text names
// (logMentions); and, when Commented, the comment's text as the file
// holds it (tasklogic.CommentText), Edited where it was there before with
// another: only who it names now is told, no one of a comment.
type TaskWrite struct {
	By        string
	Task      *access.Task
	Before    AssignedBefore
	Named     []string
	Comment   string
	Commented bool
	Edited    bool
}

// Hooks: what content tells the layers above, handed to New and
// never nil.
type Hooks struct {
	// TaskWritten: told of every task write that went through (CreateTask,
	// updateTaskLocked, AddComment, EditComment), after its commit, under
	// TaskFiles' lock still, and of a comment beside fields as of a second write; of
	// several tasks one user changed in one commit (ChangeTasks) at once, as
	// who is given several gets one mail; news's TaskWritten (package news),
	// which NewWiki hands in through the wiki's own taskWritten.
	TaskWritten func(...TaskWrite)
}

// tellTaskWritten: the hook TaskWritten told of writes (Hooks).
func (tk *Tasks) tellTaskWritten(writes ...TaskWrite) {
	tk.Hooks.TaskWritten(writes...)
}

// updateTaskLocked: ChangeTask under the task files' lock, which the caller
// holds, c's comment as CommentText gives it: what is asked is read (the
// status, the position), the task found, a status it can't take refused
// (closedOtherwise), whether a look at it is noted or taken back (applySeen), its
// fields changed, its status moved (moveStatus) and its place in the order,
// the comment added (after the next copy of a repeating task is made: it
// isn't that one's), its place in My tasks asked
// (minePlaceRefused); then it is written in a commit that says what changed
// (tasklogic.StatusMessage), the look and the follow are kept in user's own
// files (Own), and who it was given to and who it names are told. An error
// with the task: it may be written (OwnNotKept: it is).
func (tk *Tasks) updateTaskLocked(user access.Asker, id string, c tasklogic.TaskChange) (*access.Task, error) {
	data := c.Data
	st, err := tasklogic.StatusAsked(data)
	if err != nil {
		return nil, err
	}
	pos, positioned, err := tasklogic.PositionField(data)
	if err != nil {
		return nil, err
	}
	active, closed, t, err := tk.findForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	if err := closedOtherwise(t, st); err != nil {
		return nil, err
	}
	before, space, old := AssignedBefore{t.ID: t.Assignee}, t.Owner, t.Clone()
	data, kept, err := tk.takenBack(user, t, data)
	if err != nil {
		return nil, err
	}
	look, err := tk.applySeen(user, t, data)
	if err != nil {
		return nil, err
	}
	named, own, err := tk.changeTaskFields(user, t, data)
	if err != nil {
		return nil, err
	}
	didSkip := st == tasklogic.StatusSkip && t.IsOpen()
	was := map[string]bool{} // the open tasks before: a copy the write makes is none of them
	for _, x := range active {
		was[x.ID] = true
	}
	active, closed = tk.moveStatus(tk.statusMoves(user, active, nil), t, old, st, active, closed)
	if err := placeChanged(active, t, was, space, pos, positioned); err != nil {
		return nil, err
	}
	tk.sentBack(user, t, data)
	c.Undos.Note(old, t, data, kept)
	commented := TaskWrite{By: user.Name, Task: t}
	if c.Comment != nil {
		commented = tk.addComment(user, t, *c.Comment)
	}
	if c.Mine != nil {
		if err := tk.minePlaceRefused(user, active, t.ID, *c.Mine); err != nil {
			return nil, err
		}
	}
	msg := tasklogic.StatusMessage(data, st, didSkip)
	if len(data) == 0 && c.Comment != nil {
		msg = commitwords.TaskCommented.Say()
	} else if tk.otherSpace(space, t.Owner) {
		msg = tasklogic.MovedMessage(msg, false)
	}
	own = append(look, own...)
	if err := tk.TaskFiles.WriteBothLocked(user, active, closed, msg+c.Suffix); err != nil {
		return t, own.KeepAfter(err)
	}
	notKept := own.Keep()
	tk.tellTaskWritten(TaskWrite{By: user.Name, Task: t, Before: before, Named: named})
	if commented.Commented {
		tk.tellTaskWritten(commented)
	}
	return t, notKept
}

// placeChanged puts the task t, changed by a write, in the manual order of
// the open tasks active, was those before it, by id, and space the owner t
// had: one reopened without a place on top (tasklogic.PlaceReopened); then
// at pos where positioned, which only an open task can be (still, or
// reopened by this write); without one, a task that came into another space
// goes on top there, as a new one does (tasklogic.PutOnTop). So does the
// next copy of a repeating task the write closed there: it took its number
// from the task, which was its old space's (placeArrived).
func placeChanged(active []*access.Task, t *access.Task, was map[string]bool, space access.Owner, pos tasklogic.OrderPos, positioned bool) error {
	if t.IsOpen() && !was[t.ID] {
		tasklogic.PlaceReopened(active, []*access.Task{t})
	}
	if !t.IsOpen() && t.Owner != space {
		tasklogic.PutOnTop(active, tasklogic.SelectTasks(active, func(x *access.Task) bool { return !was[x.ID] }))
	}
	if positioned {
		return placeItself(active, t, pos)
	}
	placeArrived(active, []*access.Task{t}, map[*access.Task]access.Owner{t: space})
	return nil
}

// placeArrived: those of the tasks changed that a write took into another
// space, by the owner each had (space), have their place there: the open
// ones on top, together (tasklogic.PutOnTop), a closed one none
// (tasklogic.LeftItsSpace). active: every open task the write has.
func placeArrived(active, changed []*access.Task, space map[*access.Task]access.Owner) {
	var arrived []*access.Task
	for _, t := range changed {
		switch {
		case t.Owner == space[t]:
		case t.IsOpen():
			arrived = append(arrived, t)
		default:
			tasklogic.LeftItsSpace(t)
		}
	}
	tasklogic.PutOnTop(active, arrived)
}

// placeItself: the task t put at pos among the open tasks active
// (tasklogic.MoveTo), and no other owner's task of its id.
func placeItself(active []*access.Task, t *access.Task, pos tasklogic.OrderPos) error {
	return tasklogic.MoveTo(tasklogic.SelectTasks(active, func(x *access.Task) bool { return x == t || x.ID != t.ID }), []string{t.ID}, pos)
}

// applySeen: seen, the user opened a task that has news for them (the
// browser says so: markSeen in js/taskdata.js). Noted once, so it is no
// longer new to them, and whoever gave it reads in its History that it
// arrived. For any other task it says nothing. Refused where seen is no
// yes or no. Kept once the task is written (own), so that a look never
// covers a change that isn't in the file.
func (tk *Tasks) applySeen(user access.Asker, t *access.Task, data jsonobj.Obj) (own Own, err error) {
	seen, err := tasklogic.BoolField(data, "seen")
	if err != nil {
		return nil, err
	}
	if seen && tk.NewsFor(t, user).Kind != "" {
		// Their look is theirs: kept beside the tasks (taskseen.go), so this
		// writes no task and commits nothing.
		own = append(own, func() error { tk.MarkSeen(user.Name, t); return nil })
	}
	// seen false: that look taken back (Mark unread and Undo on Updates):
	// the task has the news again that it had before it.
	if !seen && data.Has("seen") && user.Name != "" {
		own = append(own, func() error { return tk.unseeTask(user.Name, t.ID) })
	}
	return own, nil
}

// closedOtherwise: refused where st would close the closed task t another
// way than it is: it is reopened first, which also takes away the next
// occurrence its closing made. The status it has already is no refusal: for
// Skip that is a task whose last closing was one.
func closedOtherwise(t *access.Task, st tasklogic.Status) error {
	if t.IsOpen() || st == tasklogic.StatusNone || st == tasklogic.StatusOpen {
		return nil
	}
	if !t.WontDo {
		if st == tasklogic.StatusDone {
			return nil
		}
		return refusal.Refuse(msgTaskAlreadyDone)
	}
	if st == tasklogic.StatusWontDo || st == tasklogic.StatusSkip && tasklogic.LastClosing(t).Event == "skipped" {
		return nil
	}
	return refusal.Refuse(msgTaskAlreadyWontDo)
}

// statusMoves: what the status moves of one write share: by whom and when;
// the open tasks as the write read them and the occurrences it made since,
// as one it closes itself is one of its series still, which goes on with the
// one made for it (seriesGoesOn); the ids of the tasks no reopening takes
// away; and every task's record (TaskRecords, whole: all could be
// read), looked at once and only where one is needed.
type statusMoves struct {
	user    access.Asker
	stamp   string
	open    []*access.Task
	protect map[string]bool
	records func() (all []*TaskRecord, whole bool)
}

// statusMoves: those of user's write now, which read the open tasks open.
func (tk *Tasks) statusMoves(user access.Asker, open []*access.Task, protect map[string]bool) *statusMoves {
	return &statusMoves{user, tk.Timestamp(), slices.Clip(open), protect, sync.OnceValues(func() ([]*TaskRecord, bool) {
		all, _, whole := tk.TaskRecords()
		return all, whole
	})}
}

// moveStatus: the task t with the status st, between the open tasks
// (active) and the closed ones, which it returns: skipped (the next
// occurrence spawned), closed as won't do, completed (a keep task back in
// the pool), or reopened, its place in the order the caller's to give
// (tasklogic.PlaceReopened). A status it has already changes nothing; one a
// closed task can't take is refused before (closedOtherwise).
// was: t as the write read it (uncompleteTask).
func (tk *Tasks) moveStatus(m *statusMoves, t, was *access.Task, st tasklogic.Status, active, closed []*access.Task) ([]*access.Task, []*access.Task) {
	if !t.IsOpen() {
		if st == tasklogic.StatusOpen {
			// Reopen (also takes away what a skip spawned).
			active = append(tk.uncompleteTask(m, t, was, active), t)
			closed = tasklogic.Without(closed, t)
		}
		return active, closed
	}
	var spawned *access.Task
	switch st {
	case tasklogic.StatusSkip:
		// Skip this occurrence: archived as won't-do, the next one spawned
		// (a plain won't-do ends the series).
		tk.LogEvent(t, m.user.Name, "skipped", "", "")
		spawned = tk.spawnRecurring(m, t, true)
		t.ClosedAt, t.WontDo = m.stamp, true
	case tasklogic.StatusWontDo:
		// Won't do: to closed, abandoned; no next occurrence.
		t.ClosedAt, t.WontDo = m.stamp, true
		tk.LogEvent(t, m.user.Name, "wontdo", "", "")
	case tasklogic.StatusDone:
		if t.Keep {
			tk.keepDone(m.user, t) // stays open, back in the pool
			return active, closed
		}
		spawned = tk.completeTask(m, t)
	default:
		return active, closed
	}
	active = tasklogic.Without(active, t)
	if spawned != nil {
		active = append(active, spawned)
		m.open = append(m.open, spawned)
	}
	return active, append(closed, t)
}

// otherSpace: a task of from that goes to to changes its space.
func (tk *Tasks) otherSpace(from, to access.Owner) bool {
	return tk.OwnerPlace(from) != tk.OwnerPlace(to)
}

// ToggleNoteCheck ticks or unticks a checkbox of a task's notes, the one a
// view shows at idx with key (render.TaskOfView), as on says
// (render.ToggleNthCheckbox); one that is so already writes nothing, one
// that isn't there or can't be told (the notes changed since they were
// drawn) is refused.
func (tk *Tasks) ToggleNoteCheck(user access.Asker, id string, idx int, key *string, on *bool) (*access.Task, error) {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	_, _, t, err := tk.findForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	text := t.Description
	if idx = render.TaskOfView(text, idx, key, false, oplog.Logf); idx < 0 {
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgTaskCheckGone)
	}
	toggled := render.ToggleNthCheckbox(text, idx, on, false, tk.Now(), user.Name, oplog.Logf)
	if toggled == text {
		return t, nil
	}
	data := jsonobj.Obj{}
	data.Set("description", toggled)
	return tk.updateTaskLocked(user, id, tasklogic.TaskChange{Data: data})
}

// AddComment adds a comment (a status line) to a task, open or done.
func (tk *Tasks) AddComment(user access.Asker, id string, text string, message commitwords.Subject) (*access.Task, error) {
	s, err := tasklogic.CommentText(text)
	if err != nil {
		return nil, err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, t, err := tk.findForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	commented := tk.addComment(user, t, s)
	if err := tk.TaskFiles.WriteBothLocked(user, active, closed, message); err != nil {
		return t, err
	}
	tk.tellTaskWritten(commented)
	return t, nil
}

// addComment puts user's comment text (CommentText's) on the task t, which
// the caller writes; what to tell the hook once it is written.
func (tk *Tasks) addComment(user access.Asker, t *access.Task, text string) TaskWrite {
	t.Comments = append(tasklogic.CleanCommentList(t.Comments),
		Comment{ID: tasklogic.NewCommentID(), At: tk.Now().Format("2006-01-02T15:04"), By: user.Name, Text: text})
	return TaskWrite{By: user.Name, Task: t, Named: tk.logMentions(t, user, "", text), Comment: text, Commented: true}
}

// EditComment gives the comment cid of the task id, open or closed, the
// text (CommentText's), where it still says what the edit started from (was;
// tasklogic.CommentUnchanged); one without an id is told by was, and gets the
// id cid (tasklogic.TaskComment). Only its author may (MayChangeComment).
func (tk *Tasks) EditComment(user access.Asker, id, cid string, was *Comment, text string) (*access.Task, error) {
	text, err := tasklogic.CommentText(text)
	if err != nil {
		return nil, err
	}
	return tk.changeComment(user, id, cid, was, &text, nil)
}

// DeleteComment takes the comment cid (or was, as in EditComment) off the
// task id: its author's to do, or the space's owners' (MayChangeComment).
// undos (nil: nobody asks) is told of it, for the undo (takenBack).
func (tk *Tasks) DeleteComment(user access.Asker, id, cid string, was *Comment, undos tasklogic.Undos) (*access.Task, error) {
	return tk.changeComment(user, id, cid, was, nil, undos)
}

// changeComment: EditComment with the new text, DeleteComment where it is
// nil. It takes TaskFiles' lock. Once written, an edit tells the hook, with
// who the text names that the one before didn't (logMentions); a delete
// tells no one.
func (tk *Tasks) changeComment(user access.Asker, id, cid string, was *Comment, text *string, undos tasklogic.Undos) (*access.Task, error) {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, t, err := tk.findForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	i, err := tasklogic.TaskComment(t, cid, was)
	if err != nil {
		return nil, err
	}
	if !tk.MayChangeComment(user, t, t.Comments[i], text == nil) {
		return nil, errNotYourComment
	}
	if text != nil {
		if err := tasklogic.CommentUnchanged(t.Comments[i], was, *text); err != nil {
			return nil, err
		}
	}
	tk.rememberBy(t) // an import may bring the comment, or its old text, back
	if text == nil {
		var off tasklogic.DeletedComment
		t.Comments, off = tasklogic.TakeOff(t.Comments, i)
		tk.rememberDeleted(user, id, off)
		undos.NoteDeleted(id, off)
		return t, tk.TaskFiles.WriteBothLocked(user, active, closed, commitwords.TaskCommentDeleted.Say())
	}
	named := tk.logMentions(t, user, t.Comments[i].Text, *text)
	t.Comments[i].Text = *text
	if err := tk.TaskFiles.WriteBothLocked(user, active, closed, commitwords.TaskCommentEdited.Say()); err != nil {
		return t, err
	}
	tk.tellTaskWritten(TaskWrite{By: user.Name, Task: t, Named: named, Comment: *text, Commented: true, Edited: true})
	return t, nil
}

// noteBrought: user imported the tasks.
func (tk *Tasks) noteBrought(user string, tasks []*access.Task) {
	tk.Brought.Lock()
	defer tk.Brought.Unlock()
	for _, t := range tasks {
		b := broughtTask{t.ID, t.Owner}
		if _, ok := tk.Brought.By[b]; !ok {
			tk.Brought.order = append(tk.Brought.order, b)
		}
		tk.Brought.By[b] = user
	}
	if over := len(tk.Brought.order) - tasklogic.BroughtMax; over > 0 {
		for _, b := range tk.Brought.order[:over] {
			delete(tk.Brought.By, b)
		}
		tk.Brought.order = slices.Clone(tk.Brought.order[over:])
	}
}

// mayDeleteTask: user may delete the task t for good: a task of their own
// (a private one, or one they made, which is also what takes back a task
// just made: the editor's Make task); one by no one (from before users);
// its space's owners any of its tasks (OwnsTasksAt; an admin only as one of
// them); and what they imported, while Zonewiki runs (the import's undo). A
// task someone else made is closed (Won't do), not deleted: others have
// seen it. Asked as a write is (UnderBoth).
func (tk *Tasks) MayDeleteTask(user access.Asker, t *access.Task) bool {
	if tk.UnderBoth(user, func(u access.Asker) bool {
		return t.Owner.Personal() || t.CreatedBy == u.Name || t.CreatedBy == "" || tk.OwnsTasksAt(u, tk.OwnerPlace(t.Owner))
	}) {
		return true
	}
	tk.Brought.Lock()
	defer tk.Brought.Unlock()
	return tk.Brought.By[broughtTask{t.ID, t.Owner}] == user.Name
}

// DeleteTask deletes the task id for good, as user, in a commit with
// message, or does nothing where they see none; it takes TaskFiles' lock.
// Of two owners' tasks of one id it is the first, as for every write by an
// id (findForWriteLocked), and the rights are asked for that one.
func (tk *Tasks) DeleteTask(user access.Asker, id string, message commitwords.Subject) error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTaskForWriteLocked(user, id)
	if err != nil {
		return err
	}
	first := tasklogic.FirstOfIDs(slices.Concat(active, closed), map[string]bool{id: true}, func(*access.Task) bool { return true })
	if err := tk.mayDeleteEach(user, first); err != nil {
		return err
	}
	return tk.TaskFiles.WriteBothLocked(user, tasklogic.Without(active, first...), tasklogic.Without(closed, first...), message)
}

// mayChangeTask: user may write in the space the task t is in (one of two
// owners' tasks of one id: tasklogic.FirstOfIDs).
func (tk *Tasks) mayChangeTask(user access.Asker, t *access.Task) bool {
	return tk.MayWriteTasksAt(user, tk.OwnerPlace(t.Owner)) == nil
}

// DeleteTasks deletes the tasks ids for good, open or closed, in one
// commit with message; it takes TaskFiles' lock. Of two owners' tasks of
// one id only the first that user may delete goes. If one of them is one
// user may not delete (MayDeleteTask: a task someone else made is closed
// instead), nothing is deleted.
func (tk *Tasks) DeleteTasks(user access.Asker, ids []string, message commitwords.Subject) error {
	set := tasklogic.IDSet(ids)
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTasksForWriteLocked(user, set)
	if err != nil {
		return err
	}
	gone := tasklogic.FirstOfIDs(slices.Concat(active, closed), set, func(t *access.Task) bool {
		return tk.MayDeleteTask(user, t) && tk.mayChangeTask(user, t)
	})
	if err := tk.mayDeleteEach(user, gone); err != nil {
		return err
	}
	return tk.TaskFiles.WriteBothLocked(user, tasklogic.Without(active, gone...), tasklogic.Without(closed, gone...), message)
}

// mayDeleteEach: ErrNotYours where user may not delete one of the tasks gone;
// else each is remembered, so an undo of their delete brings it back
// (rememberBy).
func (tk *Tasks) mayDeleteEach(user access.Asker, gone []*access.Task) error {
	for _, t := range gone {
		if !tk.MayDeleteTask(user, t) {
			return tasklogic.ErrNotYours
		}
		tk.rememberBy(t)
	}
	return nil
}

// TagsRefused: what TagTasks would refuse user the tags add and remove on
// the task t with, for a caller that writes something before it; nil where
// it wouldn't, as where t's tags stay as they are.
func (tk *Tasks) TagsRefused(user access.Asker, t *access.Task, add, remove []string) error {
	if slices.Equal(tasksyntax.Retag(t.Tags, add, remove), t.Tags) {
		return nil
	}
	return tk.MayWriteTasksAt(user, tk.OwnerPlace(t.Owner))
}

// TagTasks adds the tags add to the tasks ids and takes remove off them
// (case ignored; a tag a task has keeps its spelling, unless add and remove
// name it in two: tasksyntax.Retag), open and closed, in one commit; the
// batch-tag route and the MCP tools share it. Returns the tasks, without
// those no longer there, and on how many of them the tags changed; undos (nil:
// nobody asks) is told what changed of each.
func (tk *Tasks) TagTasks(user access.Asker, ids, add, remove []string, message commitwords.Subject, undos tasklogic.Undos) (updated []*access.Task, changed int, err error) {
	set := tasklogic.IDSet(ids)
	addTags, removeTags := taskmodel.CleanTags(add), taskmodel.CleanTags(remove)
	if len(set) == 0 || len(addTags) == 0 && len(removeTags) == 0 {
		return nil, 0, refusal.Refuse(msgTaskTagsMissing)
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTasksForWriteLocked(user, set)
	if err != nil {
		return nil, 0, err
	}
	updated = []*access.Task{}
	for _, t := range slices.Concat(active, closed) {
		if !set[t.ID] {
			continue
		}
		tags := tasksyntax.Retag(t.Tags, addTags, removeTags)
		if !slices.Equal(tags, t.Tags) {
			changed++
		}
		old := t.Clone()
		t.Tags = tags
		undos.Note(old, t, nil, nil)
		updated = append(updated, t)
	}
	return updated, changed, tk.TaskFiles.WriteBothLocked(user, active, closed, message)
}

// ChangeTasks changes fields of several tasks in one commit by user: each
// of changes is {id, …fields as UpdateTask takes them}, each task once (a
// second entry would ride beside a move to another space, checked against
// the space entered: the move is a write of its own). A status, a position
// and a look (seen) are refused, an id no longer there skipped, and of two owners' tasks of one id the
// first changed, as by one task's update. Each task's fields are changed as
// one's are (changeTaskFields); one refused refuses all, and refused is its
// id, so that a move to another space, which asks first task by task
// (shared.AskError), says which task asks. Returns the tasks as written;
// who they were given to and who they name are told, all at once. undos (nil:
// nobody asks) is told what changed of each.
func (tk *Tasks) ChangeTasks(user access.Asker, changes []jsonobj.Obj, undos tasklogic.Undos) (updated []*access.Task, refused string, err error) {
	named, err := changesNamed(changes)
	if err != nil {
		return nil, "", err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTasksForWriteLocked(user, named)
	if err != nil {
		return nil, "", err
	}
	byID := map[string]*access.Task{} // of two of one id the first, as findForWriteLocked
	for _, t := range slices.Backward(slices.Concat(active, closed)) {
		byID[t.ID] = t
	}
	updated = []*access.Task{}
	var own Own // kept in the user's own files once all are written
	var writes []TaskWrite
	space := map[*access.Task]access.Owner{} // where each was
	for _, change := range changes {
		id, _ := jsonobj.As[string](change["id"])
		t := byID[id]
		if t == nil {
			continue
		}
		space[t] = t.Owner
		before, old := AssignedBefore{id: t.Assignee}, t.Clone()
		change, kept, err := tk.takenBack(user, t, change)
		if err != nil {
			return nil, id, err
		}
		who, keep, err := tk.changeTaskFields(user, t, change)
		if err != nil {
			return nil, id, err
		}
		tk.sentBack(user, t, change)
		undos.Note(old, t, change, kept)
		updated, own = append(updated, t), append(own, keep...)
		writes = append(writes, TaskWrite{By: user.Name, Task: t, Before: before, Named: who})
	}
	if len(updated) == 0 {
		return updated, "", nil
	}
	placeArrived(active, updated, space)
	msg := commitwords.TasksUpdated.Say()
	if slices.ContainsFunc(updated, func(t *access.Task) bool { return tk.otherSpace(space[t], t.Owner) }) {
		msg = tasklogic.MovedMessage(msg, true)
	}
	if err := tk.TaskFiles.WriteBothLocked(user, active, closed, msg); err != nil {
		return nil, "", own.KeepAfter(err)
	}
	notKept := own.Keep() // the tasks are written, and told, all the same
	tk.tellTaskWritten(writes...)
	return updated, "", notKept
}

// changesNamed: the ids of the tasks changes name (ChangeTasks), refused
// where one asks for what only one task's update takes (a status, a
// position, a look) or two name one task.
func changesNamed(changes []jsonobj.Obj) (map[string]bool, error) {
	for _, c := range changes {
		if c.Has("completed") || c.Has("wont_do") || c.Has("skip") {
			return nil, refusal.Refuse(msgTaskBatchNoStatus)
		}
		if c.Has("position") || c.Has("seen") {
			return nil, refusal.Refuse(msgTaskBatchOneOnly)
		}
	}
	named := map[string]bool{}
	for _, c := range changes {
		id, _ := jsonobj.As[string](c["id"])
		if named[id] {
			return nil, refusal.Refuse(msgTaskBatchTwice)
		}
		named[id] = true
	}
	return named, nil
}

// CompleteTasks gives the tasks ids the status st, done, won't do or open,
// in one commit by user, as one task's update does (moveStatus). Of two
// owners' tasks of one id the first user may write; one that is closed (or
// for open, open) already, or gone, is left out. data: the request, whose
// takes_back says which closings an undo reopens; one closed anew since
// stays closed (tasklogic.ToReopen). Returns the tasks as written, keep
// tasks done first, then those an undo leaves closed; undos (nil: nobody asks)
// is told what changed of each. No one else is told.
func (tk *Tasks) CompleteTasks(user access.Asker, ids []string, st tasklogic.Status, data jsonobj.Obj, undos tasklogic.Undos) ([]*access.Task, error) {
	set := tasklogic.IDSet(ids)
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTasksForWriteLocked(user, set)
	if err != nil {
		return nil, err
	}
	may := func(t *access.Task) bool { return tk.mayChangeTask(user, t) }
	var moving, left []*access.Task
	if st == tasklogic.StatusOpen {
		moving, left = tasklogic.ToReopen(closed, set, data, user.Name, may)
	} else {
		moving = tasklogic.FirstOfIDs(tasklogic.SelectTasks(active, (*access.Task).IsOpen), set, may)
	}
	if st == tasklogic.StatusDone {
		kept := tasklogic.SelectTasks(moving, func(t *access.Task) bool { return t.Keep })
		moving = append(kept, tasklogic.Without(moving, kept...)...)
	}
	tk.rememberBy(moving...) // the undo of a keep task's done sends its history back
	m := tk.statusMoves(user, active, set)
	for _, t := range moving {
		old := t.Clone()
		active, closed = tk.moveStatus(m, t, old, st, active, closed)
		undos.Note(old, t, nil, nil)
	}
	msg := commitwords.TasksCompleted.Say()
	switch st {
	case tasklogic.StatusOpen:
		tasklogic.PlaceReopened(active, moving)
		msg = commitwords.TasksReopened.Say()
	case tasklogic.StatusWontDo:
		msg = commitwords.TasksClosedWontDo.Say()
	}
	if err := tk.TaskFiles.WriteBothLocked(user, active, closed, msg); err != nil {
		return nil, err
	}
	return append(append([]*access.Task{}, moving...), left...), nil // none: an empty list, not nil
}

// ---- the manual order ----

// ReorderTasks puts the open tasks ids, in that order, at pos in the manual
// order (tasklogic.MoveTo: what a move in a list's view does, POST
// /api/tasks/reorder's moves), in one commit by user; the MCP tools'
// update_task. Returns those tasks, as written, in that order.
func (tk *Tasks) ReorderTasks(user access.Asker, ids []string, pos tasklogic.OrderPos, message commitwords.Subject) ([]*access.Task, error) {
	if err := tk.MayWriteTasks(user); err != nil {
		return nil, err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, err := tk.TaskFiles.ReadOpenStrict(user, pos.IDs(ids)...)
	if err != nil {
		return nil, err
	}
	if err := tasklogic.MoveTo(active, ids, pos); err != nil {
		return nil, err
	}
	byID := make(map[string]*access.Task, len(active))
	for _, t := range active {
		byID[t.ID] = t
	}
	moved := make([]*access.Task, 0, len(ids))
	for _, id := range ids {
		if t := byID[id]; !slices.Contains(moved, t) {
			moved = append(moved, t)
		}
	}
	return moved, tk.TaskFiles.WriteOpenLocked(user, active, message)
}

// PlaceTasks makes the moves of open tasks in the manual order, each
// between its two neighbours (tasklogic.PlaceTasks: a task or neighbour no
// longer there counts as none), in one commit by user.
func (tk *Tasks) PlaceTasks(user access.Asker, moves []tasksyntax.TaskMove) error {
	var named []string
	for _, m := range moves {
		for _, id := range []string{m.ID, m.After, m.Before} {
			if id != "" {
				named = append(named, id)
			}
		}
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, err := tk.TaskFiles.ReadOpenStrict(user, named...)
	if err != nil {
		return err
	}
	tasklogic.PlaceTasks(active, moves)
	return tk.TaskFiles.WriteOpenLocked(user, active, commitwords.TasksReordered.Say())
}
