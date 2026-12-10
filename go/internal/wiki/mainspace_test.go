package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// inMain: who of spaceAskers is in the main space, A–Z, each with "!" when
// as its owner (inSpace's answer for it).
func inMain(t *testing.T, wk *Wiki) string {
	t.Helper()
	var out []string
	for who, user := range spaceAskers() {
		switch m := wk.Member(place.Everyone(), user); {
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
	wk := spacesWiki(t)
	for _, c := range []struct{ members, want string }{
		{"everyone:writes, admins:owns", "alice bob dana! frank stranger vera visitor zonewiki"},
		{"everyone", "alice bob dana frank stranger vera visitor zonewiki"},
		{"@dev, admins:owns", "alice dana!"}, // carol disabled, erin waiting
		{"frank, admins:owns", "dana! frank"},
		{"admins:owns", "dana!"}, // off for everyone but its owners
		{"carol, erin:owns", ""}, // named or not, disabled and waiting are in no space
		{"", ""},
	} {
		writeSpace(t, wk, place.MainSpaceFile, "members = "+c.members+"\n")
		if got := inMain(t, wk); got != c.want {
			t.Errorf("members = %s: %q, want %q", c.members, got, c.want)
		}
	}
	if sp, ok := wk.MainSpace(); !ok || sp.Title != "Wiki" {
		t.Errorf("the main space's title by default: %+v", sp)
	}
	writeSpace(t, wk, place.MainSpaceFile, "title = Handbook\nmembers = everyone\n")
	if sp, _ := wk.MainSpace(); sp.Title != "Handbook" {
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
	wk := spacesWiki(t)
	writePages(t, wk, "plans", "notes/x")
	for name, text := range map[string]string{"missing": "", "unreadable": "members = everyone\nowner = dana\n"} {
		_ = os.Remove(wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
		if text != "" {
			writeSpace(t, wk, place.MainSpaceFile, text)
		}
		wk.TakeSpacesNow()
		if got := inMain(t, wk); got != "" {
			t.Errorf("%s: %q in it", name, got)
		}
		for who, user := range spaceAskers() {
			if wk.CanSee(user, "plans") || wk.CanWrite(user, "notes/x") || wk.CanSeePath(user, "notes/x.md") || wk.CanSeePath(user, "_assets/a.png") {
				t.Errorf("%s: %s sees the main space", name, who)
			}
		}
		if wk.Within(place.Everyone(), access.SpacePlace("dev")) || wk.Within((Place{Kind: place.OfUser, Name: "alice"}), place.Everyone()) {
			t.Errorf("%s: within an empty list", name)
		}
	}
	bare := testWiki(t, nil)
	_ = os.Remove(bare.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	bare.TakeSpacesNow()
	if bare.CanWrite(access.AsUser(""), "plans") || bare.CanSee(access.AsUser(""), "plans") || bare.CanSee(access.AsUser(store.Visitor), "plans") {
		t.Error("not named yet, the main space without a file is someone's")
	}
}

// Within goes by the main space's list as by any other: with everyone in
// it every place is within it; narrowed, a user's place is within it while
// its list takes the user in, a made space while every entry of its list
// is covered, and the main space is within itself whatever its list.
func TestWithinTheMainSpaceGoesByItsList(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "devs", "members = @dev:owns\n")
	writeSpace(t, wk, "all", "members = everyone\n")
	writeSpace(t, wk, place.MainSpaceFile, "members = @product, admins:owns\n")
	for _, c := range []struct {
		p, q Place
		want bool
	}{
		{Place{Kind: place.OfUser, Name: "alice"}, place.Everyone(), true}, {Place{Kind: place.OfUser, Name: "dana"}, place.Everyone(), true}, {Place{Kind: place.OfUser, Name: "frank"}, place.Everyone(), false},
		{access.SpacePlace("devs"), place.Everyone(), true}, {access.SpacePlace("all"), place.Everyone(), false},
		{place.Everyone(), access.SpacePlace("all"), true}, {place.Everyone(), access.SpacePlace("devs"), false},
		{place.Everyone(), place.Everyone(), true}, {Place{Kind: place.OfNoOne}, place.Everyone(), false},
	} {
		if got := wk.Within(c.p, c.q); got != c.want {
			t.Errorf("%+v within %+v: %v, want %v", c.p, c.q, got, c.want)
		}
	}
}

// The main space's first list is written once: WriteMainSpace leaves a
// file that is there as it is, one that can't be read too, and says each
// write in .zone/spaces.log.
func TestTheMainSpacesFirstListIsWrittenOnce(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	_ = os.Remove(wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	if err := wk.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	if string(b) != "members = everyone:writes, admins:owns\n" {
		t.Errorf("the first list: %q", b)
	}
	log, _ := os.ReadFile(wk.StatePath(people.SpacesLogName))
	if !strings.Contains(string(log), `"space":"main","added":["everyone:writes","admins:owns"]`) {
		t.Errorf("the log: %s", log)
	}
	for _, text := range []string{"members = frank\n", "members = frank\nowner = dana\n"} {
		writeSpace(t, wk, place.MainSpaceFile, text)
		if err := wk.WriteMainSpace(""); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); string(b) != text {
			t.Errorf("written over: %q", b)
		}
	}
}

// narrowedMain: spacesWiki with the main space narrowed to the group dev
// (alice) and its owners the admins (dana): bob, frank and vera are
// outside it, and every page outside spaces/ is no page to them.
func narrowedMain(t *testing.T) *Wiki {
	t.Helper()
	wk := spacesWiki(t)
	writeSpace(t, wk, place.MainSpaceFile, "members = @dev, admins:owns\n")
	return wk
}

// What reads the files itself, or keeps them, asks the main space's list:
// grep's folders (the top and its folders only to who is in it), the
// uploads (none kept for who isn't), the task store (no shared task file
// read for who isn't), the tasks every reader of a page sees (the shared
// ones only in the main space itself, where every reader is in it: a
// connection given a made space alone may lack the main space).
func TestWhatReadsTheMainSpacesFilesAsksItsList(t *testing.T) {
	t.Parallel()
	wk := narrowedMain(t)
	writePages(t, wk, "plans", "notes/x", "spaces/~/bob/mine")
	for who, want := range map[string]string{"alice": "|notes", "dana": "|notes", "bob": "spaces/~/bob", "frank": ""} {
		if got := strings.Join(wk.SeenFolders(access.AsUser(who)), "|"); got != want {
			t.Errorf("%s greps %q, want %q", who, got, want)
		}
	}
	if _, ok := wk.UploadPlace(access.AsUser("bob"), "plans"); ok {
		t.Error("an upload for a page of the main space kept for bob")
	}
	if p, ok := wk.UploadPlace(access.AsUser("alice"), "plans"); !ok || p != place.Everyone() {
		t.Errorf("alice's upload for plans: %+v %v", p, ok)
	}
	if p, ok := wk.UploadPlace(access.AsUser("bob"), "spaces/~/bob/mine"); !ok || !p.Personal() {
		t.Errorf("bob's upload for his own page: %+v %v", p, ok)
	}
	for who, shared := range map[string]bool{"alice": true, "dana": true, "bob": false, "frank": false} {
		if got := slices.Contains(wk.TaskFiles.Owners(access.AsUser(who)), access.Owner("")); got != shared {
			t.Errorf("%s: the store reads the shared tasks %v", who, got)
		}
	}
	task := newTestTask(t, wk, "alice", "Shared word", false)
	writeSpace(t, wk, "everyone", "members = everyone\n") // no space's name: never read
	writeSpace(t, wk, "all", "members = everyone\n")
	writeSpace(t, wk, "devs", "members = @dev\n")
	for slug, want := range map[string]bool{"plans": true, "spaces/devs/x": false, "spaces/all/x": false, "spaces/~/bob/x": false} {
		got := wk.TasksEveryReaderSees(wk.PlaceOf(slug), []string{task.ID})[task.ID] != nil
		if got != want {
			t.Errorf("%s: the shared task's title %v, want %v", slug, got, want)
		}
	}
}

// What tells who sees a page of the main space says its list, not
// everyone, while everyone isn't in it; a commit message read by who isn't
// in it names none of its paths.
func TestTheMainSpaceIsSaidByItsList(t *testing.T) {
	t.Parallel()
	wk := narrowedMain(t)
	if got := wk.PlaceWho(place.Everyone()).String(); got != "the space Wiki (alice, dana)" {
		t.Errorf("PlaceWho: %q", got)
	}
	if got := wk.WhoOpens(place.Everyone()); !strings.Contains(got, "only who is in it") {
		t.Errorf("WhoOpens: %q", got)
	}
	if got := wk.PageSeenBy("plans"); !strings.Contains(got, "seen by: the space Wiki only") || !strings.Contains(got, "alice and dana") {
		t.Errorf("PageSeenBy: %q", got)
	}
	msg := "Rename notes/idea-b to notes/idea-c"
	if got := wk.HideNames(access.AsUser("bob"), msg, []string{"notes/idea-b.md", "notes/idea-c.md"}); strings.Contains(got, "notes/") {
		t.Errorf("bob reads %q", got)
	}
	if got := wk.HideNames(access.AsUser("alice"), msg, nil); got != msg {
		t.Errorf("alice reads %q", got)
	}
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	if wk.PlaceWho(place.Everyone()).String() != "everyone who uses this wiki" || wk.PageSeenBy("plans") != "" {
		t.Error("a main space everyone is in isn't said as everyone's")
	}
}

// guideWiki: narrowedMain with the wiki's guide (wiki-guide pulling in
// notes/style, and a page of the space devs, which it can't), the top's
// AGENTS.md, a guide of the main space's folder (notes/AGENTS) and pages.
func guideWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := narrowedMain(t)
	writeSpace(t, wk, "devs", "members = @dev, frank:owns\n")
	for rel, text := range map[string]string{
		"wiki-guide.md": "# Guide\n\n@notes/style.md\n@spaces/devs/x.md\n", "AGENTS.md": "# Top\n",
		"notes/style.md": "# Style\n", "notes/AGENTS.md": "# Notes\n", "notes/x.md": "# X\n", "spaces/devs/x.md": "# Devs\n",
	} {
		p := wk.Cfg.Data + "/" + rel
		_ = os.MkdirAll(p[:strings.LastIndex(p, "/")], 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return wk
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
	wk := guideWiki(t)
	for slug, want := range map[string]bool{"wiki-guide": true, "Wiki-Guide": true, "AGENTS": true, "claude": true,
		"notes/style": true, "notes/AGENTS": false, "notes/x": false, "spaces/devs/x": false} {
		if got := wk.PlaceOf(slug).WikiGuide(); got != want {
			t.Errorf("%s is the wiki's guide: %v", slug, got)
		}
	}
	if !wk.PlaceOf("spaces/devs/x").ForMembers() {
		t.Error("a page of a made space the wiki's guide names left its space")
	}
	bob, dana, alice := access.AsUser("bob"), access.AsUser("dana"), access.AsUser("alice")
	for _, user := range []access.Asker{bob, alice, dana, {Name: "bob", NoPrivate: true, ReadOnly: true}, bob.WithSpaces([]string{"main"})} {
		if !wk.CanSee(user, "wiki-guide") || !wk.CanSee(user, "notes/style") || !wk.CanSee(user, "AGENTS") {
			t.Errorf("%+v doesn't read the wiki's guide", user)
		}
	}
	if wk.CanFind(bob, "wiki-guide") || wk.CanSeePath(bob, "wiki-guide.md") || wk.CanSeeInHistory(bob, "notes/style.md") ||
		slices.ContainsFunc(wk.VisiblePages(bob), func(p PageFile) bool { return p.Slug == "wiki-guide" }) {
		t.Error("bob, outside the main space, finds the wiki's guide in a list or the history")
	}
	if !wk.CanFind(alice, "wiki-guide") || !wk.CanSeePath(alice, "wiki-guide.md") {
		t.Error("alice, in the main space, doesn't find the wiki's guide")
	}
	if wk.CanWrite(alice, "wiki-guide") || wk.CanWrite(alice, "notes/style") || !wk.CanWrite(dana, "wiki-guide") || !wk.CanWrite(dana, "notes/style") {
		t.Error("the wiki's guide is written by others than the admins")
	}
	writeSpace(t, wk, place.MainSpaceFile, "members = frank:owns\n") // off: dana, an admin, is outside it now
	if !wk.CanWrite(dana, "wiki-guide") || !wk.CanSee(bob, "wiki-guide") || wk.CanFind(dana, "wiki-guide") {
		t.Error("the wiki's guide with the main space off")
	}
	disabled := access.AsUser("carol")
	for _, user := range []access.Asker{access.AsUser(store.Visitor), {}, disabled} {
		if wk.CanSee(user, "wiki-guide") {
			t.Errorf("%+v reads the wiki's guide, outside the main space", user)
		}
	}
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone, admins:owns\n")
	if !wk.CanSee(access.AsUser(store.Visitor), "wiki-guide") || wk.CanSee(disabled, "wiki-guide") {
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
	wk := guideWiki(t)
	if wk.GuidePage("notes/x") || wk.PlaceOf("notes/x").WikiGuide() { // both looked up now
		t.Fatal("notes/x is the guide's before a line pulls it in")
	}
	if err := os.WriteFile(wk.Cfg.Data+"/wiki-guide.md", []byte("# Guide\n\n@notes/style.md\n@notes/x.md\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.GuidePulls.Lock()
	wk.GuidePulls.Slugs = nil // the guide's pulls read anew, what the guides pull in not yet
	wk.GuidePulls.Unlock()
	if !wk.PlaceOf("notes/x").WikiGuide() {
		t.Fatal("notes/x isn't the guide's once a line pulls it in")
	}
	for who, want := range map[string]bool{"alice": false, "bob": false, "dana": true} {
		if got := wk.CanWrite(access.AsUser(who), "notes/x"); got != want {
			t.Errorf("%s writes notes/x: %v, want %v", who, got, want)
		}
		if got := wk.Writes((Place{Kind: place.OfGuide}), access.AsUser(who)); got != want {
			t.Errorf("%s writes in the guide's place: %v, want %v", who, got, want)
		}
	}
	if got := wk.ReadOnlyWhy(access.AsUser("alice"), "notes/x").String(); got != access.MsgGuide.With().String() {
		t.Errorf("why alice can't write it: %q", got)
	}
}

// The search's docs are split by their places anew when what decides a
// place changes though no doc did: the users, the spaces' files, and the
// pages the wiki's guide pulls in. A page a line pulls in is searched as
// the guide's then, and as the main space's once the line is gone.
func TestTheSearchSplitsItsDocsAnewWhenThePlacesChange(t *testing.T) {
	t.Parallel()
	wk := guideWiki(t)
	docs := wk.PageSearchDocs(nil)
	var c IndexCache
	placeOf := func() Place {
		c.View(wk, docs, func(DocPlace) bool { return true })
		for p, l := range c.Places {
			for _, d := range l.docs {
				if d.Slug == "notes/x" {
					return p.Place
				}
			}
		}
		return Place{Kind: place.OfNoOne}
	}
	before := placeOf()
	if err := os.WriteFile(wk.Cfg.Data+"/wiki-guide.md", []byte("# Guide\n\n@notes/style.md\n@notes/x.md\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.GuidePulls.Lock()
	wk.GuidePulls.Slugs = nil
	wk.GuidePulls.Unlock()
	if pulled := placeOf(); before != place.Everyone() || pulled != (Place{Kind: place.OfGuide}) {
		t.Errorf("notes/x, pulled into the guide, is searched in %+v (before: %+v)", pulled, before)
	}
	// The guide's docs, with the tasks a page of it names too, are read
	// by the searches of who is in the main space alone.
	for _, tasks := range []bool{false, true} {
		at := DocPlace{Place: Place{Kind: place.OfGuide}, Tasks: tasks}
		if at.SeenBy(wk, access.AsUser("bob")) || !at.SeenBy(wk, access.AsUser("alice")) {
			t.Errorf("the guide's docs (tasks: %v) are searched by bob, outside the main space, or not by alice", tasks)
		}
	}
}

// Whose a guide is: a guide of the main space's folder, and what it pulls
// in, is the main space's owners' to write (dana, an admin, its owner by
// admins:owns; not alice, who writes in it); a made space's its owners'
// (frank, not dana, an admin who isn't one); and an assistant is told
// whose it is.
func TestASpacesGuideIsItsOwners(t *testing.T) {
	t.Parallel()
	wk := guideWiki(t)
	_ = os.WriteFile(wk.Cfg.Data+"/notes/AGENTS.md", []byte("# Notes\n\n@x.md\n"), 0o666)
	writeSpace(t, wk, "devs", "members = @dev, frank:owns, dana\n")
	_ = os.WriteFile(wk.Cfg.Data+"/spaces/devs/AGENTS.md", []byte("# Devs\n"), 0o666)
	for _, c := range []struct {
		who, slug string
		want      bool
	}{
		{"dana", "notes/AGENTS", true}, {"dana", "notes/x", true}, {"alice", "notes/AGENTS", false}, {"alice", "notes/x", false},
		{"alice", "notes/other", true}, {"frank", "spaces/devs/AGENTS", true}, {"dana", "spaces/devs/AGENTS", false},
		{"alice", "spaces/devs/AGENTS", false}, {"alice", "spaces/devs/x", true},
	} {
		if got := wk.CanWrite(access.AsUser(c.who), c.slug); got != c.want {
			t.Errorf("%s writes %s: %v, want %v", c.who, c.slug, got, c.want)
		}
	}
	if got := wk.GuideWhose("spaces/devs/AGENTS"); got != "the guide of the space devs, written by its owners" {
		t.Errorf("whose: %q", got)
	}
	if wk.GuideWhose("wiki-guide") != "" || wk.ReadOnlyWhy(access.AsUser("alice"), "notes/AGENTS").String() != access.MsgSpaceGuide.With("Wiki").String() {
		t.Error("the wiki's guide is said as a space's, or the main space's guide as the wiki's")
	}
}

// The main space never ends: an ended = yes written into its file by hand
// leaves it a space like any other, managed by its owners and on the
// host, never listed under Ended with nothing that brings it back.
func TestTheMainSpaceEndsNotByHand(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns\nended = yes\n")
	dana := access.AsUser("dana")
	if !wk.ManagesSpace(dana, place.MainSpaceFile) {
		t.Error("an admin doesn't manage the main space once its file says ended")
	}
	if err := wk.SpaceMembersOnHost(place.MainSpaceFile, []SpaceEntry{{Who: "frank", Role: people.SpaceOwns}}, nil); err != nil {
		t.Errorf("the host can't change the main space's list: %v", err)
	}
	if got := wk.EndedSpaces(&Req{User: dana}); len(got) != 0 {
		t.Errorf("the main space is listed under Ended: %v", got)
	}
}

// The 👥 beside a page's title names its space by its title, and leads to
// its home: a made space's (its name where it has no title), the main
// space's while its everyone isn't in it; none while everyone is. A list
// that can't be read is said as taking in no one, never everyone.
func TestTheMarkNamesTheSpaceByItsTitle(t *testing.T) {
	// Not parallel: stderrOf swaps the process's standard error.
	wk := narrowedMain(t)
	writeSpace(t, wk, "dev", "title = Dev team\nmembers = alice, dana\n")
	writeSpace(t, wk, "ops", "members = bob\n")
	stderrOf(t, func() { writeSpace(t, wk, "lost", "members alice\n") })
	for slug, want := range map[string]access.Mark{
		"plans":          {Label: "Wiki", Href: "/", Title: "Wiki: alice and dana see this page"},
		"spaces/dev/x":   {Label: "Dev team", Href: "/groups/dev", Title: "Dev team: alice and dana see this page"},
		"spaces/ops/x":   {Label: "ops", Href: "/groups/ops", Title: "ops: bob sees this page"},
		"spaces/lost/x":  {Label: "lost", Href: "/groups/lost", Title: "lost: nobody sees this page"},
		"spaces/~/bob/x": {},
		"wiki-guide":     {},
	} {
		if got := wk.PageMark(slug, access.AsUser("alice")); got != want {
			t.Errorf("%s: %+v, want %+v", slug, got, want)
		}
	}
	if c, _ := wk.PlaceCrumb(wk.PlaceOf("spaces/dev/x"), access.AsUser("alice")); c.Label != "👥 Dev team" {
		t.Errorf("the crumb: %+v", c)
	}
	writeSpace(t, wk, place.MainSpaceFile, "title = Home\nmembers = everyone:reads, alice:owns\n")
	if got := wk.PageMark("plans", access.AsUser("alice")); got != (access.Mark{}) {
		t.Errorf("a main space everyone is in: %+v", got)
	}
	writeSpace(t, wk, place.MainSpaceFile, "title = Home\nmembers = dana:reads, alice:owns\n")
	if got, want := wk.PageMark("plans", access.AsUser("alice")), (access.Mark{Label: "Home", Href: "/", Title: "Home: dana reads, alice writes"}); got != want {
		t.Errorf("a titled main space: %+v, want %+v", got, want)
	}
	stderrOf(t, func() { writeSpace(t, wk, place.MainSpaceFile, "members alice\n") })
	if got := wk.PageMark("plans", access.AsUser("alice")); got.Title != "Wiki: nobody sees this page" {
		t.Errorf("a main space whose file can't be read: %+v", got)
	}
}

// A title is anyone's to give: where the title of a page's made space is
// also another space's the asker is in, or the main space's, its mark says
// the name too (SpaceLabel), so one made to look like another is told
// apart; elsewhere the title alone.
func TestTheMarkTellsSpacesOfOneTitleApart(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "dev", "title = Team\nmembers = alice\n")
	writeSpace(t, wk, "ops", "title = team\nmembers = alice, bob\n")
	writeSpace(t, wk, "fake", "title = Wiki\nmembers = bob\n")
	writeSpace(t, wk, "solo", "title = Solo\nmembers = bob\n")
	for _, c := range []struct{ user, slug, want string }{
		{"alice", "spaces/dev/x", "Team (dev)"},
		{"alice", "spaces/ops/x", "team (ops)"},
		{"bob", "spaces/ops/x", "team"}, // bob isn't in dev
		{"bob", "spaces/fake/x", "Wiki (fake)"},
		{"bob", "spaces/solo/x", "Solo"},
	} {
		if got := wk.PageMark(c.slug, access.AsUser(c.user)).Label; got != c.want {
			t.Errorf("%s on %s: %q, want %q", c.user, c.slug, got, c.want)
		}
	}
}

// A search by who sees no folder (frank, outside a narrowed main space)
// reads no page: a pattern too hard to match on alice's private line
// failed his search, one bit a query of what her page holds.
func TestGrepOfWhoSeesNoFolderReadsNoPage(t *testing.T) {
	t.Parallel()
	wk := narrowedMain(t)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	p := filepath.Join(wk.Cfg.Data, "spaces", "~", "alice", "diary.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("zzsecret"+strings.Repeat("a", 40)+"b\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if hits, err := wk.GrepPages(access.AsUser("frank"), "zzsecret(a|aa)*c", false); err != nil || len(hits) != 0 {
		t.Errorf("%v %v", hits, err)
	}
}

// The start's warnings of what lies in spaces/ (SpacesStartLines) before
// naming too: a wiki not named yet lists what lies there, which no one
// sees then or after, but says nothing of the main space's file, which the
// naming writes; a fresh one says nothing at all. Once named, a main space
// with no file is said.
func TestSpacesStartLinesBeforeNaming(t *testing.T) {
	t.Parallel()
	old := testWiki(t, map[string]string{"spaces/x/p": "# P\n", "notes/a": "# A\n"})
	_ = os.Remove(old.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	old.TakeSpacesNow()
	lines := strings.Join(old.SpacesStartLines(), "\n")
	if !strings.Contains(lines, "spaces/x") || strings.Contains(lines, "isn't there") {
		t.Errorf("not named yet, with spaces/x: %q", lines)
	}
	fresh := testWiki(t, nil)
	_ = os.Remove(fresh.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	fresh.TakeSpacesNow()
	if lines := fresh.SpacesStartLines(); len(lines) != 0 {
		t.Errorf("a fresh wiki warns: %q", lines)
	}
	withUsers(t, fresh, "alice")
	if lines := strings.Join(fresh.SpacesStartLines(), "\n"); !strings.Contains(lines, "isn't there") {
		t.Errorf("named, no main file isn't said: %q", lines)
	}
}
