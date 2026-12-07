package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A private space is made by its user alone, as its file, and its name is
// checked against their own private spaces alone: bob makes a journal as
// alice has one, and either makes a private space of a made space's name;
// the words that name places and people, index, and a name no space may
// have are refused, and so is a second journal of alice's. Nothing goes
// into .zone/spaces.log. A viewer, a visitor and a connection not given
// Private make none.
func TestAPrivateSpaceIsMadeByItsUserAloneUnderAnyNameButTheirOwn(t *testing.T) {
	wk := spacesWiki(t)
	alice, bob := AsUser("alice"), AsUser("bob")
	if name, err := wk.MakePrivateSpaceOp(alice, " Journal ", "My journal"); err != nil || name != "journal" {
		t.Fatalf("alice's journal: %q, %v", name, err)
	}
	if b, err := os.ReadFile(wk.StatePath(spaceFilesDir, "~alice", "journal")); err != nil || string(b) != "title = My journal\n" {
		t.Errorf("its file: %q, %v", b, err)
	}
	for _, who := range []Asker{bob, alice} {
		if _, err := wk.MakePrivateSpaceOp(who, "dev", ""); err != nil {
			t.Errorf("%s's dev beside the made space dev: %v", who.Name, err)
		}
	}
	if _, err := wk.MakePrivateSpaceOp(bob, "journal", ""); err != nil {
		t.Errorf("bob's journal beside alice's: %v", err)
	}
	if b, _ := os.ReadFile(wk.StatePath(spaceFilesDir, "~bob", "journal")); string(b) != "title = journal\n" {
		t.Errorf("a file with no title given holds the name: %q", b)
	}
	if got := wk.PlaceOf("spaces/~/bob/journal/x"); got != (Place{Kind: OfUser, Name: "bob", Space: "journal"}) {
		t.Errorf("bob's journal: %+v", got)
	}
	if got := wk.PrivateSpaceTitle(alice, "journal"); got != "My journal" {
		t.Errorf("alice's journal is called %q", got)
	}
	_, err := wk.MakePrivateSpaceOp(alice, "journal", "Again")
	if ref, ok := RefusalOf(err); !ok || ref.Kind != RefusedExists || err.Error() != "You have a private space journal." {
		t.Errorf("a second journal: %v", err)
	}
	for _, name := range []string{"private", "main", "everyone", "admins", "index", "_tasks", ".x", "a/b", "~bob", ""} {
		if _, err := wk.MakePrivateSpaceOp(alice, name, ""); err == nil {
			t.Errorf("%q made", name)
		}
	}
	if _, err := wk.MakePrivateSpaceOp(alice, "lines", "a b"); err == nil {
		t.Error("a title of two lines")
	}
	for _, who := range []Asker{AsUser("vera"), AsUser(Visitor), {}, {Name: "alice", NoPrivate: true}} {
		if _, err := wk.MakePrivateSpaceOp(who, "notes", ""); err == nil || wk.MayMakePrivateSpace(who) {
			t.Errorf("%+v made one", who)
		}
	}
	if b, err := os.ReadFile(wk.StatePath(spacesLogName)); !errors.Is(err, os.ErrNotExist) && strings.Contains(string(b), "journal") {
		t.Errorf("spaces.log names it: %s", b)
	}
}

// A folder of Private with the name becomes the space as it is: nothing is
// moved or committed, its pages are the space's, and the page of the same
// name beside it stays the personal space's. Its home is made at the
// first visit, saying that only its user sees its pages; another user has
// no home of that name.
func TestAPrivateSpaceAdoptsItsFolderAndMakesItsHomeAtTheFirstVisit(t *testing.T) {
	wk := spacesWiki(t)
	alice := AsUser("alice")
	for _, rel := range []string{"spaces/~/alice/journal/day.md", "spaces/~/alice/journal.md"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(wk.Cfg.Data, rel)), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wk.Cfg.Data, rel), []byte("# Day\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := wk.MakePrivateSpaceOp(alice, "journal", "Journal"); err != nil {
		t.Fatal(err)
	}
	if got := wk.PlaceOf("spaces/~/alice/journal/day"); got.Space != "journal" {
		t.Errorf("its page: %+v", got)
	}
	if got := wk.PlaceOf("spaces/~/alice/journal"); got.Space != "" {
		t.Errorf("the page beside it: %+v", got)
	}
	if !Exists(filepath.Join(wk.Cfg.Data, "spaces/~/alice/journal/day.md")) || !Exists(filepath.Join(wk.Cfg.Data, "spaces/~/alice/journal.md")) {
		t.Error("a page moved")
	}
	if got := wk.PrivateSpaceHome(AsUser("bob"), "journal"); got != "" {
		t.Errorf("bob's home of alice's journal: %q", got)
	}
	slug, err := wk.EnsurePrivateHome(alice, "journal")
	if err != nil || slug != "spaces/~/alice/journal/index" {
		t.Fatalf("its home: %q, %v", slug, err)
	}
	b, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, slug+".md"))
	if !strings.HasPrefix(string(b), "# Journal\n") || !strings.Contains(string(b), "seen by you alone") {
		t.Errorf("its home holds %q", b)
	}
}

