// Sign-up (docs/spec/users.md, Sign-up): with ZONE_SIGNUP on in the
// deployment, a mail server (mail.go), users and base-url, anyone may ask
// for an account at /signup with their mail address. Zonewiki mails them a
// link (a welcome link of kind "signup", links.go); on its page they
// choose a user name and a password, and the account is made with the
// settings' signup-role, or waits for an admin (signup-approval). The
// address is confirmed before any account exists, and the form says the
// same whatever the address: it tells no one who has an account. The
// form is signupweb.go's.

package spaces

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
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
func (sps *Spaces) SignupOn(s *people.Settings) bool {
	return sps.Cfg.Signup && sps.Cfg.Mail.On() && s.Users != nil && s.BaseURL != ""
}

// SignupOffReason: why sign-up is off though the deployment allows it,
// for the log at start; "" if it isn't off for a reason in the settings.
func (sps *Spaces) SignupOffReason(s *people.Settings) string {
	switch {
	case !sps.Cfg.Signup:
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
// Open to the doors as a pure function of the settings, for the sign-up.
//
//zone:door
func SignupWho(s *people.Settings) string {
	if len(s.SignupDomains) == 0 {
		return ""
	}
	return " with an address at " + OrList(s.SignupDomains)
}

// DomainAllowed: the address is in one of the signup-domains (or there
// are none).
// Open to the doors as a pure function of the settings, for the sign-up.
//
//zone:door
func DomainAllowed(s *people.Settings, email string) bool {
	if len(s.SignupDomains) == 0 {
		return true
	}
	_, domain, _ := strings.Cut(email, "@")
	return slices.Contains(s.SignupDomains, domain)
}

// hourlyCap counts what a key did in the last hour, up to a limit. Keys
// whose times all expired are dropped at most once an hour (swept), so
// that many askers, each once, don't grow by for good.
type hourlyCap struct {
	sync.Mutex
	limit int
	by    map[string][]time.Time
	swept time.Time
}

func newHourlyCap(limit int) *hourlyCap {
	return &hourlyCap{limit: limit, by: map[string][]time.Time{}}
}

// Take counts one for key; false when key had limit in the last hour.
func (c *hourlyCap) Take(sps *Spaces, key string) bool {
	c.Lock()
	defer c.Unlock()
	now := sps.Now()
	expired := func(t time.Time) bool { return now.Sub(t) >= time.Hour }
	if now.Sub(c.swept) >= time.Hour {
		maps.DeleteFunc(c.by, func(_ string, ts []time.Time) bool { return len(ts) == 0 || expired(ts[len(ts)-1]) })
		c.swept = now
	}
	recent := slices.DeleteFunc(c.by[key], expired)
	if len(recent) >= c.limit {
		c.by[key] = recent
		return false
	}
	c.by[key] = append(recent, now)
	return true
}

// ErrTooManySignups: no new sign-up link while signupsOpen are open, so that
// a form sent again and again fills neither the links' file nor anyone's
// mailbox.
// Open to the doors, which tell it apart.
//
//zone:door
var ErrTooManySignups = errors.New("too many sign-up links open")

// MailSignup mails email its sign-up link; to an address that has an
// account already, a reminder of its user name instead. It has its link in
// .zone/links all the same, whose token no one is told: so whether there is
// room for one, whether the file can be written, and how many more fit
// after it are the same either way, and the form tells no one who has an
// account.
func (sps *Spaces) MailSignup(s *people.Settings, email string) error {
	token := store.NewToken()
	err := sps.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
		links = slices.DeleteFunc(links, func(l WelcomeLink) bool { return l.Kind == "signup" && people.SameEmail(l.Email, email) })
		open := 0
		for _, l := range links {
			if l.Kind == "signup" {
				open++
			}
		}
		if open >= signupsOpen {
			return nil, ErrTooManySignups
		}
		return append(links, WelcomeLink{Hash: people.HashToken(token), Kind: "signup", Email: email,
			Expires: sps.Now().Add(signupLifetime).UTC().Truncate(time.Second)}), nil
	})
	if err != nil {
		return err
	}
	subject, body := sps.signupMail(s, email, token)
	if err = sps.SendMail(sps.Cfg.Mail, email, subject, body); err != nil {
		_ = sps.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
			return slices.DeleteFunc(links, func(l WelcomeLink) bool { return l.Hash == people.HashToken(token) }), nil
		})
	}
	return err
}

