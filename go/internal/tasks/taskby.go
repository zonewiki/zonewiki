// Who a comment or a history entry is by, in what a client sends
// (docs/spec/users.md, Who made a change): a history comes back whole for an
// undo, a deleted comment for its own (takenBack), and both with an import,
// and a client could write any name into them. So a name other than the
// sender's own stays only on what Zonewiki itself has seen under that name: that
// comment, with that text, on that task; that entry of that task's history;
// and on a task that comes back (imported) only when it comes back
// as Zonewiki had it (checkArrived), not as another task under its id.

package tasks

import (
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

const seenByMax = 20000

// commentKey: the comment c of the task id as Zonewiki had it: its id, who
// wrote it and its text, so neither moves to another task nor says another
// thing under that name.
func commentKey(id string, c Comment) string {
	return quotedKey("c", id, c.ID, c.By, c.Text)
}

// quotedKey: parts as one key of seenBy, each quoted: a text may
// have any character, and none makes it pass for another part.
func quotedKey(parts ...string) string {
	key := ""
	for _, p := range parts {
		key += strconv.Quote(p)
	}
	return key
}

// taskKey: the task t as Zonewiki had it, what it is to its readers (its id, title,
// description, when it was made and by whom, who has it, the occurrence
// before it): a snapshot of another task under its id (deleted, its id
// taken again), or of it given to another, said to be another's or put in
// another series, is not it (checkArrived).
func taskKey(t *access.Task) string {
	return quotedKey("k", t.ID, t.Title, t.Description, t.CreatedAt, t.CreatedBy, t.Assignee, t.SpawnedFrom)
}

// knownTask: t comes back from a snapshot as Zonewiki had it
// (taskKey): an import of it, deleted since.
func (tk *Tasks) knownTask(t *access.Task) bool {
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	return tk.seenBy.set[taskKey(t)]
}

// MayChangeComment: a comment on the task t is its author's:
// only they edit or delete it, and its space's owners delete any
// (OwnsTasksAt; an admin only as one of them). One by no one (from before
// users) is anyone's. Asked as a write is (UnderBoth).
func (tk *Tasks) MayChangeComment(user access.Asker, t *access.Task, c Comment, deleting bool) bool {
	return tk.UnderBoth(user, func(u access.Asker) bool {
		return c.By == "" || c.By == u.Name || deleting && tk.OwnsTasksAt(u, tk.OwnerPlace(t.Owner))
	})
}

// errNotYourComment: what a change to someone else's comment answers (403).
var errNotYourComment = refusal.RefuseAs(refusal.RefusedReadOnly, msgTaskCommentNotYours)

// deletedKey: user took the comment c, whole and in its place, off the task id.
// It begins with deletedKeys(id, c.ID).
func deletedKey(user access.Asker, id string, c tasklogic.DeletedComment) string {
	return deletedKeys(id, c.ID) + quotedKey(user.Name, c.At, c.By, c.After, c.Text)
}

// deletedKeys: how the key of every delete of the comment cid of the task id
// begins.
func deletedKeys(id, cid string) string { return quotedKey("d", id, cid) }

// rememberDeleted: user is about to take the comment c off the task id, which
// they may put back (takenBack). An earlier delete of it, undone since, is
// forgotten: whoever made that one doesn't bring back what user takes away.
func (tk *Tasks) rememberDeleted(user access.Asker, id string, c tasklogic.DeletedComment) {
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	begins := deletedKeys(id, c.ID)
	tk.forgetLocked(func(key string) bool { return strings.HasPrefix(key, begins) })
	tk.rememberLocked(deletedKey(user, id, c))
}

// forgetDeleted: other tasks than Zonewiki had come under the ids that
// are true (an import's): no comment deleted from the ones before is put back on them
// (takenBack), under its author's name on what they never saw.
func (tk *Tasks) forgetDeleted(ids map[string]bool) {
	if len(ids) == 0 {
		return
	}
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	tk.forgetLocked(func(key string) bool {
		rest, deleted := strings.CutPrefix(key, quotedKey("d"))
		if !deleted {
			return false
		}
		quoted, _ := strconv.QuotedPrefix(rest) // quotedKey's, as the next is
		id, _ := strconv.Unquote(quoted)
		return ids[id]
	})
}

// forgetLocked drops the keys that gone says (seenBy locked).
func (tk *Tasks) forgetLocked(gone func(key string) bool) {
	tk.seenBy.order = slices.DeleteFunc(tk.seenBy.order, func(key string) bool {
		if !gone(key) {
			return false
		}
		delete(tk.seenBy.set, key)
		return true
	})
}

// takenBack: tasklogic.TakenBack for a write of user's on the task t, and the
// undo of a comment's delete, which puts that one back on t and writes nothing
// else. The comment comes from the browser, so it is believed only as the one
// user took off this task, to the letter (rememberDeleted): nobody writes under
// another's name by it, nor brings back what someone else took away.
func (tk *Tasks) takenBack(user access.Asker, t *access.Task, data jsonobj.Obj) (write jsonobj.Obj, kept []string, err error) {
	c, err := tasklogic.CommentUndo(data)
	if err != nil {
		return nil, nil, err
	}
	if c == nil {
		return tasklogic.TakenBack(t, data)
	}
	tk.seenBy.Lock()
	known := tk.seenBy.set[deletedKey(user, t.ID, *c)]
	tk.seenBy.Unlock()
	if !known {
		return nil, nil, refusal.Refuse(msgTaskCommentNotBack)
	}
	if !c.PutBack(t) {
		kept = []string{"comment"}
	}
	return jsonobj.Obj{}, kept, nil
}

func historyKey(taskID string, e HistoryEntry) string {
	return "h\x00" + taskID + "\x00" + e.At + "\x00" + e.Event + "\x00" + e.From + "\x00" + e.To + "\x00" + e.By
}

// rememberBy notes who t's comments and history entries are by, before
// they leave the file (a delete) or a request replaces them.
func (tk *Tasks) rememberBy(tasks ...*access.Task) {
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	// Entries by no one too: an undo may send them back (knownHistory), and
	// nothing else may.
	var keys []string
	for _, t := range tasks {
		keys = append(keys, taskKey(t))
		for _, c := range t.Comments {
			keys = append(keys, commentKey(t.ID, c))
		}
		for _, e := range t.History {
			keys = append(keys, historyKey(t.ID, e))
		}
	}
	tk.rememberLocked(keys...)
}

// rememberLocked notes keys (seenBy locked), and forgets the oldest past
// seenByMax.
func (tk *Tasks) rememberLocked(keys ...string) {
	if tk.seenBy.set == nil {
		tk.seenBy.set = map[string]bool{}
	}
	for _, key := range keys {
		if !tk.seenBy.set[key] {
			tk.seenBy.set[key] = true
			tk.seenBy.order = append(tk.seenBy.order, key)
		}
	}
	if over := len(tk.seenBy.order) - seenByMax; over > 0 {
		for _, key := range tk.seenBy.order[:over] {
			delete(tk.seenBy.set, key)
		}
		tk.seenBy.order = append([]string(nil), tk.seenBy.order[over:]...)
	}
}

// knownHistory: the history a client sent for the task id (an
// undo sends an older one back whole) as it may replace had, the one its
// file has: only entries Zonewiki has had for the task (in had, or replaced
// before: rememberBy), so nobody writes an event that wasn't, such as a
// "created" in their own name (who made a task may delete it, created_by) or an
// "assigned" that hands it to whom the history says had it (tasklogic.HadAssignee);
// and its "created" entry stays, so nobody makes a task no one's by
// dropping it. What others than user did stays too, as an undo takes back
// only what its user did, and so does the closing of a task closed still.
func (tk *Tasks) knownHistory(user string, t *access.Task, sent []HistoryEntry) []HistoryEntry {
	id, had, closing := t.ID, t.History, HistoryEntry{}
	if !t.IsOpen() {
		closing = tasklogic.LastClosing(t)
	}
	has := map[string]bool{}
	for _, e := range had {
		has[historyKey(id, e)] = true
	}
	tk.seenBy.Lock()
	out := slices.DeleteFunc(sent, func(e HistoryEntry) bool {
		k := historyKey(id, e)
		return !has[k] && !tk.seenBy.set[k]
	})
	tk.seenBy.Unlock()
	rest := slices.Clone(out) // of two alike in one minute each counts
	for _, e := range had {
		if i := slices.Index(rest, e); i >= 0 {
			rest = slices.Delete(rest, i, i+1)
		} else if e.Event == "created" || e.By != user || e == closing {
			out = tasklogic.InsertByTime(out, e)
		}
	}
	return tasklogic.CapHistory(out)
}

// checkBy: the names in a task's comments and history as
// user's request sent them. Their own name stays, and another's on a
// comment (of this task, with this text) or a history entry (of this task,
// at that time) Zonewiki has seen as theirs; any other name is dropped: by no
// one.
func (tk *Tasks) checkBy(user string, t *access.Task) {
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	tk.checkByLocked(user, t, true)
}

// checkArrived: checkBy for a task that comes back from a snapshot (an
// import's), which may be any task under any id: names
// other than user's stay only when it comes back as Zonewiki had it (taskKey),
// so a task deleted for good lends its id to no other task that would carry
// its people's names; nor does it keep a series it says it is in
// (spawned_from), which would make a [[task:…]] of a closed task stand for
// it (ResolveTaskRefs). Any other is made by user, as a task they make:
// its maker is who deletes it for good (mayDeleteTask).
func (tk *Tasks) checkArrived(user string, t *access.Task) {
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	known := tk.seenBy.set[taskKey(t)]
	tk.checkByLocked(user, t, known)
	if !known {
		t.SpawnedFrom, t.CreatedBy = "", user
	}
}

// checkByLocked: checkBy (seenBy locked); known false: Zonewiki believes no
// other name on t.
func (tk *Tasks) checkByLocked(user string, t *access.Task, known bool) {
	for i, c := range t.Comments {
		if c.By != "" && c.By != user && (!known || !tk.seenBy.set[commentKey(t.ID, c)]) {
			t.Comments[i].By = ""
		}
	}
	// An entry Zonewiki hasn't had keeps no one else in it: not who did it, nor
	// whom it was given to (an "assigned" to bob says he had it, and who had
	// a task may be given it again: tasklogic.HadAssignee).
	for i, e := range t.History {
		if known && tk.seenBy.set[historyKey(t.ID, e)] {
			continue
		}
		if e.By != user {
			t.History[i].By = ""
		}
		if taskmodel.NamedEvents[e.Event] {
			if e.From != user {
				t.History[i].From = ""
			}
			if e.To != user {
				t.History[i].To = ""
			}
		}
	}
}
