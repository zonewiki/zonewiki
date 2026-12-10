// The first-run page (docs/spec/security.md, First run): a wiki other
// devices can reach, with no login yet, shows and changes nothing until
// someone names it, in the browser. On a NAS the container is up and on the
// LAN before anyone has run a command; the page is what its owner meets
// first, instead of an open wiki they never notice. The first user, the
// admin, goes into the settings file as zonewiki user add would write it.
//
// The same form sets a login on purpose (Set a login in the menu): a wiki
// on localhost alone needs none, and whoever opens it may give it one.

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
	"zonewiki/internal/wiki"
)

// needsSetup: other devices reach Zonewiki (ZONE_ALLOW_REMOTE, names in hosts,
// a port compose published beyond localhost, Zonewiki started by hand on an
// address beyond loopback, as --addr 0.0.0.0:5080, or on a Unix socket, which
// is for a reverse proxy: Config.Published), or r came through a proxy
// (proxied; r is nil at start), it has no login, and that isn't on purpose
// (no-login = yes). On localhost alone Zonewiki needs no login, as ever.
func (sv *Server) needsSetup(s *wiki.Settings, r *http.Request) bool {
	return !s.AuthOn() && !s.NoLogin && (sv.reachable(s) || r != nil && proxied(r))
}

// proxied: r names a reverse proxy (proxyHeaders, any X-Forwarded-*, even
// empty, in any case): a proxy on this machine that hands on anyone's
// request as Host: localhost makes a wiki on localhost alone everyone's.
// Present at all counts: the proxy's sign, not its value.
func proxied(r *http.Request) bool {
	for name := range r.Header {
		name = strings.ToLower(name)
		if proxyHeaders[name] || strings.HasPrefix(name, "x-forwarded-") {
			return true
		}
	}
	return false
}

// proxyHeaders: the headers, lower case, besides X-Forwarded-*, that a
// proxy, a tunnel or a CDN adds: the standard ones (Forwarded, Via) and
// nginx's, Cloudflare's and Akamai's client address.
var proxyHeaders = map[string]bool{
	"forwarded": true, "via": true, "x-real-ip": true, "cf-connecting-ip": true, "true-client-ip": true,
}

// reachable: other devices reach Zonewiki, as its settings and its start
// say (needsSetup's ways but a proxied request).
func (sv *Server) reachable(s *wiki.Settings) bool {
	return sv.wk.Cfg.AllowRemote || sv.wk.Cfg.Published || len(s.Hosts) > 0
}

// maySetLogin: the form answers: the wiki has no login, and either waits
// for one (needsSetup) or is on localhost alone, where whoever opens it
// reads and changes everything anyway and now may give it a login. Not a
// wiki open to the network on purpose (no-login = yes): there anyone on
// the network would lock everyone else out; its login is set on the host.
func (sv *Server) maySetLogin(s *wiki.Settings) bool {
	return !s.AuthOn() && (!sv.reachable(s) || !s.NoLogin)
}

// setLoginHref: where the menu's Set a login leads in a wiki without a
// login: the form, or where it doesn't answer the manual's section on
// setting one on the host; "" with a login.
func (sv *Server) setLoginHref() string {
	s := sv.wk.Settings()
	switch {
	case s.AuthOn():
		return ""
	case sv.maySetLogin(s):
		return "/setup"
	}
	return "/help/self-hosting#setting-a-login"
}

// setupFirstMsg: what anything but a page view is told while Zonewiki waits
// for its first login.
const setupFirstMsg = "This wiki has no login yet: open it in a browser and set a password first."

