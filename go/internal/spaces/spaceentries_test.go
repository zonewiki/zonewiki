package spaces

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// saveSettings: the settings file with edit made, saved as a command saves
// it (SaveConfig), and taken up.
func saveSettings(t *testing.T, wk *spacesTestWiki, edit func(f *settingsfile.File)) error {
	t.Helper()
	f, err := people.ReadConfigFile(wk.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	edit(f)
	err = wk.SaveConfig(f)
	wk.ReloadSettings()
	return err
}

// An entry that names no group counts for no one, and making a group of
// its name doesn't make it count: the entry is taken out first, so the
// group (and its maker) is in no space by its name alone. So for an entry
// that can't be read (@ops:reads) and for the main space's file.
func TestMakingAGroupTakesOutTheEntriesNamingIt(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, spacesEntriesUser("owner", "role = admin\n")+spacesEntriesUser("maker", ""))
	spacesWritePages(t, wk, layouttest.Space("board", "minutes"))
	spacesWriteSpace(t, wk, "board", "members = owner:owns, @ops:owns, nobody:reads\n")
	spacesWriteSpace(t, wk, "other", "members = @Ops : reads, owner:owns\n")
	spacesWriteSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns, @ops:owns\n")
	maker := access.AsUser("maker")
	if wk.CanSee(maker, layouttest.Space("board", "minutes")) {
		t.Fatal("maker in board at first")
	}
	if _, err := wk.MakeGroupOp(maker, "ops", ""); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if !wk.Settings().MemberOf("maker", "ops") {
		t.Fatal("maker isn't in the group he made")
	}
	if wk.CanSee(maker, layouttest.Space("board", "minutes")) {
		t.Errorf("maker made the group ops and is in board: %v", wk.SpacesFor(maker))
	}
	for name, want := range map[string]string{"board": "owner:owns, nobody:reads", "other": "owner:owns", place.MainSpaceFile: "everyone:writes, admins:owns"} {
		if got := spacesMembersOf(t, wk, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	log, _ := spacesReadFile(t, wk, wk.StatePath(people.SpacesLogName))
	if !strings.Contains(string(log), `"space":"board","removed":["@ops"]`) || !strings.Contains(string(log), `"by":"maker"`) {
		t.Errorf("the log: %s", log)
	}
	// A group of groups made by an admin, the same.
	spacesWriteSpace(t, wk, "board", "members = owner:owns, @all:writes\n")
	if err := wk.ChangeSettings("owner", func(f *settingsfile.File) error { SetIncludes(f, "all", []string{"ops"}); return nil }); err != nil {
		t.Fatal(err)
	}
	if got := spacesMembersOf(t, wk, "board"); got != "owner:owns" {
		t.Errorf("board after the group of groups: %q", got)
	}
}

// A rename carries the group's name in every list, with the role it had,
// the new name and then the old one's end each a line of the log, and moves nothing; the new name's entries
// left by hand are taken out first, so the renamed group's people get only
// what was the old name's.
func TestARenameCarriesTheGroupsEntries(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, spacesEntriesUser("owner", "groups = old\n")+spacesEntriesUser("member", "groups = old\n")+spacesEntriesUser("other", "")+
		"[group old]\nowners = owner\n")
	spacesWritePages(t, wk, layouttest.Space("team", "x"), layouttest.Space("lead", "y"), layouttest.Space("stale", "z"))
	spacesWriteSpace(t, wk, "team", "members = @old:writes, other:owns\n")
	spacesWriteSpace(t, wk, "lead", "members = @old:owns\n")
	spacesWriteSpace(t, wk, "stale", "members = @new:writes, other:owns\n")
	if _, err := wk.RenameGroupOp(access.AsUser("owner"), "old", "", "new"); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	for name, want := range map[string]string{"team": "@new:writes, other:owns", "lead": "@new:owns", "stale": "other:owns"} {
		if got := spacesMembersOf(t, wk, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	member := access.AsUser("member")
	if !wk.CanSee(member, layouttest.Space("team", "x")) || !wk.CanSee(member, layouttest.Space("lead", "y")) || wk.CanSee(member, layouttest.Space("stale", "z")) {
		t.Errorf("member after the rename: %v", wk.SpacesFor(member))
	}
	if !wk.Member(wk.PlaceOf(layouttest.Space("lead", "y")), member).Owns() {
		t.Error("the carried entry lost its role")
	}
	log, _ := spacesReadFile(t, wk, wk.StatePath(people.SpacesLogName))
	added, removed := strings.Index(string(log), `"space":"team","added":["@new:writes"]}`), strings.Index(string(log), `"space":"team","removed":["@old"]}`)
	if added < 0 || removed < added || strings.Contains(string(log), `"came_in"`) {
		t.Errorf("the log (no one came into a space by the rename): %s", log)
	}
	// A group made later as old has nothing of it.
	if _, err := wk.MakeGroupOp(access.AsUser("other"), "old", ""); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if wk.CanSee(access.AsUser("other"), layouttest.Space("lead", "y")) {
		t.Error("other's new group old reaches what was the renamed group's")
	}
}

// The names of the lists a tombstone keeps are no entries: a user's or a
// group's end or rename of the same name leaves them as they are.
func TestTheEntriesChangeLeavesATombstonesListNames(t *testing.T) {
	t.Parallel()
	text := "ended = erased\nlists = @old, bob, old\nmembers = bob, @old\n"
	for _, c := range []struct {
		change map[string]string
		want   string // the members left
	}{
		{map[string]string{"bob": "", "@old": "@new"}, "@old, @new:writes"},
		{map[string]string{"@old": ""}, "@new:writes"},
	} {
		got, err := rewrittenLines(text, c.change, &people.SpaceLogLine{})
		if want := "ended = erased\nlists = @old, bob, old\nmembers = " + c.want + "\n"; err != nil || got != want {
			t.Errorf("%q, %v; want %q", got, err, want)
		}
		text = got
	}
}

// A group's end takes its entries out of every list, the last entry that
// owns too: that space stays as it is for its other members, without an
// owner.
func TestAGroupsEndTakesOutItsEntries(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, spacesEntriesUser("owner", "groups = ops\n")+spacesEntriesUser("member", "")+"[group ops]\nowners = owner\n")
	spacesWritePages(t, wk, layouttest.Space("run", "x"))
	spacesWriteSpace(t, wk, "run", "members = @ops:owns, member:writes\n")
	if err := wk.RemoveGroupOp(access.AsUser("owner"), "ops", ""); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if got := spacesMembersOf(t, wk, "run"); got != "member:writes" {
		t.Errorf("run: %q", got)
	}
	if !wk.CanSee(access.AsUser("member"), layouttest.Space("run", "x")) || wk.CanSee(access.AsUser("owner"), layouttest.Space("run", "x")) {
		t.Error("the space's other member lost it, or the group's kept it")
	}
}

// A user removed has their entries taken out (the admin page's way, and a
// command's); a user added, and one approved after waiting for an admin,
// has every entry already naming them taken out first. A user called
// admins or everyone, made before those names were kept, never touches the
// words' entries.
func TestAUsersEntriesComeAndGoWithThem(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, spacesEntriesUser("owner", "role = admin\n")+spacesEntriesUser("member", "")+spacesEntriesUser("admins", "")+
		spacesEntriesUser("waiting", "disabled = yes\npending = yes\n"))
	spacesWritePages(t, wk, layouttest.Space("s", "x"))
	spacesWriteSpace(t, wk, "s", "members = owner:owns, member:writes, newcomer:writes, admins:writes, waiting:writes\n")
	if err := wk.ChangeSettings("owner", func(f *settingsfile.File) error { DropOwner(f, "member"); f.RemoveUser("member"); return nil }); err != nil {
		t.Fatal(err)
	}
	if got := spacesMembersOf(t, wk, "s"); got != "owner:owns, newcomer:writes, admins:writes, waiting:writes" {
		t.Errorf("after member's removal: %q", got)
	}
	if err := saveSettings(t, wk, func(f *settingsfile.File) { f.Set("newcomer", "password", people.HashPassword("z")) }); err != nil {
		t.Fatal(err)
	}
	if got := spacesMembersOf(t, wk, "s"); got != "owner:owns, admins:writes, waiting:writes" {
		t.Errorf("after newcomer was added: %q", got)
	}
	if wk.CanSee(access.AsUser("newcomer"), layouttest.Space("s", "x")) {
		t.Error("newcomer, new, is in s by the entry left of a name")
	}
	if err := saveSettings(t, wk, func(f *settingsfile.File) { SetUserDisabled(f, "waiting", false) }); err != nil {
		t.Fatal(err)
	}
	if got := spacesMembersOf(t, wk, "s"); got != "owner:owns, admins:writes" {
		t.Errorf("after waiting's approval: %q", got)
	}
	if err := saveSettings(t, wk, func(f *settingsfile.File) { f.RemoveUser("admins") }); err != nil {
		t.Fatal(err)
	}
	if got := spacesMembersOf(t, wk, "s"); got != "owner:owns, admins:writes" {
		t.Errorf("the user admins' removal touched the word: %q", got)
	}
}

// private, main, everyone, admins and shared are no group's name, by any door that
// makes one; everyone and admins no new user's. One made before stays.
func TestTheKeptNamesAreNoNewGroupsOrUsers(t *testing.T) {
	t.Parallel()
	wk, path := spacesConfig(t, spacesEntriesUser("owner", "role = admin\ngroups = dev\n")+"[group dev]\nowners = owner\n")
	owner := access.AsUser("owner")
	before, _ := spacesReadFile(t, wk, path)
	for _, name := range []string{"private", "main", "everyone", "admins", "shared", "Main", "@admins"} {
		if _, err := wk.MakeGroupOp(owner, name, ""); err == nil || !strings.Contains(err.Error(), "can't be a group's name") {
			t.Errorf("MakeGroupOp(%s): %v", name, err)
		}
		if _, err := wk.RenameGroupOp(owner, "dev", "", name); err == nil || !strings.Contains(err.Error(), "can't be a group's name") {
			t.Errorf("RenameGroupOp(dev, %s): %v", name, err)
		}
	}
	for _, g := range []string{"private", "main", "admins", "shared"} {
		if err := saveSettings(t, wk, func(f *settingsfile.File) { SetGroups(f, "owner", []string{"dev", g}) }); err == nil {
			t.Errorf("a command put owner in a new group %s", g)
		}
	}
	for _, u := range []string{"admins", "everyone"} {
		if err := saveSettings(t, wk, func(f *settingsfile.File) { f.Set(u, "password", people.HashPassword("x")) }); err == nil {
			t.Errorf("a command made the user %s", u)
		}
	}
	if now, _ := spacesReadFile(t, wk, path); string(now) != string(before) {
		t.Errorf("the settings changed:\n%s", now)
	}
}

// A space's file that can't be read as a space (an unknown key, a yes or
// no that is neither, a section) but can as lines has its entries naming a
// name made taken out all the same, the rest of it byte for byte: once the
// host mends the file, the new group's maker is in no space by its name
// alone. It is no one's meanwhile.
func TestAFileThatCantBeReadHasItsEntriesTakenOutToo(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, spacesEntriesUser("owner", "role = admin\n")+spacesEntriesUser("maker", ""))
	spacesWritePages(t, wk, layouttest.Space("board", "minutes"))
	broken := map[string]string{
		"board":   "members = @ops:owns, owner:owns\narchived = maybe\n",
		"unknown": "# kept\r\nmembers = owner:owns , @OPS:writes,,x : y\r\nwhat = @ops\r\n",
		"section": "\ufefftitle = Ops, @ops\n[user x]\nMembers = @ops : owns\n",
	}
	for name, text := range broken {
		spacesWriteSpace(t, wk, name, text)
	}
	maker := access.AsUser("maker")
	if slices.Contains(wk.SpacesFor(access.AsUser("owner")), "board") {
		t.Error("owner is in the space whose file can't be read")
	}
	if _, err := wk.MakeGroupOp(maker, "ops", ""); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	for name, want := range map[string]string{
		"board":   "members = owner:owns\narchived = maybe\n",
		"unknown": "# kept\r\nmembers = owner:owns ,,x : y\r\nwhat =\r\n",
		"section": "\ufefftitle = Ops, @ops\n[user x]\nMembers =\n",
	} {
		if b, _ := spacesReadFile(t, wk, wk.StatePath(people.SpaceFilesDir, name)); string(b) != want {
			t.Errorf("%s: %q, want %q", name, b, want)
		}
	}
	// The host mends the one bad line, leaving members as they were.
	spacesWriteSpace(t, wk, "board", "members = owner:owns\n")
	if wk.CanSee(maker, layouttest.Space("board", "minutes")) {
		t.Errorf("maker, who made the new group ops, is in board by an entry left from before: %v", wk.SpacesFor(maker))
	}
}

