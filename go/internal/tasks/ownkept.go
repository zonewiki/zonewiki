// What a task's write says of its user alone (Following a task in
// docs/spec/tasks.md): an Unfollow of a followed list's task (their watch
// file) and their look at the task (taskseen.go). Kept in their own files
// after the task is written, so a write refused, or not made, leaves them
// as they were; one that can't be kept is said, beside the task saved.

package tasks

import (
	"errors"
	"zonewiki/internal/pagefiles"
)

// Own: what a task's write keeps in its user's own files once the task is
// in its file; each keeps one thing and answers why it couldn't
// (errFollowNotKept, errUnreadNotKept).
// Open to the doors as a type they are handed.
//
//zone:door
type Own []func() error

// Keep keeps each part, whichever fails; the first error.
func (own Own) Keep() error {
	var first error
	for _, keep := range own {
		if err := keep(); first == nil {
			first = err
		}
	}
	return first
}

// saved: err, the error of the tasks' write, leaves them in their files,
// whole: none, or their commit alone failed. What follows a write (Own, the
// hook told of it) follows it then too; one refused, taken back or made in
// part keeps no Own, and the hook is told of what is there (tellTaskWritten).
func saved(err error) bool {
	left := pagefiles.LandingLeftBy(err)
	return err == nil || left.NotCommitted && !left.InPart && !left.NotMade && !left.PutBack
}

// KeepAfter: err, the error of the tasks' write (nil: none): where they are
// saved, own is kept too (Keep), and what wasn't is the error, joined to err
// where there is one (never to nil: OwnNotKept compares it); else nothing is.
func (own Own) KeepAfter(err error) error {
	if !saved(err) {
		return err
	}
	notKept := own.Keep()
	switch {
	case err == nil:
		return notKept
	case notKept == nil:
		return err
	}
	return errors.Join(err, notKept)
}

// A task written, but not what its write says of its user alone: a change
// made in part (pagefiles.LandingLeftBy), as a list's whose place in
// another space isn't saved is (shared.MsgListsMadeInPart).
var (
	errFollowNotKept = ownNotKept(msgTaskFollowNotKept.With().String())
	errUnreadNotKept = ownNotKept(msgTaskUnreadNotKept.With().String())
)

// ownNotKept: the error that says what.
func ownNotKept(what string) error {
	return pagefiles.MadeInPart(what, pagefiles.WriteFailed("the user's own file isn't saved", errors.New("see Zonewiki's log")))
}

// OwnNotKept: what to say where err is only that the tasks are saved, but
// not what their write says of its user alone; ok false for any other
// error, one joined to it too (KeepAfter).
// Open to the doors, which tell the error apart by it.
//
//zone:door
func OwnNotKept(err error) (said string, ok bool) {
	switch err {
	case errFollowNotKept:
		return msgTaskFollowNotKept.With().String(), true
	case errUnreadNotKept:
		return msgTaskUnreadNotKept.With().String(), true
	}
	return "", false
}
