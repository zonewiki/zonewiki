package spaces

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
)

// movedLines: who came in and left by the spaces' log, a line each in its
// order: "root: barn +rob -ben". Not of the space dev, which spacesConfig
// makes.
func movedLines(t *testing.T, wk *spacesTestWiki) string {
	t.Helper()
	var out []string
	for text := range strings.Lines(followLog(t, wk)) {
		var line people.SpaceLogLine
		mustDo(t, json.Unmarshal([]byte(text), &line))
		if len(line.CameIn)+len(line.Left) == 0 || line.Space == "dev" {
			continue
		}
		moved := line.By + ": " + line.Space
		for _, u := range line.CameIn {
			moved += " +" + u
		}
		for _, u := range line.Left {
			moved += " -" + u
		}
		out = append(out, moved)
	}
	return strings.Join(out, "; ")
}

// movedWiki: twinsWiki with board, whose list names admins, and attic,
// whose names its owner root alone.
func movedWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := twinsWiki(t)
	spacesWriteSpace(t, wk, "board", "members = admins:writes, ben:owns\n")
	spacesWriteSpace(t, wk, "attic", "members = root:owns\n")
	followLook(wk)
	return wk
}

// movedStep: followStep by the user by.
func movedStep(t *testing.T, wk *spacesTestWiki, by string, edit func(f *settingsfile.File)) *settingsStep {
	t.Helper()
	st := followStep(t, wk, nil, edit)
	st.by = by
	return st
}

// A change is logged as someone coming in or leaving only where the
// settings file has it once the lists follow: once for each, whether the
// change was looked at before or not; saved over, or taken back, nobody.
func TestAChangeSavedOverLogsNoOneMoved(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		renamed map[string]string
		edit    func(f *settingsfile.File)
		want    string
	}{
		"put in a group":     {nil, func(f *settingsfile.File) { SetGroups(f, "rob", []string{"dev"}) }, "root: barn +rob; root: shed +rob"},
		"taken out of one":   {nil, func(f *settingsfile.File) { SetGroups(f, "ben", nil) }, "root: barn -ben; root: shed -ben"},
		"made an admin":      {nil, func(f *settingsfile.File) { SetUserRole(f, "rob", people.RoleAdmin) }, "root: board +rob"},
		"disabled":           {nil, func(f *settingsfile.File) { SetUserDisabled(f, "ben", true) }, "root: barn -ben; root: shed -ben"},
		"a user removed":     {nil, func(f *settingsfile.File) { f.RemoveUser("ben") }, "root: barn -ben; root: shed -ben"},
		"a group ended":      {nil, func(f *settingsfile.File) { removeGroupInFile(f, SettingsOf(f.Text()), "dev") }, ""}, // its entries' lines say it
		"a group renamed":    {map[string]string{"dev": "build"}, func(f *settingsfile.File) { RenameGroupInFile(f, SettingsOf(f.Text()), "dev", "build") }, ""},
		"a user in no space": {nil, func(f *settingsfile.File) { SetGroups(f, "rob", []string{"other"}) }, ""},
	} {
		for when, over := range map[string]bool{"in effect": false, "in effect, not looked at": false, "saved over": true, "saved over, not looked at": true} {
			t.Run(name+", "+when, func(t *testing.T) {
				t.Parallel()
				wk := movedWiki(t)
				was, err := os.ReadFile(wk.ConfigPath())
				mustDo(t, err)
				st := followStep(t, wk, c.renamed, c.edit)
				want := c.want
				if over {
					mustDo(t, settingsfile.Write(wk.ConfigPath(), string(was)))
					want = ""
				}
				if !strings.Contains(when, "not looked at") {
					followLook(wk)
				}
				wk.followLists(st)
				followLook(wk)
				if got := movedLines(t, wk); got != want {
					t.Errorf("logged %q, want %q", got, want)
				}
			})
		}
	}
}

// Another's change made onto one before the lists followed it: each is
// logged with whom it moved, by who made it, whichever's step comes first.
func TestAChangeWithAnothersOnTopIsLoggedByEach(t *testing.T) {
	t.Parallel()
	for _, turned := range []bool{false, true} {
		wk := movedWiki(t)
		first := movedStep(t, wk, "root", func(f *settingsfile.File) { SetGroups(f, "rob", []string{"dev"}) })
		second := movedStep(t, wk, "ann", func(f *settingsfile.File) { SetGroups(f, "ben", nil) })
		steps := []*settingsStep{first, second}
		want := "root: barn +rob; root: shed +rob; ann: barn -ben; ann: shed -ben"
		if turned {
			slices.Reverse(steps)
			want = "ann: barn -ben; ann: shed -ben; root: barn +rob; root: shed +rob"
		}
		for _, st := range steps {
			wk.followLists(st)
		}
		if got := movedLines(t, wk); got != want {
			t.Errorf("turned %v: logged %q, want %q", turned, got, want)
		}
	}
}

