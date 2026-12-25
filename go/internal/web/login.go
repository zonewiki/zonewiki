// The login gate's routes: /login and /logout.

package web

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"unicode"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki"
)

// isLocalPath: url is a same-origin path, where a redirect to it may go
// (the login's next, Delete's). "//host" starts with "/" but browsers
// resolve it to another origin, so it doesn't count; nor does a path with
// a control character, whitespace or a backslash anywhere: a browser drops
// tabs and line breaks from an address ("/\t/host" is "//host") and reads
// "\" as "/" ("/\host").
func isLocalPath(u string) bool {
	return strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") &&
		!strings.ContainsFunc(u, func(c rune) bool { return c < 0x20 || c == 0x7f || c == '\\' || unicode.IsSpace(c) })
}

// login: the form, and a session for whoever passes it. All of it is
// answered from one set of settings, taken as it begins: a change
// can take effect under it, and its session stays one of the set it was
// checked against (the user, the password's stamp), which the next request
// finds out of date if it is.
func (sv *Server) login(w http.ResponseWriter, r *http.Request) {
	s := sv.wk.Store.Settings()
	errorText, status := "", http.StatusOK
	if r.Method == "POST" {
		// Read whole before the try, which needs the name it is for: a form
		// that isn't has no password checked, so it is no try.
		if !formRead(w, r) {
			return
		}
		// Refused unchecked while the client must wait, even the right
		// password: guessing doesn't go on in the meantime.
		var named *wiki.User // the user the form names, whose password it has
		ok, wait := sv.loginThrottle.Try(sv.wk.Store, sv.clientKey(r), loginAccount(s, r), func() bool {
			var right bool
			named, right = checkLogin(s, r)
			if !right {
				named = nil
			}
			return right && (named == nil || !named.Disabled)
		})
		switch {
		case wait > 0:
			errorText, status = waitMessage(wait), http.StatusTooManyRequests
		case ok:
			user, hash := "", s.PasswordHash
			if named != nil {
				user, hash = named.Name, named.PasswordHash
			}
			sv.setSessionHash(w, r, user, hash)
			next := r.URL.Query().Get("next")
			if !r.URL.Query().Has("next") || !isLocalPath(next) {
				next = "/"
			}
			http.Redirect(w, r, next, http.StatusFound)
			return
		default:
			errorText = "Incorrect password."
			if s.Users != nil {
				errorText = "Incorrect user name or password."
			}
			if named != nil && named.Disabled {
				// Said only to whoever knows the password (the one check
				// of the try said so: a second would tell by its time
				// which names are disabled); still a failure, so it
				// guesses no faster.
				errorText = "Your account is disabled. Ask an admin of this wiki."
				if named.Pending {
					errorText = "Your account waits for an admin of this wiki to approve it."
				}
			}
		}
	}
	sv.page(w, sv.newReq(r), status, "login.html", "Sign in", shell{noActions: true, badgeInForm: true}, &loginView{
		Error: errorText, NextURL: r.URL.Query().Get("next"), Username: r.PostFormValue("username"),
		Signup: sv.wk.Spaces.SignupOn(s), Forgot: sv.wk.Spaces.ResetByMailOn(s)})
}

// loginView: the login form (login.html); the shell says whether it asks
// for a user name.
type loginView struct {
	view
	Error, NextURL, Username string
	Signup                   bool // people may sign up: a link to /signup
	Forgot                   bool // a reset link by mail: a link to /password/forgot
}

// checkLogin: the user the login form names (nil before the naming, or for
// a name that is none) and whether its password is right, theirs or the
// wiki's old one (before the naming): one check whoever is named, disabled or not.
func checkLogin(s *wiki.Settings, r *http.Request) (named *wiki.User, right bool) {
	if s.Users == nil {
		return nil, people.CheckPassword(r.PostFormValue("password"), s.PasswordHash)
	}
	return s.Authenticate(r.PostFormValue("username"), r.PostFormValue("password"))
}

// loginAccount: whose password the login form tries, for the throttle: the
// user it names, as a name is compared, or by their confirmed
// address (Authenticate), so name and address share one count; "?" for
// what is no user's name and an address that is no user's, so made-up
// ones count together; "" for the wiki's old password.
func loginAccount(s *wiki.Settings, r *http.Request) string {
	if s.Users == nil {
		return ""
	}
	typed := r.PostFormValue("username")
	if strings.Contains(typed, "@") {
		if u := s.UserByEmail(typed); u != nil {
			return u.Name
		}
		return "?"
	}
	name := strings.ToLower(strings.TrimSpace(typed))
	if len(name) > 64 || !place.UserNameRE.MatchString(name) {
		return "?"
	}
	return name
}

// logout ends the session, not only this browser's cookie of it: a copy
// of the cookie taken before stops working too (signout.go).
func (sv *Server) logout(w http.ResponseWriter, r *http.Request) {
	if s, ok := sv.readSession(r); ok {
		if err := sv.signOut(s.ID); err != nil {
			fmt.Fprintln(os.Stderr, "Zonewiki: signing out:", err)
		}
	}
	clearSession(w, r)
	http.Redirect(w, r, "/login", http.StatusFound)
}
