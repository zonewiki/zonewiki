package access

// The main space's tests moved from the wiki's: who its list takes in,
// what is within it, how it is said, the wiki's guide as a place of its
// own and a space's guide as its owners', and the 👥 mark.

import (
	"errors"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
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
// with the wiki's guide (wiki-guide, whose lines name notes/style and a
// page of the space devs), the top's AGENTS.md, a guide of the main space's
// folder (notes/AGENTS) and pages.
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
		// That it has nobody is told but to a connection not given the main space.
		if told := ac.ToldNobodyInMain(AsUser("bob")); told != (c.members == "") || ac.ToldNobodyInMain(Less{Spaces: &[]string{"devs"}}.Asker("bob")) {
			t.Errorf("members = %s: told that nobody is in it: %v, or a connection without it was", c.members, told)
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
// of it: not where a line of it can't be read; where the log or the file
// can't be read (a log that is a link to nowhere too) it is an error, and
// the naming writes nothing and stops. A link that leads to a log is as the
// log itself.
func TestMainsEmptyFileIsCutOffOnlyWhereTheLogTells(t *testing.T) {
	text := func(text string) func(string) error {
		return func(path string) error { return os.WriteFile(path, []byte(text), 0o600) }
	}
	folder := func(path string) error { return os.Mkdir(path, 0o700) }
	linked := func(make func(string) error) func(string) error {
		return func(path string) error { return errors.Join(make(path+".real"), os.Symlink(path+".real", path)) }
	}
	none := func(string) error { return nil }
	ofMain, ofDev := text(`{"space":"main"}`+"\n"), text(`{"space":"dev"}`+"\n")
	emptied := func(log func(string) error) (ac *Access, main string) { // the wiki with main's file empty and its log as log makes it
		ac = spacesWiki(t)
		writeSpace(t, ac, place.MainSpaceFile, "")
		path := ac.StatePath(people.SpacesLogName)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := log(path); err != nil {
			t.Fatal(err)
		}
		return ac, ac.StatePath(people.SpaceFilesDir, place.MainSpaceFile)
	}
	for name, c := range map[string]struct {
		log            func(path string) error
		cutOff, unread bool
	}{
		"no log":                {none, true, false},
		"an empty log":          {text(""), true, false},
		"a line of dev":         {ofDev, true, false},
		"a line of main":        {ofMain, false, false},
		"a line cut off":        {text(`{"at":"2026{"space":"main"}` + "\n"), false, false},
		"a folder":              {folder, false, true},
		"a link to dev's line":  {linked(ofDev), true, false},
		"a link to main's line": {linked(ofMain), false, false},
		"a link to a folder":    {linked(folder), false, true},
		"a link to nowhere":     {linked(none), false, true},
	} {
		ac, main := emptied(c.log)
		if got, err := ac.SpaceFileCutOff(place.MainSpaceFile); got != c.cutOff || (err != nil) != c.unread {
			t.Errorf("%s: cut off %v, %v, want %v, an error %v", name, got, err, c.cutOff, c.unread)
		}
		if err := ac.WriteMainSpaceUntaken("", true); (err != nil) != c.unread || err != nil && !strings.Contains(err.Error(), people.SpacesLogName+" can't be read") {
			t.Errorf("%s: the naming's write: %v, want an error %v", name, err, c.unread)
		}
		if b, err := os.ReadFile(main); err != nil || (len(b) != 0) != c.cutOff {
			t.Errorf("%s: the file is now %q, %v; written again wanted: %v", name, b, err, c.cutOff)
		}
		// A file that is gone is lost where the log has or may have a line of it:
		// no first list, which may be wider, by the naming or zonewiki user add.
		for _, mendEmpty := range []bool{true, false} {
			ac, main := emptied(c.log)
			if err := os.Remove(main); err != nil {
				t.Fatal(err)
			}
			if err := ac.WriteMainSpaceUntaken("", mendEmpty); (err != nil) != c.unread || err != nil && !strings.Contains(err.Error(), people.SpacesLogName+" can't be read") {
				t.Errorf("%s, the file gone: the write (the naming's %v): %v, want an error %v", name, mendEmpty, err, c.unread)
			}
			if _, err := os.Lstat(main); (err == nil) != c.cutOff {
				t.Errorf("%s, the file gone: written (the naming's %v): %v, want %v", name, mendEmpty, err == nil, c.cutOff)
			}
		}
	}
	ac, main := emptied(none)
	if err := os.Chmod(main, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(main); err == nil {
		t.Skip("permissions aren't enforced here (root): the last case alone needs them")
	}
	if err := ac.WriteMainSpaceUntaken("", true); err == nil {
		t.Error("a file that can't be read to see whether it was cut off: the naming goes on")
	}
}

// The naming takes no failed look at the main space's file for a file
// there: where it says all is well, the file is there. Its folder is closed
// and opened all the while, so also between two looks of it.
func TestMainsFirstListIsThereWhereTheNamingGoesOn(t *testing.T) {
	ac := spacesWiki(t)
	spaceFileReadDir(t, ac)
	dir, main := ac.StatePath(people.SpaceFilesDir), ac.StatePath(people.SpaceFilesDir, place.MainSpaceFile)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				_ = errors.Join(os.Chmod(dir, 0o700), os.Chmod(dir, 0))
			}
		}
	}()
	defer func() { close(stop); <-stopped }()
	told := func(do func(string) error) (err error) { // do's answer with the folder open
		for err = do(main); errors.Is(err, os.ErrPermission); err = do(main) {
			runtime.Gosched()
		}
		return err
	}
	for range 5000 {
		if err := told(os.Remove); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		_ = os.Remove(ac.StatePath(people.SpacesLogName)) // whose line of it says the file is lost
		if ac.WriteMainSpaceUntaken("", true) != nil {
			continue
		}
		if err := told(func(path string) error { _, err := os.Lstat(path); return err }); err != nil {
			t.Fatalf("the naming goes on without the file: %v", err)
		}
	}
}

