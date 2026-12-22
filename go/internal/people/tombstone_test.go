package people

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The names of lists a space's file keeps are read whatever else it says;
// one with a name that can't be is untold, still a tombstone, and no word
// of why says a name.
func TestTheListNamesAFileKeeps(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text                   string
		lists                  string
		untold, erased, broken bool
	}{
		{"ended = erased\n", "", false, true, false},
		{"ended = erased\nlists = a, b-c,é\ntitle = T\n", "a|b-c|é", false, true, false},
		{"ended = private\nlists = a\n", "a", false, false, false},
		{"ended = maybe\nlists = a\n", "a", false, false, true},
		{"ended = erased\nlists = secret,\n", "", true, true, false},
		{"ended = erased\nlists =\n", "", true, true, false},
		{"ended = erased\nlists = secret\x01\n", "", true, true, false},
		{"ended = erased\nlists = secret\xff\n", "", true, true, false},
		{"ended = erased\nLists = secret\n", "", true, false, true},
		{"ended = erased\nlists secret\n", "", true, false, true},
		{"ended = erased\nlists = secret\nlists = b\n", "", true, false, true},
		{"ended = erased\nlists = a,\nsecret, b = 1\n", "", true, false, true},
		{"ended = erased lists = secret\n", "", false, false, true},
		{"ended = erased\rlists = secret\r", "", false, false, true},
		{"secret = 1\nended = erased\n", "", false, false, true},
		{"secret = 1\nlists = b\n", "", true, false, true},
		{"listed = yes\nnokey = lists\n# lists\n", "", false, false, true},
	} {
		sp := ParseSpace("gone", c.text)
		if got := strings.Join(sp.Lists, "|"); got != c.lists || (sp.ListsUntold != "") != c.untold || sp.Erased != c.erased || (sp.Broken != "") != c.broken {
			t.Errorf("%q: %+v", c.text, sp)
		}
		if strings.Contains(sp.ListsUntold+sp.Broken+sp.Title, "secret") {
			t.Errorf("%q says a name: %+v", c.text, sp)
		}
		if (c.untold || sp.MayBeErased) && c.broken && !strings.Contains(sp.Broken, "line ") {
			t.Errorf("%q: %q names no line", c.text, sp.Broken)
		}
	}
	if sp := ParsePrivateSpace("alice", "shed", "ended = yes\nlists = a\n"); sp.Lists != nil || sp.Broken != "" {
		t.Errorf("a private space's file keeps names: %+v", sp)
	}
}

// Whose names can't be told is an error naming the file: any file's that
// says lists and can't be read; and, only where its space has no folder,
// one that may be a tombstone: nothing of it can be read, it isn't text (cut
// off, NULs, UTF-16), or it says ended and can't be read. No book is none
// told.
func TestKeptListsFailsClosed(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text    string // "/": a folder at the file's name
		folders []string
		names   string
		ok      bool
	}{
		{"ended = erased\nlists = b, a\n", nil, "a|b|b2", true},
		{"ended = erased\nlists = ,\n", []string{"gone"}, "", false},
		{"lists = a\n[x]\n", []string{"gone"}, "", false},
		{"nokey = 1\n", nil, "b2", true},
		{strings.Repeat("\x00", 40), nil, "", false},
		{"\xff\xfee\x00n\x00d\x00e\x00d\x00 \x00=\x00 \x00e\x00r\x00a\x00s\x00e\x00d\x00\n\x00", nil, "", false},
		{"ended = erased\nnokey = 1\n", nil, "", false},
		{"ended = erased\nnokey = 1\n", []string{"gone"}, "b2", true},
		{"ended = erase\n", nil, "", false},
		{"end", nil, "", false},
		{"ended = erased\nli", nil, "", false},
		{"nokey = \x00\n", nil, "", false},
		{"nokey = \xe9\n", nil, "", false},
		{"e\x00n\x00d\x00e\x00d\x00 \x00=\x00 \x00e\x00r\x00a\x00s\x00e\x00d\x00\n\x00", nil, "", false},
		{"ended =", nil, "", false},
		{"ended = \n", nil, "", false},
		{"ended = \nlists = a\n", nil, "", false},
		{"ended = \n", []string{"gone"}, "b2", true},
		{" \n\t\r\n", nil, "", false},
		{"\ufeff", nil, "", false},
		{"\ufeff \r\n", nil, "", false},
		{"\ufeffended = erased\r\nlists = a\r\n", nil, "a|b2", true},
		{"", nil, "", false},
		{"", []string{"gone"}, "b2", true},
		{"/", nil, "", false},
		{"/", []string{"gone"}, "b2", true},
	} {
		dir := t.TempDir()
		at := filepath.Join(dir, "gone")
		var err error
		if c.text == "/" {
			err = os.Mkdir(at, 0o700)
		} else {
			err = os.WriteFile(at, []byte(c.text), 0o600)
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, "other"), []byte("ended = erased\nlists = b2\n"), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		names, err := LoadSpaceBook(dir, nil).KeptLists(c.folders)
		if (err == nil) != c.ok || !slices.Equal(names, strings.FieldsFunc(c.names, func(r rune) bool { return r == '|' })) && c.ok {
			t.Errorf("%q, folders %q: %q, %v", c.text, c.folders, names, err)
		}
		if err != nil && !strings.Contains(err.Error(), ".zone/spaces/gone") {
			t.Errorf("%q: %v names no file", c.text, err)
		}
	}
	if _, err := (*spaceBook)(nil).KeptLists(nil); err == nil {
		t.Error("no book told its names")
	}
}

