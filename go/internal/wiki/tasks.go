// Task writes: creating, changing, commenting on, tagging, moving in the
// manual order and deleting tasks, as functions the /api/tasks routes
// (tasksapi.go) and the MCP tools (mcptasks.go) share, and the reading of
// the values a write is given.

package wiki

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/taskmodel"
)

// AsStr: the field name of a task request (raw, its value) as a string, or
// the refusal that says it isn't one; a field that is missing or null is
// refused too.
func AsStr(raw json.RawMessage, name string) (string, error) {
	s, ok := jsonobj.As[string](raw)
	if !ok {
		return "", refusal.Refuse(msgTaskFieldNotString, name)
	}
	return s, nil
}

// AsBool: AsStr for true or false.
func AsBool(raw json.RawMessage, name string) (bool, error) {
	b, ok := jsonobj.As[bool](raw)
	if !ok {
		return false, refusal.Refuse(msgTaskFieldNotBool, name)
	}
	return b, nil
}

// BoolField: data's k as true or false; false when it is missing.
func BoolField(data JSONObj, k string) (bool, error) {
	if !data.Has(k) {
		return false, nil
	}
	return AsBool(data[k], k)
}

// AsInt: a whole number, or a string of one ("12", " -3 ").
func AsInt(raw json.RawMessage, name string) (int, error) {
	if n, ok := jsonobj.WholeNumber(raw); ok {
		return n, nil
	}
	if s, ok := jsonobj.As[string](raw); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return n, nil
		}
	}
	return 0, refusal.Refuse(msgTaskFieldNotInteger, name)
}

