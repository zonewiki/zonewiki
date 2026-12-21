// A page refused in the browser: the answer to a request to open or to
// change a page its user may not (404, 403, or the hidden page of sharing
// mode), on the checks pages.go and access.go make.

package web

import (
	"net/http"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
)

// refuseFound: refusePage for the doors that read a page's history (its
// versions, a version, a diff, what is uncommitted in it): also 404 for a
// page the user reads but doesn't find there (CanFind: the wiki's guide,
// whose history is the main space's, to who isn't in it).
func (sv *Server) refuseFound(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) bool {
	if sv.wk.Access.CanSee(rq.User, slug) && !sv.wk.Access.CanFind(rq.User, slug) {
		http.NotFound(w, r)
		return true
	}
	return sv.refusePage(w, r, rq, slug)
}

// refusePage answers a request to open a page it may not: 404 for one the
// user can't see, as for no page at all (it doesn't tell that the page
// exists; another user's private folder is 404 throughout), "Hidden page"
// for one sharing mode hides. False: go ahead.
func (sv *Server) refusePage(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) bool {
	if !sv.wk.Access.CanSee(rq.User, slug) {
		http.NotFound(w, r)
		return true
	}
	if rq.Sharing && sv.wk.Pages.IsNoshare(slug) {
		sv.hiddenPageView(w, rq)
		return true
	}
	return false
}

// refuseNamed: the name gate (access.NameFor) for a door that answers a
// page by its name, asked of the asker before the store is: 404 for a
// name whose place they don't see, as refusePage's for no page at all, so
// a made place, a listed one not made and none answer alike; badPageName
// for a name its rules or the store refuse. False: the name is kept, go
// ahead (its path may be taken now).
func (sv *Server) refuseNamed(w http.ResponseWriter, r *http.Request, slug string) bool {
	switch sv.wk.Access.NameFor(userOf(r), slug) {
	case access.NameKept:
		return false
	case access.NameUnseen:
		http.NotFound(w, r)
	default:
		sv.badPageName(w, slug)
	}
	return true
}

// refuseWrite answers a change to a page the user may not change: 404, as
// refusePage, but 403 for a viewer's change to a shared page (readOnly).
// False: go ahead.
func (sv *Server) refuseWrite(w http.ResponseWriter, r *http.Request, slug string) bool {
	switch {
	case sv.wk.Access.ReadOnly(userOf(r), slug):
		http.Error(w, sv.wk.Access.ReadOnlyWhy(userOf(r), slug).String(), http.StatusForbidden)
		return true
	case !sv.wk.Access.CanWrite(userOf(r), slug):
		http.NotFound(w, r)
		return true
	}
	return false
}