// A file nobody may read is one whose names can't be told.
func TestKeptListsOfAFileNobodyMayRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	at := filepath.Join(dir, "gone")
	if err := os.WriteFile(at, []byte("ended = erased\nlists = a\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(at); err == nil {
		t.Skip("this user reads every file")
	}
	if names, err := LoadSpaceBook(dir, nil).KeptLists(nil); err == nil || !strings.Contains(err.Error(), ".zone/spaces/gone") {
		t.Errorf("%q, %v", names, err)
	}
	if names, err := LoadSpaceBook(dir, nil).KeptLists([]string{"gone"}); err != nil {
		t.Errorf("with its folder: %q, %v", names, err)
	}
}

// ended without a value, as a write cut off leaves it, says neither yes nor
// no: the file can't be read, a private space's too, so a closed space isn't
// open again. The main space never ends: its file is read as ever.
func TestEndedWithoutAValueIsBroken(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"title = T\nmembers = alice:owns\nended =", "ended = \t\nmembers = alice:owns\n"} {
		if sp := ParseSpace("shed", text); sp.Broken == "" || !sp.MayBeErased || len(sp.Entries) > 0 {
			t.Errorf("%q: %+v", text, sp)
		}
		if sp := ParsePrivateSpace("alice", "shed", text); sp.Broken == "" {
			t.Errorf("a private space's %q: %+v", text, sp)
		}
		if sp := ParseSpace("main", text); sp.Broken != "" || len(sp.Entries) != 1 {
			t.Errorf("the main space's %q: %+v", text, sp)
		}
	}
	if sp := ParseSpace("shed", "title =\nmembers = alice:owns\narchived =\nlisted =\n"); sp.Broken != "" || sp.Archived || sp.Listed || len(sp.Entries) != 1 {
		t.Errorf("other keys without a value: %+v", sp)
	}
	if sp := ParsePrivateSpace("alice", "shed", "\ufeff\n"); sp.Broken != MsgSpaceFileEmpty {
		t.Errorf("a private space's byte order mark alone: %+v", sp)
	}
	for _, text := range []string{"", "\ufeff", "\x00", "mem"} { // no tombstone, whatever is left of it
		if sp := ParseSpace("main", text); sp.Broken == "" || sp.MayBeErased {
			t.Errorf("the main space's %q: %+v", text, sp)
		}
	}
}

// A file that can't be read says ended where any line of it may set it:
// an import passes over no such file.
func TestEndedSaid(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"title = J\nended = yess\n": true, "open = yes\n  Ended= yes": true, "\ufeffended yes\n": true, "endedd = erased\n": true,
		"": false, "open = yes\n": false, "title = It ended\nopen = yes\n": false, "# ended = yes\nopen = yes\n": false,
	} {
		if got := EndedSaid(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}
