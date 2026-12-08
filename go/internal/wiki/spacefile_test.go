package wiki

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// spacesWiki: membersWiki (alice in dev and ops, so in product; bob in
// design, so in product; carol in dev, disabled; dana an admin in no
// group; vera a viewer in ops), with erin, who waits for approval and is in
// dev, and frank, an editor in no group; each group's space as the
// fixtures write it (@<group>:writes).
func spacesWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := membersWiki(t)
	s := wk.Settings()
	s.Users["erin"] = &User{Name: "erin", Groups: []string{"dev"}, Disabled: true, Pending: true}
	s.Users["frank"] = &User{Name: "frank"}
	s.JoinGroups()
	return wk
}

// writeSpace: the space name's file is text, written past Zonewiki and
// taken up as a running Zonewiki takes it up between requests.
func writeSpace(t *testing.T, wk *Wiki, name, text string) {
	t.Helper()
	p := wk.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.takeSpacesNow()
}

// stderrOf: what f writes on standard error, Zonewiki's log among it.
// It swaps os.Stderr, the process's: never from a test that runs in parallel,
// or the log of another test races with the swap.
func stderrOf(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}

// spaceAskers: who asks, by a name for the tables.
func spaceAskers() map[string]Asker {
	return map[string]Asker{
		"alice": AsUser("alice"), "bob": AsUser("bob"), "carol": AsUser("carol"), "dana": AsUser("dana"),
		"vera": AsUser("vera"), "erin": AsUser("erin"), "frank": AsUser("frank"), "visitor": AsUser(Visitor),
		"zonewiki": {}, "stranger": AsUser("stranger"),
	}
}

// inSpace: who of spaceAskers is in the space name, A–Z, each with "!" when
// as its owner.
func inSpace(t *testing.T, wk *Wiki, name string) string {
	t.Helper()
	var out []string
	for who, user := range spaceAskers() {
		switch m := wk.member(spacePlace(name), user); {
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
	wk := spacesWiki(t)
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
		writeSpace(t, wk, "x", "members = "+c.members+"\n")
		if got := inSpace(t, wk, "x"); got != c.want {
			t.Errorf("members = %s: %q, want %q", c.members, got, c.want)
		}
	}
	// Each layer holds alone: an entry of the role reads takes in a reader,
	// one who writes through another entry writes (a made space's everyone
	// is held in package people: TestAMadeSpacesEveryoneIsTheUsers).
	if people.MembershipAs(people.SpaceReads) != people.AsReader {
		t.Error("reads is no way of being in a space")
	}
	l := people.ListOf(Space{Entries: []SpaceEntry{{Who: "frank", Role: people.SpaceReads}, {Who: "bob", Role: people.SpaceReads}, {Who: "@product", Role: people.SpaceWrites}, {Who: "everyone", Role: people.SpaceReads}}})
	for who, want := range map[string]SpaceRole{"frank": people.SpaceReads, "bob": people.SpaceWrites, "vera": people.SpaceReads} {
		if r := l.RoleIn(wk.Settings(), who); r != want {
			t.Errorf("%s's role in the list: %v, want %v", who, r, want)
		}
	}
	// A group's space as the fixtures write it is the group's people.
	if got := inSpace(t, wk, "ops"); got != "alice vera" {
		t.Errorf("ops: %q", got)
	}
}

// Who writes in a space is asked of its list, as who is in it: one it
// takes in to read alone writes nothing there, one it takes in to write or
// to own writes, and the account's role caps what the list says (a viewer
// who owns writes nothing).
func TestWhoWritesInASpaceIsAskedOfItsList(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "x", "members = frank:owns, alice:reads, bob:writes, vera:owns\n")
	p := spacePlace("x")
	for who, want := range map[string]bool{"alice": false, "bob": true, "frank": true, "vera": false, "dana": false} {
		if got := wk.Writes(p, AsUser(who)); got != want {
			t.Errorf("%s writes in x: %v, want %v", who, got, want)
		}
	}
	if !wk.Sees(p, AsUser("alice")) {
		t.Error("alice, who reads x, doesn't see it")
	}
	// Why not: the place's for who reads there, the account's for a viewer,
	// the connection's for one that only reads, each as one function says.
	for who, want := range map[string]said{
		"alice": msgSpaceReadsOnly.With("x"), "vera": MsgReadOnly.With(),
	} {
		if got := wk.WriteRefused(AsUser(who), p); got.String() != want.String() {
			t.Errorf("%s is told %q, want %q", who, got, want)
		}
	}
	if got := wk.WriteRefused(Asker{Name: "bob", ReadOnly: true}, p); got.String() != MsgReadOnlyConnection.With().String() {
		t.Errorf("bob's connection that only reads is told %q", got)
	}
}

