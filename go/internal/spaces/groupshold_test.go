package spaces

import (
	"os"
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
			func(f *settingsfile.File) { DropOwner(f, "ben"); f.RemoveUser("ben") }, true},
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

// A renaming or an end saved over says what the spaces' lists may name by
// then; a renaming whose new name is a group's is made, whoever of its people
// left it, or took its old name, right after: told that it is no group, its
// owner would take the lists off a group that there is.
func TestAGroupsChangeSavedOverSaysWhatTheListsName(t *testing.T) {
	t.Parallel()
	older := func(old, _ string) string { return old + "# a note\n" }
	since := func(edit func(f *settingsfile.File)) func(old, now string) string {
		return func(_, now string) string {
			f := spacesMustParse(t, now)
			edit(f)
			return f.Text()
		}
	}
	rename := func(wk *spacesTestWiki) error {
		_, err := wk.RenameGroupOp(access.AsUser("ann"), "dev", "build")
		return err
	}
	end := func(wk *spacesTestWiki) error { return wk.RemoveGroupOp(access.AsUser("ann"), "dev") }
	for name, c := range map[string]struct {
		change func(wk *spacesTestWiki) error
		host   func(old, now string) string
		said   string // "": it is made
		list   string
	}{
		"renamed, saved over":              {rename, older, "Before you try again, have @dev put back on the spaces' member lists", "@build:writes"},
		"renamed, one left since":          {rename, since(func(f *settingsfile.File) { f.Unset("ben", "groups") }), "", "@build:writes"},
		"renamed, the old name made since": {rename, since(func(f *settingsfile.File) { f.Set("root", "groups", "dev") }), "", "@build:writes"},
		"renamed, saved over by another group of the new name": {rename, func(old, _ string) string {
			return since(func(f *settingsfile.File) { f.Set("root", "groups", "build") })("", old)
		}, "in the place of @build", "@build:writes"},
		"ended, saved over": {end, older, "@dev may be off the spaces' member lists already.", "ann:owns"},
	} {
		t.Run(name, func(t *testing.T) {
			wk, _ := spacesConfig(t, spacesEntriesUser("root", "role = admin\n")+spacesEntriesUser("ann", "groups = dev\n")+
				spacesEntriesUser("ben", "groups = dev\n")+"[group dev]\nowners = ann\n")
			spacesWriteSpace(t, wk, "shed", "members = ann:owns, @dev:writes\n")
			err := groupsHoldOver(t, wk, c.host, func() error { return c.change(wk) })
			if c.said == "" && err != nil || c.said != "" && (err == nil || !strings.Contains(err.Error(), c.said)) {
				t.Errorf("said %v, want %q", err, c.said)
			}
			if list := spacesMembersOf(t, wk, "shed"); !strings.Contains(list, c.list) || strings.Contains(list, "@dev") {
				t.Errorf("the list: %s, want %s", list, c.list)
			}
		})
	}
}

// A renaming is so where the group goes by the new name, whoever left it or
// made one of the old name since; not in the settings from before it, though
// they have another group of the new name.
func TestARenamingHoldsWhereTheGroupGoesByTheNewName(t *testing.T) {
	t.Parallel()
	was := userSection("root", "role = admin\n") + userSection("ann", "groups = dev\n") + userSection("ben", "")
	const owned, included = "[group dev]\nowners = ben\n", "[group all]\nincludes = dev\n"
	of := "[group dev]\nincludes = web\n" + userSection("root", "role = admin\n") + userSection("ben", "groups = web\n")
	rename := func(f *settingsfile.File) { RenameGroupInFile(f, SettingsOf(f.Text()), "dev", "build") }
	other := func(f *settingsfile.File) { f.Set("root", "groups", "build") }
	for name, c := range map[string]struct {
		was  string
		now  []func(f *settingsfile.File) // on was
		want bool
	}{
		"renamed": {was + owned + included, []func(f *settingsfile.File){rename}, true},
		"renamed, one left since": {was + owned, []func(f *settingsfile.File){rename,
			func(f *settingsfile.File) { f.Unset("ann", "groups") }}, true},
		"renamed, the old name made since": {was + owned, []func(f *settingsfile.File){rename,
			func(f *settingsfile.File) { f.Set("root", "groups", "dev") }}, true},
		"renamed, one of its people in a new one of the old name too": {was + owned, []func(f *settingsfile.File){rename,
			func(f *settingsfile.File) { f.Set("ann", "groups", "build, dev") }}, true},
		"neither name":                       {was, []func(f *settingsfile.File){func(f *settingsfile.File) { f.Unset("ann", "groups") }}, false},
		"as before":                          {was + owned + included, nil, false},
		"as before, another of the new name": {was, []func(f *settingsfile.File){other}, false},
		"its owner's still, another of the new name": {owned + userSection("root", "role = admin\n") + userSection("ben", ""),
			[]func(f *settingsfile.File){other}, false},
		"included still, another of the new name": {included + userSection("root", "role = admin\n"),
			[]func(f *settingsfile.File){other}, false},
		"made of a group, renamed":                       {of, []func(f *settingsfile.File){rename}, true},
		"made of a group still, another of the new name": {of, []func(f *settingsfile.File){other}, false},
	} {
		f := spacesMustParse(t, c.was)
		for _, edit := range c.now {
			edit(f)
		}
		before, now := SettingsOf(c.was), SettingsOf(f.Text())
		if len(before.Users) == 0 || len(now.Users) != len(before.Users) {
			t.Fatalf("%s: the settings have an error: nothing is compared", name)
		}
		if got := renamingHolds(before, now, "dev", "build"); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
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
		return wk.ChangeGroupsAsAdmin(access.AsUser("root"), func(f *settingsfile.File) error { SetGroups(f, "ben", nil); return nil })
	})
	if err == nil || !strings.Contains(err.Error(), "not changed") || !wk.Settings().MemberOf("ben", "dev") {
		t.Errorf("said %v, ben in dev %v", err, wk.Settings().MemberOf("ben", "dev"))
	}
}
