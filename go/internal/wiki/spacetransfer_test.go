package wiki

import (
	"strings"
	"testing"
)

// An import writes a space's file anew of what Zonewiki reads in it: its
// title, archived, listed and ended, and the entries that name a user or a
// group of the imported settings, everyone or admins; the rest is left
// out and said. A file that can't be read, or of a name no space's file
// has, is written not at all.
func TestImportedSpaceFile(t *testing.T) {
	s := &Settings{Users: map[string]*User{"alice": {Name: "alice", Groups: []string{"dev"}}, "bob": {Name: "bob"}}}
	s.JoinGroups()
	for _, c := range []struct{ name, in, out, left, why string }{
		{"dev", "title = Dev team\nmembers = @dev:writes, alice:owns, carol:owns, @ops, bob:reads\nlisted = yes\n",
			"title = Dev team\nmembers = @dev:writes, alice:owns\nlisted = yes\n", "carol:owns @ops:writes bob:reads", ""},
		{"main", "members = everyone:writes, admins:owns\n", "members = everyone:writes, admins:owns\n", "", ""},
		{"old", "members = @old\nended = yes\n", "members = \nended = yes\n", "@old:writes", ""},
		{"dev", "members = @dev\nshared = yes\n", "", "", "isn't a setting"},
		{"Dev", "members = @dev\n", "", "", "no space's name"},
		{"private", "members = everyone\n", "", "", "no space's name"},
	} {
		out, left, why := ImportedSpaceFile(c.name, c.in, s)
		if out != c.out || strings.Join(left, " ") != c.left || c.why == "" && why != "" || c.why != "" && !strings.Contains(why, c.why) {
			t.Errorf("%s %q: %q, left %q, why %q", c.name, c.in, out, left, why)
		}
	}
}

// An import keeps the lines of a spaces.log that Zonewiki reads as its
// own, written anew, and counts the rest.
func TestImportedSpacesLog(t *testing.T) {
	raw := `{"at":"2026-01-02T10:00:00Z","by":"","space":"dev","added":["@dev:writes"]}` + "\n" +
		`not json` + "\n" + `{"at":"x","by":"","space":"../x"}` + "\n" + `{"space":"main","extra":1}` + "\n" +
		`{"at":"2026-01-03T10:00:00Z","by":"bob","space":"main","removed":["carol"]}` + "\n"
	out, left := ImportedSpacesLog([]byte(raw))
	want := `{"at":"2026-01-02T10:00:00Z","by":"","space":"dev","added":["@dev:writes"]}` + "\n" +
		`{"at":"2026-01-03T10:00:00Z","by":"bob","space":"main","removed":["carol"]}` + "\n"
	if out != want || left != 3 {
		t.Errorf("%q, %d left", out, left)
	}
}
