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
		{"half", "members = alice:owns\nended = private\n", "", "", ".zone/spaces/half line 2 can't be read"},
		{"dev", "members = @dev\nended = erased\ntitle = Secret\n", "ended = erased\n", "", ""}, // a tombstone, never a space to restore
		{"dev", "lists = old, attic\nended = erased\ntitle = Secret\n", "ended = erased\n", "", ""},
		{"dev", "ended = erased\nlists = a,,b\n", "ended = erased\n", "", ""},
		{"dev", "ended = erased\nlists = a,\nsecret, b = 1\n", "", "", ".zone/spaces/dev line 3 can't be read"},
		{"dev", "members = @dev\nshared = yes\n", "", "", "isn't a setting"},
		{"Dev", "members = @dev\n", "", "", "no space's name"},
		{"private", "members = everyone\n", "", "", "no space's name"},
	} {
		in := ImportedSpaceFile(c.name, c.in, s)
		out, left, why := in.Text, in.Left, in.Why
		if out != c.out || strings.Join(left, " ") != c.left || c.why == "" && why != "" || c.why != "" && !strings.Contains(why, c.why) {
			t.Errorf("%s %q: %q, left %q, why %q", c.name, c.in, out, left, why)
		}
	}
}

// With settings that name no user, an import keeps of a list what names
// no person, everyone and admins, and says when that is no one (NoOnes); a
// group is one of the settings' or left out.
func TestImportedSpaceFileWithoutUsers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in, out, left string
		noOnes        bool
	}{
		{"members = bob:writes, @dev:writes, admins:owns\n", "members = admins:owns\n", "bob:writes @dev:writes", false},
		{"members = everyone:reads\n", "members = everyone:reads\n", "", false},
		{"members = bob:owns\n", "members = \n", "bob:owns", true},
		{"members =\n", "members = \n", "", true},
	} {
		in := ImportedSpaceFile("main", c.in, &people.Settings{})
		if in.Text != c.out || strings.Join(in.Left, " ") != c.left || in.NoOnes != c.noOnes || in.Why != "" {
			t.Errorf("%q: %+v", c.in, in)
		}
	}
}

// An import keeps the lines of a spaces.log that Zonewiki reads as its
// own, written anew, and counts the rest.
func TestImportedSpacesLog(t *testing.T) {
	t.Parallel()
	raw := `{"at":"2026-01-02T10:00:00Z","by":"","space":"dev","added":["@dev:writes"]}` + "\n" +
		`not json` + "\n" + `{"at":"x","by":"","space":"../x"}` + "\n" + `{"space":"main","extra":1}` + "\n" +
		`{"at":"2026-01-03T10:00:00Z","by":"bob","space":"main","removed":["carol"]}` + "\n" +
		`{"at":"2026-01-04T10:00:00Z","by":"bob","space":"dev","share":"made"}` + "\n"
	out, left := ImportedSpacesLog([]byte(raw))
	want := `{"at":"2026-01-02T10:00:00Z","by":"","space":"dev","added":["@dev:writes"]}` + "\n" +
		`{"at":"2026-01-03T10:00:00Z","by":"bob","space":"main","removed":["carol"]}` + "\n" +
		`{"at":"2026-01-04T10:00:00Z","by":"bob","space":"dev","share":"made"}` + "\n"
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
		`{"at":"2026-01-02T10:00:00Z","by":"","space":"dev","share":"main/plans"}`,
	} {
		out, left := ImportedSpacesLog([]byte(good + "\n" + bad + "\n"))
		if out != good+"\n" || left != 1 {
			t.Errorf("%s: %q, %d left", bad, out, left)
		}
	}
}

