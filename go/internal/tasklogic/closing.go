// What closed a task last, and whether an undo still finds the closing it
// takes back.

package tasklogic

import (
	"encoding/json"
	"maps"
	"slices"

	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
)

func isClosing(e taskmodel.HistoryEntry) bool {
	return e.Event == "done" || e.Event == "wontdo" || e.Event == "skipped"
}

// LastClosing: the entry of t's history that closed it last (done, wontdo,
// skipped), the empty one where it says none: what stands before its "repeat"
// closed the occurrences before it.
func LastClosing(t *taskmodel.Task) taskmodel.HistoryEntry {
	for _, e := range slices.Backward(t.History) {
		if e.Event == "repeat" {
			break
		}
		if isClosing(e) {
			return e
		}
	}
	return taskmodel.HistoryEntry{}
}

// takenBack: a closing as an undo names it (takes_back; closingOf in
// public/js/util.js makes it of the task the closing answered): the time the
// task has (none for a keep task done), its history's entry, and how many
// like that one there were, as the entry has the minute only.
type takenBack struct {
	ClosedAt string `json:"closed_at"`
	At       string `json:"at"`
	Event    string `json:"event"`
	By       string `json:"by"`
	Times    int    `json:"times"`
}

// closedAnew: the closing t has isn't the one user's undo takes back, but
// one made since, or another's that their own click only found there. What
// can't be read as a closing (null too) is none, so any t has is another.
// An open task has none to lose; a keep task, open when done, has the last
// of its history. Where that has lost the undo's own (it was taken back
// already, by an undo whose answer was lost), only a later one is another.
func closedAnew(t *taskmodel.Task, takesBack json.RawMessage, user string) bool {
	if t.IsOpen() && !t.Keep {
		return false
	}
	sent, ok := jsonobj.As[takenBack](takesBack)
	if !ok {
		sent = takenBack{}
	}
	last := LastClosing(t)
	if t.ClosedAt != "" && (t.ClosedAt != sent.ClosedAt || sent.By != user) {
		return true
	}
	if last.Event == "" {
		return false
	}
	own := taskmodel.HistoryEntry{At: sent.At, Event: sent.Event, By: sent.By}
	times := 0
	for _, e := range t.History {
		if e == own {
			times++
		}
	}
	if times == 0 {
		return last.At >= sent.At
	}
	return last != own || times > sent.Times
}

// UndoneClosing: refused (409) where data is an undo that takes back a
// closing (takes_back) and t was closed anew since (closedAnew): nothing
// of it is undone. A write that names none is no such undo.
func UndoneClosing(t *taskmodel.Task, data jsonobj.Obj, user string) error {
	if data.Has("takes_back") && closedAnew(t, data["takes_back"], user) {
		return refusal.RefuseAs(refusal.RefusedConflict, msgTaskClosedAnew, undoTitle(t))
	}
	return nil
}

// ToReopen: of the closed tasks those of refs a batch reopens (one of each:
// FirstOfIDs), and those it leaves closed: where data is the undo of a
// closing of several (takes_back: each one's, by the name the batch has for it), the ones closed
// anew since, one it names no closing of among them (closedAnew).
func ToReopen(closed []*taskmodel.Task, refs taskmodel.TaskRefs, data jsonobj.Obj, user string, may func(*taskmodel.Task) bool) (moving, left []*taskmodel.Task) {
	of, _ := jsonobj.As[jsonobj.Obj](data["takes_back"])
	anew := func(t *taskmodel.Task) bool {
		closing, named := of[RefText(t)]
		if !named {
			closing = of[t.ID]
		}
		return data.Has("takes_back") && closedAnew(t, closing, user)
	}
	closed = SelectTasks(closed, func(t *taskmodel.Task) bool { return !t.IsOpen() })
	moving = FirstOfIDs(SelectTasks(closed, func(t *taskmodel.Task) bool { return !anew(t) }), refs, may)
	rest := maps.Clone(refs)
	for _, t := range moving {
		rest.Drop(t.ID, t.Owner)
	}
	return moving, SelectTasks(FirstOfIDs(SelectTasks(closed, anew), rest, may), may)
}
