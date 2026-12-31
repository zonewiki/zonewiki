package spaces

import (
	"errors"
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
			func(f *settingsfile.File) { _ = new(Spaces).RemoveUserInFile(f, "ben") }, true},
		"an owner, another since": {func(f *settingsfile.File) { SetOwners(f, "dev", []string{"ben"}) },
			func(f *settingsfile.File) { SetOwners(f, "dev", []string{"ben", "root"}) }, true},
		"what it includes": {func(f *settingsfile.File) { SetIncludes(f, "all", nil) }, nil, true},
		"what it includes, put back since": {func(f *settingsfile.File) { SetIncludes(f, "all", nil) },
			func(f *settingsfile.File) { SetIncludes(f, "all", []string{"dev"}) }, false},
		"ended": {func(f *settingsfile.File) { removeGroupInFile(f, SettingsOf(f.Text()), "dev") }, nil, true},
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
		if err := new(Spaces).RemoveUserInFile(f, "ben"); err != nil {
			t.Errorf("with %q: %v", line, err)
		}
		if s := SettingsOf(f.Text()); len(s.Users) != 1 || !slices.Equal(s.Owners["dev"], []string{"ann"}) || len(s.Owners["ops"]) != 0 {
			t.Errorf("with %q, ben removed: the owners are %v", line, s.Owners)
		}
	}
}

// A command's change that no reload would take, as it leaves the wiki without
// an admin or a user or has an error, or whose file changed since it was read,
// isn't written, and says why; a removal says so before it, as what is theirs
// is ended first.
func TestACommandsChangeNotTakenIsNotWritten(t *testing.T) {
	t.Parallel()
	root, ann := userSection("root", "role = admin\n"), userSection("ann", "")
	for name, c := range map[string]struct {
		was    string
		remove string                     // the user taken out
		change func(f *settingsfile.File) // else
		since  string                     // another's lines, written since
		says   string
	}{
		"the last admin":     {was: root + ann, remove: "root", says: "without an admin"},
		"the only user":      {was: root, remove: "root", says: "without a user"},
		"an error":           {was: root, change: func(f *settingsfile.File) { SetIncludes(f, "all", []string{"no_name"}) }, says: "no_name"},
		"changed since read": {was: root + ann, remove: "ann", since: "# a note\n", says: "changed while this command ran"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, _ := spacesConfig(t, c.was)
			f := groupIDsFile(t, wk)
			want := f.Read + c.since
			if c.since != "" {
				mustDo(t, settingsfile.Write(wk.ConfigPath(), want))
			}
			if c.remove == "" {
				c.change(f)
			} else if err := wk.RemoveUserInFile(f, c.remove); c.since == "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
				t.Errorf("the removal says %v before it, want %q", err, c.says)
			}
			if err := wk.SaveConfig(f); err == nil || !strings.HasPrefix(err.Error(), "not changed: ") || !strings.Contains(err.Error(), c.says) {
				t.Errorf("said %v, want %q", err, c.says)
			}
			if now := groupIDsFile(t, wk).Read; now != want {
				t.Errorf("the file was changed:\n%s\nwant\n%s", now, want)
			}
		})
	}
}

// groupsHoldOver makes change while the host's text, made by host of the
// settings file's before the change (old) and with it (now), is written over
// it before Zonewiki takes it up.
func groupsHoldOver(t *testing.T, wk *spacesTestWiki, host func(old, now string) string, change func() error) error {
	t.Helper()
	return groupsHoldLook(t, wk, func(old, now string) error { return settingsfile.Write(wk.ConfigPath(), host(old, now)) }, change)
}

// groupsHoldLook makes change, and before does what it does between the
// write of the settings file, old before it and now with it, and the look.
func groupsHoldLook(t *testing.T, wk *spacesTestWiki, before func(old, now string) error, change func() error) error {
	t.Helper()
	read := func() string {
		b, err := os.ReadFile(wk.ConfigPath())
		if err != nil {
			t.Error(err)
		}
		return string(b)
	}
	old, done := read(), make(chan error, 1)
	wk.ReloadMu.Lock() // the change's look waits for it
	go func() {
		defer wk.ReloadMu.Unlock()
		end := time.Now().Add(time.Minute)
		for read() == old && time.Now().Before(end) {
			time.Sleep(time.Millisecond)
		}
		done <- before(old, read())
	}()
	err := change()
	if derr := <-done; derr != nil {
		t.Fatal(derr)
	}
	return err
}

