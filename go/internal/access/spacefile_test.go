package access

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// spacesWiki: membersWiki (alice in dev and ops, so in product; bob in
// design, so in product; carol in dev, disabled; dana an admin in no
// group; vera a viewer in ops), with erin, who waits for approval and is in
// dev, and frank, an editor in no group; each group's space as the
// fixtures write it (@<group>:writes).
func spacesWiki(t *testing.T) *Access {
	t.Helper()
	ac := membersWiki(t)
	s := ac.Settings()
	s.Users["erin"] = &people.User{Name: "erin", Groups: []string{"dev"}, Disabled: true, Pending: true}
	s.Users["frank"] = &people.User{Name: "frank"}
	s.JoinGroups()
	return ac
}

// writeSpace: the space name's file is text, written past Zonewiki and
// taken up as a running Zonewiki takes it up.
func writeSpace(t *testing.T, ac *Access, name, text string) {
	t.Helper()
	writeSpaceFile(t, ac, name, text)
	storetest.StartStores(t, ac.Store, ac.Settings()) // the space's store
}

// writeSpaceFile: writeSpace without the space's store: the file alone, taken up.
func writeSpaceFile(t *testing.T, ac *Access, name, text string) {
	t.Helper()
	p := ac.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	ac.TakeSpacesNow()
}

// spaceAskers: who asks, by a name for the tables.
func spaceAskers() map[string]Asker {
	return map[string]Asker{
		"alice": AsUser("alice"), "bob": AsUser("bob"), "carol": AsUser("carol"), "dana": AsUser("dana"),
		"vera": AsUser("vera"), "erin": AsUser("erin"), "frank": AsUser("frank"), "visitor": AsUser(store.Visitor),
		"zonewiki": {}, "stranger": AsUser("stranger"),
	}
}

