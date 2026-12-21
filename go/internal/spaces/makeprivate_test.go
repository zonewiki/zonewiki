package spaces

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// makePrivateWiki: spacesWiki with the space shed, alice its one entry,
// owning, holding the page beds, which plan in it and alice's notes in
// her personal space link to.
func makePrivateWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	for rel, text := range map[string]string{layouttest.Space("shed", "beds.md"): "# P\n", layouttest.Space("shed", "plan.md"): "# Plan\n\n[[shed/beds]]\n",
		layouttest.Own("alice", "notes.md"): "# Notes\n\n[[shed/beds]]\n"} {
		spacesByHand(t, wk, rel, text)
	}
	return wk
}

// makePrivate: the space name made private by user, asked and said yes
// to, under the page lock as the route holds it.
func makePrivateNow(t *testing.T, wk *spacesTestWiki, user access.Asker, name string) (err error) {
	t.Helper()
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		var ask *shared.AskError
		if err = wk.MakePrivateOp(ph, user, name, ""); !errors.As(err, &ask) {
			return
		}
		err = wk.MakePrivateOp(ph, user, name, wk.MakePrivateYes(user, name))
	})
	return err
}

// Make private is done only while the member list is one entry, the
// asker by name, owning: not for an admin who isn't in it (as for no
// space), nor with a
// second entry, a group (one of alice alone too: carol of dev is
// disabled), everyone or admins, nor for the main space. It is offered
// to an owner all the same, through a group too, so the refusal says why;
// never to one who doesn't own it, nor for the main space. Who isn't in
// the space finds none.
func TestMakePrivateIsDoneOnlyForTheOneOwningEntry(t *testing.T) {
	wk := makePrivateWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	if !wk.OffersMakePrivate(alice, "shed") || wk.OffersMakePrivate(access.AsUser("dana"), "shed") || wk.OffersMakePrivate(access.AsUser("bob"), "shed") {
		t.Fatal("offered to alice alone")
	}
	if err := wk.MakePrivateOp(ph, access.AsUser("bob"), "shed", ""); !errors.Is(err, refusal.ErrNotFound) {
		t.Errorf("bob, not in it: %v", err)
	}
	if err := wk.MakePrivateOp(ph, access.AsUser("dana"), "shed", ""); !errors.Is(err, refusal.ErrNotFound) {
		t.Errorf("an admin who isn't its entry: %v", err)
	}
	for _, members := range []string{"alice:owns, bob:reads", "@dev:owns", "alice:owns, everyone:reads", "alice:owns, admins:reads", "alice:writes, bob:owns"} {
		spacesWriteSpace(t, wk, "shed", "members = "+members+"\n")
		err := wk.MakePrivateOp(ph, alice, "shed", "")
		if wk.MakePrivateYes(alice, "shed") != "" || err == nil || errors.As(err, new(*shared.AskError)) {
			t.Errorf("%s: asked, or %v", members, err)
		}
		if owns := members != "alice:writes, bob:owns"; wk.OffersMakePrivate(alice, "shed") != owns {
			t.Errorf("%s: offered %v to alice, who owns it: %v", members, !owns, owns)
		}
	}
	spacesWriteSpace(t, wk, "main", "members = alice:owns\n")
	if wk.OffersMakePrivate(alice, "main") {
		t.Error("offered for the main space")
	}
	if err := wk.MakePrivateOp(ph, alice, "main", ""); err == nil || !strings.Contains(err.Error(), "main space") {
		t.Errorf("the main space: %v", err)
	}
	if !spacesThere(t, wk, layouttest.Space("shed", "beds.md")) {
		t.Error("a page moved")
	}
}

