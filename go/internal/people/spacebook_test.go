package people

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/place"
)

// The space book's answers: a user's private spaces, which can't be read,
// the spaces that name a user, a group, everyone or the admins.
func TestTheSpaceBooksAnswers(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	b := s.Spaces()
	if got, ok := b.PrivateUnread("alice", "bad/x"); !ok || got != "bad" {
		t.Errorf("an empty private space's file: %q %v", got, ok)
	}
	for _, below := range []string{"journal/x", "nosuch/x", "bad", "home/x"} {
		if got, ok := b.PrivateUnread("alice", below); ok {
			t.Errorf("PrivateUnread(%s): %q", below, got)
		}
	}
	if !slices.Equal(b.PrivateNames("alice"), []string{"journal"}) || b.PrivateNames("bob") != nil {
		t.Errorf("private names: %v", b.PrivateNames("alice"))
	}
	// The personal spaces' files, kept apart: a title each, whatever else they
	// say, and among no private spaces' files.
	for user, want := range map[string]string{"alice": "Diary", "bob": "Private", "eve": "Private"} {
		if got := b.HomeTitle(user); got != want {
			t.Errorf("%s's home is called %q, want %q", user, got, want)
		}
	}
	if got := b.HomeOwners(); !slices.Equal(got, []string{"alice", "bob", "eve"}) {
		t.Errorf("whose homes' files are kept: %q", got)
	}
	for user, want := range map[string]string{"alice": "", "bob": ".zone/spaces/~bob/home line 2", "eve": ""} { // no word of bob's: it may be his title
		if got := b.homes[user].Broken; got != want {
			t.Errorf("%s's home's file is broken: %q, want %q", user, got, want)
		}
	}
	files, _ := b.PrivateFiles("alice")
	if !slices.Equal(files, []string{"bad", "journal", "shut"}) || !slices.Equal(b.PrivateKeptNames("alice"), []string{"journal", "shut"}) ||
		b.PrivateKept("alice", "home") != nil || b.PrivateSpace("alice", "home") || s.Names("~/alice/home") || s.Names("~/bob/home") ||
		slices.Contains(b.Unreadable(), ".zone/spaces/~bob/home") || b.LeavesOut("bob", func(p place.Place) bool { return p.Kind == place.OfUser }) {
		t.Errorf("a home's file is read as a private space's: files %q, kept %q, unreadable %q", files, b.PrivateKeptNames("alice"), b.Unreadable())
	}
	if got := b.SpacesNaming("bob", []string{"all", "dev"}, true, false); !slices.Equal(got, []string{"arch", "dev", "odd", "old", "open", "ops", "sub"}) {
		t.Errorf("the spaces naming bob: %v", got)
	}
	if got := b.SpacesNaming("alice", nil, true, true); !slices.Equal(got, []string{"open", "ops", "sub"}) {
		t.Errorf("the spaces naming alice: %v", got)
	}
	if got := b.SpacesNaming("zed", nil, false, false); len(got) != 0 {
		t.Errorf("the spaces naming no one: %v", got)
	}
	if !slices.Equal(b.OfGroup("dev"), []string{"dev", "sub"}) || !slices.Equal(b.OfGroup("all"), []string{"ops"}) || b.OfGroup("nope") != nil {
		t.Errorf("OfGroup: %v %v", b.OfGroup("dev"), b.OfGroup("all"))
	}
	if !slices.Equal(b.Names(), []string{"arch", "broken", "dev", "empty", "erased", "odd", "old", "open", "ops", "sub"}) || b.MainKept() == nil || b.Key() == "" {
		t.Errorf("names %v", b.Names())
	}
	if odd := b.Space("odd"); !slices.Equal(odd.Unread, []string{"no_one:rules", "everyone:owns"}) || len(odd.Entries) != 1 {
		t.Errorf("odd: %v %v", odd.Entries, odd.Unread)
	}
	var none *spaceBook
	if none.Space("dev") != nil || none.MainKept() != nil || none.Names() != nil || none.OfGroup("dev") != nil || none.Key() != "" ||
		none.SpacesNaming("bob", nil, true, true) != nil || none.PrivateNames("alice") != nil ||
		none.HomeTitle("alice") != "Private" || none.HomeOwners() != nil {
		t.Error("no book answers something")
	}
	if _, ok := none.PrivateUnread("alice", "bad/x"); ok {
		t.Error("no book can't read a private space")
	}
}

