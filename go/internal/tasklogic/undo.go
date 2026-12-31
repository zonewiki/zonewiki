// What a write changed of a task, as its answer says it (undo), and the undo
// that sends it back: only what still stands as the write left it.

package tasklogic

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// Undo: what one write changed of a task. The API's answer to the write has
// it (undo), and its undo sends it back as it came (a write's undo: TakenBack).
type Undo struct {
	// Fields: by its key in the API, what each changed field was and what the
	// write left.
	Fields map[string]UndoField `json:"fields,omitempty"`
	// AddTags, RemoveTags: the tags the write took off, and those it put on
	// (one spelled anew is in both, as Retag takes it).
	AddTags    []string `json:"add_tags,omitempty"`
	RemoveTags []string `json:"remove_tags,omitempty"`
	// Gone, Back: the entries of the history the write added, and those it
	// replaced.
	Gone json.RawMessage `json:"gone,omitempty"`
	Back json.RawMessage `json:"back,omitempty"`
	// Comment: the one a delete took off, alone in its undo (CommentUndo).
	Comment *DeletedComment `json:"comment,omitempty"`
}

// DeletedComment: a comment a delete took off its task, and the id of the one
// before it there ("" for the first).
type DeletedComment struct {
	ID    string `json:"id"`
	At    string `json:"at"`
	By    string `json:"by,omitempty"`
	Text  string `json:"text"`
	After string `json:"after"`
}

// UndoField: a field's value before a write (Back) and after it (Left).
type UndoField struct {
	Back json.RawMessage `json:"back"`
	Left json.RawMessage `json:"left"`
}

// Undos: by a task (undoneRef), what a write changed of it, for the answer; nil where
// nobody asks (an assistant's write).
type Undos map[taskmodel.TaskRef]Undone

// Undone: what a write changed of a task (Undo; nil: nothing), and, where the
// write was itself an undo, the fields it left (Kept).
type Undone struct {
	Undo *Undo
	Kept []string
}

// Note: the task was before the write of data, and is as written now; kept:
// TakenBack's.
func (u Undos) Note(before, now *taskmodel.Task, data jsonobj.Obj, kept []string) {
	if u != nil {
		u[undoneRef(now)] = Undone{undoOf(before, now, data), kept}
	}
}

// undoneRef: t as Undos has it, apart from another owner's task of its id.
func undoneRef(t *taskmodel.Task) taskmodel.TaskRef {
	return taskmodel.TaskRef{ID: t.ID, Owner: t.Owner, Copy: true}
}

// Of: what the write changed of t.
func (u Undos) Of(t *taskmodel.Task) Undone { return u[undoneRef(t)] }

// NoteDeleted: a delete took c off the task t.
func (u Undos) NoteDeleted(t *taskmodel.Task, c DeletedComment) {
	if u != nil {
		u[undoneRef(t)] = Undone{Undo: &Undo{Comment: &c}}
	}
}

// TakeOff takes the comment i of cs off: those left, and it as its undo has it.
func TakeOff(cs []taskmodel.Comment, i int) ([]taskmodel.Comment, DeletedComment) {
	c := cs[i]
	off := DeletedComment{ID: c.ID, At: c.At, By: c.By, Text: c.Text}
	if i > 0 {
		off.After = cs[i-1].ID
	}
	return slices.Delete(cs, i, i+1), off
}

// CommentUndo: the comment the write data puts back, nil where it is no undo
// of a comment's delete. That is a write of its own: with anything beside it
// (a move to another space) it is refused. Whether a delete took the comment
// off is the caller's to ask.
func CommentUndo(data jsonobj.Obj) (*DeletedComment, error) {
	u, ok := jsonobj.As[Undo](data["undo"])
	if !ok || u.Comment == nil {
		return nil, nil // none, or TakenBack's to refuse
	}
	c := u.Comment
	u.Comment = nil
	for k := range data {
		if k != "undo" && k != "id" { // id: a batch's
			return nil, refusal.Refuse(msgTaskUndoNotObject)
		}
	}
	if !reflect.DeepEqual(u, Undo{}) {
		return nil, refusal.Refuse(msgTaskUndoNotObject)
	}
	return c, nil
}

