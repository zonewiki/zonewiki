package news

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
)

// Who a page can name and who it can be told to are of the one set of
// settings the asker is asked under, as who sees the page is: bob, taken off
// dev as frank comes in, is told of frank by neither set.
func TestWhoAPageCanNameIsOfOneSet(t *testing.T) {
	users := func(bobs, franks string) string {
		text := ""
		for name, group := range map[string]string{"alice": "dev", "bob": bobs, "frank": franks} {
			text += "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\ngroups = " + group + "\n"
		}
		return text
	}
	wk, _ := newsConfig(t, users("dev", "ops"))
	after, err := newsZoneSettings(t, users("ops", "dev"))
	if err != nil {
		t.Fatal(err)
	}
	before, bob := wk.Settings(), access.AsUser("bob")
	wk.Current.Store(after.WithSpaceBook(before.Spaces()))
	if names := wk.MentionableOn(bob, "dev/p", true); len(names) != 0 {
		t.Errorf("in effect, bob is told %q", names)
	}
	bob.Under = before
	if names := wk.MentionableOn(bob, "dev/p", true); !slices.Equal(names, []string{"alice", "bob"}) {
		t.Errorf("under the settings before, bob is told %q", names)
	}
	// The spaces are listed by the set in effect too, so dev may be left out,
	// but never names who came after.
	names, groups := wk.Tellables(bob, "dev/p")
	if !slices.Equal(names, []string{"alice"}) || slices.ContainsFunc(groups, func(g TellGroup) bool { return slices.Contains(g.Who, "frank") }) {
		t.Errorf("under the settings before, bob can tell %q, %+v", names, groups)
	}
}