// A book read again from unchanged files is the same book; each change
// makes a new one, and SpacesChange names what changed.
func TestTheSpaceBookIsReadAgain(t *testing.T) {
	t.Parallel()
	s, dir := peopleRolesSettings(t)
	b := s.Spaces()
	if again := LoadSpaceBook(dir, b); again != b {
		t.Fatal("unchanged files make a new book")
	}
	step := func(change func()) (was, now *spaceBook) {
		t.Helper()
		change()
		now = LoadSpaceBook(dir, b)
		was, b = b, now
		if now == was || now.Key() == was.Key() {
			t.Fatal("a change keeps the book")
		}
		return was, now
	}
	for _, c := range []struct {
		change func()
		want   string
	}{
		{func() { peopleRolesWrite(t, dir, map[string]string{"dev": "members = @dev:owns, eve\n"}) }, "dev"},
		{func() { peopleRolesWrite(t, dir, map[string]string{"new": "members = bob\n"}) }, "new"},
		{func() { _ = os.Remove(filepath.Join(dir, "open")) }, "open (gone)"},
		{func() { peopleRolesWrite(t, dir, map[string]string{"main": "members = everyone\n"}) }, "main"},
		{func() { _ = os.Remove(filepath.Join(dir, "main")) }, "main (gone)"},
		{func() { peopleRolesWrite(t, dir, map[string]string{"~alice/journal": "title = My journal\n"}) }, "a private space's file"},
		{func() { peopleRolesWrite(t, dir, map[string]string{"~alice/home": "title = Work\n"}) }, "a private space's file"},
		{func() { peopleRolesWrite(t, dir, map[string]string{"~eve/home": "title = Eve's\n"}) }, "a private space's file"},
		{func() { _ = os.Remove(filepath.Join(dir, "~bob", "home")) }, "a private space's file"},
	} {
		if was, now := step(c.change); SpacesChange(was, now) != c.want {
			t.Errorf("after the change: %q, want %q", SpacesChange(was, now), c.want)
		}
	}
	if b.HomeTitle("alice") != "Work" || b.HomeTitle("eve") != "Eve's" || LoadSpaceBook(dir, b) != b {
		t.Errorf("the homes' titles after the changes: %q, %q", b.HomeTitle("alice"), b.HomeTitle("eve"))
	}
	// What was read of it is in the stamp, not the file's time and size alone.
	was := b.stampOf()
	b.homes["alice"].Title = "Rest"
	if b.stampOf() == was {
		t.Error("the stamp doesn't say a home's title")
	}
}

// A space's file read: one missing or empty is broken, under its default
// title; its title, an ended Zonewiki doesn't know, and the main space never ended.
func TestReadSpace(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	peopleRolesWrite(t, dir, map[string]string{"empty": " \n", "dev": "title = Dev Team\nmembers = bob\n"})
	if sp := ReadSpace(filepath.Join(dir, "nosuch"), "nosuch"); sp.Broken == "" || sp.Title != "nosuch" {
		t.Errorf("a missing file: %+v", sp)
	}
	if sp := ReadSpace(filepath.Join(dir, "empty"), "main"); sp.Broken != MsgSpaceFileEmpty || sp.Title != MainSpaceTitle {
		t.Errorf("an empty file: %+v", sp)
	}
	if sp := ReadSpace(filepath.Join(dir, "dev"), "dev"); sp.Broken != "" || sp.Title != "Dev Team" || len(sp.Entries) != 1 {
		t.Errorf("dev: %+v", sp)
	}
	for name, want := range map[string][2]bool{"empty": {true, false}, "dev": {false, false}, "nosuch": {false, true}} {
		if empty, err := SpaceFileEmpty(filepath.Join(dir, name)); empty != want[0] || (err != nil) != want[1] {
			t.Errorf("SpaceFileEmpty of %s: %v, %v", name, empty, err)
		}
	}
	if sp := ParseSpace("x", "members = bob\nended = private\n"); sp.Broken == "" || !sp.MayBeErased || sp.Ended || sp.Erased || len(sp.Entries) != 0 {
		t.Errorf("ended = private: %+v", sp)
	}
	if sp := ParseSpace("main", "ended = yes\n"); sp.Ended || sp.Broken != "" {
		t.Errorf("the main space ended: %+v", sp)
	}
	if sp := ParseSpace("x", "archived = maybe\n"); sp.Broken == "" || sp.Archived {
		t.Errorf("archived = maybe: %+v", sp)
	}
	if sp := ParseSpace("x", "members = bob\nnonsense = 1\n"); sp.Broken == "" || len(sp.Entries) != 0 {
		t.Errorf("an unknown key: %+v", sp)
	}
}

// Nobody is in the main space only where its file is read and says so; one
// that is missing, empty or can't be read is a fault, and a list that names
// only who isn't there is somebody's word.
func TestNobodyInMain(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"members =\n": true, "title = Ours\nmembers =\n": true,
		"none": false, "": false, " \n": false, "nonsense = 1\n": false, "members\n": false,
		"members = ghost:owns\n": false, "members = every one\n": false, "members = everyone\n": false,
	} {
		dir := t.TempDir()
		if text != "none" {
			peopleRolesWrite(t, dir, map[string]string{place.MainSpaceFile: text})
		}
		if got := new(Settings).WithSpaceBook(LoadSpaceBook(dir, nil)).NobodyInMain(); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
	if new(Settings).NobodyInMain() {
		t.Error("nobody is in it, by settings that read no file")
	}
}

// What a space's log line says changed in its list: who came, whose role
// changed, who left (and what couldn't be read, which goes).
func TestASpaceLogLinesDiff(t *testing.T) {
	t.Parallel()
	var l SpaceLogLine
	l.Diff(Space{Entries: []SpaceEntry{{"bob", SpaceWrites}, {"eve", SpaceReads}}, Unread: []string{"x:y"}},
		[]SpaceEntry{{"bob", SpaceOwns}, {"carol", SpaceWrites}})
	if !slices.Equal(l.Added, []string{"carol:writes"}) || !slices.Equal(l.Changed, []string{"bob:owns"}) || !slices.Equal(l.Removed, []string{"eve", "x:y"}) {
		t.Errorf("added %v changed %v removed %v", l.Added, l.Changed, l.Removed)
	}
	if got := MainFirstList(); len(got) != 2 || got[0].String() != "everyone:writes" || got[1].String() != "admins:owns" {
		t.Errorf("the main space's first list: %v", got)
	}
}
