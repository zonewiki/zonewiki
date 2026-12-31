package spaces

import (
	"errors"
	"fmt"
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

// followStep: the change edit makes, by the user by ("": a command), written
// with all it does in the lists before a look at it.
func followStep(t *testing.T, wk *spacesTestWiki, by string, renamed map[string]string, edit func(f *settingsfile.File)) *settingsStep {
	t.Helper()
	f, err := people.ReadConfigFile(wk.ConfigPath())
	mustDo(t, err)
	edit(f)
	st, err := wk.saveConfig(f, by, renamed)
	mustDo(t, err)
	return st
}

// followRename: dev renamed to build in the settings file f, and what
// saveConfig is told of it.
func followRename(f *settingsfile.File) { RenameGroupInFile(f, SettingsOf(f.Text()), "dev", "build") }

var followRenamed = map[string]string{"dev": "build"}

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

// A list that can't be written once the settings are stops no other, nor the
// change, and the log names the file. The entry left counts for no one, and
// for no group made later.
func TestAListThatCantBeWrittenAfterTheSettingsIsSaid(t *testing.T) { // not beside others: it reads what goes to stderr
	wk := twinsWiki(t)
	shed := wk.StatePath(people.SpaceFilesDir, "shed")
	staged := false
	wk.Clock = func() time.Time { // a folder there: not written as a file, by root neither
		if !staged && spacesMembersOf(t, wk, "barn") == "root:owns, @build:writes" {
			staged = true
			mustDo(t, errors.Join(os.Rename(shed, shed+"~"), os.Mkdir(shed, 0o700)))
		}
		return time.Now()
	}
	var err error
	log := plaintest.StderrOf(t, func() { err = twinsRename(wk) })
	if !staged || err != nil {
		t.Errorf("staged %v, said %v; want it made", staged, err)
	}
	if !strings.Contains(log, people.SpaceFileName("shed")+" can't be changed") {
		t.Errorf("the log doesn't name the file: %q", log)
	}
	mustDo(t, errors.Join(os.Remove(shed), os.Rename(shed+"~", shed)))
	twinsLists(t, wk, "renamed", "root:owns, @build:writes", "@dev:owns, @build:owns")
	twinsPeople(t, wk, "renamed")
	_, err = wk.MakeGroupOp(access.AsUser("rob"), "dev", "")
	mustDo(t, err)
	followIn(t, wk, "the name left made", "ann ben", "ann ben")
}

// followStopped: do cut off where the clock is asked for the nth time, as
// it is right before each list is written (rewriteSpaceMembers) and each
// line of who came and left (logPeopleMoved); false
// where it isn't asked so often.
func followStopped(wk *spacesTestWiki, n int, do func()) (stopped bool) {
	wk.Clock = func() time.Time {
		if n--; n == 0 {
			panic("stopped")
		}
		return time.Now()
	}
	defer func() {
		wk.Clock = time.Now
		if r := recover(); r != nil {
			if stopped = r == "stopped"; !stopped {
				panic(r)
			}
		}
	}()
	do()
	return false
}

// A stop at any step of a change, by the browser and by a command: nobody is
// in or out who isn't by the settings file, now and after the next start, and
// a group or user made by a name that is left gets nothing of it.
func TestAStopAtAnyStepMovesNoOne(t *testing.T) {
	t.Parallel()
	const all = "ann ben"
	made := func(name string) func(t *testing.T, wk *spacesTestWiki) {
		return func(t *testing.T, wk *spacesTestWiki) {
			_, err := wk.MakeGroupOp(access.AsUser("rob"), name, "")
			mustDo(t, err)
		}
	}
	for name, c := range map[string]struct {
		barn    string
		renamed map[string]string
		edit    func(f *settingsfile.File)
		stops   int                                    // for each of the four lists at each step (dev, main, barn, shed), and each line of who left
		was, is [2]string                              // whom barn and shed take in by the settings before and after
		old     func(t *testing.T, wk *spacesTestWiki) // makes a name left where the settings are the old ones
		now     func(t *testing.T, wk *spacesTestWiki) // and where they are the new ones
	}{
		"renamed": {"root:owns, @dev:writes, @build:reads", followRenamed, followRename,
			12, [2]string{all, all}, [2]string{all, all}, made("build"), made("dev")},
		"ended": {"root:owns, @dev:writes", nil, func(f *settingsfile.File) { removeGroupInFile(f, SettingsOf(f.Text()), "dev") },
			4, [2]string{all, all}, [2]string{}, nil, made("dev")},
		"a user removed": {"root:owns, ben:writes", nil, func(f *settingsfile.File) { f.RemoveUser("ben") },
			6, [2]string{"ben", all}, [2]string{"", "ann"}, nil, func(t *testing.T, wk *spacesTestWiki) {
				hash := wk.Settings().Users["rob"].PasswordHash
				mustDo(t, saveSettings(t, wk, func(f *settingsfile.File) { f.Set("ben", "password", hash) }))
			}},
	} {
		for _, by := range []string{"root", ""} {
			t.Run(name+" by "+by, func(t *testing.T) {
				t.Parallel()
				for n := 1; ; n++ {
					wk := twinsWiki(t)
					spacesWriteSpace(t, wk, "barn", "members = "+c.barn+"\n")
					was, err := os.ReadFile(wk.ConfigPath())
					mustDo(t, err)
					if !followStopped(wk, n, func() {
						st := followStep(t, wk, by, c.renamed, c.edit)
						followLook(wk)
						wk.oldNamesOut(st)
					}) {
						if n != c.stops+1 {
							t.Errorf("%d stops, want %d", n-1, c.stops)
						}
						return
					}
					when, in, leave := fmt.Sprintf("stop %d", n), c.was, c.old
					if now, err := os.ReadFile(wk.ConfigPath()); err != nil || string(now) != string(was) {
						in, leave = c.is, c.now
					}
					followIn(t, wk, when, in[0], in[1])
					if leave == nil {
						t.Fatalf("%s: a list changed before the settings", when)
					}
					leave(t, wk)
					followIn(t, wk, when+", the name left made", in[0], in[1])
				}
			})
		}
	}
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
			followStep(t, wk, "root", followRenamed, followRename)
			if look {
				followLook(wk)
			}
			err := wk.formSaved(access.AsUser("root"), "barn", old, "")
			if err == nil || !strings.Contains(err.Error(), "@dev") {
				t.Errorf("the old form: %v, want a refusal naming @dev", err)
			}
			twinsLists(t, wk, "ended", "root:owns, @dev:writes, @build:writes", "@dev:owns, @build:owns")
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
