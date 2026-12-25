package spaces

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
)

// formNamesList: the list of the space board of formNamesWiki.
const formNamesList = "ann:owns, @dev:writes, bob:writes"

// formNamesWiki: a wiki started on a settings file with the admin root,
// ann, bob, and cleo in the group dev, and the space board
// (formNamesList); and its settings file's text.
func formNamesWiki(t *testing.T) (*spacesTestWiki, string) {
	t.Helper()
	text := spacesEntriesUser("root", "role = admin\n") + spacesEntriesUser("ann", "") + spacesEntriesUser("bob", "") +
		spacesEntriesUser("cleo", "groups = dev\n") + "[group dev]\nowners = cleo\n"
	wk, _ := spacesConfig(t, text)
	spacesWriteSpace(t, wk, "board", "members = "+formNamesList+"\n")
	return wk, text
}

// formNamesDoors: each door that writes a member list by names, giving
// board, or the new space fresh, the entries @dev and bob among them.
func formNamesDoors(t *testing.T, wk *spacesTestWiki) map[string]func() error {
	t.Helper()
	list := entries(t, wk, "ann:owns, @dev:writes, bob:owns")
	return map[string]func() error{
		"an owner's form":    func() error { return wk.SpaceMembersOp(access.AsUser("ann"), "board", list, "") },
		"an admin's form":    func() error { return wk.SpaceMembersOp(access.AsUser("root"), "board", list, "") },
		"the host's command": func() error { return wk.SpaceMembersOnHost("board", list[1:], nil) },
		"a new space": func() error {
			_, err := wk.MakeSpaceOp(access.AsUser("ann"), "fresh", "", list[1:])
			return err
		},
		"the host's new space": func() error {
			_, err := wk.MakeSpaceOnHost("fresh", list, false)
			return err
		},
	}
}

// formNamesUnwritten: nothing is written: board's list is as it was, and
// there is no space fresh.
func formNamesUnwritten(t *testing.T, wk *spacesTestWiki, door string) {
	t.Helper()
	if got := spacesMembersOf(t, wk, "board"); got != formNamesList {
		t.Errorf("%s: board's list is %q", door, got)
	}
	if _, err := os.Lstat(wk.StatePath(people.SpaceFilesDir, "fresh")); !os.IsNotExist(err) {
		t.Errorf("%s: the space fresh is made (%v)", door, err)
	}
}

// A member list is checked against the settings file too, as it is while
// the list is written: a group or user the settings in effect still know,
// and the file no longer, is refused in the words of any unknown name, as
// written it would name no one, and the renamed group's people would lose
// the space.
func TestAFormNamingWhoTheSettingsFileNoLongerHasIsRefused(t *testing.T) {
	t.Parallel()
	for change, c := range map[string]struct{ old, new, gone string }{
		"a group renamed": {"dev", "build", "@dev"},
		"a user removed":  {"[user bob]", "[user bert]", "bob"},
	} {
		t.Run(change, func(t *testing.T) {
			t.Parallel()
			wk, text := formNamesWiki(t)
			doors := formNamesDoors(t, wk)
			if err := settingsfile.Write(wk.ConfigPath(), strings.ReplaceAll(text, c.old, c.new)); err != nil {
				t.Fatal(err)
			}
			for door, write := range doors {
				err := write()
				if !spacesRefusedWith(err, refusal.RefusedInvalid) || err.Error() != msgSpaceNoOne.With(c.gone).String() {
					t.Errorf("%s: %v", door, err)
				}
				formNamesUnwritten(t, wk, door)
			}
		})
	}
}

// A settings file that is missing, can't be read, has an error or names no
// user says of no name that it is there or gone: no list is written. The
// host and an admin are told why, an owner only that it can't be done now.
func TestAFormIsRefusedWhileTheSettingsFileCantBeRead(t *testing.T) {
	t.Parallel()
	for state, spoil := range map[string]func(path string) error{
		"missing": os.Remove,
		"a folder": func(path string) error {
			if err := os.Remove(path); err != nil {
				return err
			}
			return os.Mkdir(path, 0o700)
		},
		"emptied":       func(path string) error { return os.WriteFile(path, nil, 0o600) },
		"with an error": func(path string) error { return os.WriteFile(path, []byte("[user ann]\nrole = boss\n"), 0o600) },
	} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			wk, _ := formNamesWiki(t)
			doors := formNamesDoors(t, wk)
			if err := spoil(wk.ConfigPath()); err != nil {
				t.Fatal(err)
			}
			for door, write := range doors {
				err := write()
				switch owners := door == "an owner's form" || door == "a new space"; {
				case owners && (!spacesRefusedWith(err, refusal.RefusedConflict) || err.Error() != msgNamesNotNow.With().String()):
					t.Errorf("%s: %v", door, err)
				case !owners && (err == nil || !strings.HasPrefix(err.Error(), "The settings file has an error (")):
					t.Errorf("%s: %v", door, err)
				}
				formNamesUnwritten(t, wk, door)
			}
		})
	}
}

