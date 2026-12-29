// Who a comment or a history entry is by, in what a client sends
// (docs/spec/users.md, Who made a change): a history comes back whole for an
// undo, a deleted comment for its own (takenBack), and both with an import,
// and a client could write any name into them. So an undo brings back only
// what Zonewiki itself has had: that comment, with that text, on that task;
// that entry of that task's history. An import names no one but its sender
// (importedBy).

package tasks

import (
	"slices"
	"strconv"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

const seenByMax = 20000

// quotedKey: parts as one key of seenBy, each quoted: a text may
// have any character, and none makes it pass for another part. The first says
// what is noted, the second is the task's id (forgetTasks).
func quotedKey(parts ...string) string {
	key := ""
	for _, p := range parts {
		key += strconv.Quote(p)
	}
	return key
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

// deletedKey: user took the comment c, whole and in its place, off the task t.
// It begins with deletedKeys.
func deletedKey(user access.Asker, t *access.Task, c tasklogic.DeletedComment) string {
	return deletedKeys(t.ID, t.Owner, c.ID) + quotedKey(user.Name, c.At, c.By, c.After, c.Text)
}

// deletedKeys: how the key of every delete of the comment cid of owner's task
// id begins (its first four parts); another owner's task of its id has its
// own.
func deletedKeys(id string, owner access.Owner, cid string) string {
	return quotedKey("d", id, cid, owner.String())
}

// keyBegins: the first n parts of key (quotedKey's), quoted as they are in
// it; "" where it has fewer.
func keyBegins(key string, n int) string {
	at := 0
	for range n {
		part, err := strconv.QuotedPrefix(key[at:])
		if err != nil {
			return ""
		}
		at += len(part)
	}
	return key[:at]
}

// rememberDeleted: user took the comment c off the task t, which they may put
// back (takenBack). After the write, which forgets the earlier deletes of it
// (forgetTakenOff).
func (tk *Tasks) rememberDeleted(user access.Asker, t *access.Task, c tasklogic.DeletedComment) {
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	tk.rememberLocked(deletedKey(user, t, c))
}

// forgetTakenOff: a write changed tasks, or took them out of an owner's files
// (taskfiles' Replaces: every write of Zonewiki's, a delete, an undo in
// Changes or a move to another space among them). Of each comment it took off
// one, alone or with its task, the deletes noted are forgotten: each was undone
// before, as the comment was there, and whoever made it doesn't bring back what
// another takes away since. The delete of one that wasn't there stays noted, as
// its undo is still to come. Where the write was refused, an undo done already
// is refused when sent again, nothing more.
func (tk *Tasks) forgetTakenOff(tasks []taskfiles.Replaced) {
	off := map[string]bool{} // deletedKeys
	for _, r := range tasks {
		stays := map[string]bool{}
		if r.Now != nil {
			for _, c := range tasklogic.NamedComments(r.Now.Comments) {
				stays[c.ID] = true
			}
		}
		for _, c := range tasklogic.NamedComments(r.Was.Comments) {
			if !stays[c.ID] {
				off[deletedKeys(r.Was.ID, r.Owner, c.ID)] = true
			}
		}
	}
	if len(off) == 0 {
		return
	}
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	tk.forgetLocked(func(key string) bool { return off[keyBegins(key, 4)] })
}

// forgetTasks: tasks came in under ids (an import's): all noted of the ones
// that had them before is forgotten, so no undo puts a comment deleted from
// those (takenBack) or an entry of their history (knownHistory) on these,
// under the name of one who never saw them.
func (tk *Tasks) forgetTasks(ids map[string]bool) {
	if len(ids) == 0 {
		return
	}
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	tk.forgetLocked(func(key string) bool {
		kind, _ := strconv.QuotedPrefix(key) // quotedKey's, as the next are
		quoted, _ := strconv.QuotedPrefix(key[len(kind):])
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
	known := tk.seenBy.set[deletedKey(user, t, *c)]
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
	return quotedKey("h", taskID, e.At, e.Event, e.From, e.To, e.By)
}

// rememberBy notes the tasks' history entries before a request replaces
// them.
func (tk *Tasks) rememberBy(tasks ...*access.Task) {
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	// Entries by no one too: an undo may send them back (knownHistory), and
	// nothing else may.
	var keys []string
	for _, t := range tasks {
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

// importedBy: the task t as user's import brings it in, which may be any task
// under any id: made by user, as a task they make (its maker is who deletes
// it for good, MayDeleteTask), and with no other name on it, neither on a
// comment or a history entry nor in whom an entry says it was given to (who
// had a task may be given it again: tasklogic.HadAssignee); nor in a series
// it says it is in (spawned_from), which would make a [[task:…]] of a closed
// task stand for it (ResolveTaskRefs).
func importedBy(user string, t *access.Task) {
	t.SpawnedFrom, t.CreatedBy = "", user
	own := func(name string) string {
		if name != user {
			return ""
		}
		return name
	}
	for i, c := range t.Comments {
		t.Comments[i].By = own(c.By)
	}
	for i, e := range t.History {
		t.History[i].By = own(e.By)
		if taskmodel.NamedEvents[e.Event] {
			t.History[i].From, t.History[i].To = own(e.From), own(e.To)
		}
	}
}