// inSpace: who of spaceAskers is in the space name, A–Z, each with "!" when
// as its owner.
func inSpace(t *testing.T, ac *Access, name string) string {
	t.Helper()
	var out []string
	for who, user := range spaceAskers() {
		switch m := ac.Member(SpacePlace(name), user); {
		case m.Owns():
			out = append(out, who+"!")
		case m.In():
			out = append(out, who)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// A made space's list takes in whom each entry names, as the highest role
// of those that take them in: a user, a group's members (by way of the
// groups it is made of too), every user of the wiki, the admins; never a
// visitor or Zonewiki itself, and never a user who is disabled or waits for
// approval, whatever names them.
func TestAMadeSpaceTakesInWhomItsEntriesName(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	for _, c := range []struct{ members, want string }{
		{"frank", "frank"},
		{"frank:owns", "frank!"},
		{"@dev", "alice"}, // carol disabled, erin waiting
		{"@product", "alice bob"},
		{"@product, bob:owns", "alice bob!"}, // the highest role wins
		{"bob:owns, @product", "alice bob!"},
		{"@design:owns, bob:writes", "bob!"},
		{"bob:owns, bob", "bob!"},
		{"frank, frank:owns, @dev:owns, @dev", "alice! frank!"},
		{"everyone", "alice bob dana frank vera"}, // no visitor, no Zonewiki, no one disabled or waiting
		{"everyone, dana:owns", "alice bob dana! frank vera"},
		{"admins", "dana"},
		{"admins:owns", "dana!"},
		{"carol, erin:owns, @dev", "alice"}, // named or not, disabled and waiting are in no made space
		{"stranger, @nosuch", ""},           // naming no user and no group: no one
		{"frank:reads", "frank"},
		{"admins:reads", "dana"},
		{"everyone:reads, bob:owns", "alice bob! dana frank vera"},
		{"@product:reads, bob:owns", "alice bob!"}, // the highest role wins, reads too
		{"", ""},
		{"_visitor, visitor", ""},
	} {
		writeSpace(t, ac, "x", "members = "+c.members+"\n")
		if got := inSpace(t, ac, "x"); got != c.want {
			t.Errorf("members = %s: %q, want %q", c.members, got, c.want)
		}
	}
	// Each layer holds alone: an entry of the role reads takes in a reader,
	// one who writes through another entry writes (a made space's everyone
	// is held in package people: TestAMadeSpacesEveryoneIsTheUsers).
	if people.MembershipAs(people.SpaceReads) != people.AsReader {
		t.Error("reads is no way of being in a space")
	}
	l := people.ListOf(people.Space{Entries: []people.SpaceEntry{{Who: "frank", Role: people.SpaceReads}, {Who: "bob", Role: people.SpaceReads}, {Who: "@product", Role: people.SpaceWrites}, {Who: "everyone", Role: people.SpaceReads}}})
	for who, want := range map[string]people.SpaceRole{"frank": people.SpaceReads, "bob": people.SpaceWrites, "vera": people.SpaceReads} {
		if r := l.RoleIn(ac.Settings(), who); r != want {
			t.Errorf("%s's role in the list: %v, want %v", who, r, want)
		}
	}
	// A group's space as the fixtures write it is the group's people.
	if got := inSpace(t, ac, "ops"); got != "alice vera" {
		t.Errorf("ops: %q", got)
	}
}

// Who the closed default leaves out: a folder in spaces/ with no file is
// no one's, a file that can't be read leaves its whole space no one's, an
// entry that can't be read is left out alone, the others counting; each is said in the log, and
// nothing stops.
func TestWhatCantBeReadIsNoOnes(t *testing.T) {
	ac := spacesWiki(t)
	writeTestPage(t, ac, "nofile/x.md")
	if got := inSpace(t, ac, "nofile"); got != "" || ac.CanSee(AsUser("dana"), "nofile/x") {
		t.Errorf("a folder with no file: %q", got)
	}
	if stray, err := ac.StraySpaces(); err != nil || !slices.Contains(stray, "nofile") {
		t.Errorf("not named at start: %v %v", stray, err)
	}
	for _, text := range []string{
		"members = alice\nowner = bob\n", // a key Zonewiki doesn't know
		"members = alice\nmembers = bob\n",
		"[user alice]\nmembers = alice\n",
		"members = alice\narchived = maybe\n",
		"members alice\n",
	} {
		log := plaintest.StderrOf(t, func() { writeSpace(t, ac, "broken", text) })
		if got := inSpace(t, ac, "broken"); got != "" {
			t.Errorf("%q: %q in it", text, got)
		}
		if sp, ok := ac.Space("broken"); !ok || sp.Broken == "" || len(sp.Entries) != 0 {
			t.Errorf("%q: %+v", text, sp)
		}
		if !strings.Contains(log, ".zone/spaces/broken can't be read") || !strings.Contains(log, "no one's") {
			t.Errorf("%q: the log says %q", text, log)
		}
	}
	log := plaintest.StderrOf(t, func() {
		writeSpace(t, ac, "some", "members = frank, bob:maybe, everyone:owns, @everyone, @admins, alice : owns, vera:reads\n")
	})
	if got := inSpace(t, ac, "some"); got != "frank vera" {
		t.Errorf("the entries that can be read: %q", got)
	}
	sp, _ := ac.Space("some")
	if want := []string{"bob:maybe", "everyone:owns", "@everyone", "@admins", "alice : owns"}; !slices.Equal(sp.Unread, want) {
		t.Errorf("unread %q, want %q", sp.Unread, want)
	}
	if !strings.Contains(log, "bob:maybe, everyone:owns") || strings.Contains(log, "vera:reads") || !strings.Contains(log, "takes in no one") {
		t.Errorf("the log says %q", log)
	}
}

// What a space's file says besides its list is kept: its title, and the
// keys Zonewiki doesn't act on yet, which a write of the list leaves as
// they are; each write a line of .zone/spaces.log.
func TestASpacesFileIsWrittenWhole(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "recipes", "# Our recipes\ntitle = Recipes\nmembers = bob, frank:owns, nobody:maybe\narchived = no\nlisted = yes\n")
	sp, ok := ac.Space("recipes")
	if !ok || sp.Title != "Recipes" || !sp.Listed || sp.Archived || sp.Ended || len(sp.Entries) != 2 {
		t.Fatalf("read: %+v", sp)
	}
	clock(t, ac, mustTime(t, "2026-12-03T10:00:00Z"))
	err := ac.SetSpaceMembers("frank", "recipes", []people.SpaceEntry{{Who: "frank", Role: people.SpaceOwns}, {Who: "@design", Role: people.SpaceWrites}, {Who: "bob", Role: people.SpaceOwns}})
	if err != nil {
		t.Fatal(err)
	}
	if err := ac.SetSpaceTitle("bob", "recipes", "Kitchen", nil); err != nil {
		t.Fatal(err)
	}
	text := plaintest.FileText(t, ac.StatePath(people.SpaceFilesDir, "recipes"))
	if want := "# Our recipes\ntitle = Kitchen\nmembers = frank:owns, @design:writes, bob:owns\narchived = no\nlisted = yes\n"; text != want {
		t.Errorf("the file:\n%s\nwant\n%s", text, want)
	}
	if st, _ := os.Stat(ac.StatePath(people.SpaceFilesDir, "recipes")); st.Mode().Perm() != 0o600 {
		t.Errorf("its mode %o", st.Mode().Perm())
	}
	// Taken up at once: the next request sees it.
	if got := inSpace(t, ac, "recipes"); got != "bob! frank!" {
		t.Errorf("in it now: %q", got)
	}
	var lines []people.SpaceLogLine
	for _, l := range strings.Split(strings.TrimSpace(plaintest.FileText(t, ac.StatePath(people.SpacesLogName))), "\n") {
		var line people.SpaceLogLine
		if err := json.Unmarshal([]byte(l), &line); err != nil {
			t.Fatalf("%q: %v", l, err)
		}
		if line.Space == "recipes" { // not the groups' spaces the fixture wrote
			lines = append(lines, line)
		}
	}
	kitchen := "Kitchen"
	want := []people.SpaceLogLine{
		{At: "2026-12-03T10:00:00Z", By: "frank", Space: "recipes", Added: []string{"@design:writes"}, Removed: []string{"nobody:maybe"}, Changed: []string{"bob:owns"}},
		{At: "2026-12-03T10:00:00Z", By: "bob", Space: "recipes", Title: &kitchen},
	}
	if b1, b2 := mustJSON(t, lines), mustJSON(t, want); b1 != b2 {
		t.Errorf("the log:\n%s\nwant\n%s", b1, b2)
	}
	// A space that has no file is made by its first list.
	if err := ac.SetSpaceMembers("", "garden", []people.SpaceEntry{{Who: "everyone", Role: people.SpaceWrites}}); err != nil {
		t.Fatal(err)
	}
	if got := inSpace(t, ac, "garden"); got != "alice bob dana frank vera" || !slices.Equal(ac.SpaceNames(), []string{"design", "dev", "garden", "old", "ops", "product", "recipes"}) {
		t.Errorf("garden: %q, the spaces %v", got, ac.SpaceNames())
	}
}

// What a list is never written with: an entry that is none or names one
// twice, a name no space can have; and a file that can't be read is left for a hand to fix.
func TestASpacesListIsRefused(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "broken", "members = alice\nwho = bob\n")
	for _, c := range []struct {
		name    string
		entries []people.SpaceEntry
		want    string
	}{
		{"x", []people.SpaceEntry{{Who: "everyone", Role: people.SpaceOwns}}, "isn't an entry"},
		{"x", []people.SpaceEntry{{Who: "Bob", Role: people.SpaceWrites}}, "isn't an entry"},
		{"x", []people.SpaceEntry{{Who: "bob", Role: 0}}, "isn't an entry"},
		{"x", []people.SpaceEntry{{Who: "@everyone", Role: people.SpaceWrites}}, "isn't an entry"},
		{"x", []people.SpaceEntry{{Who: "bob, frank", Role: people.SpaceWrites}}, "isn't an entry"},
		{"x", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}, {Who: "bob", Role: people.SpaceOwns}}, "twice"},
		{"private", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, "can't be a space's name"},
		{"everyone", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, "can't be a space's name"},
		{"shared", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, "can't be a space's name"},
		{"~bob", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, "can't be a space's name"},
		{"broken", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, "can't be read"},
	} {
		if err := ac.SetSpaceMembers("dana", c.name, c.entries); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %v: %v", c.name, c.entries, err)
		}
	}
	if pagedisk.Exists(ac.StatePath(people.SpaceFilesDir, "x")) || plaintest.FileText(t, ac.StatePath(people.SpaceFilesDir, "broken")) != "members = alice\nwho = bob\n" ||
		strings.Contains(plaintest.FileText(t, ac.StatePath(people.SpacesLogName)), `"space":"x"`) || strings.Contains(plaintest.FileText(t, ac.StatePath(people.SpacesLogName)), `"space":"broken"`) {
		t.Error("a refused list was written")
	}
}

