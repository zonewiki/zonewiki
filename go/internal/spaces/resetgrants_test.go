package spaces

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
)

// resetGrantsWiki: alice an admin, bob with an assistant's connection and
// a reset link alice made for him.
func resetGrantsWiki(t *testing.T) (*spacesTestWiki, *WelcomeLink) {
	t.Helper()
	wk, _ := spacesConfig(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	if _, _, err := wk.NewGrant("bob", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	token, err := wk.MakeLink(wk.Settings(), "reset", "bob", "", "alice")
	if err != nil {
		t.Fatal(err)
	}
	link := wk.FindLink(token)
	if link == nil {
		t.Fatal("no link")
	}
	return wk, link
}

// resetGrantsKept: bob's password is still the old one, his link still
// opens, so he can try again.
func resetGrantsKept(t *testing.T, wk *spacesTestWiki, link *WelcomeLink) {
	t.Helper()
	if !people.CheckPassword("bob-pw", wk.Settings().Users["bob"].PasswordHash) {
		t.Error("the password changed")
	}
	if links, _ := wk.ReadLinks(); len(links) != 1 || links[0].Hash != link.Hash {
		t.Errorf("links: %+v", links)
	}
}

// A reset whose connections can't be ended is refused with nothing
// changed: else the connections made in the user's name (maybe by whoever
// took the account) lived on under the new password. Tried again once
// the file can be written, it ends them.
func TestAResetThatCantEndTheConnectionsChangesNoPassword(t *testing.T) {
	wk, link := resetGrantsWiki(t)
	path := wk.GrantsPath()
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.UseLink(link, "new-password"); err == nil {
		t.Error("the reset went through")
	}
	resetGrantsKept(t, wk, link)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".aside", path); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.UseLink(link, "new-password"); err != nil {
		t.Fatal(err)
	}
	if grants, err := wk.ReadGrants(); err != nil || len(grants) != 0 {
		t.Errorf("connections left: %+v, %v", grants, err)
	}
	if !people.CheckPassword("new-password", wk.Settings().Users["bob"].PasswordHash) {
		t.Error("the password didn't change")
	}
}

// A reset whose link can't be removed is refused too: else the link
// opened again, and set another password later.
func TestAResetThatCantRemoveItsLinkChangesNoPassword(t *testing.T) {
	wk, link := resetGrantsWiki(t)
	lock := wk.linksPath() + ".lock"
	if err := os.Remove(lock); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.UseLink(link, "new-password"); err == nil {
		t.Error("the reset went through")
	}
	resetGrantsKept(t, wk, link)
}

// resetGrantsInWindow: do runs once, as soon as a reset has ended bob's
// connections and before its password is written (asked through the
// clock, which the link's removal reads in between).
func resetGrantsInWindow(t *testing.T, wk *spacesTestWiki, do func()) {
	t.Helper()
	// The file itself, not ReadGrants: that asks the clock, under the
	// connections' lock too.
	done := false
	wk.Clock = func() time.Time {
		if b, err := os.ReadFile(wk.GrantsPath()); !done && err == nil && !strings.Contains(string(b), `"bob"`) {
			done = true
			do()
		}
		return time.Now()
	}
	t.Cleanup(func() {
		if !done {
			t.Error("the window was never reached")
		}
	})
}

// A connection allowed while the reset's password was written (with the
// old one, still in effect) is ended after the write.
func TestAConnectionAllowedDuringAResetEndsWithIt(t *testing.T) {
	wk, link := resetGrantsWiki(t)
	resetGrantsInWindow(t, wk, func() {
		if _, _, err := wk.NewGrant("bob", "W", people.HashToken("w"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
			t.Error(err)
		}
	})
	if _, err := wk.UseLink(link, "new-password"); err != nil {
		t.Fatal(err)
	}
	if grants, err := wk.ReadGrants(); err != nil || len(grants) != 0 {
		t.Errorf("connections left: %+v, %v", grants, err)
	}
}

// One whose ending after the write fails is logged; the reset stands (its
// password is written, the connections from before it ended).
func TestAFailedEndingAfterAResetIsLogged(t *testing.T) {
	wk, link := resetGrantsWiki(t)
	path := wk.GrantsPath()
	resetGrantsInWindow(t, wk, func() {
		if err := os.Remove(path); err != nil {
			t.Error(err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Error(err)
		}
	})
	var err error
	got := spacesStderrOf(t, func() { _, err = wk.UseLink(link, "new-password") })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "ending bob's connections") {
		t.Errorf("log: %q", got)
	}
	if !people.CheckPassword("new-password", wk.Settings().Users["bob"].PasswordHash) {
		t.Error("the password didn't change")
	}
}

// A reset refused after its link was used up (the settings changed
// meanwhile) says to ask for a new link: trying again can't work.
func TestAResetRefusedAfterItsLinkWentSaysToAskForANewOne(t *testing.T) {
	wk, link := resetGrantsWiki(t)
	resetGrantsInWindow(t, wk, func() {
		f, err := os.OpenFile(wk.Store.ConfigPath(), os.O_APPEND|os.O_WRONLY, 0)
		if err == nil {
			_, err = f.WriteString("# changed meanwhile\n")
			f.Close()
		}
		if err != nil {
			t.Error(err)
		}
	})
	_, err := wk.UseLink(link, "new-password")
	if err == nil || !strings.Contains(err.Error(), "new link") || strings.Contains(err.Error(), "Try again") {
		t.Errorf("err: %v", err)
	}
	if !people.CheckPassword("bob-pw", wk.Settings().Users["bob"].PasswordHash) {
		t.Error("the password changed")
	}
}

// A reset whose link is gone by the time it would use it up (a second use
// of the same link at once) is refused.
func TestAResetWhoseLinkIsGoneIsRefused(t *testing.T) {
	wk, _ := resetGrantsWiki(t)
	if _, err := wk.RevokeLink("bob"); err != nil {
		t.Fatal(err)
	}
	if err := wk.resetEnds("bob"); err == nil {
		t.Error("ended without its link")
	}
}

// A reset refused after its link was used up says the password wasn't set
// only where the change was taken back: where the reload refused it and
// the take-back failed too, it may be in the file.
func TestAResetRefusedAfterUseSaysWhetherThePasswordMayBeSet(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		says string
	}{
		"taken back":          {&SettingsRefused{errors.New("naming")}, "wasn't set"},
		"take-back failed":    {fmt.Errorf("refused (naming), %w", takeBackFailed{errors.New("changed since")}), "may have been set"},
		"settings moved":      {fmt.Errorf("not changed: %w. Try again.", errSettingsMoved), "wasn't set"},
		"its edit refused it": {errors.New("there is no user bob any more."), "wasn't set"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := resetRefusedAfterUse("bob", c.err); !strings.Contains(err.Error(), c.says) || !strings.Contains(err.Error(), "new link") {
				t.Errorf("says %q", err)
			}
		})
	}
}
