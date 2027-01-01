// Invite and reset links (docs/spec/users.md, Invite and reset links): a
// link that lets one person set a password, once. An invite adds a new
// user with the role the admin chose; a reset sets an existing user's new
// password. Zonewiki doesn't mail an admin's: the admin copies the link and sends
// it any way they like; a user who forgot their password may have a reset
// link mailed to themselves (forgot.go). Zonewiki keeps only the token's hash, in .zone/links (owner
// only, not committed: it is state, like the session key), with whom it is
// for, what it does, who made it and when it expires.

package spaces

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
)

// How long a link works.
const (
	inviteLifetime = 7 * 24 * time.Hour
	resetLifetime  = 24 * time.Hour
)

// WelcomeLink: an invite or reset link as .zone/links keeps it.
// Open to the doors as a type they are handed.
//
//zone:door
type WelcomeLink struct {
	Hash    string    `json:"hash"`            // HashToken of the link's token
	User    string    `json:"user"`            // "" for a sign-up: they choose it
	Kind    string    `json:"kind"`            // "invite", "reset" or "signup" (signup.go)
	Email   string    `json:"email,omitempty"` // a sign-up's address, or the one a mailed reset went to
	Role    string    `json:"role,omitempty"`
	By      string    `json:"by,omitempty"`
	Mailed  bool      `json:"mailed,omitempty"` // a reset the user asked for by mail (forgot.go): no maker
	Stamp   string    `json:"stamp,omitempty"`  // a reset's: of the password it was made for (resetStamp)
	Expires time.Time `json:"expires"`
}

func (sps *Spaces) linksPath() string { return sps.StatePath("links") }

// ReadLinks: the links that still work, oldest first; none without the
// file, but a link that leads nowhere is one that can't be read.
func (sps *Spaces) ReadLinks() ([]WelcomeLink, error) {
	b, err := os.ReadFile(sps.linksPath())
	if errors.Is(err, os.ErrNotExist) {
		fi, lerr := os.Lstat(sps.linksPath())
		if errors.Is(lerr, os.ErrNotExist) || lerr == nil && fi.Mode()&os.ModeSymlink == 0 { // a file: just made
			return nil, nil
		}
	}
	if err != nil {
		return nil, err
	}
	var all []WelcomeLink
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(store.StateDirIn(sps.Cfg.Data))+"/links", err)
	}
	return slices.DeleteFunc(all, func(l WelcomeLink) bool { return !sps.Now().Before(l.Expires) }), nil
}

// changeLinks reads the links, lets change edit them, and writes them back
// whole (expired ones gone), owner-only.
func (sps *Spaces) changeLinks(change func(links []WelcomeLink) ([]WelcomeLink, error)) error {
	sps.linksMu.Lock()
	defer sps.linksMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(sps.linksPath()), 0o777); err != nil {
		return err
	}
	unlock, err := store.LockFile(sps.linksPath() + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	links, err := sps.ReadLinks()
	if err != nil {
		return err
	}
	if links, err = change(links); err != nil {
		return err
	}
	if links == nil {
		links = []WelcomeLink{}
	}
	b, _ := json.MarshalIndent(links, "", "  ")
	return settingsfile.Write(sps.linksPath(), string(b)+"\n")
}

// LinkFor: the open link for name, nil if there is none.
// Open to the doors as a pure function, for the commands and the links'
// page.
//
//zone:door
func LinkFor(links []WelcomeLink, name string) *WelcomeLink {
	for i := range links {
		if links[i].User == name {
			return &links[i]
		}
	}
	return nil
}

// MakeLink makes a link for name (an invite with its role, or a reset) by
// the admin by, replacing an open one for name (not the record of an
// unfinished reset, staleReset); it returns the token, to show once. An
// invite is for a name no user has, a reset for a user there.
func (sps *Spaces) MakeLink(s *people.Settings, kind, name, role, by string) (string, error) {
	return sps.makeLink(s, kind, name, role, by, "")
}