// setupExempt: what answers while Zonewiki waits for its first login: the
// page itself, the browser code it needs, the healthcheck, and /mcp, which
// has a token of its own or is off.
func setupExempt(r *http.Request) bool {
	switch p := r.URL.Path; {
	case p == "/setup", p == "/api/health", p == "/mcp":
		return true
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
// first user, an admin. Only while the wiki has no users, and not where it
// runs without a login on purpose (no-login = yes, until that goes): there
// anyone who reaches it would lock everyone else out. A wiki with its own
// password (no users) asks for it first: whoever names it has signed in
// with it (/login, then back here). Decided by the users and the session,
// not by whether the wiki has a login, so a wiki with a password isn't
// sent home from here and back again. Asked of one set of settings, as it
// begins: the route isn't counted as running (checks).
func (sv *Server) setupRoute(w http.ResponseWriter, r *http.Request) {
	s := sv.wk.Settings()
	if s.Users != nil || s.NoLogin {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	if user, ok, _ := sv.signedIn(s, r); s.PasswordHash != "" && (!ok || user != "") {
		http.Redirect(w, r, "/login?next=/setup", http.StatusFound)
		return
	}
	v := &setupView{}
	if r.Method == http.MethodPost {
		name := strings.ToLower(strings.TrimSpace(r.PostFormValue("username")))
		password := r.PostFormValue("password")
		v.Username = name
		if v.Error = setupFormError(r, name, password); v.Error == "" {
			if err := sv.wk.NamingRefused(); err != nil {
				v.Error = err.Error()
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
// would only meet it again.
func (sv *Server) setupRefused() string {
	if err := sv.wk.NamingRefused(); err != nil {
		return err.Error()
	}
	return sv.wk.SettingsError()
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
// (setupErrorSaid). The user must be in effect after: a reload that took
// the file first and refused it (the naming) leaves none, and the form
// says why (setupNotInEffect), with no session.
func (sv *Server) setLogin(w http.ResponseWriter, r *http.Request, v *setupView, name, password string) (done bool) {
	hash := people.HashPassword(password)
	sess, signed := sv.readSession(r)
	signedInWith := func(wikiHash string) bool {
		ok, _ := sv.sessionHolds(sess, sv.stampOf(wikiHash))
		return signed && sess.User == "" && ok
	}
	edit := firstLogin(name, hash, signedInWith)
	before := sv.wk.SettingsError()
	err := sv.wk.ChangeSettings(name, edit)
	var refused *wiki.SettingsRefused
	if err != nil && !errors.Is(err, errHasLogin) && !errors.Is(err, errSignInFirst) && !errors.As(err, &refused) {
		err = sv.wk.ChangeSettings(name, firstLoginAgain(err, name, hash, edit))
	}
	switch {
	case errors.Is(err, errHasLogin):
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return true
	case errors.Is(err, errSignInFirst):
		v.Error = "This wiki has a password: sign in with it first (Sign in, then come back here)."
		return false
	case errors.As(err, &refused):
		v.Error = refused.Error() // taken back (a wiki that can't be named: nameAtReload): the form says why
		return false
	case err != nil:
		oplog.Logf("the wiki couldn't be named in the browser (/setup): %v", err)
		v.Error = setupErrorSaid(err)
		return false
	}
	if sv.wk.LatestSettings().Users[name] == nil {
		v.Error = setupNotInEffect(before, sv.wk.SettingsError())
		return false
	}
	oplog.Logf("the wiki was named in the browser (/setup): %s, from %s", name, sv.clientKey(r))
	sv.setSessionHash(w, r, name, hash)
	http.Redirect(w, r, "/", http.StatusSeeOther)
	return true
}

// firstLogin: the change of the settings file that names the wiki: its
// first user, an admin, with the password's hash, and the wiki's own
// password and tokens gone (each user has their own). errHasLogin where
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
// one of its own (setLogin): a refusal of the settings ("not changed: ",
// such as a value they refuse, or the file changed twice meanwhile) as it
// is; any other, such as a disk's, which names the server's paths to
// someone who may not be signed in, as a fixed sentence (the log has it).
func setupErrorSaid(err error) string {
	var path *fs.PathError
	var link *os.LinkError
	var sys *os.SyscallError
	if strings.HasPrefix(err.Error(), "not changed: ") && !errors.As(err, &path) && !errors.As(err, &link) && !errors.As(err, &sys) {
		return err.Error()
	}
	return "The settings file couldn't be read or written, so the wiki isn't named; the server's log says why."
}

// setupNotInEffect: what the form says when the naming was written but
// its user isn't in effect: the settings error now where this change
// recorded it (it differs from before, the one read before the change),
// else to send the form again; never one from before this request.
func setupNotInEffect(before, now string) string {
	if now != "" && now != before {
		return now
	}
	return "The settings changed meanwhile, and you aren't in effect: send the form again."
}
