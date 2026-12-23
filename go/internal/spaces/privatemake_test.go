package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"

	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
)

// A private space is made by its user alone, as its file, and its name is
// checked against their own private spaces alone: bob makes a journal as
// alice has one, and either makes a private space of a made space's name;
// the words that name places and people, index, and a name no space may
// have are refused, and so is a second journal of alice's. Nothing goes
// into .zone/spaces.log. A viewer, a visitor and a connection not given
// Private make none.
func TestAPrivateSpaceIsMadeByItsUserAloneUnderAnyNameButTheirOwn(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	if name, err := wk.MakePrivateSpaceOp(ph, alice, " Journal ", "My journal"); err != nil || name != "journal" {
		t.Fatalf("alice's journal: %q, %v", name, err)
	}
	if b, err := spacesReadFile(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", "journal")); err != nil || string(b) != "title = My journal\n" {
		t.Errorf("its file: %q, %v", b, err)
	}
	for _, who := range []access.Asker{bob, alice} {
		if _, err := wk.MakePrivateSpaceOp(ph, who, "dev", ""); err != nil {
			t.Errorf("%s's dev beside the made space dev: %v", who.Name, err)
		}
	}
	if _, err := wk.MakePrivateSpaceOp(ph, bob, "journal", ""); err != nil {
		t.Errorf("bob's journal beside alice's: %v", err)
	}
	if b, _ := spacesReadFile(t, wk, wk.StatePath(people.SpaceFilesDir, "~bob", "journal")); string(b) != "title = journal\n" {
		t.Errorf("a file with no title given holds the name: %q", b)
	}
	if got := wk.PlaceOf(layouttest.Private("bob", "journal", "x")); got != (place.Place{Kind: place.OfUser, Name: "bob", Space: "journal"}) {
		t.Errorf("bob's journal: %+v", got)
	}
	if got := wk.PrivateSpaceTitle(alice, "journal"); got != "My journal" {
		t.Errorf("alice's journal is called %q", got)
	}
	_, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "Again")
	if ref, ok := refusal.RefusalOf(err); !ok || ref.Kind != refusal.RefusedExists || err.Error() != "You have a private space journal." {
		t.Errorf("a second journal: %v", err)
	}
	for _, name := range []string{"private", "main", "everyone", "admins", "index", layouttest.Tasks(layouttest.Main), ".x", "a/b", "~bob", ""} {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, name, ""); err == nil {
			t.Errorf("%q made", name)
		}
	}
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "lines", "a b"); err == nil {
		t.Error("a title of two lines")
	}
	for _, who := range []access.Asker{access.AsUser("vera"), access.AsUser(store.Visitor), {}, {Name: "alice", NoPrivate: true}} {
		if _, err := wk.MakePrivateSpaceOp(ph, who, "notes", ""); err == nil || wk.MayMakePrivateSpace(who) {
			t.Errorf("%+v made one", who)
		}
	}
	if b, err := spacesReadFile(t, wk, wk.StatePath(people.SpacesLogName)); !errors.Is(err, os.ErrNotExist) && strings.Contains(string(b), "journal") {
		t.Errorf("spaces.log names it: %s", b)
	}
}

// A new private space takes nothing of the personal space's: a page and a
// folder of its name there stay its. Its home is made at the
// first visit, saying that only its user sees its pages; another user has
// no home of that name.
func TestAPrivateSpaceMakesItsHomeAtTheFirstVisit(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	for _, rel := range []string{layouttest.Own("alice", "journal/old.md"), layouttest.Own("alice", "journal.md")} {
		spacesByHand(t, wk, rel, "# Day\n")
	}
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "Journal"); err != nil {
		t.Fatal(err)
	}
	spacesByHand(t, wk, layouttest.Private("alice", "journal", "day.md"), "# Day\n")
	if got := wk.PlaceOf(layouttest.Own("alice", "journal/old")); got.Space != "" {
		t.Errorf("the page in her folder of the name: %+v", got)
	}
	if got := wk.PlaceOf(layouttest.Private("alice", "journal", "day")); got.Space != "journal" {
		t.Errorf("its page: %+v", got)
	}
	if got := wk.PlaceOf(layouttest.Own("alice", "journal")); got.Space != "" {
		t.Errorf("the page beside it: %+v", got)
	}
	if !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "day.md"))) || !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Own("alice", "journal.md"))) {
		t.Error("a page moved")
	}
	if got := wk.PrivateSpaceHome(access.AsUser("bob"), "journal"); got != "" {
		t.Errorf("bob's home of alice's journal: %q", got)
	}
	slug, err := wk.EnsurePrivateHome(ph, alice, "journal")
	if err != nil || slug != layouttest.Private("alice", "journal", "index") {
		t.Fatalf("its home: %q, %v", slug, err)
	}
	b, _ := spacesReadFile(t, wk, filepath.Join(wk.Cfg.Data, slug+".md"))
	if !strings.HasPrefix(string(b), "# Journal\n") || !strings.Contains(string(b), "seen by you alone") {
		t.Errorf("its home holds %q", b)
	}
}

