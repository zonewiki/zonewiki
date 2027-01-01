// Change password (/password, docs/spec/users.md): whoever is signed in
// sets a new password in the browser, as
// zonewiki user passwd NAME does on the host. It takes the password they have: a session someone else got hold
// of mustn't be enough to take the account over. The new password ends the
// sessions of the old one (signedIn); this one goes on.

package web

import (
	"errors"
	"html/template"
	"net/http"
	"unicode/utf8"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

func (sv *Server) passwordRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /password", sv.passwordPage)
	mux.HandleFunc("POST /password", sv.passwordRoute)
}

// passwordView: the page (password.html).
type passwordView struct {
	view
	BreadcrumbHTML template.HTML
	User           string // whose password it is
	Shared         bool   // a shared account's: not changed here (SharedAccount)
	Done           bool   // it was just changed
	Error          string // why it wasn't
	ShareLinks     bool   // the wiki has share links, for the words on what stays
}

// passwordOwner: whose password the request's is about, as the settings
// in effect have them: the user signed in. ok false: no user is signed in,
// or the user is no longer there. shared: an
// account several people sign in to, whose password isn't changed here.
func (sv *Server) passwordOwner(r *http.Request) (name, hash string, shared, ok bool) {
	u := passwordUser(sv.wk.Store.Settings(), userOf(r).Name)
	if u == nil {
		return "", "", false, false
	}
	return u.Name, u.PasswordHash, u.Shared, true
}

// passwordUser: the user of the settings whose password a session of name
// changes at /password, nil for none (no name, a user removed): the route's 404 and the
// Change password link (mayChangePassword) both ask it.
func passwordUser(s *people.Settings, name string) *people.User {
	return s.Users[name]
}

// sharedPasswordMsg: why a shared account's password isn't changed in the
// browser.
func sharedPasswordMsg(name string) string {
	return name + " is an account several people sign in to: its password is set by whoever runs this wiki, not here."
}

// oldPassword: a change refused, in the words of its form's wrong password,
// as the password it was checked against opens nothing any more.
type oldPassword string

func (e oldPassword) Error() string { return string(e) }

// passwordStill: nil where the password checked (its hash) is name's still
// in the settings file f, else why the change its form asks for isn't made.
// Asked inside the edit, as the form's body takes as long as its sender
// likes: what a new password or a disabling meanwhile locks out changes
// nothing more, and is told no more than a wrong password is (wrong).
// shared: what a shared account is told (made so meanwhile).
func passwordStill(f *settingsfile.File, name, checked, shared, wrong string) error {
	u := f.User(name)
	switch {
	case u == nil:
		return errors.New("there is no user " + name + " any more.")
	case people.Truthy(u.Values["shared"].Value):
		return errors.New(shared)
	}
	return passwordKept(u, checked, wrong)
}

// passwordKept: nil where the user u of the settings file isn't disabled
// (or pending, which counts as it) and has the password whose hash is
// checked still; else wrong.
func passwordKept(u *settingsfile.User, checked, wrong string) error {
	if u.Values["password"].Value != checked || people.Truthy(u.Values["disabled"].Value) || people.Truthy(u.Values["pending"].Value) {
		return oldPassword(wrong)
	}
	return nil
}

// passwordStands: passwordStill for a change that isn't the settings
// file's (a connection's): nil where name can sign in under the settings in
// effect, with the password they have in s, those it was checked under;
// else wrong.
func (sv *Server) passwordStands(s *people.Settings, name, wrong string) error {
	now := sv.wk.Store.Settings()
	if !validGrantUser(now, name) || !access.SameHash(sv.passwordStamp(s, name), sv.passwordStamp(now, name)) {
		return oldPassword(wrong)
	}
	return nil
}

// refusedStatus: the status of a form whose change err refused: a wrong
// password's (403) for one that is no longer the user's (passwordStill).
func refusedStatus(err error) int {
	if errors.As(err, new(oldPassword)) {
		return http.StatusForbidden
	}
	return http.StatusConflict
}

func (sv *Server) showPassword(w http.ResponseWriter, r *http.Request, status int, v *passwordView) {
	v.BreadcrumbHTML = sv.breadcrumb(sv.newReq(r), sv.settingsCrumb(sv.newReq(r), "Password"), "", false, "", "")
	v.ShareLinks = sv.wk.Store.Cfg.ShareLinks
	title := "Change the password"
	if v.User != "" {
		title = "Change your password"
	}
	sv.page(w, sv.newReq(r), status, "password.html", title, shell{settings: "password"}, v)
}

// passwordPage: GET /password. ?done says it was changed (a link can make
// the page say only that).
func (sv *Server) passwordPage(w http.ResponseWriter, r *http.Request) {
	name, _, shared, ok := sv.passwordOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	sv.showPassword(w, r, http.StatusOK, &passwordView{User: name, Shared: shared, Done: !shared && r.URL.Query().Has("done")})
}

// passwordRoute: POST /password: the password they have (current), the new
// one twice (password, again). A wrong current one counts against the
// client like a wrong login, so the page guesses a password no faster than
// the login page does.
func (sv *Server) passwordRoute(w http.ResponseWriter, r *http.Request) {
	name, old, shared, ok := sv.passwordOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := &passwordView{User: name, Shared: shared}
	if shared {
		// Before the password is looked at: nothing here tells a guess
		// from the right one, and nothing counts against the client.
		v.Error = sharedPasswordMsg(name)
		sv.showPassword(w, r, http.StatusForbidden, v)
		return
	}
	if !formRead(w, r) {
		return
	}
	right, wait := sv.loginThrottle.Try(sv.wk.Store, sv.clientKey(r), name, func() bool {
		return people.CheckPassword(r.PostFormValue("current"), old)
	})
	if wait > 0 {
		v.Error = waitMessage(wait)
		sv.showPassword(w, r, http.StatusTooManyRequests, v)
		return
	}
	password := r.PostFormValue("password")
	switch {
	case !right:
		v.Error = "Incorrect password: nothing was changed."
	case utf8.RuneCountInString(password) < people.PasswordMin:
		v.Error = "Choose a password of at least 8 characters."
	case password != r.PostFormValue("again"):
		v.Error = "The new passwords differ."
	}
	if v.Error != "" {
		sv.showPassword(w, r, http.StatusForbidden, v)
		return
	}
	hash := people.HashPassword(password)
	err := sv.wk.Spaces.ChangeSettings(name, func(f *settingsfile.File) error {
		if name == "" {
			return errors.New("no user is signed in: sign in again.")
		}
		if err := passwordStill(f, name, old, sharedPasswordMsg(name), "Incorrect password: nothing was changed."); err != nil {
			return err
		}
		f.Set(name, "password", hash)
		return nil
	})
	if err == nil {
		err = sv.wk.Spaces.TookEffect(name, "password", func(now *people.User) bool { return now != nil && now.PasswordHash == hash })
	}
	if err != nil {
		v.Error = sv.withoutDataPath(err)
		sv.showPassword(w, r, refusedStatus(err), v)
		return
	}
	// This session goes on, as the same one (its id kept: signing out still
	// ends it everywhere), now holding the new password's stamp.
	if s, ok := sv.readSession(r); ok {
		s.Pw = sv.stampOf(hash)
		sv.writeSession(w, r, s)
	}
	http.Redirect(w, r, "/password?done", http.StatusSeeOther)
}