// The words that stand for a place or an entry are no made space's name:
// a folder of such a name is no one's, whatever a file of that name says
// (.zone/spaces/main is the main space's), and so is a task list of a group
// of such a name.
func TestNoFolderOfAKeptWordIsASpace(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	for _, name := range []string{"main", "everyone", "admins", "private"} {
		writeSpace(t, ac, name, "members = everyone\n")
		if p := ac.PlaceOf("spaces/" + name + "/x"); ac.Sees(p, AsUser("alice")) || p.ForMembers() {
			t.Errorf("spaces/%s/ is %+v", name, p)
		}
		if ac.Sees(ac.OwnerPlace(taskmodel.SpaceOwner(name)), AsUser("alice")) {
			t.Errorf("@%s's lists are seen", name)
		}
	}
	if names := ac.SpaceNames(); slices.ContainsFunc(names, func(n string) bool { return n == "main" || n == "everyone" }) {
		t.Errorf("the spaces: %v", names)
	}
}

// The doors built on member answer from the lists: which made spaces an
// asker is in comes from the lookups (a space no group is named after, too),
// and a task list of a space by name is that space's.
func TestTheSpacesOfAnAskerComeFromTheLists(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "recipes", "members = frank, @design:owns\n")
	writeSpace(t, ac, "handbook", "members = everyone\n")
	writeSpace(t, ac, "board", "members = admins:owns, @old\n")
	for user, want := range map[string]string{
		"alice": "dev handbook ops product", "bob": "design handbook product recipes", "frank": "handbook recipes",
		"dana": "board handbook", "carol": "", "erin": "", "vera": "handbook ops", "visitor": "", "zonewiki": "",
	} {
		if got := strings.Join(ac.SpacesFor(spaceAskers()[user]), " "); got != want {
			t.Errorf("%s is in %q, want %q", user, got, want)
		}
	}
	if got := strings.Join(ac.PlaceSeers(SpacePlace("recipes")), " "); got != "bob frank" {
		t.Errorf("recipes' people: %q", got)
	}
	l := tasksyntax.ListInfo{Name: "dinners", Owner: taskmodel.SpaceOwner("recipes")}
	if !ac.CanSeeList(AsUser("frank"), l) || ac.CanSeeList(AsUser("alice"), l) || !slices.Equal(ac.ListMembers(l), []string{"bob", "frank"}) {
		t.Error("recipes' list is not its people's")
	}
	if got := ac.WhoSees(SpacePlace("recipes")); got != "bob and frank see" {
		t.Errorf("in words: %q", got)
	}
	// Zonewiki itself reads the task files of every space and every group.
	if got := ac.everyTaskSpace(); !slices.Equal(got, []string{"board", "design", "dev", "handbook", "old", "ops", "product", "recipes"}) {
		t.Errorf("Zonewiki reads %v", got)
	}
}

