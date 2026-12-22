package people

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/place"
)

// closedBook: the space book of alice's private space journal, its file
// holding text, and the folder it is read from.
func closedBook(t *testing.T, text string) (*spaceBook, string) {
	t.Helper()
	dir := t.TempDir()
	peopleRolesWrite(t, dir, map[string]string{"~alice/journal": text})
	return LoadSpaceBook(dir, nil), dir
}

// A private space's file says it is closed with ended = yes alone. Any word
// but yes or no, those of a made space among them, makes it one that can't
// be read: never open. A closed one keeps its title and its name.
func TestAPrivateSpacesEndedIsReadOrShutsIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		ended              string
		open, shut, broken bool
	}{
		{"", true, false, false},
		{"ended = no\n", true, false, false},
		{"ended = yes\n", false, true, false},
		{"ended = Yes\n", false, true, false},
		{"ended = private\n", false, true, true},
		{"ended = erased\n", false, true, true},
		{"ended = yess\n", false, true, true},
		{"ended = yes, no\n", false, true, true},
	} {
		b, _ := closedBook(t, "title = Journal\n"+c.ended)
		k := b.PrivateKept("alice", "journal")
		if k == nil {
			t.Fatalf("%q: not kept", c.ended)
		}
		if open, shut := b.PrivateSpace("alice", "journal"), b.PrivateShut("alice", "journal"); open != c.open || shut != c.shut || (k.Broken != "") != c.broken {
			t.Errorf("%q: open %v shut %v broken %q", c.ended, open, shut, k.Broken)
		}
		if !c.broken && k.Title != "Journal" {
			t.Errorf("%q: title %q", c.ended, k.Title)
		}
		if c.broken && !strings.Contains(k.Broken, "isn't yes or no") {
			t.Errorf("%q: broken as %q", c.ended, k.Broken)
		}
		if got := len(b.PrivateNames("alice")) == 1; got != c.open {
			t.Errorf("%q: among the open ones %v", c.ended, got)
		}
		if got := slices.Equal(b.PrivateKeptNames("alice"), []string{"journal"}); got == c.broken {
			t.Errorf("%q: kept names %v", c.ended, b.PrivateKeptNames("alice"))
		}
	}
}

// A private space without a file is not shut (its past is its user's);
// where its folder can't be told, or no book was read, it is.
func TestAPrivateSpaceIsShutWhereItCantBeTold(t *testing.T) {
	t.Parallel()
	b, _ := closedBook(t, "title = Journal\n")
	if b.PrivateShut("alice", "nosuch") || b.PrivateShut("bob", "journal") {
		t.Error("shut without a file")
	}
	unread := *b
	unread.unread.users = map[string]bool{"alice": true}
	if !unread.PrivateShut("alice", "nosuch") || unread.PrivateShut("bob", "journal") {
		t.Error("alice's files can't be listed: hers alone are shut")
	}
	unread.unread.all = true
	if !unread.PrivateShut("bob", "journal") || !(*spaceBook)(nil).PrivateShut("alice", "journal") {
		t.Error("no file can be told: not shut")
	}
}

// Closing a private space makes another stamp even where the file's time,
// size and mode stay as they were (what is read is hashed too).
func TestAPrivateSpacesClosingChangesTheStamp(t *testing.T) {
	t.Parallel()
	b, dir := closedBook(t, "title = J\nended = no \n")
	was := b.Key()
	b.private["alice"]["journal"].Ended = true
	if b.stampOf() == was {
		t.Error("the stamp doesn't say that it is closed")
	}
	file := filepath.Join(dir, "~alice", "journal")
	if err := os.WriteFile(file, []byte("title = J\nended = yes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if now := LoadSpaceBook(dir, b); now == b || now.PrivateSpace("alice", "journal") {
		t.Error("the closing isn't taken up")
	}
}

// A made space's file that says erased is a tombstone: nothing else of it
// is read, and it takes in no one, admins neither. The main space never
// ends, whatever its file says.
func TestAnErasedSpaceIsATombstone(t *testing.T) {
	t.Parallel()
	sp := ParseSpace("gone", "ended = Erased\ntitle = Secret\nmembers = bob:owns, admins:owns, b ad\nlisted = yes\narchived = yes\n")
	if !sp.Ended || !sp.Erased || sp.EndedPrivate || sp.Broken != "" || sp.Title != "gone" || sp.Entries != nil || sp.Unread != nil || sp.Listed || sp.Archived {
		t.Errorf("the tombstone: %+v", sp)
	}
	s, _ := peopleRolesSettings(t)
	list, _ := s.MembersIn(spaceOf("erased"))
	for _, user := range []string{"alice", "bob", "eve"} { // an admin, its owner once, a user
		if list.MembershipIn(s, user, false).In() {
			t.Errorf("%s is in it", user)
		}
	}
	if main := ParseSpace(place.MainSpaceFile, "ended = erased\nmembers = everyone\n"); main.Ended || main.Erased {
		t.Errorf("the main space: %+v", main)
	}
}

// A private space's file that is a link is Broken, never no file: said
// among what can't be read, taken from the book before while it stays so,
// and read again once the file is put back.
func TestAPrivateSpacesFileThatIsALinkIsBroken(t *testing.T) {
	t.Parallel()
	b, dir := closedBook(t, "title = Journal\n")
	file := filepath.Join(dir, "~alice", "journal")
	if err := errors.Join(os.Rename(file, file+".away"), os.Symlink(file+".away", file)); err != nil {
		t.Fatal(err)
	}
	linked := LoadSpaceBook(dir, b)
	if k := linked.PrivateKept("alice", "journal"); k == nil || k.Broken != msgSpaceNoFile || !linked.PrivateShut("alice", "journal") {
		t.Errorf("a link: %+v, want Broken and shut", k)
	}
	if got := linked.Unreadable(); !slices.Equal(got, []string{".zone/spaces/~alice/journal"}) {
		t.Errorf("said to be unreadable: %q", got)
	}
	if linked.Key() == b.Key() || LoadSpaceBook(dir, linked) != linked {
		t.Error("the change isn't told, or told again though nothing changed")
	}
	if err := os.Rename(file+".away", file); err != nil {
		t.Fatal(err)
	}
	if !LoadSpaceBook(dir, linked).PrivateSpace("alice", "journal") {
		t.Error("put back, it isn't open")
	}
}
