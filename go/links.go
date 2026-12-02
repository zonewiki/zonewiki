// Invite and reset links (docs/spec/users.md, Invite and reset links): a
// link that lets one person set a password, once. An invite adds a new
// user with the role the admin chose; a reset sets an existing user's new
// password. Zonewiki doesn't mail these: the admin copies the link and sends it any
// way they like. Zonewiki keeps only the token's hash, in .zone/links (owner
// only, not committed: it is state, like the session key), with whom it is
// for, what it does, who made it and when it expires.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
	"zonewiki/internal/settingsfile"
)

// How long a link works.
const (
	inviteLifetime = 7 * 24 * time.Hour
	resetLifetime  = 24 * time.Hour
)

// welcomeLink: an invite or reset link as .zone/links keeps it.
type welcomeLink struct {
	Hash    string    `json:"hash"`            // hashToken of the link's token
	User    string    `json:"user"`            // "" for a sign-up: they choose it
	Kind    string    `json:"kind"`            // "invite", "reset" or "signup" (signup.go)
	Email   string    `json:"email,omitempty"` // a sign-up's address
	Role    string    `json:"role,omitempty"`
	By      string    `json:"by,omitempty"`
	Expires time.Time `json:"expires"`
}

func (wk *Wiki) linksPath() string { return wk.statePath("links") }

// readLinks: the links that still work, oldest first.
func (wk *Wiki) readLinks() ([]welcomeLink, error) {
	b, err := os.ReadFile(wk.linksPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []welcomeLink
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(stateDirIn(wk.cfg.Data))+"/links", err)
	}
	return slices.DeleteFunc(all, func(l welcomeLink) bool { return !wk.now().Before(l.Expires) }), nil
}

// changeLinks reads the links, lets change edit them, and writes them back
// whole (expired ones gone), owner-only.
func (wk *Wiki) changeLinks(change func(links []welcomeLink) ([]welcomeLink, error)) error {
	wk.linksMu.Lock()
	defer wk.linksMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(wk.linksPath()), 0o777); err != nil {
		return err
	}
	unlock, err := lockFile(wk.linksPath() + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	links, err := wk.readLinks()
	if err != nil {
		return err
	}
	if links, err = change(links); err != nil {
		return err
	}
	if links == nil {
		links = []welcomeLink{}
	}
	b, _ := json.MarshalIndent(links, "", "  ")
	return settingsfile.Write(wk.linksPath(), string(b)+"\n")
}

// linkFor: the open link for name, nil if there is none.
func linkFor(links []welcomeLink, name string) *welcomeLink {
	for i := range links {
		if links[i].User == name {
			return &links[i]
		}
	}
	return nil
}

// makeLink makes a link for name (an invite with its role, or a reset) by
// the admin by, replacing an open one for name; it returns the token, to
// show once. An invite is for a name no user has, a reset for a user there.
func (wk *Wiki) makeLink(s *Settings, kind, name, role, by string) (string, error) {
	switch {
	case !userNameRE.MatchString(name):
		return "", fmt.Errorf("%q isn't a user name. Use lowercase letters, digits and hyphens (e.g. alice, mary-ann).", name)
	case s.Users == nil:
		return "", errors.New("this wiki has no users: add the first one on the host (zonewiki user add NAME).")
	case kind == "invite" && reservedNames[name]:
		return "", errors.New(reservedNameMsg(name).String())
	case kind == "invite" && s.Users[name] != nil:
		return "", fmt.Errorf("%s is a user already. For a new password, make them a reset link.", name)
	case kind == "invite" && !slices.Contains(roles, role):
		return "", fmt.Errorf("%q isn't a role. Use admin, editor or viewer.", role)
	case kind == "reset" && s.Users[name] == nil:
		return "", fmt.Errorf("there is no user %s.", name)
	}
	token := newToken()
	lifetime := inviteLifetime
	if kind == "reset" {
		lifetime, role = resetLifetime, ""
	}
	err := wk.changeLinks(func(links []welcomeLink) ([]welcomeLink, error) {
		links = slices.DeleteFunc(links, func(l welcomeLink) bool { return l.User == name })
		return append(links, welcomeLink{Hash: hashToken(token), User: name, Kind: kind, Role: role, By: by,
			Expires: wk.now().Add(lifetime).UTC().Truncate(time.Second)}), nil
	})
	return token, err
}

