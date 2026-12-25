// Who a comment or a history entry is by, in what a client sends
// (docs/spec/users.md, Who made a change): the lists come back whole for an
// undo (a comment's delete undone) or an import, and a client could write
// any name into them. So a name other than the
// sender's own stays only on what Zonewiki itself has seen under that name: that
// comment, with that text, on that task; that entry of that task's history;
// and on a task that comes back (imported) only when it comes back
// as Zonewiki had it (checkArrived), not as another task under its id.

package tasks

import (
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/refusal"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

const seenByMax = 20000

// commentKey: the comment c of the task id as Zonewiki had it: its id, who
// wrote it and its text, so neither moves to another task nor says another
// thing under that name.
func commentKey(id string, c Comment) string {
	return "c\x00" + id + "\x00" + c.ID + "\x00" + c.By + "\x00" + c.Text
}

// taskKey: the task t as Zonewiki had it, what it is to its readers (its id, title,
// description, when it was made and by whom, who has it, the occurrence
// before it): a snapshot of another task under its id (deleted, its id
// taken again), or of it given to another, said to be another's or put in
// another series, is not it (checkArrived).
func taskKey(t *access.Task) string {
	return "k\x00" + t.ID + "\x00" + t.Title + "\x00" + t.Description + "\x00" + t.CreatedAt + "\x00" + t.CreatedBy + "\x00" +
		t.Assignee + "\x00" + t.SpawnedFrom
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

// othersCommentsKept: a write that sends the comments of the task t
// whole (the undo of a comment's delete or edit) changes only the sender's
// own: every comment of someone else's was there with that text (in old, and
// at that time, or taken out of that task before: rememberBy), and none of theirs is
// dropped, but by its space's owners (MayChangeComment).
func (tk *Tasks) othersCommentsKept(user access.Asker, t *access.Task, old, now []Comment) error {
	id := t.ID
	was := map[string]Comment{}
	for _, c := range old {
		was[c.ID] = c
	}
	sent := map[string]Comment{}
	for _, c := range now {
		sent[c.ID] = c
		if _, there := was[c.ID]; there || c.By == "" || c.By == user.Name {
			continue
		}
		tk.seenBy.Lock()
		known := tk.seenBy.set[commentKey(id, c)]
		tk.seenBy.Unlock()
		if !known {
			return errNotYourComment
		}
	}
	for _, c := range old {
		if c.By == "" || c.By == user.Name {
			continue
		}
		if n, there := sent[c.ID]; !there && !tk.MayChangeComment(user, t, c, true) || there && !sentAsItWas(n, c) {
			return errNotYourComment
		}
	}
	return nil
}

// sentAsItWas: n, a comment of a list sent whole, is c, the file's: by the
// same, with the same text and time (to the minute, as a write keeps it).
func sentAsItWas(n, c Comment) bool {
	return n.By == c.By && n.Text == c.Text && n.At == mdtext.RunePrefix(c.At, 16)
}

func historyKey(taskID string, e HistoryEntry) string {
	return "h\x00" + taskID + "\x00" + e.At + "\x00" + e.Event + "\x00" + e.From + "\x00" + e.To + "\x00" + e.By
}

// rememberBy notes who t's comments and history entries are by, before
// they leave the file (a delete) or a request replaces them.
func (tk *Tasks) rememberBy(tasks ...*access.Task) {
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	if tk.seenBy.set == nil {
		tk.seenBy.set = map[string]bool{}
	}
	add := func(key string) {
		if !tk.seenBy.set[key] {
			tk.seenBy.set[key] = true
			tk.seenBy.order = append(tk.seenBy.order, key)
		}
	}
	// Those by no one too: an undo may send them back (knownHistory,
	// ownNewComments), and nothing else may.
	for _, t := range tasks {
		add(taskKey(t))
		for _, c := range t.Comments {
			add(commentKey(t.ID, c))
		}
		for _, e := range t.History {
			add(historyKey(t.ID, e))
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

// ownNewComments: a comment a whole-list write brings that the
// task didn't have (by its id: old) and Zonewiki never had by no one, but
// with no name (sent so, or a name checkBy dropped), is the sender's: by
// no one it would be everyone's to change (MayChangeComment).
func (tk *Tasks) ownNewComments(user string, old []Comment, t *access.Task) {
	had := map[string]bool{}
	for _, c := range old {
		had[c.ID] = true
	}
	tk.seenBy.Lock()
	defer tk.seenBy.Unlock()
	for i, c := range t.Comments {
		if c.By == "" && !had[c.ID] && !tk.seenBy.set[commentKey(t.ID, c)] {
			t.Comments[i].By = user
		}
	}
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