// Made private, the space's pages are in alice's Private, the links to
// them following on hers and the space's pages; the private space is
// there with the space's title; the made space has ended, its name still
// taken, its history read by alice.
func TestMakePrivateMovesThePagesIntoPrivateAndEndsTheSpace(t *testing.T) {
	wk := makePrivateWiki(t)
	alice := access.AsUser("alice")
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.MakePrivateOp(ph, alice, "shed", "nope"); !errors.As(err, &ask) || !strings.Contains(ask.Text(), layouttest.Private("alice", "shed")) {
			t.Fatalf("asked first: %v", err)
		}
	})
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{layouttest.Private("alice", "shed", "beds"), layouttest.Private("alice", "shed", "plan")} {
		if !spacesThere(t, wk, slug+".md") {
			t.Errorf("%s isn't there", slug)
		}
	}
	for _, rel := range []string{layouttest.Own("alice", "notes.md"), layouttest.Private("alice", "shed", "plan.md")} {
		if b := spacesTextOf(t, wk, rel); !strings.Contains(b, "[[~/alice/shed/beds]]") {
			t.Errorf("%s: %s", rel, b)
		}
	}
	if got := wk.PlaceOf(layouttest.Private("alice", "shed", "beds")); got != (place.Place{Kind: place.OfUser, Name: "alice", Space: "shed"}) || wk.PrivateSpaceTitle(alice, "shed") != "The shed" {
		t.Errorf("the private space: %+v %q", got, wk.PrivateSpaceTitle(alice, "shed"))
	}
	sp, ok := wk.Space("shed")
	if !ok || !sp.Ended || !wk.SpaceNameTaken("shed") || !wk.Sees(access.SpacePlace("shed"), alice) {
		t.Errorf("the made space: %+v", sp)
	}
	if spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("shed"))) {
		t.Error("the made space's folder is there")
	}
}

// The list is asked as stored, under its file's lock, when the pages
// move: a member added since the question (written to the file, not yet
// in effect) refuses it, and nothing moves or ends.
func TestMakePrivateIsRefusedForAMemberAddedInBetween(t *testing.T) {
	wk := makePrivateWiki(t)
	alice := access.AsUser("alice")
	yes := wk.MakePrivateYes(alice, "shed")
	if yes == "" {
		t.Fatal("not offered")
	}
	if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir, "shed"), []byte("members = alice:owns, bob:reads\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.MakePrivateOp(ph, alice, "shed", yes)
	})
	if ref, ok := refusal.RefusalOf(err); !ok || ref.Kind != refusal.RefusedConflict {
		t.Fatalf("made private: %v", err)
	}
	if !spacesThere(t, wk, layouttest.Space("shed", "beds.md")) || spacesThere(t, wk, layouttest.Private("alice", "shed", "beds.md")) || spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "shed"))) {
		t.Error("pages moved")
	}
	if wk.TakeSpacesNow(); !strings.Contains(spacesMembersOf(t, wk, "shed"), "bob") {
		t.Error("the list changed")
	}
}

// What is in the way refuses it before anything moves: a private space of the name,
// a folder of Private holding a page where its folder would land, or a
// link or a file there. A folder holding only uploads doesn't.
func TestMakePrivateIsRefusedByWhatIsInTheWay(t *testing.T) {
	alice := access.AsUser("alice")
	for _, c := range []struct {
		name, want string
		onDisk     bool // a link or a file at the folder's name: only a disk has it
		put        func(t *testing.T, wk *spacesTestWiki)
	}{
		{"private space", "You have a private space shed", false, func(t *testing.T, wk *spacesTestWiki) {
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if _, err := wk.MakePrivateSpaceOp(ph, alice, "shed", ""); err != nil {
					t.Fatal(err)
				}
			})
		}},
		{"folder", "folder ~/alice/shed", false, func(t *testing.T, wk *spacesTestWiki) {
			spacesByHand(t, wk, layouttest.Private("alice", "shed", "x.md"), "# P\n")
		}},
		{"link", "folder ~/alice/shed", true, func(t *testing.T, wk *spacesTestWiki) {
			if err := os.Symlink("/nowhere", filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "shed"))); err != nil {
				t.Fatal(err)
			}
		}},
		{"file", "folder ~/alice/shed", true, func(t *testing.T, wk *spacesTestWiki) {
			spacesPathByHand(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "shed")), "x", 0o666)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.onDisk {
				spacesOnDiskOnly(t, "a link or a file where a folder of Private would be")
			}
			wk := makePrivateWiki(t)
			c.put(t, wk)
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if err := wk.MakePrivateOp(ph, alice, "shed", ""); err == nil || !strings.Contains(err.Error(), c.want) || wk.MakePrivateYes(alice, "shed") != "" {
					t.Errorf("%s: %v", c.name, err)
				}
			})
			if sp, _ := wk.Space("shed"); sp.Ended || !spacesThere(t, wk, layouttest.Space("shed", "beds.md")) {
				t.Errorf("%s: something moved or ended", c.name)
			}
		})
	}
	// A folder holding no page, only uploads (what Share… leaves), is
	// taken as the private space's folder, its upload kept.
	wk := makePrivateWiki(t)
	up := layouttest.Private("alice", "shed", "_assets/x.png")
	spacesByHand(t, wk, up, "x")
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil || spacesTextOf(t, wk, up) != "x" {
		t.Errorf("only _assets: %v", err)
	}
}

