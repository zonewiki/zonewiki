package wiki

import (
	"errors"
	"path/filepath"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// A wiki NewWiki makes has its hook SettingsTaken: the call isn't
// nil-guarded (tookSettings), so a wiki without it would panic at the
// first change of the settings rather than keep a gone user's
// connections or a former admin's links.
func TestSettingsTakenIsSetByNewWiki(t *testing.T) {
	if NewWiki().SettingsTaken == nil {
		t.Fatal("NewWiki left SettingsTaken nil")
	}
}

// A change of the settings that lowers an admin ends the links they made,
// and the morning's mail looks again: both through the hook SettingsTaken
// (settingsTaken), which tookSettings calls.
func TestSettingsTakenEndsAFormerAdminsLinksAndKicksTheDigests(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	before := wk.Settings()
	if _, err := wk.MakeLink(before, "invite", "carol", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	if links, _ := wk.ReadLinks(); len(links) != 1 {
		t.Fatalf("links before: %+v", links)
	}
	select {
	case <-wk.digestKick: // a kick from before, if any
	default:
	}
	path := filepath.Join(t.TempDir(), "settings")
	if err := settingsfile.Write(path, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n"); err != nil {
		t.Fatal(err)
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	after, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.BetweenRequests(after)
	if after.IsAdmin("alice") {
		t.Fatal("alice is still admin in the new settings")
	}
	if links, _ := wk.ReadLinks(); len(links) != 0 {
		t.Errorf("a former admin's links left: %+v", links)
	}
	select {
	case <-wk.digestKick:
	default:
		t.Error("the morning's mail wasn't told to look again")
	}
}

// A file changed between changeSettings' read and its write is "moved":
// the error says so to whoever made the change (errSettingsMoved inside),
// so a form can answer it, and the other's change stays.
func TestChangeSettingsMovedSaysSo(t *testing.T) {
	wk, _ := configWiki(t, "")
	other := "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
	err := wk.ChangeSettings("", func(f *settingsfile.File) error {
		f.Set("bob", "password", people.HashPassword("bob-pw"))
		f.Set("bob", "role", people.RoleAdmin)
		return settingsfile.Write(wk.ConfigPath(), other)
	})
	if !errors.Is(err, errSettingsMoved) {
		t.Errorf("a moved file: %v, want errSettingsMoved inside", err)
	}
	if f, _ := people.ReadConfigFile(wk.ConfigPath()); f == nil || f.Text() != other {
		t.Error("the other's change was overwritten")
	}
}