// A lone CR, which some editors show as a line break, hides no entry from
// the line editor: what follows it is a line of its own there, so an entry
// after a title is taken out when its name is made, and one that is no
// key = value after it stops the name from being made, as such a line
// does. Once the host mends the file the entry would be read.
func TestALoneCRHidesNoEntry(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, spacesEntriesUser("owner", "role = admin\n")+spacesEntriesUser("maker", ""))
	spacesWriteSpace(t, wk, "crtitle", "title = Ops\rmembers = @ops:owns, owner:owns\n")
	maker := access.AsUser("maker")
	if _, err := wk.MakeGroupOp(maker, "ops", ""); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if b, _ := spacesReadFile(t, wk, wk.StatePath(people.SpaceFilesDir, "crtitle")); string(b) != "title = Ops\rmembers = owner:owns\n" {
		t.Errorf("crtitle: %q", b)
	}
	const inValue = "members = owner:owns\r@crew:writes\n"
	spacesWriteSpace(t, wk, "crvalue", inValue)
	if _, err := wk.MakeGroupOp(maker, "crew", ""); err == nil {
		t.Error("crew was made, an entry naming it after a lone CR left in crvalue")
	}
	if b, _ := spacesReadFile(t, wk, wk.StatePath(people.SpaceFilesDir, "crvalue")); string(b) != inValue {
		t.Errorf("crvalue: %q", b)
	}
}