// A task of a space is given to who writes there: one who reads it alone
// is refused, and a task given to them counts as no one's; a list's view
// says who writes in its space (WritersSaid), as its readers still see it.
func TestATaskIsGivenToWhoWritesInItsSpace(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "x", "members = frank:owns, alice:reads, bob:writes\n")
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:reads, alice:writes, frank:writes\n")
	owner, label := taskmodel.SpaceOwner("x"), wk.SpaceLabel(spacePlace("x"))
	for who, gone := range map[string]bool{"alice": true, "bob": false, "frank": false, "dana": true} {
		if got := wk.AssigneeGone(&Task{Owner: owner, List: "todo", Assignee: who}); got != gone {
			t.Errorf("a task of x given to %s counts as no one's: %v, want %v", who, got, gone)
		}
	}
	for who, want := range map[string]string{
		"alice": msgTaskAssigneeReads.With("alice", label, "todo").String(),
		"dana":  msgTaskAssigneeNotInGroup.With("dana", label, "todo").String(),
		"bob":   "",
	} {
		task := &Task{Owner: owner, List: "todo"}
		err := wk.applyAssignee(AsUser("frank"), task, JSONObj{"assignee": json.RawMessage(`"` + who + `"`)})
		if got := fmt.Sprint(err); want == "" && err != nil || want != "" && got != want {
			t.Errorf("giving a task of x to %s: %v, want %q", who, err, want)
		}
	}
	l := ListInfo{Name: "todo", Owner: owner}
	if got := wk.ListMembers(l); !slices.Equal(got, []string{"alice", "bob", "frank"}) {
		t.Errorf("x's list is seen by %v", got)
	}
	// The main space alike; who writes in each, as the browser is told:
	// by the smaller set, readers in x, writers in the main space.
	main := ListInfo{Name: "todo", Owner: Owner("")}
	if got := fmt.Sprint(wk.WritersSaid(AsUser("frank"))); got != "map[main:{[alice frank] false} x:{[alice] true}]" {
		t.Errorf("who writes, by space: %s", got)
	}
	if !wk.AssigneeGone(&Task{Owner: main.Owner, List: "todo", Assignee: "bob"}) || wk.AssigneeGone(&Task{Owner: main.Owner, List: "todo", Assignee: "alice"}) {
		t.Error("a task of the main space given to bob, who reads it alone, is his")
	}
}

