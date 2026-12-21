package spaces

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	sharedpkg "zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// sharedJournal: alice's private space journal, Journal, holding day and
// its home, and a page of her personal space linking to day.
func sharedJournal(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesSpacesWiki(t)
	spacesWritePages(t, wk, layouttest.Private("alice", "journal", "index"), layouttest.Private("alice", "journal", "day"))
	spacesByHand(t, wk, layouttest.Own("alice", "plans.md"), "# Plans\n\n[[/~/alice/journal/day]]\n")
	wk.WithPagesLocked(func(ph sharedpkg.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "Journal"); err != nil {
			t.Fatal(err)
		}
	})
	return wk
}

// Share… asks first who will see the pages, from the list as typed, and
// writes nothing before the yes: bob sees nothing, no made space's file.
// With the yes: the made space's file (alice owning, bob writing), the
// folder moved into it, the private space's file away, in that order; bob
// sees the pages then, and alice's link from her personal page follows.
func TestSharePrivateAsksWhoWillSeeThenWritesTheFileMovesAndTakesThePrivateFileAway(t *testing.T) {
	wk := sharedJournal(t)
	ph := sharedtest.HoldPages(t, wk)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	entries := []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}
	ask := (*sharedpkg.AskError)(nil)
	_, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", entries, "")
	if !errors.As(err, &ask) {
		t.Fatalf("not asked: %v", err)
	}
	if got := ask.Text(); !strings.Contains(got, "2 pages (~/alice/journal/day …) will be seen by bob and alice (Journal)") || !strings.Contains(got, "New to it: bob.") {
		t.Errorf("the question: %s", got)
	}
	if wk.SpaceNameTaken("journal") || wk.CanSee(bob, layouttest.Private("alice", "journal", "day")) {
		t.Fatal("something written before the yes")
	}
	name, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", entries, ask.Digest())
	if err != nil || name != "journal" {
		t.Fatalf("shared: %q, %v", name, err)
	}
	sp, ok := wk.Space("journal")
	if !ok || sp.Title != "Journal" || SpaceEntriesText(sp.Entries) != "bob:writes, alice:owns" {
		t.Errorf("the made space: %+v", sp)
	}
	if !wk.CanSee(bob, layouttest.Space("journal", "day")) || spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "day.md"))) {
		t.Error("the folder didn't move")
	}
	if wk.PrivateSpaceTitle(alice, "journal") != "" || spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", "journal")) {
		t.Error("the private space's file is left")
	}
	if b, _ := spacesReadFile(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Own("alice", "plans.md"))); !strings.Contains(string(b), "[[/journal/day") {
		t.Errorf("alice's link: %s", b)
	}
}

// The question names everyone's people for everyone; a name no user or
// group has, a taken name, another user's private space, and who may
// not make a made space are refused, and nothing is written.
func TestSharePrivateRefusesWhatMakeASpaceRefusesAndAnotherUsersSpace(t *testing.T) {
	wk := sharedJournal(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	ask := (*sharedpkg.AskError)(nil)
	if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", []people.SpaceEntry{{Who: "everyone", Role: people.SpaceReads}}, ""); !errors.As(err, &ask) ||
		!strings.Contains(ask.Text(), "will be seen by everyone") || !strings.Contains(ask.Text(), "bob") || !strings.Contains(ask.Text(), "dana") {
		t.Errorf("everyone: %v", err)
	}
	for _, c := range []struct {
		who         access.Asker
		space, name string
		entries     []people.SpaceEntry
		want        string
	}{
		{alice, "journal", "journal", []people.SpaceEntry{{Who: "nobody", Role: people.SpaceWrites}}, "nobody"},
		{access.AsUser("bob"), "journal", "journal", nil, "not found"},
		{access.AsUser("vera"), "journal", "journal", nil, ""},
		{alice, "nosuch", "nosuch", nil, "not found"},
	} {
		_, err := wk.SharePrivateOp(ph, c.who, c.space, c.name, "", c.entries, "")
		if err == nil || errors.As(err, &ask) || !strings.Contains(strings.ToLower(err.Error()), c.want) {
			t.Errorf("%s shares %s as %s: %v", c.who.Name, c.space, c.name, err)
		}
	}
	if wk.SpaceNameTaken("journal") || wk.SpaceNameTaken("nosuch") || wk.PrivateSpaceTitle(alice, "journal") == "" {
		t.Error("something written")
	}
	// Taken: a made space of the name she isn't in, never written to.
	spaceFileAlone(t, wk, "journal", "members = bob:owns\n")
	before, _ := spacesReadFile(t, wk, wk.StatePath(people.SpaceFilesDir, "journal"))
	if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", nil, ""); err == nil || errors.As(err, &ask) || !strings.Contains(err.Error(), "taken") {
		t.Errorf("a taken name: %v", err)
	}
	if after, _ := spacesReadFile(t, wk, wk.StatePath(people.SpaceFilesDir, "journal")); string(after) != string(before) || wk.PrivateSpaceTitle(alice, "journal") == "" {
		t.Errorf("bob's space written over: %q", after)
	}
}