// An import writes a private space's file anew with its title (the name
// where it has none a reader shows) and whether it is closed, for a user of the imported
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
		{"~alice", "journal", "title = Mine\nended = yes\nmembers = everyone:owns\n", "title = Mine\nended = yes\n", ""},
		{"~alice", "journal", "ended = Yes\n", "title = journal\nended = yes\n", ""},
		{"~alice", "journal", "title = J\nended = no\n", "title = J\n", ""},
		{"~alice", "journal", "title = J\nended = private\n", "", "isn't yes or no"},
		{"~alice", "journal", "title = J\nended = erased\n", "", "isn't yes or no"},
		{"~alice", "journal", "title = J\nended = yess\n", "", "isn't yes or no"},
		{"~alice", "journal", "", "", "empty"},
		{"~alice", "journal", "open = yes\n", "", "isn't a setting"},
		{"~alice", "index", "title = Home\n", "", "no private space's name"},
		{"~alice", "home", "title = Home\n", "title = Home\n", ""},
		{"~alice", "home", "title = Mine\nended = yes\nmembers = everyone:owns\n", "title = Mine\n", ""},
		{"~alice", "home", "title = Mine\nended = erased\n", "title = Mine\n", ""},
		{"~alice", "home", " \n", "", ""}, // no title is none to write
		{"~alice", "home", "ended = yes\n", "", ""},
		{"~alice", "home", "title = a\x1bb\n", "", ""},
		{"~alice", "home", "title = Mine\nopen = yes\n", "", ".zone/spaces/~alice/home line 2 can't be read"},
		{"~alice", "home", "ended = maybe\nopen\n", "", ".zone/spaces/~alice/home line 2 can't be read"},
		{"~carol", "home", "title = Mine\n", "", "carol is no user here"},
		{"~alice", "Journal", "title = J\n", "", "no private space's name"},
		{"~alice", "a/b", "title = J\n", "", "no private space's name"},
		{"~carol", "journal", "title = J\n", "", "carol is no user here"},
		{"~Alice", "journal", "title = J\n", "", "no user's folder"},
		{"alice", "journal", "title = J\n", "", "no user's folder"},
		{"~..", "journal", "title = J\n", "", "no user's folder"},
	} {
		in := ImportedPrivateSpaceFile(c.folder, c.name, c.in, s)
		out, why := in.Text, in.Why
		if out != c.out || c.why == "" && why != "" || c.why != "" && !strings.Contains(why, c.why) {
			t.Errorf("%s/%s %q: %q, why %q", c.folder, c.name, c.in, out, why)
		}
		if c.name == "home" && (in.Untold || in.Closed || strings.Contains(why, "open")) {
			t.Errorf("a personal space's %q: %+v, want neither closed nor untold, and no word of the file", c.in, in)
		}
	}
	if !IsPrivateSpaceFile("~alice", "journal") || !IsPrivateSpaceFile("~alice", "home") || IsPrivateSpaceFile("~alice", "index") || IsPrivateSpaceFile("alice", "journal") || IsPrivateSpaceFile("~al/ice", "j") {
		t.Error("IsPrivateSpaceFile")
	}
}

// What an import is told of a file beside its text: closed, deleted for
// good, or that it may say either and can't be read; not of a file of a
// user the settings don't have, whose space is no one's.
func TestImportedFileSaysClosed(t *testing.T) {
	t.Parallel()
	s := &people.Settings{Users: map[string]*people.User{"alice": {Name: "alice"}}}
	for text, want := range map[string]string{"ended = yes\n": "closed", "ended = private\n": "untold", "ended = erased\n": "erased",
		"": "untold", "\ufeff\n": "untold", "end": "untold", strings.Repeat("\x00", 40): "untold", "\xff\xfee\x00n\x00d\x00": "untold",
		"ended = ": "untold", "members = alice:owns\nended =\n": "untold",
		"ended = maybe\n": "untold", "open = yes\nended = erased\n": "untold",
		"ended = erased\nlists = ,\n": "erased", "open = yes\nlists = a\n": "", "lists = ,\n": "", "open = yes\n": "", "listed = yes\n": ""} {
		in := ImportedSpaceFile("dev", text, s)
		if got := map[bool]string{true: "closed"}[in.Closed] + map[bool]string{true: "erased"}[in.Erased] + map[bool]string{true: "untold"}[in.Untold]; got != want {
			t.Errorf("a made space's %q: %q, want %q", text, got, want)
		}
	}
	for text, want := range map[string]bool{"": false, "mem": false, "open = yes\n": false, "open = yes\nended = yes\n": true} { // main's file is no tombstone
		if in := ImportedSpaceFile("main", text, s); in.Untold != want || in.Why == "" {
			t.Errorf("the main space's %q: %+v", text, in)
		}
	}
	for text, want := range map[string][2]bool{"ended = yes\n": {true, false}, "ended = \n": {false, true}, "ended = private\n": {false, true}, "ended = erased\n": {false, true}, "title = J\n": {}} {
		if in := ImportedPrivateSpaceFile("~alice", "journal", text, s); in.Closed != want[0] || in.Untold != want[1] || in.Erased {
			t.Errorf("a private space's %q: %+v", text, in)
		}
	}
	if in := ImportedPrivateSpaceFile("~carol", "journal", "ended = maybe\n", s); in.Untold || in.Why == "" {
		t.Errorf("of no user here: %+v", in)
	}
}

// The file that says what a store's space is, by the store's key.
func TestSpaceFileOf(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]string{"main": "main", "dev": "dev", "~/alice/journal": "~alice/journal", "~/alice/home": "", "~/alice": "", "a/b": ""} {
		if got := SpaceFileOf(key); got != want {
			t.Errorf("%q: %q, want %q", key, got, want)
		}
	}
}