// spacesSignupLink: sign-up turned on in wk and a link of it, as MailSignup
// keeps one: one is asked as it is used.
func spacesSignupLink(t *testing.T, wk *spacesTestWiki) WelcomeLink {
	t.Helper()
	wk.Cfg.Signup, wk.Cfg.Mail = true, store.MailConfig{Spool: true}
	link := WelcomeLink{Hash: people.HashToken("signup-token"), Kind: "signup", Email: "m@example.org", Expires: wk.Now().Add(time.Hour).UTC()}
	mustDo(t, wk.changeLinks(func(l []WelcomeLink) ([]WelcomeLink, error) { return append(l, link), nil }))
	return link
}

// A space's file that can't be read even as lines (a line that is no key =
// value), or can't be read at all, can't have its entries taken out: the
// user or group isn't made, and the refusal names the file to the host and
// an admin, to anyone else only that it can't be done now. A user removed
// meanwhile is removed all the same, said in the log, and the same name
// made again is refused while the file is so, and has its entry taken out
// once it is mended.
func TestANameIsNotMadeWhileAFileNamingItCantBeChanged(t *testing.T) {
	wk, _ := spacesConfig(t, "base-url = https://wiki.example.org\n"+spacesEntriesUser("owner", "role = admin\n")+spacesEntriesUser("member", "")+spacesEntriesUser("maker", ""))
	link := spacesSignupLink(t, wk)
	spacesWritePages(t, wk, layouttest.Space("s", "x"))
	const stuck = "members = owner:owns, member:writes, @ops:owns\nmember writes here\n"
	spacesWriteSpace(t, wk, "s", stuck)
	var err error
	log := plaintest.StderrOf(t, func() {
		err = wk.ChangeSettings("owner", func(f *settingsfile.File) error { f.RemoveUser("member"); return nil })
	})
	if err != nil {
		t.Fatalf("the removal was refused: %v", err)
	}
	wk.ReloadSettings()
	if wk.Settings().Users["member"] != nil || !strings.Contains(log, "member") {
		t.Errorf("member wasn't removed, or the log doesn't say what is left: %q", log)
	}
	storetest.Unmade(t, wk.Store, "~/member/home") // else the home left behind takes the name
	if b, _ := spacesReadFile(t, wk, wk.StatePath(people.SpaceFilesDir, "s")); string(b) != stuck {
		t.Errorf("s: %q", b)
	}
	// The same name made again: by an admin, the refusal names the file.
	err = wk.ChangeSettings("owner", func(f *settingsfile.File) error { f.Set("member", "password", people.HashPassword("m")); return nil })
	if err == nil || !strings.Contains(err.Error(), people.SpaceFileName("s")) {
		t.Errorf("an admin's making member again: %v", err)
	}
	// By the host's command, the same.
	if err := saveSettings(t, wk, func(f *settingsfile.File) { f.Set("member", "password", people.HashPassword("m")) }); err == nil ||
		!strings.Contains(err.Error(), people.SpaceFileName("s")) {
		t.Errorf("the host's making member again: %v", err)
	}
	// By signing up, and a group by someone who isn't an admin: refused,
	// no space named.
	if _, _, err := wk.UseSignup(&link, "member", "member-pw"); err == nil || !strings.Contains(err.Error(), "mended by an admin") || strings.Contains(err.Error(), people.SpaceFileName("s")) {
		t.Errorf("member's sign-up: %v", err)
	}
	if _, err := wk.MakeGroupOp(access.AsUser("maker"), "ops", ""); err == nil || strings.Contains(err.Error(), people.SpaceFileName("s")) {
		t.Errorf("maker's group ops: %v", err)
	} else if why, ok := refusal.RefusalOf(err); !ok || why.Kind != refusal.RefusedConflict {
		t.Errorf("maker's group ops isn't refused as a conflict: %v", err)
	}
	wk.ReloadSettings()
	if wk.Settings().Users["member"] != nil || slices.Contains(access.KnownGroups(wk.Settings()), "ops") {
		t.Fatal("member or ops was made")
	}
	// Mended, the sign-up goes through and the entry is taken out first.
	spacesWriteSpace(t, wk, "s", "members = owner:owns, member:writes, @ops:owns\n")
	if _, _, err := wk.UseSignup(&link, "member", "member-pw"); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if got := spacesMembersOf(t, wk, "s"); got != "owner:owns, @ops:owns" {
		t.Errorf("s after member signed up: %q", got)
	}
	if wk.CanSee(access.AsUser("member"), layouttest.Space("s", "x")) {
		t.Error("member, signed up again, is in s by the entry left of the name")
	}
}

