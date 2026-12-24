// A page refused in the browser: the answer to a request to open or to
// change a page its user may not (404, 403, or the hidden page of sharing
// mode), on the checks pages.go and access.go make.

package web

import (
	"net/http"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
)

// noSuchPage answers the address of a page, a folder or a space that isn't
// there, or that who asks may not see: 404, one answer for both. Opened in
// a browser it comes in the frame of any page, which is made of who asks
// alone: a request of its own at the wiki's top, so that nothing in it
// (the sidebar's open place) goes by the address, nor by what was read
// before the refusal. But a visitor's Sign in comes back to the address, as
// on every view (loginHref): it repeats what they typed, alike for both.
// Bare for a change, for the API and for a script's fetch (byScript), whose
// caller reads the text, and where the frame can't be drawn.
func (sv *Server) noSuchPage(w http.ResponseWriter, r *http.Request) {
	bare := func() { http.NotFound(w, r) }
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || strings.HasPrefix(r.URL.Path, "/api/") || byScript(r) {
		bare()
		return
	}
	rq := sv.newReq(r)
	rq.Asked.Path = "/"
	sv.page(w, rq, http.StatusNotFound, "nosuchpage.html", "No such page", shell{undrawn: bare}, &hiddenView{
		BreadcrumbHTML: sv.breadcrumb(rq, []access.Crumb{{Label: "No such page", Href: ""}}, "", false, "", "")})
}

// refuseFound: refusePage for the doors that read a page's history (its
// versions, a version, a diff, what is uncommitted in it): also 404 for a
// page the user reads but doesn't find there (CanFind: the wiki's guide,
// whose history is the main space's, to who isn't in it).
func (sv *Server) refuseFound(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) bool {
	return sv.refuseShown(w, r, rq, slug, func() bool { return sv.wk.Access.CanFind(rq.User, slug) })
}

// refusePage answers a request to open a page it may not: 404 for one the
// user can't see, as for no page at all (it doesn't tell that the page
// exists; another user's private folder is 404 throughout), "Hidden page"
// for one sharing mode hides. False: go ahead.
func (sv *Server) refusePage(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) bool {
	return sv.refuseShown(w, r, rq, slug, func() bool { return sv.wk.Access.CanSee(rq.User, slug) })
}

// refuseShown: refusePage's and refuseFound's answer, by who sees the page
// there (sees), asked with noshare as one question (Pages.ShownTo).
func (sv *Server) refuseShown(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string, sees func() bool) bool {
	switch seen, hidden := sv.wk.Pages.ShownTo(rq.User, rq.Sharing, slug, sees); {
	case !seen:
		sv.noSuchPage(w, r)
	case hidden:
		sv.hiddenPageView(w, rq)
	default:
		return false
	}
	return true
}

// refuseNamed: the name gate (access.NameFor) for a door that answers a
// page by its name, asked of the asker before the store is: 404 for a
// name whose place they don't see, as refusePage's for no page at all, so
// a made place, a listed one not made and none answer alike; badPageName
// for a name its rules or the store refuse; and in words that it couldn't
// be read where the store couldn't be asked (nameUnread). False: the name
// is kept, go ahead (its path may be taken now).
func (sv *Server) refuseNamed(w http.ResponseWriter, r *http.Request, slug string) bool {
	switch sv.wk.Access.NameFor(userOf(r), slug) {
	case access.NameKept:
		return false
	case access.NameUnseen:
		sv.noSuchPage(w, r)
	case access.NameUnjudged:
		sv.nameUnread(w, r, slug)
	default:
		sv.badPageName(w, slug)
	}
	return true
}

// refuseUnread: nameUnread where the store couldn't be asked of slug, whose
// place the asker sees (access.NameUnjudged), for a door whose own answer
// would say that there is no such page. False: not so, nothing answered.
func (sv *Server) refuseUnread(w http.ResponseWriter, r *http.Request, slug string) bool {
	if sv.wk.Access.NameFor(userOf(r), slug) != access.NameUnjudged {
		return false
	}
	sv.nameUnread(w, r, slug)
	return true
}

// nameUnread answers who sees slug's place that the store couldn't be asked
// of it (access.NameUnjudged), its error in the log alone: 500, a page
// asked for as any part that can't be shown (partUnread), but in sharing
// mode "Hidden page" for one not known to be for sharing (refusePage), as
// with its space whole; a change as one
// that changed nothing (writeFailed), on which the editor keeps its text
// and tries again.
func (sv *Server) nameUnread(w http.ResponseWriter, r *http.Request, slug string) {
	err := sv.wk.Pages.NameUnread(userOf(r), slug, slug)
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if sv.refusePage(w, r, sv.newReq(r), slug) {
			return
		}
		partUnread(w, r, err, "")
		return
	}
	writeFailed(w, r, err)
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
		sv.noSuchPage(w, r)
		return true
	}
	return false
}
