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
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
)

// followHand: the settings file saved by hand with edit made.
func followHand(t *testing.T, wk *spacesTestWiki, edit func(f *settingsfile.File)) {
	t.Helper()
	f, err := people.ReadConfigFile(wk.ConfigPath())
	mustDo(t, err)
	edit(f)
	mustDo(t, settingsfile.Write(wk.ConfigPath(), f.Text()))
}

// followStep: the change edit makes, by root, written and not followed yet:
// what is staged after it falls before the lists' step.
func followStep(t *testing.T, wk *spacesTestWiki, renamed map[string]string, edit func(f *settingsfile.File)) *settingsStep {
	t.Helper()
	f, err := people.ReadConfigFile(wk.ConfigPath())
	mustDo(t, err)
	edit(f)
	st, err := wk.saveConfig(f, "root", renamed, false)
	mustDo(t, err)
	return st
}

// followRename: followStep of the group old renamed to name.
func followRename(t *testing.T, wk *spacesTestWiki, old, name string) *settingsStep {
	t.Helper()
	return followStep(t, wk, map[string]string{old: name}, func(f *settingsfile.File) { RenameGroupInFile(f, SettingsOf(f.Text()), old, name) })
}

// followLook: the settings file and the lists taken up, as within a second.
func followLook(wk *spacesTestWiki) {
	wk.LastLook = time.Time{}
	wk.ReloadSettings()
	wk.TakeSpacesNow()
}

// followIn: of ann, ben and rob, those barn and shed take in are these, now
// and after the next start.
func followIn(t *testing.T, wk *spacesTestWiki, when, barn, shed string) {
	t.Helper()
	followLook(wk)
	for _, at := range []string{"", ", started again"} {
		if at != "" {
			text, err := os.ReadFile(wk.ConfigPath())
			mustDo(t, err)
			wk.StartSettings(SettingsOf(string(text)))
		}
		for space, want := range map[string]string{"barn": barn, "shed": shed} {
			var in []string
			for _, u := range []string{"ann", "ben", "rob"} {
				if wk.CanSee(access.AsUser(u), layouttest.Space(space, "x")) {
					in = append(in, u)
				}
			}
			if got := strings.Join(in, " "); got != want {
				t.Errorf("%s%s: %s takes in %q, want %q", when, at, space, got, want)
			}
		}
	}
}

