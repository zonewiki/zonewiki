// What a user is told of a file git ignores that a change across spaces would
// put.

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
var ErrIgnored = errors.New("a change across spaces with a file git ignores")

// ignoredSaid: a refusal of IgnoredSaid's.
type ignoredSaid struct{ error }

// Unwrap: the refusal, for refusal.RefusalOf.
func (e ignoredSaid) Unwrap() error { return e.error }

// Is: target is ErrIgnored.
func (ignoredSaid) Is(target error) bool { return target == ErrIgnored }

// IgnoredSaid: err as user is told it where it is a change across spaces
// refused as git ignores files it would put (store.IgnoredError): one of them
// named, of a place user sees or a moved task's upload of theirs
// (seesUploadMoved), else that there is one they can't see; any other err as
// it is (each refusal ErrIgnored). The task store answers its own landings so
// (taskfiles.Store's Refused), content, pages and tasks theirs.
func (ac *Access) IgnoredSaid(user Asker, err error) error {
	ignored := (*store.IgnoredError)(nil)
	if !errors.As(err, &ignored) {
		return err
	}
	for _, rel := range ignored.Rels {
		if ac.CanSeePath(user, rel) || ac.seesUploadMoved(user, rel) {
			return ignoredSaid{refusal.RefuseAs(refusal.RefusedConflict, msgIgnoredNamed, rel)}
		}
	}
	return ignoredSaid{refusal.RefuseAs(refusal.RefusedConflict, msgIgnoredUnseen)}
}

// seesUploadMoved: rel, an upload a refused change would put in a space whose
// tasks user sees, is of a task they see where it is now (TaskCopies): it
// didn't move, so by rel alone it is no one's (seesTaskFilesAt).
func (ac *Access) seesUploadMoved(user Asker, rel string) bool {
	id, ok := ac.taskFileIn(rel)
	if !ok || !ac.SeesTasksAt(user, ac.PlaceOf(rel)) {
		return false
	}
	seen, _ := ac.TaskCopies(user, id)
	return len(seen) > 0
}
