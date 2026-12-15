package wiki_test

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// A user taken out of the settings file by hand loses their connections
// with the reload, as one the admin page removes does: else they came
// alive again for a user later made under that name.
func TestAUserRemovedByHandLosesTheirConnections(t *testing.T) {
	bob := "[user bob]\npassword = " + people.HashPassword("bob-pw") + "\nrole = admin\n"
	wk, path := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n"+bob)
	yes := func(string) bool { return true }
	for _, user := range []string{"alice", "bob"} {
		if _, _, err := wk.Access.NewGrant(user, "C", people.HashToken("c"), "client.example", access.Less{}, yes); err != nil {
			t.Fatal(err)
		}
	}
	wikitest.Rewrite(t, path, bob)
	wk.Spaces.ReloadSettings()
	if wk.Store.Settings().Users["alice"] != nil {
		t.Fatal("alice wasn't removed")
	}
	grants, _ := wk.Access.ReadGrants()
	if len(grants) != 1 || grants[0].User != "bob" {
		t.Errorf("connections left: %+v", grants)
	}
}
