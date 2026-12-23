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
// Left: of Rows, those with a part the start won't land by itself
// (store.OpenSequence.Stuck); Pending: the others not unreadable, each
// to be finished by the start; NoHistory: the wiki's stores have no history,
// so the start finishes none of them (it can't tell what landed).
type sequenceNotice struct {
	Unlistable bool          // the intents can't be listed: something can't be read
	Left       int           // of Rows, those for an admin (Stuck)
	Pending    int           // of Rows, those the start is to finish
	NoHistory  bool          // the start can't finish any (Caps.History off)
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
	Erase            string // the key of a space being deleted for good
	KeyTaken         bool   // something is at that key again: the deletion waits
	Lost             bool   // store.OpenSequence.Lost
}

// sequencePartRow: a part of an open sequence: its store's key (Root:
// the wiki's one store, ""), its state in words, the files it names
// that the admin reads, and how many more it names that they don't.
type sequencePartRow struct {
	Store, State string
	Root         bool
	Rels         []string
	Unnamed      int
}

// sequenceStates: a part's state (intent.json's) in the notice's words;
// a reason noted with it (OpenPart.Why) follows after a colon in place
// of a left part's general one.
var sequenceStates = map[string]string{
	"pending": "not landed yet: tried again at the next start",
	"landed":  "landed",
	"written": "in place, but its commit failed or could still be lost in a power cut",
	"left":    "left, never tried again: a file changed meanwhile or its store is gone",
}

// sequenceStateWords: the words of part p's state (sequenceStates), with
// the reason noted with it; a pending part's without the retry where
// the start never reaches it (kept: store.OpenPart.Kept) or finishes
// nothing (noHistory).
func sequenceStateWords(state, why string, kept, noHistory bool) string {
	words, ok := sequenceStates[state]
	switch {
	case !ok:
		return "not known (" + state + "): never tried, kept for an admin"
	case kept:
		words = "not landed yet: a part before it stops the start, so it is kept for an admin"
	case state == "pending" && noHistory:
		words = "not landed yet: without history Zonewiki can't tell what landed, so it won't finish it by itself"
	case why != "" && state == "left":
		words = "left, never tried again: " + why
	case why != "":
		words += ", but " + why
	}
	return words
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
	n := sequenceNotice{NoHistory: !sv.wk.Store.Cfg.Caps.History}
	for _, o := range open {
		row := sequenceRow{ID: o.ID, Kind: o.Kind, At: o.At, Unreadable: o.Unreadable, Left: o.Left(), Erase: o.Erase, KeyTaken: o.KeyTaken, Lost: o.Lost}
		for _, p := range o.Parts {
			row.Parts = append(row.Parts, sequencePartRow{Store: p.Store, Root: p.Store == "", State: sequenceStateWords(p.State, p.Why, p.Kept, n.NoHistory), Rels: p.Rels, Unnamed: p.Unseen})
		}
		switch {
		case o.Stuck():
			n.Left++
		case !row.Unreadable && !row.Lost:
			n.Pending++
		}
		n.Rows = append(n.Rows, row)
	}
	return n
}