// Its title is changed, and it is removed, by its user alone: to bob alice's
// papers are a space that isn't there. Remove asks first, then takes the
// file away alone: its pages stay, a folder of Private.
func TestAPrivateSpaceRemovedLeavesItsPagesAFolderOfPrivate(t *testing.T) {
	wk := spacesWiki(t)
	alice, bob := AsUser("alice"), AsUser("bob")
	page := filepath.Join(wk.Cfg.Data, "spaces/~/alice/papers/draft.md")
	if err := os.MkdirAll(filepath.Dir(page), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("# Draft\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.MakePrivateSpaceOp(alice, "papers", ""); err != nil {
		t.Fatal(err)
	}
	if err := wk.PrivateSpaceTitleOp(bob, "papers", "Bob's"); err != ErrNotFound {
		t.Errorf("bob titles alice's papers: %v", err)
	}
	if err := wk.RemovePrivateSpaceOp(bob, "papers", wk.PrivateSpaceRemoveYes(alice, "papers")); err != ErrNotFound {
		t.Errorf("bob removes alice's papers: %v", err)
	}
	if err := wk.PrivateSpaceTitleOp(alice, "papers", "Papers"); err != nil || wk.PrivateSpaceTitle(alice, "papers") != "Papers" {
		t.Errorf("its title: %q, %v", wk.PrivateSpaceTitle(alice, "papers"), err)
	}
	ask := (*AskError)(nil)
	if err := wk.RemovePrivateSpaceOp(alice, "papers", ""); !errors.As(err, &ask) || ask.Text() != "Papers will be a folder of Private again; its pages stay." {
		t.Fatalf("not asked: %v", err)
	}
	if wk.PlaceOf("spaces/~/alice/papers/draft").Space != "papers" {
		t.Error("removed before the yes")
	}
	if err := wk.RemovePrivateSpaceOp(alice, "papers", wk.PrivateSpaceRemoveYes(alice, "papers")); err != nil {
		t.Fatal(err)
	}
	if got := wk.PlaceOf("spaces/~/alice/papers/draft"); got != (Place{Kind: OfUser, Name: "alice"}) || !Exists(page) {
		t.Errorf("after: %+v, its page there: %v", got, Exists(page))
	}
	if err := wk.PrivateSpaceTitleOp(alice, "papers", "Again"); err != ErrNotFound {
		t.Errorf("a removed one titled: %v", err)
	}
}

// A folder of Private spelled in another case becomes the space too, and
// its home is made in it, or is the index it holds in any case: never a
// second folder of the name beside it.
func TestAPrivateSpaceMakesItsHomeInItsFolderAsSpelled(t *testing.T) {
	wk := spacesWiki(t)
	alice := AsUser("alice")
	for _, rel := range []string{"spaces/~/alice/Journal/day.md", "spaces/~/alice/Notes/Index.md"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(wk.Cfg.Data, rel)), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wk.Cfg.Data, rel), []byte("# Day\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{"journal": "spaces/~/alice/Journal/index", "notes": "spaces/~/alice/Notes/Index"} {
		if _, err := wk.MakePrivateSpaceOp(alice, name, ""); err != nil {
			t.Fatal(err)
		}
		if slug, err := wk.EnsurePrivateHome(alice, name); err != nil || slug != want || !Exists(filepath.Join(wk.Cfg.Data, want+".md")) {
			t.Errorf("%s's home: %q, %v", name, slug, err)
		}
		if Exists(filepath.Join(wk.Cfg.Data, "spaces/~/alice", name)) {
			t.Errorf("a second folder %s", name)
		}
	}
}
