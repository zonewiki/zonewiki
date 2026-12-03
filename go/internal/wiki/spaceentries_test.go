package wiki

import (
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/settingsfile"
)

// saveSettings: the settings file with edit made, saved as a command saves
// it (SaveConfig), and taken up.
func saveSettings(t *testing.T, wk *Wiki, edit func(f *settingsfile.File)) error {
	t.Helper()
	f, err := ReadConfigFile(wk.ConfigPath())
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
	wk, _ := configWiki(t, entriesUser("owner", "role = admin\n")+entriesUser("maker", ""))
	writePages(t, wk, "spaces/board/minutes")
	writeSpace(t, wk, "board", "members = owner:owns, @ops:owns, maker:reads\n")
	writeSpace(t, wk, "other", "members = @Ops : reads, owner:owns\n")
	writeSpace(t, wk, mainSpaceFile, "members = everyone:writes, admins:owns, @ops:owns\n")
	maker := AsUser("maker")
	if wk.CanSee(maker, "spaces/board/minutes") {
		t.Fatal("maker in board at first")
	}
	if _, err := wk.MakeGroupOp(maker, "ops", ""); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if !wk.Settings().MemberOf("maker", "ops") {
		t.Fatal("maker isn't in the group he made")
	}
	if wk.CanSee(maker, "spaces/board/minutes") {
		t.Errorf("maker made the group ops and is in board: %v", wk.SpacesFor(maker))
	}
	for name, want := range map[string]string{"board": "owner:owns, maker:reads", "other": "owner:owns", mainSpaceFile: "everyone:writes, admins:owns"} {
		if got := membersOf(t, wk, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	log, _ := os.ReadFile(wk.StatePath(spacesLogName))
	if !strings.Contains(string(log), `"space":"board","removed":["@ops"]`) || !strings.Contains(string(log), `"by":"maker"`) {
		t.Errorf("the log: %s", log)
	}
	// A group of groups made by an admin, the same.
	writeSpace(t, wk, "board", "members = owner:owns, @all:writes\n")
	if err := wk.ChangeSettings("owner", func(f *settingsfile.File) error { SetIncludes(f, "all", []string{"ops"}); return nil }); err != nil {
		t.Fatal(err)
	}
	if got := membersOf(t, wk, "board"); got != "owner:owns" {
		t.Errorf("board after the group of groups: %q", got)
	}
}

// A rename carries the group's name in every list, with the role it had,
// each change a line of the log, and moves nothing; the new name's entries
// left by hand are taken out first, so the renamed group's people get only
// what was the old name's.
func TestARenameCarriesTheGroupsEntries(t *testing.T) {
	wk, _ := configWiki(t, entriesUser("owner", "groups = old\n")+entriesUser("member", "groups = old\n")+entriesUser("other", "")+
		"[group old]\nowners = owner\n")
	writePages(t, wk, "spaces/team/x", "spaces/lead/y", "spaces/stale/z")
	writeSpace(t, wk, "team", "members = @old:writes, other:owns\n")
	writeSpace(t, wk, "lead", "members = @old:owns\n")
	writeSpace(t, wk, "stale", "members = @new:writes, other:owns\n")
	if _, err := wk.RenameGroupOp(AsUser("owner"), "old", "new"); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	for name, want := range map[string]string{"team": "@new:writes, other:owns", "lead": "@new:owns", "stale": "other:owns"} {
		if got := membersOf(t, wk, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	member := AsUser("member")
	if !wk.CanSee(member, "spaces/team/x") || !wk.CanSee(member, "spaces/lead/y") || wk.CanSee(member, "spaces/stale/z") {
		t.Errorf("member after the rename: %v", wk.SpacesFor(member))
	}
	if !wk.PlaceOf("spaces/lead/y").member(wk, member).owns() {
		t.Error("the carried entry lost its role")
	}
	log, _ := os.ReadFile(wk.StatePath(spacesLogName))
	if !strings.Contains(string(log), `"space":"team","added":["@new:writes"],"removed":["@old"]`) {
		t.Errorf("the log: %s", log)
	}
	// A group made later as old has nothing of it.
	if _, err := wk.MakeGroupOp(AsUser("other"), "old", ""); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if wk.CanSee(AsUser("other"), "spaces/lead/y") {
		t.Error("other's new group old reaches what was the renamed group's")
	}
}

// A group's end takes its entries out of every list, the last entry that
// owns too: that space stays as it is for its other members, without an
// owner.
func TestAGroupsEndTakesOutItsEntries(t *testing.T) {
	wk, _ := configWiki(t, entriesUser("owner", "groups = ops\n")+entriesUser("member", "")+"[group ops]\nowners = owner\n")
	writePages(t, wk, "spaces/run/x")
	writeSpace(t, wk, "run", "members = @ops:owns, member:writes\n")
	if err := wk.RemoveGroupOp(AsUser("owner"), "ops"); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if got := membersOf(t, wk, "run"); got != "member:writes" {
		t.Errorf("run: %q", got)
	}
	if !wk.CanSee(AsUser("member"), "spaces/run/x") || wk.CanSee(AsUser("owner"), "spaces/run/x") {
		t.Error("the space's other member lost it, or the group's kept it")
	}
}

// A user removed has their entries taken out (the admin page's way, and a
// command's); a user added, and one approved after waiting for an admin,
// has every entry already naming them taken out first. A user called
// admins or everyone, made before those names were kept, never touches the
// words' entries.
func TestAUsersEntriesComeAndGoWithThem(t *testing.T) {
	wk, _ := configWiki(t, entriesUser("owner", "role = admin\n")+entriesUser("member", "")+entriesUser("admins", "")+
		entriesUser("waiting", "disabled = yes\npending = yes\n"))
	writePages(t, wk, "spaces/s/x")
	writeSpace(t, wk, "s", "members = owner:owns, member:writes, newcomer:writes, admins:writes, waiting:writes\n")
	if err := wk.ChangeSettings("owner", func(f *settingsfile.File) error { DropOwner(f, "member"); f.RemoveUser("member"); return nil }); err != nil {
		t.Fatal(err)
	}
	if got := membersOf(t, wk, "s"); got != "owner:owns, newcomer:writes, admins:writes, waiting:writes" {
		t.Errorf("after member's removal: %q", got)
	}
	if err := saveSettings(t, wk, func(f *settingsfile.File) { f.Set("newcomer", "password", HashPassword("z")) }); err != nil {
		t.Fatal(err)
	}
	if got := membersOf(t, wk, "s"); got != "owner:owns, admins:writes, waiting:writes" {
		t.Errorf("after newcomer was added: %q", got)
	}
	if wk.CanSee(AsUser("newcomer"), "spaces/s/x") {
		t.Error("newcomer, new, is in s by the entry left of a name")
	}
	if err := saveSettings(t, wk, func(f *settingsfile.File) { SetUserDisabled(f, "waiting", false) }); err != nil {
		t.Fatal(err)
	}
	if got := membersOf(t, wk, "s"); got != "owner:owns, admins:writes" {
		t.Errorf("after waiting's approval: %q", got)
	}
	if err := saveSettings(t, wk, func(f *settingsfile.File) { f.RemoveUser("admins") }); err != nil {
		t.Fatal(err)
	}
	if got := membersOf(t, wk, "s"); got != "owner:owns, admins:writes" {
		t.Errorf("the user admins' removal touched the word: %q", got)
	}
}

// private, main, everyone and admins are no group's name, by any door that
// makes one; everyone and admins no new user's. One made before stays.
func TestTheKeptNamesAreNoNewGroupsOrUsers(t *testing.T) {
	wk, path := configWiki(t, entriesUser("owner", "role = admin\ngroups = dev\n")+"[group dev]\nowners = owner\n")
	owner := AsUser("owner")
	before, _ := os.ReadFile(path)
	for _, name := range []string{"private", "main", "everyone", "admins", "Main", "@admins"} {
		if _, err := wk.MakeGroupOp(owner, name, ""); err == nil || !strings.Contains(err.Error(), "can't be a group's name") {
			t.Errorf("MakeGroupOp(%s): %v", name, err)
		}
		if _, err := wk.RenameGroupOp(owner, "dev", name); err == nil || !strings.Contains(err.Error(), "can't be a group's name") {
			t.Errorf("RenameGroupOp(dev, %s): %v", name, err)
		}
	}
	for _, g := range []string{"private", "main", "admins"} {
		if err := saveSettings(t, wk, func(f *settingsfile.File) { SetGroups(f, "owner", []string{"dev", g}) }); err == nil {
			t.Errorf("a command put owner in a new group %s", g)
		}
	}
	for _, u := range []string{"admins", "everyone"} {
		if err := saveSettings(t, wk, func(f *settingsfile.File) { f.Set(u, "password", HashPassword("x")) }); err == nil {
			t.Errorf("a command made the user %s", u)
		}
	}
	if now, _ := os.ReadFile(path); string(now) != string(before) {
		t.Errorf("the settings changed:\n%s", now)
	}
}

// A space's file that can't be read is left as it is by a name's change:
// it is no one's while it can't be read.
func TestAFileThatCantBeReadIsLeftAsItIs(t *testing.T) {
	wk, _ := configWiki(t, entriesUser("owner", "role = admin\n"))
	writeSpace(t, wk, "broken", "members = @ops:owns\nwhat = x\n")
	if _, err := wk.MakeGroupOp(AsUser("owner"), "ops", ""); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(wk.StatePath(spaceFilesDir, "broken"))
	if string(b) != "members = @ops:owns\nwhat = x\n" {
		t.Errorf("broken: %q", b)
	}
	if slices.Contains(wk.SpacesFor(AsUser("owner")), "broken") {
		t.Error("owner is in the space whose file can't be read")
	}
}