// With the file as the settings in effect have it each door writes its
// list as before; and an entry left over in the list, naming no one, is
// in the way of neither the host's change of another nor of who leaves.
func TestAFormNamingWhoIsThereIsWritten(t *testing.T) {
	t.Parallel()
	wk, _ := formNamesWiki(t)
	doors := formNamesDoors(t, wk)
	for _, door := range []string{"an owner's form", "a new space"} {
		if err := doors[door](); err != nil {
			t.Fatalf("%s: %v", door, err)
		}
	}
	for name, want := range map[string]string{"board": "ann:owns, @dev:writes, bob:owns", "fresh": "@dev:writes, bob:owns, ann:owns"} {
		if got := spacesMembersOf(t, wk, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	spacesWriteSpace(t, wk, "board", "members = ann:owns, @gone:writes, bob:writes\n")
	if err := wk.SpaceMembersOnHost("board", entries(t, wk, "cleo:reads"), nil); err != nil {
		t.Errorf("the host's change: %v", err)
	}
	if err := wk.LeaveSpaceOp(access.AsUser("bob"), "board"); err != nil {
		t.Errorf("bob leaves: %v", err)
	}
	if got := spacesMembersOf(t, wk, "board"); got != "ann:owns, @gone:writes, cleo:reads" {
		t.Errorf("board: %q", got)
	}
}

// The names are checked under the settings lock: a form that passed every
// check against the settings in effect and waits while a change of the
// settings file holds the lock is checked against what that change wrote.
func TestAFormWaitingForTheSettingsLockIsCheckedAfterIt(t *testing.T) {
	t.Parallel()
	wk, text := formNamesWiki(t)
	for door, write := range formNamesDoors(t, wk) {
		formNamesWaits(t, wk, door, text, write)
	}
}

// formNamesWaits: write waits at the door while dev is renamed in the
// settings file text under its lock, and is then refused, nothing written.
func formNamesWaits(t *testing.T, wk *spacesTestWiki, door, text string, write func() error) {
	t.Helper()
	if err := settingsfile.Write(wk.ConfigPath(), text); err != nil {
		t.Fatal(err)
	}
	h, err := wk.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- write() }()
	waits := adoptRaceWaiting(done, "formNamesWaits.func")
	err = h.Write(strings.ReplaceAll(text, "dev", "build"))
	h.Unlock()
	if !waits || err != nil {
		t.Fatalf("%s: waits for the lock %v, %v", door, waits, err)
	}
	if err := <-done; !spacesRefusedWith(err, refusal.RefusedInvalid) || err.Error() != msgSpaceNoOne.With("@dev").String() {
		t.Errorf("%s: %v", door, err)
	}
	formNamesUnwritten(t, wk, door)
}

// A change that names no user or group asks nothing of the settings file:
// the host takes names out, and gives the space to everyone or admins,
// while the file is missing (as in a wiki without users).
func TestAChangeNamingNoOneNeedsNoSettingsFile(t *testing.T) {
	t.Parallel()
	wk, _ := formNamesWiki(t)
	if err := os.Remove(wk.ConfigPath()); err != nil {
		t.Fatal(err)
	}
	if err := wk.SpaceMembersOnHost("board", entries(t, wk, "everyone:reads"), []string{"bob"}); err != nil {
		t.Errorf("everyone added, bob taken out: %v", err)
	}
	if got, want := spacesMembersOf(t, wk, "board"), "ann:owns, @dev:writes, everyone:reads"; got != want {
		t.Errorf("board: %q, want %q", got, want)
	}
	if err := wk.SpaceMembersOnHost("board", nil, []string{"@dev"}); err != nil {
		t.Errorf("@dev taken out: %v", err)
	}
	if _, err := wk.MakeSpaceOnHost("fresh", entries(t, wk, "admins:owns"), false); err != nil {
		t.Errorf("a space of the admins: %v", err)
	}
}

// Only the host is spared the settings file: a form is the whole list, and
// one of everyone and admins alone is refused as any other while the file
// doesn't say who is there.
func TestAFormNamingNoOneStillAsksTheSettingsFile(t *testing.T) {
	t.Parallel()
	wk, _ := formNamesWiki(t)
	list := entries(t, wk, "admins:owns, everyone:reads")
	if err := os.WriteFile(wk.ConfigPath(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for user, why := range map[string]string{"ann": msgNamesNotNow.With().String(), "root": "The settings file has an error ("} {
		if err := wk.SpaceMembersOp(access.AsUser(user), "board", list, ""); !spacesRefusedWith(err, refusal.RefusedConflict) || !strings.HasPrefix(err.Error(), why) {
			t.Errorf("%s: %v", user, err)
		}
	}
	formNamesUnwritten(t, wk, "a form")
}
