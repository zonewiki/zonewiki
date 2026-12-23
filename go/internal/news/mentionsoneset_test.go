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

// Who can't sign in any more is told no names, on no page neither: a
// request held across the end of their account doesn't say who came after.
func TestAGoneUserIsToldNoNames(t *testing.T) {
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := newsConfig(t, user("alice", "")+user("bob", ""))
	before, bob := wk.Settings(), access.AsUser("bob")
	bob.Since = before
	if names := wk.MentionableOn(bob, "", true); !slices.Equal(names, []string{"alice", "bob"}) {
		t.Fatalf("before, bob is told %q", names)
	}
	for how, bobs := range map[string]string{"removed": "", "disabled": user("bob", "disabled = yes\n")} {
		after, err := newsZoneSettings(t, user("alice", "")+user("frank", "")+bobs)
		if err != nil {
			t.Fatal(err)
		}
		wk.Current.Store(after.WithSpaceBook(before.Spaces()))
		if names := wk.MentionableOn(bob, "", true); len(names) != 0 {
			t.Errorf("%s, bob is told %q", how, names)
		}
		if names := wk.MentionableOn(access.AsUser("alice"), "", false); !slices.Contains(names, "frank") {
			t.Errorf("%s: alice is told %q, without frank", how, names)
		}
	}
}