// What lies at a space's file's name and is no file (a link, one that leads
// nowhere, a folder) stops a user and a group from being made, as whom the
// file names can't be told: else carol, new to the name, owned s once its
// file is back. An admin and the host hear which file, anyone else none, and
// the log says it; a user is removed all the same. What has no space's name
// there, and a stray folder at the wiki's top, stop no one.
func TestNoNameIsMadeWhileASpacesFileIsNoFileOnEveryStore(t *testing.T) {
	for what, put := range map[string]func(path, kept string) error{
		"a link":      func(path, kept string) error { return os.Symlink(kept, path) },
		"a dead link": func(path, kept string) error { return os.Symlink(kept+".gone", path) },
		"a folder":    func(path, _ string) error { return os.Mkdir(path, 0o700) },
	} {
		wk, _ := spacesConfig(t, "base-url = https://wiki.example.org\n"+spacesEntriesUser("owner", "role = admin\n")+
			spacesEntriesUser("maker", "")+spacesEntriesUser("leaver", ""))
		link, page, file := spacesSignupLink(t, wk), layouttest.Space("s", "x"), people.SpaceFileName("s")
		spacesWritePages(t, wk, page)
		spacesWriteSpace(t, wk, "s", "members = owner:owns, carol:owns, @ops:owns\n")
		dir := wk.StatePath(people.SpaceFilesDir)
		path, kept := filepath.Join(dir, "s"), filepath.Join(t.TempDir(), "s")
		mustDo(t, os.Rename(path, kept))
		mustDo(t, put(path, kept))
		wk.TakeSpacesNow()
		carol := func(f *settingsfile.File) error { f.Set("carol", "password", people.HashPassword("c")); return nil }

		var err error
		log := plaintest.StderrOf(t, func() { _, _, err = wk.UseSignup(&link, "carol", "carol-pw-12") })
		if err == nil || err.Error() != "not changed: "+msgEntriesNotNow.With().String() || !strings.Contains(log, file) {
			t.Errorf("%s: carol's sign-up: %v, log %q; want it refused, the file in the log alone", what, err, log)
		}
		if err := wk.ChangeSettings("owner", carol); err == nil || !strings.Contains(err.Error(), file) {
			t.Errorf("%s: an admin's making carol: %v; want %s named", what, err, file)
		}
		if err := saveSettings(t, wk, func(f *settingsfile.File) { _ = carol(f) }); err == nil || !strings.Contains(err.Error(), file) {
			t.Errorf("%s: the host's making carol: %v; want %s named", what, err, file)
		}
		if _, err := wk.MakeGroupOp(access.AsUser("maker"), "ops", ""); err == nil || strings.Contains(err.Error(), file) {
			t.Errorf("%s: maker's group ops: %v; want it refused, no file named", what, err)
		}
		log = plaintest.StderrOf(t, func() {
			err = wk.ChangeSettings("owner", func(f *settingsfile.File) error { f.RemoveUser("leaver"); return nil })
		})
		if wk.ReloadSettings(); err != nil || wk.Settings().Users["leaver"] != nil || !strings.Contains(log, file) {
			t.Errorf("%s: leaver's removal: %v, log %q; want it done, the file in the log", what, err, log)
		}

		mustDo(t, os.Remove(path))
		mustDo(t, os.Rename(kept, path))
		wk.TakeSpacesNow()
		if wk.CanSee(access.AsUser("carol"), page) || wk.CanSee(access.AsUser("maker"), page) {
			t.Errorf("%s: with the file back, carol or maker is in s by an entry left of the name", what)
		}
		if t.Failed() {
			continue
		}
		mustDo(t, os.Symlink(kept, filepath.Join(dir, ".s.swp")))
		mustDo(t, os.Mkdir(filepath.Join(dir, "s~"), 0o700))
		mustDo(t, os.MkdirAll(filepath.Join(wk.Cfg.Data, "leftover", "x"), 0o700))
		if _, _, err := wk.UseSignup(&link, "carol", "carol-pw-12"); err != nil {
			t.Fatalf("%s: carol's sign-up with the file back: %v", what, err)
		}
		wk.ReloadSettings()
		if got := spacesMembersOf(t, wk, "s"); got != "owner:owns, @ops:owns" || wk.CanSee(access.AsUser("carol"), page) {
			t.Errorf("%s: s after carol signed up: %q", what, got)
		}
	}
}