// Someone else's change by hand in the same moment isn't logged as this
// one's: of two people put in the group only the one this change put there.
func TestAHandEditOnTopIsNotLoggedAsTheChange(t *testing.T) {
	t.Parallel()
	wk := movedWiki(t)
	st := followStep(t, wk, nil, func(f *settingsfile.File) { SetGroups(f, "rob", []string{"dev"}) })
	followHand(t, wk, func(f *settingsfile.File) {
		SetGroups(f, "root", []string{"dev"})
		SetGroups(f, "ben", nil)
	})
	wk.followLists(st)
	if got := movedLines(t, wk); got != "root: barn +rob; root: shed +rob" {
		t.Errorf("logged %q", got)
	}
}

// Of a change that a host's edit took back in part, only what is left is
// logged: who it put in a group, or who it took out of one.
func TestAChangeSavedOverInPartLogsTheRest(t *testing.T) {
	t.Parallel()
	for want, c := range map[string]struct {
		user   string
		groups []string
	}{
		"root: barn -ben; root: shed -ben": {"rob", nil},
		"root: barn +rob; root: shed +rob": {"ben", []string{"dev"}},
	} {
		wk := movedWiki(t)
		st := followStep(t, wk, nil, func(f *settingsfile.File) {
			SetGroups(f, "rob", []string{"dev"})
			SetGroups(f, "ben", nil)
		})
		followHand(t, wk, func(f *settingsfile.File) { SetGroups(f, c.user, c.groups) })
		wk.followLists(st)
		if got := movedLines(t, wk); got != want {
			t.Errorf("%s put back: logged %q, want %q", c.user, got, want)
		}
	}
}

// Where the settings file can't be read as settings once the change is
// written, who it moved is logged as if it were made: unreadable is never
// "nobody came in".
func TestWhoIsLetInIsLoggedWhereTheFileCantBeRead(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(path string) error{
		"broken":  func(path string) error { return settingsfile.Write(path, "nonsense\n") },
		"gone":    os.Remove,
		"emptied": func(path string) error { return settingsfile.Write(path, "") },
	} {
		wk := movedWiki(t)
		st := followStep(t, wk, nil, func(f *settingsfile.File) { SetGroups(f, "rob", []string{"dev"}) })
		followLook(wk)
		mustDo(t, spoil(wk.ConfigPath()))
		wk.followLists(st)
		if got := movedLines(t, wk); got != "root: barn +rob; root: shed +rob" {
			t.Errorf("%s: logged %q", name, got)
		}
	}
}

// A group made anew by the name of one just ended, or renamed, and put on
// the list of a space the old one was never on: nobody of the old one's
// "left" that space, whose members would read their names.
func TestAGroupMadeAgainLogsNoOneOfTheOldOneAsLeft(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(wk *spacesTestWiki) *settingsStep{
		"ended": func(wk *spacesTestWiki) *settingsStep {
			return followStep(t, wk, nil, func(f *settingsfile.File) { removeGroupInFile(f, SettingsOf(f.Text()), "dev") })
		},
		"renamed": func(wk *spacesTestWiki) *settingsStep { return followRename(t, wk, "dev", "build") },
	} {
		wk := movedWiki(t)
		st := change(wk)
		followLook(wk)
		_, err := wk.MakeGroupOp(access.AsUser("rob"), "dev", "")
		mustDo(t, err)
		mustDo(t, wk.SetSpaceMembers("root", "attic", []people.SpaceEntry{{Who: "root", Role: people.SpaceOwns}, {Who: "@dev", Role: people.SpaceReads}}))
		wk.followLists(st)
		if got := movedLines(t, wk); strings.Contains(got, "attic") {
			t.Errorf("%s: logged %q", name, got)
		}
	}
}

