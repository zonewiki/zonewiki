// Task writes: creating, changing, commenting on, tagging, moving in the
// manual order and deleting tasks, as functions the /api/tasks routes
// (tasksapi.go) and the MCP tools (mcptasks.go) share, and the reading of
// the values a write is given.
package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/taskmodel"
)

func asStr(raw json.RawMessage, name string) (string, error) {
	s, ok := jsonobj.As[string](raw)
	if !ok {
		return "", refuseText(name + " must be a string")
	}
	return s, nil
}

func asBool(raw json.RawMessage, name string) (bool, error) {
	b, ok := jsonobj.As[bool](raw)
	if !ok {
		return false, refuseText(name + " must be true or false")
	}
	return b, nil
}

// boolField: data's k as true or false; false when it is missing.
func boolField(data jsonObj, k string) (bool, error) {
	if !data.Has(k) {
		return false, nil
	}
	return asBool(data[k], k)
}

// asInt: a whole number, or a string of one ("12", " -3 ").
func asInt(raw json.RawMessage, name string) (int, error) {
	if n, ok := jsonobj.WholeNumber(raw); ok {
		return n, nil
	}
	if s, ok := jsonobj.As[string](raw); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return n, nil
		}
	}
	return 0, refuseText(name + " must be an integer")
}