// Who the closed default leaves out: a folder in spaces/ with no file is
// no one's, a file that can't be read leaves its whole space no one's, an
// entry that can't be read is left out alone, the others counting; each is said in the log, and
// nothing stops.
func TestWhatCantBeReadIsNoOnes(t *testing.T) {
	wk := spacesWiki(t)
	writeTestPage(t, wk, "spaces/nofile/x.md")
	if got := inSpace(t, wk, "nofile"); got != "" || wk.CanSee(AsUser("dana"), "spaces/nofile/x") {
		t.Errorf("a folder with no file: %q", got)
	}
	if !slices.Contains(wk.StraySpaces(), "spaces/nofile") {
		t.Errorf("not named at start: %v", wk.StraySpaces())
	}
	for _, text := range []string{
		"members = alice\nowner = bob\n", // a key Zonewiki doesn't know
		"members = alice\nmembers = bob\n",
		"[user alice]\nmembers = alice\n",
		"members = alice\narchived = maybe\n",
		"members alice\n",
	} {
		log := stderrOf(t, func() { writeSpace(t, wk, "broken", text) })
		if got := inSpace(t, wk, "broken"); got != "" {
			t.Errorf("%q: %q in it", text, got)
		}
		if sp, ok := wk.Space("broken"); !ok || sp.Broken == "" || len(sp.Entries) != 0 {
			t.Errorf("%q: %+v", text, sp)
		}
		if !strings.Contains(log, ".zone/spaces/broken can't be read") || !strings.Contains(log, "no one's") {
			t.Errorf("%q: the log says %q", text, log)
		}
	}
	log := stderrOf(t, func() {
		writeSpace(t, wk, "some", "members = frank, bob:maybe, everyone:owns, @everyone, @admins, alice : owns, vera:reads\n")
	})
	if got := inSpace(t, wk, "some"); got != "frank vera" {
		t.Errorf("the entries that can be read: %q", got)
	}
	sp, _ := wk.Space("some")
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
	wk := spacesWiki(t)
	writeSpace(t, wk, "recipes", "# Our recipes\ntitle = Recipes\nmembers = bob, frank:owns, nobody:maybe\narchived = no\nlisted = yes\n")
	sp, ok := wk.Space("recipes")
	if !ok || sp.Title != "Recipes" || !sp.Listed || sp.Archived || sp.Ended || len(sp.Entries) != 2 {
		t.Fatalf("read: %+v", sp)
	}
	clock(t, wk, mustTime(t, "2026-12-03T10:00:00Z"))
	err := wk.SetSpaceMembers("frank", "recipes", []SpaceEntry{{Who: "frank", Role: people.SpaceOwns}, {Who: "@design", Role: people.SpaceWrites}, {Who: "bob", Role: people.SpaceOwns}})
	if err != nil {
		t.Fatal(err)
	}
	if err := wk.SetSpaceTitle("bob", "recipes", "Kitchen"); err != nil {
		t.Fatal(err)
	}
	text := fileText(t, wk.StatePath(people.SpaceFilesDir, "recipes"))
	if want := "# Our recipes\ntitle = Kitchen\nmembers = frank:owns, @design:writes, bob:owns\narchived = no\nlisted = yes\n"; text != want {
		t.Errorf("the file:\n%s\nwant\n%s", text, want)
	}
	if st, _ := os.Stat(wk.StatePath(people.SpaceFilesDir, "recipes")); st.Mode().Perm() != 0o600 {
		t.Errorf("its mode %o", st.Mode().Perm())
	}
	// Taken up at once: the next request sees it.
	if got := inSpace(t, wk, "recipes"); got != "bob! frank!" {
		t.Errorf("in it now: %q", got)
	}
	var lines []spaceLogLine
	for _, l := range strings.Split(strings.TrimSpace(fileText(t, wk.StatePath(people.SpacesLogName))), "\n") {
		var line spaceLogLine
		if err := json.Unmarshal([]byte(l), &line); err != nil {
			t.Fatalf("%q: %v", l, err)
		}
		if line.Space == "recipes" { // not the groups' spaces the fixture wrote
			lines = append(lines, line)
		}
	}
	kitchen := "Kitchen"
	want := []spaceLogLine{
		{At: "2026-12-03T10:00:00Z", By: "frank", Space: "recipes", Added: []string{"@design:writes"}, Removed: []string{"nobody:maybe"}, Changed: []string{"bob:owns"}},
		{At: "2026-12-03T10:00:00Z", By: "bob", Space: "recipes", Title: &kitchen},
	}
	if b1, b2 := mustJSON(t, lines), mustJSON(t, want); b1 != b2 {
		t.Errorf("the log:\n%s\nwant\n%s", b1, b2)
	}
	// A space that has no file is made by its first list.
	if err := wk.SetSpaceMembers("", "garden", []SpaceEntry{{Who: "everyone", Role: people.SpaceWrites}}); err != nil {
		t.Fatal(err)
	}
	if got := inSpace(t, wk, "garden"); got != "alice bob dana frank vera" || !slices.Equal(wk.SpaceNames(), []string{"design", "dev", "garden", "old", "ops", "product", "recipes"}) {
		t.Errorf("garden: %q, the spaces %v", got, wk.SpaceNames())
	}
}