// The same where the settings file can't be read by then: the spaces' log
// has the entry as a later one. Who else the change moved is logged, and
// with no group made anew those who left the lists that had the old one.
func TestAnEndedGroupsPeopleAreNotNamedWhereTheFileCantBeRead(t *testing.T) { // not beside others: what it logs goes to stderr
	ended := func(t *testing.T, wk *spacesTestWiki) *settingsStep {
		return followStep(t, wk, nil, func(f *settingsfile.File) {
			removeGroupInFile(f, SettingsOf(f.Text()), "dev")
			SetUserRole(f, "rob", people.RoleAdmin)
			f.RemoveUser("ben") // on board's list by name
		})
	}
	renamed := func(t *testing.T, wk *spacesTestWiki) *settingsStep { return followRename(t, wk, "dev", "build") }
	for name, c := range map[string]struct {
		change func(t *testing.T, wk *spacesTestWiki) *settingsStep
		anew   bool
		want   string
	}{
		"ended, made anew":   {ended, true, "root: board +rob -ben; root: main -ben"},
		"ended":              {ended, false, "root: barn -ann -ben; root: board +rob -ben; root: main -ben; root: shed -ann -ben"},
		"renamed, made anew": {renamed, true, ""},
	} {
		for how, spoil := range map[string]func(path string) error{
			"broken": func(path string) error { return settingsfile.Write(path, "nonsense\n") },
			"gone":   os.Remove,
		} {
			wk := movedWiki(t)
			st := c.change(t, wk)
			followLook(wk)
			if c.anew {
				_, err := wk.MakeGroupOp(access.AsUser("root"), "dev", "")
				mustDo(t, err)
				mustDo(t, wk.SetSpaceMembers("root", "attic", []people.SpaceEntry{{Who: "root", Role: people.SpaceOwns}, {Who: "@dev", Role: people.SpaceReads}}))
			}
			mustDo(t, spoil(wk.ConfigPath()))
			plaintest.StderrOf(t, func() { wk.followLists(st) })
			if got := movedLines(t, wk); got != c.want {
				t.Errorf("%s, the file %s: logged %q, want %q", name, how, got, c.want)
			}
		}
	}
}

// The naming by /setup logs that the first admin came into the main space,
// once; refused and taken back it logs nobody, and leaves no log, whether
// there was a settings file before or not.
func TestTheNamingLogsTheFirstAdminOnce(t *testing.T) {
	t.Parallel()
	spacesOnDiskOnly(t, "a wiki named with its git repository there")
	for _, refused := range []bool{false, true} {
		for _, there := range []bool{false, true} {
			wk := namingReloadWiki(t)
			if refused {
				namingReloadFolderAt(t, wk.GrantsPath())
			}
			if there {
				mustDo(t, settingsfile.Write(wk.ConfigPath(), "# settings\n"))
			} else if err := os.Remove(wk.ConfigPath()); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			err := namingReloadSetup(wk)
			want := "alice: main +alice"
			if refused {
				want = ""
			}
			if got := movedLines(t, wk); (err != nil) != refused || got != want {
				t.Errorf("refused %v, a file before %v: %v, logged %q, want %q", refused, there, err, got, want)
			}
		}
	}
}

// The first admin in effect, and the settings file gone or emptied before
// the lists followed: that they came in is logged all the same.
func TestTheFirstAdminIsLoggedWhereTheFileIsLost(t *testing.T) {
	t.Parallel()
	spacesOnDiskOnly(t, "a wiki named with its git repository there")
	for name, lose := range map[string]func(path string) error{
		"gone":    os.Remove,
		"emptied": func(path string) error { return settingsfile.Write(path, "") },
	} {
		wk := namingReloadWiki(t)
		mustDo(t, settingsfile.Write(wk.ConfigPath(), "# settings\n"))
		mustDo(t, wk.WriteMainSpace(""))
		st := movedStep(t, wk, "alice", func(f *settingsfile.File) {
			f.Set("alice", "password", people.HashPassword("alice-pw"))
			f.Set("alice", "role", "admin")
		})
		followLook(wk)
		mustDo(t, lose(wk.ConfigPath()))
		wk.followLists(st)
		if got := movedLines(t, wk); wk.Settings().Users["alice"] == nil || got != "alice: main +alice" {
			t.Errorf("%s: logged %q", name, got)
		}
	}
}