// What the move can't make is refused before the question, and nothing
// is written: a connection of alice's given Private alone, which writes in
// no made space, and a guide in the folder, which would steer every
// member's assistant: moved or deleted first.
func TestSharePrivateRefusesWhatCantMoveBeforeAsking(t *testing.T) {
	wk := sharedJournal(t)
	ph := sharedtest.HoldPages(t, wk)
	spacesWritePages(t, wk, layouttest.Private("alice", "journal", "AGENTS"))
	for _, c := range []struct {
		who  access.Asker
		want string
	}{{access.AsUser("alice").WithSpaces([]string{"private"}), "aren't yours to move"}, {access.AsUser("alice"), "~/alice/journal/AGENTS is a guide"}, {access.AsUser("alice"), "move or delete it first"}} {
		_, err := wk.SharePrivateOp(ph, c.who, "journal", "journal", "", nil, "x")
		if ask := (*sharedpkg.AskError)(nil); err == nil || errors.As(err, &ask) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v", c.who, err)
		}
	}
	if spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "journal")) || wk.PrivateSpaceTitle(access.AsUser("alice"), "journal") != "Journal" {
		t.Error("something written")
	}
}

// A move that can't start (git can't say what is uncommitted) writes
// nothing: no made space's file or line in .zone/spaces.log, no move left
// open, and the private space, its pages and the links to them stay as
// they were.
func TestSharePrivateWhoseMoveFailsLeavesNoMadeSpace(t *testing.T) {
	spacesOnDiskOnly(t, "git's own failure (a git status that fails)")
	wk := sharedJournal(t)
	ph := sharedtest.HoldPages(t, wk)
	storetest.GitOn(t, wk.Store, "~/alice/journal")
	alice := access.AsUser("alice")
	ask := (*sharedpkg.AskError)(nil)
	if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", nil, ""); !errors.As(err, &ask) {
		t.Fatalf("not asked: %v", err)
	}
	spacesFailingGit(t, "status")
	var err error
	spacesStderrOf(t, func() { _, err = wk.SharePrivateOp(ph, alice, "journal", "journal", "", nil, ask.Digest()) })
	if err == nil || errors.As(err, &ask) {
		t.Fatalf("moved: %v", err)
	}
	if _, ok := wk.Space("journal"); ok || spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "journal")) || spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("journal"))) {
		t.Error("the made space is left")
	}
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("a move left open: %+v, %v", open, err)
	}
	if log := spacesFileText(t, wk, wk.StatePath("spaces.log")); strings.Contains(log, `"space":"journal"`) {
		t.Errorf("spaces.log: %s", log)
	}
	if wk.PrivateSpaceTitle(alice, "journal") != "Journal" || !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "day.md"))) {
		t.Error("the private space changed")
	}
	if plans := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Own("alice", "plans.md"))); !strings.Contains(plans, "[[/~/alice/journal/day]]") {
		t.Errorf("a link re-pointed by a move that failed: %s", plans)
	}
}

// A made space of the name, even an empty one of alice's own with the same
// list, is a taken name: Share… makes its space or none.
func TestSharePrivateIntoAnExistingSpaceIsTaken(t *testing.T) {
	wk := sharedJournal(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	entries := []people.SpaceEntry{{Who: "bob", Role: people.SpaceReads}}
	if _, err := wk.MakeSpaceOp(alice, "journal", "Journal", entries); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", entries, ""); err == nil || !strings.Contains(err.Error(), "taken") {
		t.Errorf("an existing space: %v", err)
	}
	if !wk.CanSee(alice, layouttest.Private("alice", "journal", "day")) || wk.CanSee(access.AsUser("bob"), layouttest.Private("alice", "journal", "day")) {
		t.Error("the pages")
	}
}

