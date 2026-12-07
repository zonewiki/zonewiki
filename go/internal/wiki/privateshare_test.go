package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sharedJournal: alice's private space journal, Journal, holding day and
// its home, and a page of her personal space linking to day.
func sharedJournal(t *testing.T) *Wiki {
	t.Helper()
	wk := spacesWiki(t)
	writePages(t, wk, "spaces/~/alice/journal/index", "spaces/~/alice/journal/day")
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "spaces/~/alice/plans.md"), []byte("# Plans\n\n[[spaces/~/alice/journal/day]]\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.MakePrivateSpaceOp(AsUser("alice"), "journal", "Journal"); err != nil {
		t.Fatal(err)
	}
	return wk
}

// Share… asks first who will see the pages, from the list as typed, and
// writes nothing before the yes: bob sees nothing, no made space's file.
// With the yes: the made space's file (alice owning, bob writing), the
// folder moved into it, the private space's file away, in that order; bob
// sees the pages then, and alice's link from her personal page follows.
func TestSharePrivateAsksWhoWillSeeThenWritesTheFileMovesAndTakesThePrivateFileAway(t *testing.T) {
	wk := sharedJournal(t)
	alice, bob := AsUser("alice"), AsUser("bob")
	entries := []SpaceEntry{{"bob", SpaceWrites}}
	ask := (*AskError)(nil)
	_, err := wk.SharePrivateOp(alice, "journal", "journal", "", entries, "")
	if !errors.As(err, &ask) {
		t.Fatalf("not asked: %v", err)
	}
	if got := ask.Text(); !strings.Contains(got, "2 pages (spaces/~/alice/journal/day …) will be seen by bob and alice (Journal)") || !strings.Contains(got, "New to it: bob.") {
		t.Errorf("the question: %s", got)
	}
	if wk.SpaceNameTaken("journal") || wk.CanSee(bob, "spaces/~/alice/journal/day") {
		t.Fatal("something written before the yes")
	}
	name, err := wk.SharePrivateOp(alice, "journal", "journal", "", entries, ask.Digest())
	if err != nil || name != "journal" {
		t.Fatalf("shared: %q, %v", name, err)
	}
	sp, ok := wk.Space("journal")
	if !ok || sp.Title != "Journal" || SpaceEntriesText(sp.Entries) != "bob:writes, alice:owns" {
		t.Errorf("the made space: %+v", sp)
	}
	if !wk.CanSee(bob, "spaces/journal/day") || Exists(filepath.Join(wk.Cfg.Data, "spaces/~/alice/journal/day.md")) {
		t.Error("the folder didn't move")
	}
	if wk.PrivateSpaceTitle(alice, "journal") != "" || Exists(wk.StatePath(spaceFilesDir, "~alice", "journal")) {
		t.Error("the private space's file is left")
	}
	if b, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, "spaces/~/alice/plans.md")); !strings.Contains(string(b), "[[spaces/journal/day") {
		t.Errorf("alice's link: %s", b)
	}
}

// The question names everyone's people for everyone; a name no user or
// group has, a taken name, another user's private space, and who may
// not make a made space are refused, and nothing is written.
func TestSharePrivateRefusesWhatMakeASpaceRefusesAndAnotherUsersSpace(t *testing.T) {
	wk := sharedJournal(t)
	alice := AsUser("alice")
	ask := (*AskError)(nil)
	if _, err := wk.SharePrivateOp(alice, "journal", "jj", "", []SpaceEntry{{"everyone", SpaceReads}}, ""); !errors.As(err, &ask) ||
		!strings.Contains(ask.Text(), "will be seen by everyone") || !strings.Contains(ask.Text(), "bob") || !strings.Contains(ask.Text(), "dana") {
		t.Errorf("everyone: %v", err)
	}
	for _, c := range []struct {
		who         Asker
		space, name string
		entries     []SpaceEntry
		want        string
	}{
		{alice, "journal", "jj", []SpaceEntry{{"nobody", SpaceWrites}}, "nobody"},
		{alice, "journal", "dev", nil, "taken"},
		{AsUser("bob"), "journal", "jj", nil, "not found"},
		{AsUser("vera"), "journal", "jj", nil, ""},
		{alice, "nosuch", "jj", nil, "not found"},
	} {
		_, err := wk.SharePrivateOp(c.who, c.space, c.name, "", c.entries, "")
		if err == nil || errors.As(err, &ask) || !strings.Contains(strings.ToLower(err.Error()), c.want) {
			t.Errorf("%s shares %s as %s: %v", c.who.Name, c.space, c.name, err)
		}
	}
	if wk.SpaceNameTaken("jj") || wk.PrivateSpaceTitle(alice, "journal") == "" {
		t.Error("something written")
	}
}

