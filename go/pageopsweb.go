// The page operations' door in the browser: a route that writes pages runs
// under PagesMu with its body read first (writesPages), and a refusal of
// an operation (refusal.go) is answered with the HTTP status that says its
// kind (pageFailed, refusalStatus), which every route that answers a
// refusal shares.
package main

import (
	"bytes"
	"io"
	"net/http"
	"zonewiki/internal/wiki"
)

// writesPages runs a route that writes pages under PagesMu. Its body is
// read first, so a slow client doesn't hold every other write up.
func (sv *Server) writesPages(h http.HandlerFunc) http.HandlerFunc {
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
		sv.wk.PagesMu.Lock()
		defer sv.wk.PagesMu.Unlock()
		h(w, r)
	}
}

// pageFailed answers a route whose operation failed: a refusal as its
// status, anything else as a 500.
func pageFailed(w http.ResponseWriter, r *http.Request, err error) {
	pe, ok := wiki.RefusalOf(err)
	switch {
	case !ok:
		serverError(w, r, err)
	case pe.Kind == wiki.RefusedNotFound:
		http.NotFound(w, r)
	case pe.Kind == wiki.RefusedFull, pe.Kind == wiki.RefusedReadOnly, pe.Kind == wiki.RefusedConflict, pe.Kind == wiki.RefusedTooLarge:
		http.Error(w, pe.Text(), refusalStatus(pe.Kind)) // the status that says its kind (refusalStatus)
	default:
		badRequestPage(w)
	}
}

// refusalStatus: the HTTP status that says a refusal of kind k.
func refusalStatus(k wiki.Refusal) int {
	switch k {
	case wiki.RefusedNotFound:
		return http.StatusNotFound
	case wiki.RefusedFull:
		return http.StatusInsufficientStorage
	case wiki.RefusedReadOnly:
		return http.StatusForbidden
	case wiki.RefusedConflict:
		return http.StatusConflict
	case wiki.RefusedTooLarge:
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}
