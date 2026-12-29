// Settings, Notifications (/notifications, docs/spec/users.md,
// Notifications): a user's mail address, and what Zonewiki mails them
// (MailKinds in users.go: about their tasks, each morning), all of it in
// one place, for a viewer as for anyone. The address: a
// user sets and removes their own in the browser, with their password
// again, as their password and token are changed (password.go,
// assistant.go); an admin sets anyone's on the Users tab. No mail goes to
// an address until its owner confirmed it: an address set in the browser
// is kept as email-pending in the settings file, Zonewiki mails it one link,
// and the link, opened by that user signed in and its button pressed,
// makes it their email, the address every mail asks for (mails in
// news's notify.go). An address set on the host (zonewiki user email, the file
// by hand) or by sign-up is confirmed as it is.
//
// The link holds nothing to keep: when it ends, and a MAC over the user,
// the address and that time (sign, the session key). It is good for the
// address it was sent to alone, and once: confirming takes the pending
// address away.

package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// How long a confirmation link works.
const confirmLifetime = 24 * time.Hour

// Confirmation links a wiki mails, at most, whoever asks: a text Zonewiki
// fixes, to an address a person chose, is still a mail to a stranger.
const (
	confirmsPerUserDay  = 3
	confirmsPerWikiHour = 10
)

func (sv *Server) emailRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /notifications", sv.emailPage)
	mux.HandleFunc("POST /notifications", sv.mailChoicesRoute)
	mux.HandleFunc("POST /email", sv.emailRoute)
	mux.HandleFunc("POST /email/resend", sv.emailResendRoute)
	mux.HandleFunc("GET /email/confirm/{token}", sv.emailConfirmRoute)
	mux.HandleFunc("POST /email/confirm/{token}", sv.emailConfirmRoute)
	mux.HandleFunc("POST /admin/users/{name}/email", sv.adminOnly(sv.userEmailRoute))
}

// emailView: the page (email.html).
type emailView struct {
	view
	BreadcrumbHTML template.HTML
	User           string
	Shared         bool   // a shared account's: not set here (SharedAccount)
	Email          string // the confirmed address, "" none
	Pending        string // the address waiting for its owner's confirmation
	Done, Error    string
	Typed          string // the address a refused change was sent with, kept in its field
	// Required: why the address is asked for, where the wiki requires one
	// and the user has none confirmed (require-email, NeedsEmail); "": not.
	Required string
	// The confirmation page (/email/confirm/…): Confirm is the address the
	// link is for; Dead: the link doesn't work for who is signed in.
	Confirm string
	Dead    bool
	// Mail me when: the kinds of mail the user can have (MailChoices), each
	// with whether it is on; none: the page has the address alone.
	// Viewer: theirs is the morning's mail of the pages they watch.
	Choices []mailChoice
	Viewer  bool
}

// mailChoice: a kind of mail on the page, a box.
type mailChoice struct {
	Kind string
	On   bool
}

// Has: the page offers the kind of mail (a template's question).
func (v *emailView) Has(kind string) *mailChoice {
	for i := range v.Choices {
		if v.Choices[i].Kind == kind {
			return &v.Choices[i]
		}
	}
	return nil
}

// emailOwner: whose address the request is about, as the settings in effect
// have them. ok false: there is nobody to mail (a visitor, an asker
// of no name, a user no longer there) or no mail to send.
func (sv *Server) emailOwner(r *http.Request) (s *wiki.Settings, u *wiki.User, ok bool) {
	s = sv.wk.Store.Settings()
	if !sv.wk.Store.Cfg.Mail.On() {
		return s, nil, false
	}
	u = s.Users[userOf(r).Name]
	return s, u, u != nil
}

// hasMailTab: the settings pages have a Notifications tab for who asks: a
// user of a wiki that sends mail.
func (sv *Server) hasMailTab(rq *shared.Req) bool {
	return sv.wk.Store.Cfg.Mail.On() && sv.wk.Store.Settings().Users[rq.User.Name] != nil
}

func sharedEmailMsg(name string) string {
	return name + " is an account several people sign in to: its mail address is set by whoever runs this wiki, not here."
}