// rename_page's folder move (CheckFolderMove) refuses a space's own
// folder, a made one and the asker's private one, with the words that
// say what moves it; a folder in it moves.
func TestAFolderMoveRefusesASpacesOwnFolder(t *testing.T) {
	wk := sharedJournal(t)
	alice := access.AsUser("alice")
	spacesWritePages(t, wk, layouttest.Space("dev", "a/b"))
	storetest.GitOn(t, wk.Store, "dev")
	for folder, want := range map[string]string{
		layouttest.Space("dev"):                "dev/ is a space's own folder",
		layouttest.Private("alice", "journal"): "Share… or Remove on Spaces moves a private space",
	} {
		if _, err := wk.CheckFolderMove(alice, folder, layouttest.Own("alice", "elsewhere"), ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", folder, err)
		}
	}
	if _, err := wk.CheckFolderMove(alice, layouttest.Space("dev", "a"), layouttest.Space("dev", "c"), ""); err != nil {
		t.Errorf("a folder in a space: %v", err)
	}
}

// Share… runs whole in one request, as the route runs it: the made space's
// file a running request doesn't take up yet, the pages still move under
// it, and once the request ends bob sees them; the home Zonewiki wrote for
// the private space says who sees them now, and a spaces.log line is
// written for the space made.
func TestSharePrivateMovesThePagesInTheRequestThatWritesTheFile(t *testing.T) {
	wk := sharedJournal(t)
	ph := sharedtest.HoldPages(t, wk)
	if _, err := wk.EnsurePrivateHome(ph, access.AsUser("alice"), "journal"); err != nil {
		t.Fatal(err)
	}
	writePrivateHome := access.PrivateSpaceHomeText("Journal")
	spacesByHand(t, wk, layouttest.Private("alice", "journal", "index.md"), writePrivateHome)
	alice, entries := access.AsUser("alice"), []people.SpaceEntry{{Who: "bob", Role: people.SpaceReads}}
	ask := (*sharedpkg.AskError)(nil)
	if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", entries, ""); !errors.As(err, &ask) {
		t.Fatalf("not asked: %v", err)
	}
	wk.BeginRequest()
	_, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", entries, ask.Digest())
	wk.EndRequest()
	if err != nil {
		t.Fatalf("shared in one request: %v", err)
	}
	if !wk.CanSee(access.AsUser("bob"), layouttest.Space("journal", "day")) || wk.PrivateSpaceTitle(alice, "journal") != "" {
		t.Error("not shared")
	}
	home, _ := spacesReadFile(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("journal", "index.md")))
	if strings.Contains(string(home), "by you alone") || !strings.HasPrefix(string(home), "# Journal\n") {
		t.Errorf("the home: %s", home)
	}
}

// linkedJournal: alice's private space journal (day, other) linked to and
// from her personal page, a page of the main space and one of the made
// space team (alice, bob), and from a task of hers; journal not made
// private yet. Its clock stands at one time, so two of them, written
// moments apart, stamp their task alike.
func linkedJournal(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesSpacesWiki(t)
	spacesClock(t, wk, time.Date(2026, 5, 1, 12, 0, 0, 0, time.Local))
	spacesWriteSpace(t, wk, "team", "members = alice:owns, bob\n")
	spacesWriteSpace(t, wk, "ro", "members = bob:owns, alice:reads\n")
	for p, text := range map[string]string{
		layouttest.Private("alice", "journal", "day.md"):   "# Day\n\n[[/~/alice/home/plans]] [p](/page/~/alice/home/plans) [o](other.md) [[/main/notes]]\n",
		layouttest.Private("alice", "journal", "other.md"): "# Other\n\n[[/~/alice/journal/day]] [d](day.md) [a](/page/~/alice/journal/day) [[day]]\n",
		layouttest.Own("alice", "plans.md"):                "# Plans\n\n[[/~/alice/journal/day]] [d](/page/~/alice/journal/day)\n",
		layouttest.Space("team", "notes.md"):               "# Team\n\n[[/~/alice/journal/day]] [d](/page/~/alice/journal/day)\n",
		layouttest.Space("main", "notes.md"):               "# Notes\n\n[[/~/alice/journal/day]]\n",
		layouttest.Space("ro", "AGENTS.md"):                "# Guide\n\n[[/~/alice/journal/day]]\n",
	} {
		spacesByHand(t, wk, p, text)
	}
	data := jsonobj.Obj{}
	data.Set("title", "read [[/~/alice/journal/day]]")
	if _, err := wk.CreateTask(access.AsUser("alice"), data, "Create task"); err != nil {
		t.Fatal(err)
	}
	return wk
}