// A made space's everyone is every user of the wiki: on a public wiki a
// visitor reads the main place, never a made space everyone is in.
func TestAVisitorIsInNoMadeSpace(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	ac.Cfg.Public = store.PublicEdit
	writeSpace(t, ac, "handbook", "members = everyone\n")
	writePages(t, ac, "handbook/rules", "main/plans")
	visitor := AsUser(store.Visitor)
	if !ac.CanSee(visitor, "main/plans") || ac.CanSee(visitor, "handbook/rules") || ac.CanWrite(visitor, "handbook/rules") {
		t.Error("a visitor in a made space everyone is in")
	}
	if !ac.CanSee(AsUser("frank"), "handbook/rules") {
		t.Error("a user isn't in it")
	}
}

// What a connection was given less is applied to a made space by its name,
// before its list is read: given only some spaces, it is in those its user
// is in, whichever entry takes the user in.
func TestAConnectionGivenLessIsInLessOfTheSpaces(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "recipes", "members = alice:owns\n")
	writeSpace(t, ac, "handbook", "members = everyone\n")
	alice := AsUser("alice")
	for _, c := range []struct {
		user Asker
		want string
	}{
		{alice, "dev handbook ops product recipes"},
		{alice.WithSpaces([]string{"main", "recipes"}), "recipes"},
		{alice.WithSpaces([]string{"main", "handbook", "dev"}), "dev handbook"},
		{alice.WithSpaces([]string{"main", "design"}), ""}, // a space she isn't in: a limit only takes away
		{alice.WithSpaces([]string{"main"}), ""},
		{Asker{Name: "alice", NoPrivate: true, ReadOnly: true}, "dev handbook ops product recipes"},
	} {
		if got := strings.Join(ac.SpacesFor(c.user), " "); got != c.want {
			t.Errorf("%+v: %q, want %q", c.user, got, c.want)
		}
	}
	if m := ac.Member(SpacePlace("recipes"), alice.WithSpaces([]string{"main", "recipes"})); !m.Owns() {
		t.Error("given the space, she owns it still")
	}
}