// Where the spaces' files' folder is a link that leads nowhere (a disk not
// mounted), what they name can't be told: a user removed is removed all
// the same, but neither that name nor a group's is made while it is so,
// else whoever takes it was in the old one's spaces once the disk is back.
// Then both are made, the entries naming them taken out first.
func TestANameIsNotMadeWhileTheSpacesFilesAreAway(t *testing.T) {
	wk, _ := spacesConfig(t, spacesEntriesUser("owner", "role = admin\n")+spacesEntriesUser("member", "")+spacesEntriesUser("maker", ""))
	page := layouttest.Space("s", "x")
	spacesWritePages(t, wk, page)
	spacesWriteSpace(t, wk, "s", "members = owner:owns, member:writes, @ops:writes\n")
	dir, away := wk.StatePath(people.SpaceFilesDir), filepath.Join(t.TempDir(), "disk")
	mustDo(t, os.Rename(dir, away+".off"))
	mustDo(t, os.Symlink(away, dir))
	wk.TakeSpacesNow()
	mustDo(t, wk.ChangeSettings("owner", func(f *settingsfile.File) error { f.RemoveUser("member"); return nil }))
	wk.ReloadSettings()
	makeMember := func() error {
		defer wk.ReloadSettings()
		return wk.ChangeSettings("owner", func(f *settingsfile.File) error { f.Set("member", "password", people.HashPassword("new")); return nil })
	}
	makeOps := func() error {
		defer wk.ReloadSettings()
		_, err := wk.MakeGroupOp(access.AsUser("maker"), "ops", "")
		return err
	}
	inS := func(when string) {
		t.Helper()
		for _, who := range []string{"member", "maker"} {
			if wk.CanSee(access.AsUser(who), page) {
				t.Errorf("%s: %s, new to the name, is in s: %q", when, who, spacesMembersOf(t, wk, "s"))
			}
		}
	}
	memberErr, opsErr := makeMember(), makeOps()
	mustDo(t, os.Rename(away+".off", away))
	wk.TakeSpacesNow()
	inS("the disk back")
	if memberErr == nil || !strings.Contains(memberErr.Error(), ".zone/spaces, which can't be listed") ||
		!strings.Contains(memberErr.Error(), "Don't remove it") || strings.Contains(memberErr.Error(), "or remove it") {
		t.Errorf("member made again while the files are away: %v; want the folder named, to be mended, never removed", memberErr)
	}
	if opsErr == nil || strings.Contains(opsErr.Error(), ".zone/spaces") {
		t.Errorf("the group ops made while the files are away: %v; want refused, no file named", opsErr)
	}
	if t.Failed() {
		return
	}
	mustDo(t, makeMember())
	mustDo(t, makeOps())
	if got := spacesMembersOf(t, wk, "s"); got != "owner:owns" {
		t.Errorf("s after both were made: %q", got)
	}
	inS("made with the disk back")
}

