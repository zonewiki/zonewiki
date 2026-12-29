// The admin page's notice of what a stop left half done
// (partials/admin_sequences.html, above every tab): the open records in
// .zone/sequences, spaces being deleted for good and records that can't be read
// (store.OpenSequences), which the server log names at each start, and deleted
// spaces' folders left without a record; and the moves between spaces a crash
// cut off, with what of them is in both places (content.HalfMovesSeen).
// Where they can't be listed it says so, never that there are none.

package web

import (
	"cmp"
	"net/http"
	"strings"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// sequenceNotice: the notice's view; the zero value shows nothing.
// Pending: of Rows, the deletions the start is to finish.
type sequenceNotice struct {
	Unlistable      bool                 // the records can't be listed: something can't be read
	Pending         int                  // of Rows, those the start is to finish
	Rows            []store.OpenSequence // each open record, in the order of their ids
	MovesUnlistable bool                 // the notes of moves cut off can't be listed
	Moves           []halfMoveRow
}

// halfMoveRow: a move cut off, as the notice says it: What: what is in both
// places, counted ("2 pages and 1 task"), "" for none of which that is known;
// One: it is one thing; Unlisted: of the copies seen, how many are cut from
// Copies (halfMoveListed).
type halfMoveRow struct {
	wiki.HalfMoveSeen
	When, What string
	One        bool
	Unlisted   int
}

// halfMoveListed: how many pages and tasks of a move the notice names; it says
// how many more there are.
const halfMoveListed = 20

// sequenceNotice: the notice for the admin r asks as (access.OpenSequencesSeen,
// content.HalfMovesSeen); Unlistable and MovesUnlistable, logged, where they
// can't be listed.
func (sv *Server) sequenceNotice(r *http.Request) (n sequenceNotice) {
	open, err := sv.wk.Access.OpenSequencesSeen(userOf(r))
	if err != nil {
		oplog.Logf("the admin page's notice of open sequences: %v", err)
		n.Unlistable = true
	}
	n.Rows = open
	for _, o := range open {
		if o.Erase != "" {
			n.Pending++
		}
	}
	moves, err := sv.wk.Content.HalfMovesSeen(userOf(r))
	if err != nil {
		oplog.Logf("the admin page's notice of moves cut off: %v", err)
		n.MovesUnlistable = true
	}
	for _, m := range moves {
		n.Moves = append(n.Moves, halfMoveRowOf(m, sv.wk.Store.Zone()))
	}
	return n
}

// halfMoveRowOf: m as the notice says it, its time in zone (as noted where it
// isn't one).
func halfMoveRowOf(m wiki.HalfMoveSeen, zone *time.Location) halfMoveRow {
	row := halfMoveRow{HalfMoveSeen: m, When: m.At, One: m.Pages+m.Tasks == 1}
	if at, err := time.Parse(time.RFC3339, m.At); err == nil {
		row.When = at.In(zone).Format("2 January 2006, 15:04")
	}
	var what []string
	if m.Pages > 0 {
		what = append(what, history.Counted(m.Pages, "page", "pages"))
	}
	if m.Tasks > 0 {
		what = append(what, history.Counted(m.Tasks, "task", "tasks"))
	}
	row.What = strings.Join(what, " and ")
	if row.Unlisted = max(0, len(m.Copies)-halfMoveListed); row.Unlisted > 0 {
		row.Copies = m.Copies[:halfMoveListed]
	}
	row.User = cmp.Or(m.User, "Zonewiki")
	return row
}
