package spaces

import (
	"testing"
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
