// The redirect table as the wiki reads it: where an address of the old
// layout leads (.zone/redirects, written by zonewiki format). Read when the
// wiki's stores are (StartStores), under a start's lock of the folder, so
// that a Zonewiki just ending there has written what it blocks
// (BlockSpaceRedirects), and kept for good. What it says is a name alone,
// whoever asks: who may be told is Access.OldSlug's to say.

package store

import (
	"errors"
	"io/fs"
	"os"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
)

// readRedirects: the table of the folder taken, kept in st: none where
// there is no file (a wiki the format never moved), and none, said in the
// log, where it can't be read or isn't a table: the wiki starts all the
// same, its old addresses naming no page.
func (st *Store) readRedirects() {
	b, err := os.ReadFile(st.StatePath(place.RedirectsName))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var table place.Redirects
	if err == nil {
		table, err = place.ParseRedirects(b)
	}
	if err != nil {
		oplog.Logf("the redirect table (.zone/%s) can't be read, so no address from before the format leads on: %v", place.RedirectsName, withoutPath(err))
		return
	}
	st.redirects.Store(&table)
}

// MovedTo: where the slug (a page's, or any path) of the old layout went by
// the redirect table (place.Redirects.To); false where it has no rule for
// it, or there is none. A name, not a page: whether one is there, and
// whether the asker may know, is Access.OldSlug's.
func (st *Store) MovedTo(slug string) (string, bool) {
	table := st.redirects.Load()
	if table == nil {
		return "", false
	}
	return table.To(slug)
}