// PutBack puts c back among t's comments, which else stay as they are: after
// the one it followed, or by its time where that is gone. False where another
// comment has its id by now; there already as it was, it stays as it is.
func (c DeletedComment) PutBack(t *taskmodel.Task) bool {
	cs := CleanCommentList(t.Comments)
	index := func(id string) int { return slices.IndexFunc(cs, func(o taskmodel.Comment) bool { return o.ID == id }) }
	back := taskmodel.Comment{ID: c.ID, At: c.At, By: c.By, Text: c.Text}
	if i := index(c.ID); i >= 0 {
		return cs[i] == back
	}
	at := 0
	if c.After != "" {
		if at = index(c.After) + 1; at == 0 {
			for at = len(cs); at > 0 && cs[at-1].At > c.At; {
				at--
			}
		}
	}
	t.Comments = slices.Insert(cs, at, back)
	return true
}

// undoKeys: the fields an undo puts back, but the tags, by their keys in the
// API; recurrence after the dates it goes with (undoRecurrence).
var undoKeys = []string{"title", "description", "list", "assignee", "due_date", "start_date", "keep", "importance", "last_done", "recurrence"}

// eventField: the field whose change logs the event: an entry stays in the
// history while its field isn't put back. Any other event (done) is none's.
var eventField = map[string]string{"due": "due_date", "start": "start_date", "assigned": "assignee",
	"moved": "list", "shared": "list", "listed": "list", "described": "description", "mentioned": "description"}

// asTold: t's fields as the API has them, its list by its address.
func asTold(t *taskmodel.Task) jsonobj.Obj {
	told := *t
	told.Extra = nil // a key kept from a file is no field
	if t.List != "" {
		told.List = tasksyntax.ListRef(t.Owner, t.List)
	}
	b, _ := told.JSON(false) // strings, numbers and lists of them: always JSON
	o, _ := jsonobj.Parse(b)
	return o
}

// sameValue: the two say the same, however they are written; one left out is
// null.
func sameValue(a, b json.RawMessage) bool {
	if jsonobj.IsNull(a) || jsonobj.IsNull(b) {
		return jsonobj.IsNull(a) && jsonobj.IsNull(b)
	}
	x, okX := jsonobj.As[any](a)
	y, okY := jsonobj.As[any](b)
	return okX && okY && reflect.DeepEqual(x, y)
}

// undoOf: what a write of data that made before into after changed of it, nil
// for nothing. Not what sharing a private task did, nor that its history says
// so, as a shared task stays shared: its list, its way into it, and who the sharing gave it to
// where data names nobody (sharedBy in internal/tasks).
func undoOf(before, after *taskmodel.Task, data jsonobj.Obj) *Undo {
	was, is := asTold(before), asTold(after)
	u := &Undo{Fields: map[string]UndoField{}}
	note := func(keys ...string) {
		for _, k := range keys {
			u.Fields[k] = UndoField{was[k], is[k]}
		}
	}
	for _, k := range undoKeys {
		if !sameValue(was[k], is[k]) {
			note(k)
		}
	}
	gone := lacking(after.History, before.History)
	if before.Owner.Personal() && !after.Owner.Personal() {
		stays := []string{"shared", "listed"}
		delete(u.Fields, "list")
		if !data.Has("assignee") {
			stays = append(stays, "assigned")
			delete(u.Fields, "assignee")
		}
		gone = slices.DeleteFunc(gone, func(e taskmodel.HistoryEntry) bool { return slices.Contains(stays, e.Event) })
	}
	// A recurrence's day and lead are its dates': the three go together.
	dated := slices.ContainsFunc([]string{"due_date", "start_date", "recurrence"}, func(k string) bool { _, ok := u.Fields[k]; return ok })
	if dated && (before.Recurrence != nil || after.Recurrence != nil) {
		note("due_date", "start_date", "recurrence")
	}
	u.AddTags, u.RemoveTags = lacking(before.Tags, after.Tags), lacking(after.Tags, before.Tags)
	u.Gone = historyJSON(gone)
	u.Back = historyJSON(lacking(before.History, after.History))
	if len(u.Fields)+len(u.AddTags)+len(u.RemoveTags)+len(u.Gone)+len(u.Back) == 0 {
		return nil
	}
	return u
}

