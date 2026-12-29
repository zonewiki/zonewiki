package people

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"zonewiki/internal/asker"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// peopleRolesSettings: settings with users of every kind and a space book
// read from a folder of spaces' files, for the membership and role
// answers. alice is an admin; bob an editor in dev (and so in all, which
// includes dev); carol a viewer in ops; dan disabled in dev; fay waiting
// for approval in dev; eve an editor in no group; desk a shared editor;
// kiosk a shared viewer. The spaces: the main space (everyone reads, @dev
// writes, the admins own), dev (@dev owns, eve reads, carol writes), ops
// (@all and the admins write), old (ended), arch (archived), open
// (everyone reads), empty (no members), broken (a file that can't be
// read), sub (@dev, alice reads), odd (entries that can't be read), and
// alice's private spaces journal and bad (one that can't be read).
func peopleRolesSettings(t *testing.T) (*Settings, string) {
	t.Helper()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + HashPassword("p") + "\n" + more
	}
	text := user("alice", "role = admin\n") + user("bob", "groups = dev\n") + user("carol", "role = viewer\ngroups = ops\n") +
		user("dan", "disabled = yes\ngroups = dev\n") + user("eve", "") + user("fay", "pending = yes\ngroups = dev\n") +
		user("desk", "shared = yes\n") + user("kiosk", "role = viewer\nshared = yes\n") +
		"[group all]\nincludes = dev\n"
	s, err := LoadSettings(mustParseConfig(t, text))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	peopleRolesWrite(t, dir, map[string]string{
		"main":           "members = everyone:reads, @dev, admins:owns\n",
		"dev":            "members = @dev:owns, eve:reads, carol\n",
		"ops":            "members = @all, admins\n",
		"old":            "members = bob:owns, eve\nended = yes\n",
		"arch":           "members = bob:owns, eve\narchived = yes\n",
		"open":           "members = everyone:reads\n",
		"empty":          "title = Empty\n",
		"broken":         "members = bob\nlisted = often\n",
		"sub":            "members = @dev, alice:reads\n",
		"odd":            "members = bob, no_one:rules, everyone:owns\n",
		"erased":         "ended = erased\nmembers = bob:owns, everyone\ntitle = Secret\nlisted = yes\n",
		"~alice/journal": "title = Journal\n",
		"~alice/shut":    "title = Shut\nended = yes\n",
		"~alice/bad":     "  \n",                             // empty, as a cut-off write leaves it
		"~alice/home":    "title = Diary\nended = perhaps\n", // no word an ended knows: it isn't read
		"~bob/home":      "title = Bob's\nnonsense = 1\n",
		"~eve/home":      "\n",
	})
	return s.WithSpaceBook(LoadSpaceBook(dir, nil)), dir
}

// peopleRolesWrite: each file of files, by its path in dir.
func peopleRolesWrite(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func spaceOf(name string) place.Place { return place.Place{Kind: place.OfSpace, Name: name} }
func userOf(name string) place.Place  { return place.Place{Kind: place.OfUser, Name: name} }

// What a membership lets one do: be in a place, own it, write in it.
func TestWhatAMembershipLets(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		m                Membership
		in, owns, writes bool
	}{
		{NotIn, false, false, false},
		{AsReader, true, false, false},
		{AsEndedOwner, false, false, false},
		{AsMember, true, false, true},
		{AsOwner, true, true, true},
		{asArchivedOwner, true, true, false},
	} {
		if c.m.In() != c.in || c.m.Owns() != c.owns || c.m.Writes() != c.writes {
			t.Errorf("%d: in %v owns %v writes %v", c.m, c.m.In(), c.m.Owns(), c.m.Writes())
		}
	}
	for r, want := range map[SpaceRole]Membership{0: NotIn, SpaceReads: AsReader, SpaceWrites: AsMember, SpaceOwns: AsOwner, 9: NotIn} {
		if got := MembershipAs(r); got != want {
			t.Errorf("MembershipAs(%d): %d, want %d", r, got, want)
		}
	}
}

