package spaces

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
)

// twinsWiki: ann and ben in the group dev, which ann owns, and rob in none;
// the spaces barn (dev writes) and shed (dev owns), each with a page, rob in
// neither.
func twinsWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk, _ := spacesConfig(t, spacesEntriesUser("root", "role = admin\n")+spacesEntriesUser("ann", "groups = dev\n")+
		spacesEntriesUser("ben", "groups = dev\n")+spacesEntriesUser("rob", "")+"[group dev]\nowners = ann\n")
	spacesWritePages(t, wk, layouttest.Space("barn", "x"), layouttest.Space("shed", "x"))
	spacesWriteSpace(t, wk, "barn", "members = root:owns, @dev:writes\n")
	spacesWriteSpace(t, wk, "shed", "members = @dev:owns\n")
	return wk
}

// twinsRename: dev renamed to build, by ann.
func twinsRename(wk *spacesTestWiki) error {
	_, err := wk.RenameGroupOp(access.AsUser("ann"), "dev", wk.Settings().GroupIDs["dev"], "build")
	return err
}

// twinsOnce has do done once, in a renaming of dev, as soon as barn's list
// has both names and before shed's is written (the clock is asked in between:
// rewriteSpaceMembers).
func twinsOnce(t *testing.T, wk *spacesTestWiki, do func()) {
	t.Helper()
	done := false
	wk.Clock = func() time.Time {
		if !done && strings.Contains(spacesMembersOf(t, wk, "barn"), "@build") {
			done = true
			do()
		}
		return time.Now()
	}
	t.Cleanup(func() {
		if !done {
			t.Error("the renaming never had both names in barn's list: nothing was staged")
		}
	})
}

// twinsLists: the lists of barn and shed are these.
func twinsLists(t *testing.T, wk *spacesTestWiki, when, barn, shed string) {
	t.Helper()
	if b, s := spacesMembersOf(t, wk, "barn"), spacesMembersOf(t, wk, "shed"); b != barn || s != shed {
		t.Errorf("%s: barn %q, shed %q; want %q, %q", when, b, s, barn, shed)
	}
}

// twinsPeople: ben, by his group, writes barn and owns shed, and rob sees
// neither.
func twinsPeople(t *testing.T, wk *spacesTestWiki, when string) {
	t.Helper()
	wk.LastLook = time.Time{}
	wk.ReloadSettings()
	wk.TakeSpacesNow()
	ben, barn, shed := access.AsUser("ben"), layouttest.Space("barn", "x"), layouttest.Space("shed", "x")
	if !wk.CanSee(ben, barn) || !wk.CanWrite(ben, barn) || wk.Member(wk.PlaceOf(barn), ben).Owns() || !wk.Member(wk.PlaceOf(shed), ben).Owns() {
		t.Errorf("%s: ben hasn't what his group gives: %v", when, wk.SpacesFor(ben))
	}
	if rob := access.AsUser("rob"); wk.CanSee(rob, barn) || wk.CanSee(rob, shed) {
		t.Errorf("%s: rob, in no group of theirs, is let in: %v", when, wk.SpacesFor(rob))
	}
}

// A renaming stopped with the settings written and the old name still in the
// lists leaves the group's people in their spaces, each with their role; so
// does one stopped before the settings are written, and renaming again goes
// through.
func TestARenameStoppedAfterTheWriteKeepsItsPeople(t *testing.T) {
	t.Parallel()
	wk := twinsWiki(t)
	f, err := people.ReadConfigFile(wk.ConfigPath())
	mustDo(t, err)
	before := SettingsOf(f.Text())
	RenameGroupInFile(f, before, "dev", "build")
	come, gone := namesChange(before, SettingsOf(f.Text()))
	st := &settingsStep{by: "ann", before: before, twins: twinsOf(map[string]string{"dev": "build"}, come, gone)}
	step := func(do func() error) {
		t.Helper()
		if err := do(); err != nil {
			t.Fatal(err)
		}
	}
	h, err := wk.LockSettings()
	mustDo(t, err)
	step(func() error { _, _, err := wk.rewriteEntries(h, "ann", st.twins, true); return err })
	h.Unlock()
	const barn, shed = "root:owns, @dev:writes, @build:writes", "@dev:owns, @build:owns"
	twinsLists(t, wk, "stopped before the write", barn, shed)
	twinsPeople(t, wk, "stopped before the write")

	h, err = wk.LockSettings()
	mustDo(t, err)
	step(func() error { return wk.writeWithEntries(h, f, st, come) })
	h.Unlock()
	twinsLists(t, wk, "stopped after the write", barn, shed)
	twinsPeople(t, wk, "stopped after the write")
	if !wk.Settings().MemberOf("ben", "build") || wk.Settings().MemberOf("ben", "dev") {
		t.Fatal("the renaming isn't in effect: nothing was staged")
	}

	// A group made by the name left over gets none of it.
	if _, err := wk.MakeGroupOp(access.AsUser("rob"), "dev", ""); err != nil {
		t.Fatal(err)
	}
	twinsLists(t, wk, "dev made anew", "root:owns, @build:writes", "@build:owns")
	twinsPeople(t, wk, "dev made anew")
}