// A stop before the private space's file is written (it can't be: a
// folder where its lock goes) leaves the pages a folder of alice's Private and
// the made space ended, its file never more readers than before; Only me
// then makes the space of the folder.
func TestMakePrivateStoppedBeforeItsFileLosesNothing(t *testing.T) {
	wk := makePrivateWiki(t)
	alice := access.AsUser("alice")
	yes := wk.MakePrivateYes(alice, "shed")
	lock := wk.StatePath(people.SpaceFilesDir, "~alice", ".shed.lock")
	if err := os.MkdirAll(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.MakePrivateOp(ph, alice, "shed", yes)
	})
	if err == nil || !strings.Contains(err.Error(), "Only me") {
		t.Fatalf("made private: %v", err)
	}
	if sp, _ := wk.Space("shed"); !sp.Ended || !spacesThere(t, wk, layouttest.Private("alice", "shed", "beds.md")) {
		t.Fatalf("ended %v, or the pages aren't in Private", sp.Ended)
	}
	if got := wk.PlaceOf(layouttest.Private("alice", "shed", "beds")); got != (place.Place{Kind: place.OfUser, Name: "alice"}) {
		t.Errorf("the folder: %+v", got)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "shed", "The shed"); err != nil || wk.PlaceOf(layouttest.Private("alice", "shed", "beds")).Space != "shed" {
			t.Errorf("Only me after: %v", err)
		}
	})
}

// A new page from a link on a page of alice's private space is offered in
// that space's folder, not the personal one; a private space she doesn't
// have is offered nowhere.
func TestANewPageFromAPrivateSpaceIsOfferedInIt(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
		t.Fatal(err)
	}
	from := access.NewFrom(wk.PlaceOf(layouttest.Private("alice", "journal", "day")))
	if target, _ := wk.SharedNewOffer(alice, "ideas", from); from != "private:journal" || target != layouttest.Private("alice", "journal", "ideas") {
		t.Errorf("%q: %q", from, target)
	}
	if target, _ := wk.SharedNewOffer(alice, "ideas", "private"); target != layouttest.Own("alice", "ideas") {
		t.Errorf("from the personal space: %q", target)
	}
	if target, _ := wk.SharedNewOffer(access.AsUser("bob"), "ideas", "private:journal"); target != "" {
		t.Errorf("bob, who has no journal: %q", target)
	}
}

// Where alice's folder in Private can't be looked at (here a file where
// it would be: not a folder, an error other than nothing there), Make
// private is refused as for something in the way, in words that name
// neither a path on the host nor the system's error.
func TestMakePrivateRefusesWhereHerFolderCantBeLookedAt(t *testing.T) {
	spacesOnDiskOnly(t, "a file where her folder in Private would be")
	wk := makePrivateWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	dir := filepath.Join(wk.Cfg.Data, layouttest.Own("alice"))
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	err := wk.MakePrivateOp(ph, access.AsUser("alice"), "shed", "")
	if err == nil || errors.As(err, new(*shared.AskError)) || wk.MakePrivateYes(access.AsUser("alice"), "shed") != "" {
		t.Fatalf("asked: %v", err)
	}
	if text := err.Error(); strings.Contains(text, wk.Cfg.Data) || strings.Contains(text, "not a directory") {
		t.Errorf("said: %s", text)
	}
	if !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("shed", "beds.md"))) {
		t.Error("a page moved")
	}
}

// A folder of hers of the space's name with a folder in it that can't be
// read is refused, not taken as holding no page.
func TestMakePrivateRefusesAFolderInTheWayThatCantBeRead(t *testing.T) {
	spacesOnDiskOnly(t, "a folder whose mode keeps it from being read")
	wk := makePrivateWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	shut := filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "shed", "_assets"))
	if err := os.MkdirAll(shut, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o777) })
	if _, err := os.ReadDir(shut); err == nil {
		t.Skip("this user reads every folder (root)")
	}
	if err := wk.MakePrivateOp(ph, access.AsUser("alice"), "shed", ""); err == nil || !strings.Contains(err.Error(), "folder ~/alice/shed") {
		t.Errorf("made private: %v", err)
	}
	if !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("shed", "beds.md"))) {
		t.Error("a page moved")
	}
}