// AsStrList: a list of strings, or one string split on commas; stripped,
// empties left out.
func AsStrList(raw json.RawMessage, name string) ([]string, error) {
	items, ok := jsonobj.As[[]string](raw)
	if s, isStr := jsonobj.As[string](raw); isStr {
		items, ok = strings.Split(s, ","), true
	}
	if !ok {
		return nil, refusal.Refuse(msgTaskFieldNotStrings, name)
	}
	out := []string{}
	for _, s := range items {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

// ListField: data's k as a list, [] when it is missing; ok false when it
// is something else.
func ListField(data JSONObj, k string) ([]json.RawMessage, bool) {
	if !data.Has(k) {
		return []json.RawMessage{}, true
	}
	return jsonobj.As[[]json.RawMessage](data[k])
}

// IDList: the body's ids, a list of task-id strings.
func IDList(data JSONObj) ([]string, error) {
	if !data.Has("ids") {
		return []string{}, nil
	}
	ids, ok := jsonobj.As[[]string](data["ids"])
	if !ok {
		return nil, refusal.Refuse(msgTaskIdsNotList)
	}
	return ids, nil
}

// strptime's %Y-%m-%d: four digits, then a month and a day of one or two.
var strptimeDayRE = regexp.MustCompile(`^(\d{4})-(1[0-2]|0[1-9]|[1-9])-(3[01]|[12]\d|0[1-9]|[1-9]| [1-9])$`)

// cleanDay: s as a task's date is kept, YYYY-MM-DD with its month and day
// zero-padded; ok false when it is no day. Read as strptime's %Y-%m-%d (a
// month and a day of one or two digits, a space before a day of one), so a
// date the API took before is still one; kept padded, since every date is
// compared as text, here and in the browser (2026-1-5 would sort after
// 2026-10-01).
func cleanDay(s string) (string, bool) {
	m := strptimeDayRE.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(strings.TrimSpace(m[3]))
	if d > taskmodel.DaysIn(y, time.Month(mo)) {
		return "", false
	}
	return fmt.Sprintf("%s-%02d-%02d", m[1], mo, d), true
}

// validateDate: raw as a date field: null or "" is none (""), else a
// valid date, as YYYY-MM-DD (cleanDay).
func validateDate(raw json.RawMessage) (string, error) {
	s, ok := jsonobj.As[string](raw)
	if jsonobj.IsNull(raw) || ok && s == "" {
		return "", nil
	}
	day, valid := cleanDay(s)
	if !ok || !valid {
		return "", refusal.Refuse(msgTaskDateInvalid)
	}
	return day, nil
}

// CommentText: a comment's text, stripped and capped; empty is refused.
func CommentText(s string) (string, error) {
	// Lines as a file keeps them, whatever the browser's form sent.
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	if s = strings.TrimSpace(s); s == "" {
		return "", refusal.Refuse(msgTaskCommentEmpty)
	}
	return mdtext.RunePrefix(s, commentMax), nil
}

// CreateTask: a new open task from the fields in data (as the API takes
// them); the MCP tools share it.
func (wk *Wiki) CreateTask(user Asker, data JSONObj, message string) (*Task, error) {
	title := ""
	if data.Has("title") {
		var err error
		if title, err = AsStr(data["title"], "title"); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(title) == "" {
		return nil, refusal.Refuse(msgTaskTitleEmpty)
	}
	pos, positioned, err := positionField(data)
	if err != nil {
		return nil, err
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	t := wk.newTask()
	// id: the id its dialog made up, so that the files pasted there before
	// it was saved are its files (TaskUploadPlace). One of Zonewiki's form, that
	// no task has, and whose folder, if it has one, is user's: the files
	// they pasted (seesTaskFiles), not another's nor a deleted task's.
	if data.Has("id") && !data.Null("id") {
		id, err := AsStr(data["id"], "id")
		if err != nil {
			return nil, err
		}
		if !UUID4RE.MatchString(id) {
			return nil, refusal.Refuse(msgTaskIdNotNew)
		}
		if wk.TaskFiles.IDsLocked()[id] || wk.taskFolderAnywhere(id) && !wk.seesTaskFiles(user, id) {
			return nil, refusal.RefuseAs(refusal.RefusedExists, msgTaskIdExists)
		}
		t.ID = id
	}
	if err := wk.applyTaskFields(user, t, data, true); err != nil {
		return nil, err
	}
	t.History = []HistoryEntry{} // its first dates are not changes
	wk.LogEvent(t, user.Name, "created", "", "")
	if wk.Settings().Users != nil {
		t.CreatedBy = user.Name // who gave it, when it is someone else's to do
	}
	named := wk.logMentions(t, user, "", t.Description)
	active, err := wk.TaskFiles.ReadOpenStrict(user)
	if err != nil {
		return nil, err
	}
	active = append(active, t)
	// position: where it goes in the manual order; without, at the top, as
	// a new task goes.
	if !positioned && t.SortOrder == nil {
		pos, positioned = OrderPos{At: "top"}, true
	}
	if positioned {
		if err := moveTo(active, []string{t.ID}, pos); err != nil {
			return nil, err
		}
	}
	if err := wk.writeNewTaskLocked(user, t, active, message); err != nil {
		return t, err
	}
	wk.dropUnsaved(t.ID) // its files, if any were pasted before, are its readers' now
	wk.TellAssigned(user.Name, nil, t)
	wk.TellMentioned(user.Name, t, named)
	return t, nil
}

// writeNewTaskLocked writes the open tasks active with the new task t in
// them, by user, in one commit with the registry written to make the list
// general of t's place where t starts it and it isn't there yet
// (writtenList). A registry that can't be read refuses the task, before
// anything is written. The caller holds the task files' lock.
func (wk *Wiki) writeNewTaskLocked(user Asker, t *Task, active []*Task, message string) error {
	var made []string
	if !t.Owner.Personal() && isGeneral(t.List) && wk.Settings().Users != nil {
		path, err := wk.EnsureGeneralLocked(t.Owner)
		if err != nil {
			return err
		}
		made = NonEmpty([]string{path})
	}
	return wk.TaskFiles.WriteOpenLocked(user, active, message, made...)
}

// applyTaskFields applies the field changes in data (not completion); fresh:
// t is a task being created, the only time it may go into a private list.
func (wk *Wiki) applyTaskFields(user Asker, t *Task, data JSONObj, fresh bool) error {
	oldDue, oldStart, oldRec, oldDesc := t.DueDate, t.StartDate, t.Recurrence, t.Description
	if oldRec == nil {
		oldRec = &Recurrence{}
	}
	// In this order: the history logs a due date's change before a start
	// date's, and the recurrence goes by both.
	steps := []func() error{
		func() error { return wk.applyText(user, t, data) },
		func() error { return wk.applyDate(user, t, data, "due_date", "due", &t.DueDate) },
		func() error { return applyOrder(t, data) },
		func() error { return wk.applyList(user, t, data, fresh) },
		func() error { return wk.applyAssignee(user, t, data) }, // after its list: a private task has none
		func() error { return wk.applyFollow(user, t, data) },   // after its list too: only a shared task is followed
		func() error { return wk.applyDate(user, t, data, "last_done", "", &t.LastDone) },
		func() error { return wk.applyDate(user, t, data, "start_date", "start", &t.StartDate) },
		func() error { return applyRecurrence(t, data, oldDue, oldStart, oldRec) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	// Keep and Repeat answer the same question: a keep task never repeats.
	if t.Keep {
		t.Recurrence = nil
	}
	wk.logDescribed(user, t, oldDesc)
	return nil
}

// logDescribed logs "described" when a write changed a shared task's
// description, with users: news for who has to do with the task (NewsFor).
// Several in a row by one user are one entry, at the latest: a description
// reworked in three saves is one change to tell. A new task's history
// starts after its fields (CreateTask), so its first description is none.
func (wk *Wiki) logDescribed(user Asker, t *Task, old string) {
	if t.Description == old || wk.Settings().Users == nil || t.Private() {
		return
	}
	if l := len(t.History) - 1; l >= 0 && t.History[l].Event == "described" && t.History[l].By == user.Name {
		t.History = slices.Clone(t.History)
		t.History[l].At = wk.Now().Format("2006-01-02T15:04")
		return
	}
	wk.LogEvent(t, user.Name, "described", "", "")
}

// applyText: a write's title, description, tags and comments.
func (wk *Wiki) applyText(user Asker, t *Task, data JSONObj) error {
	if data.Has("title") {
		s, err := AsStr(data["title"], "title")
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
			s, err := AsStr(data["description"], "description")
			if err != nil {
				return err
			}
			t.Description = strings.TrimSpace(s)
		}
	}
	if data.Has("tags") {
		t.Tags = []string{}
		if !data.Null("tags") {
			tags, err := AsStrList(data["tags"], "tags")
			if err != nil {
				return err
			}
			t.Tags = taskmodel.CleanTags(tags)
		}
	}
	if data.Has("comments") { // the whole list, for undoing a comment's delete or edit
		if _, ok := jsonobj.As[[]json.RawMessage](data["comments"]); !ok {
			return refusal.Refuse(msgTaskCommentsNotList)
		}
		old := t.Comments
		t.Comments = cleanComments(data["comments"])
		wk.checkBy(user.Name, t)
		wk.ownNewComments(user.Name, old, t)
		if err := wk.othersCommentsKept(user, t, old, t.Comments); err != nil {
			t.Comments = old
			return err
		}
	}
	return nil
}

// applyDate: a write's date key into field; a change is logged as event
// ("": not logged).
func (wk *Wiki) applyDate(user Asker, t *Task, data JSONObj, key, event string, field *string) error {
	if !data.Has(key) {
		return nil
	}
	d, err := validateDate(data[key])
	if err != nil {
		return err
	}
	old := *field
	*field = d
	if event != "" && d != old {
		wk.LogEvent(t, user.Name, event, old, d)
	}
	return nil
}

// applyOrder: a write's keep and importance. Not a sort_order: a task's
// place in the manual order is given as a position or a move (moveTo,
// PlaceTasks), which place it by its neighbours as the server has them; a
// number sent with a task (one read earlier and sent back whole) is left
// aside.
func applyOrder(t *Task, data JSONObj) error {
	if data.Has("keep") {
		keep, err := AsBool(data["keep"], "keep")
		if err != nil {
			return err
		}
		t.Keep = keep
	}
	if data.Null("importance") && data.Has("importance") {
		t.Importance = "" // null: normal
	} else if data.Has("importance") {
		s, ok := jsonobj.As[string](data["importance"])
		switch s = strings.ToLower(strings.TrimSpace(s)); {
		case ok && (s == "high" || s == "low" || s == "normal" || s == ""):
			t.Importance = taskmodel.CleanImportance(s)
		default:
			return refusal.Refuse(msgTaskImportanceInvalid)
		}
	}
	return nil
}

// applyList: a write's list: the list the task is in, as user names it (a
// ref), or none ("", null, "inbox"): the Inbox. Where a task is kept
// follows its list: in a private list or in its user's Inbox it is theirs
// alone, in a shared list shared. A new task that names no list is in its
// maker's Inbox; it may start in any list. A shared task never goes into a
// private list nor into an Inbox (with users a shared task is always in a
// list). A move to a list of another space (a private task's to a shared
// list too) is made only once it was asked and said yes to
// (taskMoveAsked), by whoever writes in both. Only a change is checked.
// private is no field of a write: a task is private by its list.
func (wk *Wiki) applyList(user Asker, t *Task, data JSONObj, fresh bool) error {
	if data.Has("private") {
		return refusal.Refuse(msgTaskPrivateNotSet)
	}
	if !data.Has("list") {
		if fresh {
			if wk.LacksPrivate(user) {
				return refusal.Refuse(msgNoPrivate)
			}
			t.List, t.Owner = "", wk.InboxOwner(user)
		}
		return nil
	}
	ref := ""
	if !data.Null("list") {
		s, err := AsStr(data["list"], "list")
		if err != nil {
			return err
		}
		ref = CleanList(s)
	}
	lists := wk.TaskLists(user)
	name, owner := "", wk.InboxOwner(user)
	if ref != "" && !IsInbox(ref, lists) {
		l, ok := wk.writtenList(user, ref, lists, fresh)
		if !ok || !wk.CanSeeList(user, l) {
			return refusal.Refuse(MsgNoList, ref)
		}
		if err := wk.MayWriteTasksAt(user, wk.OwnerPlace(l.Owner)); err != nil {
			return err // said as who it refuses: a viewer, one who reads its space alone
		}
		name, owner = l.Name, l.Owner
	}
	if !fresh && name == t.List && owner == t.Owner {
		return nil
	}
	if owner.Personal() && wk.LacksPrivate(user) {
		return refusal.Refuse(msgNoPrivate) // into the Inbox: the lists it sees are shared ones
	}
	// A shared task is everyone's or a group's (the place of its list).
	toPrivate, fromPrivate := owner.Personal(), t.Owner.Personal()
	switch {
	case fresh:
	case toPrivate && !fromPrivate && name == "":
		return ErrSharedListed
	case toPrivate && !fromPrivate:
		return errSharedStays
	}
	if !fresh {
		given, err := writtenAssignee(user, t, data)
		if err != nil {
			return err
		}
		if err := wk.taskMoveAsked(user, t, data, ListInfo{Ref: ListRef(owner, name), Name: name, Owner: owner}, given); err != nil {
			return err
		}
	}
	if !fresh && !toPrivate && fromPrivate {
		t.Owner = owner
		wk.sharedBy(t, user.Name, !data.Has("assignee"))
	} else if !fresh && wk.OtherSpace(t.Owner, owner) {
		// Its history says the move, whatever else the write changes; not
		// where from: who sees it now may not see the space it left.
		wk.LogEvent(t, user.Name, "moved", "", "")
	}
	if err := wk.mayCarryTaskFiles(t, owner, name); err != nil {
		return err
	}
	t.List, t.Owner = name, owner
	return nil
}

// writtenList: the list a write's list ref names among lists
// (ResolveList); for a new task (fresh), where there is none, the list
// general of the place ref addresses, which isn't there yet: a space's
// page's embed starts its new tasks there (buildTasksEmbed), and CreateTask
// makes it with the task (writeNewTaskLocked), with no owners. Its name there
// is generalNameIn's (a list that looks like general is it). Only with
// users, and never for a user's own place or private space; false for any
// other ref, which names no list, as before. Who may put the task there is
// applyList's to ask, as for any list.
func (wk *Wiki) writtenList(user Asker, ref string, lists map[string]ListInfo, fresh bool) (ListInfo, bool) {
	if l, ok := ResolveList(ref, lists); ok || !fresh {
		return l, ok
	}
	owner, name, ok := addressedList(ref, taskmodel.SharedOwner, wk.InboxOwner(user))
	if !ok || !isGeneral(name) || owner.Personal() || wk.Settings().Users == nil {
		return ListInfo{}, false
	}
	name = generalNameIn(owner, lists)
	return ListInfo{Ref: ListRef(owner, name), Name: name, Owner: owner}, true
}

// sharedBy: the private task t (its Owner set to none already) is shared
// now, by user: its history says so, and, when the write says nothing of
// who has it (takes), it is given to them: what was theirs stays in their
// My tasks, whatever door shared it (the dialog, a move, a list made shared
// or deleted into a shared one, an assistant). A write that names an
// assignee, or says none, decides for itself (applyAssignee runs next).
func (wk *Wiki) sharedBy(t *Task, user string, takes bool) {
	wk.LogEvent(t, user, "shared", "", "")
	if takes && t.Assignee == "" && wk.Settings().Users != nil && wk.Settings().Assignable(user) {
		wk.LogEvent(t, user, "assigned", "", user)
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
// change that replaced a former assignee goes through.
func (wk *Wiki) applyAssignee(user Asker, t *Task, data JSONObj) error {
	if !data.Has("assignee") {
		return nil
	}
	name, err := writtenAssignee(user, t, data)
	if err != nil {
		return err
	}
	if name == t.Assignee {
		return nil
	}
	s := wk.Settings()
	switch {
	case name == "":
	case s.Users == nil:
		return refusal.Refuse(msgTaskNoUsersToAssign)
	case t.Owner.Personal() && name == user.Name:
		return nil // its user's own already: a private task is theirs, and no name is written
	case t.Owner.Personal():
		return refusal.Refuse(msgTaskPrivateNotGiven, name)
	case !s.Assignable(name) && !hadAssignee(t, name):
		return refusal.RefuseSaid(refusal.RefusedInvalid, s.NotAssignable(name))
	case !wk.writesIn(s, wk.OwnerPlace(t.Owner), name) && !hadAssignee(t, name):
		// A space's list: a task there is given only to one who writes
		// there (anyone else wouldn't see it, or couldn't change it); the
		// space by its label, as the user, who sees the list, knows it.
		p := wk.OwnerPlace(t.Owner)
		if wk.Sees(p, AsUser(name)) {
			return refusal.Refuse(msgTaskAssigneeReads, name, wk.SpaceLabel(p), t.List)
		}
		return refusal.Refuse(msgTaskAssigneeNotInGroup, name, wk.SpaceLabel(p), t.List)
	}
	wk.LogEvent(t, user.Name, "assigned", t.Assignee, name)
	t.Assignee = name
	return nil
}

// writtenAssignee: whom the write data gives the task t to, as user names
// them ("me", "none", null), t's assignee where it names no one: what
// applyAssignee checks, and whom a move to another space asks of
// (taskMoveAsked), as applyList runs first.
func writtenAssignee(user Asker, t *Task, data JSONObj) (string, error) {
	switch {
	case !data.Has("assignee"):
		return t.Assignee, nil
	case data.Null("assignee"):
		return "", nil
	}
	s, err := AsStr(data["assignee"], "assignee")
	if err != nil {
		return "", err
	}
	switch name := taskmodel.CleanAssignee(s); {
	case name == "none":
		return "", nil
	case name == "me" && user.Name != "":
		return user.Name, nil
	default:
		return name, nil
	}
}

// applyFollow: a write's follow: true, who writes follows the task from now
// on; false, no longer. To follow a task is to be told of its news as who
// made it is (NewsFor, tellComment), without it being one's own to do: it
// is in no My tasks for it. Only oneself, as nobody writes under another's
// name (taskby.go): the write names no one. Only a shared task, with users:
// a private one has nobody else. Who follows is the task's (Followers, in
// its file): the news' rule and the mail read the task alone.
//
// Following is a look at the task: what was said before is no news to who
// starts to follow now, so their look is noted (MarkSeen), which writes no
// task. Nothing in the history: that someone follows is news to no one.
func (wk *Wiki) applyFollow(user Asker, t *Task, data JSONObj) error {
	if !data.Has("follow") {
		return nil
	}
	follow, err := AsBool(data["follow"], "follow")
	if err != nil {
		return err
	}
	has := slices.Contains(t.Followers, user.Name)
	// A task in a list the user follows is followed with it: Unfollow is of
	// the task alone (setTaskUnfollowed, in their watch file), and Follow
	// takes that back; the task's followers don't change for it.
	if wk.followsListOf(t, user.Name) {
		wk.setTaskUnfollowed(user.Name, t, !follow)
		if follow {
			return nil
		}
	}
	switch {
	case follow == has:
	case !follow:
		t.Followers = slices.DeleteFunc(slices.Clone(t.Followers), func(n string) bool { return n == user.Name })
		if len(t.Followers) == 0 {
			t.Followers = nil
		}
	case wk.Settings().Users == nil || user.Name == "":
		return refusal.Refuse(msgTaskNoUsersToFollow)
	case t.Owner.Personal():
		return refusal.Refuse(msgTaskPrivateNotFollowed)
	default:
		t.Followers = append(slices.Clone(t.Followers), user.Name)
		wk.MarkSeen(user.Name, t)
	}
	return nil
}

// followersTold: of the task's followers those who write in its space and
// see it (writesIn, CanSeeTask): who is told of its news, and whose names
// are shown. One who no longer does (a list narrowed, a group left, a
// space they only read now, where they couldn't let the task go, which
// writes it) stays in the file and is told nothing until they do again,
// as an assignee for whom the task counts as no one's (AssigneeGone).
func (wk *Wiki) followersTold(t *Task) []string {
	var out []string
	s := wk.Settings()
	for _, name := range t.Followers {
		if wk.followerTold(s, t, name) {
			out = append(out, name)
		}
	}
	return out
}

// followerTold: the follower of that name is told of the task under the
// settings s (followersTold's rule for one name): a user who writes in its
// space and sees it.
func (wk *Wiki) followerTold(s *Settings, t *Task, name string) bool {
	return s.Users[name] != nil && wk.writesIn(s, wk.OwnerPlace(t.Owner), name) && wk.CanSeeTask(AsUser(name), t)
}

// FollowedBy: the user of that name follows the task and is told of it
// (followersTold): what says to them that they follow it.
func (wk *Wiki) FollowedBy(t *Task, name string) bool {
	return slices.Contains(t.Followers, name) && wk.followerTold(wk.Settings(), t, name)
}

// toldOf: the task as its mail reads who has it and who follows it
// (tellComment): an assignee for whom it counts as no one's is no one, and
// only the followers who are told (followersTold). The news asks the same
// of its reader alone (toldRoles).
func (wk *Wiki) toldOf(t *Task) *Task {
	if t.Private() || wk.Settings().Users == nil {
		return t
	}
	told := *t
	told.Followers = wk.followersTold(t)
	if wk.AssigneeGone(t) {
		told.Assignee = ""
	}
	return &told
}

// toldRoles: whether the user of that name is told of the shared task t
// as who has it and as who made it or follows it: toldOf's answer for one
// name, asked only where the name is on the task, under one load of the
// settings (NewsAll reads every open task).
func (wk *Wiki) toldRoles(t *Task, name string) (has, made bool) {
	s := wk.Settings()
	has = t.Assignee == name && (s.Users == nil || !wk.assigneeGoneIn(s, t))
	made = t.CreatedBy == name || (slices.Contains(t.Followers, name) && (s.Users == nil || wk.followerTold(s, t, name)))
	return has, made
}

// AssignedOpen: how many open shared tasks each name is assigned, read
// from the file (the user commands have no running Zonewiki).
func (wk *Wiki) AssignedOpen() map[string]int {
	n := map[string]int{}
	for _, t := range wk.TaskFiles.OpenOf(taskmodel.SharedOwner) {
		if t.Assignee != "" && t.IsOpen() {
			n[t.Assignee]++
		}
	}
	return n
}

// HandOnNote: what disabling or removing name says of the open tasks
// they are assigned; "" when they have none.
func (wk *Wiki) HandOnNote(name string) string {
	n := wk.AssignedOpen()[name]
	if n == 0 {
		return ""
	}
	tasks := "tasks are"
	if n == 1 {
		tasks = "task is"
	}
	return fmt.Sprintf("%d open %s assigned to %s and now %s as no one's (the filter @none): hand them on at /tasks?assignee=%s",
		n, tasks, name, map[bool]string{true: "counts", false: "count"}[n == 1], name)
}

// hadAssignee: t's history says it was assigned to name.
func hadAssignee(t *Task, name string) bool {
	for _, e := range t.History {
		if e.Event == "assigned" && (e.From == name || e.To == name) {
			return true
		}
	}
	return false
}

// applyRecurrence: a write's recurrence (rec_type, rec_interval, rec_from,
// or the whole recurrence an undo sends), and what a changed date does to
// the one the task has. oldDue, oldStart, oldRec: the task's before the
// write.
func applyRecurrence(t *Task, data JSONObj, oldDue, oldStart string, oldRec *Recurrence) error {
	if data.Has("rec_type") {
		rtype, _ := jsonobj.As[string](data["rec_type"])
		switch rtype {
		case "daily", "weekly", "monthly", "yearly":
			n := 1
			if data.Has("rec_interval") {
				var err error
				if n, err = AsInt(data["rec_interval"], "rec_interval"); err != nil {
					return err
				}
			}
			n = max(1, n)
			if n > taskmodel.RecIntervalMax {
				return refusal.Refuse(msgTaskRecIntervalTooLarge, taskmodel.RecIntervalMax)
			}
			from := "due"
			if s, _ := jsonobj.As[string](data["rec_from"]); s == "completion" {
				from = "completion"
			}
			rec := &Recurrence{Type: rtype, Interval: n, From: from}
			// Re-saving the modal re-sends the recurrence: keep the series'
			// day of month unless its type or primary date changed …
			oldPrimary := FirstNonEmpty(oldDue, oldStart)
			newPrimary := FirstNonEmpty(t.DueDate, t.StartDate)
			if oldRec.Day > 0 && oldRec.Type == rtype && newPrimary == oldPrimary {
				rec.Day = oldRec.Day
			}
			// … and a clamped start's remembered gap while neither date changed.
			if oldRec.Lead != nil && t.DueDate == oldDue && t.StartDate == oldStart {
				lead := *oldRec.Lead
				rec.Lead = &lead
			}
			t.Recurrence = rec
		default:
			t.Recurrence = nil
		}
	}
	// A date changed by hand defines the gap from now on; moving the primary
	// date re-anchors the series' day of month.
	if rec := t.Recurrence; rec != nil {
		if rec.Lead != nil && (t.DueDate != oldDue || t.StartDate != oldStart) {
			rec.Lead = nil
		}
		if rec.Day > 0 && FirstNonEmpty(t.DueDate, t.StartDate) != FirstNonEmpty(oldDue, oldStart) {
			rec.Day = 0
		}
	}
	// An undo sends the whole old recurrence, day and lead included.
	if data.Has("recurrence") {
		rec := taskmodel.CleanRecurrence(data["recurrence"])
		t.Recurrence = rec
		if rec == nil && !data.Null("recurrence") {
			return refusal.Refuse(msgTaskRecurrenceNoType)
		}
	}
	return nil
}

// FirstNonEmpty: a, or b when a is empty.
func FirstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// FindForWriteLocked: the task with id (404 when user sees none such), and
// what a write of it takes: the open tasks user sees and, when it is a
// closed one, the closed tasks of its file (TaskFiles.ReadTaskForWriteLocked):
// not every closed task of the wiki.
func (wk *Wiki) FindForWriteLocked(user Asker, id string) (active, closed []*Task, task *Task, err error) {
	if active, closed, err = wk.TaskFiles.ReadTaskForWriteLocked(user, id); err != nil {
		return
	}
	for _, t := range slices.Concat(active, closed) {
		if t.ID == id {
			return active, closed, t, nil
		}
	}
	return nil, nil, nil, refusal.ErrNotFound
}

func without(tasks []*Task, id string) []*Task { return WithoutIDs(tasks, map[string]bool{id: true}) }

// WithoutIDs: tasks but those with an id in ids.
func WithoutIDs(tasks []*Task, ids map[string]bool) []*Task {
	out := make([]*Task, 0, len(tasks))
	for _, t := range tasks {
		if !ids[t.ID] {
			out = append(out, t)
		}
	}
	return out
}

// UpdateTask changes a task's fields and status (complete, won't do, skip,
// reopen) from data as the API takes it; suffix follows the commit message
// (the MCP tools' summary).
func (wk *Wiki) UpdateTask(user Asker, id string, data JSONObj, suffix string) (*Task, error) {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	return wk.updateTaskLocked(user, id, data, suffix)
}

// ChangeTaskFields: the fields in data on the task t, as every write that
// changes a task's fields makes them, one task's (updateTaskLocked) or
// several's (the batch update): the text is the one the change started
// from (textUnchanged: or it is a conflict), the fields are applied, and
// who the description names now is logged. Returns them, to be told once
// the task is written (TellMentioned).
func (wk *Wiki) ChangeTaskFields(user Asker, t *Task, data JSONObj) (named []string, err error) {
	wk.RememberBy(t) // an undo sends its comments and history back (taskby.go)
	if err := textUnchanged(t, data); err != nil {
		return nil, err
	}
	described := t.Description
	if err := wk.applyTaskFields(user, t, data, false); err != nil {
		return nil, err
	}
	return wk.logMentions(t, user, described, t.Description), nil
}

// SentBack: an undo sends the old history back with the old fields: of
// the entries Zonewiki has had for the task (knownHistory). Who made it is
// the task's created_by, which no history sent changes.
func (wk *Wiki) SentBack(user Asker, t *Task, data JSONObj) {
	if data.Has("history") {
		t.History = wk.knownHistory(t.ID, sentHistory(cleanHistory(data["history"]), t.History), t.History)
		wk.checkBy(user.Name, t)
	}
}

// updateTaskLocked: UpdateTask under the task files' lock, which the caller
// holds: what is asked is read (the status, the position), the task found,
// a look at it noted or taken back (applySeen), its fields changed, its
// status moved (MoveStatus) and its place in the order; then it is written
// in a commit that says what changed (StatusMessage), and who it was given
// to and who it names are told.
func (wk *Wiki) updateTaskLocked(user Asker, id string, data JSONObj, suffix string) (*Task, error) {
	st, err := StatusAsked(data)
	if err != nil {
		return nil, err
	}
	pos, positioned, err := positionField(data)
	if err != nil {
		return nil, err
	}
	active, closed, t, err := wk.FindForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	before, space := AssignedBefore{t.ID: t.Assignee}, t.Owner
	if err := wk.applySeen(user, t, data); err != nil {
		return nil, err
	}
	named, err := wk.ChangeTaskFields(user, t, data)
	if err != nil {
		return nil, err
	}
	didSkip := st.skip && t.IsOpen()
	was := map[string]bool{} // the open tasks before: a copy the write makes is none of them
	for _, x := range active {
		was[x.ID] = true
	}
	active, closed = wk.MoveStatus(user, t, data, st, active, closed)
	// position: its place in the manual order, which only an open task has
	// (still, or reopened by this write); without one, a task that came
	// into another space goes on top there, as a new one does (PutOnTop).
	// So does the next copy of a repeating task the write closed there: it
	// took its number from the task, which was its old space's.
	switch {
	case !positioned && t.IsOpen() && t.Owner != space:
		pos, positioned = OrderPos{At: "top"}, true
	case !t.IsOpen() && t.Owner != space:
		LeftItsSpace(t)
		var copies []*Task
		for _, x := range active {
			if !was[x.ID] {
				copies = append(copies, x)
			}
		}
		PutOnTop(active, copies)
	}
	if positioned {
		if err := moveTo(active, []string{t.ID}, pos); err != nil {
			return nil, err
		}
	}
	wk.SentBack(user, t, data)
	msg := StatusMessage(data, st, didSkip)
	if wk.OtherSpace(space, t.Owner) {
		msg = MovedMessage(msg, false)
	}
	if err := wk.TaskFiles.WriteBothLocked(user, active, closed, msg+suffix); err != nil {
		return t, err
	}
	wk.TellAssigned(user.Name, before, t)
	wk.TellMentioned(user.Name, t, named)
	return t, nil
}

// statusChange: the status a write of a task asks for, from its skip,
// wont_do and completed (each false when not given: whether it was is
// asked of the data).
type statusChange struct{ skip, wontDo, done bool }

// StatusAsked: the status data asks for, refused where one of its fields
// is no yes or no.
func StatusAsked(data JSONObj) (statusChange, error) {
	var status [3]bool
	for i, k := range []string{"skip", "wont_do", "completed"} {
		var err error
		if status[i], err = BoolField(data, k); err != nil {
			return statusChange{}, err
		}
	}
	return statusChange{skip: status[0], wontDo: status[1], done: status[2]}, nil
}

// applySeen: seen, the user opened a task that has news for them (the
// browser says so: markSeen in js/taskdata.js). Noted once, so it is no
// longer new to them, and whoever gave it reads in its History that it
// arrived. For any other task it says nothing. Refused where seen is no
// yes or no.
func (wk *Wiki) applySeen(user Asker, t *Task, data JSONObj) error {
	seen, err := BoolField(data, "seen")
	if err != nil {
		return err
	}
	if seen && wk.NewsFor(t, user).Kind != "" {
		// Their look is theirs: kept beside the tasks (taskseen.go), so this
		// writes no task and commits nothing.
		wk.MarkSeen(user.Name, t)
	}
	// seen false: that look taken back (Mark unread and Undo on Updates):
	// the task has the news again that it had before it.
	if !seen && data.Has("seen") && user.Name != "" {
		wk.unseeTask(user.Name, t.ID)
	}
	return nil
}

// MoveStatus: the task t with the status st that data asks for, between
// the open tasks (active) and the closed ones, which it returns: skipped
// (the next occurrence spawned), closed as won't do, completed (a keep task
// back in the pool), or reopened. A status it has already changes nothing.
func (wk *Wiki) MoveStatus(user Asker, t *Task, data JSONObj, st statusChange, active, closed []*Task) ([]*Task, []*Task) {
	id := t.ID
	switch {
	case st.skip && t.IsOpen():
		// Skip this occurrence: archived as won't-do, the next one spawned
		// (a plain won't-do ends the series).
		wk.LogEvent(t, user.Name, "skipped", "", "")
		spawned := wk.spawnRecurring(user, t, active, true)
		t.ClosedAt = wk.Timestamp()
		t.WontDo = true
		active = without(active, id)
		closed = append(closed, t)
		if spawned != nil {
			active = append(active, spawned)
		}
	case data.Has("wont_do"):
		if st.wontDo && t.IsOpen() {
			// Won't do: to closed, abandoned; no next occurrence.
			t.ClosedAt = wk.Timestamp()
			t.WontDo = true
			wk.LogEvent(t, user.Name, "wontdo", "", "")
			active = without(active, id)
			closed = append(closed, t)
		} else if !st.wontDo && !t.IsOpen() {
			// Reopen (also takes away what a skip spawned).
			active = wk.UncompleteTask(user, t, active, nil)
			closed = without(closed, id)
			active = append(active, t)
			PlaceReopened(active, []*Task{t})
		}
	case data.Has("completed"):
		switch {
		case st.done && t.Keep && t.IsOpen():
			wk.KeepDone(user, t) // stays open, back in the pool
		case st.done && t.IsOpen():
			spawned := wk.CompleteTask(user, t, "", active)
			active = without(active, id)
			closed = append(closed, t)
			if spawned != nil {
				active = append(active, spawned)
			}
		case !st.done && !t.IsOpen():
			active = wk.UncompleteTask(user, t, active, nil)
			closed = without(closed, id)
			active = append(active, t)
			PlaceReopened(active, []*Task{t})
		}
	}
	return active, closed
}

// OtherSpace: a task of from that goes to to changes its space (with
// users; without, there is one).
func (wk *Wiki) OtherSpace(from, to Owner) bool {
	return wk.Settings().Users != nil && wk.OwnerPlace(from) != wk.OwnerPlace(to)
}

// MovedMessage: the commit message of a write that moved a task (tasks:
// several) to another space: the move first, whatever else it changed
// (msg, its words without the move), and no space named, as the commit is
// read in both.
func MovedMessage(msg string, tasks bool) string {
	moved, and := commitwords.TaskMoved, commitwords.TaskMovedAnd
	if tasks {
		moved, and = commitwords.TasksMoved, commitwords.TasksMovedAnd
	}
	if msg == commitwords.TaskUpdated.Say() || msg == commitwords.TasksUpdated.Say() {
		return moved.Say()
	}
	return and.Say(strings.ToLower(msg[:1]) + msg[1:])
}

// StatusMessage: the commit message of a task's update, by the status
// data asked for (didSkip: it was skipped).
func StatusMessage(data JSONObj, st statusChange, didSkip bool) string {
	switch {
	case didSkip:
		return commitwords.TaskSkipped.Say()
	case data.Has("wont_do"):
		if !st.wontDo {
			return commitwords.TaskReopened.Say()
		}
		return commitwords.TaskClosedWontDo.Say()
	case data.Has("completed"):
		if !st.done {
			return commitwords.TaskUncompleted.Say()
		}
		return commitwords.TaskCompleted.Say()
	}
	return commitwords.TaskUpdated.Say()
}

// textUnchanged: a write that changes a task's title or description may say
// what it started from (was: {title, description}, as the dialog does):
// when the task's text is another one by now, someone else changed it
// meanwhile, and writing would take their change away. Refused (409), with
// nothing written: the dialog keeps what was typed. Fields are merged by
// writing only what changed; a text can't be.
func textUnchanged(t *Task, data JSONObj) error {
	if !data.Has("was") {
		return nil
	}
	was, ok := jsonobj.As[JSONObj](data["was"])
	if !ok {
		return refusal.Refuse(msgTaskWasNotObject)
	}
	for k, now := range map[string]string{"title": t.Title, "description": t.Description} {
		if !was.Has(k) || !data.Has(k) {
			continue
		}
		if s, _ := jsonobj.As[string](was[k]); strings.TrimSpace(s) != now {
			if k == "title" {
				return refusal.RefuseAs(refusal.RefusedConflict, msgTaskTitleChangedWhileEditing)
			}
			return refusal.RefuseAs(refusal.RefusedConflict, msgTaskDescriptionChangedWhileEditing)
		}
	}
	return nil
}

// ToggleNoteCheck ticks or unticks the Nth checkbox of a task's notes.
func (wk *Wiki) ToggleNoteCheck(user Asker, id string, idx int) (*Task, error) {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	_, _, t, err := wk.FindForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	text := t.Description
	toggled := render.ToggleNthCheckbox(text, idx, false, wk.Now(), oplog.Logf)
	if toggled == text {
		return t, nil
	}
	data := JSONObj{}
	data.Set("description", toggled)
	return wk.updateTaskLocked(user, id, data, "")
}

// AddComment adds a comment (a status line) to a task, open or done.
func (wk *Wiki) AddComment(user Asker, id string, text string, message string) (*Task, error) {
	s, err := CommentText(text)
	if err != nil {
		return nil, err
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	active, closed, t, err := wk.FindForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	t.Comments = append(cleanCommentList(t.Comments),
		Comment{ID: newCommentID(), At: wk.Now().Format("2006-01-02T15:04"), By: user.Name, Text: s})
	named := wk.logMentions(t, user, "", s)
	if err := wk.TaskFiles.WriteBothLocked(user, active, closed, message); err != nil {
		return t, err
	}
	wk.tellComment(user.Name, t, s, named)
	return t, nil
}

// TaskComment: the index of a task's comment by id (its comments cleaned
// first).
func TaskComment(t *Task, cid string) (int, error) {
	t.Comments = cleanCommentList(t.Comments)
	for i, c := range t.Comments {
		if c.ID == cid {
			return i, nil
		}
	}
	return 0, refusal.ErrNotFound
}

// errNotYours: a task only its maker or its space's owners delete.
var errNotYours = refusal.RefuseAs(refusal.RefusedReadOnly, msgTaskDeleteNotYours)

const broughtMax = 20000

// NoteBrought: user imported the tasks ids.
func (wk *Wiki) NoteBrought(user string, ids []string) {
	wk.brought.Lock()
	defer wk.brought.Unlock()
	for _, id := range ids {
		if _, ok := wk.brought.by[id]; !ok {
			wk.brought.order = append(wk.brought.order, id)
		}
		wk.brought.by[id] = user
	}
	if over := len(wk.brought.order) - broughtMax; over > 0 {
		for _, id := range wk.brought.order[:over] {
			delete(wk.brought.by, id)
		}
		wk.brought.order = append([]string(nil), wk.brought.order[over:]...)
	}
}

// mayDeleteTask: user may delete the task t for good: without users
// anyone; a task of their own (a private one, or one they made, which is
// also what takes back a task just made: the editor's Make task); its
// space's owners any of its tasks (OwnsTasksAt; an admin only as one of
// them); and what they imported, while Zonewiki runs (the import's undo). A
// task someone else made is closed (Won't do), not deleted: others have
// seen it. Asked under a change waiting too (underBoth).
func (wk *Wiki) mayDeleteTask(user Asker, t *Task) bool {
	if wk.underBoth(user, func(u Asker) bool {
		return wk.settingsOf(u).Users == nil || t.Owner.Personal() || t.CreatedBy == u.Name || t.CreatedBy == "" || wk.OwnsTasksAt(u, wk.OwnerPlace(t.Owner))
	}) {
		return true
	}
	wk.brought.Lock()
	defer wk.brought.Unlock()
	return wk.brought.by[t.ID] == user.Name
}

// DeleteTask deletes the task id for good, as user, in a commit with
// message; it takes TaskFiles' lock (DeleteTasksLocked).
func (wk *Wiki) DeleteTask(user Asker, id, message string) error {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	return wk.DeleteTasksLocked(user, map[string]bool{id: true}, message)
}

// DeleteTasksLocked deletes the tasks ids for good, open or closed, in one
// commit with message; the caller holds TaskFiles' lock. If one of them is
// one user may not delete (mayDeleteTask: a task someone else made is closed
// instead), nothing is deleted. Each is remembered, so an undo brings it
// back (RememberBy).
func (wk *Wiki) DeleteTasksLocked(user Asker, ids map[string]bool, message string) error {
	active, closed, err := wk.TaskFiles.ReadTasksForWriteLocked(user, ids)
	if err != nil {
		return err
	}
	for _, t := range slices.Concat(active, closed) {
		if ids[t.ID] {
			if !wk.mayDeleteTask(user, t) {
				return errNotYours
			}
			wk.RememberBy(t) // the undo restores it
		}
	}
	return wk.TaskFiles.WriteBothLocked(user, WithoutIDs(active, ids), WithoutIDs(closed, ids), message)
}

// IDSet: ids as a set, as DeleteTasksLocked takes them.
func IDSet(ids []string) map[string]bool {
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	return set
}

// SelectTasks: the tasks that pass keep, and their ids.
func SelectTasks(tasks []*Task, keep func(*Task) bool) ([]*Task, map[string]bool) {
	var out []*Task
	ids := map[string]bool{}
	for _, t := range tasks {
		if keep(t) {
			out = append(out, t)
			ids[t.ID] = true
		}
	}
	return out, ids
}

// TagTasks adds the tags add to the tasks ids and takes remove off them
// (case ignored; a tag a task has keeps its spelling), open and closed,
// in one commit; the batch-tag route and the MCP tools share it.
func (wk *Wiki) TagTasks(user Asker, ids, add, remove []string, message string) ([]*Task, error) {
	set := IDSet(ids)
	addTags, removeTags := taskmodel.CleanTags(add), taskmodel.CleanTags(remove)
	if len(set) == 0 || len(addTags) == 0 && len(removeTags) == 0 {
		return nil, refusal.Refuse(msgTaskTagsMissing)
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	active, closed, err := wk.TaskFiles.ReadTasksForWriteLocked(user, set)
	if err != nil {
		return nil, err
	}
	updated := []*Task{}
	for _, t := range slices.Concat(active, closed) {
		if !set[t.ID] {
			continue
		}
		t.Tags = Retag(t.Tags, addTags, removeTags)
		updated = append(updated, t)
	}
	return updated, wk.TaskFiles.WriteBothLocked(user, active, closed, message)
}

// ---- the manual order ----

// TaskMove: a task given its place in the manual order between two tasks,
// named by their ids: After, the one now before it ("": none), and Before,
// the next one after it that doesn't move ("": none). What a list sends
// for a drop (TasksCore.orderMoves), and what a position comes to
// (movesTo).
type TaskMove struct{ ID, After, Before string }

// manualOrder: the manual order as a write places tasks in it. Each space
// has its own, of its open tasks (those of one owner, Task.Owner): active
// is every open task the write has, and a task is placed among the tasks
// of its own space alone. So a write writes the files of the spaces it
// moves tasks in and no other's, and no number of one space is worked out
// from, or tells anything of, the tasks of another.
type manualOrder struct{ active []*Task }

// ends: the lowest and highest place in owner's order, t's own aside;
// any: a task has one.
func (o manualOrder) ends(owner Owner, t *Task) (lo, hi float64, any bool) {
	for _, x := range o.active {
		if x == t || x.SortOrder == nil || x.Owner != owner {
			continue
		}
		if !any || *x.SortOrder < lo {
			lo = *x.SortOrder
		}
		if !any || *x.SortOrder > hi {
			hi = *x.SortOrder
		}
		any = true
	}
	return lo, hi, any
}

// PlaceTasks gives each moved task of active (the open tasks a write has)
// its place between its two (placeBetween), one after the other, in the
// order the server has by then: so a list that is stale in a browser
// doesn't put its old order back over what someone ranked meanwhile. A
// task or neighbour that isn't among active counts as none, and so does a
// neighbour of another space. A task not yet placed in a moved task's
// space is placed first where it is shown (placeUnplaced).
func PlaceTasks(active []*Task, moves []TaskMove) {
	if len(moves) == 0 {
		return
	}
	o := manualOrder{active}
	byID := make(map[string]*Task, len(active))
	for _, t := range active {
		byID[t.ID] = t
	}
	var spaces []Owner
	for _, m := range moves {
		if t := byID[m.ID]; t != nil {
			spaces = append(spaces, t.Owner)
		}
	}
	o.placeUnplaced(spaces)
	for _, m := range moves {
		if t := byID[m.ID]; t != nil {
			o.placeBetween(t, byID[m.After], byID[m.Before])
		}
	}
}

// placeUnplaced gives each task of active that has no place in the manual
// order (no sort_order: a task from a file edited by hand, an import, an
// older Zonewiki; a new one is placed when it is made) the place it is shown
// at: above every placed task of its space, newest first, as the views
// list them (TasksCore.byOpenOrder, which reverses the list first, so of
// two made at the same moment the later in the file comes first). So a
// move, or a position, lands where it was asked for, and nothing jumps.
// Only the tasks of spaces (those of the tasks a write moves): a write
// writes the files of the spaces it moves tasks in and no other's.
func (o manualOrder) placeUnplaced(spaces []Owner) {
	unplaced := map[Owner][]*Task{}
	var owners []Owner
	for _, t := range o.active {
		if t.SortOrder == nil && slices.Contains(spaces, t.Owner) {
			if _, ok := unplaced[t.Owner]; !ok {
				owners = append(owners, t.Owner)
			}
			unplaced[t.Owner] = append(unplaced[t.Owner], t)
		}
	}
	for _, owner := range owners {
		tasks := unplaced[owner]
		top, _, _ := o.ends(owner, nil)
		slices.Reverse(tasks)
		slices.SortStableFunc(tasks, func(a, b *Task) int { return strings.Compare(b.CreatedAt, a.CreatedAt) })
		for i, t := range tasks {
			f := top - float64(len(tasks)-i)
			t.SortOrder = &f
		}
	}
}

// placeBetween gives t the place in its space's order between the tasks
// after (the one before it; nil: none) and before (the one that follows;
// nil: none): a number between theirs (Task.SortOrder), so no other task
// is written. With none before it, it is the first of its space, and goes
// above every task there; with none after it, below every task there. A
// neighbour that is in no order (anymore) or in another space's counts as
// none, and two that are not in that order (the other way round, or one
// number: a list in a browser that was stale) leave after to say where.
// When the numbers between two are used up, room is made there (makeRoom).
func (o manualOrder) placeBetween(t, after, before *Task) {
	val := func(n *Task) (float64, bool) {
		if n == nil || n == t || n.SortOrder == nil || n.Owner != t.Owner {
			return 0, false
		}
		return *n.SortOrder, true
	}
	lo, hasLo := val(after)
	hi, hasHi := val(before)
	crossed := hasLo && hasHi && hi <= lo
	top, bottom, any := o.ends(t.Owner, t)
	var f float64
	switch {
	case hasLo && hasHi && !crossed:
		if f = lo + (hi-lo)/2; !(f > lo && f < hi && hi-lo > orderRoom) {
			f = o.makeRoom(t, lo)
		}
	case crossed:
		f = lo + 1
	case hasLo:
		f = max(lo, bottom) + 1
	case hasHi:
		f = min(hi, top) - 1
	case any:
		f = top - 1
	}
	t.SortOrder = &f
}

// orderRoom: two places in the manual order nearer than this have no room
// between them (the numbers are halved at every task put between two);
// orderStep: the least distance makeRoom leaves between two tasks, which
// is room for a dozen more between them.
const (
	orderRoom = 1e-6
	orderStep = 1.0 / 64
)

// makeRoom makes room for t right after the place lo in its space's order,
// where the numbers are used up, and returns its place there. It numbers
// anew only the tasks of the space around that place, as few as give
// every two of them orderStep between them (twice as many at each try, the
// ends of the order moving out freely), each in the order it is in: so a
// team's ranking in one spot writes the tasks crowded there, not every
// task of the space, and no task of another.
func (o manualOrder) makeRoom(t *Task, lo float64) float64 {
	var ranked []*Task
	for _, x := range o.active {
		if x.SortOrder != nil && x != t && x.Owner == t.Owner {
			ranked = append(ranked, x)
		}
	}
	slices.SortStableFunc(ranked, func(a, b *Task) int { return cmp.Compare(*a.SortOrder, *b.SortOrder) })
	// at: the last task at lo or before it; t goes between it and the next.
	at := len(ranked) - 1
	for at > 0 && *ranked[at].SortOrder > lo {
		at--
	}
	a, b := at, min(at+1, len(ranked)-1)
	var from, step float64
	for width := 4; ; width *= 2 {
		// The tasks a…b share the places from…from+n·step, one left free.
		n := float64(b - a + 1)
		first, last := a == 0, b == len(ranked)-1
		from, step = *ranked[a].SortOrder, (*ranked[b].SortOrder-*ranked[a].SortOrder)/n
		switch {
		case first && last:
			from, step = 0, 1
		case first:
			from, step = *ranked[b].SortOrder-n, 1
		case last:
			step = 1
		}
		if step >= orderStep {
			break
		}
		a, b = max(a-width, 0), min(b+width, len(ranked)-1)
	}
	for i, x := range ranked[a : b+1] {
		slot := i
		if a+i > at {
			slot++ // past the place left for t
		}
		if f := from + step*float64(slot); f != *x.SortOrder {
			x.SortOrder = &f
		}
	}
	return from + step*float64(at-a+1)
}

// PutOnTop puts the open tasks moved, which a write took into another
// space, on top of their new space's order, as a new task there goes, in
// the order they had (byPlace); active: every open task the write has,
// moved among them.
func PutOnTop(active, moved []*Task) {
	if len(moved) == 0 {
		return
	}
	moved = slices.Clone(moved)
	slices.SortStableFunc(moved, byPlace)
	ids := make([]string, len(moved))
	for i, t := range moved {
		ids[i] = t.ID
	}
	_ = moveTo(active, ids, OrderPos{At: "top"}) // each of active: nothing to refuse
}

// OpenOrder: the manual order over several spaces (All tasks, a tag's, a
// person's, search_tasks'), as a comparison of two tasks: space by space,
// each in its own order (byPlace): the main space first, then the asker's
// own, then the made spaces in the order spaces names them (SpaceOrder:
// by title), one it doesn't name after them, by name. The browser's rule
// is TasksCore.openOrder; both run through go/testdata/order_cases.json.
// My tasks has an order of its own (MineOrder) and uses it only where its
// user ranked nothing.
func OpenOrder(spaces []string) func(a, b *Task) int {
	rank := func(t *Task) (int, string) {
		name, made := t.Owner.Group()
		switch i := slices.Index(spaces, name); {
		case t.Private():
			return 1, ""
		case !made:
			return 0, ""
		case i >= 0:
			return 2 + i, ""
		}
		return 2 + len(spaces), name
	}
	return func(a, b *Task) int {
		ra, na := rank(a)
		rb, nb := rank(b)
		return cmp.Or(cmp.Compare(ra, rb), strings.Compare(na, nb), byPlace(a, b))
	}
}

// LeftItsSpace: the closed task t, which a write took into another space,
// has no place in that space's order (the number it had was its old
// space's, which says nothing there): reopened, it goes on top there
// (PlaceReopened).
func LeftItsSpace(t *Task) { t.SortOrder = nil }

// PlaceReopened puts those of the tasks reopened (now among active) that
// have no place in the manual order on top of their space's (PutOnTop): a
// task closed when it went into another space (LeftItsSpace), or one of a
// file edited by hand.
func PlaceReopened(active, reopened []*Task) {
	var unplaced []*Task
	for _, t := range reopened {
		if t.SortOrder == nil {
			unplaced = append(unplaced, t)
		}
	}
	PutOnTop(active, unplaced)
}

// byPlace: a before b in one space's manual order, as the views show it
// (TasksCore.byOpenOrder): a task not yet placed (no sort_order) first,
// newest first, then by place.
func byPlace(a, b *Task) int {
	switch {
	case a.SortOrder != nil && b.SortOrder != nil:
		return cmp.Compare(*a.SortOrder, *b.SortOrder)
	case a.SortOrder != nil:
		return 1
	case b.SortOrder != nil:
		return -1
	}
	return strings.Compare(b.CreatedAt, a.CreatedAt)
}

// OrderPos: a position in the manual order that a write puts tasks at: At
// "top" or "bottom", or "after" or "before" the task Task (its id).
type OrderPos struct{ At, Task string }

// Field: pos as a write's position (positionField).
func (pos OrderPos) Field() any {
	if pos.Task == "" {
		return pos.At
	}
	return map[string]string{pos.At: pos.Task}
}

// positionField: a write's position in the manual order, data's
// "position": "top", "bottom", {"after": id} or {"before": id}; has is
// false without one.
func positionField(data JSONObj) (pos OrderPos, has bool, err error) {
	if !data.Has("position") || data.Null("position") {
		return pos, false, nil
	}
	bad := refusal.Refuse(msgTaskPositionInvalid)
	if s, ok := jsonobj.As[string](data["position"]); ok {
		if s != "top" && s != "bottom" {
			return pos, false, bad
		}
		return OrderPos{At: s}, true, nil
	}
	o, ok := jsonobj.As[JSONObj](data["position"])
	if !ok || len(o) != 1 {
		return pos, false, bad
	}
	for _, at := range []string{"after", "before"} {
		if id, ok := jsonobj.As[string](o[at]); ok && id != "" {
			return OrderPos{At: at, Task: id}, true, nil
		}
	}
	return pos, false, bad
}

// movesTo: the moves (PlaceTasks) that put the tasks ids, in that order, at
// pos in the manual order of active, the open tasks the user sees, each in
// its own space's order (manualOrder): the first of a space right after
// pos's task, right before it, above the first task of the space or below
// its last; each next one right after the one before it. A task to put
// them by is in one space, so all of them must be there. Every task of
// active has its place (moveTo places the unplaced first).
// A position between two tasks is between them in every view that shows
// both: their list's, All tasks, search_tasks'. My tasks' own order, the
// user's alone once they rank there (MineOrder), is another: as a move in a
// list's view does, this leaves it as it is. A task that is closed, or
// that the user doesn't see, is none of active: refused in the same words
// either way.
func movesTo(active []*Task, ids []string, pos OrderPos) ([]TaskMove, error) {
	byID := make(map[string]*Task, len(active))
	for _, t := range active {
		byID[t.ID] = t
	}
	for _, id := range ids {
		if byID[id] == nil {
			return nil, refusal.Refuse(msgTaskPositionNotOpen)
		}
	}
	var spaces []Owner
	for _, id := range ids {
		if o := byID[id].Owner; !slices.Contains(spaces, o) {
			spaces = append(spaces, o)
		}
	}
	if pos.Task != "" {
		switch by := byID[pos.Task]; {
		case by == nil:
			return nil, refusal.Refuse(msgTaskPositionTargetGone)
		case slices.Contains(ids, by.ID):
			return nil, refusal.Refuse(msgPositionItself)
		case len(spaces) > 1 || len(spaces) == 1 && spaces[0] != by.Owner:
			return nil, refusal.Refuse(msgTaskPositionOtherSpace)
		}
	}
	var moves []TaskMove
	for _, space := range spaces {
		var in []*Task
		for _, t := range active {
			if t.Owner == space {
				in = append(in, t)
			}
		}
		var these []string
		for _, id := range ids {
			if byID[id].Owner == space {
				these = append(these, id)
			}
		}
		more, err := movesIn(in, these, pos)
		if err != nil {
			return nil, err
		}
		moves = append(moves, more...)
	}
	return moves, nil
}

// movesIn: movesTo's moves in one space, whose open tasks active are, ids
// and pos's task among them.
func movesIn(active []*Task, ids []string, pos OrderPos) ([]TaskMove, error) {
	byID := make(map[string]*Task, len(active))
	for _, t := range active {
		byID[t.ID] = t
	}
	moving := IDSet(ids)
	// The ranked tasks that stay where they are, top first.
	var ranked []*Task
	for _, t := range active {
		if t.SortOrder != nil && !moving[t.ID] {
			ranked = append(ranked, t)
		}
	}
	slices.SortStableFunc(ranked, func(a, b *Task) int { return cmp.Compare(*a.SortOrder, *b.SortOrder) })
	var after, before string // the first task's neighbours
	switch pos.At {
	case "top":
		if len(ranked) > 0 {
			before = ranked[0].ID
		}
	case "bottom":
		if len(ranked) > 0 {
			after = ranked[len(ranked)-1].ID
		}
	case "after", "before":
		by := byID[pos.Task]
		// Its neighbour on that side: the nearest task with another number
		// (there is no number between two of the same).
		i := slices.Index(ranked, by)
		if pos.At == "after" {
			after = by.ID
			for _, t := range ranked[i+1:] {
				if *t.SortOrder > *by.SortOrder {
					before = t.ID
					break
				}
			}
		} else {
			before = by.ID
			for j := i - 1; j >= 0; j-- {
				if *ranked[j].SortOrder < *by.SortOrder {
					after = ranked[j].ID
					break
				}
			}
		}
	default:
		return nil, refusal.Refuse(msgPositionUnknown)
	}
	moves := make([]TaskMove, 0, len(ids))
	for _, id := range ids {
		if !slices.ContainsFunc(moves, func(m TaskMove) bool { return m.ID == id }) {
			moves = append(moves, TaskMove{ID: id, After: after, Before: before})
			after = id
		}
	}
	return moves, nil
}

// moveTo puts the tasks ids, in that order, at pos in the manual order of
// active (movesTo, PlaceTasks), or refuses with nothing changed.
func moveTo(active []*Task, ids []string, pos OrderPos) error {
	var spaces []Owner
	for _, t := range active {
		if slices.Contains(ids, t.ID) {
			spaces = append(spaces, t.Owner)
		}
	}
	manualOrder{active}.placeUnplaced(spaces)
	moves, err := movesTo(active, ids, pos)
	if err == nil {
		PlaceTasks(active, moves)
	}
	return err
}

// ReorderTasks puts the open tasks ids, in that order, at pos in the manual
// order (moveTo: what a move in a list's view does, POST
// /api/tasks/reorder's moves), in one commit by user; the MCP tools'
// update_task. Returns those tasks, as written, in that order.
func (wk *Wiki) ReorderTasks(user Asker, ids []string, pos OrderPos, message string) ([]*Task, error) {
	if err := wk.MayWriteTasks(user); err != nil {
		return nil, err
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	active, err := wk.TaskFiles.ReadOpenStrict(user)
	if err != nil {
		return nil, err
	}
	if err := moveTo(active, ids, pos); err != nil {
		return nil, err
	}
	byID := make(map[string]*Task, len(active))
	for _, t := range active {
		byID[t.ID] = t
	}
	moved := make([]*Task, 0, len(ids))
	for _, id := range ids {
		if t := byID[id]; !slices.Contains(moved, t) {
			moved = append(moved, t)
		}
	}
	return moved, wk.TaskFiles.WriteOpenLocked(user, active, message)
}

// ---- undoing changes of tasks (Changes' Undo, undo_changes) ----

// taskUndo: a task an undo puts back: as it was before the changes undone
// (to; nil: they made it, and it goes) and as they left it (left; nil:
// they deleted it, and it comes back), each with its owner, from the file
// it was in (taskfiles.Store.FileOwner).
type taskUndo struct {
	id       string
	to, left *Task
}

// title: the task as an undo names it: its title in quotes, as the undo
// puts it back (as the changes left it, for one they made).
func (u *taskUndo) title() said {
	t := u.to
	if t == nil {
		t = u.left
	}
	if title := shortTitle(t); title != "" {
		return msgQuoted.With(title)
	}
	return msgUndoTaskUntitled.With()
}

// sameTask: a and b are the same task, alike in their file and kept by
// the same owner; or both none.
func sameTask(a, b *Task) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Owner == b.Owner && a.Same(b)
}

// tasksOfCommit: the tasks the commit sha changed in its task files
// (files: the commit's changes of them), each as it was before it and as
// it left it, read from the history (git show of the commit and its
// parent): only at undo time, never to list Changes. A task that only
// went into another file unchanged (its month's archive) is none of them.
func (wk *Wiki) tasksOfCommit(sha string, files []FileChange) (map[string]*taskUndo, error) {
	before, after := map[string]*Task{}, map[string]*Task{}
	read := func(rev, rel string, into map[string]*Task) error {
		owner, _ := wk.TaskFiles.FileOwner(rel)
		text, ok := wk.GitShow(rev, filepath.Join(wk.Cfg.Data, rel))
		if !ok {
			return refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskHistoryUnreadable, mdtext.RunePrefix(sha, 7))
		}
		if strings.TrimSpace(text) == "" {
			return nil
		}
		tasks, ok := taskmodel.Parse([]byte(text))
		if !ok {
			return refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskHistoryUnreadable, mdtext.RunePrefix(sha, 7))
		}
		for _, t := range tasks {
			if into[t.ID] == nil {
				t.Owner = owner
				into[t.ID] = t
			}
		}
		return nil
	}
	for _, f := range files {
		if f.Kind != 'A' {
			if err := read(sha+"^", f.Path, before); err != nil {
				return nil, err
			}
		}
		if f.Kind != 'D' {
			if err := read(sha, f.Path, after); err != nil {
				return nil, err
			}
		}
	}
	out := map[string]*taskUndo{}
	for id, b := range before {
		if a := after[id]; !sameTask(a, b) {
			out[id] = &taskUndo{id: id, to: b, left: a}
		}
	}
	for id, a := range after {
		if before[id] == nil {
			out[id] = &taskUndo{id: id, left: a}
		}
	}
	return out, nil
}

// taskUndoPlan: what undoing the commits shas (files: each one's task
// files) does to tasks: each task they changed as it was before the first
// of them that changed it, and as the last of them left it. Refused where
// a commit that isn't among them changed one of the tasks in between:
// what a later one found isn't what an earlier one left, and the undo
// would take that along.
func (wk *Wiki) taskUndoPlan(shas []string, files map[string][]FileChange) ([]*taskUndo, error) {
	type step struct {
		sha string
		u   *taskUndo
	}
	byTask := map[string][]step{}
	var ids []string
	for _, sha := range shas {
		changed, err := wk.tasksOfCommit(sha, files[sha])
		if err != nil {
			return nil, err
		}
		for id, u := range changed {
			if byTask[id] == nil {
				ids = append(ids, id)
			}
			byTask[id] = append(byTask[id], step{sha, u})
		}
	}
	slices.Sort(ids)
	var at map[string]int // newest first, read when a task was changed by several of them
	var plan []*taskUndo
	for _, id := range ids {
		steps := byTask[id]
		if len(steps) > 1 {
			if at == nil {
				at = wk.newestFirst(undoWindow)
			}
			for _, s := range steps {
				if _, ok := at[s.sha]; !ok {
					return nil, refusal.Refuse(msgUndoTaskTooFarBack, mdtext.RunePrefix(s.sha, 7))
				}
			}
			slices.SortFunc(steps, func(a, b step) int { return cmp.Compare(at[b.sha], at[a.sha]) }) // oldest first
			for i := 1; i < len(steps); i++ {
				if !sameTask(steps[i].u.to, steps[i-1].u.left) {
					return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskChangedBetween, steps[i].u.title())
				}
			}
		}
		plan = append(plan, &taskUndo{id: id, to: steps[0].u.to, left: steps[len(steps)-1].u.left})
	}
	return plan, nil
}

// taskUndoWrite: what an undo writes of the tasks (taskUndoLocked): the
// open and closed tasks as they will be, and the titles of those put back
// as before, taken away (the changes made them) and brought back (the
// changes deleted them).
type taskUndoWrite struct {
	active, closed       []*Task
	back, gone, returned []string
}

// taskUndoLocked: the tasks of plan put back (under TaskFiles.Lock), as
// the write that does it: each that is as the changes left it (Same, and
// kept by the same owner: not changed again since, by anyone), back as it
// was before them, whole, its history too (an undo from Changes is a
// change like any other, in Changes; the task's history reads as it did
// before the change); one that already is as it was, left. Refused, before
// anything is written, where a task was changed again since, or isn't the
// user's to put back (mayUndoTask).
func (wk *Wiki) taskUndoLocked(user Asker, plan []*taskUndo) (*taskUndoWrite, error) {
	if err := wk.MayWriteTasks(user); err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, u := range plan {
		ids[u.id] = true
	}
	active, closed, err := wk.TaskFiles.ReadTasksForWriteLocked(user, ids)
	if err != nil {
		return nil, err
	}
	current := map[string]*Task{}
	for _, t := range slices.Concat(active, closed) {
		if ids[t.ID] {
			current[t.ID] = t
		}
	}
	var every map[string]bool // every owner's ids: read when a task is to come back
	lists := wk.TaskLists(user)
	tw := &taskUndoWrite{}
	put := map[string]bool{}
	for _, u := range plan {
		cur := current[u.id]
		if cur == nil && u.left == nil {
			if every == nil {
				every = wk.TaskFiles.IDsLocked()
			}
			if every[strings.ToLower(u.id)] { // there again, where user doesn't see it
				return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskChangedSince, u.title())
			}
		}
		switch {
		case sameTask(cur, u.to):
			continue // as it was already
		case !sameTask(cur, u.left):
			return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskChangedSince, u.title())
		}
		if err := wk.mayUndoTask(user, u, cur, lists); err != nil {
			return nil, err
		}
		put[u.id] = true
		switch {
		case u.to == nil:
			tw.gone = append(tw.gone, u.title().String())
		case u.left == nil:
			tw.returned = append(tw.returned, u.title().String())
		default:
			tw.back = append(tw.back, u.title().String())
		}
	}
	tw.active, tw.closed = WithoutIDs(active, put), WithoutIDs(closed, put)
	for _, u := range plan {
		if put[u.id] && u.to != nil {
			if t := u.to.Clone(); t.IsOpen() {
				tw.active = append(tw.active, t)
			} else {
				tw.closed = append(tw.closed, t)
			}
		}
	}
	return tw, nil
}

// mayUndoTask: user may put the task u back where it was, as it was
// (cur: as it is now, as the changes left it): the rules of any write of
// tasks, asked of the place it goes back to and the one it leaves. A task
// the changes made goes as deleting it goes (mayDeleteTask); one goes back
// into its list only while that list is there and is the user's to write
// (CanWriteList), or into its user's own Inbox; a shared task never into
// a private place, and never into another space: a move between spaces
// is asked first (applyList), which an undo can't, so it is made as a
// move. Between one user's own lists (personal and private spaces') it
// goes back: they see it alone either way.
func (wk *Wiki) mayUndoTask(user Asker, u *taskUndo, cur *Task, lists map[string]ListInfo) error {
	if u.to == nil {
		if !wk.mayDeleteTask(user, cur) {
			return refusal.Refuse(msgUndoTaskWouldDelete, u.title())
		}
		return nil
	}
	to := u.to
	if to.Owner.Personal() && wk.LacksPrivate(user) {
		return refusal.Refuse(msgNoPrivate)
	}
	if to.List != "" {
		l, ok := lists[TaskListRef(to, lists)]
		if !ok {
			return refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskListGone, u.title(), to.List)
		}
		if err := wk.MayWriteTasksAt(user, wk.OwnerPlace(l.Owner)); err != nil {
			return err
		}
	} else if wk.Settings().Users != nil && !wk.Own(wk.OwnerPlace(to.Owner), user) {
		return refusal.Refuse(msgUndoTaskNoList, u.title())
	}
	if cur == nil {
		return nil
	}
	if l, ok := lists[TaskListRef(cur, lists)]; ok && cur.List != "" {
		if err := wk.MayWriteTasksAt(user, wk.OwnerPlace(l.Owner)); err != nil {
			return err
		}
	}
	switch fromPrivate, toPrivate := cur.Owner.Personal(), to.Owner.Personal(); {
	case toPrivate && !fromPrivate:
		return refusal.Refuse(msgUndoTaskUnshare, u.title())
	case wk.undoCrossesSpaces(cur.Owner, to.Owner):
		return refusal.Refuse(msgUndoTaskOtherSpace, u.title())
	}
	return nil
}

// undoCrossesSpaces: an undo would take a task from the owner from to the
// owner to in another space, with users. Between one user's own lists
// (their personal space's and Inbox, their private spaces'), seen by them
// alone either way, it doesn't.
func (wk *Wiki) undoCrossesSpaces(from, to Owner) bool {
	fromUser, _ := from.User()
	toUser, _ := to.User()
	if from.Private() && to.Private() && fromUser == toUser {
		return false
	}
	return wk.Settings().Users != nil && wk.OwnerPlace(from) != wk.OwnerPlace(to)
}