// followLog: the lines of the spaces' log.
func followLog(t *testing.T, wk *spacesTestWiki) string {
	t.Helper()
	b, err := os.ReadFile(wk.StatePath(people.SpacesLogName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

// followEnd: how the renaming of st ended, as the lists followed it.
func followEnd(t *testing.T, wk *spacesTestWiki, st *settingsStep, want renameEnd) {
	t.Helper()
	if found := wk.followLists(st); found.end != want || found.stuck {
		t.Errorf("the renaming ended as %+v, want end %v", found, want)
	}
}

// The lists follow what the settings file has once the change was looked at,
// not what the change meant: each row of what may be in it by then.
func TestTheListsFollowWhatTheFileHas(t *testing.T) {
	t.Parallel()
	const barn, shed = "root:owns, ben:reads, @dev:writes", "@dev:owns"
	rename := func(t *testing.T, wk *spacesTestWiki) *settingsStep { return followRename(t, wk, "dev", "build") }
	end := func(t *testing.T, wk *spacesTestWiki) *settingsStep {
		return followStep(t, wk, nil, func(f *settingsfile.File) { removeGroupInFile(f, SettingsOf(f.Text()), "dev") })
	}
	remove := func(t *testing.T, wk *spacesTestWiki) *settingsStep {
		return followStep(t, wk, nil, func(f *settingsfile.File) { f.RemoveUser("ben") })
	}
	for name, c := range map[string]struct {
		change     func(t *testing.T, wk *spacesTestWiki) *settingsStep
		since      func(t *testing.T, wk *spacesTestWiki, was string)
		end        renameEnd
		barn, shed string
	}{
		"renamed": {rename, nil, renameMade, "root:owns, ben:reads, @build:writes", "@build:owns"},
		"renamed, saved over": {rename, func(t *testing.T, wk *spacesTestWiki, was string) {
			mustDo(t, settingsfile.Write(wk.ConfigPath(), was))
		}, renameNot, barn, shed},
		"renamed, an older text with another build": {rename, func(t *testing.T, wk *spacesTestWiki, was string) {
			mustDo(t, settingsfile.Write(wk.ConfigPath(), was))
			followHand(t, wk, func(f *settingsfile.File) { f.Set("rob", "groups", "build") })
		}, renameBoth, barn, shed},
		"renamed, then ended": {rename, func(t *testing.T, wk *spacesTestWiki, _ string) {
			mustDo(t, wk.RemoveGroupOp(access.AsUser("root"), "build", wk.Settings().GroupIDs["build"]))
		}, renameNot, "root:owns, ben:reads", ""},
		"renamed back since": {rename, func(t *testing.T, wk *spacesTestWiki, _ string) {
			_, err := wk.RenameGroupOp(access.AsUser("root"), "build", wk.Settings().GroupIDs["build"], "dev")
			mustDo(t, err)
		}, renameNot, barn, shed},
		"ended": {end, nil, renameNot, "root:owns, ben:reads", ""},
		"ended, saved over": {end, func(t *testing.T, wk *spacesTestWiki, was string) {
			mustDo(t, settingsfile.Write(wk.ConfigPath(), was))
		}, renameNot, barn, shed},
		"ended, made again and listed since": {end, func(t *testing.T, wk *spacesTestWiki, _ string) {
			_, err := wk.MakeGroupOp(access.AsUser("rob"), "dev", "")
			mustDo(t, err)
			mustDo(t, wk.SetSpaceMembers("root", "shed", []people.SpaceEntry{{Who: "root", Role: people.SpaceOwns}, {Who: "@dev", Role: people.SpaceReads}}))
		}, renameNot, "root:owns, ben:reads", "root:owns, @dev:reads"},
		"a user removed": {remove, nil, renameNot, "root:owns, @dev:writes", shed},
		"a user removed, saved over": {remove, func(t *testing.T, wk *spacesTestWiki, was string) {
			mustDo(t, settingsfile.Write(wk.ConfigPath(), was))
		}, renameNot, barn, shed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := twinsWiki(t)
			spacesWriteSpace(t, wk, "barn", "members = "+barn+"\n")
			was, err := os.ReadFile(wk.ConfigPath())
			mustDo(t, err)
			st := c.change(t, wk)
			followLook(wk)
			if c.since != nil {
				c.since(t, wk, string(was))
			}
			followEnd(t, wk, st, c.end)
			twinsLists(t, wk, "followed", c.barn, c.shed)
			if sp, _ := wk.Space("barn"); SpaceEntriesText(sp.Entries) != c.barn { // no look since
				t.Errorf("in effect barn's list is %q, want %q", SpaceEntriesText(sp.Entries), c.barn)
			}
		})
	}
}

// Two changes of a group's name close together shut nobody out: an entry of
// the old name that was made since the renaming doesn't take the new one's
// away, whether a group of the old name was made and listed, or another was
// renamed to it; and a group of the new name made since, after a text from
// before the renaming, keeps what it was given.
func TestAGroupMadeAgainBeforeTheListsFollow(t *testing.T) {
	t.Parallel()
	entries := func(list ...people.SpaceEntry) []people.SpaceEntry {
		return append([]people.SpaceEntry{{Who: "root", Role: people.SpaceOwns}}, list...)
	}
	build, dev := people.SpaceEntry{Who: "@build", Role: people.SpaceWrites}, people.SpaceEntry{Who: "@dev", Role: people.SpaceReads}
	listed := func(t *testing.T, wk *spacesTestWiki) { // rob's own dev, and barn's owner lists it
		_, err := wk.MakeGroupOp(access.AsUser("rob"), "dev", "")
		mustDo(t, err)
		mustDo(t, wk.SetSpaceMembers("root", "barn", entries(build, dev)))
	}
	const barnBoth = "root:owns, @build:writes, @dev:reads"

	t.Run("made and listed", func(t *testing.T) {
		wk := twinsWiki(t)
		st := followRename(t, wk, "dev", "build")
		followLook(wk)
		listed(t, wk)
		followEnd(t, wk, st, renameMade)
		twinsLists(t, wk, "followed", barnBoth, "@build:owns")
		followIn(t, wk, "followed", "ann ben rob", "ann ben")
	})
	t.Run("made and listed on its only space", func(t *testing.T) {
		wk := twinsWiki(t)
		spacesWriteSpace(t, wk, "shed", "members = root:owns\n")
		st := followRename(t, wk, "dev", "build")
		followLook(wk)
		listed(t, wk)
		followEnd(t, wk, st, renameMade)
		twinsLists(t, wk, "followed", barnBoth, "root:owns")
		followIn(t, wk, "followed", "ann ben rob", "")
	})
	for _, firstLast := range []bool{false, true} {
		name := map[bool]string{false: "another renamed to it", true: "another renamed to it, which follows first"}[firstLast]
		t.Run(name, func(t *testing.T) {
			wk := twinsWiki(t)
			mustDo(t, wk.ChangeSettings("root", func(f *settingsfile.File) error { f.Set("rob", "groups", "web"); return nil }))
			spacesWriteSpace(t, wk, "barn", "members = root:owns, @dev:writes, @web:reads\n")
			first := followRename(t, wk, "dev", "build")
			followLook(wk)
			second := followRename(t, wk, "web", "dev")
			followLook(wk)
			if firstLast {
				first, second = second, first
			}
			followEnd(t, wk, first, renameMade)
			followIn(t, wk, "one followed", "ann ben rob", "ann ben")
			followEnd(t, wk, second, renameMade)
			twinsLists(t, wk, "both followed", barnBoth, "@build:owns")
			followIn(t, wk, "both followed", "ann ben rob", "ann ben")
		})
	}
	t.Run("saved over, and another of the new name made and listed", func(t *testing.T) {
		wk := twinsWiki(t)
		was, err := os.ReadFile(wk.ConfigPath())
		mustDo(t, err)
		st := followRename(t, wk, "dev", "build")
		mustDo(t, settingsfile.Write(wk.ConfigPath(), string(was)))
		followLook(wk)
		_, err = wk.MakeGroupOp(access.AsUser("rob"), "build", "")
		mustDo(t, err)
		mustDo(t, wk.SetSpaceMembers("root", "barn", entries(build, dev)))
		followEnd(t, wk, st, renameBoth)
		twinsLists(t, wk, "followed", barnBoth, "@dev:owns")
		followIn(t, wk, "followed", "ann ben rob", "ann ben")
	})
	t.Run("an older text with another, one list edited since", func(t *testing.T) {
		wk := twinsWiki(t)
		was, err := os.ReadFile(wk.ConfigPath())
		mustDo(t, err)
		st := followRename(t, wk, "dev", "build")
		mustDo(t, settingsfile.Write(wk.ConfigPath(), string(was)))
		followHand(t, wk, func(f *settingsfile.File) { f.Set("rob", "groups", "build") })
		mustDo(t, wk.SetSpaceMembers("root", "barn", entries()))
		followEnd(t, wk, st, renameBoth)
		twinsLists(t, wk, "followed", "root:owns", "@dev:owns")
		followIn(t, wk, "followed", "", "ann ben")
	})
	t.Run("an older text with another, an entry of its name taken out before", func(t *testing.T) {
		wk := twinsWiki(t)
		spacesWriteSpace(t, wk, "barn", "members = root:owns, @build:reads, @dev:writes\n")
		was, err := os.ReadFile(wk.ConfigPath())
		mustDo(t, err)
		st := followRename(t, wk, "dev", "build")
		mustDo(t, settingsfile.Write(wk.ConfigPath(), string(was)))
		followHand(t, wk, func(f *settingsfile.File) { f.Set("rob", "groups", "build") })
		followEnd(t, wk, st, renameBoth)
		twinsLists(t, wk, "followed", "root:owns, @dev:writes", "@dev:owns")
		followIn(t, wk, "followed", "ann ben", "ann ben")
	})
	t.Run("both listed where the renaming wrote nothing", func(t *testing.T) {
		wk := twinsWiki(t)
		spacesWriteSpace(t, wk, "barn", "members = root:owns\n")
		st := followRename(t, wk, "dev", "build")
		followLook(wk)
		listed(t, wk)
		followEnd(t, wk, st, renameMade) // by shed's list
		twinsLists(t, wk, "followed", barnBoth, "@build:owns")
	})
}

// Where the spaces' log can't say that an entry was taken out since, a list
// that has both names keeps the old alone: nobody is let in for want of it.
func TestATwinGoesWhereTheLogCantBeRead(t *testing.T) { // not beside others: it reads what goes to stderr
	for name, spoil := range map[string]func(t *testing.T, log string){
		"unreadable": func(t *testing.T, log string) { mustDo(t, os.Chmod(log, 0o200)) },
		"gone":       func(t *testing.T, log string) { mustDo(t, os.Remove(log)) },
		"cut":        func(t *testing.T, log string) { mustDo(t, os.Truncate(log, 0)) }, // shorter than at the change: what was in it is gone
		"a folder":   func(t *testing.T, log string) { mustDo(t, os.Remove(log)); mustDo(t, os.Mkdir(log, 0o700)) },
		"a line garbled": func(t *testing.T, log string) {
			text, err := os.ReadFile(log)
			mustDo(t, err)
			mustDo(t, os.WriteFile(log, append(text, "{\"space\":\"barn\",\"rem\n"...), 0o600))
		},
	} {
		wk := twinsWiki(t)
		st := followRename(t, wk, "dev", "build")
		followLook(wk)
		_, err := wk.MakeGroupOp(access.AsUser("rob"), "dev", "")
		mustDo(t, err)
		mustDo(t, wk.SetSpaceMembers("root", "barn", []people.SpaceEntry{{Who: "root", Role: people.SpaceOwns},
			{Who: "@build", Role: people.SpaceWrites}, {Who: "@dev", Role: people.SpaceReads}}))
		spoil(t, wk.StatePath(people.SpacesLogName))
		log := plaintest.StderrOf(t, func() { followEnd(t, wk, st, renameMade) }) // by shed's, which has the new name alone
		if !strings.Contains(log, "the spaces log can't be read") {
			t.Errorf("%s: not in the log: %q", name, log)
		}
		twinsLists(t, wk, name, "root:owns, @dev:reads", "@build:owns")
		followIn(t, wk, name, "rob", "ann ben")
	}
}

// A settings file that can't be read as settings once the change is written
// moves no entry: with both names in the lists, whichever text it is mended
// with has its people in their spaces. The renaming is said neither made nor
// not made, by the door too.
func TestAnUnreadableSettingsFileMovesNoEntry(t *testing.T) { // not beside others: it reads what goes to stderr
	const both, owns = "root:owns, @dev:writes, @build:writes", "@dev:owns, @build:owns"
	for name, spoil := range map[string]func(path string) error{
		"broken":  func(path string) error { return settingsfile.Write(path, "nonsense\n") },
		"gone":    os.Remove,
		"emptied": func(path string) error { return settingsfile.Write(path, "") },
	} {
		wk := twinsWiki(t)
		was, err := os.ReadFile(wk.ConfigPath())
		mustDo(t, err)
		st := followRename(t, wk, "dev", "build")
		followLook(wk)
		now, err := os.ReadFile(wk.ConfigPath())
		mustDo(t, err)
		mustDo(t, spoil(wk.ConfigPath()))
		log := plaintest.StderrOf(t, func() { followEnd(t, wk, st, renameUnknown) })
		if !strings.Contains(log, "may still name @dev, @build") {
			t.Errorf("%s: not in the log: %q", name, log)
		}
		twinsLists(t, wk, name, both, owns)
		for _, text := range []string{string(was), string(now)} {
			mustDo(t, settingsfile.Write(wk.ConfigPath(), text))
			followIn(t, wk, name+", mended", "ann ben", "ann ben")
		}

		end := followStep(t, wk, nil, func(f *settingsfile.File) { removeGroupInFile(f, SettingsOf(f.Text()), "build") })
		mustDo(t, spoil(wk.ConfigPath()))
		if log := plaintest.StderrOf(t, func() { wk.followLists(end) }); !strings.Contains(log, "may still name @build") {
			t.Errorf("%s, ended: not in the log: %q", name, log)
		}
		twinsLists(t, wk, name+", ended", both, owns)
	}

	wk := twinsWiki(t)
	err := groupsHoldOver(t, wk, func(_, _ string) string { return "nonsense\n" }, func() error { return twinsRename(wk) })
	if err == nil || !strings.Contains(err.Error(), "it may hold the change") {
		t.Errorf("said %v, want that the file may hold the change", err)
	}
	twinsLists(t, wk, "broken before the look", both, owns)
	if err := wk.renameSaid("ann", "dev", "build", renameFound{end: renameUnknown}); err == nil || !strings.Contains(err.Error(), "may hold the change") {
		t.Errorf("not known: said %v", err)
	}
}

// A list that can't be written once the change was looked at stops no other,
// and is said: to whoever renamed a group that isn't, where the new name may
// be left, in the log with the file. The entry left counts for no group made
// later.
func TestAListThatCantBeWrittenAfterTheLookIsSaid(t *testing.T) { // not beside others: it reads what goes to stderr
	for name, c := range map[string]struct {
		host func(old string) string
		said string
	}{
		"saved over": {func(old string) string { return old + "# a note\n" }, "Try again. @build may still be on"},
		"saved over by another build": {func(old string) string {
			f := spacesMustParse(t, old)
			f.Set("rob", "groups", "build")
			return f.Text()
		}, "name it still. @build may still be on"},
	} {
		wk := twinsWiki(t)
		shed := wk.StatePath(people.SpaceFilesDir, "shed")
		var err error
		log := plaintest.StderrOf(t, func() {
			err = groupsHoldOver(t, wk, func(old, _ string) string { // a folder there: not read or written as a file, by root neither
				if err := errors.Join(os.Rename(shed, shed+"~"), os.Mkdir(shed, 0o700)); err != nil {
					t.Error(err)
				}
				return c.host(old)
			}, func() error { return twinsRename(wk) })
		})
		if err == nil || !strings.Contains(err.Error(), c.said) {
			t.Errorf("%s: said %v, want %q in it", name, err, c.said)
		}
		if !strings.Contains(log, people.SpaceFileName("shed")+" can't be changed") {
			t.Errorf("%s: the log doesn't name the file: %q", name, log)
		}
		mustDo(t, os.Remove(shed))
		mustDo(t, os.Rename(shed+"~", shed))
		twinsLists(t, wk, name, "root:owns, @dev:writes", "@dev:owns, @build:owns")
	}
	wk := twinsWiki(t)
	spacesWriteSpace(t, wk, "shed", "members = @dev:owns, @build:owns\n") // as left
	_, err := wk.MakeGroupOp(access.AsUser("rob"), "build", "")
	mustDo(t, err)
	followIn(t, wk, "the name left made", "ann ben", "ann ben")
}

// A stop between any two steps after the write, by the lists it leaves:
// nobody is in or out who isn't by the file, now and after the next start,
// and a group or user made by a name that is left gets nothing of it.
func TestAStopBeforeTheListsFollowedMovesNoOne(t *testing.T) {
	t.Parallel()
	partly := func(t *testing.T, wk *spacesTestWiki, name string) { // barn's list written, shed's not
		t.Helper()
		h, err := wk.LockSettings()
		mustDo(t, err)
		defer h.Unlock()
		_, err = wk.rewriteSpaceMembers(h, "root", "barn", map[string]string{name: ""})
		mustDo(t, err)
	}
	t.Run("renamed", func(t *testing.T) {
		wk := twinsWiki(t)
		followRename(t, wk, "dev", "build")
		twinsLists(t, wk, "written", "root:owns, @dev:writes, @build:writes", "@dev:owns, @build:owns")
		followIn(t, wk, "written", "ann ben", "ann ben")
		partly(t, wk, "@dev")
		followIn(t, wk, "partly followed", "ann ben", "ann ben")
		_, err := wk.MakeGroupOp(access.AsUser("rob"), "dev", "")
		mustDo(t, err)
		followIn(t, wk, "the old name made", "ann ben", "ann ben")
	})
	t.Run("renamed, saved over", func(t *testing.T) {
		wk := twinsWiki(t)
		was, err := os.ReadFile(wk.ConfigPath())
		mustDo(t, err)
		followRename(t, wk, "dev", "build")
		mustDo(t, settingsfile.Write(wk.ConfigPath(), string(was)))
		followIn(t, wk, "saved over", "ann ben", "ann ben")
		partly(t, wk, "@build")
		followIn(t, wk, "partly followed", "ann ben", "ann ben")
		_, err = wk.MakeGroupOp(access.AsUser("rob"), "build", "")
		mustDo(t, err)
		followIn(t, wk, "the new name made", "ann ben", "ann ben")
	})
	t.Run("ended", func(t *testing.T) {
		wk := twinsWiki(t)
		followStep(t, wk, nil, func(f *settingsfile.File) { removeGroupInFile(f, SettingsOf(f.Text()), "dev") })
		followIn(t, wk, "written", "", "")
		partly(t, wk, "@dev")
		followIn(t, wk, "partly followed", "", "")
		_, err := wk.MakeGroupOp(access.AsUser("rob"), "dev", "")
		mustDo(t, err)
		followIn(t, wk, "made again", "", "")
	})
	t.Run("a user removed", func(t *testing.T) {
		wk := twinsWiki(t)
		spacesWriteSpace(t, wk, "barn", "members = root:owns, rob:writes\n")
		hash := wk.Settings().Users["rob"].PasswordHash
		followStep(t, wk, nil, func(f *settingsfile.File) { f.RemoveUser("rob") })
		followIn(t, wk, "written", "", "ann ben")
		mustDo(t, saveSettings(t, wk, func(f *settingsfile.File) { f.Set("rob", "password", hash) }))
		followIn(t, wk, "added again", "", "ann ben")
	})
}

// Who came in by a group is on record though the settings' lock can't be had
// again after the look, and then no entry is touched; the line comes with the
// lists' step, once.
func TestWhoCameInIsLoggedWithoutTheLock(t *testing.T) { // not beside others: it reads what goes to stderr
	wk := twinsWiki(t)
	in := followStep(t, wk, nil, func(f *settingsfile.File) { f.Set("rob", "groups", "dev") })
	followLook(wk)
	if log := followLog(t, wk); strings.Contains(log, "came_in") {
		t.Errorf("written before the lists' step: %s", log)
	}
	wk.FormatRefusal = func(string) error { return errors.New("no lock") }
	wk.followLists(in)
	if log := followLog(t, wk); strings.Count(log, `"space":"barn","came_in":["rob"]`) != 1 {
		t.Errorf("rob's coming into barn isn't logged once: %s", log)
	}
	wk.FormatRefusal = nil
	err := groupsHoldOver(t, wk, func(_, now string) string { return now + "nonsense\n" }, func() error {
		return wk.changeGroupsAsAdmin(access.AsUser("root"), func(f *settingsfile.File) error { SetGroups(f, "rob", nil); return nil })
	})
	if log := followLog(t, wk); err == nil || strings.Count(log, `"space":"barn","left":["rob"]`) != 1 {
		t.Errorf("the file unreadable at the look (%v): rob's leaving barn isn't logged once: %s", err, log)
	}
	text, err := os.ReadFile(wk.ConfigPath())
	mustDo(t, err)
	mustDo(t, settingsfile.Write(wk.ConfigPath(), strings.TrimSuffix(string(text), "nonsense\n")))
	st := followRename(t, wk, "dev", "build")
	wk.FormatRefusal = func(string) error { return errors.New("no lock") }
	log := plaintest.StderrOf(t, func() { followEnd(t, wk, st, renameUnknown) })
	wk.FormatRefusal = nil
	if !strings.Contains(log, "no lock") || !strings.Contains(log, "may still name @dev, @build") {
		t.Errorf("not in the log: %q", log)
	}
	followIn(t, wk, "no lock", "ann ben", "ann ben")
}

// A command, with no Zonewiki running, takes the entries of a name it ends
// out at once, and its lines say so alone: the entry taken out, nobody left.
func TestACommandsRemovalTakesItsEntriesOut(t *testing.T) {
	t.Parallel()
	wk := twinsWiki(t)
	spacesWriteSpace(t, wk, "barn", "members = root:owns, @dev:writes, rob:writes\n")
	was := wk.Current.Swap(nil)
	f, err := people.ReadConfigFile(wk.ConfigPath())
	mustDo(t, err)
	removeGroupInFile(f, SettingsOf(f.Text()), "dev")
	f.RemoveUser("rob")
	err = wk.SaveConfig(f)
	wk.Current.Store(was)
	mustDo(t, err)
	twinsLists(t, wk, "removed", "root:owns", "")
	log := followLog(t, wk)
	if !strings.Contains(log, `"space":"barn","removed":["@dev","rob"]`) || !strings.Contains(log, `"space":"shed","removed":["@dev"]`) || strings.Contains(log, `"left"`) {
		t.Errorf("the log: %s", log)
	}
}

// A members form opened before a renaming and sent once the new settings are
// written is refused, as its name is gone from the file, whether they have
// been looked at or not: written, it would shut the renamed group out.
func TestAnOldMembersFormDuringARenamingIsRefused(t *testing.T) {
	old := []people.SpaceEntry{{Who: "root", Role: people.SpaceOwns}, {Who: "@dev", Role: people.SpaceWrites}}
	for name, look := range map[string]bool{"before the look": false, "after the look": true} {
		t.Run(name, func(t *testing.T) {
			wk := twinsWiki(t)
			st := followRename(t, wk, "dev", "build")
			if look {
				followLook(wk)
			}
			err := wk.formSaved(access.AsUser("root"), "barn", old, "")
			if err == nil || !strings.Contains(err.Error(), "@dev") {
				t.Errorf("the old form: %v, want a refusal naming @dev", err)
			}
			followEnd(t, wk, st, renameMade)
			twinsLists(t, wk, "ended", "root:owns, @build:writes", "@build:owns")
			followIn(t, wk, "ended", "ann ben", "ann ben")
		})
	}
}

// A members form opened before a renaming and saved after another group got
// the old name is refused, asked nothing and written nothing: its @dev was
// the renamed group. So too where the new dev is on that list by then, which
// the form would give the old one's role, taking build's people off. The
// form opened again is taken.
func TestAMembersFormFromBeforeAnotherGroupGotTheNameIsRefused(t *testing.T) {
	t.Parallel()
	const opened = "root:owns, @dev:writes"
	for name, c := range map[string]struct {
		twin []people.SpaceEntry // what barn's owner gives the new dev before
		list string
	}{
		"not listed": {nil, "root:owns, @build:writes"},
		"listed": {[]people.SpaceEntry{{Who: "root", Role: people.SpaceOwns}, {Who: "@build", Role: people.SpaceWrites}, {Who: "@dev", Role: people.SpaceReads}},
			"root:owns, @build:writes, @dev:reads"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := twinsWiki(t)
			root := access.AsUser("root")
			old := entries(t, wk, "root:owns, @dev:owns")
			mustDo(t, twinsRename(wk))
			_, err := wk.MakeGroupOp(access.AsUser("rob"), "dev", "")
			mustDo(t, err)
			if c.twin != nil {
				mustDo(t, wk.SetSpaceMembers("root", "barn", c.twin))
			}
			for _, was := range []string{opened, ""} {
				err = wk.SpaceMembersOp(root, "barn", was, old, spacesSpaceMembersYes(wk, "barn", old))
				if !spacesRefusedWith(err, refusal.RefusedConflict) || err.Error() != msgSpaceListChanged.With("barn").String() {
					t.Errorf("the old form, opened with %q: %v", was, err)
				}
			}
			twinsLists(t, wk, "refused", c.list, "@build:owns")
			now := entries(t, wk, c.list+", ann:reads")
			if err := wk.formSaved(root, "barn", now, spacesSpaceMembersYes(wk, "barn", now)); err != nil {
				t.Errorf("the form opened again: %v", err)
			}
		})
	}
}