// What a list is never written with: an entry that is none or names one
// twice, a name no space can have; and a file that can't be read is left for a hand to fix.
func TestASpacesListIsRefused(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "broken", "members = alice\nwho = bob\n")
	for _, c := range []struct {
		name    string
		entries []SpaceEntry
		want    string
	}{
		{"x", []SpaceEntry{{Who: "everyone", Role: people.SpaceOwns}}, "isn't an entry"},
		{"x", []SpaceEntry{{Who: "Bob", Role: people.SpaceWrites}}, "isn't an entry"},
		{"x", []SpaceEntry{{Who: "bob", Role: 0}}, "isn't an entry"},
		{"x", []SpaceEntry{{Who: "@everyone", Role: people.SpaceWrites}}, "isn't an entry"},
		{"x", []SpaceEntry{{Who: "bob, frank", Role: people.SpaceWrites}}, "isn't an entry"},
		{"x", []SpaceEntry{{Who: "bob", Role: people.SpaceWrites}, {Who: "bob", Role: people.SpaceOwns}}, "twice"},
		{"private", []SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, "can't be a space's name"},
		{"everyone", []SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, "can't be a space's name"},
		{"shared", []SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, "can't be a space's name"},
		{"~bob", []SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, "can't be a space's name"},
		{"broken", []SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, "can't be read"},
	} {
		if err := wk.SetSpaceMembers("dana", c.name, c.entries); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %v: %v", c.name, c.entries, err)
		}
	}
	if Exists(wk.StatePath(people.SpaceFilesDir, "x")) || fileText(t, wk.StatePath(people.SpaceFilesDir, "broken")) != "members = alice\nwho = bob\n" ||
		strings.Contains(fileText(t, wk.StatePath(people.SpacesLogName)), `"space":"x"`) || strings.Contains(fileText(t, wk.StatePath(people.SpacesLogName)), `"space":"broken"`) {
		t.Error("a refused list was written")
	}
}

// The words that stand for a place or an entry are no made space's name:
// a folder of such a name is no one's, whatever a file of that name says
// (.zone/spaces/main is the main space's), and so is a task list of a group
// of such a name.
func TestNoFolderOfAKeptWordIsASpace(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	for _, name := range []string{"main", "everyone", "admins", "private"} {
		writeSpace(t, wk, name, "members = everyone\n")
		if p := wk.PlaceOf("spaces/" + name + "/x"); wk.Sees(p, AsUser("alice")) || p.ForMembers() {
			t.Errorf("spaces/%s/ is %+v", name, p)
		}
		if wk.Sees(wk.OwnerPlace(taskmodel.SpaceOwner(name)), AsUser("alice")) {
			t.Errorf("@%s's lists are seen", name)
		}
	}
	if names := wk.SpaceNames(); slices.ContainsFunc(names, func(n string) bool { return n == "main" || n == "everyone" }) {
		t.Errorf("the spaces: %v", names)
	}
}

// The doors built on member answer from the lists: which made spaces an
// asker is in comes from the lookups (a space no group is named after, too),
// and a task list of a space by name is that space's.
func TestTheSpacesOfAnAskerComeFromTheLists(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "recipes", "members = frank, @design:owns\n")
	writeSpace(t, wk, "handbook", "members = everyone\n")
	writeSpace(t, wk, "board", "members = admins:owns, @old\n")
	for user, want := range map[string]string{
		"alice": "dev handbook ops product", "bob": "design handbook product recipes", "frank": "handbook recipes",
		"dana": "board handbook", "carol": "", "erin": "", "vera": "handbook ops", "visitor": "", "zonewiki": "",
	} {
		if got := strings.Join(wk.SpacesFor(spaceAskers()[user]), " "); got != want {
			t.Errorf("%s is in %q, want %q", user, got, want)
		}
	}
	if got := strings.Join(wk.PlaceSeers(spacePlace("recipes")), " "); got != "bob frank" {
		t.Errorf("recipes' people: %q", got)
	}
	l := ListInfo{Name: "dinners", Owner: taskmodel.SpaceOwner("recipes")}
	if !wk.CanSeeList(AsUser("frank"), l) || wk.CanSeeList(AsUser("alice"), l) || !slices.Equal(wk.ListMembers(l), []string{"bob", "frank"}) {
		t.Error("recipes' list is not its people's")
	}
	if got := wk.WhoSees(spacePlace("recipes")); got != "bob and frank see" {
		t.Errorf("in words: %q", got)
	}
	// Zonewiki itself reads the task files of every space and every group.
	if got := wk.taskSpaces(AsUser("\x00everyone")); !slices.Equal(got, []string{"board", "design", "dev", "handbook", "old", "ops", "product", "recipes"}) {
		t.Errorf("Zonewiki reads %v", got)
	}
}

// A made space's everyone is every user of the wiki: on a public wiki a
// visitor reads the main place, never a made space everyone is in.
func TestAVisitorIsInNoMadeSpace(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	wk.Cfg.Public = PublicEdit
	writeSpace(t, wk, "handbook", "members = everyone\n")
	writePages(t, wk, "spaces/handbook/rules", "plans")
	visitor := AsUser(Visitor)
	if !wk.CanSee(visitor, "plans") || wk.CanSee(visitor, "spaces/handbook/rules") || wk.CanWrite(visitor, "spaces/handbook/rules") {
		t.Error("a visitor in a made space everyone is in")
	}
	if !wk.CanSee(AsUser("frank"), "spaces/handbook/rules") {
		t.Error("a user isn't in it")
	}
}

