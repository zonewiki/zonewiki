package spaces

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// A change of the settings that lowers an admin ends the links they made,
// and the morning's mail looks again: both through the hook SettingsTaken
// (settingsTaken), which tookSettings calls.
func TestSettingsTakenEndsAFormerAdminsLinksAndKicksTheDigests(t *testing.T) {
	wk, _ := spacesConfig(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	before := wk.Settings()
	if _, err := wk.MakeLink(before, "invite", "carol", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	if links, _ := wk.ReadLinks(); len(links) != 1 {
		t.Fatalf("links before: %+v", links)
	}
	wk.Kicked() // a kick from before, if any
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
	if !wk.Kicked() {
		t.Error("the morning's mail wasn't told to look again")
	}
}

// A file changed between changeSettings' read and its write is "moved":
// the error says so to whoever made the change (errSettingsMoved inside),
// so a form can answer it, and the other's change stays.
func TestChangeSettingsMovedSaysSo(t *testing.T) {
	wk, _ := spacesConfig(t, "")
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

// A refused change is taken back under the settings file's lock: a host's
// change made while another holds the lock is waited for and then left as
// written, never overwritten with the file from before the change.
func TestSettingsChangeTakenBackWaitsForTheLock(t *testing.T) {
	wk, _ := spacesConfig(t, "")
	f, err := people.ReadConfigFile(wk.ConfigPath())
	if err != nil || f == nil {
		t.Fatal(f, err)
	}
	f.Set("bob", "password", people.HashPassword("bob-pw"))
	if err := settingsfile.Write(wk.ConfigPath(), f.Text()); err != nil {
		t.Fatal(err)
	}
	h, err := wk.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	back := make(chan error, 1)
	go func() { back <- wk.settingsChangeTakenBack(f, true) }()
	time.Sleep(150 * time.Millisecond) // the take-back waits for the lock meanwhile
	if text, _, _ := h.Text(); text != f.Text() {
		h.Unlock()
		<-back
		t.Fatal("the change was taken back while another held the settings file's lock")
	}
	host := f.Text() + "# the host's\n"
	if _, err := h.Write(host); err != nil {
		t.Fatal(err)
	}
	h.Unlock()
	if err := <-back; err == nil {
		t.Error("taken back onto a file the host changed: no error")
	}
	if b, _ := spacesReadFile(t, wk, wk.ConfigPath()); string(b) != host {
		t.Errorf("the host's change was overwritten: %q", b)
	}
}