// makeLink: MakeLink; mailedTo, for a reset the user asked for by mail,
// the address it is mailed to.
func (sps *Spaces) makeLink(s *people.Settings, kind, name, role, by, mailedTo string) (string, error) {
	switch {
	case !place.UserNameRE.MatchString(name):
		return "", fmt.Errorf("%q isn't a user name. Use lowercase letters, digits and hyphens (e.g. alice, mary-ann).", name)
	case s.Users == nil:
		return "", errors.New("this wiki has no users: add the first one on the host (zonewiki user add NAME).")
	case kind == "invite" && people.NewUserNameRefused(name):
		return "", errors.New(people.ReservedNameMsg(name).String())
	case kind == "invite" && s.Users[name] != nil:
		return "", fmt.Errorf("%s is a user already. For a new password, make them a reset link.", name)
	case kind == "invite" && !slices.Contains(people.Roles, role):
		return "", fmt.Errorf("%q isn't a role. Use admin, editor or viewer.", role)
	case kind == "reset" && s.Users[name] == nil:
		return "", fmt.Errorf("there is no user %s.", name)
	}
	token := store.NewToken()
	lifetime := inviteLifetime
	if kind == "reset" {
		lifetime, role = resetLifetime, ""
	}
	err := sps.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
		if err := sps.linkStillFits(kind, name, by); err != nil {
			return nil, err
		}
		links = withoutOpen(s, links, name)
		link := WelcomeLink{Hash: people.HashToken(token), User: name, Kind: kind, Role: role, By: by, Mailed: mailedTo != "", Email: mailedTo,
			Expires: sps.Now().Add(lifetime).UTC().Truncate(time.Second)}
		if kind == "reset" {
			link.Stamp = resetStamp(link, s.Users[name])
		}
		return append(links, link), nil
	})
	return token, err
}

// linkStillFits: why the admin by may not make this link after all, asked
// under the links' lock, of the set in effect: an admin demoted since
// makeLink's settings were read makes none, nor is an invite made for who
// became a user since, else it outlived the sweep that ends such links
// (EndFormerAdminsLinks). Not asked of the host's (by "").
func (sps *Spaces) linkStillFits(kind, name, by string) error {
	s := sps.Settings()
	switch {
	case by == "":
		return nil
	case !s.IsAdmin(by):
		return errors.New("you are no admin any more.")
	case kind == "invite" && s.Users[name] != nil:
		return fmt.Errorf("%s is a user already. For a new password, make them a reset link.", name)
	}
	return nil
}

// withoutOpen: links without name's, but for the record of an unfinished
// reset of theirs (staleReset). Asked by s, whose password a new link is
// stamped with: while the old one is in effect the new link is the record.
func withoutOpen(s *people.Settings, links []WelcomeLink, name string) []WelcomeLink {
	return slices.DeleteFunc(links, func(l WelcomeLink) bool { return l.User == name && !staleReset(s, l) })
}

// RevokeLink deletes name's open link; false if there was none.
func (sps *Spaces) RevokeLink(name string) (found bool, err error) {
	err = sps.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
		n := len(links)
		links = slices.DeleteFunc(links, func(l WelcomeLink) bool { return l.User == name })
		found = len(links) < n
		return links, nil
	})
	return found, err
}

// dropLink removes the link of that hash, and no other of its user's.
func (sps *Spaces) dropLink(hash string) error {
	return sps.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
		return slices.DeleteFunc(links, func(l WelcomeLink) bool { return l.Hash == hash }), nil
	})
}

// MadeByAdmin: the link is as good as who made it: an admin still, or the
// host (By "": zonewiki user invite or reset, and a sign-up's or a
// mailed reset's, which Zonewiki made). A link gives what its maker may give, so one whose maker
// was demoted, disabled or removed since lets no one in (an invite as an
// admin least of all).
func MadeByAdmin(s *people.Settings, l WelcomeLink) bool { return l.By == "" || s.IsAdmin(l.By) }

// resetStamp: what the reset link l keeps of u's password
// (people.PasswordStamp), under the hash of its own token, so a command on
// the host needs no key of a running Zonewiki's to make one.
func resetStamp(l WelcomeLink, u *people.User) string {
	return people.PasswordStamp([]byte(l.Hash), u.PasswordHash)
}

// staleReset: l is a reset link whose user has another password in s than
// the one it was made for. It opens nothing (LinkHolds); it is the record
// that the connections and share links made with the password before may
// not all be ended yet (EndResetConnections), so only what ended them
// removes it.
func staleReset(s *people.Settings, l WelcomeLink) bool {
	u := s.Users[l.User]
	return l.Kind == "reset" && l.Stamp != "" && u != nil && !access.SameHash(l.Stamp, resetStamp(l, u))
}

