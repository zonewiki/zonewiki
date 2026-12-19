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
	if got := wk.PlaceOf(layouttest.Own("bob", "journal/x")); got != (place.Place{Kind: place.OfUser, Name: "bob", Space: "journal"}) {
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

// A folder of Private with the name becomes the space as it is: nothing is
// moved or committed, its pages are the space's, and the page of the same
// name beside it stays the personal space's. Its home is made at the
// first visit, saying that only its user sees its pages; another user has
// no home of that name.
func TestAPrivateSpaceAdoptsItsFolderAndMakesItsHomeAtTheFirstVisit(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	for _, rel := range []string{layouttest.Own("alice", "journal/day.md"), layouttest.Own("alice", "journal.md")} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(wk.Cfg.Data, rel)), 0o777); err != nil {
			t.Fatal(err)
		}
		spacesPathByHand(t, wk, filepath.Join(wk.Cfg.Data, rel), "# Day\n", 0o666)
	}
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "Journal"); err != nil {
		t.Fatal(err)
	}
	if got := wk.PlaceOf(layouttest.Own("alice", "journal/day")); got.Space != "journal" {
		t.Errorf("its page: %+v", got)
	}
	if got := wk.PlaceOf(layouttest.Own("alice", "journal")); got.Space != "" {
		t.Errorf("the page beside it: %+v", got)
	}
	if !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Own("alice", "journal/day.md"))) || !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Own("alice", "journal.md"))) {
		t.Error("a page moved")
	}
	if got := wk.PrivateSpaceHome(access.AsUser("bob"), "journal"); got != "" {
		t.Errorf("bob's home of alice's journal: %q", got)
	}
	slug, err := wk.EnsurePrivateHome(ph, alice, "journal")
	if err != nil || slug != layouttest.Own("alice", "journal/index") {
		t.Fatalf("its home: %q, %v", slug, err)
	}
	b, _ := spacesReadFile(t, wk, filepath.Join(wk.Cfg.Data, slug+".md"))
	if !strings.HasPrefix(string(b), "# Journal\n") || !strings.Contains(string(b), "seen by you alone") {
		t.Errorf("its home holds %q", b)
	}
}

// Its title is changed, and it is removed, by its user alone: to bob alice's
// papers are a space that isn't there. Remove asks first, then takes the
// file away alone: its pages stay, a folder of Private.
func TestAPrivateSpaceRemovedLeavesItsPagesAFolderOfPrivate(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	page := filepath.Join(wk.Cfg.Data, layouttest.Own("alice", "papers/draft.md"))
	if err := os.MkdirAll(filepath.Dir(page), 0o777); err != nil {
		t.Fatal(err)
	}
	spacesPathByHand(t, wk, page, "# Draft\n", 0o666)
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "papers", ""); err != nil {
		t.Fatal(err)
	}
	if err := wk.PrivateSpaceTitleOp(bob, "papers", "Bob's"); err != refusal.ErrNotFound {
		t.Errorf("bob titles alice's papers: %v", err)
	}
	if err := wk.RemovePrivateSpaceOp(ph, bob, "papers", removeYes(ph, wk, alice, "papers")); err != refusal.ErrNotFound {
		t.Errorf("bob removes alice's papers: %v", err)
	}
	if err := wk.PrivateSpaceTitleOp(alice, "papers", "Papers"); err != nil || wk.PrivateSpaceTitle(alice, "papers") != "Papers" {
		t.Errorf("its title: %q, %v", wk.PrivateSpaceTitle(alice, "papers"), err)
	}
	ask := (*shared.AskError)(nil)
	if err := wk.RemovePrivateSpaceOp(ph, alice, "papers", ""); !errors.As(err, &ask) || ask.Text() != "Papers will be a folder of Private again; its pages stay." {
		t.Fatalf("not asked: %v", err)
	}
	if wk.PlaceOf(layouttest.Own("alice", "papers/draft")).Space != "papers" {
		t.Error("removed before the yes")
	}
	if err := wk.RemovePrivateSpaceOp(ph, alice, "papers", removeYes(ph, wk, alice, "papers")); err != nil {
		t.Fatal(err)
	}
	if got := wk.PlaceOf(layouttest.Own("alice", "papers/draft")); got != (place.Place{Kind: place.OfUser, Name: "alice"}) || !spacesExists(t, wk, page) {
		t.Errorf("after: %+v, its page there: %v", got, spacesExists(t, wk, page))
	}
	if err := wk.PrivateSpaceTitleOp(alice, "papers", "Again"); err != refusal.ErrNotFound {
		t.Errorf("a removed one titled: %v", err)
	}
}