// A member added while the space is made private, 200 times over: either
// the member is added first and nothing moves, or the pages move and the
// space ends with alice alone in its list; never bob in a space whose
// pages are in her Private, nor her pages there while it lives on.
func TestMakePrivateAndAMemberAddedTogetherEndConsistent(t *testing.T) {
	for i := range 200 {
		wk := makePrivateWiki(t)
		done := make(chan struct{})
		var over, unbegun atomic.Bool // Make private returned; it did so with no move begun
		go func() {
			defer close(done)
			for i%2 == 1 && !makePrivateMoveBegun(wk) && !spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, privateSpaceFile("alice", "shed"))) {
				if over.Load() { // it ended without moving: no wait for a move that never comes
					unbegun.Store(true)
					break
				}
				runtime.Gosched() // half the runs: added the moment the pages have moved
			}
			_ = wk.SpaceMembersOnHost("shed", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, nil)
		}()
		err := makePrivateNow(t, wk, access.AsUser("alice"), "shed")
		over.Store(true)
		<-done
		if unbegun.Load() {
			t.Fatalf("run %d: Make private moved nothing with no member added before it: %v", i, err)
		}
		sp := people.ReadSpace(wk.StatePath(people.SpaceFilesDir, "shed"), "shed")
		moved := spacesThere(t, wk, layouttest.Private("alice", "shed", "beds.md"))
		if moved && (!sp.Ended || !soleOwner(people.Space{Entries: sp.Entries}, "alice")) || !moved && sp.Ended {
			t.Fatalf("run %d: moved %v, ended %v, list %v", i, moved, sp.Ended, sp.Entries)
		}
	}
}

// makePrivateMoveBegun: Make private's move of shed has begun: its folder
// in alice's Private is on disk, where git keeps the wiki, else its page
// beds in the store (asked off the test's goroutine: no t).
func makePrivateMoveBegun(wk *spacesTestWiki) bool {
	if store.OpenerInUse() == nil {
		return pagefiles.Exists(filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "shed")))
	}
	there, _ := storage.Exists(context.Background(), wk.PageStore(), layouttest.Private("alice", "shed", "beds"))
	return there
}

// Stopped between the move and the end (the pages in alice's Private, the
// space there and empty, no private space's file), Make private again
// asks, saying the pages are there already, and finishes it: the private
// space made with the space's title, the space ended.
func TestMakePrivateStoppedAfterTheMoveIsFinishedByMakePrivateAgain(t *testing.T) {
	wk := makePrivateWiki(t)
	alice := access.AsUser("alice")
	var mk makePrivate
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		mk, err = wk.planMakePrivate(alice, "shed", true)
		if err == nil {
			_, _, _, err = wk.MoveFolderPages(ph, alice, mk.from, mk.to, "", "", mk.paths)
		}
	})
	if _, linksOnly := err.(*pages.LinksLeft); err != nil && !linksOnly {
		t.Fatal(err)
	}
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.MakePrivateOp(ph, alice, "shed", ""); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "~/alice/shed is in your Private already") {
			t.Fatalf("said: %v", err)
		}
	})
	if err := makePrivateNow(t, wk, alice, "shed"); err != nil {
		t.Fatal(err)
	}
	if sp, _ := wk.Space("shed"); !sp.EndedPrivate || wk.PrivateSpaceTitle(alice, "shed") != "The shed" || wk.PlaceOf(layouttest.Private("alice", "shed", "beds")).Space != "shed" {
		t.Errorf("not finished: %+v %q", sp, wk.PrivateSpaceTitle(alice, "shed"))
	}
}

