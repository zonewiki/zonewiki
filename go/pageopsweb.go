// The page operations' door in the browser: a route that writes pages runs
// under pagesMu with its body read first (writesPages), and a refusal of
// an operation (refusal.go) is answered with the HTTP status that says its
// kind (pageFailed, refusalStatus), which every route that answers a
// refusal shares.
package main

import (
	"bytes"
	"io"
	"net/http"
)

// writesPages runs a route that writes pages under pagesMu. Its body is
// read first, so a slow client doesn't hold every other write up.
func (sv *server) writesPages(h http.HandlerFunc) http.HandlerFunc {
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
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		sv.wk.pagesMu.Lock()
		defer sv.wk.pagesMu.Unlock()
		h(w, r)
	}
}

// pageFailed answers a route whose operation failed: a refusal as its
// status, anything else as a 500.
func pageFailed(w http.ResponseWriter, r *http.Request, err error) {
	pe, ok := refusalOf(err)
	switch {
	case !ok:
		serverError(w, r, err)
	case pe.kind == refusedNotFound:
		http.NotFound(w, r)
	case pe.kind == refusedFull, pe.kind == refusedReadOnly, pe.kind == refusedConflict, pe.kind == refusedTooLarge:
		http.Error(w, pe.text(), refusalStatus(pe.kind)) // the status that says its kind (refusalStatus)
	default:
		badRequestPage(w)
	}
}

// refusalStatus: the HTTP status that says a refusal of kind k.
func refusalStatus(k refusal) int {
	switch k {
	case refusedNotFound:
		return http.StatusNotFound
	case refusedFull:
		return http.StatusInsufficientStorage
	case refusedReadOnly:
		return http.StatusForbidden
	case refusedConflict:
		return http.StatusConflict
	case refusedTooLarge:
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}
