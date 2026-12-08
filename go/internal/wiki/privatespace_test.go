package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// A private space is found by its file in the space book, under its very
// user: spaces/~/alice/journal/… is the space journal of alice's where
// .zone/spaces/~alice/journal is there, and anywhere else in her folder
// (with no file, the page journal beside the folder, a look-alike spelling)
// the personal space's. Case is folded as PlaceOf folds the rest of the path.
func TestAPrivateSpaceIsFoundByItsFile(t *testing.T) {
	wk := spacesWiki(t)
	alice := func(space string) Place { return Place{Kind: place.OfUser, Name: "alice", Space: space} }
	if got := wk.PlaceOf("spaces/~/alice/journal/x"); got != alice("") {
		t.Errorf("without a file: %+v", got)
	}
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	for rel, want := range map[string]Place{
		"spaces/~/alice/journal/x":           alice("journal"),
		"spaces/~/alice/journal/a/b.md":      alice("journal"),
		"Spaces/~/Alice/JOURNAL/x":           alice("journal"),
		"spaces/~/alice/x/../journal/x":      alice("journal"),
		"spaces/~/alice/journal":             alice(""), // the page journal beside the folder
		"spaces/~/alice/journal.md":          alice(""),
		"spaces/~/alice/journaſ/x":           alice(""), // a look-alike is another folder's name
		"spaces/~/alice/x/journal/y":         alice(""),
		"spaces/~/bob/journal/x":             {Kind: place.OfUser, Name: "bob"},
		"spaces/journal/x":                   {Kind: place.OfSpace, Name: "journal"},
		"spaces/~alice/journal/x":            {Kind: place.OfNoOne},
		"spaces/~/alice/journal/../../bob/x": {Kind: place.OfUser, Name: "bob"},
	} {
		if got := wk.PlaceOf(rel); got != want {
			t.Errorf("%s: %+v, want %+v", rel, got, want)
		}
	}
	if got := alice("journal").Folder(); got != "spaces/~/alice/journal" {
		t.Errorf("its folder: %q", got)
	}
	if !wk.CanSee(AsUser("alice"), "spaces/~/alice/journal/x") || wk.CanSee(AsUser("bob"), "spaces/~/alice/journal/x") ||
		wk.CanSee(AsUser("dana"), "spaces/~/alice/journal/x") {
		t.Error("seen by someone else than alice alone")
	}
	if got := wk.PrivateSpaces(AsUser("alice")); len(got) != 1 || got[0].Name != "journal" || got[0].Title != "Journal" {
		t.Errorf("alice's private spaces: %+v", got)
	}
	if got := wk.PrivateSpaces(AsUser("bob")); len(got) != 0 {
		t.Errorf("bob's private spaces: %+v", got)
	}
}

