package spaces

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
)

// A group made of groups (docs/spec/users.md, Groups): [group product]
// includes = dev, design; who is in dev or in design is in product, and so
// on through what those include.
func TestGroupsOfGroups(t *testing.T) {
	t.Parallel()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword("p") + "\n" + more
	}
	text := user("alice", "groups = dev\nrole = admin\n") + user("bob", "groups = design\n") + user("carol", "groups = sales, product\n") +
		user("dan", "groups = dev\ndisabled = yes\n") + user("eve", "") +
		"[group product]\nincludes = Dev, @design\n[group company]\nincludes = product, nobody-yet\n"
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Includes["product"], []string{"design", "dev"}) || !slices.Equal(s.Users["alice"].Groups, []string{"dev"}) ||
		!slices.Equal(s.Users["alice"].In, []string{"company", "dev", "product"}) ||
		!slices.Equal(s.Users["carol"].In, []string{"company", "product", "sales"}) || len(s.Users["eve"].In) != 0 {
		t.Errorf("includes %v, alice in %v, carol in %v", s.Includes, s.Users["alice"].In, s.Users["carol"].In)
	}
	for _, c := range []struct {
		user, group string
		want        bool
	}{
		{"alice", "dev", true}, {"alice", "product", true}, {"alice", "company", true}, {"alice", "design", false},
		{"bob", "product", true}, {"bob", "company", true}, {"bob", "dev", false},
		{"carol", "product", true}, {"carol", "dev", false}, // named on her: not in what it is made of
		{"dan", "dev", false}, {"dan", "product", false}, // disabled: in none
		{"eve", "product", false}, {"eve", "company", false},
		{"alice", "nobody-yet", false}, // an admin is in no group by being admin, and nobody is in this one
	} {
		if got := s.MemberOf(c.user, c.group); got != c.want {
			t.Errorf("MemberOf(%s, %s) = %v", c.user, c.group, got)
		}
	}
	if got := s.Groups(); !slices.Equal(got, []string{"company", "design", "dev", "product", "sales"}) {
		t.Errorf("groups %v", got)
	}
	if got := s.GroupMembers("product"); !slices.Equal(got, []string{"alice", "bob", "carol"}) {
		t.Errorf("members of product %v", got)
	}
	if got := s.GroupMembers("nobody-yet"); got != nil {
		t.Errorf("members of an empty group %v", got)
	}
	// The log says what changed.
	old, _ := people.LoadSettings(spacesMustParse(t, user("alice", "groups = dev\n")+"[group product]\nincludes = dev\n[group old]\nincludes = dev\n"))
	if got := people.SettingsChange(old, s); !strings.Contains(got, "company includes nobody-yet, product") ||
		!strings.Contains(got, "product includes design, dev") || !strings.Contains(got, "old includes no group") {
		t.Errorf("the change's line: %s", got)
	}
	// What the file can't say: a group that includes itself, by whatever way
	// round; a name that is no group's; a key a group doesn't have.
	for more, want := range map[string]string{
		"[group a]\nincludes = a\n":                                                      "line 4: [group a] includes itself.",
		"[group a]\nincludes = b\n[group b]\nincludes = a\n":                             "line 4: [group a] includes itself, by way of b",
		"[group a]\nincludes = x, b\n[group b]\nincludes = c\n[group c]\nincludes = a\n": "line 4: [group a] includes itself, by way of b, c",
		"[group a]\nincludes = dev, Not_One\n":                                           "line 4: [group a] includes Not_One, which isn't a group's name",
		"[group a]\nmembers = alice\n":                                                   "line 4: \"members\" isn't a group's setting",
		"[group A B]\n":                                                                  "line 3: \"A B\" isn't a group's name",
	} {
		f, err := people.ParseConfig(user("alice", "") + more)
		if err == nil {
			_, err = people.LoadSettings(f)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", more, err, want)
		}
	}
	// A group with a section and nothing in it is a group nobody is in.
	if s := SettingsOf(user("alice", "") + "[group a]\n"); s.Users == nil || s.MemberOf("alice", "a") || !slices.Equal(s.Groups(), []string{"a"}) {
		t.Error("an empty section")
	}
}
