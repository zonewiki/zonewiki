// A page refused in the browser: the answer to a request to open or to
// change a page its user may not (404, 403, or the hidden page of sharing
// mode), on the checks pages.go and access.go make.
package main

import "net/http"

// refusePage answers a request to open a page it may not: 404 for one the
// user can't see, as for no page at all (it doesn't tell that the page
// exists; another user's private folder is 404 throughout), "Hidden page"
// for one sharing mode hides. False: go ahead.
func (wk *Wiki) refusePage(w http.ResponseWriter, r *http.Request, rq *Req, slug string) bool {
	if !wk.canSee(rq.user, slug) {
		http.NotFound(w, r)
		return true
	}
	if wk.hiddenPage(rq, slug) {
		wk.hiddenPageView(w, rq)
		return true
	}
	return false
}

// refuseWrite answers a change to a page the user may not change: 404, as
// refusePage, but 403 for a viewer's change to a shared page (readOnly).
// False: go ahead.
func (wk *Wiki) refuseWrite(w http.ResponseWriter, r *http.Request, slug string) bool {
	switch {
	case wk.readOnly(userOf(r), slug):
		http.Error(w, wk.readOnlyWhy(userOf(r), slug).String(), http.StatusForbidden)
		return true
	case !wk.canWrite(userOf(r), slug):
		http.NotFound(w, r)
		return true
	}
	return false
}
