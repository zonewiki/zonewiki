package spaces

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
)

// inviteSettledWiki: a wiki of the admin alice with open invites for bob
// and carol, and its settings with bob a user too, as a hand edit adds him.
func inviteSettledWiki(t *testing.T) (wk *spacesTestWiki, without, with func() *people.Settings) {
	t.Helper()
	wk, _ = spacesConfig(t, linkStampUser("alice", "role = admin\n"))
	for _, name := range []string{"bob", "carol"} {
		if _, err := wk.MakeLink(wk.Settings(), "invite", name, people.RoleEditor, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	set := func(text string) func() *people.Settings {
		return func() *people.Settings { // read anew each time: another file, as after an edit
			f, err := people.ParseConfig(text)
			if err != nil {
				t.Fatal(err)
			}
			s, err := people.LoadSettings(f)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
	}
	alice := linkStampUser("alice", "role = admin\n")
	return wk, set(alice), set(alice + linkStampUser("bob", ""))
}

// invitesOpen: whom the open links are for, oldest first.
func invitesOpen(t *testing.T, wk *spacesTestWiki) string {
	t.Helper()
	links, err := wk.ReadLinks()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, l := range links {
		names = append(names, l.User)
	}
	return strings.Join(names, " ")
}

// An invite ends as its name becomes a user by a hand edit, so none opens
// once a hand edit takes that user out again; who is no user yet keeps
// theirs through both.
func TestAnInviteEndsAsItsNameIsAUserByHand(t *testing.T) {
	wk, without, with := inviteSettledWiki(t)
	wk.PutInEffect(with())()
	if open := invitesOpen(t, wk); open != "carol" {
		t.Errorf("bob a user: links for %q, want carol's alone", open)
	}
	wk.PutInEffect(without())()
	if open := invitesOpen(t, wk); open != "carol" {
		t.Errorf("bob taken out: links for %q, want carol's alone", open)
	}
}

// A look's sweep may run late, after the user was removed and invited
// anew: it goes by the settings in effect, so the new invite stays,
// whichever sets the sweep was handed.
func TestALateSweepKeepsTheInviteOfAUserRemoved(t *testing.T) {
	wk, without, with := inviteSettledWiki(t)
	had, gone := with(), without()
	added := wk.PutInEffect(had)
	removed := wk.PutInEffect(gone)
	if _, err := wk.MakeLink(wk.Settings(), "invite", "bob", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		removed()
		added()
	}
	if open := invitesOpen(t, wk); open != "carol bob" {
		t.Errorf("links for %q, want carol's and bob's new one", open)
	}
}

// The links unreadable as the user is added: logged, and the next change of
// the settings ends the invite.
func TestAnInviteLeftByAFailedSweepEndsWithTheNextChange(t *testing.T) {
	wk, _, with := inviteSettledWiki(t)
	endingsRemovedWhileUnreadable(t, wk.linksPath(), func() { wk.PutInEffect(with())() })
	if open := invitesOpen(t, wk); open != "bob carol" {
		t.Fatalf("links for %q", open)
	}
	lock := wk.linksPath() + ".lock"
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	if log := plaintest.StderrOf(t, func() { wk.PutInEffect(with())() }); !strings.Contains(log, "links.lock") {
		t.Errorf("a file that can't be written isn't logged: %q", log)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	wk.PutInEffect(with())()
	if open := invitesOpen(t, wk); open != "carol" {
		t.Errorf("after the next change: links for %q, want carol's alone", open)
	}
}

// An invite judged under the settings before its name was a user, and
// written after they took effect, isn't made: no sweep would look at it.
func TestAnInviteWrittenAfterItsNameIsAUserIsNotMade(t *testing.T) {
	wk, _, with := inviteSettledWiki(t)
	before := wk.Settings()
	wk.PutInEffect(with())()
	if _, err := wk.MakeLink(before, "invite", "bob", people.RoleEditor, "alice"); err == nil || !strings.Contains(err.Error(), "bob is a user already") {
		t.Errorf("made for who is a user: %v", err)
	}
	if open := invitesOpen(t, wk); open != "carol" {
		t.Errorf("links for %q, want carol's alone", open)
	}
}
