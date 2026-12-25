package spaces

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
)

// linkRefusedPlainly: err, what a link's use was refused with, holds says
// and nothing of the settings file or the server; why is in the log.
func linkRefusedPlainly(t *testing.T, err error, log, says, why string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), says) {
		t.Fatalf("says %v, want %q", err, says)
	}
	for _, secret := range []string{"dave", "bob@example.org", "line ", people.ConfigName(), "grants", string(os.PathSeparator)} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("names %q: %v", secret, err)
		}
	}
	if !strings.Contains(log, why) {
		t.Errorf("the log doesn't say %q: %q", why, log)
	}
}

// Whoever holds a link (reset, invite or sign-up) needn't be an admin, nor
// a user: a settings file with an error, whose words name users and their
// addresses, refuses the link's use with a plain sentence, the error in the
// log; the link still works once the file is mended.
func TestALinksHolderIsntToldWhatIsWrongInTheSettings(t *testing.T) {
	const twice = "bob@example.org"
	for _, kind := range []string{"reset", "invite", "signup"} {
		t.Run(kind, func(t *testing.T) {
			wk, _ := spacesConfig(t, "base-url = https://wiki.example.org\n"+linkStampUser("alice", "role = admin\n")+linkStampUser("bob", "email = "+twice+"\n"))
			use := func(link *WelcomeLink) (string, error) { return wk.UseLink(link, "new-password") }
			var link *WelcomeLink
			switch kind {
			case "signup":
				signup := spacesSignupLink(t, wk)
				link, use = &signup, func(link *WelcomeLink) (string, error) {
					hash, _, err := wk.UseSignup(link, "carol", "new-password")
					return hash, err
				}
			default:
				token, err := wk.MakeLink(wk.Settings(), kind, map[string]string{"reset": "bob", "invite": "carol"}[kind], people.RoleEditor, "alice")
				if err != nil {
					t.Fatal(err)
				}
				link = linkOf(t, wk, token)
			}
			good := resetGrantsText(t, wk)
			resetGrantsWrite(t, wk, good+linkStampUser("dave", "email = "+twice+"\n"))
			var err error
			log := plaintest.StderrOf(t, func() { _, err = use(link) })
			linkRefusedPlainly(t, err, log, "couldn't be saved just now", twice)
			if !strings.Contains(err.Error(), "its log") || !strings.Contains(err.Error(), "still works") {
				t.Errorf("says %v", err)
			}
			resetGrantsWrite(t, wk, good+"# mended\n")
			if hash, err := use(link); err != nil || !hasPassword(wk.Settings().Users[link.User], hash) && kind != "signup" {
				t.Errorf("mended: %v", err)
			}
		})
	}
}

// Nor where the file breaks as an invite's change is written, nor of the
// connections' file a reset couldn't write.
func TestALinksHolderIsToldNoFileOfTheServers(t *testing.T) {
	wk, reset := resetGrantsWiki(t)
	mend := resetGrantsNoWrites(t, wk.GrantsPath())
	var err error
	log := plaintest.StderrOf(t, func() { _, err = wk.UseLink(reset, "new-password") })
	linkRefusedPlainly(t, err, log, "couldn't be saved just now", wk.GrantsPath())
	mend()

	token, err := wk.MakeLink(wk.Settings(), "invite", "carol", people.RoleEditor, "alice")
	if err != nil {
		t.Fatal(err)
	}
	log = plaintest.StderrOf(t, func() {
		_, err = resetGrantsInWindow(t, wk, linkOf(t, wk, token), func(_, now string) { resetGrantsWrite(t, wk, now+"[user dave\n") })
	})
	linkRefusedPlainly(t, err, log, "may have been set", "line ")
}

// What a link's holder can act on is said to them as it is: the file, as
// it is when the link's change is written, has the name or the address
// already, or takes no sign-up; not that the link still works.
func TestALinksHolderIsToldWhatTheyCanMend(t *testing.T) {
	const base = "base-url = https://wiki.example.org\n"
	alice := linkStampUser("alice", "role = admin\n")
	for name, c := range map[string]struct{ kind, file, says string }{
		"invite, name there":      {"invite", base + alice + linkStampUser("carol", ""), "there is a user carol already"},
		"invite, no users":        {"invite", base, "this wiki has no users any more"},
		"sign-up, name there":     {"signup", base + alice + linkStampUser("carol", ""), "The user name carol is taken"},
		"sign-up, address there":  {"signup", base + alice + linkStampUser("dave", "email = m@example.org\n"), "There is an account with your address already"},
		"sign-up, no users":       {"signup", base, "takes no sign-ups"},
		"sign-up, turned off now": {"signup", alice, "this wiki takes no sign-ups any more"},
	} {
		t.Run(name, func(t *testing.T) {
			wk, _ := spacesConfig(t, base+alice)
			var err error
			if c.kind == "signup" {
				link := spacesSignupLink(t, wk)
				resetGrantsWrite(t, wk, c.file)
				_, _, err = wk.UseSignup(&link, "carol", "new-password")
			} else {
				token, lerr := wk.MakeLink(wk.Settings(), "invite", "carol", people.RoleEditor, "") // the host's: it holds with no admin left
				if lerr != nil {
					t.Fatal(lerr)
				}
				link := linkOf(t, wk, token)
				resetGrantsWrite(t, wk, c.file)
				_, err = wk.UseLink(link, "new-password")
			}
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("says %v, want %q", err, c.says)
			}
			if got := resetGrantsText(t, wk); got != c.file {
				t.Errorf("the file was changed: %q", got)
			}
		})
	}
}