// What a connection was given less is applied to a made space by its name,
// before its list is read: given only some spaces, it is in those its user
// is in, whichever entry takes the user in.
func TestAConnectionGivenLessIsInLessOfTheSpaces(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "recipes", "members = alice:owns\n")
	writeSpace(t, wk, "handbook", "members = everyone\n")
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
		if got := strings.Join(wk.SpacesFor(c.user), " "); got != c.want {
			t.Errorf("%+v: %q, want %q", c.user, got, c.want)
		}
	}
	if m := wk.member(spacePlace("recipes"), alice.WithSpaces([]string{"main", "recipes"})); !m.Owns() {
		t.Error("given the space, she owns it still")
	}
}

// Within, between the lists: every entry of the one is covered by one of
// the other's, whatever the roles; a made space's everyone covers every
// user and their groups but not everyone's place, which has visitors in
// it; admins covers an admin.
func TestWithinBetweenMemberLists(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	for name, members := range map[string]string{
		"all": "everyone", "staff": "admins", "pair": "alice, bob:owns", "devs": "@dev:owns", "prod": "@product",
		"aliceonly": "alice:owns", "danaonly": "dana", "mixed": "@dev, admins", "nofile": "",
	} {
		if members != "" {
			writeSpace(t, wk, name, "members = "+members+"\n")
		}
	}
	sp := func(n string) Place { return spacePlace(n) }
	for _, c := range []struct {
		p, q Place
		want bool
	}{
		{sp("devs"), sp("prod"), true}, {sp("prod"), sp("devs"), false},
		{sp("devs"), sp("all"), true}, {sp("staff"), sp("all"), true}, {sp("pair"), sp("all"), true},
		{place.Everyone(), sp("all"), false}, {sp("all"), place.Everyone(), true},
		{sp("danaonly"), sp("staff"), true}, {sp("aliceonly"), sp("staff"), false}, {sp("staff"), sp("danaonly"), false},
		{sp("aliceonly"), sp("pair"), true}, {sp("pair"), sp("aliceonly"), false},
		{sp("aliceonly"), sp("devs"), true}, {sp("mixed"), sp("all"), true}, {sp("mixed"), sp("devs"), false},
		{Place{Kind: place.OfUser, Name: "alice"}, sp("devs"), true}, {Place{Kind: place.OfUser, Name: "dana"}, sp("staff"), true}, {Place{Kind: place.OfUser, Name: "bob"}, sp("devs"), false},
		{sp("nofile"), sp("all"), false}, {sp("all"), sp("nofile"), false}, {sp("nofile"), sp("nofile"), true}, {sp("nofile"), place.Everyone(), true},
	} {
		if got := wk.Within(c.p, c.q); got != c.want {
			t.Errorf("%+v within %+v: %v, want %v", c.p, c.q, got, c.want)
		}
	}
}

