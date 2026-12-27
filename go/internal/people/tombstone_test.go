package people

import (
	"strings"
	"testing"
)

// A tombstone is one whatever its line of lists says, which 0.10.0 writes
// and nothing reads: the space's name stays taken. Any other space's file
// may have the line too. One that can't be read may be a tombstone all the
// same, of which only the line is said.
func TestATombstonesListsAreReadPast(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"ended = erased\n", "ended = erased\nlists = a, b\ntitle = T\n", "ended = erased\nlists = ,\n", "ended = erased\nlists =\n", "\ufeffended = erased\r\nlists = a\r\n"} {
		if sp := ParseSpace("gone", text); !sp.Erased || !sp.Ended || sp.Broken != "" || sp.MayBeErased || sp.Title != DefaultTitle("gone") {
			t.Errorf("%q: %+v", text, sp)
		}
	}
	if sp := ParseSpace("shed", "lists = a,\nmembers = alice:owns\n"); sp.Broken != "" || sp.Ended || len(sp.Entries) != 1 {
		t.Errorf("a living space's: %+v", sp)
	}
	if sp := ParsePrivateSpace("alice", "shed", "ended = yes\nlists = a\n"); sp.Broken != "" || !sp.Ended {
		t.Errorf("a private space's: %+v", sp)
	}
	for _, text := range []string{"ended = erased\nLists = secret\n", "ended = erased\nlists = secret\nlists = b\n", "ended = erased\nlists = a,\nsecret, b = 1\n",
		"ended = erased lists = secret\n", "secret = 1\nended = erased\n"} {
		if sp := ParseSpace("gone", text); !sp.MayBeErased || !strings.Contains(sp.Broken, "line ") || strings.Contains(sp.Broken, "secret") {
			t.Errorf("%q: %+v", text, sp)
		}
	}
	// Damage: nothing of it can be read, or it is no text (cut off, NULs, UTF-16).
	for _, text := range []string{strings.Repeat("\x00", 40), "\xff\xfee\x00n\x00d\x00", "end", "nokey = \x00\n", "nokey = \xe9\n", " \n\t\r\n", "\ufeff \r\n", ""} {
		if sp := ParseSpace("gone", text); sp.Broken == "" || !sp.MayBeErased {
			t.Errorf("%q: %+v", text, sp)
		}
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
