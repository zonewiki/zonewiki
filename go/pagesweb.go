// A page refused in the browser: the answer to a request to open or to
// change a page its user may not (404, 403, or the hidden page of sharing
// mode), on the checks pages.go and access.go make.
package main

import "net/http"

// refusePage answers a request to open a page it may not: 404 for one the
// user can't see, as for no page at all (it doesn't tell that the page
// exists; another user's private folder is 404 throughout), "Hidden page"
// for one sharing mode hides. False: go ahead.
func (sv *server) refusePage(w http.ResponseWriter, r *http.Request, rq *Req, slug string) bool {
	if !sv.wk.canSee(rq.user, slug) {
		http.NotFound(w, r)
		return true
	}
	if sv.wk.hiddenPage(rq, slug) {
		sv.hiddenPageView(w, rq)
		return true
	}
	return false
}

// refuseWrite answers a change to a page the user may not change: 404, as
// refusePage, but 403 for a viewer's change to a shared page (readOnly).
// False: go ahead.
func (sv *server) refuseWrite(w http.ResponseWriter, r *http.Request, slug string) bool {
	switch {
	case sv.wk.readOnly(userOf(r), slug):
		http.Error(w, sv.wk.readOnlyWhy(userOf(r), slug).String(), http.StatusForbidden)
		return true
	case !sv.wk.canWrite(userOf(r), slug):
		http.NotFound(w, r)
		return true
	}
	return false
}