func (sv *Server) showEmail(w http.ResponseWriter, r *http.Request, status int, u *wiki.User, done, refused string) {
	rq := sv.newReq(r)
	// As the settings in effect have them, a change this request made
	// with them.
	s := sv.wk.Store.Settings()
	if now := s.Users[u.Name]; now != nil {
		u = now
	}
	v := &emailView{User: u.Name, Shared: u.Shared, Email: u.Email, Pending: u.EmailPending, Done: done, Error: refused,
		Viewer:         s.MayViewerDigest(u.Name),
		BreadcrumbHTML: sv.breadcrumb(rq, sv.settingsCrumb(rq, "Notifications"), "", false, "", "")}
	if refused != "" {
		v.Typed = r.PostFormValue("email")
	}
	if sv.wk.Store.NeedsEmail(s, u) {
		v.Required = wiki.MsgEmailRequired.With().String()
	}
	on := sv.wk.Shared.WatchesOf(u.Name).Mail
	if sent, ok := r.PostForm["mail"]; ok { // refused: the boxes as they were sent
		on = sent
	}
	for _, kind := range s.MailChoices(u.Name) {
		v.Choices = append(v.Choices, mailChoice{kind, slices.Contains(on, kind)})
	}
	sv.page(w, rq, status, "email.html", "Notifications", shell{settings: "notifications"}, v)
}

// notificationsHref: the page, where the address routes come back to.
const notificationsHref = "/notifications"

// emailDone: what ?done= says the change before did, from a fixed set (a
// link can't make the page say anything else).
var emailDone = map[string]string{
	"sent":      "Check your mail: Zonewiki sent a link to confirm the address.",
	"unsent":    "The address is kept, but Zonewiki sent no link: too many were sent lately. Send the link again later.",
	"failed":    "The address is kept, but Zonewiki couldn't send the link. Send the link again later.",
	"removed":   "Your mail address is removed: Zonewiki sends you no mail.",
	"confirmed": "Your mail address is confirmed.",
	"same":      "That is your address already.",
	"saved":     "Saved.",
}

// mailChoicesRoute: POST /notifications, a user says which mail they want.
// The page's script sends the one box ticked or unticked, on=KIND or
// off=KIND, and gets the page as it is after. The form without a script sends
// all (its button) and mail for each box ticked: the others are off. Any
// other request changes nothing (400): one that lost its fields, or came from
// a page of before these, isn't taken as every mail off. As watching a page,
// it is their own and changes nothing of the wiki: no password again, no
// commit. A 404 for who has no kind to choose.
func (sv *Server) mailChoicesRoute(w http.ResponseWriter, r *http.Request) {
	s, u, ok := sv.emailOwner(r)
	if !ok || len(s.MailChoices(u.Name)) == 0 {
		http.NotFound(w, r)
		return
	}
	if !formRead(w, r) {
		return
	}
	f := r.PostForm
	one, all := slices.Concat(f["on"], f["off"]), f.Has("all")
	kept, known := false, false
	switch {
	case all && len(one) == 0:
		kept, known = sv.wk.News.SetMails(s, u.Name, f["mail"]), true
	case !all && !f.Has("mail") && len(one) == 1:
		kept, known = sv.wk.News.SetMail(s, u.Name, one[0], f.Has("on"))
	}
	switch {
	case !known:
		http.Error(w, "Not saved: this page is out of date. Reload it, then try again.", http.StatusBadRequest)
	case !kept:
		sv.showEmail(w, r, http.StatusInternalServerError, u, "", mailChoicesUnread)
	case all:
		http.Redirect(w, r, notificationsHref+"?done=saved", http.StatusSeeOther)
	default:
		sv.showEmail(w, r, http.StatusOK, u, emailDone["saved"], "")
	}
}

// mailChoicesUnread: why a user's choices weren't kept.
const mailChoicesUnread = "Your choices weren't saved: the file this wiki keeps them in couldn't be read, or couldn't be saved. Tell whoever runs this wiki: its log says why."

// emailPage: GET /notifications.
func (sv *Server) emailPage(w http.ResponseWriter, r *http.Request) {
	_, u, ok := sv.emailOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	sv.showEmail(w, r, http.StatusOK, u, emailDone[r.URL.Query().Get("done")], "")
}

