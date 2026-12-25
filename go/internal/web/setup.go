// The first-run page (docs/spec/security.md, First run): a wiki without
// users shows and changes nothing until someone names it, in the browser.
// On a NAS the container is up and on the LAN before anyone has run a
// command; the page is what its owner meets first, instead of an open wiki
// they never notice. The first user, the admin, goes into the settings
// file as zonewiki user add would write it.

package web

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"unicode/utf8"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/spaces"
	"zonewiki/internal/wiki"
)

// needsSetup: the wiki has no users in effect, so nothing but the first-run
// page answers (setupExempt) until someone names it, wherever the request
// comes from: localhost, a proxy, the network alike, since Zonewiki can't
// tell which reach it. An old no-login line changes nothing.
func needsSetup(s *wiki.Settings) bool {
	return s.Users == nil
}

// setupFirstMsg: what anything but a page view is told while Zonewiki waits
// for its first user.
const setupFirstMsg = "This wiki has no users yet: open it in a browser and choose a user name and password on its setup page, " +
	"or on the host: zonewiki user add NAME."

// setupExempt: what answers while Zonewiki waits for its first user (s):
// the page itself, the healthcheck, the browser code it needs, sign-out,
// and the login where the wiki has its own password, which whoever names
// it signs in with first (setupRoute). Not /mcp, OAuth or an assistant's
// files: no token or grant works before the naming.
func setupExempt(r *http.Request, s *wiki.Settings) bool {
	switch p := r.URL.Path; {
	case p == "/setup", p == "/api/health", p == "/logout":
		return true
	case p == "/login":
		return s.PasswordHash != ""
	case strings.HasPrefix(p, "/public/"):
		return r.Method == "GET" || r.Method == "HEAD"
	}
	return false
}

// setupView: the first-run page (setup.html); Refused: why the wiki can't
// be named here, said in place of the form.
type setupView struct {
	view
	Username, Error, Refused string
}

