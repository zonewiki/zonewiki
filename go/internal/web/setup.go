// The first-run page (docs/spec/security.md, First run): a wiki other
// devices can reach, with no login yet, shows and changes nothing until
// someone sets one, in the browser. On a NAS the container is up and on the
// LAN before anyone has run a command; the page is what its owner meets
// first, instead of an open wiki they never notice. The login goes into the
// settings file as zonewiki config passwd (one password) or zonewiki user
// add (a first user, the admin) would write it.
//
// The same form sets a login on purpose (Set a login in the menu): a wiki
// on localhost alone needs none, and whoever opens it may give it one
// (maySetLogin).

package web

import (
	"errors"
	"net/http"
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

// setupView: the first-run page (setup.html).
type setupView struct {
	view
	Username, Error string
	Restart         string // the first user is saved, and taken at Zonewiki's next start (UsersAwaitStart): this, not the form
	ConfigName      string
	Asked           bool // Zonewiki waits for a login (needsSetup); false: set on purpose, from the menu
	HasToken        bool // the wiki has an MCP token, which a first user ends
}

// setupRoute: GET /setup shows the form, POST /setup sets the login: a
// password for the wiki, or with a name the first user, an admin. Only
// while Zonewiki has none (the settings file is checked again as it is
// written: of two people sending the form at once, one sets the login,
// the other is told to sign in), and only where it may be set in the
// browser (maySetLogin). Asked of one set of settings, as it begins: the
// route isn't counted as running (checks).
func (sv *Server) setupRoute(w http.ResponseWriter, r *http.Request) {
	s := sv.wk.Settings()
	if !sv.maySetLogin(s) {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	v := &setupView{ConfigName: people.ConfigName(), Asked: sv.needsSetup(s, r), HasToken: s.MCPToken != "" || s.MCPReadToken != ""}
	if sv.wk.UsersAwaitStart() {
		v.Restart = "Saved: " + sv.wk.SettingsError()
	} else if r.Method == http.MethodPost {
		name := strings.ToLower(strings.TrimSpace(r.PostFormValue("username")))
		password := r.PostFormValue("password")
		v.Username = name
		if v.Error = setupFormError(r, name, password); v.Error == "" && sv.setLogin(w, r, v, name, password) {
			return
		}
	}
	status := http.StatusOK
	if v.Error != "" {
		status = http.StatusBadRequest
	}
	title := "Set a password"
	if !v.Asked {
		title = "Set a login"
	}
	sv.page(w, sv.newReq(r), status, "setup.html", title, shell{noActions: true}, v)
}

// setupFormError: what is wrong with the name and password the setup form
// sent, "" for nothing.
func setupFormError(r *http.Request, name, password string) string {
	switch {
	case name != "" && !place.UserNameRE.MatchString(name):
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

// setLogin: the login of the setup form set, a password for the wiki or
// with a name the first user; done: the answer is sent, else v says why it
// wasn't set.
func (sv *Server) setLogin(w http.ResponseWriter, r *http.Request, v *setupView, name, password string) (done bool) {
	hash := people.HashPassword(password)
	// The first user is in the main space from the moment they are
	// one: its first list is written before the settings name them
	// (without users the file is asked nothing).
	if name != "" {
		if err := sv.wk.WriteMainSpace(""); err != nil {
			serverError(w, r, err)
			return true
		}
	}
	err := sv.wk.ChangeSettings(name, firstLogin(name, hash))
	if errors.Is(err, errHasLogin) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return true
	}
	var refused *wiki.SettingsRefused
	if errors.As(err, &refused) && refused.AtStart() {
		v.Restart = "Saved: " + sv.wk.SettingsError() // kept for the next start
		return false
	} else if errors.As(err, &refused) {
		v.Error = refused.Error() // taken back: the form says why
		return false
	}
	if err != nil {
		serverError(w, r, err)
		return true
	}
	oplog.Logf("the wiki's login was set in the browser (/setup), from %s", sv.clientKey(r))
	sv.setSessionHash(w, r, name, hash)
	http.Redirect(w, r, "/", http.StatusSeeOther)
	return true
}

// firstLogin: the change of the settings that sets the first login, a
// password of the wiki (name "") or the first user, an admin, with the
// password's hash; errHasLogin where a login is set already.
func firstLogin(name, hash string) func(f *settingsfile.File) error {
	return func(f *settingsfile.File) error {
		if _, ok := f.Top["password"]; ok || len(f.Users) > 0 {
			return errHasLogin
		}
		if name == "" {
			f.Set("", "password", hash)
			return nil
		}
		f.Set(name, "password", hash)
		f.Set(name, "role", people.RoleAdmin) // the first user manages the others
		f.Unset("", "mcp-token")              // with users each has their own
		f.Unset("", "mcp-read-token")
		return nil
	}
}

// errHasLogin: the settings file has a login already (setupRoute).
var errHasLogin = errors.New("the wiki has a login already")