// A space Make private ended says so in its file (ended = private) and is
// never restored nor changed, by its owner, an admin or the host, a yes to
// the question of an old reading of it too, refused with why; its list
// stays alice alone.
func TestASpaceMadePrivateIsNeverRestoredNorChanged(t *testing.T) {
	wk := makePrivateWiki(t)
	if err := makePrivateNow(t, wk, access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	path := wk.StatePath(people.SpaceFilesDir, "shed")
	before, _ := spacesReadFile(t, wk, path)
	if !strings.Contains(string(before), "ended = private") {
		t.Fatalf("its file: %q", before)
	}
	for _, who := range []string{"alice", "dana"} {
		u := access.AsUser(who)
		if wk.RestoresSpace(u, "shed") {
			t.Errorf("%s restores it", who)
		}
		for _, yes := range []string{"", spacesRestoreSpaceYes(wk, access.AsUser("dana"), "shed")} {
			if err := wk.RestoreSpaceOp(u, "shed", yes); err == nil || !strings.Contains(err.Error(), "closed it for good") || strings.Contains(err.Error(), "private") {
				t.Errorf("%s restores it: %v", who, err)
			}
		}
		changes := map[string]error{
			"members": wk.SpaceMembersOp(u, "shed", []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "bob", Role: people.SpaceWrites}}, ""),
			"title":   wk.SpaceTitleOp(u, "shed", "Yard"),
			"listed":  wk.SpaceListedOp(u, "shed", true),
			"archive": wk.SpaceArchiveOp(u, "shed", true),
		}
		for what, err := range changes {
			if err == nil || !strings.Contains(err.Error(), "closed it for good") || strings.Contains(err.Error(), "private") {
				t.Errorf("%s changes its %s: %v", who, what, err)
			}
		}
	}
	if err := errors.Join(wk.SpaceMembersOnHost("shed", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, nil), wk.SpaceTitleOnHost("shed", "Yard")); err == nil {
		t.Error("the host changes it")
	}
	if after, _ := spacesReadFile(t, wk, path); string(after) != string(before) {
		t.Errorf("its file changed: %q", after)
	}
}

// A write to a space Make private ended is refused with words that don't
// offer a restore, which can never be done (WriteRefused); a space ended
// the ordinary way keeps "Restore the space first".
func TestAWriteToASpaceMadePrivateOffersNoRestore(t *testing.T) {
	wk := makePrivateWiki(t)
	if err := makePrivateNow(t, wk, access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	sp, _ := wk.spaceOf("shed")
	got := wk.WriteRefused(access.AsUser("alice"), access.SpacePlace("shed")).String()
	if want := msgSpaceEndedPrivate.With(sp.Title).String(); got != want {
		t.Errorf("alice is told %q, want %q", got, want)
	}
}

// End's question to one alone in a made space says that an admin's later
// restore, with members added, shows them its pages' past, and names Make
// private only where it is offered: not with a folder shed in her Private
// already, nor in sharing mode, where a yes to it still holds. Where
// someone else is in it too, it says neither.
func TestEndAloneSaysARestoreShowsThePast(t *testing.T) {
	alice := access.AsUser("alice")
	none := func(*testing.T, *spacesTestWiki) {}
	for _, c := range []struct {
		name    string
		put     func(t *testing.T, wk *spacesTestWiki)
		want    string
		sharing bool
	}{
		{"offered", none, strings.TrimPrefix(string(msgSpaceEndAloneMakePrivate), "%s "), false},
		{"not offered", func(t *testing.T, wk *spacesTestWiki) {
			spacesWriteTestPage(t, wk, layouttest.Private("alice", "shed", "x.md"))
		}, strings.TrimPrefix(string(msgSpaceEndAlone), "%s "), false},
		{"sharing", none, strings.TrimPrefix(string(msgSpaceEndAlone), "%s "), true},
		{"not alone", func(t *testing.T, wk *spacesTestWiki) {
			spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns, bob:writes\n")
		}, "", false},
	} {
		wk := makePrivateWiki(t)
		c.put(t, wk)
		for _, pages := range []string{SpacePagesDelete, SpacePagesMove} {
			var ask *shared.AskError
			var err error
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				_, err = wk.EndSpaceOp(ph, alice, "shed", pages, place.MainSpaceFile, "old-shed", "", c.sharing)
			})
			if !errors.As(err, &ask) {
				t.Fatalf("%s %s: %v", c.name, pages, err)
			}
			text := ask.Text()
			if c.want != "" && !strings.HasSuffix(text, " "+c.want) {
				t.Errorf("%s %s: %q, want it ending %q", c.name, pages, text, c.want)
			}
			if c.want == "" && (strings.Contains(text, "restore") || strings.Contains(text, "Make private")) {
				t.Errorf("%s %s: %q", c.name, pages, text)
			}
			if c.name == "not offered" && strings.Contains(text, "Make private") {
				t.Errorf("%s %s names Make private: %q", c.name, pages, text)
			}
		}
		if c.sharing {
			var ask *shared.AskError
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if _, err := wk.EndSpaceOp(ph, alice, "shed", SpacePagesDelete, "", "", "", true); !errors.As(err, &ask) {
					t.Fatalf("not asked in sharing mode: %v", err)
				}
			})
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if _, err := wk.EndSpaceOp(ph, alice, "shed", SpacePagesDelete, "", "", ask.Digest(), true); err != nil {
					t.Errorf("a yes in sharing mode: %v", err)
				}
			})
		}
	}
}

