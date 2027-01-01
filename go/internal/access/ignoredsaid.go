// What a user is told of a file git takes nothing of: one it ignores that a
// change across spaces would put, one it was told not to look at that a change
// would take away or restore over, or one across spaces write.

package access

import (
	"errors"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// ErrIgnored: the kind of every refusal IgnoredSaid makes, for errors.Is.
// Open to the doors: a dialog can't say it again from the names typed, so the
// web answers it itself.
//
//zone:door
var ErrIgnored = errors.New("a change of a file git takes nothing of")

// ignoredSaid: a refusal of IgnoredSaid's.
type ignoredSaid struct{ error }

// Unwrap: the refusal, for refusal.RefusalOf.
func (e ignoredSaid) Unwrap() error { return e.error }

// Is: target is ErrIgnored.
func (ignoredSaid) Is(target error) bool { return target == ErrIgnored }

// IgnoredSaid: err as user is told it where it is a change across spaces
// refused as git ignores files it would put (store.IgnoredError), or one
// refused as git was told not to look at a file it would take away, write
// across spaces or go over unseen, or holds nothing of one it would go over
// unseen (store.MarkedError): one of them named, of a place user sees or a
// moved task's upload of theirs
// (seesUploadMoved), else that there is one they can't see; any other err as
// it is (each refusal ErrIgnored). The task store answers its own landings so
// (taskfiles.Store's Refused), content, pages and tasks theirs.
func (ac *Access) IgnoredSaid(user Asker, err error) error {
	ignored, marked := (*store.IgnoredError)(nil), (*store.MarkedError)(nil)
	switch {
	case errors.As(err, &ignored):
		if rel := ac.firstSeen(user, ignored.Rels...); rel != "" {
			return ignoredSaid{refusal.RefuseAs(refusal.RefusedConflict, msgIgnoredNamed, rel)}
		}
		return ignoredSaid{refusal.RefuseAs(refusal.RefusedConflict, msgIgnoredUnseen)}
	case errors.As(err, &marked):
		rel := ac.firstSeen(user, marked.Rel)
		switch {
		case marked.Untracked && rel != "":
			return ignoredSaid{refusal.RefuseAs(refusal.RefusedConflict, msgUntrackedNamed, rel)}
		case marked.Untracked:
			return ignoredSaid{refusal.RefuseAs(refusal.RefusedConflict, msgUntrackedUnseen)}
		case rel != "":
			return ignoredSaid{refusal.RefuseAs(refusal.RefusedConflict, msgMarkedNamed, rel)}
		}
		return ignoredSaid{refusal.RefuseAs(refusal.RefusedConflict, msgMarkedUnseen)}
	}
	return err
}

// firstSeen: the first of rels user may be named (IgnoredSaid), "" for none.
func (ac *Access) firstSeen(user Asker, rels ...string) string {
	for _, rel := range rels {
		if ac.CanSeePath(user, rel) || ac.seesUploadMoved(user, rel) {
			return rel
		}
	}
	return ""
}

// seesUploadMoved: rel, an upload a refused change would put in a space whose
// tasks user sees, is of a task they see where it is now (TaskCopies): it
// didn't move, so by rel alone it is no one's (seesTaskFilesAt).
func (ac *Access) seesUploadMoved(user Asker, rel string) bool {
	id, ok := ac.taskFileIn(rel)
	if !ok || !ac.SeesTasksAt(user, ac.FilePlaceOf(rel)) {
		return false
	}
	seen, _ := ac.TaskCopies(user, id)
	return len(seen) > 0
}