// A user's private spaces from the book, A–Z by title, the name where it
// has none; to no one else, nor a connection not given Private.
func TestAUsersPrivateSpacesAreTheirsAlone(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/papers", "title = Papers\n")
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	writeSpace(t, wk, "~alice/zz", "members = bob\n")
	var got []string
	for _, sp := range wk.PrivateSpaces(AsUser("alice")) {
		got = append(got, sp.Name+"="+sp.Title)
	}
	if want := []string{"journal=Journal", "papers=Papers", "zz=zz"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	for _, who := range []Asker{AsUser("bob"), AsUser(store.Visitor), {}, {Name: "alice", NoPrivate: true}} {
		if got := wk.PrivateSpaces(who); len(got) != 0 {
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
	wk := spacesWiki(t)
	alice := Place{Kind: place.OfUser, Name: "alice"}
	writeSpace(t, wk, "~alice/shared-with-bob", "members = bob:owns, everyone\ntitle = Mine\n")
	p := wk.PlaceOf("spaces/~/alice/shared-with-bob/x")
	if p != (Place{Kind: place.OfUser, Name: "alice", Space: "shared-with-bob"}) || wk.CanSee(AsUser("bob"), "spaces/~/alice/shared-with-bob/x") ||
		wk.Sees(p, AsUser("frank")) || slices.Contains(wk.SpaceNames(), "shared-with-bob") {
		t.Errorf("members widened it: %+v", p)
	}
	if got := wk.Settings().Spaces().SpacesNaming("bob", nil, true, false); len(got) != 0 {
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
		log := stderrOf(t, func() { writeSpace(t, wk, name, text) })
		folder := strings.ToLower(strings.TrimPrefix(name, "~alice/"))
		if got := wk.PlaceOf("spaces/~/alice/" + folder + "/x"); got != alice {
			t.Errorf("%s: %+v", name, got)
		}
		if name == "~alice/broken" && !strings.Contains(log, "can't be read") {
			t.Errorf("%s: the log says %q", name, log)
		}
	}
	if err := os.MkdirAll(wk.StatePath(people.SpaceFilesDir, "~alice", "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	if got := wk.PlaceOf("spaces/~/alice/folder/x"); got != alice {
		t.Errorf("a folder as the file: %+v", got)
	}
	writeSpace(t, wk, "~nobody/journal", "title = x\n")
	if got := wk.PlaceOf("spaces/~/nobody/journal/x"); got != (Place{Kind: place.OfNoOne}) {
		t.Errorf("no user's: %+v", got)
	}
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	if err := os.Remove(wk.StatePath(people.SpaceFilesDir, "~alice", "journal")); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	if got := wk.PlaceOf("spaces/~/alice/journal/x"); got != alice {
		t.Errorf("its file taken away: %+v", got)
	}
}

// A space book that can't be read at all is read as an empty one, as for the
// made spaces: every made space no one's, every private space a folder of
// its user's Private, still theirs alone.
func TestAnUnreadSpaceBookLeavesPrivateSpacesFolders(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	dir := wk.StatePath(people.SpaceFilesDir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	log := stderrOf(t, wk.TakeSpacesNow)
	if got := wk.PlaceOf("spaces/~/alice/journal/x"); got != (Place{Kind: place.OfUser, Name: "alice"}) || !wk.CanSee(AsUser("alice"), "spaces/~/alice/journal/x") {
		t.Errorf("%+v", got)
	}
	if !strings.Contains(log, "can't be read") {
		t.Errorf("the log says %q", log)
	}
}

// What tells one book from another (the search index's places, caches)
// tells a private space's file too, and the file's change is taken up.
func TestAPrivateSpacesFileIsTakenUp(t *testing.T) {
	wk := spacesWiki(t)
	before := wk.Settings().Spaces().Key()
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	after := wk.Settings().Spaces().Key()
	if before == after {
		t.Error("the key didn't change")
	}
	log := stderrOf(t, func() { writeSpace(t, wk, "~alice/journal", "title = My journal\n") })
	if !strings.Contains(log, "spaces/: a private space's file") || strings.Contains(log, "journal") {
		t.Errorf("the log says %q", log)
	}
	if got := wk.PrivateSpaces(AsUser("alice")); len(got) != 1 || got[0].Title != "My journal" {
		t.Errorf("%+v", got)
	}
	if b := wk.Settings().Spaces(); people.LoadSpaceBook(wk.StatePath(people.SpaceFilesDir), b) != b {
		t.Error("a look with nothing changed made a new book")
	}
}

// Released Zonewiki (0.8.0) reads .zone/spaces/ flat and skips every entry
// whose name is no space's: ~alice is none, so its files are no made
// space's, in the book or in what the commands list.
func TestAPrivateSpacesFileIsNoMadeSpaces(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	names, err := wk.spaceFileNames()
	if err != nil || slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, "~") || n == "journal" }) {
		t.Errorf("%v %v", names, err)
	}
	if slices.Contains(wk.SpaceNames(), "journal") || wk.Settings().Spaces().Space("~alice") != nil {
		t.Error("a made space")
	}
}

// Move folder…'s refusal of a space's own folder knows a private space's
// once its user finds it: to anyone else it is a folder like the others of
// alice's, which their move then finds not there.
func TestAPrivateSpacesTopIsASpacesTop(t *testing.T) {
	wk := spacesWiki(t)
	if wk.SpaceTop(AsUser("alice"), "spaces/~/alice/journal") {
		t.Error("without a file")
	}
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	for folder, want := range map[string]bool{
		"spaces/~/alice/journal":   true,
		"Spaces/~/alice/Journal":   true,
		"spaces/~/alice/journal/a": false,
		"spaces/~/alice/other":     false,
		"spaces/~/alice":           true,
		"spaces/dev":               true,
		"notes":                    false,
	} {
		if got := wk.SpaceTop(AsUser("alice"), folder); got != want {
			t.Errorf("%s: %v", folder, got)
		}
	}
	for _, who := range []Asker{AsUser("bob"), AsUser("dana"), {Name: "alice", NoPrivate: true}} {
		if wk.SpaceTop(who, "spaces/~/alice/journal") {
			t.Errorf("%+v finds it a space's top", who)
		}
	}
}

// The setter's name check: a file named index, or a name only a page or
// Zonewiki's own folder has, makes no space; the owner's personal folder
// is still the personal space's own (PlaceAt) whatever spaces it holds,
// and its page of a space's name is the personal space's.
func TestAPrivateSpacesNameIsChecked(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/index", "title = x\n")
	writeSpace(t, wk, "~alice/x", "title = x\n")
	if got := wk.PlaceOf("spaces/~/alice/index/a"); got.Space != "" {
		t.Errorf("index: %+v", got)
	}
	if got, ok := wk.PlaceAt("spaces/~/alice"); !ok || got != (Place{Kind: place.OfUser, Name: "alice"}) {
		t.Errorf("the personal folder: %+v %v", got, ok)
	}
	if got, ok := wk.PlaceAt("spaces/~/alice/x"); !ok || got.Space != "x" {
		t.Errorf("the space's folder: %+v %v", got, ok)
	}
	if got := wk.PlaceOf("spaces/~/alice/x.md"); got.Space != "" {
		t.Errorf("the page x: %+v", got)
	}
}

// The people of a place are kept for the places the settings know: a
// private space whose file isn't in the book is none.
func TestThePeopleOfNoPrivateSpaceAreNotKept(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = x\n")
	f := wk.Settings().People()
	if !f.Kept(Place{Kind: place.OfUser, Name: "alice", Space: "journal"}) || f.Kept(Place{Kind: place.OfUser, Name: "alice", Space: "nofile"}) {
		t.Error("kept wrongly")
	}
}

// A user never loses sight of their own pages because a private space's
// file is there: the personal folder's view lists the space's folder among
// its subfolders, the space's own view its pages, its home is kept as a
// made space's is (no Delete, no Rename), and to anyone else none of it is
// there.
func TestAPrivateSpacesPagesStayInTheirUsersSight(t *testing.T) {
	wk := spacesWiki(t)
	writePages(t, wk, "spaces/~/alice/note", "spaces/~/alice/journal/index", "spaces/~/alice/journal/day")
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	alice, bob := &Req{User: AsUser("alice")}, &Req{User: AsUser("bob")}
	l, ok := wk.ListFolder(alice, "spaces/~/alice", FolderAsk{})
	if !ok || len(l.Folders) != 1 || l.Folders[0].Name != "journal" || l.Folders[0].Pages != 2 || len(l.Pages) != 1 {
		t.Errorf("the personal folder: %+v", l)
	}
	if l, ok := wk.ListFolder(alice, "spaces/~/alice/journal", FolderAsk{}); !ok || len(l.Pages) != 2 {
		t.Errorf("the space's folder: %+v", l)
	}
	if l, ok := wk.ListFolder(bob, "spaces/~/alice/journal", FolderAsk{}); ok {
		t.Errorf("bob: %+v", l)
	}
	if !wk.IsProtected("spaces/~/alice/journal/index") || wk.IsProtected("spaces/~/alice/journal/day") {
		t.Error("its home")
	}
}

// The Private module holds the personal space and then each private space
// found by its file, A–Z by title (PrivatePlaces), each the place its pages
// are found in, so the switcher counts their pages as Private; with the
// book unreadable the personal space alone, and to whom Private isn't
// there nothing, as before.
func TestPrivatePlacesHoldThePrivateSpaces(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/papers", "title = A papers\n")
	writeSpace(t, wk, "~alice/journal", "title = B journal\n")
	got := wk.PrivatePlaces(AsUser("alice"))
	want := []Place{{Kind: place.OfUser, Name: "alice"}, wk.PlaceOf("spaces/~/alice/papers/x"), wk.PlaceOf("spaces/~/alice/journal/x")}
	if !slices.Equal(got, want) || want[1].Space != "papers" {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got := wk.PrivatePlaces(Asker{Name: "alice", NoPrivate: true}); got != nil {
		t.Errorf("a connection not given Private: %+v", got)
	}
	dir := wk.StatePath(people.SpaceFilesDir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	stderrOf(t, wk.TakeSpacesNow)
	if got := wk.PrivatePlaces(AsUser("alice")); !slices.Equal(got, []Place{{Kind: place.OfUser, Name: "alice"}}) {
		t.Errorf("the book unreadable: %+v", got)
	}
}

// An upload of a private space is addressed by its user's name and its
// own (UploadURL), and every reader of a link to one knows it by that
// address: a page's links (uploadRefs, a space with a name or none), an
// assistant's read_file and the route (PrivateUploadRE), a link written
// with spaces (SpacedUploadRE). A made space has no folder in its name.
func TestAPrivateSpacesUploadIsKnownByItsAddress(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	p, ok := wk.UploadPlace(AsUser("alice"), "spaces/~/alice/journal/x")
	if want := (Place{Kind: place.OfUser, Name: "alice", Space: "journal"}); !ok || p != want {
		t.Fatalf("UploadPlace %+v %v", p, ok)
	}
	url := pagefiles.UploadURL(p, "a b.png")
	if url != "/spaces/~alice/journal/_assets/a%20b.png" {
		t.Fatalf("UploadURL %q", url)
	}
	refs := uploadRefs("![a]("+url+") ![b](/spaces/~alice/_assets/b.png) ![c](/spaces/dev/x/_assets/c.png)", "")
	if len(refs) != 2 || refs[0].folder != "spaces/~alice/journal" || refs[0].file != "a b.png" || refs[1].folder != "spaces/~alice" {
		t.Errorf("uploadRefs %+v", refs)
	}
	if m := place.PrivateUploadRE.FindStringSubmatch("/spaces/~alice/journal/_assets/a.png"); m == nil || m[2] != "~alice/journal" || m[3] != "a.png" {
		t.Errorf("PrivateUploadRE %q", m)
	}
	if place.PrivateUploadRE.MatchString("/spaces/dev/x/_assets/a.png") {
		t.Error("a made space's subfolder is no upload's address")
	}
	if got := pagefiles.EncodeUploadLinks("![a](/spaces/~alice/journal/_assets/a b.png)"); got != "![a](/spaces/~alice/journal/_assets/a%20b.png)" {
		t.Errorf("EncodeUploadLinks %q", got)
	}
}

// A page moved between a user's personal space and a private space of
// theirs asks nothing, as a move inside one space: nobody gains or loses
// it (docs/spec/spaces.md, Share… between spaces). Into another user's
// folder it still asks.
func TestAMoveBetweenOnesPrivateSpacesAsksNothing(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	writeSpace(t, wk, "~alice/papers", "title = Papers\n")
	for from, to := range map[string]string{"spaces/~/alice/x": "spaces/~/alice/journal/x", "spaces/~/alice/journal/x": "spaces/~/alice/papers/x"} {
		if ask := wk.moveQuestion(map[string]string{from: to}); ask != nil {
			t.Errorf("%s → %s asks %q", from, to, ask.said)
		}
	}
	if wk.moveQuestion(map[string]string{"spaces/~/alice/journal/x": "spaces/~/bob/x"}) == nil {
		t.Error("into bob's folder asks nothing")
	}
}

// A guide pulls in only pages of its own place (docs/spec/spaces.md,
// Guides in a space), and a private space is a place of its own: a guide
// of the personal space pulls in no page of a private space of its user's,
// nor the other way, as a space's guide pulls in none of another space's.
func TestAGuidePullsInOnlyItsOwnPrivateSpacesPages(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	root := pagefiles.ResolvePath(wk.Cfg.Data)
	at := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	if wk.samePlace(root, at("spaces/~/alice/AGENTS.md"), at("spaces/~/alice/journal/x.md")) ||
		wk.samePlace(root, at("spaces/~/alice/journal/AGENTS.md"), at("spaces/~/alice/x.md")) {
		t.Error("a guide pulls in a page of another of her private spaces")
	}
	if !wk.samePlace(root, at("spaces/~/alice/journal/AGENTS.md"), at("spaces/~/alice/journal/a/x.md")) {
		t.Error("a private space's guide doesn't pull in its own pages")
	}
}

// A page leaving alice's private space takes copies of her uploads alone:
// a link she wrote to bob's (his personal space's, his private space of
// the same name) names nothing of hers, and stays as it is
// (docs/spec/spaces.md, Moving pages between spaces).
func TestAPageLeavingAPrivateSpaceTakesNoOtherUsersUploads(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	writeSpace(t, wk, "~bob/journal", "title = His\n")
	writeSpace(t, wk, "dev", "members = alice:owns, bob:writes\n")
	for _, f := range []string{"spaces/~/bob/_assets/s.png", "spaces/~/bob/journal/_assets/s.png", "spaces/~/alice/journal/_assets/j.png", "spaces/~/alice/journal/p.md"} {
		path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("# P\n![](/spaces/~bob/_assets/s.png) ![](/spaces/~bob/journal/_assets/s.png) ![](/spaces/~alice/journal/_assets/j.png)\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := wk.planUploads(map[string]string{"spaces/~/alice/journal/p": "spaces/dev/p"})
	if err != nil || len(plan.copies) != 1 || !strings.HasSuffix(plan.copies[0].src, filepath.FromSlash("alice/journal/_assets/j.png")) {
		t.Errorf("copies %+v, %v", plan.copies, err)
	}
}
