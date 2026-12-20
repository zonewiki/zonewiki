// The admin page's notice of open sequences (design-4, open point 8
// (b); partials/admin_sequences.html, above every tab): the changes
// across spaces a stop or a refusal left half done in .zone/sequences
// (store.OpenSequences), which the server log names at each start.
// It names their count, kind, time and each part's store key and state;
// a part's file names only as access.OpenSequencesSeen leaves them, else
// how many aren't named: an admin who doesn't read a space sees its key,
// never its page names. Where the intents
// can't be listed it says so, never that there are none.

package web

import (
	"net/http"
	"zonewiki/internal/oplog"
)

// sequenceNotice: the notice's view; the zero value shows nothing.
type sequenceNotice struct {
	Unlistable bool          // the intents can't be listed: something can't be read
	Left       int           // of Rows, those with a part left
	Rows       []sequenceRow // each open sequence, in the order of their ids
}

// sequenceRow: an open sequence: its id (its folder in
// .zone/sequences), kind and when it was made; Unreadable where nothing
// more of it can be read; Left where a part is left (for an admin);
// each part.
type sequenceRow struct {
	ID, Kind, At     string
	Unreadable, Left bool
	Parts            []sequencePartRow
}

// sequencePartRow: a part of an open sequence: its store's key, its
// state in words, the files it names that the admin reads, and how many
// more it names that they don't.
type sequencePartRow struct {
	Store, State string
	Rels         []string
	Unnamed      int
}

// sequenceStates: a part's state (intent.json's) in the notice's words.
var sequenceStates = map[string]string{
	"pending": "not landed yet: tried again at the next start",
	"landed":  "landed",
	"written": "in place, not committed",
	"left":    "left: a file changed meanwhile or its store is gone, never tried again",
}

// sequenceNotice: the notice for the admin r asks as, their open
// sequences as access.OpenSequencesSeen narrows them; Unlistable,
// logged, where they can't be listed.
func (sv *Server) sequenceNotice(r *http.Request) sequenceNotice {
	open, err := sv.wk.Access.OpenSequencesSeen(userOf(r))
	if err != nil {
		oplog.Logf("the admin page's notice of open sequences: %v", err)
		return sequenceNotice{Unlistable: true}
	}
	var n sequenceNotice
	for _, o := range open {
		row := sequenceRow{ID: o.ID, Kind: o.Kind, At: o.At, Unreadable: o.Unreadable, Left: o.Left()}
		for _, p := range o.Parts {
			state := sequenceStates[p.State]
			if state == "" {
				state = "not known (" + p.State + ")"
			}
			row.Parts = append(row.Parts, sequencePartRow{Store: p.Store, State: state, Rels: p.Rels, Unnamed: p.Unseen})
		}
		if row.Left {
			n.Left++
		}
		n.Rows = append(n.Rows, row)
	}
	return n
}