// A list that can't be written before the settings are refuses the renaming:
// the settings are as they were, and no list keeps the new name, the one
// written already neither. An admin hears which file it is, the group's
// owner doesn't.
func TestARenameWhoseTwinCantBeWrittenIsRefused(t *testing.T) { // not beside others: it reads what goes to stderr
	for who, named := range map[string]bool{"root": true, "ann": false} {
		wk := twinsWiki(t)
		was, err := os.ReadFile(wk.ConfigPath())
		mustDo(t, err)
		shed := wk.StatePath(people.SpaceFilesDir, "shed")
		twinsOnce(t, wk, func() { // a folder there: not read or written as a file, by root neither
			mustDo(t, os.Rename(shed, shed+"~"))
			mustDo(t, os.Mkdir(shed, 0o700))
		})
		log := plaintest.StderrOf(t, func() { _, err = wk.RenameGroupOp(access.AsUser(who), "dev", "", "build") })
		if err == nil || !strings.HasPrefix(err.Error(), "not changed: ") || strings.Contains(err.Error(), people.SpaceFileName("shed")) != named {
			t.Errorf("%s is told %v; want it refused, the file named %v", who, err, named)
		}
		if named && (!strings.Contains(err.Error(), "The group can't be renamed") || strings.Contains(err.Error(), "or remove it")) {
			t.Errorf("%s is told %v; want words of a renaming, and no list removed", who, err)
		}
		if !strings.Contains(log, people.SpaceFileName("shed")) {
			t.Errorf("the log doesn't name the file: %q", log)
		}
		mustDo(t, os.Remove(shed))
		mustDo(t, os.Rename(shed+"~", shed))
		if now, _ := os.ReadFile(wk.ConfigPath()); string(now) != string(was) {
			t.Errorf("the settings were written: %s", now)
		}
		twinsLists(t, wk, "refused", "root:owns, @dev:writes", "@dev:owns")
		twinsPeople(t, wk, "refused")
	}
}

// Settings that can't be written leave no new name in the lists.
func TestARenameWhoseSettingsCantBeWrittenLeavesNoTwin(t *testing.T) {
	t.Parallel()
	wk := twinsWiki(t)
	dir := wk.StatePath()
	twinsOnce(t, wk, func() { mustDo(t, os.Chmod(dir, 0o500)) })
	err := twinsRename(wk)
	mustDo(t, os.Chmod(dir, 0o700))
	if !errors.Is(err, os.ErrPermission) {
		t.Errorf("said %v, want that the file can't be written", err)
	}
	twinsLists(t, wk, "not written", "root:owns, @dev:writes", "@dev:owns")
	twinsPeople(t, wk, "not written")
	mustDo(t, twinsRename(wk))
	twinsLists(t, wk, "renamed again", "root:owns, @build:writes", "@build:owns")
}