// lacking: those of all that there hasn't; of several alike each counts.
func lacking[T comparable](all, there []T) []T {
	rest := slices.Clone(there)
	var out []T
	for _, x := range all {
		if i := slices.Index(rest, x); i >= 0 {
			rest = slices.Delete(rest, i, i+1)
		} else {
			out = append(out, x)
		}
	}
	return out
}

// historyJSON: entries as the API has them, nil for none.
func historyJSON(entries []taskmodel.HistoryEntry) json.RawMessage {
	if len(entries) == 0 {
		return nil
	}
	return asTold(&taskmodel.Task{History: entries})["history"]
}

// answered: u is as a write's answer has it (undoOf): something changed, each
// field one Undo knows with both its values, the history's entries lists. A
// value left out is not one that was none: that is null. A comment is not
// this write's to put back (CommentUndo).
func (u Undo) answered() bool {
	if u.Comment != nil {
		return false
	}
	for k, f := range u.Fields {
		if !slices.Contains(undoKeys, k) || f.Back == nil || f.Left == nil {
			return false
		}
	}
	for _, entries := range []json.RawMessage{u.Gone, u.Back} {
		if _, list := jsonobj.As[[]json.RawMessage](entries); entries != nil && !list {
			return false
		}
	}
	return len(u.Fields)+len(u.AddTags)+len(u.RemoveTags)+len(u.Gone)+len(u.Back) > 0
}

// TakenBack: the write data of the task t, where it is an undo (undo: what
// another write's answer said it changed), as the plain write that puts back
// each field that still is as that write left it; so what a write asks and
// refuses holds for it too. A field changed since stays, and is named in kept;
// one that is as it was before already is neither. The history loses the
// entries of what is put back (as far as knownHistory lets it).
func TakenBack(t *taskmodel.Task, data jsonobj.Obj) (write jsonobj.Obj, kept []string, err error) {
	if data.Null("undo") {
		return data, nil, nil
	}
	u, ok := jsonobj.As[Undo](data["undo"])
	if !ok || !u.answered() {
		return nil, nil, refusal.Refuse(msgTaskUndoNotObject)
	}
	write = maps.Clone(data)
	delete(write, "undo")
	now := asTold(t)
	for _, k := range undoKeys {
		f, changed := u.Fields[k]
		switch {
		case !changed || k == "recurrence" || sameValue(f.Back, f.Left) || sameValue(now[k], f.Back):
		case sameValue(now[k], f.Left):
			write[k] = f.Back
		default:
			kept = append(kept, k)
		}
	}
	if !undoRecurrence(write, now, u.Fields) {
		kept = append(kept, "recurrence")
	}
	if !undoTags(write, t.Tags, u) {
		kept = append(kept, "tags")
	}
	// A second description in a row is no new entry (logDescribed), so none may
	// be gone or back; its undo is none either.
	if u.Gone != nil || u.Back != nil || write.Has("description") {
		write.Set("history", json.RawMessage(undoHistory(t.History, u, kept)))
	}
	return write, kept, nil
}

