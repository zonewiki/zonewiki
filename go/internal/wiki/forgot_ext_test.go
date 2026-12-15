package wiki_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/spaces"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A mailed reset goes to the confirmed address with its link on base-url,
// is kept as mailed with no maker, and replaces the user's open link.
func TestMailResetMailsTheConfirmedAddress(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "bob")
	wk.Cfg.Mail = wiki.MailConfig{Spool: true}
	s := wk.Settings()
	s.BaseURL, s.Users["bob"].Email = "https://wiki.example.org", "bob@example.org"
	if _, err := wk.Spaces.MakeLink(s, "reset", "bob", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := wk.Spaces.MailReset(s, s.Users["bob"]); err != nil {
		t.Fatal(err)
	}
	outbox := filepath.Join(wk.Cfg.Data, ".zone", "outbox")
	files, _ := os.ReadDir(outbox)
	if len(files) != 1 {
		t.Fatalf("%d mails", len(files))
	}
	b, _ := os.ReadFile(filepath.Join(outbox, files[0].Name()))
	var mail struct{ To, Body string }
	_ = json.Unmarshal(b, &mail)
	if mail.To != "bob@example.org" || !strings.Contains(mail.Body, "\n\nhttps://wiki.example.org/welcome/") ||
		!strings.Contains(mail.Body, "the user bob") {
		t.Errorf("the mail: %+v", mail)
	}
	links, _ := wk.Spaces.ReadLinks()
	if len(links) != 1 || !links[0].Mailed || links[0].By != "" || links[0].Kind != "reset" || links[0].Email != "bob@example.org" {
		t.Fatalf("the links: %+v", links)
	}
	// It holds while bob may have it at that address (LinkHolds).
	bob := s.Users["bob"]
	for i, change := range []func(){
		func() { bob.Email = "BOB@example.org" }, // the same address
		func() { bob.Email = "bob@example.net" },
		func() { bob.Email, bob.Disabled = "bob@example.org", true },
		func() { bob.Disabled, bob.Shared = false, true },
		func() { delete(s.Users, "bob") },
	} {
		change()
		if holds := spaces.LinkHolds(s, links[0]); holds != (i == 0) {
			t.Errorf("change %d: holds %v", i, holds)
		}
	}
}

// Who a reset by mail goes to: the user named as the login names them,
// with a confirmed address, not shared, disabled or waiting; nobody else.
func TestResetTargetNamesOnlyWhoMayHaveALink(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "bob", "dan", "eve", "pat", "sam", "una")
	us := wk.Settings().Users
	us["bob"].Email = "bob@example.org"
	us["dan"].Email, us["dan"].Shared = "dan@example.org", true
	us["eve"].Email, us["eve"].Disabled = "eve@example.org", true
	us["pat"].Email, us["pat"].Disabled, us["pat"].Pending = "pat@example.org", true, true
	us["sam"].EmailPending = "sam@example.org"
	for typed, want := range map[string]string{
		"bob": "bob", " Bob ": "bob", "bob@example.org": "bob", "BOB@Example.ORG ": "bob",
		"dan": "", "dan@example.org": "", "eve": "", "pat": "", "sam": "", "sam@example.org": "",
		"una": "", "nobody": "", "nobody@example.org": "", "": "", strings.Repeat("b", 400): "",
	} {
		got := ""
		if u := spaces.ResetTarget(wk.Settings(), typed); u != nil {
			got = u.Name
		}
		if got != want {
			t.Errorf("%q names %q, want %q", typed, got, want)
		}
	}
}

// A reset by mail names no one where the settings have no users.
func TestResetTargetWithoutUsersIsNoOne(t *testing.T) {
	s := &wiki.Settings{}
	for _, typed := range []string{"bob", "bob@example.org", ""} {
		if u := spaces.ResetTarget(s, typed); u != nil {
			t.Errorf("%q names %q", typed, u.Name)
		}
	}
}