// While the settings in effect still have a group build that the file has
// lost, a renaming to build is refused and no list names it: its people
// would be let in until the file is looked at. After the look it is made.
func TestARenameWaitsForAnEndedGroupOfItsNewName(t *testing.T) {
	t.Parallel()
	wk := twinsWiki(t)
	mustDo(t, wk.ChangeSettings("root", func(f *settingsfile.File) error { f.Set("rob", "groups", "build"); return nil }))
	f, err := people.ReadConfigFile(wk.ConfigPath())
	mustDo(t, err)
	f.Unset("rob", "groups")
	mustDo(t, settingsfile.Write(wk.ConfigPath(), f.Text()))
	if !wk.Settings().MemberOf("rob", "build") {
		t.Fatal("the file is in effect already: nothing was staged")
	}
	// Any space's edit takes the lists up without looking at the settings:
	// here at each turn of the clock.
	wk.Clock = func() time.Time {
		wk.TakeSpacesNow()
		if wk.CanSee(access.AsUser("rob"), layouttest.Space("barn", "x")) {
			t.Error("rob is let into barn by the group build that was ended")
		}
		return time.Now()
	}
	err = twinsRename(wk)
	if !errors.Is(err, errSettingsMoved) || !strings.Contains(err.Error(), "Try again.") {
		t.Errorf("said %v, want that the settings changed, to try again", err)
	}
	twinsLists(t, wk, "refused", "root:owns, @dev:writes", "@dev:owns")
	twinsPeople(t, wk, "refused") // looks at the file
	mustDo(t, twinsRename(wk))
	twinsLists(t, wk, "renamed after the look", "root:owns, @build:writes", "@build:owns")
}

// twinsHostsEdit: rob's key set to value in the settings, by hand, while a
// renaming of dev goes on (twinsOnce); stays checks that it is still there.
func twinsHostsEdit(t *testing.T, wk *spacesTestWiki, key, value string) (stays func()) {
	t.Helper()
	var host string
	twinsOnce(t, wk, func() {
		f, err := people.ReadConfigFile(wk.ConfigPath())
		mustDo(t, err)
		f.Set("rob", key, value)
		host = f.Text()
		mustDo(t, settingsfile.Write(wk.ConfigPath(), host))
	})
	return func() {
		t.Helper()
		if now, _ := os.ReadFile(wk.ConfigPath()); string(now) != host {
			t.Errorf("the host's edit was overwritten: %s", now)
		}
	}
}

// A host's edit saved while the lists get the new name isn't overwritten:
// the renaming is refused, and the new name goes from the lists again, as
// the edit may have made a group of it.
func TestARenameLeavesAHostsEditMadeMeanwhile(t *testing.T) {
	t.Parallel()
	wk := twinsWiki(t)
	hostsEditStays := twinsHostsEdit(t, wk, "groups", "build")
	if err := twinsRename(wk); !errors.Is(err, errSettingsMoved) {
		t.Errorf("said %v, want that the settings changed", err)
	}
	hostsEditStays()
	twinsLists(t, wk, "refused", "root:owns, @dev:writes", "@dev:owns")
	twinsPeople(t, wk, "refused")
}

// So is any other change of the settings, not a renaming's alone: here a
// group made, saved over while an entry already naming it is taken out.
func TestAChangeLeavesAHostsEditMadeMeanwhile(t *testing.T) {
	t.Parallel()
	wk := twinsWiki(t)
	spacesWriteSpace(t, wk, "barn", "members = root:owns, @dev:writes, @build:writes\n")
	hostsEditStays := twinsHostsEdit(t, wk, "email", "rob@example.org")
	if _, err := wk.MakeGroupOp(access.AsUser("rob"), "build", ""); !errors.Is(err, errSettingsMoved) {
		t.Errorf("said %v, want that the settings changed", err)
	}
	hostsEditStays()
	twinsPeople(t, wk, "refused")
}

// A renamed group's entries get a twin only where the change ends the old
// name and makes the new one: one that was a group's already would let that
// group's people in, and an old one that stays keeps its entries as they are.
func TestATwinOnlyOfANameMadeForOneEnded(t *testing.T) {
	t.Parallel()
	renamed := map[string]string{"dev": "build"}
	for _, c := range []struct {
		come, gone []string
		want       string
	}{
		{[]string{"@build"}, []string{"@dev"}, "@build"},
		{nil, []string{"@dev"}, ""},
		{[]string{"@build"}, nil, ""},
		{[]string{"build"}, []string{"dev"}, ""}, // users of those names
	} {
		if got := twinsOf(renamed, c.come, c.gone)["@dev"]; got != c.want {
			t.Errorf("made %v, ended %v: the twin %q, want %q", c.come, c.gone, got, c.want)
		}
	}
}
