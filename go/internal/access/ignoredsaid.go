// What a user is told of a file git ignores that a change across spaces would
// put.

package access

import (
	"errors"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// IgnoredSaid: err as user is told it where it is a change across spaces
// refused as git ignores files it would put (store.IgnoredError): one of them
// named, of a place user sees, else that there is one they can't see; any
// other err as it is. The task store answers its own landings so
// (taskfiles.Store's Refused), content, pages and tasks theirs.
func (ac *Access) IgnoredSaid(user Asker, err error) error {
	ignored := (*store.IgnoredError)(nil)
	if !errors.As(err, &ignored) {
		return err
	}
	for _, rel := range ignored.Rels {
		if ac.CanSeePath(user, rel) {
			return refusal.RefuseAs(refusal.RefusedConflict, msgIgnoredNamed, rel)
		}
	}
	return refusal.RefuseAs(refusal.RefusedConflict, msgIgnoredUnseen)
}