// A folder of Private spelled in another case becomes the space too, and
// its home is made in it, or is the index it holds in any case: never a
// second folder of the name beside it.
func TestAPrivateSpaceMakesItsHomeInItsFolderAsSpelled(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	for _, rel := range []string{layouttest.Own("alice", "Journal/day.md"), layouttest.Own("alice", "Notes/Index.md")} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(wk.Cfg.Data, rel)), 0o777); err != nil {
			t.Fatal(err)
		}
		spacesPathByHand(t, wk, filepath.Join(wk.Cfg.Data, rel), "# Day\n", 0o666)
	}
	for name, want := range map[string]string{"journal": layouttest.Own("alice", "Journal/index"), "notes": layouttest.Own("alice", "Notes/Index")} {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, name, ""); err != nil {
			t.Fatal(err)
		}
		if slug, err := wk.EnsurePrivateHome(ph, alice, name); err != nil || slug != want || !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, want+".md")) {
			t.Errorf("%s's home: %q, %v", name, slug, err)
		}
		if spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Own("alice"), name)) {
			t.Errorf("a second folder %s", name)
		}
	}
}

// Making a private space of a folder, removing it and making it again
// leaves what its user keeps of it as it was, theirs alone: their task
// still in their personal list once, its link to a page in the folder
// still that page, a task list file kept in the folder left there and no
// page, their watches of the folder and its page, its guide.
func TestAPrivateSpaceMadeAndRemovedKeepsItsUsersTasksWatchesAndGuide(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	// A store other than git's keeps no .md in a task folder: no file to leave there.
	kept := store.OpenerInUse() == nil
	for _, rel := range []string{layouttest.Own("alice", "journal/day.md"), layouttest.Own("alice", "journal/CLAUDE.md"), layouttest.Own("alice", "journal/_tasks/open.md")} {
		if kept || !strings.Contains(rel, layouttest.Tasks(layouttest.Main)) {
			spacesByHand(t, wk, rel, "# Day\n")
		}
	}
	task := spacesOldTask("aaaa", "Write [the day](/spaces/~/alice/journal/day)")
	spacesWriteTasks(t, wk, taskmodel.UserOwner("alice"), task)
	wk.SetWatch(alice, wk.WatchKey(alice, layouttest.Own("alice", "journal/day"), ""), true)
	wk.SetWatch(alice, wk.WatchKey(alice, "", layouttest.Own("alice", "journal")), true)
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
		for _, slug := range []string{layouttest.Own("alice", "journal/day"), layouttest.Own("alice", "journal/CLAUDE")} {
			if !wk.CanSee(alice, slug) || wk.CanSee(bob, slug) || !wk.PageNamed(slug) {
				t.Errorf("%s: %s", when, slug)
			}
		}
		n := 0
		for _, p := range wk.IterPages() {
			if strings.HasPrefix(p.Slug, "spaces/~/alice/journal/") {
				n++
			}
			if strings.Contains(p.Slug, layouttest.Tasks(layouttest.Main)) {
				t.Errorf("%s: a page %s", when, p.Slug)
			}
		}
		if n != 2 || kept && !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Own("alice", "journal/_tasks/open.md"))) {
			t.Errorf("%s: %d pages in the folder", when, n)
		}
	}
	check("before")
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
		t.Fatal(err)
	}
	check("made")
	if err := wk.RemovePrivateSpaceOp(ph, alice, "journal", removeYes(ph, wk, alice, "journal")); err != nil {
		t.Fatal(err)
	}
	check("removed")
	if err := wk.RemovePrivateSpaceOp(ph, alice, "journal", removeYes(ph, wk, alice, "journal")); err != refusal.ErrNotFound {
		t.Errorf("removed twice: %v", err)
	}
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
		t.Fatal(err)
	}
	check("made again")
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
