package wiki

import (
	"testing"

	"zonewiki/internal/settingsfile"
)

// A user taken out of the settings file while Zonewiki was down loses
// their connections at the start, as with a reload: the start has no set
// before to miss them from, and else they came alive again for a user
// later made under that name.
func TestAUserRemovedWhileDownLosesTheirConnectionsAtStart(t *testing.T) {
	bob := "[user bob]\npassword = " + HashPassword("bob-pw") + "\nrole = admin\n"
	wk, path := configWiki(t, "[user alice]\npassword = "+HashPassword("alice-pw")+"\n"+bob)
	for _, user := range []string{"alice", "bob"} {
		if _, _, err := wk.NewGrant(user, "C", HashToken("c"), "client.example", Less{}, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	if err := settingsfile.Write(path, bob); err != nil {
		t.Fatal(err)
	}
	f, err := ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.StartFromSettings(s)
	grants, _ := wk.ReadGrants()
	if len(grants) != 1 || grants[0].User != "bob" {
		t.Errorf("connections left: %+v", grants)
	}
}