// LinkHolds: the link still opens under s: its maker is an admin
// (MadeByAdmin); a reset's user has the password it was made for still
// (resetStamp), so it opens no account of a later user of the name, nor one
// whose password was set since, and one without a stamp (made before links
// kept it) opens none; and a mailed reset's user may still have one
// (ResetMailable) at the address it went to, so a link in a mailbox its
// user gave up, or mailed before they were disabled, sets no password. A
// sign-up's address is at one of the signup-domains still (DomainAllowed):
// they may have been narrowed since it was mailed.
// Open to the doors as a pure function of the settings and a link.
//
//zone:door
func LinkHolds(s *people.Settings, l WelcomeLink) bool {
	if l.Kind == "signup" {
		return DomainAllowed(s, l.Email)
	}
	u := s.Users[l.User]
	if l.Kind == "reset" && (u == nil || !access.SameHash(l.Stamp, resetStamp(l, u))) {
		return false
	}
	if !l.Mailed {
		return MadeByAdmin(s, l)
	}
	return u != nil && ResetMailable(u) && people.SameEmail(u.Email, l.Email)
}

// ResetMailable: u may have a reset link mailed: they have a confirmed
// address, and are no shared account (a new password would lock the
// others out), not disabled and not waiting for approval.
func ResetMailable(u *people.User) bool {
	return u.Email != "" && !u.Shared && !u.Disabled && !u.Pending
}

// EndFormerAdminsLinks drops the links whose maker is no admin in s, for
// good: made admin again, they don't bring them back. At start and with
// every change of the settings (settingsTaken), whoever made it. With a
// change, an admin in s who wasn't in old loses theirs too: else a link
// left by a sweep that couldn't read the file opened again (one an admin
// new in s made just before the sweep goes with it, and is made again).
// At start there is no old. The record of an unfinished reset (staleReset)
// stays, whoever made it: EndResetConnections removes it.
//
// An invite whose name is a user by now (added by a hand edit, which
// doesn't look at the links) ends with them, whoever made it: left, it
// opened again once a hand edit took that user out, and made a new one of
// the name, who got the old one's private files. Judged by the settings in
// effect as the links are looked at, not by old or s: a late sweep would
// take the invite of a user removed and invited anew for the one before.
//
// A failure is logged, and returned; the next change of the settings or
// start looks again.
func (sps *Spaces) EndFormerAdminsLinks(old, s *people.Settings) error {
	stale := func(l WelcomeLink) bool {
		now := sps.Settings() // nil in a command (ReadyForFirstUser)
		return l.Kind == "invite" && now != nil && now.Users[l.User] != nil ||
			!staleReset(s, l) && (!MadeByAdmin(s, l) || old != nil && !MadeByAdmin(old, l))
	}
	// Looked at under the links' lock: one being written (MakeLink, its
	// maker an admin still in the set before) is seen here.
	sps.linksMu.Lock()
	links, err := sps.ReadLinks()
	sps.linksMu.Unlock()
	if err != nil {
		// The next sweep looks again, against the settings in effect then.
		oplog.Logf("ending the links of who is no admin any more, and the invites of who is a user: reading the links: %v", err)
		return err
	}
	if !slices.ContainsFunc(links, stale) {
		return nil
	}
	if err := sps.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
		return slices.DeleteFunc(links, stale), nil
	}); err != nil {
		oplog.Logf("ending the links of who is no admin any more, and the invites of who is a user: %v", err)
		return err
	}
	return nil
}

// endForReset ends what user let others in with, for a new password by a
// reset link: their assistants' connections and the share links they made,
// one being moved and with share links off too. Each is tried whatever
// became of the other; the error names each that may be left, and is logged.
// It takes each list's own locks, under which nothing else is locked.
func (sps *Spaces) endForReset(user string) error {
	_, grants := sps.RevokeGrantsOf(user) // logged
	if grants != nil {
		grants = fmt.Errorf("the assistants' connections couldn't be ended (%w)", grants)
	}
	_, shares := sps.EndSharesOf(user)
	if shares != nil {
		oplog.Logf("ending %s's share links: %v", user, shares)
		shares = fmt.Errorf("the share links couldn't be ended (%w)", shares)
	}
	return errors.Join(grants, shares)
}

