// Who reopens a closed private space and what they are told of it: its
// user everything, an admin its name and its user's, all others nothing.

package spaces

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// privateReopenSecrets: words of alice's journal and of bob's that no one
// but its user may be told.
var privateReopenSecrets = []string{"Quillwort", "Foxglove", "errands", "reading", "secretday", "open task"}

// privateReopenWiki: alice's private space journal with lists and a page,
// and bob's of the same name, both closed; dana is an admin.
func privateReopenWiki(t *testing.T, ph shared.PagesHeld, wk *spacesTestWiki) {
	t.Helper()
	wk.Settings().Users["dana"] = &people.User{Name: "dana", Role: "admin"}
	if !wk.Settings().IsAdmin("dana") {
		t.Fatal("dana is no admin")
	}
	journalWithLists(t, ph, wk)
	spacesWriteSpace(t, wk, "~alice/journal", "title = Quillwort\nended = yes\n")
	spacesByHand(t, wk, layouttest.Private("alice", "journal", "secretday.md"), "# Day\n")
	spacesWriteSpace(t, wk, "~bob/journal", "title = Foxglove\nended = yes\n")
}

// privateReopenTells: t fails where text says a word of privateReopenSecrets.
func privateReopenTells(t *testing.T, what, text string) {
	t.Helper()
	for _, word := range privateReopenSecrets {
		if strings.Contains(text, word) {
			t.Errorf("%s says %q: %s", what, word, text)
		}
	}
}

// An admin reopens another user's private space: asked by its name and its
// user alone, the yes to one journal none to another's; then its user
// alone reads it, not the admin, and neither the server's log nor
// .zone/spaces.log says more than that name.
func TestAnAdminReopensAPrivateSpaceForItsOwnerAlone(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	privateReopenWiki(t, ph, wk)
	alice, bob, dana := access.AsUser("alice"), access.AsUser("bob"), access.AsUser("dana")
	var ask *shared.AskError
	if err := wk.RestoreSpaceOp(ph, dana, "~bob/journal", ""); !errors.As(err, &ask) {
		t.Fatalf("bob's: %v", err)
	}
	bobs := ask.Digest()
	if err := wk.RestoreSpaceOp(ph, dana, "~alice/journal", bobs); !errors.As(err, &ask) || ask.Text() != "Reopen the private space journal of alice? Only alice will see it." {
		t.Fatalf("alice's, with the yes to bob's: %v", err)
	}
	privateReopenTells(t, "the question", ask.Error()+ask.Facts)
	log := plaintest.StderrOf(t, func() { privateReopened(t, ph, wk, dana, "alice", "journal") })
	if !strings.Contains(log, "dana reopened the private space journal of alice") {
		t.Errorf("the log: %q", log)
	}
	privateReopenTells(t, "the server's log", log)
	if b, _ := spacesReadFile(t, wk, wk.StatePath(people.SpacesLogName)); strings.Contains(string(b), "journal") {
		t.Errorf("spaces.log: %s", b)
	}
	day := layouttest.Private("alice", "journal", "secretday")
	if !wk.CanSee(alice, day) || wk.CanSee(dana, day) || wk.CanSee(bob, day) {
		t.Errorf("read by alice %v, dana %v, bob %v", wk.CanSee(alice, day), wk.CanSee(dana, day), wk.CanSee(bob, day))
	}
	if wk.Settings().Spaces().PrivateSpace("bob", "journal") {
		t.Error("bob's journal is open too")
	}
}

// What an admin is refused with says no more than the name and its user: a
// task file that can't be read isn't looked at, a change left unfinished is
// said without the title, which its user is told.
func TestAnAdminIsToldNothingOfAPrivateSpaceItCantReopen(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	privateReopenWiki(t, ph, wk)
	alice, dana := access.AsUser("alice"), access.AsUser("dana")
	spacesPathByHand(t, wk, wk.TaskFiles.Dir(journalOwner)+"/closed.json", "[[[", 0o600)
	var ask *shared.AskError
	if err := wk.RestoreSpaceOp(ph, alice, "~alice/journal", ""); err == nil || errors.As(err, &ask) || !strings.Contains(err.Error(), "Quillwort") {
		t.Errorf("alice past a file that can't be read: %v", err)
	}
	if err := wk.RestoreSpaceOp(ph, dana, "~alice/journal", ""); !errors.As(err, &ask) {
		t.Errorf("dana past it: %v", err)
	}
	closeOpenWrite(t, wk, `{"format": 2, "id": "0123456789abcdef", "kind": "space", "user": "alice", "at": "2026-12-20T10:00:00Z", "key": "~/alice/journal", "direction": "erase", "erase": {"owner": "alice"}, "stage": "clean"}`)
	err := wk.RestoreSpaceOp(ph, dana, "~alice/journal", "")
	if !spacesRefusedWith(err, refusal.RefusedConflict) || !strings.HasPrefix(err.Error(), "The private space journal of alice is being deleted for good, ") {
		t.Fatalf("dana beside its deletion: %v", err)
	}
	privateReopenTells(t, "the refusal", err.Error())
	if err := wk.RestoreSpaceOp(ph, alice, "~alice/journal", ""); err == nil || !strings.HasPrefix(err.Error(), "Quillwort is being deleted for good, ") {
		t.Errorf("alice beside its deletion: %v", err)
	}
}