// A renaming that holds but whose new name was taken off some lists (the
// spaces' log cut since: twinsJudged) isn't answered as made and no more:
// who renamed the group is told (ErrRenamedLost), and nothing is said to be
// taken off.
func TestARenamingThatLostSomeListsIsSaid(t *testing.T) { // not beside others: it reads what goes to stderr
	for _, cut := range []bool{false, true} {
		wk := twinsWiki(t)
		st := followRename(t, wk, "dev", "build")
		followLook(wk)
		_, err := wk.MakeGroupOp(access.AsUser("rob"), "dev", "")
		mustDo(t, err)
		mustDo(t, wk.SetSpaceMembers("root", "barn", []people.SpaceEntry{{Who: "root", Role: people.SpaceOwns},
			{Who: "@build", Role: people.SpaceWrites}, {Who: "@dev", Role: people.SpaceReads}}))
		if cut {
			mustDo(t, os.Truncate(wk.StatePath(people.SpacesLogName), 0))
		}
		var found renameFound
		plaintest.StderrOf(t, func() { found = wk.followLists(st) })
		err = wk.renameSaid("ann", "dev", "build", found)
		if !cut && err != nil {
			t.Errorf("no list lost: said %v", err)
		}
		if cut && !errors.Is(err, ErrRenamedLost) {
			t.Errorf("barn lost @build: said %v", err)
		}
		found.stuck = true // a list that couldn't be written keeps the renamed group's name: rightly
		if err := wk.renameSaid("ann", "dev", "build", found); cut && err != ErrRenamedLost {
			t.Errorf("another list stuck: said %v", err)
		}
	}
}

// movedGroups: movedWiki with the living group other (ann, ben and rob).
func movedGroups(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := movedWiki(t)
	followHand(t, wk, func(f *settingsfile.File) {
		SetGroups(f, "ann", []string{"dev", "other"})
		SetGroups(f, "ben", []string{"dev", "other"})
		SetGroups(f, "rob", []string{"other"})
	})
	followLook(wk)
	return wk
}

// A group its owner puts on a list between the write of a change and the
// lists' step was not on it before the change: whom the change took out of
// the group didn't leave that space, and nobody came into it by the change,
// neither whom it put in the group nor who was in it all along. Its line
// "added" says it. A list that had the group has its lines as ever.
func TestAGroupListedSinceTheChangeMovesNoOneThere(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		edit func(f *settingsfile.File)
		had  string
	}{
		"taken out": {func(f *settingsfile.File) { SetGroups(f, "rob", nil) }, "root: yard -rob"},
		"put in":    {func(f *settingsfile.File) { SetGroups(f, "root", []string{"other"}) }, "root: yard +root"},
	} {
		wk := movedGroups(t)
		spacesWriteSpace(t, wk, "yard", "members = ben:owns, @other:reads\n")
		spacesWriteSpace(t, wk, "attic", "members = ben:owns\n")
		followLook(wk)
		st := followStep(t, wk, nil, c.edit)
		followLook(wk)
		mustDo(t, wk.SetSpaceMembers("ben", "attic", entries(t, wk, "ben:owns, @other:reads")))
		wk.followLists(st)
		if got := movedLines(t, wk); got != c.had {
			t.Errorf("%s: logged %q, want %q", name, got, c.had)
		}
	}
}

// Someone taken out of a group and put on the list by name since is in the
// space: they didn't leave it.
func TestWhoIsListedByNameSinceDidNotLeave(t *testing.T) {
	t.Parallel()
	wk := movedWiki(t)
	st := followStep(t, wk, nil, func(f *settingsfile.File) { SetGroups(f, "ben", nil) })
	followLook(wk)
	mustDo(t, wk.SetSpaceMembers("root", "barn", entries(t, wk, "root:owns, @dev:writes, ben:reads")))
	wk.followLists(st)
	if got := movedLines(t, wk); got != "root: shed -ben" {
		t.Errorf("logged %q", got)
	}
}

// A group ended, and others put under its name by hand before the lists
// followed: its entries stay, as the file has the name, and its people left
// the spaces that had them.
func TestAnEndedGroupsPeopleLeaveThoughItsNameIsGivenByHand(t *testing.T) {
	t.Parallel()
	wk := movedWiki(t)
	st := followStep(t, wk, nil, func(f *settingsfile.File) { removeGroupInFile(f, SettingsOf(f.Text()), "dev") })
	followHand(t, wk, func(f *settingsfile.File) { SetGroups(f, "rob", []string{"dev"}) })
	wk.followLists(st)
	if got := movedLines(t, wk); got != "root: barn -ann -ben; root: shed -ann -ben" {
		t.Errorf("logged %q", got)
	}
}

