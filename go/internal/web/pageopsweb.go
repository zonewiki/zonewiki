// The page operations' door in the browser: a route that writes pages runs
// under the page lock with its body read first (writesPages), and a refusal of
// an operation (package refusal) is answered with the HTTP status that says
// its kind (pageFailed, refusalStatus), which every route that answers a
// refusal shares.

package web

import (
	"errors"
	"io"
	"net/http"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/wiki"
)

// writesPages runs a route that writes pages under the page lock
// (WithPagesLocked) and hands it the lock's value (PagesHeld), which the operations it calls ask for. Its body
// is read first, so a slow client doesn't hold every other write up, and a
// form that can't be read whole is refused (formRead): a garbled field read as
// left out made a private page one of the main space's, and a section's text
// the whole page.
func (sv *Server) writesPages(h func(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	return sv.writesPagesJSON(func(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
		if formRead(w, r) {
			h(ph, w, r)
		}
	})
}

// writesPagesJSON: writesPages for a route that takes JSON (jsonObject),
// whatever its Content-Type says: a script may well send it as a form.
func (sv *Server) writesPagesJSON(h func(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			body, err := io.ReadAll(r.Body)
			if tooLarge(err) {
				tooLargeError(w, bodyMax)
				return
			}
			if err != nil {
				badRequestPage(w)
				return
			}
			r.Body = bodyAgain(body, http.NoBody)
		}
		sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { h(ph, w, r) })
	}
}

// pageFailed answers a route whose operation failed: a refusal as its
// status, anything else as a 500 (writeFailed: in words where nothing was
// changed, or it was saved and not committed). An editor's save: saveFailed.
func pageFailed(w http.ResponseWriter, r *http.Request, err error) {
	pe, ok := refusal.RefusalOf(err)
	switch {
	case !ok:
		writeFailed(w, r, err)
	case pe.Kind == refusal.RefusedNotFound:
		http.NotFound(w, r)
	case pe.Kind == refusal.RefusedFull, pe.Kind == refusal.RefusedReadOnly, pe.Kind == refusal.RefusedConflict, pe.Kind == refusal.RefusedTooLarge:
		http.Error(w, pe.Text(), refusalStatus(pe.Kind)) // the status that says its kind (refusalStatus)
	default:
		badRequestPage(w)
	}
}

// saveFailed answers an editor's save that failed (Done, the auto-save,
// Reload theirs), as pageFailed, but one written and not committed as
// serverError: the editor takes a 500 for not saved and keeps its text
// (docs/spec/editor.md), so it is never told "saved".
func saveFailed(w http.ResponseWriter, r *http.Request, err error) {
	_, refused := refusal.RefusalOf(err)
	if said, ok := landingSaid(err); ok && !refused && said != putBackInPart {
		serverError(w, r, err)
		return
	}
	pageFailed(w, r, err)
}

// writeFailed answers a rename, a move, an undo or a list's operation that
// failed, no refusal, in words that name neither a page nor a space: one
// saved, in part or not committed, as such (saidSaved, a 500), asked first,
// as the rest say that nothing was; 503, as the task API says it
// (tasksRoute), where a list's files can't be read (taskfiles.ErrCorrupt: a
// closed space's); 500 where nothing was changed (pagefiles.NothingChanged);
// anything else, of which that isn't known, as serverError.
func writeFailed(w http.ResponseWriter, r *http.Request, err error) {
	if saidSaved(w, r, err) {
		return
	}
	if errors.Is(err, taskfiles.ErrCorrupt) {
		oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, taskfiles.ErrCorrupt.Error(), http.StatusServiceUnavailable)
		return
	}
	if !pagefiles.NothingChanged(err) {
		serverError(w, r, err)
		return
	}
	oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, wiki.MsgNothingChanged.With().String(), http.StatusInternalServerError)
}

// refusalStatus: the HTTP status that says a refusal of kind k.
func refusalStatus(k wiki.Refusal) int {
	switch k {
	case refusal.RefusedNotFound:
		return http.StatusNotFound
	case refusal.RefusedFull:
		return http.StatusInsufficientStorage
	case refusal.RefusedReadOnly:
		return http.StatusForbidden
	case refusal.RefusedConflict:
		return http.StatusConflict
	case refusal.RefusedTooLarge:
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}
