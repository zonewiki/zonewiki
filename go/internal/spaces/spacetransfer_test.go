package spaces

import (
	"strings"
	"testing"
	"zonewiki/internal/people"
)

// An import writes a space's file anew of what Zonewiki reads in it: its
// title, archived, listed and ended, and the entries that name a user or a
// group of the imported settings, everyone or admins; the rest is left
// out and said. A file that can't be read, or of a name no space's file
// has, is written not at all.
func TestImportedSpaceFile(t *testing.T) {
	t.Parallel()
	s := &people.Settings{Users: map[string]*people.User{"alice": {Name: "alice", Groups: []string{"dev"}}, "bob": {Name: "bob"}}}
	s.JoinGroups()
	for _, c := range []struct{ name, in, out, left, why string }{
		{"dev", "title = Dev team\nmembers = @dev:writes, alice:owns, carol:owns, @ops, bob:reads\nlisted = yes\n",
			"title = Dev team\nmembers = @dev:writes, alice:owns, bob:reads\nlisted = yes\n", "carol:owns @ops:writes", ""},
		{"main", "members = everyone:writes, admins:owns\n", "members = everyone:writes, admins:owns\n", "", ""},
		{"old", "members = @old\nended = yes\n", "members = \nended = yes\n", "@old:writes", ""},
		{"dev", "members = @dev\nended = erased\ntitle = Secret\n", "ended = erased\n", "", ""}, // a tombstone, never a space to restore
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
	t.Parallel()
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

// An import leaves out a log line that says what Zonewiki never writes:
// a time that is none, someone who can be no user, an entry that is none,
// a name that can be no user's among who came in or left, a title that is
// none.
func TestImportedSpacesLogLeavesOutWhatZonewikiNeverWrites(t *testing.T) {
	t.Parallel()
	good := `{"at":"2026-01-02T10:00:00Z","by":"alice","space":"dev","added":["@dev:writes","bob:owns"],"removed":["carol"],"came_in":["dana"],"left":["erin"]}`
	for _, bad := range []string{
		`{"at":"not a time","by":"","space":"main","added":["everyone:writes"]}`,
		`{"at":"2026-01-02T10:00:00Z","by":"Mallory <script>","space":"main"}`,
		`{"at":"2026-01-02T10:00:00Z","by":"","space":"main","added":["anything at all \u001b[2J"]}`,
		`{"at":"2026-01-02T10:00:00Z","by":"","space":"main","changed":["bob:rules"]}`,
		`{"at":"2026-01-02T10:00:00Z","by":"","space":"main","removed":["x\u001b]0;y"]}`,
		`{"at":"2026-01-02T10:00:00Z","by":"","space":"dev","came_in":["@dev"]}`,
		`{"at":"2026-01-02T10:00:00Z","by":"","space":"dev","left":["Bob Smith"]}`,
		`{"at":"2026-01-02T10:00:00Z","by":"","space":"dev","title":"a\u001b[2Jb"}`,
	} {
		out, left := ImportedSpacesLog([]byte(good + "\n" + bad + "\n"))
		if out != good+"\n" || left != 1 {
			t.Errorf("%s: %q, %d left", bad, out, left)
		}
	}
}

// An import writes a private space's file anew with its title alone (the
// name where it has none a reader shows), for a user of the imported
// settings, in a folder ~<user> and of a name a private space may have;
// any other file is written not at all, and why says so.
func TestImportedPrivateSpaceFile(t *testing.T) {
	t.Parallel()
	s := &people.Settings{Users: map[string]*people.User{"alice": {Name: "alice"}}}
	for _, c := range []struct{ folder, name, in, out, why string }{
		{"~alice", "journal", "title = Journal\n", "title = Journal\n", ""},
		{"~alice", "journal", "title = Mine\nmembers = everyone:owns\nlisted = yes\n", "title = Mine\n", ""},
		{"~alice", "journal", "title = a\x1bb\n", "title = journal\n", ""},
		{"~alice", "journal", "archived = yes\n", "title = journal\n", ""},
		{"~alice", "journal", "", "", "empty"},
		{"~alice", "journal", "open = yes\n", "", "isn't a setting"},
		{"~alice", "index", "title = Home\n", "", "no private space's name"},
		{"~alice", "home", "title = Home\n", "title = Home\n", ""},
		{"~alice", "Journal", "title = J\n", "", "no private space's name"},
		{"~alice", "a/b", "title = J\n", "", "no private space's name"},
		{"~carol", "journal", "title = J\n", "", "carol is no user here"},
		{"~Alice", "journal", "title = J\n", "", "no user's folder"},
		{"alice", "journal", "title = J\n", "", "no user's folder"},
		{"~..", "journal", "title = J\n", "", "no user's folder"},
	} {
		out, why := ImportedPrivateSpaceFile(c.folder, c.name, c.in, s)
		if out != c.out || c.why == "" && why != "" || c.why != "" && !strings.Contains(why, c.why) {
			t.Errorf("%s/%s %q: %q, why %q", c.folder, c.name, c.in, out, why)
		}
	}
	if !IsPrivateSpaceFile("~alice", "journal") || !IsPrivateSpaceFile("~alice", "home") || IsPrivateSpaceFile("~alice", "index") || IsPrivateSpaceFile("alice", "journal") || IsPrivateSpaceFile("~al/ice", "j") {
		t.Error("IsPrivateSpaceFile")
	}
}
