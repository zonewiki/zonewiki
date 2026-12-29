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
		ended        string
		open, broken bool
	}{
		{"", true, false},
		{"ended = no\n", true, false},
		{"ended = yes\n", false, false},
		{"ended = Yes\n", false, false},
		{"ended = private\n", false, true},
		{"ended = erased\n", false, true},
		{"ended = yess\n", false, true},
		{"ended = yes, no\n", false, true},
	} {
		b, _ := closedBook(t, "title = Journal\n"+c.ended)
		k := b.PrivateKept("alice", "journal")
		if k == nil {
			t.Fatalf("%q: not kept", c.ended)
		}
		if open := b.PrivateSpace("alice", "journal"); open != c.open || (k.Broken != "") != c.broken {
			t.Errorf("%q: open %v broken %q", c.ended, open, k.Broken)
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

// A private space without a file isn't open, nor any where no book was
// read or the user's folder of files can't be listed; another user's is.
func TestAPrivateSpaceIsNotOpenWhereItCantBeTold(t *testing.T) {
	t.Parallel()
	b, dir := closedBook(t, "title = Journal\n")
	peopleRolesWrite(t, dir, map[string]string{"~bob/journal": "title = Bob's\n"})
	if b.PrivateSpace("alice", "nosuch") || b.PrivateSpace("bob", "journal") || (*spaceBook)(nil).PrivateSpace("alice", "journal") {
		t.Error("open without a file")
	}
	folder := filepath.Join(dir, "~alice")
	if err := errors.Join(os.Rename(folder, folder+"-away"), os.WriteFile(folder, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if unread := LoadSpaceBook(dir, b); unread.PrivateSpace("alice", "journal") || !unread.PrivateSpace("bob", "journal") {
		t.Error("alice's files can't be listed: hers alone aren't open")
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
	if !sp.Ended || !sp.Erased || sp.Broken != "" || sp.Title != "gone" || sp.Entries != nil || sp.Unread != nil || sp.Listed || sp.Archived {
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
	if k := linked.PrivateKept("alice", "journal"); k == nil || k.Broken != MsgSpaceNoFile || linked.PrivateSpace("alice", "journal") {
		t.Errorf("a link: %+v, want Broken and not open", k)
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

// A made space's file, or main's, that is a link or a folder is not known:
// no one's, named all the same, and said among what can't be read, as one
// that can't be looked at; the book stays the same while it does, and
// takes the file again once it is put back.
func TestAMadeSpacesFileThatIsALinkIsUnread(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	peopleRolesWrite(t, dir, map[string]string{"main": "members = everyone\n", "dev": "members = everyone\n", "ops": "members = everyone\n"})
	was := LoadSpaceBook(dir, nil)
	for _, name := range []string{"main", "dev"} {
		file := filepath.Join(dir, name)
		if err := errors.Join(os.Rename(file, file+".away"), os.Symlink(file+".away", file)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Remove(filepath.Join(dir, "ops")), os.Mkdir(filepath.Join(dir, "ops"), 0o700)); err != nil {
		t.Fatal(err)
	}
	b := LoadSpaceBook(dir, was)
	if got, want := b.Unreadable(), []string{".zone/spaces/dev", ".zone/spaces/main", ".zone/spaces/ops"}; !slices.Equal(got, want) {
		t.Errorf("Unreadable %q, want %q", got, want)
	}
	if got, all := b.MadeUnread(); all || !slices.Equal(got, []string{"dev", "ops"}) {
		t.Errorf("MadeUnread %q, %v", got, all)
	}
	for name, unseen := range map[string]bool{"dev": true, "ops": true, "main": true, "lab": false} {
		if why := b.SpaceFileUnseen(name); (why != "") != unseen || was.SpaceFileUnseen(name) != "" {
			t.Errorf("SpaceFileUnseen(%s) %q, before %q", name, why, was.SpaceFileUnseen(name))
		}
	}
	s := (&Settings{}).WithSpaceBook(b)
	if b.Space("dev") != nil || b.MainKept() != nil || !s.Names("dev") || !s.Names("ops") || s.Names("lab") {
		t.Errorf("dev %+v, main %+v; named: dev %v, ops %v, lab %v", b.Space("dev"), b.MainKept(), s.Names("dev"), s.Names("ops"), s.Names("lab"))
	}
	if b.Key() == was.Key() || LoadSpaceBook(dir, b) != b {
		t.Error("the change isn't told, or told again though nothing changed")
	}
	if err := os.Rename(filepath.Join(dir, "dev.away"), filepath.Join(dir, "dev")); err != nil {
		t.Fatal(err)
	}
	if LoadSpaceBook(dir, b).Space("dev") == nil {
		t.Error("put back, it isn't read")
	}
}

// A private space's file that couldn't be looked at but was read right
// after is Broken: an answer kept without a stat would never be read anew.
func TestAPrivateSpacesFileReadUnseenIsBroken(t *testing.T) {
	t.Parallel()
	if k := keepPrivate(Space{Name: "journal", Title: "J"}, nil, os.ErrPermission); k.Broken == "" || k.Title != "journal" {
		t.Errorf("unseen: %+v", k)
	}
	if k := keepPrivate(Space{Name: "journal", Title: "J"}, namesSeenInfo{}, nil); k.Broken != "" || k.Title != "J" || k.stat == nil {
		t.Errorf("seen: %+v", k)
	}
}

// namesSeenInfo: what looking at a file said.
type namesSeenInfo struct{ os.FileInfo }