// Its title is changed, and it is closed, by its user alone: to bob alice's
// papers are a space that isn't there, whatever yes he sends. Close asks
// first, then keeps everything and shows it to nobody, alice neither, whom
// a title change tells that it is closed; Reopen shows it to her as it was.
func TestAPrivateSpaceClosedIsReadByNobodyUntilItIsReopened(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	page := filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "papers", "draft.md"))
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "papers", ""); err != nil {
		t.Fatal(err)
	}
	spacesByHand(t, wk, layouttest.Private("alice", "papers", "draft.md"), "# Draft\n")
	if err := wk.PrivateSpaceTitleOp(bob, "papers", "Bob's"); err != refusal.ErrNotFound {
		t.Errorf("bob titles alice's papers: %v", err)
	}
	if err := wk.EndSpaceOp(ph, bob, "~alice/papers", privateCloseYes(ph, wk, alice, "papers")); err != refusal.ErrNotFound {
		t.Errorf("bob closes alice's papers: %v", err)
	}
	if err := wk.PrivateSpaceTitleOp(alice, "papers", "Papers"); err != nil || wk.PrivateSpaceTitle(alice, "papers") != "Papers" {
		t.Errorf("its title: %q, %v", wk.PrivateSpaceTitle(alice, "papers"), err)
	}
	ask := (*shared.AskError)(nil)
	if err := wk.EndSpaceOp(ph, alice, "~alice/papers", ""); !errors.As(err, &ask) || ask.Text() != "Close your private space Papers? Everything in it is kept, but nobody can open it, you included, until it is reopened. You can reopen it under Closed, or delete it for good there. An admin sees its name and that it is yours, never what is in it, and can reopen it for you or delete it for good." {
		t.Fatalf("not asked: %v", err)
	}
	draft := layouttest.Private("alice", "papers", "draft")
	if !wk.CanSee(alice, draft) {
		t.Error("closed before the yes")
	}
	if err := wk.EndSpaceOp(ph, alice, "~alice/papers", ask.Digest()); err != nil {
		t.Fatal(err)
	}
	if !spacesExists(t, wk, page) || wk.CanSee(alice, draft) || wk.CanSee(bob, draft) || len(wk.PrivateSpaces(alice)) != 0 {
		t.Errorf("closed: its page there: %v, seen by alice: %v, by bob: %v", spacesExists(t, wk, page), wk.CanSee(alice, draft), wk.CanSee(bob, draft))
	}
	if err := wk.PrivateSpaceTitleOp(alice, "papers", "Again"); err == nil || err.Error() != msgSpaceEndedClosed.With("Papers").String() {
		t.Errorf("a closed one titled: %v", err)
	}
	if said := privateReopened(t, ph, wk, alice, "alice", "papers"); said != "Reopen your private space Papers? Only you will see it, with everything in it as it was." {
		t.Errorf("Reopen asks %q", said)
	}
	if !wk.CanSee(alice, draft) || wk.CanSee(bob, draft) || wk.PrivateSpaceTitle(alice, "papers") != "Papers" {
		t.Error("reopened, it isn't as it was")
	}
}

