package spaces

import (
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// A sign-up link mailed before signup-domains was narrowed opens nothing
// and makes no account while its address is at none of them, also where
// they are narrowed after its page was shown; taken again, they let it in.
func TestASignupLinkIsAskedTheDomainsAsTheyAreNow(t *testing.T) {
	const base = "base-url = https://wiki.example.org\n"
	alice := linkStampUser("alice", "role = admin\n")
	wk, path := spacesConfig(t, base+alice)
	link := spacesSignupLink(t, wk) // to m@example.org
	narrowed := base + "signup-domains = example.net\n" + alice
	linkStampByHand(t, wk, path, narrowed)
	if linkOf(t, wk, "signup-token") != nil {
		t.Error("the link still opens")
	}
	if _, _, err := wk.UseSignup(&link, "carol", "new-password"); err == nil || !strings.Contains(err.Error(), "doesn't work any more") {
		t.Errorf("says %v", err)
	}
	if got := resetGrantsText(t, wk); got != narrowed {
		t.Errorf("the file was changed: %q", got)
	}
	linkStampByHand(t, wk, path, base+"signup-domains = example.net, example.org\n"+alice)
	if linkOf(t, wk, "signup-token") == nil {
		t.Fatal("the link doesn't open though its domain is taken")
	}
	if _, _, err := wk.UseSignup(&link, "carol", "new-password"); err != nil {
		t.Error(err)
	}
}

// signup-domains binds sign-ups alone: an admin's invite and a reset mailed
// to an address elsewhere work whatever they say.
func TestTheSignupDomainsDontBindInvitesAndResets(t *testing.T) {
	wk, _ := spacesConfig(t, "base-url = https://wiki.example.org\nsignup-domains = example.net\n"+
		linkStampUser("alice", "role = admin\n")+linkStampUser("bob", "email = bob@example.org\n"))
	wk.Cfg.Signup, wk.Cfg.Mail = true, store.MailConfig{Spool: true}
	invite, err := wk.MakeLink(wk.Settings(), "invite", "carol", people.RoleEditor, "alice")
	mustDo(t, err)
	reset, err := wk.makeLink(wk.Settings(), "reset", "bob", "", "", "bob@example.org")
	mustDo(t, err)
	for name, token := range map[string]string{"carol": invite, "bob": reset} {
		link := linkOf(t, wk, token)
		if link == nil {
			t.Fatalf("%s's link doesn't open", name)
		}
		if hash, err := wk.UseLink(link, "new-password"); err != nil || !hasPassword(wk.Settings().Users[name], hash) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