// signupMail: what MailSignup mails email: the link of token, or, where it
// has an account, its user name.
func (sps *Spaces) signupMail(s *people.Settings, email, token string) (subject, body string) {
	app := store.AppName
	if u := s.UserByEmail(email); u != nil {
		return "Your account on " + app, fmt.Sprintf(
			"Someone, maybe you, asked for an account on %s (%s) with this address.\n\n"+
				"You have one already: your user name is %s. Sign in at %s/login\n\n%s"+
				"If it wasn't you, you can ignore this mail.\n", app, s.BaseURL, u.Name, s.BaseURL, sps.forgotHint(s, u))
	}
	return "Confirm your account on " + app, fmt.Sprintf(
		"Someone, maybe you, asked for an account on %s (%s) with this address.\n\n"+
			"To make it, open this link within 24 hours and choose your user name and password:\n\n%s\n\n"+
			"If it wasn't you, you can ignore this mail: no account is made.\n",
		app, s.BaseURL, LinkURL(s.BaseURL, token))
}

// OrList: "a.org", "a.org or b.org", "a.org, b.org or c.org".
// Open to the doors as a pure function.
//
//zone:door
func OrList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " or " + items[len(items)-1]
}

// userNameHasHistory: a user went by name in this wiki before (one removed,
// whose private folder, tasks, lists and history Zonewiki keeps): Zonewiki noted
// them removed (.zone/removed-users), the folder of their private pages
// (PrivateStoresFolder: a private space's too) is there or was (in the
// history, in any case), a private space's file of theirs is, a commit names them
// as its author, Zonewiki keeps a draft or the
// news they had seen under the name, or a list or task names them (a
// list's members or owners, also what a deleted list left; a task's
// assignee or follower), all of which a member who only read leaves, and
// none of which went with them. A stranger who signs up never takes such
// a name: it would hand them the removed user's private pages, tasks and
// lists, and their comments to change. An admin may still give it again
// (user add, an invite).
func (sps *Spaces) userNameHasHistory(name string) bool {
	if sps.wasRemoved(name) || sps.leftStateFiles(name) || sps.namedInTasks(name) {
		return true
	}
	folder, ok := place.PrivateStoresFolder(name)
	if !ok || sps.FolderLies(folder) { // !ok: no user's name, so none to give
		return true
	}
	if !sps.Cfg.Caps.History {
		return false
	}
	return sps.FolderHasHistory(folder) || sps.authoredBy(name)
}

// leftStateFiles: Zonewiki keeps a draft name left, the tasks they had
// seen, what they watched (content's HasLeftDrafts, HasSeenFile,
// HasWatchFile) or a private space's file (HasPrivateSpaceFiles); where that can't be told, they may have: logged, and
// true.
func (sps *Spaces) leftStateFiles(name string) bool {
	for _, has := range []func(string) (bool, error){sps.HasLeftDrafts, sps.HasSeenFile, sps.HasWatchFile, sps.HasPrivateSpaceFiles} {
		there, err := has(name)
		if err != nil {
			oplog.Logf("sign-up: whether %s left drafts, seen marks, watches or private spaces can't be told, so the name is taken: %v", name, err)
		}
		if there || err != nil {
			return true
		}
	}
	return false
}

// authoredBy: a version of the history names the user name as its
// author, or the history couldn't say (HistoryHas: not where it has no
// version at all).
func (sps *Spaces) authoredBy(name string) bool {
	return sps.HistoryHas(storage.LogAsk{In: storage.Whole(), Author: name})
}

// namedInTasks: a list of any owner's (EveryOwner: a closed made space's
// too, which may be opened again) names name among its owners, or a task
// as its assignee or a follower: what a user is named in that others wrote.
// A closed private space's aren't asked: they are its owner's alone,
// whomever they name. A file that can't be read may name them: logged, and
// true.
func (sps *Spaces) namedInTasks(name string) bool {
	untold := func(where string, err error) bool {
		oplog.Logf("sign-up: whether %s is named in a %s can't be told, so the name is taken: %v", name, where, err)
		return true
	}
	for _, o := range sps.TaskFiles.EveryOwner() {
		reg, err := sps.TaskFiles.ReadListsStrict(o)
		if err != nil {
			return untold("task list", err)
		}
		if slices.ContainsFunc(reg.Lists, func(l *taskfiles.List) bool { return slices.Contains(l.Owners(), name) }) {
			return true
		}
	}
	every, err := sps.TaskFiles.EveryStrict()
	if err != nil {
		return untold("task", err)
	}
	return slices.ContainsFunc(every, func(t *access.Task) bool {
		return t.Assignee == name || slices.Contains(t.Followers, name)
	})
}

