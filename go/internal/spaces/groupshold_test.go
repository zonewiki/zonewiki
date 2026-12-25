package spaces

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/settingsfile"
)

// What a change of the groups set is looked for in the settings in effect
// after it, and nothing else: another's change that came since, or a user
// gone since, doesn't make it one that wasn't made; the settings as they
// were do, whichever part of a group it set.
func TestAChangeOfTheGroupsHoldsWhereWhatItSetIsSo(t *testing.T) {
	t.Parallel()
	was := userSection("root", "role = admin\n") + userSection("ann", "groups = dev\n") + userSection("ben", "") +
		"[group dev]\nowners = ann\n[group all]\nincludes = dev\n"
	if s := SettingsOf(was); len(s.Users) != 3 {
		t.Fatal("the settings have an error: nothing is compared")
	}
	with := func(text string, edit func(f *settingsfile.File)) string {
		f := spacesMustParse(t, text)
		edit(f)
		return f.Text()
	}
	for name, c := range map[string]struct {
		change func(f *settingsfile.File) // on was
		since  func(f *settingsfile.File) // another's, on what the change made
		want   bool
	}{
		"someone put in": {func(f *settingsfile.File) { f.Set("ben", "groups", "dev") }, nil, true},
		"another put in since": {func(f *settingsfile.File) { f.Set("ben", "groups", "dev") },
			func(f *settingsfile.File) { f.Set("root", "groups", "dev"); f.Set("ben", "groups", "dev, ops") }, true},
		"someone put in, gone since": {func(f *settingsfile.File) { f.Set("ben", "groups", "dev") },
			func(f *settingsfile.File) { f.RemoveUser("ben") }, true},
		"someone put in, taken out since": {func(f *settingsfile.File) { f.Set("ben", "groups", "dev") },
			func(f *settingsfile.File) { f.Unset("ben", "groups") }, false},
		"in one more, off the other since": {func(f *settingsfile.File) { f.Set("ann", "groups", "dev, ops") },
			func(f *settingsfile.File) { f.Set("ann", "groups", "ops") }, true},
		"someone taken out": {func(f *settingsfile.File) { f.Unset("ann", "groups") }, nil, true},
		"someone taken out, put in since": {func(f *settingsfile.File) { f.Unset("ann", "groups") },
			func(f *settingsfile.File) { f.Set("ann", "groups", "dev") }, false},
		"an owner": {func(f *settingsfile.File) { SetOwners(f, "dev", []string{"ben"}) }, nil, true},
		"an owner, gone since": {func(f *settingsfile.File) { SetOwners(f, "dev", []string{"ann", "ben"}) },
			func(f *settingsfile.File) { RemoveUserInFile(f, "ben") }, true},
		"an owner, another since": {func(f *settingsfile.File) { SetOwners(f, "dev", []string{"ben"}) },
			func(f *settingsfile.File) { SetOwners(f, "dev", []string{"ben", "root"}) }, true},
		"what it includes": {func(f *settingsfile.File) { SetIncludes(f, "all", nil) }, nil, true},
		"what it includes, put back since": {func(f *settingsfile.File) { SetIncludes(f, "all", nil) },
			func(f *settingsfile.File) { SetIncludes(f, "all", []string{"dev"}) }, false},
		"a new name": {func(f *settingsfile.File) { RenameGroupInFile(f, SettingsOf(f.Text()), "dev", "build") }, nil, true},
		"ended":      {func(f *settingsfile.File) { removeGroupInFile(f, SettingsOf(f.Text()), "dev") }, nil, true},
	} {
		made := with(was, c.change)
		now := made
		if c.since != nil {
			now = with(made, c.since)
		}
		if got := groupsHold(SettingsOf(was), SettingsOf(made), SettingsOf(now)); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		if groupsHold(SettingsOf(was), SettingsOf(made), SettingsOf(was)) {
			t.Errorf("%s: said so in the settings from before it", name)
		}
	}
	if s := SettingsOf(was); !groupsHold(s, s, s) {
		t.Error("a change that set nothing isn't so")
	}
}

// Who is removed owns no group after it, also where the file was whole only
// without their section: whoever is added by the name later owns none.
func TestAUserRemovedFromAFileOwnsNothing(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"", "role = boss\n", "email = ann@example.com\n"} {
		f := spacesMustParse(t, userSection("ann", "role = admin\nemail = ann@example.com\n")+userSection("ben", "")+"[group dev]\nowners = ann, ben\n[group ops]\nowners = ben\nid = 9f2c41d07ab35e68\n")
		f.Lines = strings.Split(strings.Replace(f.Text(), "[user ben]\n", "[user ben]\n"+line, 1), "\n")
		if broken := settingsError(f.Text()) != nil; broken != (line != "") {
			t.Fatalf("%q: broken %v", line, broken)
		}
		RemoveUserInFile(f, "ben")
		if s := SettingsOf(f.Text()); len(s.Users) != 1 || !slices.Equal(s.Owners["dev"], []string{"ann"}) || len(s.Owners["ops"]) != 0 {
			t.Errorf("with %q, ben removed: the owners are %v", line, s.Owners)
		}
	}
}