// cleanEmail: an address as it is kept: lowercase, as the settings file's.
func cleanEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// setAddress writes name's address to confirm into the settings file
// (email "": none at all), taking the confirmed one out: what a user's mail
// goes to is never an address they replaced. change makes the edit
// (ChangeSettings, ChangeAsAdmin). An error where it isn't in effect after
// (TookEffect): the address set doesn't wait, so its link would be dead, or
// one taken out is there still (another may have been set right after).
func (sv *Server) setAddress(name, email string, change func(edit func(f *settingsfile.File) error) error) error {
	var had, waited string
	err := change(func(f *settingsfile.File) error {
		u := f.User(name)
		if u == nil {
			return errors.New("there is no user " + name + " any more.")
		}
		had, waited = cleanEmail(u.Values["email"].Value), cleanEmail(u.Values["email-pending"].Value)
		f.Unset(name, "email")
		if email == "" {
			f.Unset(name, "email-pending")
		} else {
			f.Set(name, "email-pending", email)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return sv.wk.Spaces.TookEffect(name, "mail address", func(now *wiki.User) bool {
		switch {
		case now == nil:
			return email == "" // no user, no address
		case had != "" && now.Email == had:
			return false
		case email == "":
			return waited == "" || now.EmailPending != waited
		}
		return now.EmailPending == email
	})
}

// emailRoute: POST /email: the address (email) and the password they have
// (password); remove=1 takes the address out.
func (sv *Server) emailRoute(w http.ResponseWriter, r *http.Request) {
	s, u, ok := sv.emailOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if u.Shared {
		// Before the password is looked at, as its password (password.go).
		sv.showEmail(w, r, http.StatusForbidden, u, "", sharedEmailMsg(u.Name))
		return
	}
	if !formRead(w, r) {
		return
	}
	right, wait := sv.passwordAgain(r, s, u.Name)
	if wait > 0 {
		sv.showEmail(w, r, http.StatusTooManyRequests, u, "", waitMessage(wait))
		return
	}
	email, remove := cleanEmail(r.PostFormValue("email")), r.PostFormValue("remove") != ""
	switch {
	case !right:
		sv.showEmail(w, r, http.StatusForbidden, u, "", "Incorrect password: nothing was changed.")
		return
	case remove:
		email = ""
	case !people.ValidEmail(email):
		sv.showEmail(w, r, http.StatusBadRequest, u, "", "That isn't a mail address. Write it as name@example.org.")
		return
	case email == u.Email:
		http.Redirect(w, r, notificationsHref+"?done=same", http.StatusSeeOther)
		return
	}
	err := sv.setAddress(u.Name, email, func(edit func(f *settingsfile.File) error) error {
		return sv.wk.Spaces.ChangeSettings(u.Name, func(f *settingsfile.File) error {
			if err := passwordStill(f, u.Name, u.PasswordHash, sharedEmailMsg(u.Name), "Incorrect password: nothing was changed."); err != nil {
				return err
			}
			return edit(f)
		})
	})
	if err != nil {
		sv.showEmail(w, r, refusedStatus(err), u, "", sv.withoutDataPath(err))
		return
	}
	if remove {
		http.Redirect(w, r, notificationsHref+"?done=removed", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, notificationsHref+"?done="+sv.mailConfirm(s, r, u.Name, email), http.StatusSeeOther)
}

// emailResendRoute: POST /email/resend mails the link for the address that
// waits once more. No password: it sends what was asked for with one, to
// the address given then, and at most confirmsPerUserDay a day.
func (sv *Server) emailResendRoute(w http.ResponseWriter, r *http.Request) {
	s, u, ok := sv.emailOwner(r)
	if !ok || u.EmailPending == "" {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, notificationsHref+"?done="+sv.mailConfirm(s, r, u.Name, u.EmailPending), http.StatusSeeOther)
}

// confirmToken: the token of a link that confirms email as name's until
// expires.
func (sv *Server) confirmToken(name, email string, expires time.Time) string {
	at := strconv.FormatInt(expires.Unix(), 10)
	// The name's length first: no name and address read as another pair.
	return at + "." + sv.sign(fmt.Sprintf("email-confirm:%d:%s\n%s\n%s", len(name), name, email, at))
}

// confirms: token is a link Zonewiki made for name and email that still
// works.
func (sv *Server) confirms(token, name, email string) bool {
	at, _, found := strings.Cut(token, ".")
	expires, err := strconv.ParseInt(at, 10, 64)
	if !found || err != nil || email == "" || !sv.wk.Store.Now().Before(time.Unix(expires, 0)) {
		return false
	}
	return people.SameSecret(token, sv.confirmToken(name, email, time.Unix(expires, 0)))
}

// mailConfirm mails email the link that confirms it as name's, unless the
// wiki sent too many; what happened, as the page says it (emailDone):
// "sent", "unsent" or "failed".
func (sv *Server) mailConfirm(s *wiki.Settings, r *http.Request, name, email string) string {
	ok, err := sv.countMail("", name, confirmsPerUserDay, confirmsPerWikiHour)
	if err != nil {
		oplog.Logf("counting the confirmation links: %v", err)
		return "failed"
	}
	if !ok {
		oplog.Logf("no confirmation link to %s for %s: the wiki sent too many lately", email, name)
		return "unsent"
	}
	link := siteURL(s.BaseURL, r, "/email/confirm/"+sv.confirmToken(name, email, sv.wk.Store.Now().Add(confirmLifetime)))
	where := siteURL(s.BaseURL, r, "")
	err = sv.wk.Store.SendMail(sv.wk.Store.Cfg.Mail, email, "Confirm your mail address for "+store.AppName, fmt.Sprintf(
		"Someone, maybe you, gave this address as the mail address of the user %s on %s (%s).\n\n"+
			"To confirm that %s may be mailed here, open this link within 24 hours, signed in as %s, and press Confirm:\n\n%s\n\n"+
			"If it wasn't you, you can ignore this mail: no other mail is sent here unless the address is confirmed.\n",
		name, store.AppName, where, name, name, link))
	if err != nil {
		oplog.Logf("confirmation link to %s for %s: %v", email, name, err)
		return "failed"
	}
	return "sent"
}

// emailConfirmRoute: /email/confirm/<token>. Opening it changes nothing
// (mail scanners open links); its button confirms. Signed out, the login
// page comes first and comes back here. As it is written it is asked that
// the user isn't disabled and has the password still that the request was
// let in with (Asker.Since): a confirmed address gets their reset links.
func (sv *Server) emailConfirmRoute(w http.ResponseWriter, r *http.Request) {
	_, u, ok := sv.emailOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	rq := sv.newReq(r)
	v := &emailView{User: u.Name, BreadcrumbHTML: sv.breadcrumb(rq, []access.Crumb{{Label: "Confirm your mail address", Href: ""}}, "", false, "", "")}
	show := func(status int) { sv.page(w, rq, status, "email.html", "Confirm your mail address", shell{}, v) }
	if !sv.confirms(r.PathValue("token"), u.Name, u.EmailPending) {
		v.Dead = true
		show(http.StatusNotFound)
		return
	}
	v.Confirm = u.EmailPending
	if r.Method != http.MethodPost {
		show(http.StatusOK)
		return
	}
	email, letIn := u.EmailPending, u.PasswordHash
	if s, ok := userOf(r).Since.(*wiki.Settings); ok && s.Users[u.Name] != nil {
		letIn = s.Users[u.Name].PasswordHash
	}
	err := sv.wk.Spaces.ChangeSettings(u.Name, func(f *settingsfile.File) error {
		fu := f.User(u.Name)
		if fu == nil || cleanEmail(fu.Values["email-pending"].Value) != email {
			return errors.New("the address was changed meanwhile: this link is for " + email + ".")
		}
		if err := passwordKept(fu, letIn, "You were signed out meanwhile: sign in and open the link again."); err != nil {
			return err
		}
		if people.FileEmailOwner(f, email, u.Name) != "" {
			return errors.New("another user of this wiki has the address " + email + " already: an address is one user's.")
		}
		f.Set(u.Name, "email", email)
		f.Unset(u.Name, "email-pending")
		return nil
	})
	if err == nil {
		err = sv.wk.Spaces.TookEffect(u.Name, "mail address", func(now *wiki.User) bool {
			return now != nil && now.Email == email && now.EmailPending != email // another may wait already
		})
	}
	if err != nil {
		v.Error = sv.withoutDataPath(err)
		show(refusedStatus(err))
		return
	}
	http.Redirect(w, r, notificationsHref+"?done=confirmed", http.StatusSeeOther)
}

// userEmailRoute: POST /admin/users/{name}/email: an admin sets a user's
// address (email; empty: none). It counts as not confirmed, the admin's
// own too: the address gets the link, and its owner confirms.
func (sv *Server) userEmailRoute(w http.ResponseWriter, r *http.Request) {
	u := sv.targetUser(w, r)
	if u == nil || !formRead(w, r, "email") {
		return
	}
	email := cleanEmail(r.PostFormValue("email"))
	switch {
	case email != "" && !people.ValidEmail(email):
		sv.showUsers(w, r, http.StatusBadRequest, "", fmt.Sprintf("%q isn't a mail address (name@example.org).", email))
		return
	case email == u.Email && (email != "" || u.EmailPending == ""), email != "" && email == u.EmailPending:
		if !sv.wk.Access.AdminWrites(userOf(r)) { // the body is read
			http.NotFound(w, r)
			return
		}
		sv.afterChange(w, r, "", u.Name) // as it is
		return
	}
	if !sv.adminMade(w, r, sv.refuseChange, sv.setAddress(u.Name, email, func(edit func(f *settingsfile.File) error) error {
		return sv.wk.Spaces.ChangeAsAdmin(userOf(r), edit)
	})) {
		return
	}
	done := "email-removed"
	if email != "" {
		done = "email-kept"
		if sv.wk.Store.Cfg.Mail.On() {
			done = "email-" + sv.mailConfirm(sv.wk.Store.Settings(), r, u.Name, email)
		}
	}
	sv.afterChange(w, r, done, u.Name)
}

// usersEmailDone: what the Users tab says after an admin set name's
// address (?done=email-…).
func usersEmailDone(done, name string) string {
	switch done {
	case "email-sent":
		return "Sent " + name + " a link to confirm the address: no mail goes to it until they did."
	case "email-unsent":
		return name + "'s address is kept, but no link was sent: too many were sent lately. They can send it again on the Notifications tab of their Settings."
	case "email-failed":
		return name + "'s address is kept, but Zonewiki couldn't send the link. They can send it again on the Notifications tab of their Settings."
	case "email-kept":
		return name + "'s address is kept, not confirmed: this wiki sends no mail."
	case "email-removed":
		return "Removed " + name + "'s mail address: Zonewiki sends them no mail."
	}
	return ""
}

// The confirmation links sent, and the reset links mailed (forgotweb.go)
// (.zone/confirms, a JSON list of who for, when and what, owner-only and
// not committed): kept in a file, since a Zonewiki that sleeps when idle
// forgets what is in memory, and its caps would start anew with each start.
type confirmSent struct {
	User string    `json:"user"`
	At   time.Time `json:"at"`
	Kind string    `json:"kind,omitempty"` // "": a confirmation link; "reset": a mailed reset link
}

func (sv *Server) confirmsPath() string { return sv.wk.Store.StatePath("confirms") }

// countMail counts a mail of kind ("": a confirmation link, "reset") for
// name; false when name had perUserDay of the kind in the last day, or the
// wiki perWikiHour of it in the last hour.
func (sv *Server) countMail(kind, name string, perUserDay, perWikiHour int) (bool, error) {
	sv.confirmsMu.Lock()
	defer sv.confirmsMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(sv.confirmsPath()), 0o777); err != nil {
		return false, err
	}
	unlock, err := store.LockFile(sv.confirmsPath() + ".lock")
	if err != nil {
		return false, err
	}
	defer unlock()
	var sent []confirmSent
	if b, err := os.ReadFile(sv.confirmsPath()); err == nil {
		_ = json.Unmarshal(b, &sent) // a broken file counts as none: it is rewritten
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	t := sv.wk.Store.Now()
	sent = slices.DeleteFunc(sent, func(c confirmSent) bool { return t.Sub(c.At) >= 24*time.Hour })
	user, hour := 0, 0
	for _, c := range sent {
		if c.Kind != kind {
			continue
		}
		if c.User == name {
			user++
		}
		if t.Sub(c.At) < time.Hour {
			hour++
		}
	}
	if user >= perUserDay || hour >= perWikiHour {
		return false, nil
	}
	sent = append(sent, confirmSent{User: name, At: t.UTC().Truncate(time.Second), Kind: kind})
	b, _ := json.MarshalIndent(sent, "", "  ")
	return true, settingsfile.Write(sv.confirmsPath(), string(b)+"\n")
}
