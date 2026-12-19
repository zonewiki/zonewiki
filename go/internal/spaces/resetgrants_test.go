package spaces

import (
	"os"
	"testing"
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