// A changed space's file is taken up at the next look of a request,
// between requests, without the settings file read again: a settings file
// with an error meanwhile keeps the settings from before and holds no
// space's change back.
func TestASpacesFileIsTakenUpBetweenRequests(t *testing.T) {
	t.Parallel()
	wk, path := configWiki(t, "[user frank]\npassword = "+people.HashPassword("pw")+"\n")
	p := wk.StatePath(people.SpaceFilesDir, "recipes")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte("members = frank\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if wk.Sees(spacePlace("recipes"), AsUser("frank")) {
		t.Fatal("taken up before a look")
	}
	if err := os.WriteFile(path, []byte("not a setting\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := wk.Settings()
	wk.BeginRequest()
	wk.ReloadSettings()
	if wk.Settings() != before || wk.Sees(spacePlace("recipes"), AsUser("frank")) {
		t.Error("a change in effect while a request runs")
	}
	wk.EndRequest()
	if !wk.Sees(spacePlace("recipes"), AsUser("frank")) || wk.SettingsError() == "" || wk.Settings().Users["frank"] == nil {
		t.Errorf("after the request: frank in it %v, the settings' error %q", wk.Sees(spacePlace("recipes"), AsUser("frank")), wk.SettingsError())
	}
	if !wk.Settings().SameFile(before) {
		t.Error("the settings file was read again")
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
func writePages(t *testing.T, wk *Wiki, slugs ...string) {
	t.Helper()
	for _, s := range slugs {
		writeTestPage(t, wk, s+".md")
	}
}

// A space's file says listed = yes or no, absent no; any other value
// makes it a file that can't be read, so never listed; the main space is
// never listed, whatever its file says.
func TestTheListedKeyIsRead(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, text   string
		listed, read bool
	}{
		{"recipes", "members = bob:owns\nlisted = yes\n", true, true},
		{"recipes", "members = bob:owns\nlisted = no\n", false, true},
		{"recipes", "members = bob:owns\n", false, true},
		{"recipes", "members = bob:owns\nlisted = often\n", false, false},
		{place.MainSpaceFile, "members = everyone\nlisted = yes\n", false, true},
	} {
		sp := people.ParseSpace(c.name, c.text)
		if sp.Listed != c.listed || (sp.Broken == "") != c.read {
			t.Errorf("%s %q: listed %v, broken %q", c.name, c.text, sp.Listed, sp.Broken)
		}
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
	wk := spacesWiki(t)
	writeSpace(t, wk, "recipes", "title = Re‮cipes\nmembers = bob:owns\n")
	if sp, ok := wk.Space("recipes"); !ok || sp.Title != "Re‮cipes" || sp.Broken != "" {
		t.Fatalf("read: %+v", sp)
	}
	if err := wk.SetSpaceTitle("bob", "recipes", "Kit⁧chen"); err == nil {
		t.Error("the title is set")
	}
	if text := fileText(t, wk.StatePath(people.SpaceFilesDir, "recipes")); !strings.Contains(text, "title = Re‮cipes\n") {
		t.Errorf("the file: %q", text)
	}
}

// A book's key changes with every kind of change to the spaces' files, a
// made space's and a private one's, and comes back to an earlier book's
// only where the files are again as they were; a look with nothing
// changed keeps it.
func TestTheSpaceBooksKeyChangesWithEveryFile(t *testing.T) {
	wk := spacesWiki(t)
	seen := map[string]string{}
	step := func(what string, change func()) {
		t.Helper()
		change()
		k := wk.Settings().Spaces().Key()
		if was, ok := seen[k]; ok {
			t.Errorf("after %s the key is that after %s", what, was)
		}
		seen[k] = what
	}
	path := wk.StatePath(people.SpaceFilesDir, "~alice", "journal")
	step("the start", func() {})
	step("a made space's file", func() { writeSpace(t, wk, "recipes", "members = alice\n") })
	step("its members", func() { writeSpace(t, wk, "recipes", "members = alice, bob\n") })
	step("its title", func() { writeSpace(t, wk, "recipes", "title = Recipes\nmembers = alice, bob\n") })
	titled := wk.Settings().Spaces().Key()
	step("a private space's file", func() { writeSpace(t, wk, "~alice/journal", "title = Journal\n") })
	step("the private one's title", func() { writeSpace(t, wk, "~alice/journal", "title = My journal\n") })
	step("its mode", func() {
		st, _ := os.Stat(path)
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(path, st.ModTime(), st.ModTime())
		wk.takeSpacesNow()
	})
	gone := wk.Settings().Spaces().Key()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	wk.takeSpacesNow()
	if k := wk.Settings().Spaces().Key(); k == gone || k != titled {
		t.Errorf("without the private space's file the key is %q, not that before it", k)
	}
	before := wk.Settings().Spaces().Key()
	wk.takeSpacesNow()
	if after := wk.Settings().Spaces().Key(); after != before {
		t.Errorf("a look with nothing changed changed the key: %q, %q", before, after)
	}
}

// A book's key costs as much with a thousand private spaces' files as with
// none: it is made once, with the book.
func TestTheSpaceBooksKeyCostsAlikeForAnyNumber(t *testing.T) {
	dir := t.TempDir()
	for i := range 200 {
		p := filepath.Join(dir, fmt.Sprintf("~u%d", i), "journal")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("title = Journal\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b := people.LoadSpaceBook(dir, nil)
	if n := testing.AllocsPerRun(10, func() { _ = b.Key() }); n != 0 {
		t.Errorf("a key costs %v allocations", n)
	}
}