// dataTexts: every file of the wiki's folder but .zone's and git's, by path.
func dataTexts(t *testing.T, wk *spacesTestWiki) map[string]string {
	t.Helper()
	out := map[string]string{}
	if store.OpenerInUse() != nil {
		err := wk.FileStore().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
			p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(e.Rel))
			out[filepath.FromSlash(e.Rel)] = spacesFileText(t, wk, p)
			return true
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	err := filepath.WalkDir(wk.Cfg.Data, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() && (d.Name() == ".git" || d.Name() == people.StateDirName) {
			if err == nil {
				return filepath.SkipDir
			}
			return err
		}
		if !d.IsDir() {
			b, _ := spacesReadFile(t, wk, p)
			rel, _ := filepath.Rel(wk.Cfg.Data, p)
			out[rel] = string(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Share… re-points the links to the space's pages though its request
// doesn't see the made space yet (one request, so no one sees a
// half-moved space): it asks under the settings alice is put under, those
// with the made space in. The space's own pages, her personal page, her
// task and the page of a space whose readers all see the made one (team)
// follow, wikilinks and addresses alike; a page others read too (main's)
// keeps its link, so the space isn't named to them, and so does a guide
// she doesn't write (ro's). Links to other spaces stay as they are.
func TestSharePrivateRepointsTheLinksOfThoseWhoSeeTheSpace(t *testing.T) {
	spacesOnDiskOnly(t, "a space's folder renamed with its repository")
	alice, entries := access.AsUser("alice"), []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}
	shared := linkedJournal(t)
	shared.WithPagesLocked(func(ph sharedpkg.PagesHeld) {
		if _, err := shared.MakePrivateSpaceOp(ph, alice, "journal", "Journal"); err != nil {
			t.Fatal(err)
		}
	})
	var err error
	shared.WithPagesLocked(func(ph sharedpkg.PagesHeld) {
		_, err = shared.SharePrivateOp(ph, alice, "journal", "journal", "", entries, "")
	})
	if ask := (*sharedpkg.AskError)(nil); errors.As(err, &ask) {
		shared.BeginRequest() // as the route runs it: the made space waits for the request's end
		shared.WithPagesLocked(func(ph sharedpkg.PagesHeld) {
			_, err = shared.SharePrivateOp(ph, alice, "journal", "journal", "", entries, ask.Digest())
		})
		shared.EndRequest()
	}
	if err != nil {
		t.Fatalf("Share…: %v", err)
	}
	got := dataTexts(t, shared)
	for p, want := range map[string]string{
		layouttest.Space("journal", "day.md"):   "# Day\n\n[[/~/alice/home/plans]] [p](/page/~/alice/home/plans) [o](other.md) [[/main/notes]]\n",
		layouttest.Space("journal", "other.md"): "# Other\n\n[[/journal/day]] [d](day.md) [a](/page/journal/day) [[day]]\n",
		layouttest.Own("alice", "plans.md"):     "# Plans\n\n[[/journal/day]] [d](/page/journal/day)\n",
		layouttest.Space("team", "notes.md"):    "# Team\n\n[[/journal/day]] [d](/page/journal/day)\n",
		layouttest.Space("main", "notes.md"):    "# Notes\n\n[[/~/alice/journal/day]]\n",
		layouttest.Space("ro", "AGENTS.md"):     "# Guide\n\n[[/~/alice/journal/day]]\n",
	} {
		if got[p] != want {
			t.Errorf("%s: %q, want %q", p, got[p], want)
		}
	}
	if tasks := got[layouttest.Tasks(layouttest.Own("alice"), "tasks.json")]; !strings.Contains(tasks, `"read [[/journal/day]]"`) {
		t.Errorf("her task: %s", tasks)
	}
	for p := range got {
		if strings.HasPrefix(p, layouttest.Private("alice", "journal")+"/") {
			t.Errorf("%s is left in Private", p)
		}
	}
}

// Between the question and the yes the group design gains frank: the yes
// is to bob alone, so Share… asks again, naming frank, and writes nothing.
func TestSharePrivateAsksAgainWhenTheListTakesInSomeoneNew(t *testing.T) {
	wk := sharedJournal(t)
	ph := sharedtest.HoldPages(t, wk)
	alice, entries := access.AsUser("alice"), []people.SpaceEntry{{Who: "@design", Role: people.SpaceReads}}
	ask := (*sharedpkg.AskError)(nil)
	if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", entries, ""); !errors.As(err, &ask) {
		t.Fatalf("not asked: %v", err)
	}
	s := wk.Settings().WithUsers(maps.Clone(wk.Settings().Users))
	s.Users["frank"] = &people.User{Name: "frank", Groups: []string{"design"}}
	s.JoinGroups()
	wk.Current.Store(s)
	again := (*sharedpkg.AskError)(nil)
	if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", entries, ask.Digest()); !errors.As(err, &again) || !strings.Contains(again.Text(), "frank") {
		t.Fatalf("not asked again: %v", err)
	}
	if wk.SpaceNameTaken("journal") || wk.PrivateSpaceTitle(alice, "journal") != "Journal" {
		t.Error("shared on the old yes")
	}
}

// A home alice changed stays as she wrote it.
func TestSharePrivateLeavesAHomeAliceChanged(t *testing.T) {
	wk := sharedJournal(t)
	ph := sharedtest.HoldPages(t, wk)
	home := access.PrivateSpaceHomeText("Journal") + "mine\n"
	spacesByHand(t, wk, layouttest.Private("alice", "journal", "index.md"), home)
	alice := access.AsUser("alice")
	ask := (*sharedpkg.AskError)(nil)
	if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", nil, ""); !errors.As(err, &ask) {
		t.Fatalf("not asked: %v", err)
	}
	if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", nil, ask.Digest()); err != nil {
		t.Fatal(err)
	}
	if got := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("journal", "index.md"))); got != home {
		t.Errorf("the home: %q", got)
	}
}

