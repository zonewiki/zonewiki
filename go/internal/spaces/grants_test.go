package spaces

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
)

// A link made by an admin whose request was judged under the set before,
// and written after their demotion took effect (a request that ran past
// DrainWait), isn't made: else it outlived the end of the former admins'
// links (EndFormerAdminsLinks), and came back if they were made admin
// again.
func TestALinkWrittenAfterItsMakersDemotionTookEffectIsNotMade(t *testing.T) {
	wk, _ := spacesConfig(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	before := wk.Settings()
	after := *before
	after.Users = map[string]*people.User{"bob": before.Users["bob"]}
	wk.BetweenRequests(&after)
	if _, err := wk.MakeLink(before, "invite", "carol", people.RoleEditor, "alice"); err == nil {
		t.Error("a link of who is no admin any more was made")
	}
	if links, _ := wk.ReadLinks(); len(links) != 0 {
		t.Errorf("links: %+v", links)
	}
}

// The same for the links file and the end of the former admins' links.
func TestTheEndOfTheFormerAdminsLinksLogsAnUnreadableFile(t *testing.T) {
	wk, _ := spacesConfig(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	if err := os.MkdirAll(wk.linksPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	without, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := spacesStderrOf(t, func() { wk.EndFormerAdminsLinks(nil, without) }); !strings.Contains(got, "ending the links of who is no admin any more: reading the links:") {
		t.Errorf("log: %q", got)
	}
}

// endingsRemovedWhileUnreadable: the file at path unreadable (a directory
// in its place) while sweep runs, then readable again as it was.
func endingsRemovedWhileUnreadable(t *testing.T, path string, sweep func()) {
	t.Helper()
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	spacesStderrOf(t, sweep)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".aside", path); err != nil {
		t.Fatal(err)
	}
}

// The same for the links of an admin demoted while the links file couldn't
// be read and made admin again before any other change.
func TestALinkOfAnAdminDemotedWhileUnreadableEndsWhenMadeAdminAgain(t *testing.T) {
	wk, _ := spacesConfig(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	admin := wk.Settings()
	token, err := wk.MakeLink(admin, "invite", "carol", "editor", "bob")
	if err != nil {
		t.Fatal(err)
	}
	demoted := *admin
	bob := *admin.Users["bob"]
	bob.Role = people.RoleEditor
	demoted.Users = map[string]*people.User{"alice": admin.Users["alice"], "bob": &bob}
	endingsRemovedWhileUnreadable(t, wk.linksPath(), func() { wk.EndFormerAdminsLinks(admin, &demoted) })
	wk.EndFormerAdminsLinks(&demoted, admin)
	if l := wk.FindLink(token); l != nil {
		t.Errorf("bob's old link opens again: %+v", l)
	}
}