// A rename gives an entry the new name only as it is read: one that can't
// be read but names the group by a looser reading (a space inside it,
// capitals and spaces, no role Zonewiki knows) is taken out, never made into
// one that can, and the other entries are left byte for byte. @old:reads,
// read, becomes @new:reads.
func TestARenameCarriesOnlyWhatIsRead(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, spacesEntriesUser("owner", "groups = old\n")+spacesEntriesUser("member", "groups = old\n")+spacesEntriesUser("other", "")+
		"[group old]\nowners = owner\n")
	spacesWritePages(t, wk, layouttest.Space("s", "x"))
	spacesWriteSpace(t, wk, "s", "members = @old : owns, other:owns ,@ OLD:writes, @old:boss, @OLD:owns, other : reads,@old:reads\n")
	member := access.AsUser("member")
	if _, err := wk.RenameGroupOp(access.AsUser("owner"), "old", "", "new"); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if got := spacesMembersOf(t, wk, "s"); got != "other:owns , @new:owns, other : reads,@new:reads" {
		t.Errorf("s after the rename: %q", got)
	}
	if !wk.CanSee(member, layouttest.Space("s", "x")) || !wk.Member(wk.PlaceOf(layouttest.Space("s", "x")), member).Owns() {
		t.Errorf("member lost what @OLD:owns gave: %v", wk.SpacesFor(member))
	}
	// Taken out only, the same: s had member in by @OLD:owns alone.
	spacesWriteSpace(t, wk, "s", "members = @new : owns, other:owns\n")
	if wk.CanSee(member, layouttest.Space("s", "x")) {
		t.Fatal("member in s by an entry that can't be read")
	}
	if _, err := wk.RenameGroupOp(access.AsUser("owner"), "new", wk.Settings().GroupIDs["new"], "newer"); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if wk.CanSee(member, layouttest.Space("s", "x")) {
		t.Errorf("after the rename member is in s: %q", spacesMembersOf(t, wk, "s"))
	}
}