// Who is in each place, and as what: by name, by a group (and a group
// made of it), by everyone and the admins; never a disabled user or one
// waiting for approval; in an ended or archived space no one writes.
func TestMembershipIn(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	for _, c := range []struct {
		p    place.Place
		name string
		want Membership
	}{
		{spaceOf("dev"), "bob", AsOwner},    // @dev:owns
		{spaceOf("dev"), "carol", AsMember}, // by name, writes
		{spaceOf("dev"), "eve", AsReader},   // reads
		{spaceOf("dev"), "alice", NotIn},    // an admin the list doesn't name
		{spaceOf("dev"), "dan", NotIn},      // in dev, disabled
		{spaceOf("dev"), "fay", NotIn},      // in dev, waiting for approval
		{spaceOf("dev"), "stranger", NotIn},
		{spaceOf("dev"), "_visitor", NotIn},
		{spaceOf("ops"), "bob", AsMember},   // in all by way of dev
		{spaceOf("ops"), "alice", AsMember}, // the admins
		{spaceOf("ops"), "carol", NotIn},    // in the group ops, which the list doesn't name
		{spaceOf("open"), "eve", AsReader},  // a made space's everyone: every user
		{spaceOf("open"), "_visitor", NotIn},
		{spaceOf("old"), "bob", AsEndedOwner}, // closed: its owner may reopen it, and is not in it
		{spaceOf("old"), "eve", NotIn},        // who read in it is as anyone outside it
		{spaceOf("old"), "alice", NotIn},
		{spaceOf("arch"), "bob", asArchivedOwner}, // archived: its owner manages it, writes nothing
		{spaceOf("arch"), "eve", AsReader},
		{spaceOf("arch"), "carol", NotIn},
		{spaceOf("broken"), "bob", NotIn}, // a file that can't be read is no one's
		{spaceOf("nosuch"), "alice", NotIn},
		{spaceOf("odd"), "bob", AsMember}, // what it can't read takes in no one
		{spaceOf("odd"), "eve", NotIn},
		{place.Everyone(), "_visitor", AsReader}, // the main space's everyone: whoever asks
		{place.Everyone(), "carol", AsReader},
		{place.Everyone(), "bob", AsMember},
		{place.Everyone(), "alice", AsOwner},
		{place.Everyone(), "dan", NotIn}, // disabled
		{userOf("alice"), "alice", AsOwner},
		{userOf("alice"), "bob", NotIn},
		{place.Place{Kind: place.OfGuide}, "eve", AsReader},   // every user reads the guide
		{place.Place{Kind: place.OfGuide}, "alice", AsMember}, // the admins write it
		{place.Place{Kind: place.OfGuide}, "stranger", NotIn},
		{place.Place{Kind: place.OfGuide}, "dan", NotIn},
		{place.Place{}, "alice", NotIn},
	} {
		list, ok := s.MembersIn(c.p)
		if !ok {
			t.Fatalf("%+v: no member list", c.p)
		}
		if got := list.MembershipIn(s, c.name, false); got != c.want {
			t.Errorf("%s in %+v: %d, want %d", c.name, c.p, got, c.want)
		}
		if got, want := list.UserIn(s, c.name), c.want.In() && s.Users[c.name] != nil; got != want {
			t.Errorf("%s in %+v: UserIn %v", c.name, c.p, got)
		}
	}
	dev, _ := s.MembersIn(spaceOf("dev"))
	if got := dev.MembershipIn(s, "bob", true); got != AsReader {
		t.Errorf("an owner asked as one who reads alone: %d", got)
	}
	if _, ok := s.MembersIn(place.PlaceOfTask("t1", taskmodel.SharedOwner())); ok {
		t.Error("a task's files have a member list of their own")
	}
	if l, ok := (*Settings)(nil).MembersIn(place.Everyone()); !ok || l.RoleIn(&Settings{}, "alice") != 0 {
		t.Error("without settings the main space has someone in it")
	}
}

// RoleIn: the best role an entry gives, by name, group or word.
func TestRoleIn(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	dev, _ := s.MembersIn(spaceOf("dev"))
	for name, want := range map[string]SpaceRole{"bob": SpaceOwns, "carol": SpaceWrites, "eve": SpaceReads, "alice": 0, "dan": 0, "zed": 0} {
		if got := dev.RoleIn(s, name); got != want {
			t.Errorf("%s in dev: %v, want %v", name, got, want)
		}
	}
	sub, _ := s.MembersIn(spaceOf("sub"))
	if sub.RoleIn(s, "alice") != SpaceReads || sub.RoleIn(s, "bob") != SpaceWrites || sub.RoleIn(s, "carol") != 0 {
		t.Error("sub's roles")
	}
}

