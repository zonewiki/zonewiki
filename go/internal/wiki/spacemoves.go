// A task or a list that moves to another space (docs/spec/tasks.md, A
// task or list in another space): asked first, as a page's move is
// (moveQuestion in pages.go), in the page question's words and with the
// same yes (ConfirmValue): who will see it, who no longer will, or that
// the same people see it there. Who may move it is asked by the doors'
// own checks before (CanWriteList, CanManageList, MayPutAt): this file
// says only whether a move crosses spaces, what it asks and whether a yes
// is to that question.

package wiki

import (
	"slices"
	"strings"
)

// spaceMoveQuestion: what moving what (a task by its title, a list by its
// name, a list's tasks) out of the place of from into the place of to
// asks first: nil where both are one place, and so without users, where
// there is one. subject: what moves, beyond its words (a task's id, a
// list's address, the ids of the tasks it takes along, where they go),
// which the yes is to as well, so a yes to one move is none to another;
// the facts add who loses and who gains it, by name, and both member
// lists with their roles, as a page's move's do (moveFacts). name: the
// list's address it goes to, which its yes names (AskError.Yes).
func (wk *Wiki) spaceMoveQuestion(what said, subject, name string, from, to Owner) *AskError {
	if wk.Settings().Users == nil {
		return nil
	}
	f, t := wk.OwnerPlace(from), wk.OwnerPlace(to)
	if f == t {
		return nil
	}
	return &AskError{
		said:  wk.crossingSaid(f, t, what, false),
		facts: subject + "\n" + wk.crossingFacts(f, t) + wk.memberFacts(f, t),
		name:  name,
	}
}

// confirmedMove: nil where the move asks nothing (ask nil) or confirm is
// the yes to its question of a move to the name to (ConfirmValue: the
// name, # and the digest of the question and its facts); else the
// question, asked (again). A yes to another name, or to a question that
// changed since (a member list, a role, the tasks a list takes along), is
// none.
func confirmedMove(ask *AskError, confirm, to string) error {
	if ask == nil {
		return nil
	}
	if name, digest := SplitConfirm(confirm); CleanList(name) == to && digest == ask.Digest() {
		return nil
	}
	return ask
}

// taskMoveAsked: the task t going to the list to (of its write data), as
// far as that takes it to another space: nil within one; else refused
// where the same write changes its comments (a move is a write of its
// own, so what the space it leaves keeps of the task is never changed by
// the write that takes it out), and asked first (AskError) until data's
// confirm is the yes to the question of that move (confirmedMove, to the
// list's address).
func (wk *Wiki) taskMoveAsked(t *Task, data JSONObj, to ListInfo) error {
	ask := wk.spaceMoveQuestion(msgQuoted.With(t.Title), "task "+t.ID+" "+ListRef(t.Owner, t.List)+" "+to.Ref, to.Ref, t.Owner, to.Owner)
	if ask == nil {
		return nil
	}
	if err := wk.mayKeepMovedOut(t.Owner); err != nil {
		return err
	}
	if data.Has("comments") {
		return Refuse(msgTaskMoveAlone)
	}
	confirm := ""
	if data.Has("confirm") && !data.Null("confirm") {
		s, err := AsStr(data["confirm"], "confirm")
		if err != nil {
			return err
		}
		confirm = s
	}
	return confirmedMove(ask, confirm, to.Ref)
}

// leavesAsked: a move out of the space from that asks ask first (nil:
// none, within one space), refused where that space can't keep what
// leaves it (mayKeepMovedOut), before the question; else ask until yes is
// its digest. nil: the move may go on.
func (wk *Wiki) leavesAsked(ask *AskError, from Owner, yes string) error {
	if ask == nil {
		return nil
	}
	if err := wk.mayKeepMovedOut(from); err != nil {
		return err
	}
	if yes != ask.Digest() {
		return ask
	}
	return nil
}

// listMoveQuestion: what moving the list l (of those tasks, its own) to the
// place of to asks first (spaceMoveQuestion; nil within one place): of the
// list by its name, its yes to the list, its address there and the tasks
// it takes along.
func (wk *Wiki) listMoveQuestion(l ListInfo, tasks []*Task, to Owner) *AskError {
	return wk.spaceMoveQuestion(msgListQuoted.With(l.Name), "list "+l.Ref+" "+ListRef(to, l.Name)+" "+taskIDsOf(tasks, l), ListRef(to, l.Name), l.Owner, to)
}

// listTasksQuestion: what moving the tasks of the list l (of those tasks)
// into the list target of another place asks first, as Delete… moves
// them (spaceMoveQuestion; nil within one place).
func (wk *Wiki) listTasksQuestion(l, target ListInfo, tasks []*Task) *AskError {
	return wk.spaceMoveQuestion(msgListTasksQuoted.With(l.Name), "tasks of "+l.Ref+" to "+target.Ref+" "+taskIDsOf(tasks, l), target.Ref, l.Owner, target.Owner)
}

// taskIDsOf: the ids of the tasks (of tasks) in the list l, A–Z, by
// commas: what a list's move takes along, for its question's facts.
func taskIDsOf(tasks []*Task, l ListInfo) string {
	var ids []string
	for _, t := range tasks {
		if t.List == l.Name && t.Owner == l.Owner {
			ids = append(ids, t.ID)
		}
	}
	slices.Sort(ids)
	return strings.Join(ids, ",")
}
