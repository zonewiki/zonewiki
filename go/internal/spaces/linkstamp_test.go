package spaces

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// linkStampUser: a user's section of a settings file, with a password's
// hash of its own (a new salt) each time.
func linkStampUser(name, more string) string {
	return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
}

// linkStampReset: spaces with alice an admin and bob, and the token of
// bob's reset link, made by by ("": the host).
func linkStampReset(t *testing.T, by string) (wk *spacesTestWiki, path, alice, token string) {
	t.Helper()
	alice = linkStampUser("alice", "role = admin\n")
	wk, path = spacesConfig(t, alice+linkStampUser("bob", ""))
	token, err := wk.MakeLink(wk.Settings(), "reset", "bob", "", by)
	if err != nil {
		t.Fatal(err)
	}
	if linkOf(t, wk, token) == nil {
		t.Fatal("a new reset link doesn't open")
	}
	return wk, path, alice, token
}

// linkOf: the link token opens in wk (FindLink), whose links can be read.
func linkOf(t *testing.T, wk *spacesTestWiki, token string) *WelcomeLink {
	t.Helper()
	link, err := wk.FindLink(token)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

// linkStampByHand: the settings file written by hand, and taken.
func linkStampByHand(t *testing.T, wk *spacesTestWiki, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
}

// A reset link is for the account it was made for: bob taken out of the
// settings file by hand and another bob added, the first one's link
// neither opens nor, opened before, sets the new bob's password, whether
// Zonewiki saw the file without him or not, and whoever made the link.
func TestAResetLinkIsNotForALaterUserOfTheName(t *testing.T) {
	for _, c := range []struct {
		name, by string
		seenGone bool
	}{{"an admin's", "alice", true}, {"the host's", "", true}, {"added again before a look", "alice", false}} {
		t.Run(c.name, func(t *testing.T) {
			wk, path, alice, token := linkStampReset(t, c.by)
			link := linkOf(t, wk, token)
			if c.seenGone {
				linkStampByHand(t, wk, path, alice)
				if linkOf(t, wk, token) != nil {
					t.Error("the link of a user who is gone opens")
				}
			}
			linkStampByHand(t, wk, path, alice+linkStampUser("bob", ""))
			if linkOf(t, wk, token) != nil {
				t.Error("the former bob's link opens for the new bob")
			}
			if _, err := wk.UseLink(link, "taken-over"); err == nil || !strings.Contains(err.Error(), "for a new one") {
				t.Errorf("the former bob's link used: %v", err)
			}
			if !people.CheckPassword("bob-pw", wk.Settings().Users["bob"].PasswordHash) {
				t.Error("the former bob's link set the new bob's password")
			}
		})
	}
}

// A password set after the link was made ends it; the settings changed
// otherwise, bob's role too, leave it. Used once, it is gone.
func TestAResetLinkEndsWithThePasswordItWasMadeFor(t *testing.T) {
	wk, _, _, token := linkStampReset(t, "alice")
	set := func(key, value string) {
		t.Helper()
		if err := wk.ChangeSettings("", func(f *settingsfile.File) error { f.Set("bob", key, value); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	set("role", "viewer")
	link := linkOf(t, wk, token)
	if link == nil {
		t.Fatal("bob's link ended with a change of his role")
	}
	if _, err := wk.UseLink(link, "bobs-second"); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.UseLink(link, "bobs-third"); err == nil {
		t.Error("the link was used twice")
	}
	token, err := wk.MakeLink(wk.Settings(), "reset", "bob", "", "alice")
	if err != nil {
		t.Fatal(err)
	}
	set("password", people.HashPassword("bobs-own"))
	if linkOf(t, wk, token) != nil {
		t.Error("a link made before bob's new password opens after it")
	}
}

// .zone/links holds a stamp of the password's hash, never the hash. A
// reset link without one, an older release's, doesn't open; an invite has
// none, and opens.
func TestResetLinksKeepAStampAndInvitesNone(t *testing.T) {
	wk, _, _, token := linkStampReset(t, "alice")
	invite, err := wk.MakeLink(wk.Settings(), "invite", "carol", people.RoleEditor, "alice")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(wk.linksPath())
	if err != nil {
		t.Fatal(err)
	}
	hash := wk.Settings().Users["bob"].PasswordHash
	if key := hash[strings.LastIndex(hash, ":")+1:]; strings.Contains(string(b), key) {
		t.Error("the links' file holds the password's hash")
	}
	if n := strings.Count(string(b), `"stamp"`); n != 1 {
		t.Errorf("%d stamps in the links' file, want the reset's alone", n)
	}
	if err := wk.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
		for i := range links {
			links[i].Stamp = ""
		}
		return links, nil
	}); err != nil {
		t.Fatal(err)
	}
	if linkOf(t, wk, token) != nil {
		t.Error("a reset link without a stamp opens")
	}
	if linkOf(t, wk, invite) == nil {
		t.Error("an invite doesn't open")
	}
}