// A list's entries as the file names them, and the words they are told
// by; the main space's everyone is anyone, a made space's every user.
func TestAListsEntries(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	main, _ := s.MembersIn(place.Everyone())
	var words []string
	for _, e := range main.Entries() {
		words = append(words, e.Word()+":"+e.Role().String())
	}
	if !slices.Equal(words, []string{"everyone:reads", "@dev:writes", "admins:owns"}) || !main.Entries()[0].Anyone() || main.Entries()[1].Anyone() {
		t.Errorf("the main space's entries: %v", words)
	}
	open, _ := s.MembersIn(spaceOf("open"))
	if e := open.Entries()[0]; e.Anyone() || e.Word() != "everyone" {
		t.Errorf("a made space's everyone: %s", e.Fact())
	}
	dev, _ := s.MembersIn(spaceOf("dev"))
	if e := dev.Entries()[1]; e.Word() != "eve" || e.Fact() != `2:"eve":1` {
		t.Errorf("a user's entry: %s %s", e.Word(), e.Fact())
	}
	old, _ := s.MembersIn(spaceOf("old"))
	arch, _ := s.MembersIn(spaceOf("arch"))
	if !old.Closed() || old.Archived() || !arch.Archived() || arch.Closed() || dev.Closed() || dev.Archived() {
		t.Error("closed and archived")
	}
}

// Which places are closed, keep no tasks, are read by no one, or are a
// private space that is gone: each with a place that is not.
func TestClosedAndGonePlaces(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	for _, c := range []struct {
		p                          place.Place
		closed, tasks, noOne, gone bool
	}{
		{spaceOf("old"), true, true, false, false},
		{spaceOf("broken"), false, true, true, false},
		{spaceOf("dev"), false, false, false, false},
		{spaceOf("empty"), false, false, true, false},
		{spaceOf("nosuch"), false, false, true, false},
		{place.Everyone(), false, false, false, false},
		{userOf("alice"), false, false, false, false},
		{journal, false, false, false, false},
		{spaceOf("erased"), true, true, true, false},
		{place.Place{Kind: place.OfUser, Name: "alice", Space: "bad"}, false, false, false, true},
		{place.Place{Kind: place.OfUser, Name: "alice", Space: "shut"}, false, false, false, true},
		{place.Place{Kind: place.OfUser, Name: "alice", Space: "nosuch"}, false, false, false, true},
		{place.PlaceOfTask("t1", taskmodel.SharedOwner()), false, false, false, false},
	} {
		if s.ClosedIn(c.p) != c.closed || s.TasksClosed(c.p) != c.tasks || s.ReadByNoOne(c.p) != c.noOne || s.SpaceGoneIn(c.p) != c.gone {
			t.Errorf("%+v: closed %v tasks closed %v read by no one %v gone %v", c.p,
				s.ClosedIn(c.p), s.TasksClosed(c.p), s.ReadByNoOne(c.p), s.SpaceGoneIn(c.p))
		}
	}
	if (*Settings)(nil).TasksClosed(spaceOf("old")) {
		t.Error("without settings a space's tasks are closed")
	}
}