// Closing a private space and reopening it leaves what its user keeps of
// it as it was, theirs alone: their task in their personal list, its link
// to a page of the space still that page, a task list file kept in it left
// there and no page, their watches of the space and its page, its guide.
// While it is closed none of its pages is anyone's.
func TestAPrivateSpaceClosedAndReopenedKeepsItsUsersTasksWatchesAndGuide(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
		t.Fatal(err)
	}
	// A store other than git's keeps no .md in a task folder: no file to leave there.
	kept := !storetest.KeptWhole()
	for _, rel := range []string{layouttest.Private("alice", "journal", "day.md"), layouttest.Private("alice", "journal", "CLAUDE.md"), layouttest.Private("alice", "journal", "_tasks/open.md")} {
		if kept || !strings.Contains(rel, "/_tasks/") {
			spacesByHand(t, wk, rel, "# Day\n")
		}
	}
	spacesByHand(t, wk, layouttest.Own("alice", "x.md"), "# X\n") // her personal space's store made
	task := spacesOldTask("aaaa", "Write [the day](/~/alice/journal/day)")
	spacesWriteTasks(t, wk, taskmodel.UserOwner("alice"), task)
	wk.SetWatch(alice, wk.WatchKey(alice, layouttest.Private("alice", "journal", "day"), ""), true)
	wk.SetWatch(alice, wk.WatchKey(alice, "", layouttest.Private("alice", "journal")), true)
	check := func(when string) {
		t.Helper()
		if got := wk.FindTasks(alice, "aaaa"); len(got) != 1 || got[0].Owner != taskmodel.UserOwner("alice") {
			t.Errorf("%s: alice's task: %+v", when, got)
		}
		if got := wk.FindTasks(bob, "aaaa"); len(got) != 0 {
			t.Errorf("%s: bob finds it", when)
		}
		if got := wk.WatchedItems(alice); len(got) != 2 {
			t.Errorf("%s: alice watches %+v", when, got)
		}
		if got := wk.WatchedItems(bob); len(got) != 0 {
			t.Errorf("%s: bob watches %+v", when, got)
		}
		for _, slug := range []string{layouttest.Private("alice", "journal", "day"), layouttest.Private("alice", "journal", "CLAUDE")} {
			if !wk.CanSee(alice, slug) || wk.CanSee(bob, slug) || !wk.PageNamed(slug) {
				t.Errorf("%s: %s", when, slug)
			}
		}
		n := 0
		for _, p := range wk.IterPages() {
			if strings.HasPrefix(p.Slug, "~/alice/journal/") {
				n++
			}
			if strings.Contains(p.Slug, "/_tasks/") {
				t.Errorf("%s: a page %s", when, p.Slug)
			}
		}
		if n != 2 || kept && !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "_tasks/open.md"))) {
			t.Errorf("%s: %d pages in the folder", when, n)
		}
	}
	check("made")
	if err := wk.EndSpaceOp(ph, alice, "~alice/journal", privateCloseYes(ph, wk, alice, "journal")); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{layouttest.Private("alice", "journal", "day"), layouttest.Private("alice", "journal", "CLAUDE")} {
		if wk.CanSee(alice, slug) || wk.CanSee(bob, slug) {
			t.Errorf("closed: %s is read", slug)
		}
	}
	if got := wk.FindTasks(alice, "aaaa"); len(got) != 1 {
		t.Errorf("closed: alice's own task: %+v", got)
	}
	privateReopened(t, ph, wk, alice, "alice", "journal")
	check("reopened")
}

// A private space's file that can't be written makes no space and says
// so: bob's folder in .zone/spaces/ is a file here. Alice's folder there
// is hers alone to read, as the spaces' files are.
func TestAPrivateSpaceNotWrittenIsNoSpace(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir, "~bob"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("bob"), "journal", ""); err == nil {
		t.Error("made")
	}
	if got := wk.PrivateSpaces(access.AsUser("bob")); len(got) != 0 {
		t.Errorf("listed: %+v", got)
	}
	if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", ""); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{wk.StatePath(people.SpaceFilesDir, "~alice"), wk.StatePath(people.SpaceFilesDir, "~alice", "journal")} {
		if st, err := os.Stat(p); err != nil || st.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: %v, %v", p, st.Mode(), err)
		}
	}
}
