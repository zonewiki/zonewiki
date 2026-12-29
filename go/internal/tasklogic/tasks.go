// A task request's fields read and checked, its order and position among
// the open tasks, recurrence, status words, and an undo of tasks: the pure
// part of the wiki's task operations (wiki/tasks.go does the writes).

package tasklogic

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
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
func BoolField(data jsonobj.Obj, k string) (bool, error) {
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
func ListField(data jsonobj.Obj, k string) ([]json.RawMessage, bool) {
	if !data.Has(k) {
		return []json.RawMessage{}, true
	}
	return jsonobj.As[[]json.RawMessage](data[k])
}

// IDList: the body's ids, a list of task-id strings, none of them empty:
// which of the tasks without an id that would be can't be told.
func IDList(data jsonobj.Obj) ([]string, error) {
	if !data.Has("ids") {
		return []string{}, nil
	}
	ids, ok := jsonobj.As[[]string](data["ids"])
	if !ok || slices.Contains(ids, "") {
		return nil, refusal.Refuse(msgTaskIdsNotList)
	}
	return ids, nil
}

// strptime's %Y-%m-%d: four digits, then a month and a day of one or two.
var strptimeDayRE = regexp.MustCompile(`^(\d{4})-(1[0-2]|0[1-9]|[1-9])-(3[01]|[12]\d|0[1-9]|[1-9]| [1-9])$`)

// CleanDay: s as a task's date is kept, YYYY-MM-DD with its month and day
// zero-padded; ok false when it is no day. Read as strptime's %Y-%m-%d (a
// month and a day of one or two digits, a space before a day of one), so a
// date the API took before is still one; kept padded, since every date is
// compared as text, here and in the browser (2026-1-5 would sort after
// 2026-10-01).
func CleanDay(s string) (string, bool) {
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

// ValidateDate: raw as a date field: null or "" is none (""), else a
// valid date, as YYYY-MM-DD (CleanDay).
func ValidateDate(raw json.RawMessage) (string, error) {
	s, ok := jsonobj.As[string](raw)
	if jsonobj.IsNull(raw) || ok && s == "" {
		return "", nil
	}
	day, valid := CleanDay(s)
	if !ok || !valid {
		return "", refusal.Refuse(msgTaskDateInvalid)
	}
	return day, nil
}

// fieldText: s as a form's text field gives it back: every line end "\n",
// no blanks around it.
func fieldText(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
}

// CommentText: a new comment's text, stripped; an empty one is refused, and
// one longer than commentMax, never cut.
func CommentText(s string) (string, error) {
	// Lines as a file keeps them, whatever the browser's form sent.
	if s = fieldText(s); s == "" {
		return "", refusal.Refuse(msgTaskCommentEmpty)
	}
	if n := utf8.RuneCountInString(s); n > commentMax {
		return "", refusal.Refuse(msgTaskCommentTooLong, commentMax, n)
	}
	return s, nil
}

// ApplyOrder: a write's keep and importance. Not a sort_order: a task's
// place in the manual order is given as a position or a move (MoveTo,
// PlaceTasks), which place it by its neighbours as the server has them; a
// number sent with a task (one read earlier and sent back whole) is left
// aside.
func ApplyOrder(t *taskmodel.Task, data jsonobj.Obj) error {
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

// WrittenAssignee: whom the write data gives the task t to, as user names
// them ("me", "none", null), t's assignee where it names no one: what
// applyAssignee checks, and whom a move to another space asks of
// (TaskMoveAsked), as applyList runs first.
func WrittenAssignee(user asker.Asker, t *taskmodel.Task, data jsonobj.Obj) (string, error) {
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

// HadAssignee: t's history says it was assigned to name.
func HadAssignee(t *taskmodel.Task, name string) bool {
	for _, e := range t.History {
		if e.Event == "assigned" && (e.From == name || e.To == name) {
			return true
		}
	}
	return false
}

// writtenRecurrence: the recurrence rec_type, rec_interval and rec_from in
// data make of the task's own, old (its Type "" for none): each not sent
// stays as it is there, else every 1, from due. Nil for none: a rec_type
// that is none, or none sent for a task that doesn't repeat.
func writtenRecurrence(data jsonobj.Obj, old *taskmodel.Recurrence) (*taskmodel.Recurrence, error) {
	rec := &taskmodel.Recurrence{Type: old.Type, Interval: max(1, old.Interval), From: FirstNonEmpty(old.From, "due")}
	if data.Has("rec_type") {
		switch rec.Type, _ = jsonobj.As[string](data["rec_type"]); rec.Type {
		case "daily", "weekly", "monthly", "yearly":
		default:
			return nil, nil
		}
	}
	if rec.Type == "" {
		return nil, nil
	}
	if data.Has("rec_interval") {
		n, err := AsInt(data["rec_interval"], "rec_interval")
		if err != nil {
			return nil, err
		}
		if n > taskmodel.RecIntervalMax {
			return nil, refusal.Refuse(msgTaskRecIntervalTooLarge, taskmodel.RecIntervalMax)
		}
		rec.Interval = max(1, n)
	}
	if data.Has("rec_from") {
		rec.From = "due"
		if s, _ := jsonobj.As[string](data["rec_from"]); s == "completion" {
			rec.From = "completion"
		}
	}
	return rec, nil
}

// ApplyRecurrence: a write's recurrence (rec_type, rec_interval, rec_from:
// writtenRecurrence; or the whole recurrence an undo sends), and what a changed date does to
// the one the task has. oldDue, oldStart, oldRec: the task's before the
// write.
//
//zone:complex 22
func ApplyRecurrence(t *taskmodel.Task, data jsonobj.Obj, oldDue, oldStart string, oldRec *taskmodel.Recurrence) error {
	if data.Has("rec_type") || data.Has("rec_interval") || data.Has("rec_from") {
		rec, err := writtenRecurrence(data, oldRec)
		if err != nil {
			return err
		}
		if rec != nil {
			// Re-saving the modal re-sends the recurrence: keep the series'
			// day of month unless its type or primary date changed …
			oldPrimary := FirstNonEmpty(oldDue, oldStart)
			newPrimary := FirstNonEmpty(t.DueDate, t.StartDate)
			if oldRec.Day > 0 && oldRec.Type == rec.Type && newPrimary == oldPrimary {
				rec.Day = oldRec.Day
			}
			// … and a clamped start's remembered gap while neither date changed.
			if oldRec.Lead != nil && t.DueDate == oldDue && t.StartDate == oldStart {
				lead := *oldRec.Lead
				rec.Lead = &lead
			}
		}
		t.Recurrence = rec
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

// Without: tasks but those of gone, the tasks themselves, never by their
// id: two owners' tasks can have one, and a write that takes one out of
// what it files would drop the other.
func Without(tasks []*taskmodel.Task, gone ...*taskmodel.Task) []*taskmodel.Task {
	out := make([]*taskmodel.Task, 0, len(tasks))
	set := make(map[*taskmodel.Task]bool, len(gone))
	for _, t := range gone {
		set[t] = true
	}
	for _, t := range tasks {
		if !set[t] {
			out = append(out, t)
		}
	}
	return out
}

// FirstOfIDs: of tasks, one of each of refs, in their order: the first
// that may takes, else the first (whose write is then refused): of two
// owners' tasks of one id a write of several takes one, as a write of one,
// or the copy named, or both where both are.
func FirstOfIDs(tasks []*taskmodel.Task, refs taskmodel.TaskRefs, may func(*taskmodel.Task) bool) []*taskmodel.Task {
	first, able := map[taskmodel.TaskRef]*taskmodel.Task{}, map[taskmodel.TaskRef]bool{}
	for _, t := range tasks {
		for _, ref := range refs.Of(t.ID, t.Owner) {
			if able[ref] {
				continue
			}
			if ok := may(t); ok || first[ref] == nil {
				first[ref], able[ref] = t, ok
			}
		}
	}
	return SelectTasks(tasks, func(t *taskmodel.Task) bool {
		return slices.ContainsFunc(refs.Of(t.ID, t.Owner), func(ref taskmodel.TaskRef) bool { return first[ref] == t })
	})
}

// RefSet: the tasks a request names by texts (place.ParseTaskRef), as a read
// of several tasks takes them.
func RefSet(texts []string) taskmodel.TaskRefs {
	refs := taskmodel.TaskRefs{}
	for _, text := range texts {
		refs[place.ParseTaskRef(text)] = true
	}
	return refs
}

// ByRef: which of tasks a reference names, an id alone the first of it; nil
// for none.
func ByRef(tasks []*taskmodel.Task) func(text string) *taskmodel.Task {
	by := make(map[taskmodel.TaskRef]*taskmodel.Task, 2*len(tasks))
	for _, t := range slices.Backward(tasks) {
		by[taskmodel.TaskRef{ID: t.ID}] = t
		by[taskmodel.TaskRef{ID: t.ID, Owner: t.Owner, Copy: true}] = t
	}
	return func(text string) *taskmodel.Task { return by[place.ParseTaskRef(text)] }
}

// RefText: t named so that no other owner's task of its id is meant.
func RefText(t *taskmodel.Task) string { return place.TaskRefText(t.ID, t.Owner) }

// Status: the status a write of a task asks for (StatusAsked).
type Status int

// The statuses a write asks for: none, open (again), done, closed as won't
// do, and skipped, which closes a repeating task's occurrence as won't do
// and goes on with the next.
const (
	StatusNone Status = iota
	StatusOpen
	StatusDone
	StatusWontDo
	StatusSkip
)

// StatusAsked: the one status data asks for by its skip, wont_do and
// completed, refused where one of them is no yes or no, or where they ask
// for two. wont_do false and completed false both ask for open; skip false
// asks for nothing.
func StatusAsked(data jsonobj.Obj) (Status, error) {
	asked := StatusNone
	for _, f := range []struct {
		key     string
		yes, no Status
	}{{"skip", StatusSkip, StatusNone}, {"wont_do", StatusWontDo, StatusOpen}, {"completed", StatusDone, StatusOpen}} {
		if !data.Has(f.key) {
			continue
		}
		on, err := AsBool(data[f.key], f.key)
		if err != nil {
			return StatusNone, err
		}
		st := f.no
		if on {
			st = f.yes
		}
		if st != StatusNone && asked != StatusNone && st != asked {
			return StatusNone, refusal.Refuse(msgTaskTwoStatuses)
		}
		asked = max(asked, st)
	}
	return asked, nil
}

// MovedMessage: the commit message of a write that moved a task (tasks:
// several) to another space: the move first, whatever else it changed
// (msg, its words without the move), and no space named, as the commit is
// read in both.
func MovedMessage(msg commitwords.Subject, tasks bool) commitwords.Subject {
	moved, and := commitwords.TaskMoved, commitwords.TaskMovedAnd
	if tasks {
		moved, and = commitwords.TasksMoved, commitwords.TasksMovedAnd
	}
	if msg == commitwords.TaskUpdated.Say() || msg == commitwords.TasksUpdated.Say() {
		return moved.Say()
	}
	return and.Say(strings.ToLower(string(msg[:1])) + string(msg[1:]))
}

// StatusMessage: the commit message of a task's update, by the status st
// that data asked for (didSkip: it was skipped).
func StatusMessage(data jsonobj.Obj, st Status, didSkip bool) commitwords.Subject {
	switch {
	case didSkip:
		return commitwords.TaskSkipped.Say()
	case st == StatusWontDo:
		return commitwords.TaskClosedWontDo.Say()
	case st == StatusDone:
		return commitwords.TaskCompleted.Say()
	case st == StatusOpen && data.Has("wont_do"):
		return commitwords.TaskReopened.Say()
	case st == StatusOpen:
		return commitwords.TaskUncompleted.Say()
	}
	return commitwords.TaskUpdated.Say()
}

// TextUnchanged: a write that changes a task's title or description may say
// what it started from (was: {title, description}, as the dialog does):
// when the task's text is another one by now, someone else changed it
// meanwhile, and writing would take their change away. Refused (409), with
// nothing written: the dialog keeps what was typed. Fields are merged by
// writing only what changed; a text can't be. Both sides are compared as a
// form's field gives them (fieldText; a title's drops its line breaks): a
// text kept otherwise, by the API or a file edited by hand, was changed by
// no one.
func TextUnchanged(t *taskmodel.Task, data jsonobj.Obj) error {
	if !data.Has("was") {
		return nil
	}
	was, ok := jsonobj.As[jsonobj.Obj](data["was"])
	if !ok {
		return refusal.Refuse(msgTaskWasNotObject)
	}
	for k, now := range map[string]string{"title": t.Title, "description": t.Description} {
		if !was.Has(k) || !data.Has(k) {
			continue
		}
		s, _ := jsonobj.As[string](was[k])
		s, now = fieldText(s), fieldText(now)
		if k == "title" {
			s, now = strings.ReplaceAll(s, "\n", ""), strings.ReplaceAll(now, "\n", "")
		}
		if s != now {
			if k == "title" {
				return refusal.RefuseAs(refusal.RefusedConflict, msgTaskTitleChangedWhileEditing)
			}
			return refusal.RefuseAs(refusal.RefusedConflict, msgTaskDescriptionChangedWhileEditing)
		}
	}
	return nil
}

// CommentUnchanged: TextUnchanged for an edit of the comment c to text, which
// says what it started from (was; nil: it doesn't, and is written). One that c
// says already is no conflict: the edit sent again, its answer lost.
func CommentUnchanged(c taskmodel.Comment, was *taskmodel.Comment, text string) error {
	if was == nil || fieldText(c.Text) == fieldText(was.Text) || fieldText(c.Text) == text {
		return nil
	}
	return refusal.RefuseAs(refusal.RefusedConflict, msgTaskCommentChangedWhileEditing)
}

// TaskComment: the index of a task's comment by id (its comments cleaned
// first). With was, a comment that had no id as it was read (written into
// the file by hand), and none with the id cid there: the one comment
// without an id that has was's time and text still, which gets cid; none or
// several are refused. Whose it is stays MayChangeComment's to ask.
func TaskComment(t *taskmodel.Task, cid string, was *taskmodel.Comment) (int, error) {
	hasID := func(c taskmodel.Comment) bool { return c.ID == cid }
	if was != nil && !slices.ContainsFunc(t.Comments, hasID) {
		t.Comments = slices.Clone(t.Comments) // refused, the task stays as read
		if err := giveCommentID(t.Comments, cid, *was); err != nil {
			return 0, err
		}
	}
	t.Comments = CleanCommentList(t.Comments)
	if i := slices.IndexFunc(t.Comments, hasID); i >= 0 {
		return i, nil
	}
	return 0, refusal.ErrNotFound
}

// giveCommentID gives the id cid to the one of cs without an id that has
// was's time and text (TaskComment).
func giveCommentID(cs []taskmodel.Comment, cid string, was taskmodel.Comment) error {
	if !SnapshotRefRE.MatchString(cid) {
		return refusal.ErrNotFound
	}
	at := -1
	for i, c := range cs {
		if c.ID != "" || c.At != was.At || c.Text != was.Text {
			continue
		}
		if at >= 0 {
			return refusal.RefuseAs(refusal.RefusedConflict, msgTaskCommentTwice)
		}
		at = i
	}
	if at < 0 {
		return refusal.RefuseAs(refusal.RefusedConflict, msgTaskCommentChanged)
	}
	cs[at].ID = cid
	return nil
}

// ErrNotYours: a task only its maker or its space's owners delete.
var ErrNotYours = refusal.RefuseAs(refusal.RefusedReadOnly, msgTaskDeleteNotYours)

// IDSet: ids as a set.
func IDSet(ids []string) map[string]bool {
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	return set
}

// SelectTasks: the tasks that pass keep.
func SelectTasks(tasks []*taskmodel.Task, keep func(*taskmodel.Task) bool) []*taskmodel.Task {
	var out []*taskmodel.Task
	for _, t := range tasks {
		if keep(t) {
			out = append(out, t)
		}
	}
	return out
}

// manualOrder: the manual order as a write places tasks in it. Each space
// has its own, of its open tasks (those of one owner, Task.Owner): active
// is every open task the write has, and a task is placed among the tasks
// of its own space alone. So a write writes the files of the spaces it
// moves tasks in and no other's, and no number of one space is worked out
// from, or tells anything of, the tasks of another.
type manualOrder struct{ active []*taskmodel.Task }

// ends: the lowest and highest place in owner's order, t's own aside;
// any: a task has one.
func (o manualOrder) ends(owner taskmodel.Owner, t *taskmodel.Task) (lo, hi float64, any bool) {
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
func PlaceTasks(active []*taskmodel.Task, moves []tasksyntax.TaskMove) {
	if len(moves) == 0 {
		return
	}
	o := manualOrder{active}
	named := ByRef(active)
	var spaces []taskmodel.Owner
	for _, m := range moves {
		if t := named(m.ID); t != nil {
			spaces = append(spaces, t.Owner)
		}
	}
	o.placeUnplaced(spaces)
	for _, m := range moves {
		if t := named(m.ID); t != nil {
			o.placeBetween(t, named(m.After), named(m.Before))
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
func (o manualOrder) placeUnplaced(spaces []taskmodel.Owner) {
	unplaced := map[taskmodel.Owner][]*taskmodel.Task{}
	var owners []taskmodel.Owner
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
		slices.SortStableFunc(tasks, func(a, b *taskmodel.Task) int { return strings.Compare(b.CreatedAt, a.CreatedAt) })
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
//
//zone:complex 17
func (o manualOrder) placeBetween(t, after, before *taskmodel.Task) {
	val := func(n *taskmodel.Task) (float64, bool) {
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
//
//zone:complex 24
func (o manualOrder) makeRoom(t *taskmodel.Task, lo float64) float64 {
	var ranked []*taskmodel.Task
	for _, x := range o.active {
		if x.SortOrder != nil && x != t && x.Owner == t.Owner {
			ranked = append(ranked, x)
		}
	}
	slices.SortStableFunc(ranked, func(a, b *taskmodel.Task) int { return cmp.Compare(*a.SortOrder, *b.SortOrder) })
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
// the order they had (tasksyntax.ByPlace), and no other owner's task of an
// id of theirs (RefText); active: every open task the write has, moved among them.
func PutOnTop(active, moved []*taskmodel.Task) {
	if len(moved) == 0 {
		return
	}
	moved = slices.Clone(moved)
	slices.SortStableFunc(moved, tasksyntax.ByPlace)
	ids := make([]string, len(moved))
	for i, t := range moved {
		ids[i] = RefText(t)
	}
	_ = MoveTo(active, ids, OrderPos{At: "top"}) // each of active: nothing to refuse
}

// LeftItsSpace: the closed task t, which a write took into another space,
// has no place in that space's order (the number it had was its old
// space's, which says nothing there): reopened, it goes on top there
// (PlaceReopened).
func LeftItsSpace(t *taskmodel.Task) { t.SortOrder = nil }

// PlaceReopened puts those of the tasks reopened (now among active) that
// have no place in the manual order on top of their space's (PutOnTop): a
// task closed when it went into another space (LeftItsSpace), or one of a
// file edited by hand.
func PlaceReopened(active, reopened []*taskmodel.Task) {
	var unplaced []*taskmodel.Task
	for _, t := range reopened {
		if t.SortOrder == nil {
			unplaced = append(unplaced, t)
		}
	}
	PutOnTop(active, unplaced)
}

// OrderPos: a position in the manual order that a write puts tasks at: At
// "top" or "bottom", or "after" or "before" the task Task (as a request names one: place.ParseTaskRef).
type OrderPos struct{ At, Task string }

// TaskChange: what one write of a task changes (package tasks' ChangeTask), in one commit.
type TaskChange struct {
	Data    jsonobj.Obj         // its fields and status, as the API takes them; none for a comment alone
	Comment *string             // a comment added with them; nil for none
	Suffix  commitwords.Subject // follows the commit message (the MCP tools' summary)
	Undos   Undos               // told what the write changed; nil: nobody asks
}

// Refs: the tasks ids, moved to pos, with the one pos names: those a write
// of the move is about.
func (pos OrderPos) Refs(ids []string) []taskmodel.TaskRef {
	refs := RefSet(ids)
	if pos.Task != "" {
		refs[place.ParseTaskRef(pos.Task)] = true
	}
	return slices.Collect(maps.Keys(refs))
}

// Field: pos as a write's position (PositionField).
func (pos OrderPos) Field() any {
	if pos.Task == "" {
		return pos.At
	}
	return map[string]string{pos.At: pos.Task}
}

// PositionField: a write's position in the manual order, data's
// "position": "top", "bottom", {"after": id} or {"before": id}; has is
// false without one.
func PositionField(data jsonobj.Obj) (pos OrderPos, has bool, err error) {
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
	o, ok := jsonobj.As[jsonobj.Obj](data["position"])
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
// active has its place (MoveTo places the unplaced first).
// A position between two tasks is between them in every view that shows
// both: their list's, All tasks, search_tasks'. My tasks' own order, the
// user's alone once they rank there (MineOrder), is another: as a move in a
// list's view does, this leaves it as it is. A task that is closed, or
// that the user doesn't see, is none of active: refused in the same words
// either way.
func movesTo(active []*taskmodel.Task, ids []string, pos OrderPos) ([]tasksyntax.TaskMove, error) {
	named := ByRef(active)
	moved := make([]*taskmodel.Task, len(ids))
	var spaces []taskmodel.Owner
	for i, id := range ids {
		t := named(id)
		if t == nil {
			return nil, refusal.Refuse(msgTaskPositionNotOpen)
		}
		if moved[i] = t; !slices.Contains(spaces, t.Owner) {
			spaces = append(spaces, t.Owner)
		}
	}
	if pos.Task != "" {
		switch by := named(pos.Task); {
		case by == nil:
			return nil, refusal.Refuse(msgTaskPositionTargetGone)
		case slices.Contains(moved, by):
			return nil, refusal.Refuse(MsgPositionItself)
		case len(spaces) > 1 || len(spaces) == 1 && spaces[0] != by.Owner:
			return nil, refusal.Refuse(msgTaskPositionOtherSpace)
		}
	}
	var moves []tasksyntax.TaskMove
	for _, space := range spaces {
		var in []*taskmodel.Task
		for _, t := range active {
			if t.Owner == space {
				in = append(in, t)
			}
		}
		these := SelectTasks(moved, func(t *taskmodel.Task) bool { return t.Owner == space })
		more, err := movesIn(in, these, pos)
		if err != nil {
			return nil, err
		}
		moves = append(moves, more...)
	}
	return moves, nil
}

// movesIn: movesTo's moves in one space, whose open tasks active are, those
// moved and pos's task among them, each named by RefText.
//
//zone:complex 17
func movesIn(active, moved []*taskmodel.Task, pos OrderPos) ([]tasksyntax.TaskMove, error) {
	// The ranked tasks that stay where they are, top first.
	var ranked []*taskmodel.Task
	for _, t := range active {
		if t.SortOrder != nil && !slices.Contains(moved, t) {
			ranked = append(ranked, t)
		}
	}
	slices.SortStableFunc(ranked, func(a, b *taskmodel.Task) int { return cmp.Compare(*a.SortOrder, *b.SortOrder) })
	var after, before string // the first task's neighbours
	switch pos.At {
	case "top":
		if len(ranked) > 0 {
			before = RefText(ranked[0])
		}
	case "bottom":
		if len(ranked) > 0 {
			after = RefText(ranked[len(ranked)-1])
		}
	case "after", "before":
		by := ByRef(active)(pos.Task)
		// Its neighbour on that side: the nearest task with another number
		// (there is no number between two of the same).
		i := slices.Index(ranked, by)
		if pos.At == "after" {
			after = RefText(by)
			for _, t := range ranked[i+1:] {
				if *t.SortOrder > *by.SortOrder {
					before = RefText(t)
					break
				}
			}
		} else {
			before = RefText(by)
			for j := i - 1; j >= 0; j-- {
				if *ranked[j].SortOrder < *by.SortOrder {
					after = RefText(ranked[j])
					break
				}
			}
		}
	default:
		return nil, refusal.Refuse(MsgPositionUnknown)
	}
	moves := make([]tasksyntax.TaskMove, 0, len(moved))
	for _, t := range moved {
		id := RefText(t)
		if !slices.ContainsFunc(moves, func(m tasksyntax.TaskMove) bool { return m.ID == id }) {
			moves = append(moves, tasksyntax.TaskMove{ID: id, After: after, Before: before})
			after = id
		}
	}
	return moves, nil
}

// MoveTo puts the tasks ids, in that order, at pos in the manual order of
// active (movesTo, PlaceTasks), or refuses with nothing changed.
func MoveTo(active []*taskmodel.Task, ids []string, pos OrderPos) error {
	named := ByRef(active)
	var spaces []taskmodel.Owner
	for _, id := range ids {
		if t := named(id); t != nil {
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

// TaskUndo: a task an undo puts back: as it was before the changes undone
// (to; nil: they made it, and it goes) and as they left it (left; nil:
// they deleted it, and it comes back), each with its owner, from the file
// it was in (taskfiles.Store.FileOwner).
type TaskUndo struct {
	ID       string
	To, Left *taskmodel.Task
}

// TagSettingsUndo: what an undo puts back in the registry of Owner: the
// texts that name tags the changes undone changed there (a tag's rename),
// each by its setting. Never the registry itself, which holds the lists'
// owners and places too, and what others changed since.
type TagSettingsUndo struct {
	Owner taskmodel.Owner
	Back  map[tasksyntax.TagSetting]tasksyntax.TagTextChange
}

// title: the task as an undo names it: its title in quotes, as the undo
// puts it back (as the changes left it, for one they made).
func (u *TaskUndo) Title() said.Said {
	t := u.To
	if t == nil {
		t = u.Left
	}
	return undoTitle(t)
}

// undoTitle: t's title in quotes, as an undo names it.
func undoTitle(t *taskmodel.Task) said.Said {
	if title := tasksyntax.ShortTitle(t); title != "" {
		return MsgQuoted.With(title)
	}
	return msgUndoTaskUntitled.With()
}

// SameTask: a and b are the same task, alike in their file and kept by
// the same owner; or both none.
func SameTask(a, b *taskmodel.Task) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Owner == b.Owner && a.Same(b)
}

// TaskUndoWrite: what an undo writes of the tasks (TaskUndoLocked): the
// open and closed tasks as they will be, and the titles of those put back
// as before, taken away (the changes made them) and brought back (the
// changes deleted them).
type TaskUndoWrite struct {
	Active, Closed       []*taskmodel.Task
	Back, Gone, Returned []string
}