// Within, between the lists: every entry of the one is covered by one of
// the other's, whatever the roles; a made space's everyone covers every
// user and their groups but not everyone's place, which has visitors in
// it; admins covers an admin.
func TestWithinBetweenMemberLists(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	for name, members := range map[string]string{
		"all": "everyone", "staff": "admins", "pair": "alice, bob:owns", "devs": "@dev:owns", "prod": "@product",
		"aliceonly": "alice:owns", "danaonly": "dana", "mixed": "@dev, admins", "nofile": "",
	} {
		if members != "" {
			writeSpace(t, ac, name, "members = "+members+"\n")
		}
	}
	sp := func(n string) place.Place { return SpacePlace(n) }
	for _, c := range []struct {
		p, q place.Place
		want bool
	}{
		{sp("devs"), sp("prod"), true}, {sp("prod"), sp("devs"), false},
		{sp("devs"), sp("all"), true}, {sp("staff"), sp("all"), true}, {sp("pair"), sp("all"), true},
		{place.Everyone(), sp("all"), false}, {sp("all"), place.Everyone(), true},
		{sp("danaonly"), sp("staff"), true}, {sp("aliceonly"), sp("staff"), false}, {sp("staff"), sp("danaonly"), false},
		{sp("aliceonly"), sp("pair"), true}, {sp("pair"), sp("aliceonly"), false},
		{sp("aliceonly"), sp("devs"), true}, {sp("mixed"), sp("all"), true}, {sp("mixed"), sp("devs"), false},
		{place.Place{Kind: place.OfUser, Name: "alice"}, sp("devs"), true}, {place.Place{Kind: place.OfUser, Name: "dana"}, sp("staff"), true}, {place.Place{Kind: place.OfUser, Name: "bob"}, sp("devs"), false},
		{sp("nofile"), sp("all"), false}, {sp("all"), sp("nofile"), false}, {sp("nofile"), sp("nofile"), true}, {sp("nofile"), place.Everyone(), true},
	} {
		if got := ac.Within(c.p, c.q); got != c.want {
			t.Errorf("%+v within %+v: %v, want %v", c.p, c.q, got, c.want)
		}
	}
}

func mustTime(t *testing.T, s string) (at time.Time) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// writePages: pages "# P" at these slugs.
func writePages(t *testing.T, ac *Access, slugs ...string) {
	t.Helper()
	for _, s := range slugs {
		writeTestPage(t, ac, s+".md")
	}
}

// A space's title stands beside other text (the Spaces menu, a crumb, a
// mail): one with a control character (C1's too) or a character that turns
// the text's direction is refused where it is set; a zero-width joiner,
// part of an emoji, is kept. One written into its file before still loads.
func TestASpacesTitleTurnsNoText(t *testing.T) {
	t.Parallel()
	for _, r := range []rune{0x1b, 0x7f, 0x80, 0x9b, 0x9f, 0x61c, 0x200e, 0x200f, 0x202a, 0x202e, 0x2066, 0x2069} {
		if !people.SpaceTitleBad("Team" + string(r) + "x") {
			t.Errorf("%U: a space's title", r)
		}
	}
	if family := "Family 👩‍👩‍👧"; people.SpaceTitleBad(family) {
		t.Errorf("%q is refused", family)
	}
	ac := spacesWiki(t)
	writeSpace(t, ac, "recipes", "title = Re‮cipes\nmembers = bob:owns\n")
	if sp, ok := ac.Space("recipes"); !ok || sp.Title != "Re‮cipes" || sp.Broken != "" {
		t.Fatalf("read: %+v", sp)
	}
	if err := ac.SetSpaceTitle("bob", "recipes", "Kit⁧chen", nil); err == nil {
		t.Error("the title is set")
	}
	if text := plaintest.FileText(t, ac.StatePath(people.SpaceFilesDir, "recipes")); !strings.Contains(text, "title = Re‮cipes\n") {
		t.Errorf("the file: %q", text)
	}
}

// A book's key changes with every kind of change to the spaces' files, a
// made space's and a private one's, and comes back to an earlier book's
// only where the files are again as they were; a look with nothing
// changed keeps it.
func TestTheSpaceBooksKeyChangesWithEveryFile(t *testing.T) {
	ac := spacesWiki(t)
	seen := map[string]string{}
	step := func(what string, change func()) {
		t.Helper()
		change()
		k := ac.Settings().Spaces().Key()
		if was, ok := seen[k]; ok {
			t.Errorf("after %s the key is that after %s", what, was)
		}
		seen[k] = what
	}
	path := ac.StatePath(people.SpaceFilesDir, "~alice", "journal")
	step("the start", func() {})
	step("a made space's file", func() { writeSpace(t, ac, "recipes", "members = alice\n") })
	step("its members", func() { writeSpace(t, ac, "recipes", "members = alice, bob\n") })
	step("its title", func() { writeSpace(t, ac, "recipes", "title = Recipes\nmembers = alice, bob\n") })
	titled := ac.Settings().Spaces().Key()
	step("a private space's file", func() { writeSpace(t, ac, "~alice/journal", "title = Journal\n") })
	step("the private one's title", func() { writeSpace(t, ac, "~alice/journal", "title = My journal\n") })
	step("its mode", func() {
		st, _ := os.Stat(path)
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(path, st.ModTime(), st.ModTime())
		ac.TakeSpacesNow()
	})
	gone := ac.Settings().Spaces().Key()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	ac.TakeSpacesNow()
	if k := ac.Settings().Spaces().Key(); k == gone || k != titled {
		t.Errorf("without the private space's file the key is %q, not that before it", k)
	}
	before := ac.Settings().Spaces().Key()
	ac.TakeSpacesNow()
	if after := ac.Settings().Spaces().Key(); after != before {
		t.Errorf("a look with nothing changed changed the key: %q, %q", before, after)
	}
}

