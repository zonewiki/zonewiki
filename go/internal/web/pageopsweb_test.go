package web

import (
	"net/http"
	"zonewiki/internal/shared"
)

// underPagesLock: a handler that writes pages (as writesPages registers
// one) called by a test as its route calls it, under sv's page lock with
// the lock's value, but with the body left as the test made it.
func underPagesLock(sv *Server, h func(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { h(ph, w, r) })
	}
}