// A change of a group saved over is said "not changed", a renaming's too,
// also where the text has another group of the new name, all its people in
// it. A renaming is told by the group's id: it is said made though one left
// the group right after, or one of the old name was made by hand.
func TestAGroupsChangeSavedOverIsSaidNotChanged(t *testing.T) {
	t.Parallel()
	const over = "not changed: the settings were changed at the same time. Try again."
	put := func(text, groups string, names ...string) string {
		f := spacesMustParse(t, text)
		for _, name := range names {
			f.Set(name, "groups", groups)
		}
		return f.Text()
	}
	older := func(old, _ string) string { return old + "# a note\n" }
	for name, c := range map[string]struct {
		change func(wk *spacesTestWiki) error
		host   func(old, now string) string
		said   string // "": it is made
	}{
		"renamed": {twinsRename, older, over},
		"renamed, another group of the new name": {twinsRename, func(old, _ string) string {
			return put(old, "build", "rob") + "[group build]\nid = 9f2c41d07ab35e68\nowners = rob\n"
		}, over},
		"renamed, another with all its people": {twinsRename, func(old, _ string) string { return put(old, "dev, build", "ann", "ben") }, over},
		"renamed, one left since": {twinsRename, func(_, now string) string {
			f := spacesMustParse(t, now)
			f.Unset("ann", "groups")
			return f.Text()
		}, ""},
		"renamed, the old name made by hand since": {twinsRename, func(_, now string) string { return put(now, "dev", "rob") }, ""}, // rob gets nothing of the old one's
		"ended": {func(wk *spacesTestWiki) error { return wk.RemoveGroupOp(access.AsUser("ann"), "dev", "") }, older, over},
		"the last one out": {func(wk *spacesTestWiki) error {
			return wk.changeGroupsAsAdmin(access.AsUser("root"), func(f *settingsfile.File) error {
				SetGroups(f, "ann", nil)
				SetGroups(f, "ben", nil)
				SetOwners(f, "dev", nil)
				return nil
			})
		}, older, over},
	} {
		t.Run(name, func(t *testing.T) {
			wk := twinsWiki(t)
			err := groupsHoldOver(t, wk, c.host, func() error { return c.change(wk) })
			if c.said == "" && err != nil || c.said != "" && (err == nil || err.Error() != c.said) {
				t.Errorf("said %v, want %q", err, c.said)
			}
			if name == "renamed, the old name made by hand since" {
				twinsPeople(t, wk, name) // build's people and not rob
			}
		})
	}
}

// A change whose file can't be read at the look after it stays in the file,
// as the lists have followed it: it is said that the file may hold it, never
// "not changed", the settings in effect go on, and the first look that can
// read the file again takes it, though the file has the time and size of the
// one that wasn't read, and however many looks failed.
func TestAChangeTheLookCantReadIsTakenByALaterOne(t *testing.T) {
	t.Parallel()
	byRoot := func(edit func(f *settingsfile.File)) func(wk *spacesTestWiki) error {
		return func(wk *spacesTestWiki) error {
			return wk.ChangeAsAdmin(access.AsUser("root"), func(f *settingsfile.File) error { edit(f); return nil })
		}
	}
	for name, c := range map[string]struct {
		change         func(wk *spacesTestWiki) error
		barn, shed, in string // the lists after it, and whom both take in once it is taken
	}{
		"renamed":        {twinsRename, "root:owns, @dev:writes, @build:writes", "@dev:owns, @build:owns", "ann ben"}, // the old name left, for no one
		"a user removed": {byRoot(func(f *settingsfile.File) { f.RemoveUser("ben") }), "root:owns, @dev:writes", "@dev:owns", "ann"},
		"a user disabled": {byRoot(func(f *settingsfile.File) { SetUserDisabled(f, "ben", true) }),
			"root:owns, @dev:writes", "@dev:owns", "ann"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := twinsWiki(t)
			err := groupsHoldLook(t, wk, func(_, _ string) error { return os.Chmod(wk.ConfigPath(), 0) }, func() error { return c.change(wk) })
			if !errors.As(err, new(takeBackFailed)) || !strings.Contains(err.Error(), "it may hold the change") || strings.Contains(err.Error(), "not changed") {
				t.Errorf("said %v, want that the file may hold the change", err)
			}
			for range 2 {
				followLook(wk)
			}
			if s := wk.Settings(); len(s.Users) != 4 || !s.MemberOf("ben", "dev") || wk.SettingsError() == "" {
				t.Errorf("not read: the settings from before don't go on: %d users, %q", len(s.Users), wk.SettingsError())
			}
			if name == "renamed" {
				twinsPeople(t, wk, "not read") // by the old name still
			}
			mustDo(t, os.Chmod(wk.ConfigPath(), 0o600))
			followIn(t, wk, "readable again", c.in, c.in)
			twinsLists(t, wk, "readable again", c.barn, c.shed)
			if wk.SettingsError() != "" {
				t.Errorf("readable again: %q", wk.SettingsError())
			}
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