// revokeLink deletes name's open link; false if there was none.
func (wk *Wiki) revokeLink(name string) (found bool, err error) {
	err = wk.changeLinks(func(links []welcomeLink) ([]welcomeLink, error) {
		n := len(links)
		links = slices.DeleteFunc(links, func(l welcomeLink) bool { return l.User == name })
		found = len(links) < n
		return links, nil
	})
	return found, err
}

// madeByAdmin: the link is as good as who made it: an admin still, or the
// host (By "": zonewiki user invite or reset, and a sign-up's, which
// Zonewiki made). A link gives what its maker may give, so one whose maker
// was demoted, disabled or removed since lets no one in (an invite as an
// admin least of all).
func madeByAdmin(s *Settings, l welcomeLink) bool { return l.By == "" || s.isAdmin(l.By) }

// endFormerAdminsLinks drops the links whose maker is no admin in s, for
// good: made admin again, they don't bring them back. At start and with
// every change of the settings (applySettings), whoever made it.
func (wk *Wiki) endFormerAdminsLinks(s *Settings) {
	stale := func(l welcomeLink) bool { return !madeByAdmin(s, l) }
	if links, err := wk.readLinks(); err != nil || !slices.ContainsFunc(links, stale) {
		return
	}
	if err := wk.changeLinks(func(links []welcomeLink) ([]welcomeLink, error) {
		return slices.DeleteFunc(links, stale), nil
	}); err != nil {
		logf("ending the links of who is no admin any more: %v", err)
	}
}

// findLink: the open link token opens, nil if none does (wrong, used,
// expired or made by who is no admin any more: the same).
func (wk *Wiki) findLink(token string) *welcomeLink {
	if token == "" {
		return nil
	}
	links, err := wk.readLinks()
	if err != nil {
		logf("%v", err)
		return nil
	}
	for i := range links {
		if tokenMatches(token, links[i].Hash) && madeByAdmin(wk.settings(), links[i]) {
			return &links[i]
		}
	}
	return nil
}

// linkURL: the link as the admin copies it: on base (the base-url
// setting), or the address the admin's request came in on (r nil: the
// path alone).
func linkURL(base string, r *http.Request, token string) string {
	return siteURL(base, r, "/welcome/"+token)
}

// A stolen admin session could fill the list with links: at most
// linksPerHour per admin in an hour. In memory: a restart forgets.
const linksPerHour = 10

// mayMakeLink counts a link by admin; false when they made linksPerHour
// in the last hour.
func (wk *Wiki) mayMakeLink(admin string) bool { return wk.linksMade.take(wk, admin) }

// useLink: the link's change (the user added, or their new password) in
// the settings file (logged as the user's: they chose it), and
// the link gone; the password's hash, for the session.
func (wk *Wiki) useLink(link *welcomeLink, password string) (string, error) {
	hash := hashPassword(password)
	err := wk.changeSettings(link.User, func(f *settingsfile.File) error {
		exists := f.User(link.User) != nil
		switch {
		case link.Kind == "invite" && exists:
			return errors.New("there is a user " + link.User + " already. Ask whoever sent the link.")
		case link.Kind == "reset" && !exists:
			return errors.New("there is no user " + link.User + " any more. Ask whoever sent the link.")
		case len(f.Users) == 0:
			return errors.New("this wiki has no users any more. Ask whoever sent the link.")
		}
		f.Set(link.User, "password", hash)
		if link.Kind == "invite" && link.Role != "" && link.Role != roleEditor {
			f.Set(link.User, "role", link.Role)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if _, err := wk.revokeLink(link.User); err != nil {
		logf("removing %s's link: %v", link.User, err)
	}
	if link.Kind == "reset" {
		// Whoever needed a reset may have lost the account to someone: the
		// assistants allowed in their name are let go with the sessions.
		wk.revokeGrantsOf(link.User)
	}
	return hash, nil
}
