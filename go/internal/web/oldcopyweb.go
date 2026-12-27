// The note a web move across stores gives where it kept the old copy
// (pages.OldCopy): the rename and the folder doors go on to the new
// place with ?old_copy=left|pending|unknown&old_at=<old name>, and its view says
// so in fixed words, as the MCP tools' answer does (pages.Partly).
package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"zonewiki/internal/access"

	"zonewiki/internal/pages"
	"zonewiki/internal/shared"
)

// oldCopyQuery: the query a move's door goes on with where err kept the
// old copy (pages.OldCopy), "?old_copy=…&old_at=…"; "" where it kept none.
func oldCopyQuery(err error) string {
	at, kind := pages.OldCopy(err)
	if at == "" {
		return ""
	}
	return "?old_copy=" + kind + "&old_at=" + url.QueryEscape(at)
}

// oldCopyNote: what q's old_copy says, in fixed words: the old copy is
// still there for the mover to remove (left), or taken away at the next
// start (pending), or whether it is can't be told (unknown), its old name said only to one who sees that place
// (as a page and as a folder, PlaceIn; not in
// sharing mode); "" for any other old_copy.
func (sv *Server) oldCopyNote(rq *shared.Req, q url.Values) string {
	at := q.Get("old_at")
	if at == "" || rq.Sharing || sv.wk.Access.NameFor(rq.Who(), at) != access.NameKept || !sv.wk.Access.Sees(sv.wk.Access.PlaceIn(at), rq.Who()) {
		at = ""
	}
	switch q.Get("old_copy") {
	case "left":
		if at != "" {
			return fmt.Sprintf("Moved, but its old copy is still at “%s”, as it changed meanwhile, or taking it away or a write beside it failed: check it, and remove it there.", at)
		}
		return "Moved, but its old copy is still at its old place, as it changed meanwhile, or taking it away or a write beside it failed: check it, and remove it there."
	case "pending":
		if at != "" {
			return fmt.Sprintf("Moved: its old copy at “%s” is taken away at Zonewiki's next start.", at)
		}
		return "Moved: its old copy at its old place is taken away at Zonewiki's next start."
	case "unknown":
		where := "its old place"
		if at != "" {
			where = "“" + at + "”"
		}
		return "Moved: whether its old copy at " + where + " is taken away can't be told: check it after Zonewiki's next start."
	}
	return ""
}

// savedOldCopy: err is of a move that was saved, but not committed or in
// part, and that kept its old copy (query: oldCopyQuery's; "": none): both
// are said (saidBeside, oldCopyNote). False, nothing answered, for any other.
func (sv *Server) savedOldCopy(w http.ResponseWriter, r *http.Request, err error, query string) bool {
	q, bad := url.ParseQuery(strings.TrimPrefix(query, "?"))
	return query != "" && bad == nil && saidBeside(w, r, err, sv.oldCopyNote(sv.newReq(r), q))
}