// undoRecurrence puts the recurrence of an undo's fields into write: whole
// where it and both dates stand (now: the task's fields), as its day and lead
// belong to them; else how it repeats alone, if the undone write changed that.
// False where it was changed since, and stays, or its day can't come back.
func undoRecurrence(write, now jsonobj.Obj, fields map[string]UndoField) bool {
	f, changed := fields["recurrence"]
	if !changed {
		return true
	}
	stands := func(k string) bool { return sameValue(now[k], fields[k].Left) }
	repeats := func(raw json.RawMessage) (r taskmodel.Recurrence) {
		if rec := taskmodel.CleanRecurrence(raw); rec != nil {
			r = taskmodel.Recurrence{Type: rec.Type, Interval: rec.Interval, From: rec.From}
		}
		return r
	}
	back, is := repeats(f.Back), repeats(now["recurrence"])
	switch {
	case back.Type != "" && jsonobj.True(now["keep"]) && !write.Has("keep"):
		return false // a keep task by now: it never repeats
	case stands("recurrence") && stands("due_date") && stands("start_date"):
		write["recurrence"] = f.Back
		return true
	case back == repeats(f.Left) || back == is:
	case is != repeats(f.Left):
		return false
	default:
		write.Set("rec_type", back.Type)
		write.Set("rec_interval", max(1, back.Interval))
		write.Set("rec_from", back.From)
	}
	return back != is || !write.Has("due_date") || saysDay(write["due_date"], f.Back)
}

// saysDay: the due date alone gives the series rec its day back: it is on it
// (not a 28th for the 31st), or rec has none.
func saysDay(due, rec json.RawMessage) bool {
	r := taskmodel.CleanRecurrence(rec)
	return r == nil || r.Day == 0 || strings.HasSuffix(string(due), fmt.Sprintf(`-%02d"`, r.Day))
}

// undoTags puts the tags of the undo u into write, as add_tags and
// remove_tags: a tag the undone write put on goes, one it took off comes
// back, one it spelled anew is spelled as before. False where one of them was
// spelled another way since, or one spelled anew taken off: that one stays so.
func undoTags(write jsonobj.Obj, tags []string, u Undo) bool {
	index := func(in []string, tag string) int {
		return slices.IndexFunc(in, func(t string) bool { return strings.ToLower(t) == strings.ToLower(tag) })
	}
	all, add := true, slices.Clone(u.AddTags)
	var remove []string
	for _, tag := range u.RemoveTags {
		at, spelled := index(tags, tag), index(add, tag)
		switch {
		case at >= 0 && tags[at] == tag:
			remove = append(remove, tag)
		case at >= 0 && spelled >= 0 && tags[at] == add[spelled]: // as before already
		case at >= 0 || spelled >= 0:
			all = false
			if spelled >= 0 {
				add = slices.Delete(add, spelled, spelled+1)
			}
		}
	}
	if len(add) > 0 {
		write.Set("add_tags", add)
	}
	if len(remove) > 0 {
		write.Set("remove_tags", remove)
	}
	return all
}

// undoHistory: the history had without the entries the undone write added,
// with those it replaced, but for the entries of the fields kept. One it
// replaced may be like another that stayed: where the entries it added are
// all gone, the undo was sent before, and one that is there is that one.
func undoHistory(had []taskmodel.HistoryEntry, u Undo, kept []string) json.RawMessage {
	stays := func(e taskmodel.HistoryEntry) bool { return slices.Contains(kept, eventField[e.Event]) }
	out := lacking(had, slices.DeleteFunc(CleanHistory(u.Gone), stays))
	back := slices.DeleteFunc(CleanHistory(u.Back), stays)
	if len(out) == len(had) {
		back = lacking(back, out)
	}
	for _, e := range back {
		out = InsertByTime(out, e)
	}
	if len(out) == 0 {
		return json.RawMessage("[]")
	}
	return historyJSON(out)
}

// InsertByTime puts e into the history h (oldest first) after the last
// entry that is not later than it: within one minute a look counts as the
// later one.
func InsertByTime(h []taskmodel.HistoryEntry, e taskmodel.HistoryEntry) []taskmodel.HistoryEntry {
	i := len(h)
	for i > 0 && h[i-1].At > e.At {
		i--
	}
	return slices.Insert(h, i, e)
}
