package access

// The main space's tests moved from the wiki's: who its list takes in,
// what is within it, how it is said, the wiki's guide as a place of its
// own and a space's guide as its owners', and the 👥 mark.

import (
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
)

// movedNarrowedMain, a copy of the wiki tests' narrowedMain: spacesWiki
// with the main space narrowed to the group dev (alice) and its owners the
// admins (dana): bob, frank and vera are outside it, and every page
// outside spaces/ is no page to them.
func movedNarrowedMain(t *testing.T) *Access {
	t.Helper()
	ac := spacesWiki(t)
	writeSpace(t, ac, place.MainSpaceFile, "members = @dev, admins:owns\n")
	return ac
}

// movedGuideAccess, a copy of the wiki tests' guideWiki: movedNarrowedMain
// with the wiki's guide (wiki-guide pulling in notes/style, and a page of
// the space devs, which it can't), the top's AGENTS.md, a guide of the main
// space's folder (notes/AGENTS) and pages.
func movedGuideAccess(t *testing.T) *Access {
	t.Helper()
	ac := movedNarrowedMain(t)
	writeSpace(t, ac, "devs", "members = @dev, frank:owns\n")
	for rel, text := range map[string]string{
		"main/wiki-guide.md": "# Guide\n\n@notes/style.md\n@../devs/x.md\n", "main/AGENTS.md": "# Top\n",
		"main/notes/style.md": "# Style\n", "main/notes/AGENTS.md": "# Notes\n", "main/notes/x.md": "# X\n", "devs/x.md": "# Devs\n",
	} {
		accessByHand(t, ac, rel, &text)
	}
	return ac
}