// While Share… runs, as the route runs it (one request), bob, named in
// its list, reads as every request reads, again and again: he sees no
// space journal, or one with all its pages in and the private space gone.
func TestSharePrivateIsSeenWholeOrNotAtAll(t *testing.T) {
	wk := sharedJournal(t)
	spacesWritePages(t, wk, layouttest.Private("alice", "journal", "a"), layouttest.Private("alice", "journal", "b"), layouttest.Private("alice", "journal", "c"))
	alice, bob, entries := access.AsUser("alice"), access.AsUser("bob"), []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}
	ask := (*sharedpkg.AskError)(nil)
	wk.WithPagesLocked(func(ph sharedpkg.PagesHeld) {
		if _, err := wk.SharePrivateOp(ph, alice, "journal", "journal", "", entries, ""); !errors.As(err, &ask) {
			t.Fatalf("not asked: %v", err)
		}
	})
	done, seen := make(chan struct{}), make(chan string, 1)
	go func() {
		defer close(seen)
		for {
			wk.BeginRequest()
			wk.ReloadSettings()
			sp, ok := wk.Space("journal")
			if ok && wk.Sees(wk.PlaceOf(layouttest.Space("journal", "x")), bob) {
				for _, p := range []string{"day", "a", "b", "c"} {
					if !wk.CanSee(bob, layouttest.Space("journal", p)) || spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal"), p+".md")) {
						seen <- "half moved: " + p
					}
				}
				if wk.PrivateSpaceTitle(alice, "journal") != "" {
					seen <- "the private space still there"
				}
				_ = sp
			}
			wk.EndRequest()
			select {
			case <-done:
				return
			default:
			}
		}
	}()
	wk.BeginRequest()
	var err error
	wk.WithPagesLocked(func(ph sharedpkg.PagesHeld) {
		_, err = wk.SharePrivateOp(ph, alice, "journal", "journal", "", entries, ask.Digest())
	})
	wk.EndRequest()
	close(done)
	if msg, ok := <-seen; ok {
		t.Error(msg)
	}
	if err != nil || !wk.CanSee(bob, layouttest.Space("journal", "a")) {
		t.Fatalf("not shared: %v", err)
	}
}
