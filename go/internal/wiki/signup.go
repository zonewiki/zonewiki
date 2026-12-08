// Sign-up (docs/spec/users.md, Sign-up): with ZONE_SIGNUP on in the
// deployment, a mail server (mail.go), users and base-url, anyone may ask
// for an account at /signup with their mail address. Zonewiki mails them a
// link (a welcome link of kind "signup", links.go); on its page they
// choose a user name and a password, and the account is made with the
// settings' signup-role, or waits for an admin (signup-approval). The
// address is confirmed before any account exists, and the form says the
// same whatever the address: it tells no one who has an account. The
// form is signupweb.go's.

package wiki

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/taskmodel"
)

// How long a sign-up link works.
const signupLifetime = 24 * time.Hour

// Mails sent for sign-ups, at most: per client, and in all, in an hour
// (in memory: a restart forgets), so the form can't be used to flood
// someone's inbox or the mail server's quota; and sign-up links open at
// once, so .zone/links stays small.
const (
	signupsPerClient = 5
	signupsPerHour   = 50
	signupsOpen      = 200
)

// SignupOn: people may sign up: the deployment allows it (ZONE_SIGNUP,
// with a mail server), the wiki has users, and base-url says the wiki's
// address, which the mail's link is on (never the address a request came
// in on: a forged Host would send the link elsewhere).
func (wk *Wiki) SignupOn(s *Settings) bool {
	return wk.Cfg.Signup && wk.Cfg.Mail.On() && s.Users != nil && s.BaseURL != ""
}

// SignupOffReason: why sign-up is off though the deployment allows it,
// for the log at start; "" if it isn't off for a reason in the settings.
func (wk *Wiki) SignupOffReason(s *Settings) string {
	switch {
	case !wk.Cfg.Signup:
		return ""
	case s.Users == nil:
		return "sign-up (ZONE_SIGNUP) is off: the wiki has no users. Add the first with: zonewiki user add NAME"
	case s.BaseURL == "":
		return "sign-up (ZONE_SIGNUP) is off: set base-url, the address the mail's link is on " +
			"(zonewiki config set base-url https://wiki.example.org)"
	}
	return ""
}

// SignupWho: " with an address at a.org or b.org" for the log, "" for
// any address.
func SignupWho(s *Settings) string {
	if len(s.SignupDomains) == 0 {
		return ""
	}
	return " with an address at " + OrList(s.SignupDomains)
}