// inMain: who of spaceAskers is in the main space, A–Z, each with "!" when
// as its owner (inSpace's answer for it).
func inMain(t *testing.T, ac *Access) string {
	t.Helper()
	var out []string
	for who, user := range spaceAskers() {
		switch m := ac.Member(place.Everyone(), user); {
		case m.Owns():
			out = append(out, who+"!")
		case m.In():
			out = append(out, who)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// The main space takes in whom its file's entries name, as a made space's
// does, but its everyone is every asker: a public wiki's visitor and
// Zonewiki itself too, never a user who is disabled or waits for approval.
// Its first list (everyone:writes, admins:owns) is everyone's, the admins
// its owners; a list without everyone takes in no visitor and no
// Zonewiki.
func TestTheMainSpaceTakesInWhomItsFileNames(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	for _, c := range []struct{ members, want string }{
		{"everyone:writes, admins:owns", "alice bob dana! frank stranger vera visitor zonewiki"},
		{"everyone", "alice bob dana frank stranger vera visitor zonewiki"},
		{"@dev, admins:owns", "alice dana!"}, // carol disabled, erin waiting
		{"frank, admins:owns", "dana! frank"},
		{"admins:owns", "dana!"}, // off for everyone but its owners
		{"carol, erin:owns", ""}, // named or not, disabled and waiting are in no space
		{"", ""},
	} {
		writeSpace(t, ac, place.MainSpaceFile, "members = "+c.members+"\n")
		if got := inMain(t, ac); got != c.want {
			t.Errorf("members = %s: %q, want %q", c.members, got, c.want)
		}
	}
	if sp, ok := ac.MainSpace(); !ok || sp.Title != "Wiki" {
		t.Errorf("the main space's title by default: %+v", sp)
	}
	writeSpace(t, ac, place.MainSpaceFile, "title = Handbook\nmembers = everyone\n")
	if sp, _ := ac.MainSpace(); sp.Title != "Handbook" {
		t.Errorf("the main space's title: %q", sp.Title)
	}
}

// A main space whose file is missing or can't be read is no one's, never
// everyone's: no user, admin, visitor or Zonewiki itself sees or writes a
// page outside spaces/, and Within takes nothing to be within it but
// itself. Without users the file is asked nothing: everything is
// everyone's.
func TestAMainSpaceWithoutAFileIsNoOnes(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writePages(t, ac, "main/plans", "main/notes/x")
	for name, text := range map[string]string{"missing": "", "unreadable": "members = everyone\nowner = dana\n"} {
		_ = os.Remove(ac.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
		if text != "" {
			writeSpace(t, ac, place.MainSpaceFile, text)
		}
		ac.TakeSpacesNow()
		if got := inMain(t, ac); got != "" {
			t.Errorf("%s: %q in it", name, got)
		}
		for who, user := range spaceAskers() {
			if ac.CanSee(user, "main/plans") || ac.CanWrite(user, "main/notes/x") || ac.CanSeePath(user, "main/notes/x.md") || ac.CanSeePath(user, "main/_assets/a.png") {
				t.Errorf("%s: %s sees the main space", name, who)
			}
		}
		if ac.Within(place.Everyone(), SpacePlace("dev")) || ac.Within((place.Place{Kind: place.OfUser, Name: "alice"}), place.Everyone()) {
			t.Errorf("%s: within an empty list", name)
		}
	}
	bare := testAccess(t, nil)
	_ = os.Remove(bare.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	bare.TakeSpacesNow()
	if bare.CanWrite(AsUser(""), "main/plans") || bare.CanSee(AsUser(""), "main/plans") || bare.CanSee(AsUser(store.Visitor), "main/plans") {
		t.Error("not named yet, the main space without a file is someone's")
	}
}

// Within goes by the main space's list as by any other: with everyone in
// it every place is within it; narrowed, a user's place is within it while
// its list takes the user in, a made space while every entry of its list
// is covered, and the main space is within itself whatever its list.
func TestWithinTheMainSpaceGoesByItsList(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "devs", "members = @dev:owns\n")
	writeSpace(t, ac, "all", "members = everyone\n")
	writeSpace(t, ac, place.MainSpaceFile, "members = @product, admins:owns\n")
	for _, c := range []struct {
		p, q place.Place
		want bool
	}{
		{place.Place{Kind: place.OfUser, Name: "alice"}, place.Everyone(), true}, {place.Place{Kind: place.OfUser, Name: "dana"}, place.Everyone(), true}, {place.Place{Kind: place.OfUser, Name: "frank"}, place.Everyone(), false},
		{SpacePlace("devs"), place.Everyone(), true}, {SpacePlace("all"), place.Everyone(), false},
		{place.Everyone(), SpacePlace("all"), true}, {place.Everyone(), SpacePlace("devs"), false},
		{place.Everyone(), place.Everyone(), true}, {place.Place{Kind: place.OfNoOne}, place.Everyone(), false},
	} {
		if got := ac.Within(c.p, c.q); got != c.want {
			t.Errorf("%+v within %+v: %v, want %v", c.p, c.q, got, c.want)
		}
	}
}

// An empty file of the main space is a cut-off write, which the naming
// writes again with everyone's list, only where the log surely has no line
// of it: not where the log, or a line of it, can't be read.
func TestMainsEmptyFileIsCutOffOnlyWhereTheLogTells(t *testing.T) {
	for log, want := range map[string]bool{
		"":                                   true,
		`{"space":"dev"}` + "\n":             true,
		`{"space":"main"}` + "\n":            false,
		`{"at":"2026{"space":"main"}` + "\n": false,
		"a folder":                           false,
	} {
		ac := spacesWiki(t)
		writeSpace(t, ac, place.MainSpaceFile, "")
		path := ac.StatePath(people.SpacesLogName)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		var err error
		if log == "a folder" {
			err = os.Mkdir(path, 0o700)
		} else {
			err = os.WriteFile(path, []byte(log), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := ac.SpaceFileCutOff(place.MainSpaceFile); got != want {
			t.Errorf("%q: cut off %v, want %v", log, got, want)
		}
	}
}

// The main space's first list is written once: WriteMainSpace leaves a
// file that is there as it is, one that can't be read too, and says each
// write in .zone/spaces.log.
func TestTheMainSpacesFirstListIsWrittenOnce(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	_ = os.Remove(ac.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	if err := ac.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(ac.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	if string(b) != "members = everyone:writes, admins:owns\n" {
		t.Errorf("the first list: %q", b)
	}
	log, _ := os.ReadFile(ac.StatePath(people.SpacesLogName))
	if !strings.Contains(string(log), `"space":"main","added":["everyone:writes","admins:owns"]`) {
		t.Errorf("the log: %s", log)
	}
	for _, text := range []string{"members = frank\n", "members = frank\nowner = dana\n"} {
		writeSpace(t, ac, place.MainSpaceFile, text)
		if err := ac.WriteMainSpace(""); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(ac.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); string(b) != text {
			t.Errorf("written over: %q", b)
		}
	}
}

// What tells who sees a page of the main space says its list, not
// everyone, while everyone isn't in it; a commit message read by who isn't
// in it names none of its paths.
func TestTheMainSpaceIsSaidByItsList(t *testing.T) {
	t.Parallel()
	ac := movedNarrowedMain(t)
	if got := ac.PlaceWho(place.Everyone()).String(); got != "the space Wiki (alice, dana)" {
		t.Errorf("PlaceWho: %q", got)
	}
	if got := ac.WhoOpens(place.Everyone(), AsUser("bob")); got != "the main space's: only who is in it can open it" {
		t.Errorf("WhoOpens to bob, not in it: %q", got)
	}
	if got := ac.WhoOpens(place.Everyone(), AsUser("alice")); !strings.Contains(got, "only who is in it") {
		t.Errorf("WhoOpens: %q", got)
	}
	if got := ac.pageSeenBy("main/plans"); !strings.Contains(got, "seen by: the space Wiki only") || !strings.Contains(got, "alice and dana") {
		t.Errorf("PageSeenBy: %q", got)
	}
	msg := "Rename main/notes/idea-b to main/notes/idea-c"
	if got := ac.HideCommitNames(AsUser("bob"), hidePrivateNamesCommit, msg, []string{"main/notes/idea-b.md", "main/notes/idea-c.md"}); strings.Contains(got, "main/notes/") {
		t.Errorf("bob reads %q", got)
	}
	if got := ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, msg, nil); got != msg {
		t.Errorf("alice reads %q", got)
	}
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	if ac.PlaceWho(place.Everyone()).String() != "everyone who uses this wiki" || ac.pageSeenBy("main/plans") != "" {
		t.Error("a main space everyone is in isn't said as everyone's")
	}
}

// The wiki's guide is a place of its own: wiki-guide, the top's AGENTS.md
// and CLAUDE.md, and the pages they pull in from the main space's folder
// (only those: a guide pulls in only pages of its own place). Every user
// reads it whatever the main space's list says, a connection given no
// space too, and only an admin writes it; it is in no list, search or
// history of who isn't in the main space; a visitor and Zonewiki itself
// read it where they read the main space.
func TestTheWikisGuideIsAPlaceOfItsOwn(t *testing.T) {
	t.Parallel()
	ac := movedGuideAccess(t)
	for slug, want := range map[string]bool{"main/wiki-guide": true, "main/Wiki-Guide": true, "main/AGENTS": true, "main/claude": true,
		"main/notes/style": true, "main/notes/AGENTS": false, "main/notes/x": false, "devs/x": false} {
		if got := ac.PlaceOf(slug).WikiGuide(); got != want {
			t.Errorf("%s is the wiki's guide: %v", slug, got)
		}
	}
	if !ac.PlaceOf("devs/x").ForMembers() {
		t.Error("a page of a made space the wiki's guide names left its space")
	}
	bob, dana, alice := AsUser("bob"), AsUser("dana"), AsUser("alice")
	for _, user := range []Asker{bob, alice, dana, {Name: "bob", NoPrivate: true, ReadOnly: true}, bob.WithSpaces([]string{"main"})} {
		if !ac.CanSee(user, "main/wiki-guide") || !ac.CanSee(user, "main/notes/style") || !ac.CanSee(user, "main/AGENTS") {
			t.Errorf("%+v doesn't read the wiki's guide", user)
		}
	}
	if ac.CanFind(bob, "main/wiki-guide") || ac.CanSeePath(bob, "main/wiki-guide.md") || ac.CanSeeInHistory(bob, "main/notes/style.md") ||
		slices.ContainsFunc(ac.VisiblePages(bob), func(p pagefiles.PageFile) bool { return p.Slug == "main/wiki-guide" }) {
		t.Error("bob, outside the main space, finds the wiki's guide in a list or the history")
	}
	if !ac.CanFind(alice, "main/wiki-guide") || !ac.CanSeePath(alice, "main/wiki-guide.md") {
		t.Error("alice, in the main space, doesn't find the wiki's guide")
	}
	if ac.CanWrite(alice, "main/wiki-guide") || ac.CanWrite(alice, "main/notes/style") || !ac.CanWrite(dana, "main/wiki-guide") || !ac.CanWrite(dana, "main/notes/style") {
		t.Error("the wiki's guide is written by others than the admins")
	}
	writeSpace(t, ac, place.MainSpaceFile, "members = frank:owns\n") // off: dana, an admin, is outside it now
	if !ac.CanWrite(dana, "main/wiki-guide") || !ac.CanSee(bob, "main/wiki-guide") || ac.CanFind(dana, "main/wiki-guide") {
		t.Error("the wiki's guide with the main space off")
	}
	disabled := AsUser("carol")
	for _, user := range []Asker{AsUser(store.Visitor), {}, disabled} {
		if ac.CanSee(user, "main/wiki-guide") {
			t.Errorf("%+v reads the wiki's guide, outside the main space", user)
		}
	}
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone, admins:owns\n")
	if !ac.CanSee(AsUser(store.Visitor), "main/wiki-guide") || ac.CanSee(disabled, "main/wiki-guide") {
		t.Error("a visitor doesn't read the wiki's guide in a main space everyone is in, or a disabled user does")
	}
}

// Which pages the wiki's guide pulls in is read once (WikiGuidePulls), by
// its place and by who may write a guide alike, and the guide's place
// itself is written by an admin alone: a page a line has just pulled in is
// never everyone's to write for the moment two lookups disagree. Here the
// guide's pulls are read anew while what the guides pull in was looked up
// before the line was added.
func TestOneReadingSaysWhatTheWikisGuidePullsIn(t *testing.T) {
	t.Parallel()
	ac := movedGuideAccess(t)
	if ac.GuidePage("main/notes/x") || ac.PlaceOf("main/notes/x").WikiGuide() { // both looked up now
		t.Fatal("main/notes/x is the guide's before a line pulls it in")
	}
	accessByHand(t, ac, "main/wiki-guide.md", ptr("# Guide\n\n@notes/style.md\n@notes/x.md\n"))
	ac.GuidePulls.Lock()
	ac.GuidePulls.Slugs = nil // the guide's pulls read anew, what the guides pull in not yet
	ac.GuidePulls.Unlock()
	if !ac.PlaceOf("main/notes/x").WikiGuide() {
		t.Fatal("main/notes/x isn't the guide's once a line pulls it in")
	}
	for who, want := range map[string]bool{"alice": false, "bob": false, "dana": true} {
		if got := ac.CanWrite(AsUser(who), "main/notes/x"); got != want {
			t.Errorf("%s writes notes/x: %v, want %v", who, got, want)
		}
		if got := ac.Writes((place.Place{Kind: place.OfGuide}), AsUser(who)); got != want {
			t.Errorf("%s writes in the guide's place: %v, want %v", who, got, want)
		}
	}
	if got := ac.ReadOnlyWhy(AsUser("alice"), "main/notes/x").String(); got != MsgGuide.With().String() {
		t.Errorf("why alice can't write it: %q", got)
	}
}

// Whose a guide is: a guide of the main space's folder, and what it pulls
// in, is the main space's owners' to write (dana, an admin, its owner by
// admins:owns; not alice, who writes in it); a made space's its owners'
// (frank, not dana, an admin who isn't one); and an assistant is told
// whose it is.
func TestASpacesGuideIsItsOwners(t *testing.T) {
	t.Parallel()
	ac := movedGuideAccess(t)
	accessByHand(t, ac, "main/notes/AGENTS.md", ptr("# Notes\n\n@x.md\n"))
	writeSpace(t, ac, "devs", "members = @dev, frank:owns, dana\n")
	accessByHand(t, ac, "devs/AGENTS.md", ptr("# Devs\n"))
	for _, c := range []struct {
		who, slug string
		want      bool
	}{
		{"dana", "main/notes/AGENTS", true}, {"dana", "main/notes/x", true}, {"alice", "main/notes/AGENTS", false}, {"alice", "main/notes/x", false},
		{"alice", "main/notes/other", true}, {"frank", "devs/AGENTS", true}, {"dana", "devs/AGENTS", false},
		{"alice", "devs/AGENTS", false}, {"alice", "devs/x", true},
	} {
		if got := ac.CanWrite(AsUser(c.who), c.slug); got != c.want {
			t.Errorf("%s writes %s: %v, want %v", c.who, c.slug, got, c.want)
		}
	}
	if got := ac.GuideWhose("devs/AGENTS", AsUser("alice")); got != "the guide of the space devs, written by its owners" {
		t.Errorf("whose: %q", got)
	}
	if ac.GuideWhose("main/wiki-guide", AsUser("alice")) != "" || ac.ReadOnlyWhy(AsUser("alice"), "main/notes/AGENTS").String() != MsgSpaceGuide.With("Wiki").String() {
		t.Error("the wiki's guide is said as a space's, or the main space's guide as the wiki's")
	}
}

// The 👥 beside a page's title names its space by its title, and leads to
// its home: a made space's (its name where it has no title), the main
// space's while its everyone isn't in it; none while everyone is. A list
// that can't be read is said as taking in no one, never everyone.
func TestTheMarkNamesTheSpaceByItsTitle(t *testing.T) {
	// Not parallel: plaintest.StderrOf swaps the process's standard error.
	ac := movedNarrowedMain(t)
	writeSpace(t, ac, "dev", "title = Dev team\nmembers = alice, dana\n")
	writeSpace(t, ac, "ops", "members = bob\n")
	plaintest.StderrOf(t, func() { writeSpace(t, ac, "lost", "members alice\n") })
	for slug, want := range map[string]Mark{
		"main/plans":      {Label: "Wiki", Href: "/", Title: "Wiki: alice and dana see this page"},
		"dev/x":           {Label: "Dev team", Href: "/groups/dev", Title: "Dev team: alice and dana see this page"},
		"ops/x":           {Label: "ops", Href: "/groups/ops", Title: "ops: bob sees this page"},
		"lost/x":          {Label: "lost", Href: "/groups/lost", Title: "lost: nobody sees this page"},
		"~/bob/home/x":    {},
		"main/wiki-guide": {},
	} {
		if got := ac.pageMark(slug, AsUser("alice")); got != want {
			t.Errorf("%s: %+v, want %+v", slug, got, want)
		}
	}
	if c, _ := ac.PlaceCrumb(ac.PlaceOf("dev/x"), AsUser("alice")); c != (Crumb{Label: "Dev team", Sign: "people"}) {
		t.Errorf("the crumb: %+v", c)
	}
	writeSpace(t, ac, place.MainSpaceFile, "title = Home\nmembers = everyone:reads, alice:owns\n")
	if got := ac.PageMark("main/plans", AsUser("alice")); got != (Mark{}) {
		t.Errorf("a main space everyone is in: %+v", got)
	}
	writeSpace(t, ac, place.MainSpaceFile, "title = Home\nmembers = dana:reads, alice:owns\n")
	if got, want := ac.PageMark("main/plans", AsUser("alice")), (Mark{Label: "Home", Href: "/", Title: "Home: dana reads, alice writes"}); got != want {
		t.Errorf("a titled main space: %+v, want %+v", got, want)
	}
	plaintest.StderrOf(t, func() { writeSpace(t, ac, place.MainSpaceFile, "members alice\n") })
	if got := ac.pageMark("main/plans", AsUser("alice")); got.Title != "Wiki: nobody sees this page" {
		t.Errorf("a main space whose file can't be read: %+v", got)
	}
}

// A title is anyone's to give: where the title of a page's made space is
// also another space's the asker is in, or the main space's, its mark says
// the name too (SpaceLabel), so one made to look like another is told
// apart; elsewhere the title alone.
func TestTheMarkTellsSpacesOfOneTitleApart(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "dev", "title = Team\nmembers = alice\n")
	writeSpace(t, ac, "ops", "title = team\nmembers = alice, bob\n")
	writeSpace(t, ac, "fake", "title = Wiki\nmembers = bob\n")
	writeSpace(t, ac, "solo", "title = Solo\nmembers = bob\n")
	for _, c := range []struct{ user, slug, want string }{
		{"alice", "dev/x", "Team (dev)"},
		{"alice", "ops/x", "team (ops)"},
		{"bob", "ops/x", "team"}, // bob isn't in dev
		{"bob", "fake/x", "Wiki (fake)"},
		{"bob", "solo/x", "Solo"},
	} {
		got := ac.PageMark(c.slug, AsUser(c.user))
		if got.Label != c.want {
			t.Errorf("%s on %s: %q, want %q", c.user, c.slug, got.Label, c.want)
		}
		// The words that say who sees the page name the space the same way.
		if !strings.HasPrefix(got.Title, c.want+": ") {
			t.Errorf("%s on %s: the words %q don't start with %q", c.user, c.slug, got.Title, c.want)
		}
	}
}

// A file of the main space among a commit's hidden ones is taken out of
// its message whole to who isn't in that space, the words after it kept,
// also one from before spaces/, whose path names no space.
func TestAMainSpacesFileIsHiddenWhole(t *testing.T) {
	t.Parallel()
	ac := movedNarrowedMain(t)
	for _, c := range []struct{ msg, hidden, want string }{
		{"Rename main/how to b to x", "main/how to b.md", "Rename a private page to x"},
		{"Edit idea", "idea.md", "Edit a private page"},
	} {
		if got := ac.HideCommitNames(AsUser("bob"), hidePrivateNamesCommit, c.msg, []string{c.hidden}); got != c.want {
			t.Errorf("%q to bob, not in it: %q, want %q", c.msg, got, c.want)
		}
		if got := ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, c.msg, []string{c.hidden}); got != c.msg {
			t.Errorf("%q to alice, in it: %q", c.msg, got)
		}
	}
}