// Who writes in a space is asked of its list, as who is in it: one it
// takes in to read alone writes nothing there, one it takes in to write or
// to own writes, and the account's role caps what the list says (a viewer
// who owns writes nothing).
func TestWhoWritesInASpaceIsAskedOfItsList(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "x", "members = frank:owns, alice:reads, bob:writes, vera:owns\n")
	p := SpacePlace("x")
	for who, want := range map[string]bool{"alice": false, "bob": true, "frank": true, "vera": false, "dana": false} {
		if got := ac.Writes(p, AsUser(who)); got != want {
			t.Errorf("%s writes in x: %v, want %v", who, got, want)
		}
	}
	if !ac.Sees(p, AsUser("alice")) {
		t.Error("alice, who reads x, doesn't see it")
	}
	// Why not: the place's for who reads there, the account's for a viewer,
	// the connection's for one that only reads, each as one function says.
	for who, want := range map[string]said.Said{
		"alice": MsgSpaceReadsOnly.With("x"), "vera": MsgReadOnly.With(),
	} {
		if got := ac.WriteRefused(AsUser(who), p); got.String() != want.String() {
			t.Errorf("%s is told %q, want %q", who, got, want)
		}
	}
	if got := ac.WriteRefused(Asker{Name: "bob", ReadOnly: true}, p); got.String() != MsgReadOnlyConnection.With().String() {
		t.Errorf("bob's connection that only reads is told %q", got)
	}
}

// SpaceFileNow: a file that is no regular one, or that can't be read as a
// space's, is an error, never the space it was; one that can be is read as
// it is on the disk.
func TestSpaceFileNowRefusesWhatItCantRead(t *testing.T) {
	ac := spacesWiki(t)
	dir := ac.StatePath(people.SpaceFilesDir)
	whole := filepath.Join(t.TempDir(), "whole")
	for _, c := range []struct {
		name string
		put  func(path string) error
		said string
	}{
		{"a link", func(path string) error {
			return errors.Join(os.WriteFile(whole, []byte("title = Shed\nended = yes\n"), 0o600), os.Symlink(whole, path))
		}, "is no regular file"},
		{"a folder", func(path string) error { return os.Mkdir(path, 0o700) }, "is no regular file"},
		{"broken", func(path string) error { return os.WriteFile(path, []byte("ended = perhaps\n"), 0o600) }, "can't be read"},
		{"whole", func(path string) error { return os.WriteFile(path, []byte("title = Shed\nended = yes\n"), 0o600) }, ""},
	} {
		for _, user := range []string{"", "alice"} {
			file := "shed"
			if user != "" {
				file = "~alice/shed"
			}
			path := filepath.Join(dir, file)
			if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.RemoveAll(path), c.put(path)); err != nil {
				t.Fatal(err)
			}
			sp, err := ac.SpaceFileNow(file, user, "shed")
			if c.said == "" && (err != nil || !sp.Ended || sp.Title != "Shed") || c.said != "" && (err == nil || !strings.Contains(err.Error(), c.said)) {
				t.Errorf("%s, %s: %+v, %v", c.name, file, sp, err)
			}
		}
	}
}

