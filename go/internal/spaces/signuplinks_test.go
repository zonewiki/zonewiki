package spaces

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/plaintest"
)

// The links tell which names invites hold: where they can't be read, a
// sign-up is refused, before anything is said of its name; why is in the
// log, not said to whoever has the link.
func TestASignupIsRefusedWhileTheLinksCantBeRead(t *testing.T) {
	wk := testSpaces(t, nil)
	if err := wk.NoteRemoved("carol"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wk.linksPath(), []byte("[{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	log := plaintest.StderrOf(t, func() { _, _, err = wk.UseSignup(&WelcomeLink{Kind: "signup"}, "carol", "carol-pw-12") })
	linkRefusedPlainly(t, err, log, "couldn't be saved just now", "/links: ")
}

// signupLinksOpen: link is still among the open links.
func signupLinksOpen(t *testing.T, wk *spacesTestWiki, link WelcomeLink) bool {
	t.Helper()
	links, err := wk.ReadLinks()
	if err != nil {
		t.Fatal(err)
	}
	return len(links) == 1 && links[0].Hash == link.Hash
}

// A sign-up the host's older text was saved over made no user: it says so,
// and the same link and name make the account when tried again.
func TestASignupSavedOverIsRefusedAndTriedAgainWithItsLink(t *testing.T) {
	wk, _ := spacesConfig(t, "base-url = https://wiki.example.org\n"+linkStampUser("alice", "role = admin\n"))
	link := spacesSignupLink(t, wk)
	var err error
	log := plaintest.StderrOf(t, func() {
		_, err = resetGrantsInWindow(t, wk, &link, func(old, _ string) { resetGrantsWrite(t, wk, old+"# a note\n") })
	})
	linkRefusedPlainly(t, err, log, "your account wasn't made", "carol's signup link")
	if !strings.Contains(err.Error(), "Try again") || strings.Contains(err.Error(), link.Email) {
		t.Errorf("says %v", err)
	}
	if wk.Settings().Users["carol"] != nil || !signupLinksOpen(t, wk, link) {
		t.Fatal("carol is there, or her link is gone")
	}
	hash, _, err := wk.UseSignup(&link, "carol", "new-password")
	if err != nil || !hasPassword(wk.Settings().Users["carol"], hash) || signupLinksOpen(t, wk, link) {
		t.Errorf("again: %v", err)
	}
}

// One whose file the host broke at that moment says that it may have
// worked; its link stays, and makes no second account once the file is
// mended with the first in it.
func TestASignupWhoseFileBreaksMakesOneAccountAtMost(t *testing.T) {
	wk, _ := spacesConfig(t, "base-url = https://wiki.example.org\n"+linkStampUser("alice", "role = admin\n"))
	link, made := spacesSignupLink(t, wk), ""
	var err error
	log := plaintest.StderrOf(t, func() {
		_, err = resetGrantsInWindow(t, wk, &link, func(_, now string) {
			made = now
			resetGrantsWrite(t, wk, "[user\n"+now)
		})
	})
	linkRefusedPlainly(t, err, log, "may have been set", "it may hold the change")
	if !signupLinksOpen(t, wk, link) {
		t.Error("the link is gone")
	}
	resetGrantsWrite(t, wk, made+"# mended\n")
	if err := wk.takeSettingsNow(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := wk.UseSignup(&link, "carol-two", "new-password"); err == nil || !strings.Contains(err.Error(), "an account with your address already") {
		t.Errorf("a second account: %v", err)
	}
	if u := wk.Settings().Users; u["carol"] == nil || u["carol-two"] != nil {
		t.Error("carol isn't there, or a second account is")
	}
}