// Where the spaces' log can't say what was listed since the change, nobody
// is said to have left by way of a group, which the server's log says; who
// came in is logged all the same. A log that wasn't there yet says that
// nothing was.
func TestNoOneIsSaidToHaveLeftWhereTheLogCantBeRead(t *testing.T) { // not beside others: it reads what goes to stderr
	const garbled = "{\"space\":\"attic\",\"add\n"
	logEdited := func(log string, edit func(text string) string) error {
		text, err := os.ReadFile(log)
		if err != nil {
			return err
		}
		return os.WriteFile(log, []byte(edit(string(text))), 0o600)
	}
	for name, c := range map[string]struct {
		spoil func(log string) error
		want  string
	}{
		"cut":  {func(log string) error { return os.Truncate(log, 0) }, "root: barn +rob; root: shed +rob"},
		"gone": {os.Remove, "root: barn +rob; root: shed +rob"},
		"a line garbled": {func(log string) error { return logEdited(log, func(text string) string { return text + garbled }) },
			"root: barn +rob; root: shed +rob"},
		"the lock not had": {func(string) error { return nil }, "root: barn +rob; root: shed +rob"},
		"not there yet":    {nil, "root: barn +rob -ben; root: shed +rob -ben"},
	} {
		wk := movedWiki(t)
		path := wk.StatePath(people.SpacesLogName)
		if mustDo(t, wk.SetSpaceMembers("root", "attic", entries(t, wk, "root:owns, rob:reads"))); c.spoil == nil {
			mustDo(t, os.Remove(path))
		}
		st := followStep(t, wk, nil, func(f *settingsfile.File) {
			SetGroups(f, "rob", []string{"dev"})
			SetGroups(f, "ben", nil)
		})
		followLook(wk)
		if c.spoil != nil {
			mustDo(t, c.spoil(path))
		}
		if name == "the lock not had" {
			wk.FormatRefusal = func(string) error { return errors.New("no lock") }
		}
		log := plaintest.StderrOf(t, func() { wk.followLists(st) })
		wk.FormatRefusal = nil
		mustDo(t, logEdited(path, func(text string) string { return strings.Replace(text, garbled, "", 1) })) // movedLines reads every line
		if got := movedLines(t, wk); got != c.want {
			t.Errorf("%s: logged %q, want %q", name, got, c.want)
		}
		if strings.Contains(log, "who left a space by way of a group or of admins") != (c.spoil != nil) {
			t.Errorf("%s: the server's log says %q", name, log)
		}
	}
}

// A line of the log cut off before the change (a power cut) says nothing
// of what was listed since, so it keeps nobody's leaving from the log: the
// next line goes on its own.
func TestALineCutOffBeforeTheChangeIsNoneSince(t *testing.T) {
	t.Parallel()
	const cutOff = "{\"space\":\"attic\",\"add"
	wk := movedGroups(t)
	spacesWriteSpace(t, wk, "yard", "members = ben:owns, @other:reads\n")
	spacesWriteSpace(t, wk, "attic", "members = ben:owns\n")
	followLook(wk)
	path := wk.StatePath(people.SpacesLogName)
	mustDo(t, os.WriteFile(path, []byte(cutOff), 0o600))
	st := followStep(t, wk, nil, func(f *settingsfile.File) { SetGroups(f, "rob", nil) })
	followLook(wk)
	mustDo(t, wk.SetSpaceMembers("ben", "attic", entries(t, wk, "ben:owns, @other:reads")))
	wk.followLists(st)
	text, err := os.ReadFile(path)
	mustDo(t, err)
	mustDo(t, os.WriteFile(path, []byte(strings.TrimPrefix(string(text), cutOff+"\n")), 0o600)) // movedLines reads every line
	if got := movedLines(t, wk); got != "root: yard -rob" {
		t.Errorf("logged %q", got)
	}
}

// Nor by way of admins, which may have been put on the list since as a
// group may: its members would read who was an admin.
func TestNoOneIsSaidToHaveLeftAsAnAdminWhereTheLogCantBeRead(t *testing.T) { // not beside others: what it logs goes to stderr
	for _, cut := range []bool{false, true} {
		wk := movedWiki(t)
		followHand(t, wk, func(f *settingsfile.File) { SetUserRole(f, "rob", people.RoleAdmin) })
		followLook(wk)
		mustDo(t, wk.SetSpaceMembers("root", "attic", entries(t, wk, "root:owns, ann:reads")))
		st := followStep(t, wk, nil, func(f *settingsfile.File) { SetUserRole(f, "rob", people.RoleEditor) })
		followLook(wk)
		mustDo(t, wk.SetSpaceMembers("root", "attic", entries(t, wk, "root:owns, admins:reads")))
		want := "root: board -rob"
		if cut {
			mustDo(t, os.Truncate(wk.StatePath(people.SpacesLogName), 0))
			want = ""
		}
		plaintest.StderrOf(t, func() { wk.followLists(st) })
		if got := movedLines(t, wk); got != want {
			t.Errorf("cut %v: logged %q, want %q", cut, got, want)
		}
	}
}