// asStrList: a list of strings, or one string split on commas; stripped,
// empties left out.
func asStrList(raw json.RawMessage, name string) ([]string, error) {
	items, ok := jsonobj.As[[]string](raw)
	if s, isStr := jsonobj.As[string](raw); isStr {
		items, ok = strings.Split(s, ","), true
	}
	if !ok {
		return nil, refuseText(name + " must be a list of strings")
	}
	out := []string{}
	for _, s := range items {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

// listField: data's k as a list, [] when it is missing; ok false when it
// is something else.
func listField(data jsonObj, k string) ([]json.RawMessage, bool) {
	if !data.Has(k) {
		return []json.RawMessage{}, true
	}
	return jsonobj.As[[]json.RawMessage](data[k])
}

// idList: the body's ids, a list of task-id strings.
func idList(data jsonObj) ([]string, error) {
	if !data.Has("ids") {
		return []string{}, nil
	}
	ids, ok := jsonobj.As[[]string](data["ids"])
	if !ok {
		return nil, refuseText("ids must be a list of task ids")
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
		return "", refuseText("Invalid date format, expected YYYY-MM-DD")
	}
	return day, nil
}

// commentText: a comment's text, stripped and capped; empty is refused.
func commentText(s string) (string, error) {
	// Lines as a file keeps them, whatever the browser's form sent.
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	if s = strings.TrimSpace(s); s == "" {
		return "", refuseText("Comment cannot be empty")
	}
	return runePrefix(s, commentMax), nil
}

// createTask: a new open task from the fields in data (as the API takes
// them); the MCP tools share it.
func (wk *Wiki) createTask(user asker, data jsonObj, message string) (*Task, error) {
	title := ""
	if data.Has("title") {
		var err error
		if title, err = asStr(data["title"], "title"); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(title) == "" {
		return nil, refuseText("Title cannot be empty")
	}
	pos, positioned, err := positionField(data)
	if err != nil {
		return nil, err
	}
	wk.taskFiles.Lock()
	defer wk.taskFiles.Unlock()
	t := wk.newTask()
	// id: the id its dialog made up, so that the files pasted there before
	// it was saved are its files (taskUploadPlace). One of Zonewiki's form, that
	// no task has, and whose folder, if it has one, is user's: the files
	// they pasted (seesTaskFiles), not another's nor a deleted task's.
	if data.Has("id") && !data.Null("id") {
		id, err := asStr(data["id"], "id")
		if err != nil {
			return nil, err
		}
		if !uuid4RE.MatchString(id) {
			return nil, refuseText("id must be a new task's id as Zonewiki makes them (a version 4 UUID); leave it out")
		}
		_, err = os.Stat(filepath.Join(wk.cfg.Data, filepath.FromSlash(taskFilesDir), id))
		if wk.taskFiles.IDsLocked()[id] || err == nil && !wk.seesTaskFiles(user, id) {
			return nil, refuseTextAs(refusedExists, "There is a task with this id already")
		}
		t.ID = id
	}
	if err := wk.applyTaskFields(user, t, data, true); err != nil {
		return nil, err
	}
	t.History = []HistoryEntry{} // its first dates are not changes
	wk.logEvent(t, user.Name, "created", "", "")
	if wk.settings().Users != nil {
		t.CreatedBy = user.Name // who gave it, when it is someone else's to do
	}
	named := wk.logMentions(t, user, "", t.Description)
	active, err := wk.taskFiles.ReadOpenStrict(user)
	if err != nil {
		return nil, err
	}
	active = append(active, t)
	// position: where it goes in the manual order; without, at the top, as
	// a new task goes.
	if !positioned && t.SortOrder == nil {
		pos, positioned = orderPos{At: "top"}, true
	}
	if positioned {
		if err := wk.moveTo(user, active, []string{t.ID}, pos); err != nil {
			return nil, err
		}
	}
	if err := wk.taskFiles.WriteOpenLocked(user, active, message); err != nil {
		return t, err
	}
	wk.dropUnsaved(t.ID) // its files, if any were pasted before, are its readers' now
	wk.tellAssigned(user.Name, nil, t)
	wk.tellMentioned(user.Name, t, named)
	return t, nil
}

// applyTaskFields applies the field changes in data (not completion); fresh:
// t is a task being created, the only time it may go into a private list.
func (wk *Wiki) applyTaskFields(user asker, t *Task, data jsonObj, fresh bool) error {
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
// description, with users: news for who has to do with the task (newsFor).
// Several in a row by one user are one entry, at the latest: a description
// reworked in three saves is one change to tell. A new task's history
// starts after its fields (createTask), so its first description is none.
func (wk *Wiki) logDescribed(user asker, t *Task, old string) {
	if t.Description == old || wk.settings().Users == nil || t.Private() {
		return
	}
	if l := len(t.History) - 1; l >= 0 && t.History[l].Event == "described" && t.History[l].By == user.Name {
		t.History = slices.Clone(t.History)
		t.History[l].At = wk.now().Format("2006-01-02T15:04")
		return
	}
	wk.logEvent(t, user.Name, "described", "", "")
}

// applyText: a write's title, description, tags and comments.
func (wk *Wiki) applyText(user asker, t *Task, data jsonObj) error {
	if data.Has("title") {
		s, err := asStr(data["title"], "title")
		if err != nil {
			return err
		}
		if s = strings.TrimSpace(s); s == "" {
			return refuseText("Title cannot be empty")
		}
		t.Title = s
	}
	if data.Has("description") {
		t.Description = ""
		if !data.Null("description") {
			s, err := asStr(data["description"], "description")
			if err != nil {
				return err
			}
			t.Description = strings.TrimSpace(s)
		}
	}
	if data.Has("tags") {
		t.Tags = []string{}
		if !data.Null("tags") {
			tags, err := asStrList(data["tags"], "tags")
			if err != nil {
				return err
			}
			t.Tags = taskmodel.CleanTags(tags)
		}
	}
	if data.Has("comments") { // the whole list, for undoing a comment's delete or edit
		if _, ok := jsonobj.As[[]json.RawMessage](data["comments"]); !ok {
			return refuseText("comments must be a list")
		}
		old := t.Comments
		t.Comments = cleanComments(data["comments"])
		wk.checkBy(user.Name, t)
		wk.ownNewComments(user.Name, old, t)
		if err := wk.othersCommentsKept(user, t.ID, old, t.Comments); err != nil {
			t.Comments = old
			return err
		}
	}
	return nil
}

// applyDate: a write's date key into field; a change is logged as event
// ("": not logged).
func (wk *Wiki) applyDate(user asker, t *Task, data jsonObj, key, event string, field *string) error {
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
		wk.logEvent(t, user.Name, event, old, d)
	}
	return nil
}

// applyOrder: a write's keep and importance. Not a sort_order: a task's
// place in the manual order is given as a position or a move (moveTo,
// placeTasks), which place it by its neighbours as the server has them; a
// number sent with a task (one read earlier and sent back whole) is left
// aside.
func applyOrder(t *Task, data jsonObj) error {
	if data.Has("keep") {
		keep, err := asBool(data["keep"], "keep")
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
			return refuseText("importance must be high, normal or low")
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
// list), and a private task leaves for a shared list only when the write
// says share. Only a change is checked. private is no field of a write: a
// task is private by its list.
func (wk *Wiki) applyList(user asker, t *Task, data jsonObj, fresh bool) error {
	if data.Has("private") {
		return refuseText("private is not set on a task: a task is private when its list is. Give list")
	}
	if !data.Has("list") {
		if fresh {
			if wk.lacksPrivate(user) {
				return refuseText(noPrivateMsg)
			}
			t.List, t.Owner = "", wk.inboxOwner(user)
		}
		return nil
	}
	ref := ""
	if !data.Null("list") {
		s, err := asStr(data["list"], "list")
		if err != nil {
			return err
		}
		ref = cleanList(s)
	}
	share, err := boolField(data, "share")
	if err != nil {
		return err
	}
	lists := wk.taskLists(user)
	name, owner := "", wk.inboxOwner(user)
	if ref != "" && !isInbox(ref, lists) {
		l, ok := resolveList(ref, lists)
		if !ok {
			return refuseText("No list #" + ref)
		}
		if !wk.canWriteList(user, l) {
			return errReadOnly
		}
		name, owner = l.Name, l.Owner
	}
	if !fresh && name == t.List && owner == t.Owner {
		return nil
	}
	if owner.Personal() && wk.lacksPrivate(user) {
		return refuseText(noPrivateMsg) // into the Inbox: the lists it sees are shared ones
	}
	// A shared task is everyone's or a group's (the place of its list).
	toPrivate, fromPrivate := owner.Personal(), t.Owner.Personal()
	switch {
	case fresh:
	case toPrivate && !fromPrivate && name == "":
		return errSharedListed
	case toPrivate && !fromPrivate:
		return errSharedStays
	case !toPrivate && fromPrivate && !share:
		return shareNeeded("The task")
	case !toPrivate && fromPrivate:
		t.Owner = owner
		wk.sharedBy(t, user.Name, !data.Has("assignee"))
	case !toPrivate:
		// Between shared lists: to a list fewer people see only by who made
		// the task or an admin, as a page goes to fewer people (checkReaders).
		if lost := wk.taskLosers(t.Owner, owner); len(lost) > 0 && !wk.mayNarrowTask(user, t) {
			return refuseTextAs(refusedReadOnly, namesOr(lost, 3, "")+" would no longer see the task: #"+name+" is for fewer people than it is seen by now. "+
				"Only who made a task, or an admin, moves it there")
		}
	}
	t.List, t.Owner = name, owner
	return nil
}

// taskLosers: who sees a shared task kept by from (an owner: everyone's or
// a group's place) and wouldn't in to's (a group they are none of), A–Z;
// none without users, and when to is everyone's.
func (wk *Wiki) taskLosers(from, to Owner) []string {
	s := wk.settings()
	fp, tp := wk.ownerPlace(from), wk.ownerPlace(to)
	if s.Users == nil || tp.shared() {
		return nil
	}
	return wk.losers(fp, tp)
}

// mayNarrowTask: user may move the shared task t to a list fewer people
// see: who made it (a task nobody is known to have made: anyone, as for
// deleting it), or an admin.
func (wk *Wiki) mayNarrowTask(user asker, t *Task) bool {
	return t.CreatedBy == user.Name || t.CreatedBy == "" || wk.settings().isAdmin(user.Name)
}

// sharedBy: the private task t (its Owner set to none already) is shared
// now, by user: its history says so, and, when the write says nothing of
// who has it (takes), it is given to them: what was theirs stays in their
// My tasks, whatever door shared it (the dialog, a move, a list made shared
// or deleted into a shared one, an assistant). A write that names an
// assignee, or says none, decides for itself (applyAssignee runs next).
func (wk *Wiki) sharedBy(t *Task, user string, takes bool) {
	wk.logEvent(t, user, "shared", "", "")
	if takes && t.Assignee == "" && wk.settings().Users != nil && wk.settings().assignable(user) {
		wk.logEvent(t, user, "assigned", "", user)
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
func (wk *Wiki) applyAssignee(user asker, t *Task, data jsonObj) error {
	if !data.Has("assignee") {
		return nil
	}
	name := ""
	if !data.Null("assignee") {
		s, err := asStr(data["assignee"], "assignee")
		if err != nil {
			return err
		}
		name = taskmodel.CleanAssignee(s)
	}
	switch {
	case name == "none":
		name = ""
	case name == "me" && user.Name != "":
		name = user.Name
	}
	if name == t.Assignee {
		return nil
	}
	s := wk.settings()
	switch {
	case name == "":
	case s.Users == nil:
		return refuseText("This wiki has no users to assign a task to")
	case t.Owner.Personal() && name == user.Name:
		return nil // its user's own already: a private task is theirs, and no name is written
	case t.Owner.Personal():
		return refuseText("A private task is yours: to give it to " + name + ", put it in a shared list in the same write (list, with share)")
	case !s.assignable(name) && !hadAssignee(t, name):
		return refuseText(s.notAssignable(name))
	case !wk.ownerPlace(t.Owner).sees(wk, asUser(name)) && !hadAssignee(t, name):
		// A group's list: a task there is given only to one of its members
		// (anyone else wouldn't see it).
		g, _ := t.Owner.Group()
		return refuseText(name + " isn't in the group " + g + ": a task of its list #" + t.List + " is given to one of its members")
	}
	wk.logEvent(t, user.Name, "assigned", t.Assignee, name)
	t.Assignee = name
	return nil
}

// applyFollow: a write's follow: true, who writes follows the task from now
// on; false, no longer. To follow a task is to be told of its news as who
// made it is (newsFor, tellComment), without it being one's own to do: it
// is in no My tasks for it. Only oneself, as nobody writes under another's
// name (taskby.go): the write names no one. Only a shared task, with users:
// a private one has nobody else. Who follows is the task's (Followers, in
// its file): the news' rule and the mail read the task alone.
//
// Following is a look at the task: what was said before is no news to who
// starts to follow now, so their look is noted (markSeen), which writes no
// task. Nothing in the history: that someone follows is news to no one.
func (wk *Wiki) applyFollow(user asker, t *Task, data jsonObj) error {
	if !data.Has("follow") {
		return nil
	}
	follow, err := asBool(data["follow"], "follow")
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
	case wk.settings().Users == nil || user.Name == "":
		return refuseText("This wiki has no users, so nobody follows a task")
	case t.Owner.Personal():
		return refuseText("A private task is yours alone: there is no one else's news to follow. Put it in a shared list first (list)")
	default:
		t.Followers = append(slices.Clone(t.Followers), user.Name)
		wk.markSeen(user.Name, t)
	}
	return nil
}

// followersSeen: of the task's followers those who see it (canSeeTask):
// who is told of its news, and whose names are shown. One who no longer
// sees its list (a list narrowed, a group left) stays in the file and is
// told nothing, as an assignee who doesn't (assigneeGone).
func (wk *Wiki) followersSeen(t *Task) []string {
	var out []string
	for _, name := range t.Followers {
		if wk.canSeeTask(asUser(name), t) && wk.settings().Users[name] != nil {
			out = append(out, name)
		}
	}
	return out
}

// assignedOpen: how many open shared tasks each name is assigned, read
// from the file (the user commands have no running Zonewiki).
func (wk *Wiki) assignedOpen() map[string]int {
	n := map[string]int{}
	for _, t := range wk.taskFiles.OpenOf(taskmodel.SharedOwner) {
		if t.Assignee != "" && t.IsOpen() {
			n[t.Assignee]++
		}
	}
	return n
}

// handOnNote: what disabling or removing name says of the open tasks
// they are assigned; "" when they have none.
func (wk *Wiki) handOnNote(name string) string {
	n := wk.assignedOpen()[name]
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
func applyRecurrence(t *Task, data jsonObj, oldDue, oldStart string, oldRec *Recurrence) error {
	if data.Has("rec_type") {
		rtype, _ := jsonobj.As[string](data["rec_type"])
		switch rtype {
		case "daily", "weekly", "monthly", "yearly":
			n := 1
			if data.Has("rec_interval") {
				var err error
				if n, err = asInt(data["rec_interval"], "rec_interval"); err != nil {
					return err
				}
			}
			n = max(1, n)
			if n > taskmodel.RecIntervalMax {
				return refuseText("rec_interval must be at most " + strconv.Itoa(taskmodel.RecIntervalMax))
			}
			from := "due"
			if s, _ := jsonobj.As[string](data["rec_from"]); s == "completion" {
				from = "completion"
			}
			rec := &Recurrence{Type: rtype, Interval: n, From: from}
			// Re-saving the modal re-sends the recurrence: keep the series'
			// day of month unless its type or primary date changed …
			oldPrimary := firstNonEmpty(oldDue, oldStart)
			newPrimary := firstNonEmpty(t.DueDate, t.StartDate)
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
		if rec.Day > 0 && firstNonEmpty(t.DueDate, t.StartDate) != firstNonEmpty(oldDue, oldStart) {
			rec.Day = 0
		}
	}
	// An undo sends the whole old recurrence, day and lead included.
	if data.Has("recurrence") {
		rec := taskmodel.CleanRecurrence(data["recurrence"])
		t.Recurrence = rec
		if rec == nil && !data.Null("recurrence") {
			return refuseText("recurrence must be null or have a type")
		}
	}
	return nil
}

// firstNonEmpty: a, or b when a is empty.
func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// findForWriteLocked: the task with id (404 when user sees none such), and
// what a write of it takes: the open tasks user sees and, when it is a
// closed one, the closed tasks of its file (taskFiles.ReadTaskForWriteLocked):
// not every closed task of the wiki.
func (wk *Wiki) findForWriteLocked(user asker, id string) (active, closed []*Task, task *Task, err error) {
	if active, closed, err = wk.taskFiles.ReadTaskForWriteLocked(user, id); err != nil {
		return
	}
	for _, t := range slices.Concat(active, closed) {
		if t.ID == id {
			return active, closed, t, nil
		}
	}
	return nil, nil, nil, errNotFound
}

func without(tasks []*Task, id string) []*Task { return withoutIDs(tasks, map[string]bool{id: true}) }

// withoutIDs: tasks but those with an id in ids.
func withoutIDs(tasks []*Task, ids map[string]bool) []*Task {
	out := make([]*Task, 0, len(tasks))
	for _, t := range tasks {
		if !ids[t.ID] {
			out = append(out, t)
		}
	}
	return out
}

// updateTask changes a task's fields and status (complete, won't do, skip,
// reopen) from data as the API takes it; suffix follows the commit message
// (the MCP tools' summary).
func (wk *Wiki) updateTask(user asker, id string, data jsonObj, suffix string) (*Task, error) {
	wk.taskFiles.Lock()
	defer wk.taskFiles.Unlock()
	return wk.updateTaskLocked(user, id, data, suffix)
}

// changeTaskFields: the fields in data on the task t, as every write that
// changes a task's fields makes them, one task's (updateTaskLocked) or
// several's (the batch update): the text is the one the change started
// from (textUnchanged: or it is a conflict), the fields are applied, and
// who the description names now is logged. Returns them, to be told once
// the task is written (tellMentioned).
func (wk *Wiki) changeTaskFields(user asker, t *Task, data jsonObj) (named []string, err error) {
	wk.rememberBy(t) // an undo sends its comments and history back (taskby.go)
	if err := textUnchanged(t, data); err != nil {
		return nil, err
	}
	described := t.Description
	if err := wk.applyTaskFields(user, t, data, false); err != nil {
		return nil, err
	}
	return wk.logMentions(t, user, described, t.Description), nil
}

// sentBack: an undo sends the old history back with the old fields: of
// the entries Zonewiki has had for the task (knownHistory). Who made it is
// the task's created_by, which no history sent changes.
func (wk *Wiki) sentBack(user asker, t *Task, data jsonObj) {
	if data.Has("history") {
		t.History = wk.knownHistory(t.ID, sentHistory(cleanHistory(data["history"]), t.History), t.History)
		wk.checkBy(user.Name, t)
	}
}

// updateTaskLocked: updateTask under the task files' lock, which the caller
// holds: what is asked is read (the status, the position), the task found,
// a look at it noted or taken back (applySeen), its fields changed, its
// status moved (moveStatus) and its place in the order; then it is written
// in a commit that says what changed (statusMessage), and who it was given
// to and who it names are told.
func (wk *Wiki) updateTaskLocked(user asker, id string, data jsonObj, suffix string) (*Task, error) {
	st, err := statusAsked(data)
	if err != nil {
		return nil, err
	}
	pos, positioned, err := positionField(data)
	if err != nil {
		return nil, err
	}
	active, closed, t, err := wk.findForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	before := assignedBefore{t.ID: t.Assignee}
	if err := wk.applySeen(user, t, data); err != nil {
		return nil, err
	}
	named, err := wk.changeTaskFields(user, t, data)
	if err != nil {
		return nil, err
	}
	didSkip := st.skip && t.IsOpen()
	active, closed = wk.moveStatus(user, t, data, st, active, closed)
	// position: its place in the manual order, which only an open task has
	// (still, or reopened by this write).
	if positioned {
		if err := wk.moveTo(user, active, []string{t.ID}, pos); err != nil {
			return nil, err
		}
	}
	wk.sentBack(user, t, data)
	if err := wk.taskFiles.WriteBothLocked(user, active, closed, statusMessage(data, st, didSkip)+suffix); err != nil {
		return t, err
	}
	wk.tellAssigned(user.Name, before, t)
	wk.tellMentioned(user.Name, t, named)
	return t, nil
}

// statusChange: the status a write of a task asks for, from its skip,
// wont_do and completed (each false when not given: whether it was is
// asked of the data).
type statusChange struct{ skip, wontDo, done bool }

// statusAsked: the status data asks for, refused where one of its fields
// is no yes or no.
func statusAsked(data jsonObj) (statusChange, error) {
	var status [3]bool
	for i, k := range []string{"skip", "wont_do", "completed"} {
		var err error
		if status[i], err = boolField(data, k); err != nil {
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
func (wk *Wiki) applySeen(user asker, t *Task, data jsonObj) error {
	seen, err := boolField(data, "seen")
	if err != nil {
		return err
	}
	if seen && wk.newsFor(t, user).Kind != "" {
		// Their look is theirs: kept beside the tasks (taskseen.go), so this
		// writes no task and commits nothing.
		wk.markSeen(user.Name, t)
	}
	// seen false: that look taken back (Mark unread and Undo on Updates):
	// the task has the news again that it had before it.
	if !seen && data.Has("seen") && user.Name != "" {
		wk.unseeTask(user.Name, t.ID)
	}
	return nil
}

// moveStatus: the task t with the status st that data asks for, between
// the open tasks (active) and the closed ones, which it returns: skipped
// (the next occurrence spawned), closed as won't do, completed (a keep task
// back in the pool), or reopened. A status it has already changes nothing.
func (wk *Wiki) moveStatus(user asker, t *Task, data jsonObj, st statusChange, active, closed []*Task) ([]*Task, []*Task) {
	id := t.ID
	switch {
	case st.skip && t.IsOpen():
		// Skip this occurrence: archived as won't-do, the next one spawned
		// (a plain won't-do ends the series).
		wk.logEvent(t, user.Name, "skipped", "", "")
		spawned := wk.spawnRecurring(user, t, active, true)
		t.ClosedAt = wk.timestamp()
		t.WontDo = true
		active = without(active, id)
		closed = append(closed, t)
		if spawned != nil {
			active = append(active, spawned)
		}
	case data.Has("wont_do"):
		if st.wontDo && t.IsOpen() {
			// Won't do: to closed, abandoned; no next occurrence.
			t.ClosedAt = wk.timestamp()
			t.WontDo = true
			wk.logEvent(t, user.Name, "wontdo", "", "")
			active = without(active, id)
			closed = append(closed, t)
		} else if !st.wontDo && !t.IsOpen() {
			// Reopen (also takes away what a skip spawned).
			active = wk.uncompleteTask(user, t, active, nil)
			closed = without(closed, id)
			active = append(active, t)
		}
	case data.Has("completed"):
		switch {
		case st.done && t.Keep && t.IsOpen():
			wk.keepDone(user, t) // stays open, back in the pool
		case st.done && t.IsOpen():
			spawned := wk.completeTask(user, t, "", active)
			active = without(active, id)
			closed = append(closed, t)
			if spawned != nil {
				active = append(active, spawned)
			}
		case !st.done && !t.IsOpen():
			active = wk.uncompleteTask(user, t, active, nil)
			closed = without(closed, id)
			active = append(active, t)
		}
	}
	return active, closed
}

// statusMessage: the commit message of a task's update, by the status
// data asked for (didSkip: it was skipped).
func statusMessage(data jsonObj, st statusChange, didSkip bool) string {
	switch {
	case didSkip:
		return "Skip task"
	case data.Has("wont_do"):
		if !st.wontDo {
			return "Reopen task"
		}
		return "Close task as won't do"
	case data.Has("completed"):
		if !st.done {
			return "Uncomplete task"
		}
		return "Complete task"
	}
	return "Update task"
}

// textUnchanged: a write that changes a task's title or description may say
// what it started from (was: {title, description}, as the dialog does):
// when the task's text is another one by now, someone else changed it
// meanwhile, and writing would take their change away. Refused (409), with
// nothing written: the dialog keeps what was typed. Fields are merged by
// writing only what changed; a text can't be.
func textUnchanged(t *Task, data jsonObj) error {
	if !data.Has("was") {
		return nil
	}
	was, ok := jsonobj.As[jsonObj](data["was"])
	if !ok {
		return refuseText("was must be an object")
	}
	for k, now := range map[string]string{"title": t.Title, "description": t.Description} {
		if !was.Has(k) || !data.Has(k) {
			continue
		}
		if s, _ := jsonobj.As[string](was[k]); strings.TrimSpace(s) != now {
			return refuseTextAs(refusedConflict, "Someone changed this task's "+k+" while you were editing it. Copy what you wrote, close the dialog and open the task again.")
		}
	}
	return nil
}

// toggleNoteCheck ticks or unticks the Nth checkbox of a task's notes.
func (wk *Wiki) toggleNoteCheck(user asker, id string, idx int) (*Task, error) {
	wk.taskFiles.Lock()
	defer wk.taskFiles.Unlock()
	_, _, t, err := wk.findForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	text := t.Description
	toggled := wk.toggleNthCheckbox(text, idx, false, wk.now())
	if toggled == text {
		return t, nil
	}
	data := jsonObj{}
	data.Set("description", toggled)
	return wk.updateTaskLocked(user, id, data, "")
}

// addComment adds a comment (a status line) to a task, open or done.
func (wk *Wiki) addComment(user asker, id string, text string, message string) (*Task, error) {
	s, err := commentText(text)
	if err != nil {
		return nil, err
	}
	wk.taskFiles.Lock()
	defer wk.taskFiles.Unlock()
	active, closed, t, err := wk.findForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	t.Comments = append(cleanCommentList(t.Comments),
		Comment{ID: newCommentID(), At: wk.now().Format("2006-01-02T15:04"), By: user.Name, Text: s})
	named := wk.logMentions(t, user, "", s)
	if err := wk.taskFiles.WriteBothLocked(user, active, closed, message); err != nil {
		return t, err
	}
	wk.tellComment(user.Name, t, s, named)
	return t, nil
}

// taskComment: the index of a task's comment by id (its comments cleaned
// first).
func taskComment(t *Task, cid string) (int, error) {
	t.Comments = cleanCommentList(t.Comments)
	for i, c := range t.Comments {
		if c.ID == cid {
			return i, nil
		}
	}
	return 0, errNotFound
}

// errNotYours: a task only its maker or an admin deletes.
var errNotYours = refuseTextAs(refusedReadOnly, "Only who made a task, or an admin, deletes it")

const broughtMax = 20000

// noteBrought: user imported the tasks ids.
func (wk *Wiki) noteBrought(user string, ids []string) {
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
// also what takes back a task just made: the editor's Make task); an admin
// any; and what they imported, while Zonewiki runs (the import's undo). A task
// someone else made is closed (Won't do), not deleted: others have seen it.
func (wk *Wiki) mayDeleteTask(user asker, t *Task) bool {
	s := wk.settings()
	if s.Users == nil || t.Owner.Personal() || t.CreatedBy == user.Name || t.CreatedBy == "" || s.isAdmin(user.Name) {
		return true
	}
	wk.brought.Lock()
	defer wk.brought.Unlock()
	return wk.brought.by[t.ID] == user.Name
}

func (wk *Wiki) deleteTask(user asker, id, message string) error {
	wk.taskFiles.Lock()
	defer wk.taskFiles.Unlock()
	return wk.deleteTasksLocked(user, map[string]bool{id: true}, message)
}

func (wk *Wiki) deleteTasksLocked(user asker, ids map[string]bool, message string) error {
	active, closed, err := wk.taskFiles.ReadTasksForWriteLocked(user, ids)
	if err != nil {
		return err
	}
	for _, t := range slices.Concat(active, closed) {
		if ids[t.ID] {
			if !wk.mayDeleteTask(user, t) {
				return errNotYours
			}
			wk.rememberBy(t) // the undo restores it
		}
	}
	return wk.taskFiles.WriteBothLocked(user, withoutIDs(active, ids), withoutIDs(closed, ids), message)
}

func idSet(ids []string) map[string]bool {
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	return set
}

// selectTasks: the tasks that pass keep, and their ids.
func selectTasks(tasks []*Task, keep func(*Task) bool) ([]*Task, map[string]bool) {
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

// tagTasks adds the tags add to the tasks ids and takes remove off them
// (case ignored; a tag a task has keeps its spelling), open and closed,
// in one commit; the batch-tag route and the MCP tools share it.
func (wk *Wiki) tagTasks(user asker, ids, add, remove []string, message string) ([]*Task, error) {
	set := idSet(ids)
	addTags, removeTags := taskmodel.CleanTags(add), taskmodel.CleanTags(remove)
	if len(set) == 0 || len(addTags) == 0 && len(removeTags) == 0 {
		return nil, refuseText("Give task ids and tags to add or remove")
	}
	wk.taskFiles.Lock()
	defer wk.taskFiles.Unlock()
	active, closed, err := wk.taskFiles.ReadTasksForWriteLocked(user, set)
	if err != nil {
		return nil, err
	}
	updated := []*Task{}
	for _, t := range slices.Concat(active, closed) {
		if !set[t.ID] {
			continue
		}
		t.Tags = retag(t.Tags, addTags, removeTags)
		updated = append(updated, t)
	}
	return updated, wk.taskFiles.WriteBothLocked(user, active, closed, message)
}

// ---- the manual order ----

// taskMove: a task given its place in the manual order between two tasks,
// named by their ids: After, the one now before it ("": none), and Before,
// the next one after it that doesn't move ("": none). What a list sends
// for a drop (TasksCore.orderMoves), and what a position comes to
// (movesTo).
type taskMove struct{ ID, After, Before string }

// manualOrder: the manual order as a write places tasks in it. The order is
// one for every open task of the wiki, and a user sees their part of it:
// active is that part (the open tasks the write has, and writes), and of
// every other owner's tasks it knows what the order needs, never more: the
// two ends (a task put on top is above every task), and, where room has to
// be made, their places (others, read then).
type manualOrder struct {
	user   asker
	active []*Task
	// The ends of the others' part of the order (any: they have one).
	lo, hi float64
	any    bool
	// others: every other owner's open tasks, once room had to be made
	// (loaded); they are written when a place of theirs changed.
	others []*Task
	loaded bool
}

// orderFor: the manual order for a write by user that has the open tasks
// active (under the task lock).
func (wk *Wiki) orderFor(user asker, active []*Task) *manualOrder {
	o := &manualOrder{user: user, active: active}
	o.lo, o.hi, o.any = wk.taskFiles.OthersOrderEnds(user)
	return o
}

// ends: the lowest and highest place in the whole order, t's own aside;
// any: a task has one.
func (o *manualOrder) ends(t *Task) (lo, hi float64, any bool) {
	lo, hi, any = o.lo, o.hi, o.any
	for _, x := range o.active {
		if x == t || x.SortOrder == nil {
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

// placeTasks gives each moved task of active (the open tasks a write by
// user has) its place between its two (placeBetween), one after the other,
// in the order the server has by then: so a list that is stale in a browser
// doesn't put its old order back over what someone ranked meanwhile. A
// task or neighbour that isn't among active counts as none. A task not yet
// placed is placed first where it is shown (placeUnplaced).
func (wk *Wiki) placeTasks(user asker, active []*Task, moves []taskMove) {
	if len(moves) == 0 {
		return
	}
	o := wk.orderFor(user, active)
	o.placeUnplaced()
	byID := make(map[string]*Task, len(active))
	for _, t := range active {
		byID[t.ID] = t
	}
	for _, m := range moves {
		if t := byID[m.ID]; t != nil {
			o.placeBetween(wk, t, byID[m.After], byID[m.Before])
		}
	}
}

// placeUnplaced gives each task of active that has no place in the manual
// order (no sort_order: a task from a file edited by hand, an import, an
// older Zonewiki; a new one is placed when it is made) the place it is shown
// at: above every placed task, newest first, as the views list them
// (TasksCore.byOpenOrder, which reverses the list first, so of two made at
// the same moment the later in the file comes first). So a move, or a
// position, lands where it was asked for, and nothing jumps.
func (o *manualOrder) placeUnplaced() {
	var unplaced []*Task
	for _, t := range o.active {
		if t.SortOrder == nil {
			unplaced = append(unplaced, t)
		}
	}
	top, _, _ := o.ends(nil)
	slices.Reverse(unplaced)
	slices.SortStableFunc(unplaced, func(a, b *Task) int { return strings.Compare(b.CreatedAt, a.CreatedAt) })
	for i, t := range unplaced {
		f := top - float64(len(unplaced)-i)
		t.SortOrder = &f
	}
}

// placeBetween gives t the place in the manual order between the tasks
// after (the one before it; nil: none) and before (the one that follows;
// nil: none): a number between theirs (Task.SortOrder), so no other task
// is written. With none before it, it is the first of what its user sees,
// and goes above every task; with none after it, below every task. A
// neighbour that is in no order (anymore) counts as none, and two that are
// not in that order (the other way round, or one number: a list in a
// browser that was stale) leave after to say where. When the numbers
// between two are used up, room is made there (makeRoom).
func (o *manualOrder) placeBetween(wk *Wiki, t, after, before *Task) {
	val := func(n *Task) (float64, bool) {
		if n == nil || n == t || n.SortOrder == nil {
			return 0, false
		}
		return *n.SortOrder, true
	}
	lo, hasLo := val(after)
	hi, hasHi := val(before)
	crossed := hasLo && hasHi && hi <= lo
	top, bottom, any := o.ends(t)
	var f float64
	switch {
	case hasLo && hasHi && !crossed:
		if f = lo + (hi-lo)/2; !(f > lo && f < hi && hi-lo > orderRoom) {
			f = o.makeRoom(wk, t, lo)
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

// makeRoom makes room for t right after the place lo, where the numbers
// are used up, and returns its place there. It numbers anew only the tasks
// around that place, as few as give every two of them orderStep between
// them (twice as many at each try, the ends of the order moving out
// freely), each in the order it is in: so a team's ranking in one spot
// writes the tasks crowded there, not every task of the wiki. The order is
// one for all tasks, so tasks of owners the user doesn't read may stand
// there: their places change with the others (the store writes them in a
// commit of Zonewiki's own, taskfiles.Store.WriteOthersLocked), and nothing
// else of them is read here.
func (o *manualOrder) makeRoom(wk *Wiki, t *Task, lo float64) float64 {
	if !o.loaded {
		o.others, o.loaded = wk.taskFiles.OthersOpenLocked(o.user), true
	}
	var ranked []*Task
	for _, x := range slices.Concat(o.active, o.others) {
		if x.SortOrder != nil && x != t {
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
	changed := false
	for i, x := range ranked[a : b+1] {
		slot := i
		if a+i > at {
			slot++ // past the place left for t
		}
		if f := from + step*float64(slot); f != *x.SortOrder {
			x.SortOrder = &f
			changed = changed || slices.Contains(o.others, x)
		}
	}
	if changed {
		wk.taskFiles.WriteOthersLocked(o.others)
	}
	// The others' ends are their places now.
	o.lo, o.hi, o.any = 0, 0, false
	for _, x := range o.others {
		if x.SortOrder != nil {
			if !o.any || *x.SortOrder < o.lo {
				o.lo = *x.SortOrder
			}
			if !o.any || *x.SortOrder > o.hi {
				o.hi = *x.SortOrder
			}
			o.any = true
		}
	}
	return from + step*float64(at-a+1)
}

// orderPos: a position in the manual order that a write puts tasks at: At
// "top" or "bottom", or "after" or "before" the task Task (its id).
type orderPos struct{ At, Task string }

// field: pos as a write's position (positionField).
func (pos orderPos) field() any {
	if pos.Task == "" {
		return pos.At
	}
	return map[string]string{pos.At: pos.Task}
}

// positionField: a write's position in the manual order, data's
// "position": "top", "bottom", {"after": id} or {"before": id}; has is
// false without one.
func positionField(data jsonObj) (pos orderPos, has bool, err error) {
	if !data.Has("position") || data.Null("position") {
		return pos, false, nil
	}
	bad := refuseText(`position must be "top", "bottom", {"after": id} or {"before": id}`)
	if s, ok := jsonobj.As[string](data["position"]); ok {
		if s != "top" && s != "bottom" {
			return pos, false, bad
		}
		return orderPos{At: s}, true, nil
	}
	o, ok := jsonobj.As[jsonObj](data["position"])
	if !ok || len(o) != 1 {
		return pos, false, bad
	}
	for _, at := range []string{"after", "before"} {
		if id, ok := jsonobj.As[string](o[at]); ok && id != "" {
			return orderPos{At: at, Task: id}, true, nil
		}
	}
	return pos, false, bad
}

// movesTo: the moves (placeTasks) that put the tasks ids, in that order, at
// pos in the manual order of active, the open tasks the user sees: the
// first right after pos's task, right before it, above the first task or
// below the last; each next one right after the one before it. Every task
// of active has its place (moveTo places the unplaced first).
// The manual order is one for all tasks (sort_order), so a position
// between two tasks there is between them in every view that shows both:
// their list's, All tasks, search_tasks'. My tasks' own order, the user's
// alone once they rank there (mineOrder), is another: as a move in a
// list's view does, this leaves it as it is. A task that is closed, or
// that the user doesn't see, is none of active: refused in the same words
// either way.
func movesTo(active []*Task, ids []string, pos orderPos) ([]taskMove, error) {
	byID := make(map[string]*Task, len(active))
	for _, t := range active {
		byID[t.ID] = t
	}
	moving := idSet(ids)
	for _, id := range ids {
		if byID[id] == nil {
			return nil, refuseText("Only an open task has a position in the manual order")
		}
	}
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
		switch {
		case by == nil:
			return nil, refuseText("The task to put it after or before is closed or not there: only open tasks have a position in the manual order")
		case moving[by.ID]:
			return nil, refuseText("A task can't be put after or before itself")
		}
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
		return nil, refuseText("A position is top, bottom, after or before a task")
	}
	moves := make([]taskMove, 0, len(ids))
	for _, id := range ids {
		if !slices.ContainsFunc(moves, func(m taskMove) bool { return m.ID == id }) {
			moves = append(moves, taskMove{ID: id, After: after, Before: before})
			after = id
		}
	}
	return moves, nil
}

// moveTo puts the tasks ids, in that order, at pos in the manual order of
// active (movesTo, placeTasks), or refuses with nothing changed.
func (wk *Wiki) moveTo(user asker, active []*Task, ids []string, pos orderPos) error {
	wk.orderFor(user, active).placeUnplaced()
	moves, err := movesTo(active, ids, pos)
	if err == nil {
		wk.placeTasks(user, active, moves)
	}
	return err
}

// reorderTasks puts the open tasks ids, in that order, at pos in the manual
// order (moveTo: what a move in a list's view does, POST
// /api/tasks/reorder's moves), in one commit by user; the MCP tools'
// update_task. Returns those tasks, as written, in that order.
func (wk *Wiki) reorderTasks(user asker, ids []string, pos orderPos, message string) ([]*Task, error) {
	if err := wk.mayWriteTasks(user); err != nil {
		return nil, err
	}
	wk.taskFiles.Lock()
	defer wk.taskFiles.Unlock()
	active, err := wk.taskFiles.ReadOpenStrict(user)
	if err != nil {
		return nil, err
	}
	if err := wk.moveTo(user, active, ids, pos); err != nil {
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
	return moved, wk.taskFiles.WriteOpenLocked(user, active, message)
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
func (u *taskUndo) title() string {
	t := u.to
	if t == nil {
		t = u.left
	}
	return "“" + taskLabel(t) + "”"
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
func (wk *Wiki) tasksOfCommit(sha string, files []fileChange) (map[string]*taskUndo, error) {
	before, after := map[string]*Task{}, map[string]*Task{}
	read := func(rev, rel string, into map[string]*Task) error {
		owner, _ := wk.taskFiles.FileOwner(rel)
		text, ok := wk.gitShow(rev, filepath.Join(wk.cfg.Data, rel))
		if !ok {
			return refuseTextAs(refusedConflict, "Change "+runePrefix(sha, 7)+": its tasks can't be read from the history.")
		}
		if strings.TrimSpace(text) == "" {
			return nil
		}
		tasks, ok := taskmodel.Parse([]byte(text))
		if !ok {
			return refuseTextAs(refusedConflict, "Change "+runePrefix(sha, 7)+": its tasks can't be read from the history.")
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
func (wk *Wiki) taskUndoPlan(shas []string, files map[string][]fileChange) ([]*taskUndo, error) {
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
					return nil, refuseText("Change " + runePrefix(s.sha, 7) + " is too far back to undo together with later changes of its tasks: undo it on its own.")
				}
			}
			slices.SortFunc(steps, func(a, b step) int { return cmp.Compare(at[b.sha], at[a.sha]) }) // oldest first
			for i := 1; i < len(steps); i++ {
				if !sameTask(steps[i].u.to, steps[i-1].u.left) {
					return nil, refuseTextAs(refusedConflict, "The task "+steps[i].u.title()+" was changed between these changes: undoing them would take that along.")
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

// taskUndoLocked: the tasks of plan put back (under taskFiles.Lock), as
// the write that does it: each that is as the changes left it (Same, and
// kept by the same owner: not changed again since, by anyone), back as it
// was before them, whole, its history too (an undo from Changes is a
// change like any other, in Changes; the task's history reads as it did
// before the change); one that already is as it was, left. Refused, before
// anything is written, where a task was changed again since, or isn't the
// user's to put back (mayUndoTask).
func (wk *Wiki) taskUndoLocked(user asker, plan []*taskUndo) (*taskUndoWrite, error) {
	if err := wk.mayWriteTasks(user); err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, u := range plan {
		ids[u.id] = true
	}
	active, closed, err := wk.taskFiles.ReadTasksForWriteLocked(user, ids)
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
	lists := wk.taskLists(user)
	tw := &taskUndoWrite{}
	put := map[string]bool{}
	for _, u := range plan {
		cur := current[u.id]
		if cur == nil && u.left == nil {
			if every == nil {
				every = wk.taskFiles.IDsLocked()
			}
			if every[strings.ToLower(u.id)] { // there again, where user doesn't see it
				return nil, refuseTextAs(refusedConflict, "The task "+u.title()+" was changed again since: undoing would take that along.")
			}
		}
		switch {
		case sameTask(cur, u.to):
			continue // as it was already
		case !sameTask(cur, u.left):
			return nil, refuseTextAs(refusedConflict, "The task "+u.title()+" was changed again since: undoing would take that along.")
		}
		if err := wk.mayUndoTask(user, u, cur, lists); err != nil {
			return nil, err
		}
		put[u.id] = true
		switch {
		case u.to == nil:
			tw.gone = append(tw.gone, u.title())
		case u.left == nil:
			tw.returned = append(tw.returned, u.title())
		default:
			tw.back = append(tw.back, u.title())
		}
	}
	tw.active, tw.closed = withoutIDs(active, put), withoutIDs(closed, put)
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
// (canWriteList), or into its user's own Inbox; a shared task never into
// a private place, and into a list fewer people see only by who made it or
// an admin (mayNarrowTask), as a move takes it there (applyList).
func (wk *Wiki) mayUndoTask(user asker, u *taskUndo, cur *Task, lists map[string]ListInfo) error {
	if u.to == nil {
		if !wk.mayDeleteTask(user, cur) {
			return refuseText("The change made the task " + u.title() + ", and undoing it would delete it: only who made a task, or an admin, deletes it.")
		}
		return nil
	}
	to := u.to
	if to.Owner.Personal() && wk.lacksPrivate(user) {
		return refuseText(noPrivateMsg)
	}
	if to.List != "" {
		l, ok := lists[taskList(to, lists)]
		if !ok {
			return refuseTextAs(refusedConflict, "The task "+u.title()+" was in the list #"+to.List+", which isn't there any more: undoing would leave it in none.")
		}
		if !wk.canWriteList(user, l) {
			return errReadOnly
		}
	} else if wk.settings().Users != nil && !wk.ownerPlace(to.Owner).own(wk, user) {
		return refuseText("The task " + u.title() + " was in no list: a shared task is always in one, and Undo doesn't put it back so.")
	}
	if cur == nil {
		return nil
	}
	if l, ok := lists[taskList(cur, lists)]; ok && cur.List != "" && !wk.canWriteList(user, l) {
		return errReadOnly
	}
	switch fromPrivate, toPrivate := cur.Owner.Personal(), to.Owner.Personal(); {
	case toPrivate && !fromPrivate:
		return refuseText("The change shared the task " + u.title() + ": a shared task stays shared, others have seen it, and Undo doesn't make it private again.")
	case !toPrivate && !fromPrivate:
		if lost := wk.taskLosers(cur.Owner, to.Owner); len(lost) > 0 && !wk.mayNarrowTask(user, cur) {
			return refuseText(namesOr(lost, 3, "") + " would no longer see the task " + u.title() + ": it was in #" + to.List +
				", which is for fewer people than it is seen by now. Only who made a task, or an admin, moves it there")
		}
	}
	return nil
}