// The names of the users removed (.zone/removed-users, a JSON list, owner
// only and not committed, as all account data): written as a user is
// removed, on the Users tab or by zonewiki user remove, for sign-up
// (userNameHasHistory), so what of theirs Zonewiki keeps under the name no
// stranger gets, whatever it is.
func (sps *Spaces) removedUsersPath() string { return sps.StatePath("removed-users") }

// NoteRemoved adds name to the removed users' names.
func (sps *Spaces) NoteRemoved(name string) error {
	sps.removedMu.Lock()
	defer sps.removedMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(sps.removedUsersPath()), 0o777); err != nil {
		return err
	}
	unlock, err := store.LockFile(sps.removedUsersPath() + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	names, err := sps.removedUsers()
	if err != nil {
		return err
	}
	if slices.Contains(names, name) {
		return nil
	}
	names = append(names, name)
	slices.Sort(names)
	b, _ := json.MarshalIndent(names, "", "  ")
	return settingsfile.Write(sps.removedUsersPath(), string(b)+"\n")
}

// removedUsers: the names in .zone/removed-users (none without the file).
// A file that holds no list (null), and a link that leads nowhere, is one
// that can't be read, not an empty list: NoteRemoved never writes it so.
func (sps *Spaces) removedUsers() ([]string, error) {
	b, err := os.ReadFile(sps.removedUsersPath())
	if errors.Is(err, os.ErrNotExist) {
		if _, lerr := os.Lstat(sps.removedUsersPath()); errors.Is(lerr, os.ErrNotExist) {
			return nil, nil
		}
	}
	var names []string
	if err == nil {
		err = json.Unmarshal(b, &names)
	}
	if err == nil && names == nil {
		err = errors.New("holds no list of names")
	}
	if err != nil {
		return nil, fmt.Errorf("%s/removed-users: %w", filepath.Base(store.StateDirIn(sps.Cfg.Data)), err)
	}
	return names, nil
}

// wasRemoved: name is among the removed users' names; a file Zonewiki can't
// read counts as naming everyone (a sign-up waits for it to be fixed).
func (sps *Spaces) wasRemoved(name string) bool {
	names, err := sps.removedUsers()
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
// message for the form, and the link stays; so is anything else, in words
// for whoever holds the link (linkRefused), an account the host's save
// undid too (linkTookEffect).
func (sps *Spaces) UseSignup(link *WelcomeLink, name, password string) (hash string, pending bool, err error) {
	s := sps.Settings()
	links, lerr := sps.ReadLinks()
	switch {
	case lerr != nil:
		return "", false, linkRefused(link, lerr) // which names invites hold isn't known
	case !place.UserNameRE.MatchString(name):
		return "", false, refusal.Refuse(msgSignupNameInvalid)
	case people.NewUserNameRefused(name):
		return "", false, refusal.RefuseSaid(refusal.RefusedInvalid, people.ReservedNameMsg(name))
	case s.Users[name] != nil, LinkFor(links, name) != nil, sps.userNameHasHistory(name):
		return "", false, refusal.Refuse(msgSignupNameTaken, name)
	}
	hash = people.HashPassword(password)
	err = sps.ChangeSettings(name, func(f *settingsfile.File) error {
		// As the file is now: sign-up may have gone off since the form
		// was shown, its role or approval changed.
		now, err := sps.linkOpens(f, link)
		if err != nil {
			return err
		}
		if err := sps.signupFits(now, f, link, name); err != nil {
			return linkSays{err}
		}
		f.Set(name, "password", hash)
		if now.SignupRole != people.RoleEditor {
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
		return "", false, linkRefused(link, err)
	}
	if err := sps.linkTookEffect(link, name, hash); err != nil {
		return "", false, err
	}
	if err := sps.dropLink(link.Hash); err != nil {
		oplog.Logf("removing the sign-up link for %s: %v", link.Email, err)
	}
	return hash, pending, nil
}

// signupFits: an error where the settings file f, which makes now, takes no
// sign-up by link any more, or none as name.
func (sps *Spaces) signupFits(now *people.Settings, f *settingsfile.File, link *WelcomeLink, name string) error {
	switch {
	case !sps.SignupOn(now):
		return errors.New("this wiki takes no sign-ups any more.")
	case len(f.Users) == 0:
		return errors.New("this wiki has no users any more, so it takes no sign-ups.")
	case f.User(name) != nil:
		return refusal.Refuse(msgSignupNameTaken, name)
	case people.FileEmailOwner(f, link.Email, "") != "":
		return refusal.Refuse(msgSignupAddressTaken)
	}
	return nil
}