// A move from p to q takes the page from no one where q's list takes in
// everyone p's does: an entry is covered by itself, a group by one made of
// it, a user by a group they are in, by everyone, or as an admin by the
// admins.
func TestWithinIn(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	for _, c := range []struct {
		name string
		p, q place.Place
		want bool
	}{
		{"dev into the main space, where anyone reads", spaceOf("dev"), place.Everyone(), true},
		{"the main space into dev", place.Everyone(), spaceOf("dev"), false},
		{"inside dev", spaceOf("dev"), spaceOf("dev"), true},
		{"inside ops", spaceOf("ops"), spaceOf("ops"), true},
		{"sub into ops: @dev in @all, alice an admin", spaceOf("sub"), spaceOf("ops"), true},
		{"dev into ops: eve is neither", spaceOf("dev"), spaceOf("ops"), false},
		{"dev into open: every user", spaceOf("dev"), spaceOf("open"), true},
		{"the main space into open: a visitor is no user", place.Everyone(), spaceOf("open"), false},
		{"bob's into dev, his group's", userOf("bob"), spaceOf("dev"), true},
		{"alice's into dev", userOf("alice"), spaceOf("dev"), false},
		{"alice's into sub, which names her", userOf("alice"), spaceOf("sub"), true},
		{"eve's into sub", userOf("eve"), spaceOf("sub"), false},
		{"alice's into ops, as an admin", userOf("alice"), spaceOf("ops"), true},
		{"empty into dev: no one to cover", spaceOf("empty"), spaceOf("dev"), false},
		{"a task's files into dev", place.PlaceOfTask("t1", taskmodel.SharedOwner()), spaceOf("dev"), false},
	} {
		if got := s.WithinIn(c.p, c.q); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// The people of a place: who is in it, who writes, who owns; a disabled
// user never.
func TestThePeopleOfAPlace(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	dev, _ := s.MembersIn(spaceOf("dev"))
	got := s.People().Place(spaceOf("dev"), dev)
	if !slices.Equal(got.In(), []string{"bob", "carol", "eve"}) || !slices.Equal(got.Writers(), []string{"bob", "carol"}) ||
		!slices.Equal(got.Owners(), []string{"bob"}) {
		t.Errorf("dev's people: %v %v %v", got.In(), got.Writers(), got.Owners())
	}
	if again := s.People().Place(spaceOf("dev"), dev); !slices.Equal(again.In(), got.In()) {
		t.Error("the people kept differ")
	}
	if kept := s.People(); s.People() != kept {
		t.Error("the people of the same settings are worked out again")
	}
	// Asked as themselves: the users who can sign in, those the questions
	// take in; never a disabled user, whatever is asked.
	of := PeopleWhere(s, func(a asker.Asker) bool { return a.Name != "eve" }, func(a asker.Asker) bool { return a.Name == "bob" || a.Name == "dan" })
	if !slices.Equal(of.In(), []string{"alice", "bob", "carol", "desk", "kiosk"}) || !slices.Equal(of.Writers(), []string{"bob"}) || of.Owners() != nil {
		t.Errorf("PeopleWhere: %v %v %v", of.In(), of.Writers(), of.Owners())
	}
}

// Membership of groups: by a user's section or a group made of it, never
// for a disabled user; the groups there are, and who is in each.
func TestMemberOfAndGroups(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	for _, c := range []struct {
		user, group string
		want        bool
	}{
		{"bob", "dev", true},
		{"bob", "all", true}, // all includes dev
		{"bob", "ops", false},
		{"carol", "ops", true},
		{"carol", "all", false},
		{"dan", "dev", false}, // disabled
		{"fay", "dev", false}, // waiting for approval
		{"zed", "dev", false},
	} {
		if got := s.MemberOf(c.user, c.group); got != c.want {
			t.Errorf("%s in %s: %v", c.user, c.group, got)
		}
	}
	if !slices.Equal(s.Groups(), []string{"all", "dev", "ops"}) || !slices.Equal(s.GroupMembers("dev"), []string{"bob"}) ||
		!slices.Equal(s.GroupMembers("all"), []string{"bob"}) || len(s.GroupMembers("nope")) != 0 {
		t.Errorf("groups %v, dev's %v", s.Groups(), s.GroupMembers("dev"))
	}
	if !s.isGroup("dev") || !s.isGroup("all") || s.isGroup("nope") {
		t.Error("isGroup")
	}
	named := &Settings{Includes: map[string][]string{"x": {"y"}}}
	if !named.isGroup("y") || !named.isGroup("x") || named.isGroup("z") {
		t.Error("a group named only as included is no group")
	}
	if !s.groupIn("dev", "all") || s.groupIn("all", "dev") || s.groupIn("dev", "dev") {
		t.Error("groupIn")
	}
}

// Admins: who has the role and isn't disabled; a change that leaves a wiki
// that had one without any is refused, any other is not.
func TestAdminsAreKept(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	if !s.IsAdmin("alice") || s.IsAdmin("eve") || s.IsAdmin("zed") || !s.HasAdmin() {
		t.Error("alice is the admin")
	}
	disabled := &Settings{Users: map[string]*User{"alice": {Name: "alice", Role: RoleAdmin, Disabled: true}, "eve": {Name: "eve", Role: RoleEditor}}}
	none := &Settings{Users: map[string]*User{"eve": {Name: "eve", Role: RoleEditor}}}
	other := &Settings{Users: map[string]*User{"eve": {Name: "eve", Role: RoleAdmin}}}
	if disabled.IsAdmin("alice") || disabled.HasAdmin() || none.HasAdmin() || (&Settings{}).HasAdmin() {
		t.Error("a disabled admin, or none, is an admin")
	}
	for _, c := range []struct {
		name     string
		old, now *Settings
		refused  bool
	}{
		{"the last admin disabled", s, disabled, true},
		{"the last admin gone", s, none, true},
		{"another admin", s, other, false},
		{"the same", s, s, false},
		{"no admin before", none, none, false},
		{"the users gone", s, &Settings{}, false},
	} {
		if err := KeepsAdmin(c.old, c.now); (err != nil) != c.refused {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// Who can be told something, mailed which kinds, and what a shared account
// is: a viewer can be told and have the morning's mail, a shared viewer
// not; a disabled or waiting user nothing.
func TestWhoIsToldWhat(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	for _, c := range []struct {
		name         string
		told, shared bool
		viewerMail   bool
		mail         []string
	}{
		{"bob", true, false, false, MailKinds},
		{"carol", true, false, true, []string{"mentioned", "digest"}},
		{"desk", true, true, false, MailKinds},
		{"kiosk", true, true, true, nil},
		{"dan", false, false, false, nil},
		{"fay", false, false, false, nil},
		{"zed", false, false, false, nil},
	} {
		if s.CanBeTold(c.name) != c.told || s.SharedAccount(c.name) != c.shared || s.MayViewerDigest(c.name) != c.viewerMail ||
			!slices.Equal(s.MailChoices(c.name), c.mail) {
			t.Errorf("%s: told %v shared %v viewer's mail %v mail %v", c.name, s.CanBeTold(c.name), s.SharedAccount(c.name),
				s.MayViewerDigest(c.name), s.MailChoices(c.name))
		}
	}
	for role, want := range map[string]string{RoleAdmin: "an admin", RoleEditor: "an editor", RoleViewer: "a viewer"} {
		if got := WithArticle(role); got != want {
			t.Errorf("WithArticle(%s): %q", role, got)
		}
	}
}

// A change of the users or the groups moves people in or out of a space
// whose list names a group or the admins: bob leaves dev with the group;
// a change that moves no one is told as none.
func TestPeopleMoved(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	after := func(change func(u map[string]*User)) *Settings {
		users := map[string]*User{}
		for name, u := range s.Users {
			c := *u
			users[name] = &c
		}
		change(users)
		a := s.WithUsers(users)
		a.JoinGroups()
		return a
	}
	dev := s.Spaces().Space("dev").Space
	ops := s.Spaces().Space("ops").Space
	same := NewPeopleChange(s, after(func(map[string]*User) {}))
	if same.MovesAny(nil) || same.MovesAny(map[string]string{"dev": "dev"}) {
		t.Error("no change moves someone")
	}
	if in, left := PeopleMoved(same, dev, dev); in != nil || left != nil {
		t.Errorf("no change: came in %v, left %v", in, left)
	}
	gone := NewPeopleChange(s, after(func(u map[string]*User) { u["bob"].Groups = nil }))
	if !gone.MovesAny(nil) {
		t.Error("bob leaving dev moves no one")
	}
	if in, left := PeopleMoved(gone, dev, dev); in != nil || !slices.Equal(left, []string{"bob"}) {
		t.Errorf("bob out of dev: came in %v, left %v", in, left)
	}
	joined := NewPeopleChange(s, after(func(u map[string]*User) { u["eve"].Groups = []string{"dev"} }))
	if in, left := PeopleMoved(joined, ops, ops); !slices.Equal(in, []string{"eve"}) || left != nil {
		t.Errorf("eve into ops by way of dev: came in %v, left %v", in, left)
	}
	admin := NewPeopleChange(s, after(func(u map[string]*User) { u["eve"].Role = RoleAdmin }))
	if !admin.MovesAny(nil) {
		t.Error("a new admin moves no one")
	}
	if in, left := PeopleMoved(admin, ops, ops); !slices.Equal(in, []string{"eve"}) || left != nil {
		t.Errorf("eve made an admin, into ops: came in %v, left %v", in, left)
	}
	if in, left := PeopleMoved(admin, dev, dev); in != nil || left != nil {
		t.Errorf("dev names no admins: came in %v, left %v", in, left)
	}
}

// Names tells the places the settings have, their stores made or not:
// the main space, a made space (one that can't be read too), a user's
// private space and a user's folder, and any space spelled in the folder of
// a user there isn't (a removed one's); no other key, and nothing without
// settings or their spaces' files.
func TestSettingsNamesPlaces(t *testing.T) {
	s, _ := peopleRolesSettings(t)
	for key, want := range map[string]bool{
		"main": true, "dev": true, "broken": true, "~/alice/journal": true, "~/alice/shut": true, "erased": true, "~/alice": true, "~/bob": true,
		"client": false, "~/alice/home": false, "~/ghost": false, "~/ghost/journal": true, "~/ghost/a b": false, "~/ghost/a/b": false, "~/alice/nosuch": false, "~/": false, "": false,
	} {
		if got := s.Names(key); got != want {
			t.Errorf("%q: %v, want %v", key, got, want)
		}
	}
	if (*Settings)(nil).Names("main") || s.WithSpaceBook(nil).Names("dev") {
		t.Error("named without settings or their spaces' files")
	}
}

// namesUnlookedEntry: a spaces' folder's entry whose file can't be
// looked at (its Info fails as err says).
type namesUnlookedEntry struct {
	name string
	err  error
}

func (e namesUnlookedEntry) Name() string               { return e.name }
func (e namesUnlookedEntry) IsDir() bool                { return false }
func (e namesUnlookedEntry) Type() fs.FileMode          { return 0 }
func (e namesUnlookedEntry) Info() (fs.FileInfo, error) { return nil, e.err }

// A space whose file can't be looked at is named all the same (fail
// closed: a path in it is judged another place's, never landed raw);
// one whose file went away, or a name no space has, is not.
func TestSettingsNamesUnlookedSpace(t *testing.T) {
	s, _ := peopleRolesSettings(t)
	b := *s.Spaces()
	b.unread.spaces = map[string]string{}
	for _, e := range []namesUnlookedEntry{{"hush", fs.ErrPermission}, {"gone", fs.ErrNotExist}, {"Caps", fs.ErrPermission}} {
		if _, ok := b.spaceFileInfo(e, nil); ok {
			t.Errorf("%s: a space's file", e.name)
		}
	}
	u := s.WithSpaceBook(&b)
	if !u.Names("hush") || u.Names("gone") || u.Names("caps") || s.Names("hush") {
		t.Errorf("hush %v, gone %v, caps %v, before %v", u.Names("hush"), u.Names("gone"), u.Names("caps"), s.Names("hush"))
	}
}

// A place whose deletion for good is certain is seen by nobody: a private
// space and a home as no one's, a made space as a closed one, open though
// its file says it is; every other place as before, and so once it is over.
func TestAPlaceGoingIsSeenByNobody(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	going := map[place.Place]string{spaceOf("dev"): "1", userOf("alice"): "2", journal: "3"}
	now := s.WithSpaceBook(s.Spaces().WithGoing(going))
	for p := range going {
		was, _ := s.MembersIn(p)
		list, ok := now.MembersIn(p)
		who := map[bool]string{true: "eve", false: "alice"}[p.Kind == place.OfSpace]
		if !was.UserIn(s, who) || !ok || list.UserIn(now, who) || len(now.People().Listed(list).In()) > 0 {
			t.Errorf("%+v: %s in it before %v, now %v", p, who, was.UserIn(s, who), list.UserIn(now, who))
		}
		made := p.Kind == place.OfSpace
		if now.ClosedIn(p) != made || now.TasksClosed(p) != made || now.ReadByNoOne(p) == made || now.SpaceGoneIn(p) == made {
			t.Errorf("%+v: closed %v tasks closed %v read by no one %v gone %v", p, now.ClosedIn(p), now.TasksClosed(p), now.ReadByNoOne(p), now.SpaceGoneIn(p))
		}
	}
	if s.ClosedIn(spaceOf("dev")) || now.ClosedIn(spaceOf("open")) {
		t.Error("the settings before, or another space, changed")
	}
	if now.Spaces().PrivateSpace("alice", "journal") || now.Spaces().PrivateKept("alice", "journal") == nil {
		t.Error("journal is open, or its name forgotten")
	}
	if now.Spaces().stamp == s.Spaces().stamp || now.Spaces().WithGoing(map[place.Place]string{journal: "3", spaceOf("dev"): "1", userOf("alice"): "2"}) != now.Spaces() {
		t.Error("the stamp is the same, or the same places make another book")
	}
	if over := now.Spaces().WithGoing(nil); over.goes(journal) || over.stamp == now.Spaces().stamp {
		t.Error("still going once it is over")
	}
}