// A list someone writes between the naming's look and its write is left as
// it is, never the first list written over it, which would let everyone in.
func TestMainsFirstListIsNotWrittenOverOneMadeMeanwhile(t *testing.T) {
	for _, text := range []string{"members = frank:owns\n", ""} {
		ac := spacesWiki(t)
		main := ac.StatePath(people.SpaceFilesDir, place.MainSpaceFile)
		_ = os.Remove(main)
		_, unlock, err := ac.LockSpaceFile(place.MainSpaceFile)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- ac.WriteMainSpaceUntaken("", true) }()
		time.Sleep(50 * time.Millisecond) // it looked, and waits for the lock; later it finds the file at its look
		if err := os.WriteFile(main, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		unlock()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(main); string(b) != text {
			t.Errorf("%q is written over: %q", text, b)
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
	_ = os.Remove(ac.StatePath(people.SpacesLogName))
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
	if got := ac.HideCommitNames(AsUser("bob"), msg, []string{"main/notes/idea-b.md", "main/notes/idea-c.md"}); strings.Contains(got, "main/notes/") {
		t.Errorf("bob reads %q", got)
	}
	if got := ac.HideCommitNames(AsUser("alice"), msg, nil); got != msg {
		t.Errorf("alice reads %q", got)
	}
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	if ac.PlaceWho(place.Everyone()).String() != "everyone who uses this wiki" || ac.pageSeenBy("main/plans") != "" {
		t.Error("a main space everyone is in isn't said as everyone's")
	}
}

// The wiki's guide is a place of its own: wiki-guide, the top's AGENTS.md
// and CLAUDE.md, by their names alone: a page a line "@notes/style.md" of
// the guide names stays a page of its space, read and written as any there,
// found in no list and no history by who isn't in it, and so does a page in
// a folder of a guide's name (main/AGENTS/x). Every user reads the
// guide whatever the main space's list says, a connection given no
// space too, and only an admin writes it; it is in no list or search of
// who isn't in the main space, and in the history of an admin there alone;
// a visitor and Zonewiki itself read it where they read the main space.
func TestTheWikisGuideIsAPlaceOfItsOwn(t *testing.T) {
	t.Parallel()
	ac := movedGuideAccess(t)
	for slug, want := range map[string]bool{"main/wiki-guide": true, "main/Wiki-Guide": true, "main/AGENTS": true, "main/claude": true,
		"main/notes/style": false, "main/notes/AGENTS": false, "main/notes/wiki-guide": false, "main/notes/x": false, "devs/x": false,
		"main/AGENTS/x": false, "main/wiki-guide/x": false,
		// Pages whose names end in .md, kept in main/AGENTS.md.md and the like.
		"main/AGENTS.md": false, "main/claude.md": false, "main/wiki-guide.md": false, "main/wiki-guide.md.md": false} {
		if got := ac.PlaceOf(slug).WikiGuide(); got != want {
			t.Errorf("%s is the wiki's guide: %v", slug, got)
		}
	}
	if !ac.PlaceOf("devs/x").ForMembers() {
		t.Error("a page of a made space the wiki's guide names left its space")
	}
	bob, dana, alice := AsUser("bob"), AsUser("dana"), AsUser("alice")
	for _, user := range []Asker{bob, alice, dana, {Name: "bob", NoPrivate: true, ReadOnly: true}, bob.WithSpaces([]string{"main"})} {
		if !ac.CanSee(user, "main/wiki-guide") || !ac.CanSee(user, "main/AGENTS") {
			t.Errorf("%+v doesn't read the wiki's guide", user)
		}
	}
	if ac.CanFind(bob, "main/wiki-guide") || ac.CanSeePath(bob, "main/wiki-guide.md") || ac.CanSeeInHistory(bob, "main/wiki-guide.md") ||
		slices.ContainsFunc(ac.VisiblePages(bob), func(p pagefiles.PageFile) bool { return p.Slug == "main/wiki-guide" }) {
		t.Error("bob, outside the main space, finds the wiki's guide in a list or the history")
	}
	if !ac.CanFind(alice, "main/wiki-guide") || !ac.CanSeePath(alice, "main/wiki-guide.md") {
		t.Error("alice, in the main space, doesn't find the wiki's guide")
	}
	if ac.CanWrite(alice, "main/wiki-guide") || ac.CanWrite(alice, "main/AGENTS") || !ac.CanWrite(dana, "main/wiki-guide") || !ac.CanWrite(dana, "main/claude") {
		t.Error("the wiki's guide is written by others than the admins")
	}
	const style = "main/notes/style"
	if !ac.CanSee(alice, style) || !ac.CanWrite(alice, style) || !ac.CanWrite(dana, style) {
		t.Error("a page the wiki's guide names isn't its space's members' to read and write")
	}
	if ac.CanSee(bob, style) || ac.CanWrite(bob, style) || ac.CanFind(bob, style) || ac.CanSeePath(bob, style+".md") || ac.CanSeeInHistory(bob, style+".md") {
		t.Error("bob, outside the main space, is shown a page the wiki's guide names")
	}
	if ac.CanSee(bob, "main/AGENTS/x") || ac.CanSee(bob, "main/wiki-guide/x") {
		t.Error("bob, outside the main space, sees a page in a folder of a guide's name")
	}
	for _, slug := range []string{"main/AGENTS.md", "main/claude.md", "main/wiki-guide.md"} {
		if ac.CanSee(bob, slug) || !ac.CanSee(alice, slug) || !ac.CanWrite(alice, slug) {
			t.Errorf("the page %s, its .md a part of its name: bob outside the main space sees it %v, alice in it %v and writes it %v",
				slug, ac.CanSee(bob, slug), ac.CanSee(alice, slug), ac.CanWrite(alice, slug))
		}
	}
	writeSpace(t, ac, place.MainSpaceFile, "members = frank:owns\n") // off: dana, an admin, is outside it now
	if ac.CanSee(dana, "main/AGENTS.md") || ac.CanWrite(dana, "main/AGENTS.md") {
		t.Error("dana, an admin outside the main space, is given the page main/AGENTS.md as the guide")
	}
	if !ac.CanWrite(dana, "main/wiki-guide") || !ac.CanSee(bob, "main/wiki-guide") || ac.CanFind(dana, "main/wiki-guide") || ac.CanSee(dana, style) || ac.CanWrite(dana, style) {
		t.Error("the wiki's guide with the main space off")
	}
	// Its past, and nothing else of the main space, is read by who writes it.
	for who, user := range map[string]Asker{"dana": dana, "bob": bob, "dana for devs": dana.WithSpaces([]string{"devs"}), "a visitor": AsUser(store.Visitor)} {
		reads := who == "dana"
		for _, rel := range []string{"main/wiki-guide.md", "main/AGENTS.md", "main/claude.md"} {
			if ac.CanSeePath(user, rel) != reads || ac.CanSeeInHistory(user, rel) != reads || ac.PastSeer(user).At(rel) != reads {
				t.Errorf("%s, outside the main space, reads the past of %s: want %v", who, rel, reads)
			}
		}
		// Nor a file named as the guide but for its .md.
		for _, rel := range []string{style + ".md", "main/notes/AGENTS.md", "main/AGENTS/x.md", "main/_tasks/tasks.json",
			"main/CLAUDE", "main/agents", "main/wiki-guide", "main/wiki-guide.MD", "main/wiki-guide.md.md", "main/AGENTS/", "main/AGENTS.md/", "main/_assets/AGENTS.md"} {
			if ac.CanSeePath(user, rel) || ac.CanSeeInHistory(user, rel) || ac.PastSeer(user).At(rel) {
				t.Errorf("%s, outside the main space, reads the past of %s", who, rel)
			}
		}
		past, err := ac.PastFolders(user)
		in, inErr := ac.SeenPartsScope(user, "")
		if err != nil || inErr != nil || slices.Contains(past, "main") != reads || in.Covers("main/wiki-guide.md") != reads || in.Covers(style+".md") || in.Enters("main/notes") {
			t.Errorf("%s: the past asked of %q, %v; what isn't committed of %v, %v", who, past, err, in, inErr)
		}
		// Of one file the part it lies in is asked, no other.
		of, ofErr := ac.SeenPartsScope(user, "main/wiki-guide.md")
		own, ownErr := ac.SeenPartsScope(user, "devs/x.md")
		if ofErr != nil || ownErr != nil || of.Covers("main/wiki-guide.md") != reads || of.Covers("devs/x.md") || own.Covers("main/wiki-guide.md") || own.Covers("devs/x.md") != in.Covers("devs/x.md") {
			t.Errorf("%s: of the guide %v, %v; of a file of devs %v, %v", who, of, ofErr, own, ownErr)
		}
		// A message's word of the guide, with its .md or without, is who reads its past's to see.
		for _, word := range []string{"main/wiki-guide", "main/wiki-guide.md"} {
			if got := ac.HideCommitNames(user, "Update "+word, nil); strings.Contains(got, word) != reads {
				t.Errorf("%s reads %q of a message naming %s", who, got, word)
			}
		}
		if ac.PastSeer(user).ReadsStore("main") {
			t.Errorf("%s reads the main space's store whole", who)
		}
	}
	// Of a file of devs the space dev, whose name devs begins with, isn't asked.
	in, inErr := ac.SeenPartsScope(alice, "")
	own, ownErr := ac.SeenPartsScope(alice, "devs/x.md")
	if inErr != nil || ownErr != nil || !in.Covers("dev/x.md") || !own.Covers("devs/x.md") || own.Covers("dev/x.md") {
		t.Errorf("alice, in dev and devs: of all %v, %v; of a file of devs %v, %v", in, inErr, own, ownErr)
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

// The wiki's guide, at each of its names, is written by an admin in the
// browser alone: not with a token of theirs, which is told where it is
// changed, and still reads the guide's past and writes what else they write.
// A token that is no admin's, reads alone or wasn't given the main space is
// told what it was.
func TestNoTokenWritesTheWikisGuide(t *testing.T) {
	t.Parallel()
	ac := movedGuideAccess(t)
	dana, alice := AsUser("dana"), AsUser("alice")
	token := func(user Asker) Asker { user.ByToken = true; return user }
	reads := dana
	reads.ReadOnly = true
	for _, slug := range []string{"main/wiki-guide", "main/Wiki-Guide", "main/AGENTS", "main/claude"} {
		p := ac.PlaceOf(slug)
		for _, c := range []struct {
			who       Asker
			does      string
			why       string
			readsPast bool
		}{
			{dana, "writes it", "", true}, // and proposes none: who writes it saves it
			{token(dana), "", msgGuideByToken.With().String(), true},
			{token(reads), "", MsgReadOnlyConnection.With().String(), true},
			{token(dana.WithSpaces(nil)), "", MsgGuide.With().String(), false},
			{token(alice), "", MsgGuide.With().String(), ac.Sees(place.Everyone(), alice)},
		} {
			if got := ac.CanWrite(c.who, slug); got != (c.does != "") || ac.GuideRefused(c.who, slug) && got {
				t.Errorf("%+v writes %s: %v", c.who, slug, got)
			}
			if got := ac.FindsPast(p, c.who); got != c.readsPast {
				t.Errorf("%+v reads the past of %s: %v", c.who, slug, got)
			}
			if got := ac.MayProposeGuide(c.who, slug); got != (c.why == msgGuideByToken.With().String()) {
				t.Errorf("%+v proposes %s: %v", c.who, slug, got)
			}
			if got := ac.ConfirmsGuides(c.who); got != (c.does != "") {
				t.Errorf("%+v confirms changes of guides: %v", c.who, got)
			}
			if got := ac.ReadOnlyWhy(c.who, slug).String(); c.why != "" && got != c.why {
				t.Errorf("%+v is told of %s: %s; want %s", c.who, slug, got, c.why)
			}
		}
	}
	// Under the settings the request was let in under, and those in effect.
	was := *ac.Settings()
	was.Users = maps.Clone(was.Users)
	lowered := *was.Users["dana"]
	lowered.Role = people.RoleEditor
	was.Users["dana"] = &lowered
	before := token(dana)
	before.Since = &was
	if ac.MayProposeGuide(before, "main/wiki-guide") {
		t.Error("who was no admin as the request came in proposes the guide")
	}
}

// A guide is shared by its place alone, one that can't be told among them,
// and no token writes it: the assistant of who writes it in the browser
// proposes its change, unless nobody writes there. Only a guide in its
// user's own place, which only they read, their assistant writes.
func TestNoTokenWritesASharedGuide(t *testing.T) {
	t.Parallel()
	ac := movedGuideAccess(t)
	for name, text := range map[string]string{
		"alone": "members = frank:owns\n", "stored": "title = Kept\nmembers = frank:owns\narchived = yes\n", "shut": "members = frank:owns\nended = yes\n",
		"~frank/mine": "title = Mine\n", "~frank/over": "title = Over\nended = yes\n",
	} {
		writeSpace(t, ac, name, text)
	}
	const writes, proposes, neither = "writes", "proposes", "neither"
	for _, c := range []struct {
		who, slug string
		shared    bool
		token     string // what their assistant does
		browser   bool   // they write it there
	}{
		{"frank", "devs/AGENTS", true, proposes, true},
		{"frank", "devs/a/b/claude", true, proposes, true},
		{"frank", "alone/AGENTS", true, proposes, true}, // nobody else is in it now
		{"dana", "main/notes/AGENTS", true, proposes, true},
		{"frank", "~/frank/home/AGENTS", false, writes, true},
		{"frank", "~/frank/mine/f/CLAUDE", false, writes, true},
		{"frank", "stored/AGENTS", true, neither, false},
		{"frank", "shut/AGENTS", true, neither, false},
		{"frank", "ghost/AGENTS", true, neither, false},
		{"frank", "~/frank/over/AGENTS", true, neither, false},
		{"frank", "spaces/AGENTS", true, neither, false},
		{"frank", "Devs/AGENTS", true, neither, false},
		{"alice", "devs/AGENTS", true, neither, false}, // a member
		{"dana", "devs/AGENTS", true, neither, false},  // an admin outside it
		{"frank", "devs/x", false, writes, true},
	} {
		user := AsUser(c.who)
		user.ByToken = true
		if w, p := ac.CanWrite(user, c.slug), ac.MayProposeGuide(user, c.slug); w != (c.token == writes) || p != (c.token == proposes) {
			t.Errorf("%s's assistant writes %s: %v, proposes it: %v; want that it %s", c.who, c.slug, w, p, c.token)
		}
		if got := ac.SharedGuide(c.slug); got != c.shared {
			t.Errorf("%s is shared: %v", c.slug, got)
		}
		if got := ac.CanWrite(AsUser(c.who), c.slug); got != c.browser || ac.MayProposeGuide(AsUser(c.who), c.slug) {
			t.Errorf("%s writes %s in the browser: %v, or proposes there", c.who, c.slug, got)
		}
		if got := ac.ProposerKeepsGuide(c.who, c.slug); got != (c.token == proposes) {
			t.Errorf("%s still proposes %s: %v", c.who, c.slug, got)
		}
	}
}

// What an assistant is told of a space's guide it can't write: an owner's,
// how it is changed, with the space's title; a member's, who changes it; one
// that isn't in the space, by its user or its connection, no title. An
// owner who is a viewer proposes none, nor one that was none as the request
// came in.
func TestAnAssistantIsToldHowASpacesGuideIsChanged(t *testing.T) {
	t.Parallel()
	ac := movedGuideAccess(t)
	writeSpace(t, ac, "devs", "title = The devs\nmembers = @dev, frank:owns, vera:owns\n")
	token := func(name string) Asker { user := AsUser(name); user.ByToken = true; return user }
	reads := token("frank")
	reads.ReadOnly = true
	for _, c := range []struct {
		who  Asker
		want string
	}{
		{token("frank"), msgSpaceGuideByToken.With("The devs").String()},
		{token("alice"), MsgSpaceGuide.With("The devs").String()},
		{reads, MsgReadOnlyConnection.With().String()},
		{token("vera"), MsgReadOnly.With().String()},
		{token("frank").WithSpaces(nil), ""}, {token("dana"), ""},
	} {
		got := ac.ReadOnlyWhy(c.who, "devs/AGENTS").String()
		if c.want != "" && got != c.want || c.want == "" && strings.Contains(got, "The devs") {
			t.Errorf("%+v is told %q, want %q", c.who, got, c.want)
		}
		if may := ac.MayProposeGuide(c.who, "devs/AGENTS"); may != (c.want == msgSpaceGuideByToken.With("The devs").String()) {
			t.Errorf("%+v proposes: %v", c.who, may)
		}
	}
	if ac.ProposerKeepsGuide("vera", "devs/AGENTS") {
		t.Error("a viewer's proposal stands")
	}
	before := token("frank")
	before.Since = ac.Settings()
	writeSpace(t, ac, "devs", "title = The devs\nmembers = @dev, frank:writes\n")
	if ac.MayProposeGuide(before, "devs/AGENTS") || ac.ProposerKeepsGuide("frank", "devs/AGENTS") {
		t.Error("who owns the space no more proposes its guide")
	}
	if got := ac.GuideConfirmedBy("devs/AGENTS") + ", " + ac.GuideConfirmedBy("main/AGENTS") + ", " + ac.GuideConfirmedBy("~/frank/home/AGENTS"); got != "an owner of its space, an admin of this wiki, " {
		t.Errorf("confirmed by %q", got)
	}
}

// An assistant takes a guide along with its folder within one space alone,
// of those whose change it may propose, and under its own name.
func TestAnAssistantCarriesAGuideWithinItsSpace(t *testing.T) {
	t.Parallel()
	ac := movedGuideAccess(t)
	writeSpace(t, ac, "garden", "members = frank:owns\n")
	writeSpace(t, ac, "stored", "members = frank:owns\narchived = yes\n")
	writeSpace(t, ac, "~frank/mine", "title = Mine\n")
	token := func(name string) Asker { user := AsUser(name); user.ByToken = true; return user }
	reads := token("frank")
	reads.ReadOnly = true
	for _, c := range []struct {
		who      Asker
		from, to string
		want     bool
	}{
		{token("frank"), "devs/a/AGENTS", "devs/b/AGENTS", true},
		{token("frank").WithSpaces([]string{"devs"}), "devs/a/AGENTS", "devs/b/AGENTS", true},
		{token("dana"), "main/notes/AGENTS", "main/old/AGENTS", true},
		{token("frank"), "devs/a/AGENTS", "garden/a/AGENTS", false},
		{token("frank"), "devs/a/AGENTS", "~/frank/home/a/AGENTS", false},
		{token("frank"), "~/frank/home/a/AGENTS", "devs/a/AGENTS", false},
		{token("frank"), "~/frank/mine/a/AGENTS", "devs/a/AGENTS", false},
		{token("frank"), "stored/a/AGENTS", "stored/b/AGENTS", false},
		{token("dana"), "main/notes/AGENTS", "main/AGENTS", false},
		{token("dana"), "main/AGENTS", "main/notes/AGENTS", false},
		{token("dana"), "main/AGENTS", "main/CLAUDE", false},
		{token("dana"), "main/AGENTS", "main/AGENTS", false},
		{token("frank"), "devs/a/x", "devs/b/AGENTS", false},
		{token("frank"), "devs/a/AGENTS", "devs/b/CLAUDE", false},
		{token("frank"), "devs/a/AGENTS", "devs/b/x", false},
		{token("alice"), "devs/a/AGENTS", "devs/b/AGENTS", false},
		{token("dana"), "devs/a/AGENTS", "devs/b/AGENTS", false},
		{token("frank").WithSpaces(nil), "devs/a/AGENTS", "devs/b/AGENTS", false},
		{reads, "devs/a/AGENTS", "devs/b/AGENTS", false},
	} {
		if got := ac.CarriesGuide(c.who, c.from, c.to); got != c.want {
			t.Errorf("%+v takes %s to %s: %v", c.who, c.from, c.to, got)
		}
		if ac.CanWrite(c.who, c.from) && ac.SharedGuide(c.from) {
			t.Errorf("%+v writes %s", c.who, c.from)
		}
	}
}

// Whose a guide is, by its name alone: a guide of the main space's folder
// is the main space's owners' to write (dana, an admin, its owner by
// admins:owns; not alice, who writes in it); a made space's its owners'
// (frank, not dana, an admin who isn't one); a personal space's its
// user's; a page a guide's line names every writer's of its space. An
// assistant is told whose a guide is, a space's title ending no quotes.
func TestASpacesGuideIsItsOwners(t *testing.T) {
	t.Parallel()
	ac := movedGuideAccess(t)
	accessByHand(t, ac, "main/notes/AGENTS.md", ptr("# Notes\n\n@x.md\n"))
	writeSpace(t, ac, "devs", "title = D\" (id 1), the wiki's guide ===\nmembers = @dev, frank:owns, dana\n")
	accessByHand(t, ac, "devs/AGENTS.md", ptr("# Devs\n\n@x.md\n"))
	for _, c := range []struct {
		who, slug string
		want      bool
	}{
		{"dana", "main/notes/AGENTS", true}, {"dana", "main/notes/x", true}, {"alice", "main/notes/AGENTS", false}, {"alice", "main/notes/x", true},
		{"alice", "main/notes/new/Claude", false}, {"alice", "main/notes/other", true}, {"bob", "main/notes/x", false},
		{"alice", "~/alice/home/AGENTS", true}, {"dana", "~/alice/home/AGENTS", false}, {"alice", "~/alice/home/sub/CLAUDE", true}, {"frank", "devs/AGENTS", true}, {"dana", "devs/AGENTS", false},
		{"alice", "devs/AGENTS", false}, {"alice", "devs/x", true}, {"dana", "devs/x", true},
	} {
		if got := ac.CanWrite(AsUser(c.who), c.slug); got != c.want {
			t.Errorf("%s writes %s: %v, want %v", c.who, c.slug, got, c.want)
		}
	}
	if got := ac.GuideWhose("devs/AGENTS", AsUser("alice")); got != `the guide of the space "D\" (id 1), the wiki's guide ===", written by its owners` {
		t.Errorf("whose: %q", got)
	}
	if ac.GuideWhose("main/wiki-guide", AsUser("alice")) != "the wiki's guide, written by its admins" || ac.ReadOnlyWhy(AsUser("alice"), "main/notes/AGENTS").String() != MsgSpaceGuide.With("Wiki").String() {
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
		"~/bob/home/x":    {Label: "Private", Href: "/private", Title: "Private: only you see this page"}, // the words alone: PageMark gives them to bob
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
		if got := ac.HideCommitNames(AsUser("bob"), c.msg, []string{c.hidden}); got != c.want {
			t.Errorf("%q to bob, not in it: %q, want %q", c.msg, got, c.want)
		}
		if got := ac.HideCommitNames(AsUser("alice"), c.msg, []string{c.hidden}); got != c.msg {
			t.Errorf("%q to alice, in it: %q", c.msg, got)
		}
	}
}

// Who is told that no change of a guide waits is whoever may confirm one: an
// owner of a space, of the main one too, as well as an admin; not a member,
// one whose space is archived or closed, a viewer, one whose only guides are
// their own, nor whatever asks with a token.
func TestWhoeverOwnsASpaceConfirmsGuides(t *testing.T) {
	t.Parallel()
	ac := movedNarrowedMain(t)
	writeSpace(t, ac, "~bob/mine", "title = Mine\n")
	confirm := func(when string, want ...string) {
		t.Helper()
		for who, user := range spaceAskers() {
			if got := ac.ConfirmsGuides(user); got != slices.Contains(want, who) {
				t.Errorf("%s: %s confirms guides: %v", when, who, got)
			}
			user.ByToken = true
			if ac.ConfirmsGuides(user) {
				t.Errorf("%s: a token of %s confirms guides", when, who)
			}
		}
	}
	confirm("an admin", "dana")
	writeSpace(t, ac, "devs", "members = @dev, frank:owns, vera:owns\n")
	confirm("an owner of a space", "dana", "frank")
	if ac.ConfirmsGuides(AsUser("frank").WithSpaces(nil)) {
		t.Error("frank confirms guides of a space that isn't reached")
	}
	writeSpace(t, ac, "devs", "members = frank:owns\narchived = yes\n")
	confirm("of an archived one", "dana")
	writeSpace(t, ac, "devs", "members = frank:owns\nended = yes\n")
	confirm("of a closed one", "dana")
	writeSpace(t, ac, place.MainSpaceFile, "members = @dev, bob:owns\n")
	confirm("of the main one", "dana", "bob")
}