// What the move can't make is refused before the question, and nothing
// is written: a connection of alice's given Private alone, which writes in
// no made space, and a guide in the folder, which would be the made
// space's guide.
func TestSharePrivateRefusesWhatCantMoveBeforeAsking(t *testing.T) {
	wk := sharedJournal(t)
	writePages(t, wk, "spaces/~/alice/journal/AGENTS")
	for _, c := range []struct {
		who  Asker
		want string
	}{{AsUser("alice").WithSpaces([]string{"private"}), "aren't yours to move"}, {AsUser("alice"), "AGENTS"}} {
		_, err := wk.SharePrivateOp(c.who, "journal", "jj", "", nil, "x")
		if ask := (*AskError)(nil); err == nil || errors.As(err, &ask) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v", c.who, err)
		}
	}
	if Exists(wk.StatePath(spaceFilesDir, "jj")) || wk.PrivateSpaceTitle(AsUser("alice"), "journal") != "Journal" {
		t.Error("something written")
	}
}

// A move that writes nothing after the made space's file (git can't say
// what is uncommitted): the file is taken away again, with a line in
// .zone/spaces.log as its making had, and the private space and its pages
// stay as they were.
func TestSharePrivateWhoseMoveFailsLeavesNoMadeSpace(t *testing.T) {
	wk := sharedJournal(t)
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	alice := AsUser("alice")
	ask := (*AskError)(nil)
	if _, err := wk.SharePrivateOp(alice, "journal", "jj", "", nil, ""); !errors.As(err, &ask) {
		t.Fatalf("not asked: %v", err)
	}
	failingGit(t, "status")
	var err error
	stderrOf(t, func() { _, err = wk.SharePrivateOp(alice, "journal", "jj", "", nil, ask.Digest()) })
	if err == nil || errors.As(err, &ask) {
		t.Fatalf("moved: %v", err)
	}
	if _, ok := wk.Space("jj"); ok || Exists(wk.StatePath(spaceFilesDir, "jj")) {
		t.Error("the made space is left")
	}
	if log := fileText(t, wk.StatePath("spaces.log")); strings.Count(log, `"space":"jj"`) != 2 || !strings.Contains(log, `"removed":["alice"]`) {
		t.Errorf("spaces.log: %s", log)
	}
	if wk.PrivateSpaceTitle(alice, "journal") != "Journal" || !Exists(filepath.Join(wk.Cfg.Data, "spaces/~/alice/journal/day.md")) {
		t.Error("the private space changed")
	}
}

// A made space of the name, even an empty one of alice's own with the same
// list, is a taken name: Share… makes its space or none.
func TestSharePrivateIntoAnExistingSpaceIsTaken(t *testing.T) {
	wk := sharedJournal(t)
	alice := AsUser("alice")
	entries := []SpaceEntry{{"bob", SpaceReads}}
	if _, err := wk.MakeSpaceOp(alice, "journal", "Journal", entries); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.SharePrivateOp(alice, "journal", "journal", "", entries, ""); err == nil || !strings.Contains(err.Error(), "taken") {
		t.Errorf("an existing space: %v", err)
	}
	if !wk.CanSee(alice, "spaces/~/alice/journal/day") || wk.CanSee(AsUser("bob"), "spaces/~/alice/journal/day") {
		t.Error("the pages")
	}
}

// rename_page's folder move (CheckFolderMove) refuses a space's own
// folder, a made one and the asker's private one, with the words that
// say what moves it; a folder in it moves.
func TestAFolderMoveRefusesASpacesOwnFolder(t *testing.T) {
	wk := sharedJournal(t)
	alice := AsUser("alice")
	writePages(t, wk, "spaces/dev/a/b")
	for folder, want := range map[string]string{
		"spaces/dev":             "spaces/dev/ is a space's own folder",
		"spaces/~/alice/journal": "Share… or Remove on Spaces moves a private space",
	} {
		if _, err := wk.CheckFolderMove(alice, folder, "spaces/~/alice/elsewhere", ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", folder, err)
		}
	}
	if _, err := wk.CheckFolderMove(alice, "spaces/dev/a", "spaces/dev/c", ""); err != nil {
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
	if _, err := wk.EnsurePrivateHome(AsUser("alice"), "journal"); err != nil {
		t.Fatal(err)
	}
	writePrivateHome := privateSpaceHomeText("Journal")
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "spaces/~/alice/journal/index.md"), []byte(writePrivateHome), 0o666); err != nil {
		t.Fatal(err)
	}
	alice, entries := AsUser("alice"), []SpaceEntry{{"bob", SpaceReads}}
	ask := (*AskError)(nil)
	if _, err := wk.SharePrivateOp(alice, "journal", "journal", "", entries, ""); !errors.As(err, &ask) {
		t.Fatalf("not asked: %v", err)
	}
	wk.BeginRequest()
	_, err := wk.SharePrivateOp(alice, "journal", "journal", "", entries, ask.Digest())
	wk.EndRequest()
	if err != nil {
		t.Fatalf("shared in one request: %v", err)
	}
	if !wk.CanSee(AsUser("bob"), "spaces/journal/day") || wk.PrivateSpaceTitle(alice, "journal") != "" {
		t.Error("not shared")
	}
	home, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, "spaces/journal/index.md"))
	if strings.Contains(string(home), "by you alone") || !strings.HasPrefix(string(home), "# Journal\n") {
		t.Errorf("the home: %s", home)
	}
}