var domainRE = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z0-9]$`)

// ValidEmail: a bare address, user@domain, nothing else (no name, no
// comments), as a mail header can carry it.
func ValidEmail(s string) bool {
	if len(s) > 254 || strings.ContainsAny(s, " \t\r\n<>\"(),;:\\[]") {
		return false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || a.Address != s {
		return false
	}
	_, domain, _ := strings.Cut(s, "@")
	return domainRE.MatchString(strings.ToLower(domain))
}

// DomainAllowed: the address is in one of the signup-domains (or there
// are none).
func DomainAllowed(s *Settings, email string) bool {
	if len(s.SignupDomains) == 0 {
		return true
	}
	_, domain, _ := strings.Cut(email, "@")
	return slices.Contains(s.SignupDomains, domain)
}

// userWithEmail: the user whose address email is, nil if none.
func userWithEmail(s *Settings, email string) *User {
	for _, name := range SortedKeys(s.Users) {
		if u := s.Users[name]; u.Email != "" && strings.EqualFold(u.Email, email) {
			return u
		}
	}
	return nil
}

// hourlyCap counts what a key did in the last hour, up to a limit.
type hourlyCap struct {
	sync.Mutex
	limit int
	by    map[string][]time.Time
}

func newHourlyCap(limit int) *hourlyCap {
	return &hourlyCap{limit: limit, by: map[string][]time.Time{}}
}

// Take counts one for key; false when key had limit in the last hour.
func (c *hourlyCap) Take(wk *Wiki, key string) bool {
	c.Lock()
	defer c.Unlock()
	recent := slices.DeleteFunc(c.by[key], func(t time.Time) bool { return wk.Now().Sub(t) >= time.Hour })
	if len(recent) >= c.limit {
		c.by[key] = recent
		return false
	}
	c.by[key] = append(recent, wk.Now())
	return true
}

// ErrTooManySignups: no new sign-up link while signupsOpen are open, so that
// a form sent again and again fills neither the links' file nor anyone's
// mailbox.
var ErrTooManySignups = errors.New("too many sign-up links open")

// MailSignup mails email its sign-up link; to an address that has an
// account already, a reminder of its user name instead, so the form says
// the same either way.
func (wk *Wiki) MailSignup(s *Settings, email string) error {
	app := AppName
	if u := userWithEmail(s, email); u != nil {
		return wk.SendMail(wk.Cfg.Mail, email, "Your account on "+app, fmt.Sprintf(
			"Someone, maybe you, asked for an account on %s (%s) with this address.\n\n"+
				"You have one already: your user name is %s. Sign in at %s/login\n\n"+
				"If you forgot your password, ask an admin of the wiki for a new one.\n"+
				"If it wasn't you, you can ignore this mail.\n", app, s.BaseURL, u.Name, s.BaseURL))
	}
	token := NewToken()
	err := wk.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
		links = slices.DeleteFunc(links, func(l WelcomeLink) bool { return l.Kind == "signup" && strings.EqualFold(l.Email, email) })
		open := 0
		for _, l := range links {
			if l.Kind == "signup" {
				open++
			}
		}
		if open >= signupsOpen {
			return nil, ErrTooManySignups
		}
		return append(links, WelcomeLink{Hash: HashToken(token), Kind: "signup", Email: email,
			Expires: wk.Now().Add(signupLifetime).UTC().Truncate(time.Second)}), nil
	})
	if err != nil {
		return err
	}
	err = wk.SendMail(wk.Cfg.Mail, email, "Confirm your account on "+app, fmt.Sprintf(
		"Someone, maybe you, asked for an account on %s (%s) with this address.\n\n"+
			"To make it, open this link within 24 hours and choose your user name and password:\n\n%s\n\n"+
			"If it wasn't you, you can ignore this mail: no account is made.\n",
		app, s.BaseURL, LinkURL(s.BaseURL, token)))
	if err != nil {
		_ = wk.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
			return slices.DeleteFunc(links, func(l WelcomeLink) bool { return l.Hash == HashToken(token) }), nil
		})
	}
	return err
}

// OrList: "a.org", "a.org or b.org", "a.org, b.org or c.org".
func OrList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " or " + items[len(items)-1]
}

// userNameHasHistory: a user went by name in this wiki before (one removed,
// whose private folder, tasks, lists and history Zonewiki keeps): Zonewiki noted
// them removed (.zone/removed-users), their private folder is there or was
// (in git, in any case; also the one from before spaces/, private/<name>/,
// whose history a user of the name reads: UserFolders), a commit names them
// as its author, Zonewiki keeps a draft or the
// news they had seen under the name, or a list or task names them (a
// list's members or owners, also what a deleted list left; a task's
// assignee or follower), all of which a member who only read leaves, and
// none of which went with them. A stranger who signs up never takes such
// a name: it would hand them the removed user's private pages, tasks and
// lists, and their comments to change. An admin may still give it again
// (user add, an invite).
func (wk *Wiki) userNameHasHistory(name string) bool {
	if wk.wasRemoved(name) || Exists(filepath.Join(wk.leftDraftsDir(), name)) || Exists(wk.SeenPath(name)) ||
		Exists(wk.watchPath(name)) || wk.namedInTasks(name) {
		return true
	}
	if wk.folderLies(place.UserFolders(name)...) {
		return true
	}
	if !wk.Cfg.GitEnabled {
		return false
	}
	return wk.folderHasHistory(place.UserFolders(name)...) || wk.authoredBy(name)
}

// authoredBy: a commit of the history names the user name as its author,
// or git couldn't say (logFinds).
func (wk *Wiki) authoredBy(name string) bool {
	return wk.logFinds(wk.RunGit("log", "-1", "--format=%H", "--fixed-strings", "--author=<"+name+"@zone>"))
}

// namedInTasks: a shared or a group's list names name among its owners, or
// a task as its assignee or a follower: what a user is named in that others
// wrote.
func (wk *Wiki) namedInTasks(name string) bool {
	owners := []Owner{taskmodel.SharedOwner}
	for _, g := range KnownGroups(wk.Settings()) {
		owners = append(owners, taskmodel.SpaceOwner(g))
	}
	for _, o := range owners {
		for _, l := range wk.TaskFiles.ReadLists(o).Lists {
			if slices.Contains(l.Owners(), name) {
				return true
			}
		}
	}
	for _, t := range wk.TaskFiles.Every() {
		if t.Assignee == name || slices.Contains(t.Followers, name) {
			return true
		}
	}
	return false
}

// The names of the users removed (.zone/removed-users, a JSON list, owner
// only and not committed, as all account data): written as a user is
// removed, on the Users tab or by zonewiki user remove, for sign-up
// (userNameHasHistory), so what of theirs Zonewiki keeps under the name no
// stranger gets, whatever it is.
func (wk *Wiki) removedUsersPath() string { return wk.StatePath("removed-users") }

// NoteRemoved adds name to the removed users' names.
func (wk *Wiki) NoteRemoved(name string) error {
	wk.removedMu.Lock()
	defer wk.removedMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(wk.removedUsersPath()), 0o777); err != nil {
		return err
	}
	unlock, err := LockFile(wk.removedUsersPath() + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	names, err := wk.removedUsers()
	if err != nil {
		return err
	}
	if slices.Contains(names, name) {
		return nil
	}
	names = append(names, name)
	slices.Sort(names)
	b, _ := json.MarshalIndent(names, "", "  ")
	return settingsfile.Write(wk.removedUsersPath(), string(b)+"\n")
}

// removedUsers: the names in .zone/removed-users (none without the file).
func (wk *Wiki) removedUsers() ([]string, error) {
	b, err := os.ReadFile(wk.removedUsersPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var names []string
	if err == nil {
		err = json.Unmarshal(b, &names)
	}
	if err != nil {
		return nil, fmt.Errorf("%s/removed-users: %w", filepath.Base(StateDirIn(wk.Cfg.Data)), err)
	}
	return names, nil
}

// wasRemoved: name is among the removed users' names; a file Zonewiki can't
// read counts as naming everyone (a sign-up waits for it to be fixed).
func (wk *Wiki) wasRemoved(name string) bool {
	names, err := wk.removedUsers()
	if err != nil {
		oplog.Logf("%v", err)
		return true
	}
	return slices.Contains(names, name)
}

// UseSignup: the account a sign-up link makes, named name with password,
// in the settings file (logged as theirs), and the link gone. It returns
// the password's hash, for the session, and whether the account waits for
// an admin. A name that is taken, or isn't one, is refused with a
// message for the form, and the link stays.
func (wk *Wiki) UseSignup(link *WelcomeLink, name, password string) (hash string, pending bool, err error) {
	s := wk.LatestSettings()
	links, _ := wk.ReadLinks()
	switch {
	case !place.UserNameRE.MatchString(name):
		return "", false, Refuse(msgSignupNameInvalid)
	case NewUserNameRefused(name):
		return "", false, RefuseSaid(RefusedInvalid, ReservedNameMsg(name))
	case s.Users[name] != nil, LinkFor(links, name) != nil, wk.userNameHasHistory(name):
		return "", false, Refuse(msgSignupNameTaken, name)
	}
	hash = HashPassword(password)
	err = wk.ChangeSettings(name, func(f *settingsfile.File) error {
		// As the file is now: sign-up may have gone off since the form
		// was shown, its role or approval changed.
		now, err := wk.linkOpens(f, link)
		switch {
		case err != nil:
			return err
		case !wk.SignupOn(now):
			return errors.New("this wiki takes no sign-ups any more.")
		case len(f.Users) == 0:
			return errors.New("this wiki has no users any more, so it takes no sign-ups.")
		case f.User(name) != nil:
			return Refuse(msgSignupNameTaken, name)
		}
		for _, u := range f.Users {
			if strings.EqualFold(u.Values["email"].Value, link.Email) {
				return Refuse(msgSignupAddressTaken)
			}
		}
		f.Set(name, "password", hash)
		if now.SignupRole != RoleEditor {
			f.Set(name, "role", now.SignupRole)
		}
		pending = now.SignupApproval
		f.Set(name, "email", link.Email)
		if pending {
			f.Set(name, "pending", "yes")
		}
		return nil
	})
	if err != nil {
		return "", false, err
	}
	if err := wk.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
		return slices.DeleteFunc(links, func(l WelcomeLink) bool { return l.Hash == link.Hash }), nil
	}); err != nil {
		oplog.Logf("removing the sign-up link for %s: %v", link.Email, err)
	}
	return hash, pending, nil
}