// EndResetConnections ends the connections and share links (endForReset) of
// every user with a reset link for a password they have no longer
// (staleReset), then that link: one was made with the old password while the
// new one was written, or the reset stopped halfway. At start and with every
// change of the settings (settingsTaken), before EndFormerAdminsLinks, and
// after a reset. Who changed the password isn't known, so an ordinary change
// with a reset link open ends them too. Judged by the settings in effect, not by the set a
// late sweep was handed, which would take a newer link for a stale one.
// A failure is logged, and returned; its link stays, and is looked at
// again only at the next change of the settings or start.
func (sps *Spaces) EndResetConnections() error {
	sps.linksMu.Lock()
	links, err := sps.ReadLinks()
	sps.linksMu.Unlock()
	if err != nil {
		oplog.Logf("ending the connections and share links from before a reset: reading the links: %v", err)
		return err
	}
	var failed []error
	for _, l := range links {
		if !staleReset(sps.Settings(), l) {
			continue
		}
		if err := sps.endForReset(l.User); err != nil { // logged
			failed = append(failed, err)
			continue
		}
		if err := sps.dropLink(l.Hash); err != nil {
			oplog.Logf("removing %s's used reset link: %v", l.User, err)
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// endEveryLink: every link ended, whoever made it, and how many still
// worked: before the first user of a wiki that lost its users' file
// (ReadyForFirstUser).
func (sps *Spaces) endEveryLink() (ended int, err error) {
	err = sps.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
		ended = len(links)
		return nil, nil
	})
	return ended, err
}

// FindLink: the open link token opens, nil if none does (wrong, used,
// expired, made by who is no admin any more, for a password changed since,
// or a mailed or sign-up one that no longer holds, LinkHolds: the same). An
// error where the links can't be read: whether one opens isn't known then.
func (sps *Spaces) FindLink(token string) (*WelcomeLink, error) {
	if token == "" {
		return nil, nil
	}
	links, err := sps.ReadLinks()
	if err != nil {
		return nil, err
	}
	for i := range links {
		if people.TokenMatches(token, links[i].Hash) && LinkHolds(sps.Settings(), links[i]) {
			return &links[i], nil
		}
	}
	return nil, nil
}

// LinkURL: the link as the admin copies it, on base: the base-url
// setting, or the address the admin's request came in on (siteURL); base
// "" gives the path alone.
// Open to the doors as a pure function, for the commands and the links'
// page.
//
//zone:door
func LinkURL(base, token string) string {
	return base + "/welcome/" + token
}

// A stolen admin session could fill the list with links: at most
// LinksPerHour per admin in an hour. In memory: a restart forgets.
// Open to the doors as a limit a page says.
//
//zone:door
const LinksPerHour = 10

// MayMakeLink counts a link by admin; false when they made LinksPerHour
// in the last hour.
func (sps *Spaces) MayMakeLink(admin string) bool { return sps.linksMade.Take(sps, admin) }

// linkOpens: the settings file f makes, if link still opens under them:
// it is still in the links (not revoked or used meanwhile) and its maker
// an admin in f, and it holds (LinkHolds); else why not. Asked as the link's change
// is written, so a change since the route found the link (its form may
// take as long as its sender likes) lets no one in.
func (sps *Spaces) linkOpens(f *settingsfile.File, link *WelcomeLink) (*people.Settings, error) {
	links, err := sps.ReadLinks()
	if err != nil {
		return nil, err
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(links, func(l WelcomeLink) bool { return l.Hash == link.Hash }) || !LinkHolds(s, *link) {
		return nil, linkSays{errors.New("this link doesn't work any more. Ask whoever sent it for a new one.")}
	}
	return s, nil
}

// UseLink: the link's change (the user added, or their new password) in
// the settings file (logged as the user's: they chose it), and
// the link gone; the password's hash, for the session. An error is for
// whoever holds the link (linkRefused).
//
// A reset ends the user's connections and share links (endForReset) before
// the password is written, and a failure of that refuses it with the
// password unchanged: whoever needed a reset may have lost the account to
// someone, so what was made before it doesn't outlive the new password (of
// the two, one that could be ended stays ended). Its link stays until the new
// password is in effect and what was made with the old one meanwhile is
// ended (EndResetConnections); it is for the old password, so it opens
// nothing by then. So a refused reset can be tried again, and one stopped
// halfway, or whose password a later look puts in effect, is finished by
// the next sweep; a failure to end them after the write is logged, and the
// reset stands. (A used link whose removal failed opens again if the host
// puts the old password back within its 24 hours.)
func (sps *Spaces) UseLink(link *WelcomeLink, password string) (string, error) {
	hash := people.HashPassword(password)
	reset := link.Kind == "reset"
	err := sps.ChangeSettings(link.User, func(f *settingsfile.File) error {
		if _, err := sps.linkOpens(f, link); err != nil {
			return err
		}
		if err := linkFits(f, link); err != nil {
			return linkSays{err}
		}
		if reset {
			if err := sps.endForReset(link.User); err != nil {
				return fmt.Errorf("not changed: %w", err)
			}
		}
		f.Set(link.User, "password", hash)
		if link.Kind == "invite" && link.Role != "" && link.Role != people.RoleEditor {
			f.Set(link.User, "role", link.Role)
		}
		return nil
	})
	if err != nil {
		return "", linkRefused(link, err)
	}
	if reset {
		// Whatever the links say: this one may have been revoked meanwhile.
		// Before the check below, as yet another password may be in effect.
		_ = sps.endForReset(link.User) // logged
		_ = sps.EndResetConnections()  // logged
	}
	if err := sps.linkTookEffect(link, link.User, hash); err != nil {
		return "", err
	}
	if !reset {
		if _, err := sps.RevokeLink(link.User); err != nil {
			oplog.Logf("removing %s's link: %v", link.User, err)
		}
	}
	return hash, nil
}

// linkTookEffect: an error, for whoever holds link, where its change, which
// ChangeSettings just made, isn't in effect: name hasn't the password of
// that hash. The host may have saved the file over the change before it was
// read. The link is left as it is, to be tried again.
func (sps *Spaces) linkTookEffect(link *WelcomeLink, name, hash string) error {
	if sps.TookEffect(name, link.Kind+" link", func(u *people.User) bool { return hasPassword(u, hash) }) != nil {
		return linkOvertaken(link)
	}
	return nil
}

// linkOvertaken: what link's holder is told where another change of the
// settings came in between and theirs isn't in them: a sign-up made no
// account, a reset or an invite set no password.
func linkOvertaken(link *WelcomeLink) error {
	if link.Kind == "signup" {
		return errors.New("your account wasn't made: the settings were changed at the same time. Try again.")
	}
	return errors.New("the password wasn't set: the settings were changed at the same time. Try again, or ask for a new link.")
}

// hasPassword: the user u is there, with the password of that hash.
func hasPassword(u *people.User, hash string) bool { return u != nil && u.PasswordHash == hash }

// linkFits: an error where the link's change no longer fits the settings
// file f: an invite's user is there already, a reset's is gone, or the
// wiki has no users any more.
func linkFits(f *settingsfile.File, link *WelcomeLink) error {
	exists := f.User(link.User) != nil
	switch {
	case link.Kind == "invite" && exists:
		return errors.New("there is a user " + link.User + " already. Ask whoever sent the link.")
	case link.Kind == "reset" && !exists:
		return errors.New("there is no user " + link.User + " any more. Ask whoever sent the link.")
	case len(f.Users) == 0:
		return errors.New("this wiki has no users any more. Ask whoever sent the link.")
	}
	return nil
}

// linkSays: a refusal whose words are for whoever holds a link, or signs
// up: they may be anyone, so it names no other user, file or address.
type linkSays struct{ error }

// Unwrap: the refusal, for its kind (refusal.RefusalOf).
func (e linkSays) Unwrap() error { return e.error }

// linkRefused: what the use of link says when it was refused (err): a
// refusal meant for its holder (linkSays) as it is; of any other only that
// it was, and why in the log, as an error of the settings names users and
// their addresses, and a disk's the server's files. Where the look after it
// didn't take the change (takeBackFailed), it may be in the file, so it
// doesn't say it wasn't saved.
func linkRefused(link *WelcomeLink, err error) error {
	if errors.As(err, new(linkSays)) {
		return err
	}
	oplog.Logf("%s's link, its change refused: %v", cmp.Or(link.User, link.Email), err)
	switch {
	case errors.As(err, new(takeBackFailed)):
		return errors.New("the password may have been set: sign in with it, or try again in a moment. If this link doesn't work any more, ask for a new one.")
	case errors.Is(err, errSettingsMoved):
		return linkOvertaken(link)
	}
	return errors.New("the password couldn't be saved just now. Whoever runs this wiki finds the reason in its log; this link still works, so try again later.")
}
