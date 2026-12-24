package access

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
)

// A private space is found by its file in the space book, under its very
// user: ~/alice/journal/… is the space journal of alice's where
// .zone/spaces/~alice/journal is there, and anywhere else in her folder
// (with no file, the page journal beside the folder, a look-alike spelling)
// the personal space's. Case is folded as PlaceOf folds the rest of the path.
func TestAPrivateSpaceIsFoundByItsFile(t *testing.T) {
	ac := spacesWiki(t)
	alice := func(space string) place.Place { return place.Place{Kind: place.OfUser, Name: "alice", Space: space} }
	if got := ac.PlaceOf("~/alice/journal/x"); got != (place.Place{Kind: place.OfNoOne}) {
		t.Errorf("without a file: %+v", got)
	}
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	for rel, want := range map[string]place.Place{
		"~/alice/journal/x":                alice("journal"),
		"~/alice/journal/a/b.md":           alice("journal"),
		"~/Alice/JOURNAL/x":                {Kind: place.OfNoOne}, // case is not folded
		"~/alice/home/../journal/x":        {Kind: place.OfNoOne}, // not cleaned
		"~/alice/home/journal":             alice(""),             // the page journal beside the folder
		"~/alice/home/journal.md":          alice(""),
		"~/alice/home/journaſ/x":           alice(""), // a look-alike is another folder's name
		"~/alice/home/x/journal/y":         alice(""),
		"~/bob/home/journal/x":             {Kind: place.OfUser, Name: "bob"},
		"journal/x":                        {Kind: place.OfSpace, Name: "journal"},
		"~alice/journal/x":                 {Kind: place.OfNoOne},
		"~/alice/journal/../../bob/home/x": {Kind: place.OfNoOne}, // not cleaned
	} {
		if got := ac.PlaceOf(rel); got != want {
			t.Errorf("%s: %+v, want %+v", rel, got, want)
		}
	}
	if got := alice("journal").LinkedFolder(); got != "~/alice/journal" {
		t.Errorf("its folder: %q", got)
	}
	if !ac.CanSee(AsUser("alice"), "~/alice/journal/x") || ac.CanSee(AsUser("bob"), "~/alice/journal/x") ||
		ac.CanSee(AsUser("dana"), "~/alice/journal/x") {
		t.Error("seen by someone else than alice alone")
	}
	if got := ac.PrivateSpaces(AsUser("alice")); len(got) != 1 || got[0].Name != "journal" || got[0].Title != "Journal" {
		t.Errorf("alice's private spaces: %+v", got)
	}
	if got := ac.PrivateSpaces(AsUser("bob")); len(got) != 0 {
		t.Errorf("bob's private spaces: %+v", got)
	}
}

