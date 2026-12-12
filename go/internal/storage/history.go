// The wiki's history as a store keeps it: for now only its stamp (storage
// plan, piece B4.4b); the log, a version's files and texts follow (B6.4).

package storage

import "context"

// History: what a store says of the versions it keeps.
type History interface {
	// Stamp: one stamp for "the log may have changed, or what the store
	// left unversioned may have": equal stamps say neither did, as far as
	// the store can tell. It does not speak for a hand edit (a file changed
	// on disk, no version made): a cache of a page's facts is keyed by it
	// and by the page's own stamp, both. An error where the store can't
	// say, never a stamp taken for "unchanged": the caller asks again.
	Stamp(ctx context.Context) (Stamp, error)
}
