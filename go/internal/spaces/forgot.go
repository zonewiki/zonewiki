// Forgot your password (docs/spec/users.md, Forgot your password): where
// the deployment has mail, the wiki users and base-url, a user asks for a
// reset link by mail at /password/forgot and gets it at their confirmed
// address. The link is a reset link as an admin's (links.go), with no
// maker and marked mailed. The page and the limits are forgotweb.go's.

package spaces

import (
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// ResetByMailOn: a user may ask for a reset link by mail: the deployment
// has mail, the wiki has users, and base-url says the wiki's address, which
// the mail's link is on (never the address a request came in on).
func (sps *Spaces) ResetByMailOn(s *people.Settings) bool {
	return sps.Cfg.Mail.On() && s.Users != nil && s.BaseURL != ""
}

// ResetTarget: the user typed names, as the login reads it (with an @ the
// user whose confirmed address it is, else a user name), if they may have
// a reset link mailed (ResetMailable, links.go); nil otherwise.
func ResetTarget(s *people.Settings, typed string) *people.User {
	if len(typed) > 320 {
		return nil
	}
	u := s.Users[strings.ToLower(strings.TrimSpace(typed))]
	if strings.Contains(typed, "@") {
		u = s.UserByEmail(typed)
	}
	if u == nil || !ResetMailable(u) {
		return nil
	}
	return u
}

// MailReset makes u a reset link, replacing their open one, and mails it
// to their confirmed address; a mail that can't be sent takes the link
// back.
func (sps *Spaces) MailReset(s *people.Settings, u *people.User) error {
	token, err := sps.makeLink(s, "reset", u.Name, "", "", u.Email)
	if err != nil {
		return err
	}
	err = sps.SendMail(sps.Cfg.Mail, u.Email, "A new password on "+store.AppName, fmt.Sprintf(
		"Someone, maybe you, asked for a new password for the user %s on %s (%s).\n\n"+
			"To choose one, open this link within 24 hours; it works once:\n\n%s\n\n"+
			"If it wasn't you, you can ignore this mail: nothing has changed, and your password stays as it is.\n",
		u.Name, store.AppName, s.BaseURL, LinkURL(s.BaseURL, token)))
	if err != nil {
		if err := sps.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
			return slices.DeleteFunc(links, func(l WelcomeLink) bool { return l.Hash == people.HashToken(token) }), nil
		}); err != nil {
			oplog.Logf("taking back the reset link for %s: %v", u.Name, err)
		}
	}
	return err
}

// forgotHint: what sign-up's mail to an address with an account says of a
// forgotten password: the page that mails a reset link where u may have
// one, else to ask an admin.
func (sps *Spaces) forgotHint(s *people.Settings, u *people.User) string {
	if sps.ResetByMailOn(s) && ResetMailable(u) {
		return "If you forgot your password, get a new one at " + s.BaseURL + "/password/forgot\n"
	}
	return "If you forgot your password, ask an admin of the wiki for a new one.\n"
}
