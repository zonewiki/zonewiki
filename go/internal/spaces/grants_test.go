package spaces

import (
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
)

// A link made by an admin whose request was judged under the set before,
// and written after their demotion took effect (a request running across
// it), isn't made: else it outlived the end of the former admins' links
// (EndFormerAdminsLinks), and came back if they were made admin again.
func TestALinkWrittenAfterItsMakersDemotionTookEffectIsNotMade(t *testing.T) {
	wk, _ := spacesConfig(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	before := wk.Settings()
	after := *before
	after.Users = map[string]*people.User{"bob": before.Users["bob"]}
	wk.PutInEffect(&after)()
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
	if got := plaintest.StderrOf(t, func() { wk.EndFormerAdminsLinks(nil, without) }); !strings.Contains(got, "ending the links of who is no admin any more, and the invites of who is a user: reading the links:") {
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
	plaintest.StderrOf(t, sweep)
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
	if l := linkOf(t, wk, token); l != nil {
		t.Errorf("bob's old link opens again: %+v", l)
	}
}

// A connection given only some spaces keeps them by name (in .zone/grants,
// and an open authorization code in memory): a group's rename and end
// change no limit, as a group is people and a limit names spaces. Ended,
// the group leaves the space dev's list; made again by alice, it is in no
// space by its name, so neither she nor a connection reaches dev by it.
func TestAGroupsEndAndRenameLeaveTheConnectionsAsTheyAre(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, "[user alice]\npassword = "+people.HashPassword("p")+"\ngroups = dev, ops\nrole = admin\n")
	spacesWriteTestPage(t, wk, layouttest.Space("dev", "plan.md"))
	alice := access.AsUser("alice")
	only := func(g ...string) access.Less { return access.Less{Spaces: &g} }
	for client, l := range map[string]access.Less{"dev": only("dev"), "both": only("dev", "ops"), "ops": only("ops"), "all": {NoPrivate: true}} {
		if _, _, err := wk.Access.NewGrant("alice", client, people.HashToken(client), "example.org", l, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	wk.Access.AuthCodes.ByHash["code"] = access.AuthCode{User: "alice", Less: only("dev")}
	want := map[string][]string{"dev": {"dev"}, "both": {"dev", "ops"}, "ops": {"ops"}}
	limits := func() {
		t.Helper()
		grants, err := wk.Access.ReadGrants()
		if err != nil || len(grants) != 4 {
			t.Fatalf("%v, %v", grants, err)
		}
		for _, g := range grants {
			w, limited := want[g.Client]
			if limited != (g.Spaces != nil) || limited && !slices.Equal(*g.Spaces, w) {
				t.Errorf("%s: %v, want %q", g.Client, g.Spaces, w)
			}
		}
		if c := wk.Access.AuthCodes.ByHash["code"].Less; c.Spaces == nil || !slices.Equal(*c.Spaces, want["dev"]) {
			t.Errorf("the open code: %v", c.Spaces)
		}
	}
	if _, err := wk.Spaces.RenameGroupOp(alice, "ops", "", "apollo"); err != nil {
		t.Fatal(err)
	}
	limits()
	if err := wk.Spaces.RemoveGroupOp(alice, "dev", ""); err != nil {
		t.Fatal(err)
	}
	limits()
	if _, err := wk.Spaces.MakeGroupOp(alice, "dev", ""); err != nil {
		t.Fatal(err)
	}
	wk.Spaces.ReloadSettings()
	dev, _ := wk.Access.PlaceAt(place.SpaceFolder("dev"))
	if !wk.Settings().MemberOf("alice", "dev") || wk.Access.Sees(dev, alice) {
		t.Error("alice, in the new group dev, is in the space dev by its name alone")
	}
	grants, _ := wk.Access.ReadGrants()
	for _, g := range grants {
		if wk.Access.Sees(dev, g.Less.Asker("alice")) {
			t.Errorf("%s reaches the space dev", g.Client)
		}
	}
}
