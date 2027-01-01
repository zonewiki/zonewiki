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

// setupExempt: what answers while Zonewiki waits for its first user: the
// page itself, the healthcheck, the browser code it needs and sign-out. Not
// /login, /mcp, OAuth or an assistant's files: there is no one to sign in,
// and no token or grant works before the naming.
func setupExempt(r *http.Request) bool {
	switch p := r.URL.Path; {
	case p == "/setup", p == "/api/health", p == "/logout":
		return true
	case strings.HasPrefix(p, "/public/"):
		return r.Method == "GET" || r.Method == "HEAD"
	}
	return false
}

// setupView: the first-run page (setup.html); Refused: why the wiki can't
// be named here, said in place of the form. Asks: the form asks who the wiki
// is for (spaces.WhoForAsked); For: the answer sent (setupAnswer), kept on a
// form that comes back, chosen or, where it asks no more, hidden, so that the
// next send is refused for it aloud, never taken for one without an answer;
// ForError: what is wrong with it, said at the question.
type setupView struct {
	view
	Username, Error, Refused string
	Asks                     bool
	For, ForError            string
}

// setupRoute: GET /setup shows the form, POST /setup names the wiki: its
// first user, an admin. Only while the wiki has no users.
func (sv *Server) setupRoute(w http.ResponseWriter, r *http.Request) {
	if sv.wk.Store.Settings().Users != nil {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	v := &setupView{}
	if r.Method == http.MethodPost {
		if sv.setupSent(w, r, v) {
			return
		}
	} else {
		v.Refused = sv.setupRefused()
	}
	v.Asks = v.Refused == "" && sv.wk.Spaces.WhoForAsked() == nil
	if !v.Asks && v.ForError != "" {
		v.Error, v.For = v.ForError, "" // no question to say it at; told, they may send without
	}
	status := http.StatusOK
	if v.Error != "" || v.ForError != "" || v.Refused != "" {
		status = http.StatusBadRequest
	}
	sv.page(w, sv.newReq(r), status, "setup.html", "Set a login", shell{noActions: true}, v)
}

// setupSent: the form sent: its fields checked, then the wiki named
// (setLogin); done: the answer is sent, else v says what is wrong.
func (sv *Server) setupSent(w http.ResponseWriter, r *http.Request, v *setupView) (done bool) {
	name := strings.ToLower(strings.TrimSpace(r.PostFormValue("username")))
	password := r.PostFormValue("password")
	v.Username = name
	answer, known := setupAnswer(r.PostFormValue("for"))
	if known {
		v.For = r.PostFormValue("for")
	}
	if v.Error = setupFormError(r, name, password); v.Error != "" {
		return false
	}
	if err := sv.wk.Spaces.NamingRefused(); err != nil {
		v.Error = setupRefusalSaid(err.Error())
		return false
	}
	if answer == spaces.NotSaid {
		why := sv.wk.Spaces.WhoForAsked()
		if !known || why == nil {
			v.ForError = "Choose who this wiki is for."
			return false
		}
		oplog.Logf("who the wiki is for isn't asked (/setup): %v", why)
	}
	return sv.setLogin(w, r, v, name, password, answer)
}

// setupAnswer: the form's answer to who the wiki is for, as spaces takes it;
// known: it is one the form sends, or none. Whether one is needed or can be
// kept isn't asked here: one sent is always handed on, never dropped.
func setupAnswer(sent string) (answer spaces.WhoFor, known bool) {
	switch sent {
	case "me":
		return spaces.JustMe, true
	case "others":
		return spaces.MeAndOthers, true
	}
	return spaces.NotSaid, sent == ""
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
// the naming may not read what the refusal names (a user's name, a folder,
// a server path in git's error).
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
// answer is sent, else v says why it wasn't. A file changed between its
// read and its write (another form at once, a host's edit) is read once
// more: then its first user, if it has one now, sends this one
// to sign in; an error the second time is said on the form
// (setupErrorSaid). The user must be in effect after, with this password
// (TookEffect): a reload that took the file first and refused it (the
// naming), or a host's save over it, leaves none, and the form says why
// (setupNotInEffect), with no session. An answer that can't be kept
// (spaces.AnswerNotKept) is said at once, not tried again: that it isn't
// kept is logged, and a second try could keep it after all.
func (sv *Server) setLogin(w http.ResponseWriter, r *http.Request, v *setupView, name, password string, answer spaces.WhoFor) (done bool) {
	hash := people.HashPassword(password)
	edit := firstLogin(name, hash)
	before := sv.wk.Store.SettingsError()
	err := sv.wk.Spaces.NameWikiFor(name, answer, edit)
	var refused *spaces.SettingsRefused
	if err != nil && !errors.Is(err, errHasLogin) && !errors.As(err, &refused) && !spaces.AnswerNotKept(err) {
		err = sv.wk.Spaces.NameWikiFor(name, answer, firstLoginAgain(err, name, hash, edit))
	}
	switch {
	case spaces.AnswerNotKept(err):
		v.ForError = err.Error() // for whoever is at the form; why is logged
		return false
	case errors.Is(err, errHasLogin):
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return true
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
	sv.warnMainSpace()
	sv.setSessionHash(w, r, name, hash)
	http.Redirect(w, r, "/", http.StatusSeeOther)
	return true
}

// firstLogin: the change of the settings file that names the wiki: its
// first user, an admin, with the password's hash. errHasLogin where the
// file names a user already. It takes no line out: one the settings refuse,
// such as a password a host wrote into the file, refuses the naming too.
func firstLogin(name, hash string) func(f *settingsfile.File) error {
	return func(f *settingsfile.File) error {
		if len(f.Users) > 0 {
			return errHasLogin
		}
		f.Set(name, "password", hash)
		f.Set(name, "role", people.RoleAdmin) // the first user manages the others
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

// errHasLogin: the settings file names a user already (setLogin).
var errHasLogin = errors.New("the wiki has a login already")

// setupErrorSaid: what the form says of an error of the naming that isn't
// one of its own (setLogin), to someone not signed in, so no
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
