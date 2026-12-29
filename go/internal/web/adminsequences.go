// The admin page's notice of open records in .zone/sequences
// (partials/admin_sequences.html, above every tab): spaces being deleted for
// good and records that can't be read (store.OpenSequences), which the server
// log names at each start, and deleted spaces' folders left without a record.
// Where they can't be listed it says so, never that there are none.

package web

import (
	"net/http"
	"zonewiki/internal/oplog"
	"zonewiki/internal/store"
)

// sequenceNotice: the notice's view; the zero value shows nothing.
// Pending: of Rows, the deletions the start is to finish.
type sequenceNotice struct {
	Unlistable bool                 // the records can't be listed: something can't be read
	Pending    int                  // of Rows, those the start is to finish
	Rows       []store.OpenSequence // each open record, in the order of their ids
}

// sequenceNotice: the notice for the admin r asks as (access.OpenSequencesSeen);
// Unlistable, logged, where they can't be listed.
func (sv *Server) sequenceNotice(r *http.Request) sequenceNotice {
	open, err := sv.wk.Access.OpenSequencesSeen(userOf(r))
	if err != nil {
		oplog.Logf("the admin page's notice of open sequences: %v", err)
		return sequenceNotice{Unlistable: true}
	}
	n := sequenceNotice{Rows: open}
	for _, o := range open {
		if o.Erase != "" {
			n.Pending++
		}
	}
	return n
}