// A user's private spaces from the book, A–Z by title, the name where it
// has none; to no one else, nor a connection not given Private.
func TestAUsersPrivateSpacesAreTheirsAlone(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/papers", "title = Papers\n")
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	writeSpace(t, ac, "~alice/zz", "members = bob\n")
	var got []string
	for _, sp := range ac.PrivateSpaces(AsUser("alice")) {
		got = append(got, sp.Name+"="+sp.Title)
	}
	if want := []string{"journal=Journal", "papers=Papers", "zz=zz"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	for _, who := range []Asker{AsUser("bob"), AsUser(store.Visitor), {}, {Name: "alice", NoPrivate: true}} {
		if got := ac.PrivateSpaces(who); len(got) != 0 {
			t.Errorf("%+v is given %+v", who, got)
		}
	}
}

// A private space's file widens nothing and fails closed: a members line is
// read as nothing (alice's alone still, in no list of bob's spaces), a file
// that can't be read, an empty one, one under a name no space may have or
// spelt otherwise, one not a file, and one under a name that is no user's
// leave the folder what it is without them: a folder of Private, or no
// one's for no user. None makes a made space.
func TestAPrivateSpacesFileFailsClosed(t *testing.T) {
	ac := spacesWiki(t)
	alice := place.Place{Kind: place.OfUser, Name: "alice"}
	writeSpace(t, ac, "~alice/shared-with-bob", "members = bob:owns, everyone\ntitle = Mine\n")
	p := ac.PlaceOf("~/alice/shared-with-bob/x")
	if p != (place.Place{Kind: place.OfUser, Name: "alice", Space: "shared-with-bob"}) || ac.CanSee(AsUser("bob"), "~/alice/shared-with-bob/x") ||
		ac.Sees(p, AsUser("frank")) || slices.Contains(ac.SpaceNames(), "shared-with-bob") {
		t.Errorf("members widened it: %+v", p)
	}
	if got := ac.Settings().Spaces().SpacesNaming("bob", nil, true, false); len(got) != 0 {
		t.Errorf("bob's spaces: %v", got)
	}
	for name, text := range map[string]string{
		"~alice/broken":  "[user bob]\ntitle = x\n",
		"~alice/unknown": "title = x\nowner = bob\n",
		"~alice/empty":   "",
		"~alice/private": "title = x\n",
		"~alice/main":    "title = x\n",
		"~alice/Caps":    "title = x\n",
		"~alice/_tasks":  "title = x\n",
		"~Alice/upper":   "title = x\n",
	} {
		log := plaintest.StderrOf(t, func() { writeSpace(t, ac, name, text) })
		folder := strings.ToLower(strings.TrimPrefix(name, "~alice/"))
		if got := ac.PlaceOf("~/alice/home/" + folder + "/x"); got != alice {
			t.Errorf("%s: %+v", name, got)
		}
		if name == "~alice/broken" && !strings.Contains(log, "can't be read") {
			t.Errorf("%s: the log says %q", name, log)
		}
	}
	if err := os.MkdirAll(ac.StatePath(people.SpaceFilesDir, "~alice", "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	ac.TakeSpacesNow()
	if got := ac.PlaceOf("~/alice/home/folder/x"); got != alice {
		t.Errorf("a folder as the file: %+v", got)
	}
	writeSpace(t, ac, "~nobody/journal", "title = x\n")
	if got := ac.PlaceOf("~/nobody/home/journal/x"); got != (place.Place{Kind: place.OfNoOne}) {
		t.Errorf("no user's: %+v", got)
	}
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	if err := os.Remove(ac.StatePath(people.SpaceFilesDir, "~alice", "journal")); err != nil {
		t.Fatal(err)
	}
	ac.TakeSpacesNow()
	if got := ac.PlaceOf("~/alice/journal/x"); got != (place.Place{Kind: place.OfNoOne}) { // its store is no space's
		t.Errorf("its file taken away: %+v", got)
	}
}

// A space book that can't be read at all is read as an empty one, as for the
// made spaces: every made space no one's, every private space a folder of
// its user's Private, still theirs alone.
func TestAnUnreadSpaceBookLeavesPrivateSpacesFolders(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	dir := ac.StatePath(people.SpaceFilesDir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	log := plaintest.StderrOf(t, ac.TakeSpacesNow)
	if got := ac.PlaceOf("~/alice/journal/x"); got != (place.Place{Kind: place.OfNoOne}) || ac.CanSee(AsUser("alice"), "~/alice/journal/x") { // its store is no space's: seen by no one
		t.Errorf("%+v", got)
	}
	if !strings.Contains(log, "can't be read") {
		t.Errorf("the log says %q", log)
	}
}

// What tells one book from another (the search index's places, caches)
// tells a private space's file too, and the file's change is taken up.
func TestAPrivateSpacesFileIsTakenUp(t *testing.T) {
	ac := spacesWiki(t)
	before := ac.Settings().Spaces().Key()
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	after := ac.Settings().Spaces().Key()
	if before == after {
		t.Error("the key didn't change")
	}
	log := plaintest.StderrOf(t, func() { writeSpace(t, ac, "~alice/journal", "title = My journal\n") })
	if !strings.Contains(log, "spaces/: a private space's file") || strings.Contains(log, "journal") {
		t.Errorf("the log says %q", log)
	}
	if got := ac.PrivateSpaces(AsUser("alice")); len(got) != 1 || got[0].Title != "My journal" {
		t.Errorf("%+v", got)
	}
	if b := ac.Settings().Spaces(); people.LoadSpaceBook(ac.StatePath(people.SpaceFilesDir), b) != b {
		t.Error("a look with nothing changed made a new book")
	}
}

// Move folder…'s refusal of a space's own folder goes by the folder's name
// alone, whoever asks and whether the space is there or not, so its answer
// tells no one which private spaces alice has; only alice's own private
// space is no such top to her, while it is open and her connection has her
// Private.
func TestAPrivateSpacesTopIsASpacesTop(t *testing.T) {
	ac := spacesWiki(t)
	check := func(when string, hers bool) {
		t.Helper()
		for _, who := range []Asker{AsUser("alice"), AsUser("bob"), AsUser("dana"), {Name: "alice", NoPrivate: true}} {
			for folder, want := range map[string]bool{
				"~/alice/journal":      !hers || who.Name != "alice" || who.NoPrivate,
				"~/alice/other":        true, // no space of hers
				"~/alice/Journal":      false,
				"~/alice/journal/a":    false,
				"~/alice/home/journal": false, // a folder of her personal space
				"~/alice/home":         true,
				"~/alice":              true,
				"dev":                  true,
				"main/notes":           false,
			} {
				if got := ac.SpaceTop(who, folder); got != want {
					t.Errorf("%s, %+v: SpaceTop(%s) = %v", when, who, folder, got)
				}
			}
		}
	}
	check("without a file", false)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	check("with its file", true)
	writeSpace(t, ac, "~alice/journal", "title = Journal\nended = yes\n")
	check("closed", false)
}

// The setter's name check: a file named index, or a name only a page or
// Zonewiki's own folder has, makes no space; the owner's personal folder
// is still the personal space's own (PlaceAt) whatever spaces it holds,
// and its page of a space's name is the personal space's.
func TestAPrivateSpacesNameIsChecked(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/index", "title = x\n")
	writeSpace(t, ac, "~alice/x", "title = x\n")
	if got := ac.PlaceOf("~/alice/home/index/a"); got.Space != "" {
		t.Errorf("index: %+v", got)
	}
	if got, ok := ac.PlaceAt("~/alice/home"); !ok || got != (place.Place{Kind: place.OfUser, Name: "alice"}) {
		t.Errorf("the personal folder: %+v %v", got, ok)
	}
	if got, ok := ac.PlaceAt("~/alice/x"); !ok || got.Space != "x" {
		t.Errorf("the space's folder: %+v %v", got, ok)
	}
	if got := ac.PlaceOf("~/alice/home/x.md"); got.Space != "" {
		t.Errorf("the page x: %+v", got)
	}
}

// The people of a place are kept for the places the settings know: a
// private space whose file isn't in the book is none.
func TestThePeopleOfNoPrivateSpaceAreNotKept(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = x\n")
	f := ac.Settings().People()
	if !f.Kept(place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}) || f.Kept(place.Place{Kind: place.OfUser, Name: "alice", Space: "nofile"}) {
		t.Error("kept wrongly")
	}
}

// The Private module holds the personal space and then each private space
// found by its file, A–Z by title (PrivatePlaces), each the place its pages
// are found in, so the switcher counts their pages as Private; with the
// book unreadable the personal space alone, and to whom Private isn't
// there nothing, as before.
func TestPrivatePlacesHoldThePrivateSpaces(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/papers", "title = A papers\n")
	writeSpace(t, ac, "~alice/journal", "title = B journal\n")
	got := ac.PrivatePlaces(AsUser("alice"))
	want := []place.Place{{Kind: place.OfUser, Name: "alice"}, ac.PlaceOf("~/alice/papers/x"), ac.PlaceOf("~/alice/journal/x")}
	if !slices.Equal(got, want) || want[1].Space != "papers" {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got := ac.PrivatePlaces(Asker{Name: "alice", NoPrivate: true}); got != nil {
		t.Errorf("a connection not given Private: %+v", got)
	}
	dir := ac.StatePath(people.SpaceFilesDir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	plaintest.StderrOf(t, ac.TakeSpacesNow)
	if got := ac.PrivatePlaces(AsUser("alice")); !slices.Equal(got, []place.Place{{Kind: place.OfUser, Name: "alice"}}) {
		t.Errorf("the book unreadable: %+v", got)
	}
}

// A guide pulls in only pages of its own place (docs/spec/spaces.md,
// Guides in a space), and a private space is a place of its own: a guide
// of the personal space pulls in no page of a private space of its user's,
// nor the other way, as a space's guide pulls in none of another space's.
func TestAGuidePullsInOnlyItsOwnPrivateSpacesPages(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	root := pagefiles.ResolvePath(ac.Cfg.Data)
	at := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	if ac.samePlace(root, at("~/alice/home/AGENTS.md"), at("~/alice/journal/x.md")) ||
		ac.samePlace(root, at("~/alice/journal/AGENTS.md"), at("~/alice/home/x.md")) {
		t.Error("a guide pulls in a page of another of her private spaces")
	}
	if !ac.samePlace(root, at("~/alice/journal/AGENTS.md"), at("~/alice/journal/a/x.md")) {
		t.Error("a private space's guide doesn't pull in its own pages")
	}
}