// setupRoute: GET /setup shows the form, POST /setup names the wiki: its
// first user, an admin. Only while the wiki has no users. A wiki with its own
// password (no users) asks for it first: whoever names it has signed in
// with it (/login, then back here). Decided by the users and the session,
// not by whether the wiki has a login, so a wiki with a password isn't
// sent home from here and back again. Asked of one set of settings, as it
// begins: a change may take effect under it.
func (sv *Server) setupRoute(w http.ResponseWriter, r *http.Request) {
	s := sv.wk.Store.Settings()
	if s.Users != nil {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	if s.PasswordHash != "" {
		if user, ok, _, err := sv.signedIn(s, r); err != nil {
			sessionUntold(w)
			return
		} else if !ok || user != "" {
			http.Redirect(w, r, "/login?next=/setup", http.StatusFound)
			return
		}
	}
	v := &setupView{}
	if r.Method == http.MethodPost {
		name := strings.ToLower(strings.TrimSpace(r.PostFormValue("username")))
		password := r.PostFormValue("password")
		v.Username = name
		if v.Error = setupFormError(r, name, password); v.Error == "" {
			if err := sv.wk.Spaces.NamingRefused(); err != nil {
				v.Error = setupRefusalSaid(err.Error())
			} else if sv.setLogin(w, r, v, name, password) {
				return
			}
		}
	} else {
		v.Refused = sv.setupRefused()
	}
	status := http.StatusOK
	if v.Error != "" || v.Refused != "" {
		status = http.StatusBadRequest
	}
	sv.page(w, sv.newReq(r), status, "setup.html", "Set a login", shell{noActions: true}, v)
}

// setupRefused: why the wiki can't be named in the browser now, "" when it
// can: what every naming asks (NamingRefused), or a change of the
// settings file not taken (its error), such as a naming a reload refused,
// which left the file naming users while none are in effect; the form
// would only meet it again. Said as setupRefusalSaid and
// settingsErrorSaid do, the detail in the log.
func (sv *Server) setupRefused() string {
	if err := sv.wk.Spaces.NamingRefused(); err != nil {
		return setupRefusalSaid(err.Error())
	}
	if msg := sv.wk.Store.SettingsError(); msg != "" {
		oplog.Logf("the wiki can't be named in the browser (/setup): %s", msg)
		return settingsErrorSaid()
	}
	return ""
}

// setupRefusalSaid: what /setup says of a refusal of the naming (the
// detail, logged): a fixed sentence, for whoever reaches the page before
// the naming, signed in or not, may not read what the refusal names (a
// user's name, a folder, a server path in git's error).
func setupRefusalSaid(detail string) string {
	oplog.Logf("the wiki can't be named in the browser (/setup): %s", detail)
	return "This wiki can't be named in the browser now: the server's log says why (./run.sh logs)."
}

// setupFormError: what is wrong with the name and password the setup form
// sent, "" for nothing.
func setupFormError(r *http.Request, name, password string) string {
	switch {
	case name == "":
		return "Choose a user name: you are the wiki's first user, and its admin."
	case !place.UserNameRE.MatchString(name):
		return "A user name has lowercase letters, digits and hyphens (alice, mary-ann)."
	case people.NewUserNameRefused(name):
		return people.ReservedNameMsg(name).String()
	case utf8.RuneCountInString(password) < people.PasswordMin:
		return "Choose a password of at least 8 characters."
	case password != r.PostFormValue("again"):
		return "The passwords differ."
	}
	return ""
}

// setLogin: the wiki named with the setup form's first user; done: the
// answer is sent, else v says why it wasn't. The settings file's own
// password, where it has one, is the one the request's session signed in
// with (firstLogin), whatever the settings in effect say. A file changed
// between its read and its write (another form at once, a host's edit) is
// read once more: then its first user, if it has one now, sends this one
// to sign in; an error the second time is said on the form
// (setupErrorSaid). The user must be in effect after, with this password
// (TookEffect): a reload that took the file first and refused it (the
// naming), or a host's save over it, leaves none, and the form says why
// (setupNotInEffect), with no session.
func (sv *Server) setLogin(w http.ResponseWriter, r *http.Request, v *setupView, name, password string) (done bool) {
	hash := people.HashPassword(password)
	sess, signed := sv.readSession(r)
	var untold error // whether that session was signed out can't be said
	signedInWith := func(wikiHash string) (ok bool) {
		if signed && sess.User == "" {
			ok, _, untold = sv.sessionHolds(sess, sv.stampOf(wikiHash))
		}
		return ok
	}
	edit := firstLogin(name, hash, signedInWith)
	before := sv.wk.Store.SettingsError()
	err := sv.wk.Spaces.ChangeSettings(name, edit)
	var refused *spaces.SettingsRefused
	if err != nil && !errors.Is(err, errHasLogin) && !errors.Is(err, errSignInFirst) && !errors.As(err, &refused) {
		err = sv.wk.Spaces.ChangeSettings(name, firstLoginAgain(err, name, hash, edit))
	}
	switch {
	case errors.Is(err, errHasLogin):
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return true
	case errors.Is(err, errSignInFirst) && untold != nil:
		sessionUntold(w)
		return true
	case errors.Is(err, errSignInFirst):
		v.Error = "This wiki has a password: sign in with it first (Sign in, then come back here)."
		return false
	case errors.As(err, &refused):
		v.Error = setupRefusalSaid(refused.Error()) // taken back (a wiki that can't be named: nameAtReload)
		return false
	case err != nil:
		oplog.Logf("the wiki couldn't be named in the browser (/setup): %v", err)
		v.Error = setupErrorSaid(err)
		return false
	}
	if sv.wk.Spaces.TookEffect(name, "naming", func(now *people.User) bool { return now != nil && now.PasswordHash == hash }) != nil {
		v.Error = setupNotInEffect(before, sv.wk.Store.SettingsError())
		return false
	}
	oplog.Logf("the wiki was named in the browser (/setup): %s, from %s", name, sv.clientKey(r))
	sv.setSessionHash(w, r, name, hash)
	http.Redirect(w, r, "/", http.StatusSeeOther)
	return true
}

// firstLogin: the change of the settings file that names the wiki: its
// first user, an admin, with the password's hash, and the wiki's own
// password and old token lines gone (each user has their own). errHasLogin where
// the file names a user already; errSignInFirst where it has the wiki's
// password and signedInWith says the request didn't sign in with it.
func firstLogin(name, hash string, signedInWith func(wikiHash string) bool) func(f *settingsfile.File) error {
	return func(f *settingsfile.File) error {
		if len(f.Users) > 0 {
			return errHasLogin
		}
		if pw, ok := f.Top["password"]; ok && !signedInWith(pw.Value) {
			return errSignInFirst
		}
		f.Set(name, "password", hash)
		f.Set(name, "role", people.RoleAdmin) // the first user manages the others
		for _, key := range people.WikisOwnKeys {
			f.Unset("", key)
		}
		return nil
	}
}

// firstLoginAgain: firstLogin's edit once more, after the first try's
// error first: where the file holds this form's own change already (the
// first try failed after its write), not again, first instead.
func firstLoginAgain(first error, name, hash string, edit func(f *settingsfile.File) error) func(f *settingsfile.File) error {
	return func(f *settingsfile.File) error {
		if u := f.User(name); u != nil && u.Values["password"].Value == hash {
			return first
		}
		return edit(f)
	}
}

var (
	// errHasLogin: the settings file names a user already (setupRoute).
	errHasLogin = errors.New("the wiki has a login already")
	// errSignInFirst: the settings file has the wiki's password, and the
	// request didn't sign in with it (setupRoute).
	errSignInFirst = errors.New("the wiki has a password: sign in with it first")
)

// setupErrorSaid: what the form says of an error of the naming that isn't
// one of its own (setLogin), to someone who may not be signed in, so no
// error's detail (the log has it): a refusal of the settings ("not
// changed: ", such as a value in the file they refuse, which may name
// users, groups and addresses) as /api/health says a settings error
// (settingsErrorSaid); any other, such as a disk's, which names the
// server's paths, as a fixed sentence. What the form itself checks is
// said before (setupFormError).
func setupErrorSaid(err error) string {
	var path *fs.PathError
	var link *os.LinkError
	var sys *os.SyscallError
	if strings.HasPrefix(err.Error(), "not changed: ") && !errors.As(err, &path) && !errors.As(err, &link) && !errors.As(err, &sys) {
		return settingsErrorSaid()
	}
	return "The settings file couldn't be read or written, so the wiki may not be named; the server's log says why."
}

// setupNotInEffect: what the form says when the naming was written but
// its user isn't in effect: that the settings file has an error where
// this change recorded one (it differs from before, the one read before
// the change), the error itself in the log (settingsErrorSaid), else to
// send the form again; never one from before this request.
func setupNotInEffect(before, now string) string {
	if now != "" && now != before {
		oplog.Logf("the wiki couldn't be named in the browser (/setup): %s", now)
		return settingsErrorSaid()
	}
	return "The settings changed meanwhile, and you aren't in effect: send the form again."
}