// A private space's file is read in its user's own folder alone: a link in
// its place, which the book doesn't follow and a removal refuses, is an
// error though it leads to a real one, and so is no folder.
func TestSpaceFileNowFollowsNoLinkToAUsersFolder(t *testing.T) {
	ac := spacesWiki(t)
	user, away := ac.StatePath(people.SpaceFilesDir, "~alice"), filepath.Join(t.TempDir(), "away")
	if err := errors.Join(os.RemoveAll(user), os.Mkdir(away, 0o700), os.WriteFile(filepath.Join(away, "shed"), []byte("title = Shed\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.SpaceFileNow("~alice/shed", "alice", "shed"); !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), people.SpaceFileName("~alice/shed")) {
		t.Errorf("no folder: %v", err)
	}
	if err := os.Symlink(away, user); err != nil {
		t.Fatal(err)
	}
	if sp, err := ac.SpaceFileNow("~alice/shed", "alice", "shed"); err == nil || !strings.Contains(err.Error(), "~alice is a link or a file") {
		t.Errorf("a link: %+v, %v", sp, err)
	}
}

// What lies at a personal space's file, asked before a deletion for good
// (SpaceFileRemovable) and taken away by it (RemoveHeldSpaceFile): a file or
// a link goes with its lock, durably; nothing there is nothing to do, and no
// folder is made for it. A folder, and whatever can't be told, taken away or
// synced is an error, never "gone".
func TestAPersonalSpacesFileIsRemovedOrSaidToStay(t *testing.T) {
	home := func(user string) string { return filepath.Join(user, "home") }
	write := func(user string) error { return os.WriteFile(home(user), []byte("titel = x\n"), 0o600) }
	mode := func(of func(user string) string, mode os.FileMode) func(user string) error {
		return func(user string) error { return errors.Join(write(user), os.Chmod(of(user), mode)) }
	}
	self := func(user string) string { return user }
	for name, c := range map[string]struct {
		put             func(user string) error // user: .zone/spaces/~alice, an empty folder
		modes           bool                    // needs a folder's mode to hold
		asked, removing string                  // the errors; "" none
	}{
		"no folder":        {os.Remove, false, "", ""},
		"no file":          {func(string) error { return nil }, false, "", ""},
		"a file":           {write, false, "", ""},
		"a link":           {func(user string) error { return os.Symlink("nowhere", home(user)) }, false, "", ""},
		"a folder":         {func(user string) error { return os.MkdirAll(filepath.Join(home(user), "in"), 0o700) }, false, "home is a folder", "not empty"},
		"user a file":      {func(user string) error { return errors.Join(os.Remove(user), os.WriteFile(user, nil, 0o600)) }, false, "~alice is a link or a file", "~alice is a link or a file"},
		"user a link":      {func(user string) error { return errors.Join(os.Remove(user), os.Symlink(t.TempDir(), user)) }, false, "~alice is a link or a file", "~alice is a link or a file"},
		"user a dead link": {func(user string) error { return errors.Join(os.Remove(user), os.Symlink("nowhere", user)) }, false, "~alice is a link or a file", "~alice is a link or a file"},
		"files away":       {func(user string) error { return os.Rename(filepath.Dir(user), filepath.Dir(user)+".away") }, false, "can't be looked at", "can't be looked at"},
		"files closed":     {mode(filepath.Dir, 0), true, "permission denied", "permission denied"},
		"user closed":      {mode(self, 0), true, "permission denied", "permission denied"},
		"user read-only":   {mode(self, 0o500), true, "", "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			if c.modes && !modetest.FolderModeHolds(t) {
				t.Skip("this process passes a folder's mode")
			}
			ac := spacesWiki(t)
			user := ac.StatePath(people.SpaceFilesDir, "~alice")
			lock := filepath.Join(user, ".home.lock")
			if err := errors.Join(os.RemoveAll(user), os.Mkdir(user, 0o700)); err != nil {
				t.Fatal(err)
			}
			if name != "no folder" && !strings.HasPrefix(name, "user a ") {
				if err := os.WriteFile(lock, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() { _, _ = os.Chmod(filepath.Dir(user), 0o700), os.Chmod(user, 0o700) })
			if err := c.put(user); err != nil {
				t.Fatal(err)
			}
			said := func(err error, want string) bool {
				return (err == nil) == (want == "") && (err == nil || strings.Contains(err.Error(), want))
			}
			if err := ac.SpaceFileRemovable("~alice/home"); !said(err, c.asked) {
				t.Errorf("asked: %v, want %q", err, c.asked)
			}
			if err := ac.RemoveHeldSpaceFile(nil, "~alice/home"); !said(err, c.removing) {
				t.Errorf("removed: %v, want %q", err, c.removing)
			}
			if c.removing != "" {
				return
			}
			for _, path := range []string{home(user), lock} {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%s is still there: %v", path, err)
				}
			}
			if _, err := os.Lstat(user); (name == "no folder") != errors.Is(err, os.ErrNotExist) {
				t.Errorf("the user's folder: %v", err)
			}
		})
	}
	ac := spacesWiki(t)
	user := ac.StatePath(people.SpaceFilesDir, "~alice")
	if err := errors.Join(os.MkdirAll(user, 0o700), write(user)); err != nil {
		t.Fatal(err)
	}
	was, unsynced := atomicfile.SyncFile, errors.New("not synced")
	defer func() { atomicfile.SyncFile = was }()
	atomicfile.SyncFile = func(*os.File) error { return unsynced }
	if err := ac.RemoveHeldSpaceFile(nil, "~alice/home"); !errors.Is(err, unsynced) {
		t.Errorf("a removal that can't be synced: %v", err)
	}
}