// Restore checks ended = private under the file's lock too: a file that
// says so once the space was read as restorable refuses it.
func TestRestoreRefusesASpaceMadePrivateMeanwhile(t *testing.T) {
	wk := makePrivateWiki(t)
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\nended = yes\n")
	yes := spacesRestoreSpaceYes(wk, access.AsUser("dana"), "shed")
	if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir, "shed"), []byte("members = alice:owns\nended = private\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := wk.RestoreSpaceOp(access.AsUser("dana"), "shed", yes); err == nil || !strings.Contains(err.Error(), "closed it for good") || strings.Contains(err.Error(), "private") {
		t.Errorf("restored: %v", err)
	}
}

// An old ended file (ended = yes) is restored as before; one whose ended
// names no state can't be read, and is restored by no one; the main
// space never ends; an import keeps ended = private.
func TestEndedPrivateIsReadStrictly(t *testing.T) {
	wk := makePrivateWiki(t)
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\nended = privat\n")
	if sp, _ := wk.spaceOf("shed"); sp.Broken == "" || wk.RestoresSpace(access.AsUser("dana"), "shed") || wk.RestoreSpaceOp(access.AsUser("dana"), "shed", spacesRestoreSpaceYes(wk, access.AsUser("dana"), "shed")) == nil {
		t.Errorf("a word that is no state is read loosely: %+v", sp)
	}
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\nended = yes\n")
	if err := wk.RestoreSpaceOp(access.AsUser("dana"), "shed", spacesRestoreSpaceYes(wk, access.AsUser("dana"), "shed")); err != nil {
		t.Errorf("an old ended file isn't restored: %v", err)
	}
	if sp := people.ParseSpace(place.MainSpaceFile, "members = alice:owns\nended = private\n"); sp.Ended || sp.EndedPrivate {
		t.Errorf("the main space ended: %+v", sp)
	}
	out, _, why := ImportedSpaceFile("shed", "members = alice:owns\nended = private\n", wk.Settings())
	if why != "" || !strings.Contains(out, "ended = private") || strings.Contains(out, "ended = yes") {
		t.Errorf("imported: %q %s", out, why)
	}
}

// Share… copies the uploads its pages show and leaves the originals, with
// any other file, in the private space's folder; Make private of the made
// space then takes that folder, which holds no page, as the private
// space's folder again: the pages move back, the leftover b.pdf and
// a.png stay as they were, the copies in the made space go with its end, and alice's own a.png of another content, the
// name the copy back would take, is kept, the copy numbered beside it.
func TestMakePrivateAfterShareWithUploads(t *testing.T) {
	wk := sharedJournal(t)
	alice := access.AsUser("alice")
	files := map[string]string{
		layouttest.Private("alice", "journal", "day.md"):        "# Day\n\n![a](/spaces/~alice/journal/_assets/a.png)\n",
		layouttest.Private("alice", "journal", "_assets/a.png"): "shown",
		layouttest.Private("alice", "journal", "_assets/b.pdf"): "stray",
		layouttest.Uploads(layouttest.Own("alice"), "a.png"):    "hers",
	}
	for rel, text := range files {
		spacesByHand(t, wk, rel, text)
	}
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", nil, ""); !errors.As(err, &ask) {
			t.Fatalf("not asked: %v", err)
		}
	})
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", nil, ask.Digest()); err != nil {
			t.Fatal(err)
		}
	})
	if !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Uploads(layouttest.Space("journal"), "a.png"))) || !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "_assets/b.pdf"))) {
		t.Fatal("Share… didn't copy a.png or took b.pdf")
	}
	endFilesCommitted(t, wk) // the copies its end deletes are in git
	if err := makePrivateNow(t, wk, alice, "journal"); err != nil {
		t.Fatalf("made private: %v", err)
	}
	if !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "day.md"))) || spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("journal", "day.md"))) {
		t.Error("the pages didn't move back")
	}
	if spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Uploads(layouttest.Space("journal")))) {
		t.Error("the made space's copies are kept, which nothing restores")
	}
	for rel, text := range files {
		if strings.Contains(rel, layouttest.Uploads(layouttest.Main)) {
			if got := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))); got != text {
				t.Errorf("%s: %q", rel, got)
			}
		}
	}
	if sp, _ := wk.Space("journal"); !sp.EndedPrivate || wk.PrivateSpaceTitle(alice, "journal") == "" {
		t.Errorf("not ended, or no private space: %+v", sp)
	}
}