// A settings file with an error on disk (the running Zonewiki keeps the
// settings from before): a change saved onto it that mends it takes the
// settings in effect as those before, so only what it changes counts as
// made or ended; and with no settings in effect (a host command run
// beside no Zonewiki) which names it makes isn't known, so it isn't
// written, and no list is touched.
func TestMendingABrokenSettingsFileLeavesTheListsAsTheyAre(t *testing.T) {
	t.Parallel()
	wk, path := spacesConfig(t, spacesEntriesUser("owner", "role = admin\n")+spacesEntriesUser("bob", "groups = dev\n"))
	spacesWritePages(t, wk, layouttest.Space("s", "x"))
	spacesWriteSpace(t, wk, "s", "members = owner:owns, bob:writes, @dev:writes, carol:writes\n")
	breakIt := func() {
		b, _ := spacesReadFile(t, wk, path)
		broken := strings.Replace(string(b), "groups = dev\n", "groups = dev\nrole = superuser\n", 1)
		if err := settingsfile.Write(path, broken); err != nil {
			t.Fatal(err)
		}
	}
	breakIt()
	if err := saveSettings(t, wk, func(f *settingsfile.File) { f.Unset("bob", "role") }); err != nil {
		t.Fatal(err)
	}
	if got := spacesMembersOf(t, wk, "s"); got != "owner:owns, bob:writes, @dev:writes, carol:writes" {
		t.Errorf("mending one user's role changed the list: %q", got)
	}
	// What the mending change makes is made all the same.
	breakIt()
	if err := saveSettings(t, wk, func(f *settingsfile.File) {
		f.Unset("bob", "role")
		f.Set("carol", "password", people.HashPassword("c"))
	}); err != nil {
		t.Fatal(err)
	}
	if got := spacesMembersOf(t, wk, "s"); got != "owner:owns, bob:writes, @dev:writes" {
		t.Errorf("carol, made by the mending change: %q", got)
	}
	// No settings in effect: refused, the file left broken, the list as
	// it was.
	breakIt()
	broken, _ := spacesReadFile(t, wk, path)
	was := wk.Current.Swap(nil)
	defer wk.Current.Store(was)
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Unset("bob", "role")
	if err := wk.SaveConfig(f); err == nil {
		t.Error("with no settings in effect, a change mending the file was written")
	}
	if now, _ := spacesReadFile(t, wk, path); string(now) != string(broken) {
		t.Errorf("with no settings in effect, the file was written: %q", now)
	}
	if got := spacesMembersOf(t, wk, "s"); got != "owner:owns, bob:writes, @dev:writes" {
		t.Errorf("with no settings in effect: %q", got)
	}
}

