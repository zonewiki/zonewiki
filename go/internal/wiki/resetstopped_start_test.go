package wiki

import (
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
)

// resetStopped: a wiki with bob, a reset link alice made for him and, with
// connected, an assistant's connection of his; and the settings file's text
// with a new password for him, as a reset wrote it before it was stopped.
// alice's role is alicesRole in it.
func resetStopped(t *testing.T, connected bool, alicesRole string) (wk *Wiki, reset string) {
	t.Helper()
	users := func(role, bobs string) string {
		return "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = " + role + "\n" +
			"[user carol]\npassword = " + people.HashPassword("carol-pw") + "\nrole = admin\n" +
			"[user bob]\npassword = " + people.HashPassword(bobs) + "\n"
	}
	wk, _ = configWiki(t, users(people.RoleAdmin, "bob-pw"))
	if _, err := wk.Spaces.MakeLink(wk.Store.Settings(), "reset", "bob", "", "alice"); err != nil {
		t.Fatal(err)
	}
	if connected {
		if _, _, err := wk.Access.NewGrant("bob", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	return wk, users(alicesRole, "new-password")
}

// resetStoppedLeft: how many connections and links are left.
func resetStoppedLeft(t *testing.T, wk *Wiki, when string, grants, links int) {
	t.Helper()
	g, gerr := wk.Access.ReadGrants()
	l, lerr := wk.Spaces.ReadLinks()
	if gerr != nil || lerr != nil || len(g) != grants || len(l) != links {
		t.Errorf("%s: connections %+v (%v), links %+v (%v), want %d and %d", when, g, gerr, l, lerr, grants, links)
	}
}

// A reset stopped once its password was written is finished by the next
// start: the connections and share links from before it and its link end,
// whether or not they had ended already; another user's share link stays.
func TestAStartFinishesAResetStoppedHalfway(t *testing.T) {
	for name, connected := range map[string]bool{"before what was made ended": true, "before the link went": false} {
		t.Run(name, func(t *testing.T) {
			wk, reset := resetStopped(t, connected, people.RoleAdmin)
			wk.Store.Cfg.ShareLinks = true // off, a start ends every one
			if sharesLeft(t, wk, "alice"); connected {
				sharesLeft(t, wk, "alice", "bob")
			}
			wk = grantsLaterStart(t, wk, reset)
			resetStoppedLeft(t, wk, "after the start", 0, 0)
			if shares, err := wk.Access.Shares(); err != nil || len(shares) != 1 || shares[0].By != "alice" {
				t.Errorf("share links after the start: %+v, %v; want alice's alone", shares, err)
			}
		})
	}
}

// A start that can't end them keeps the link that says so, though the
// admin who made it is one no longer: the next start ends both.
func TestAStartThatCantFinishAResetKeepsItsLink(t *testing.T) {
	wk, reset := resetStopped(t, true, people.RoleEditor)
	path := wk.Access.GrantsPath()
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	wk = grantsLaterStart(t, wk, reset)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".aside", path); err != nil {
		t.Fatal(err)
	}
	resetStoppedLeft(t, wk, "after the first start", 1, 1)
	wk = grantsLaterStart(t, wk, reset)
	resetStoppedLeft(t, wk, "after the next", 0, 0)
}