// A lock stands for what is private, so no shared space, the main one
// neither, is given a title with one; a title that has one already stays
// through a save that leaves it alone, and its members change as ever.
func TestASharedSpacesTitleTakesNoLock(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "recipes", "title = \U0001F512 Recipes\nmembers = bob:owns\n")
	writeSpace(t, ac, "main", "title = Handbook\nmembers = everyone\n")
	for _, name := range []string{"recipes", "main"} {
		was := plaintest.FileText(t, ac.StatePath(people.SpaceFilesDir, name))
		if err := ac.SetSpaceTitle("bob", name, "Kitchen \U0001F513", nil); err == nil || err.Error() != MsgSpaceTitleLock.With().String() {
			t.Errorf("%s given a lock: %v", name, err)
		}
		if text := plaintest.FileText(t, ac.StatePath(people.SpaceFilesDir, name)); text != was {
			t.Errorf("%s written: %q", name, text)
		}
	}
	if err := ac.SetSpaceTitle("bob", "recipes", " \U0001F512 Recipes ", nil); err != nil {
		t.Errorf("its title left alone: %v", err)
	}
	if err := ac.SetSpaceMembers("bob", "recipes", []people.SpaceEntry{{Who: "bob", Role: people.SpaceOwns}, {Who: "frank", Role: people.SpaceWrites}}); err != nil {
		t.Errorf("its members: %v", err)
	}
	if sp, _ := ac.Space("recipes"); sp.Title != "\U0001F512 Recipes" || len(sp.Entries) != 2 {
		t.Errorf("now: %+v", sp)
	}
	if err := ac.SetSpaceTitle("bob", "recipes", "Recipes", nil); err != nil {
		t.Errorf("without the lock: %v", err)
	}
}

// An edit of a space's file that gives an error writes nothing, neither
// the file, changed already or not there yet, nor its line in the log, and
// its error is the answer.
func TestASpaceEditsErrorWritesNothing(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	why := errors.New("not now")
	read := func(name string) string {
		b, err := os.ReadFile(ac.StatePath(name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return string(b)
	}
	log := read(people.SpacesLogName)
	for _, name := range []string{"dev", "attic"} {
		was := read(people.SpaceFilesDir + "/" + name)
		err := ac.ChangeSpaceFile("bob", name, func(f *settingsfile.File, _ people.Space, _ *people.SpaceLogLine) error {
			f.Set("", "title", "Half")
			return why
		})
		if err != why || read(people.SpaceFilesDir+"/"+name) != was || read(people.SpacesLogName) != log {
			t.Errorf("%s: answered %v, the file %q", name, err, read(people.SpaceFilesDir+"/"+name))
		}
	}
}

// What lies at a space's file's name and can't be read is never taken for
// a file that isn't there: no edit is asked, a link to nowhere's neither,
// and the answer says why, not where the wiki lies on the host.
func TestASpaceFileThatCantBeReadIsNotMissing(t *testing.T) {
	t.Parallel()
	for what, c := range map[string]struct {
		put func(t *testing.T, path string) error
		why string
	}{
		"a link to nowhere": {func(t *testing.T, path string) error { return os.Symlink(filepath.Join(t.TempDir(), "away"), path) }, people.MsgSpaceNoFile},
		"a folder":          {func(_ *testing.T, path string) error { return os.Mkdir(path, 0o700) }, people.MsgSpaceNoFile},
		"not readable": {func(t *testing.T, path string) error {
			err := os.WriteFile(path, nil, 0o600)
			modetest.Unreadable(t, path)
			return err
		}, "permission denied"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			ac := spacesWiki(t)
			path := ac.StatePath(people.SpaceFilesDir, "attic")
			mustDo(t, c.put(t, path))
			asked := false
			err := ac.ChangeSpaceFile("bob", "attic", func(*settingsfile.File, people.Space, *people.SpaceLogLine) error {
				asked = true
				return nil
			})
			want := refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName("attic"), c.why)
			if asked || err == nil || err.Error() != want.Error() {
				t.Errorf("edit asked %v, answered %v", asked, err)
			}
		})
	}
}

// A space's file that turns unreadable between the two reads of a change
// is refused with why, never where the wiki lies on the host, and is left
// as it was; so is a private space's.
func TestASpaceFileUnreadableBetweenTwoReadsNamesNoPath(t *testing.T) {
	t.Parallel()
	for file, read := range map[string]func(path string) people.Space{
		"attic":          func(path string) people.Space { return people.ReadSpace(path, "attic") },
		"~alice/journal": func(path string) people.Space { return people.ReadPrivateSpace(path, "alice", "journal") },
	} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			ac := spacesWiki(t)
			writeSpace(t, ac, file, "title = Was\n")
			asked := false
			err := ac.WriteSpaceFile(file, func(path string) people.Space {
				modetest.Unreadable(t, path)
				return read(path)
			}, func(*settingsfile.File, people.Space) error { asked = true; return nil }, nil)
			want := refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName(file), "permission denied")
			if asked || err == nil || err.Error() != want.Error() {
				t.Errorf("edit asked %v, answered %v", asked, err)
			}
		})
	}
}