// Closed on Spaces lists each closed private space to who reopens it: to
// its user by its title, to an admin by its name and user alone (the type
// has no other field), and no operation of anyone else's finds it, in the
// words for one that never was. A space that is open is listed to nobody
// there and no admin closes it.
func TestAClosedPrivateSpaceIsListedAndReopenedByItsOwnerAndAnAdminAlone(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	privateReopenWiki(t, ph, wk)
	less := func(who string, l access.Less) access.Asker { return l.Asker(who) }
	dev := []string{"dev"}
	mine := []people.Space{{Name: "journal", Title: "Quillwort"}}
	for _, c := range []struct {
		what   string
		who    access.Asker
		own    []people.Space
		others []PrivateClosed
	}{
		{"alice", access.AsUser("alice"), mine, nil},
		{"dana, an admin", access.AsUser("dana"), nil, []PrivateClosed{{"alice", "journal"}, {"bob", "journal"}}},
		{"bob", access.AsUser("bob"), []people.Space{{Name: "journal", Title: "Foxglove"}}, nil},
		{"frank", access.AsUser("frank"), nil, nil},
		{"vera, a viewer", access.AsUser("vera"), nil, nil},
		{"a visitor", access.AsUser(store.Visitor), nil, nil},
		{"no one", access.Asker{}, nil, nil},
		{"alice only reading", less("alice", access.Less{ReadOnly: true}), nil, nil},
		{"alice without Private", access.Asker{Name: "alice", NoPrivate: true}, nil, nil},
		{"dana only reading", less("dana", access.Less{ReadOnly: true}), nil, nil},
		{"dana given dev alone", less("dana", access.Less{Spaces: &dev}), nil, nil},
		{"dana without Private", access.Asker{Name: "dana", NoPrivate: true}, nil, nil},
	} {
		own, others := wk.ClosedPrivate(&shared.Req{User: c.who})
		if !reflect.DeepEqual(own, c.own) || !reflect.DeepEqual(others, c.others) {
			t.Errorf("%s is listed %+v and %+v", c.what, own, others)
		}
		if own, others := wk.ClosedPrivate(&shared.Req{User: c.who, Sharing: true}); own != nil || others != nil {
			t.Errorf("%s in sharing mode: %+v, %+v", c.what, own, others)
		}
		var ask *shared.AskError
		err := wk.RestoreSpaceOp(ph, c.who, "~alice/journal", "")
		if may := c.own != nil && c.own[0].Title == "Quillwort" || c.others != nil; may != errors.As(err, &ask) || !may && err != refusal.ErrNotFound {
			t.Errorf("%s reopens alice's: %v", c.what, err)
		}
	}
	dana := access.AsUser("dana")
	for _, file := range []string{"~alice/nosuch", "~ghost/journal", "~alice/home", "~alice/index", "~alice/", "~/x", "~alice", "~alice/journal/x", "~alice/../alice/journal", "~Alice/journal"} {
		if err := wk.RestoreSpaceOp(ph, dana, file, ""); err != refusal.ErrNotFound {
			t.Errorf("Reopen of %s: %v", file, err)
		}
		if err := wk.EndSpaceOp(ph, access.AsUser("alice"), file, ""); err != refusal.ErrNotFound {
			t.Errorf("Close of %s: %v", file, err)
		}
	}
	privateReopened(t, ph, wk, access.AsUser("alice"), "alice", "journal")
	if own, others := wk.ClosedPrivate(&shared.Req{User: dana}); own != nil || !reflect.DeepEqual(others, []PrivateClosed{{"bob", "journal"}}) {
		t.Errorf("after alice's is open dana is listed %+v, %+v", own, others)
	}
	if err := wk.EndSpaceOp(ph, dana, "~alice/journal", privateCloseYes(ph, wk, access.AsUser("alice"), "journal")); err != refusal.ErrNotFound {
		t.Errorf("dana closes alice's: %v", err)
	}
}

// The private space of a user taken out of the wiki is reopened by no one
// and not listed; added again, they have it back. One whose file can't be
// read, or says ended = private, stays shut to its user and to an admin.
func TestAPrivateSpaceNobodyReopens(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	privateReopenWiki(t, ph, wk)
	dana := access.AsUser("dana")
	shut := func(when string, alices bool) {
		t.Helper()
		if _, others := wk.ClosedPrivate(&shared.Req{User: dana}); len(others) != 1 {
			t.Errorf("%s: dana is listed %+v", when, others)
		}
		for _, who := range []string{"dana", "alice"} {
			if err := wk.RestoreSpaceOp(ph, access.AsUser(who), "~alice/journal", ""); err != refusal.ErrNotFound {
				t.Errorf("%s: %s reopens it: %v", when, who, err)
			}
		}
		if alices && wk.CanSee(access.AsUser("alice"), layouttest.Private("alice", "journal", "secretday")) {
			t.Errorf("%s: alice reads it", when)
		}
	}
	users := wk.Settings().Users
	was := users["alice"]
	delete(users, "alice")
	shut("alice removed", false)
	users["alice"] = was
	for _, ended := range []string{"private", "erased", "yess"} {
		spacesWriteSpace(t, wk, "~alice/journal", "title = Quillwort\nended = "+ended+"\n")
		shut("ended = "+ended, true)
	}
	spacesWriteSpace(t, wk, "~alice/journal", "title = Quillwort\nended = yes\n")
	privateReopened(t, ph, wk, dana, "alice", "journal")
}