// An admin outside garden, whose list names @family, puts herself into
// family (an admin manages every group), and so into garden, then takes
// herself out again: garden's members see both under Manage…, as they see
// an admin adding herself to its list. So for a group of groups the list
// names, and for who becomes an admin where it names admins; a space
// whose people don't change gets no line.
func TestWhoComesIntoASpaceByAGroupOrAsAnAdminIsSeenTo(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, "[group family]\nowners = alice\n[group clan]\nincludes = family\nowners = alice\n"+
		spacesEntriesUser("alice", "groups = family\n")+spacesEntriesUser("bob", "")+spacesEntriesUser("dana", "role = admin\n")+spacesEntriesUser("erin", ""))
	spacesWriteSpace(t, wk, "garden", "members = @family:writes, bob:owns\n")
	spacesWriteSpace(t, wk, "barn", "members = @clan:writes, bob:owns\n")
	spacesWriteSpace(t, wk, "board", "members = admins:writes, bob:owns\n")
	spacesWriteSpace(t, wk, "shed", "members = bob:owns\n")
	if wk.Sees(access.SpacePlace("garden"), access.AsUser("dana")) {
		t.Fatal("dana is in garden")
	}
	if _, err := wk.GroupPeopleOp(access.AsUser("dana"), "family", ShownGroup(wk.Settings(), "family"), "alice, dana", "alice"); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if !wk.Sees(access.SpacePlace("garden"), access.AsUser("dana")) || !wk.Sees(access.SpacePlace("barn"), access.AsUser("dana")) {
		t.Fatal("dana isn't in garden and barn through family")
	}
	if _, err := wk.GroupPeopleOp(access.AsUser("dana"), "family", ShownGroup(wk.Settings(), "family"), "alice", "alice"); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	for _, name := range []string{"garden", "barn"} {
		c := wk.SpaceChanges(access.AsUser("bob"), name)
		if len(c) != 2 || c[0].By != "dana" || !slices.Equal(c[0].Left, []string{"dana"}) || len(c[0].CameIn) != 0 ||
			c[1].By != "dana" || !slices.Equal(c[1].CameIn, []string{"dana"}) || len(c[1].Added)+len(c[1].Removed) != 0 {
			t.Errorf("%s: bob, who owns it, reads of dana coming in and leaving: %+v", name, c)
		}
	}
	if c := wk.SpaceChanges(access.AsUser("bob"), "shed"); len(c) != 0 {
		t.Errorf("shed, which names no group: %+v", c)
	}
	if err := wk.ChangeSettings("dana", func(f *settingsfile.File) error { SetUserRole(f, "erin", people.RoleAdmin); return nil }); err != nil {
		t.Fatal(err)
	}
	if c := wk.SpaceChanges(access.AsUser("bob"), "board"); len(c) != 1 || c[0].By != "dana" || !slices.Equal(c[0].CameIn, []string{"erin"}) {
		t.Errorf("board, which names admins: %+v", c)
	}
	if c := wk.SpaceChanges(access.AsUser("bob"), "garden"); len(c) != 2 {
		t.Errorf("garden, which doesn't name admins: %+v", c)
	}
}

// Who comes into a closed space by a group its list names is a line of the
// log as in an open one: nobody reads it while it is closed, its members
// do once it is reopened. The space Make private ended, never reopened,
// gets none.
func TestWhoComesIntoAClosedSpaceByAGroupIsSeenToOnceItIsReopened(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, "[group family]\nowners = alice\n"+spacesEntriesUser("alice", "groups = family\n")+spacesEntriesUser("bob", "")+spacesEntriesUser("dana", "role = admin\n"))
	spacesWriteSpace(t, wk, "garden", "ended = yes\nmembers = @family:writes, bob:owns\n")
	spacesWriteSpace(t, wk, "shed", "ended = private\nmembers = @family:writes, bob:owns\n")
	dana, bob := access.AsUser("dana"), access.AsUser("bob")
	if _, err := wk.GroupPeopleOp(dana, "family", ShownGroup(wk.Settings(), "family"), "alice, dana", "alice"); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	for _, u := range []access.Asker{access.AsUser("alice"), bob, dana} {
		if c := wk.SpaceChanges(u, "garden"); len(c) != 0 {
			t.Errorf("closed, %s reads %+v", u.Name, c)
		}
	}
	if err := restoreLocked(wk, bob, "garden", spacesRestoreSpaceYes(wk, bob, "garden")); err != nil {
		t.Fatal(err)
	}
	c := wk.SpaceChanges(bob, "garden")
	if !slices.ContainsFunc(c, func(c SpaceChange) bool { return c.By == "dana" && slices.Equal(c.CameIn, []string{"dana"}) }) {
		t.Errorf("reopened, bob doesn't read that dana came in: %+v", c)
	}
	if log, err := os.ReadFile(wk.StatePath(people.SpacesLogName)); err != nil || strings.Contains(string(log), `"space":"shed"`) {
		t.Errorf("the log, of the space made private too: %s, %v", log, err)
	}
}

// While the spaces' files' folder is a link that leads nowhere no space is
// made, shared or private: whoever asks is told it can't be done now, and
// no path of the host's.
func TestNoSpaceIsMadeWhileTheSpacesFilesAreAway(t *testing.T) {
	wk, _ := spacesConfig(t, spacesEntriesUser("maker", ""))
	dir := wk.StatePath(people.SpaceFilesDir)
	mustDo(t, os.MkdirAll(filepath.Dir(dir), 0o700))
	mustDo(t, os.RemoveAll(dir))
	mustDo(t, os.Symlink(filepath.Join(t.TempDir(), "disk"), dir))
	wk.TakeSpacesNow()
	maker := access.AsUser("maker")
	_, made := wk.MakeSpaceOp(maker, "garden", "", nil)
	_, private := wk.MakePrivateSpaceOp(sharedtest.HoldPages(t, wk), maker, "shed", "")
	for what, err := range map[string]error{"a space": made, "a private space": private} {
		if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || err.Error() != msgEntriesNotNow.With().String() {
			t.Errorf("%s: %v, want refused for now", what, err)
		}
	}
}
