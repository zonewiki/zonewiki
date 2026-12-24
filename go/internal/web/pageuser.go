package web

// Whom a page was opened for: the user its script's writes name, held
// against who asks before anything of the write is read or noted (Whom a
// page was opened for in docs/spec/security.md).

import (
	"net/http"

	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// pageUserHeader names the user a page was opened for on every write its
// script makes (js/pagewrite.js), "" a visitor's page.
const pageUserHeader = "Zone-Page-User"

// otherUsersPage: why a write from a page opened for another user than user
// is refused, and with which status; "" where it goes on: the user's own
// page's, or one naming no user (a form's, a script's from before a deploy).
// in: someone is let in, by a session or as a public wiki's visitor. No one
// is (401, not the login page, which a script would read as an answer): the
// page's session is over.
func otherUsersPage(r *http.Request, user string, in bool) (why string, status int) {
	named, ok := r.Header[pageUserHeader]
	switch {
	case r.Method == http.MethodGet || r.Method == http.MethodHead || !ok:
		return "", 0
	case !in:
		return otherPageRefused(named[0]), http.StatusUnauthorized
	case !pageIsOf(named[0], user):
		return otherPageRefused(named[0]), http.StatusForbidden
	}
	return "", 0
}

// pageIsOf: whether a page opened for named ("" a visitor's) is user's, the
// one who asks now.
func pageIsOf(named, user string) bool {
	if user == store.Visitor {
		user = "" // a visitor's page names no one (the shell's data-user)
	}
	return named == user
}

// otherPageRefused: why a write from a page opened for named ("" a
// visitor's) wasn't done, in words that fit any page and are true with the 403
// and the 401 alike: someone else may be signed in now, or no one. A page that
// names no one is refused as someone has signed in since, or as the wiki is no
// longer public. They never say who is signed in now, nor whether anyone is, and
// repeat named only where it is a user's name: the header is the request's to
// make up.
func otherPageRefused(named string) string {
	if named == "" {
		return "Not saved: nothing can be saved from this page as it was opened. Reload the page to go on."
	}
	as, again := "", ""
	if place.UserNameRE.MatchString(named) {
		as, again = " as "+named, " as "+named+" again"
	}
	return "Not saved: you’re no longer signed in" + as + " in this browser. Sign in" + again +
		", or reload the page to go on."
}