// groupsHoldOver makes change while the host's text, made by host of the
// settings file's before the change (old) and with it (now), is written over
// it before Zonewiki takes it up.
func groupsHoldOver(t *testing.T, wk *spacesTestWiki, host func(old, now string) string, change func() error) error {
	t.Helper()
	read := func() string {
		b, err := os.ReadFile(wk.ConfigPath())
		if err != nil {
			t.Error(err)
		}
		return string(b)
	}
	old, written := read(), make(chan error, 1)
	wk.ReloadMu.Lock() // the change's look waits for it
	go func() {
		defer wk.ReloadMu.Unlock()
		end := time.Now().Add(time.Minute)
		for read() == old && time.Now().Before(end) {
			time.Sleep(time.Millisecond)
		}
		written <- settingsfile.Write(wk.ConfigPath(), host(old, read()))
	}()
	err := change()
	if werr := <-written; werr != nil {
		t.Fatal(werr)
	}
	return err
}

// A renaming or an end saved over leaves the spaces' lists as they were, and
// is made by trying again, as its words say; so is a renaming saved over by a
// text with another group of the new name told apart from one made, whoever
// of its people left it right after.
func TestAGroupsChangeSavedOverLeavesTheLists(t *testing.T) {
	t.Parallel()
	const over = "not changed: the settings were changed at the same time. Try again."
	const both = "There is a group build in the settings now, and a group dev too. See on Groups who is in them; the spaces' member lists that named @dev name it still."
	older := func(old, _ string) string { return old + "# a note\n" }
	put := func(name, groups string) func(string) string {
		return func(text string) string {
			f := spacesMustParse(t, text)
			f.Set(name, "groups", groups)
			return f.Text()
		}
	}
	onOld := func(edit func(string) string) func(old, now string) string {
		return func(old, _ string) string { return edit(old) }
	}
	since := func(edit func(string) string) func(old, now string) string {
		return func(_, now string) string { return edit(now) }
	}
	rename := twinsRename
	end := func(wk *spacesTestWiki) error { return wk.RemoveGroupOp(access.AsUser("ann"), "dev", "") }
	lastOut := func(wk *spacesTestWiki) error {
		return wk.changeGroupsAsAdmin(access.AsUser("root"), func(f *settingsfile.File) error {
			SetGroups(f, "ann", nil)
			SetGroups(f, "ben", nil)
			SetOwners(f, "dev", nil)
			return nil
		})
	}
	const wasBarn, wasShed = "root:owns, @dev:writes", "@dev:owns"
	const newBarn, newShed = "root:owns, @build:writes", "@build:owns"
	for name, c := range map[string]struct {
		change           func(wk *spacesTestWiki) error
		host             func(old, now string) string
		said             string // "": it is made
		barn, shed       string
		again, againShed string // after the same change once more; "": it is refused, the name taken
	}{
		"renamed, saved over": {rename, older, over, wasBarn, wasShed, newBarn, newShed},
		"renamed, saved over by another group of the new name": {rename, onOld(put("rob", "build")), both, wasBarn, wasShed, "", ""},
		"renamed, saved over by another with all its people": {rename, onOld(func(text string) string {
			return put("ann", "dev, build")(put("ben", "dev, build")(text))
		}), both, wasBarn, wasShed, "", ""},
		"renamed, one left since": {rename, since(func(text string) string {
			f := spacesMustParse(t, text)
			f.Unset("ann", "groups")
			return f.Text()
		}), "", newBarn, newShed, "", ""},
		"renamed, the old name made by hand since": {rename, since(put("rob", "dev")), both, wasBarn, wasShed, "", ""},
		"ended, saved over":                        {end, older, over, wasBarn, wasShed, "root:owns", ""},
		"the last one out, saved over":             {lastOut, older, over, wasBarn, wasShed, "root:owns", ""},
	} {
		t.Run(name, func(t *testing.T) {
			wk := twinsWiki(t)
			err := groupsHoldOver(t, wk, c.host, func() error { return c.change(wk) })
			if c.said == "" && err != nil || c.said != "" && (err == nil || err.Error() != c.said) {
				t.Errorf("said %v, want %q", err, c.said)
			}
			twinsLists(t, wk, "saved over", c.barn, c.shed)
			if c.again == "" {
				return
			}
			mustDo(t, c.change(wk))
			twinsLists(t, wk, "tried again", c.again, c.againShed)
		})
	}
}

// Who left is told by the file that the change was made on: someone put in a
// group by hand, not in effect yet, and taken out by an admin, is looked for
// when the file saved over the change has them in it.
func TestOneTakenOutBeforeTheirGroupWasInEffectIsLookedFor(t *testing.T) {
	t.Parallel()
	text := spacesEntriesUser("root", "role = admin\n") + spacesEntriesUser("ben", "")
	wk, _ := spacesConfig(t, text)
	put := spacesMustParse(t, text)
	put.Set("ben", "groups", "dev")
	if err := settingsfile.Write(wk.ConfigPath(), put.Text()); err != nil {
		t.Fatal(err)
	}
	err := groupsHoldOver(t, wk, func(old, _ string) string { return old + "# a note\n" }, func() error {
		return wk.changeGroupsAsAdmin(access.AsUser("root"), func(f *settingsfile.File) error { SetGroups(f, "ben", nil); return nil })
	})
	if err == nil || !strings.Contains(err.Error(), "not changed") || !wk.Settings().MemberOf("ben", "dev") {
		t.Errorf("said %v, ben in dev %v", err, wk.Settings().MemberOf("ben", "dev"))
	}
}
