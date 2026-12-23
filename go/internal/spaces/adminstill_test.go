package spaces

import (
	"errors"
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
)

// An admin's change asks both: the settings file, which may hold a change
// not yet in effect, and the settings in effect. An admin by one of them
// alone changes nothing, neither the settings nor what WhileAdmin does.
func TestAnAdminByTheFileAloneOrInEffectAloneChangesNothing(t *testing.T) {
	hash := people.HashPassword("a-password-1")
	admin, lowered := "[user alice]\npassword = "+hash+"\nrole = admin\n[user bob]\npassword = "+hash+"\nrole = admin\n",
		"[user alice]\npassword = "+hash+"\nrole = admin\n[user bob]\npassword = "+hash+"\n"
	for _, c := range []struct {
		name, inEffect, file string
		made                 bool
	}{
		{"in effect alone", admin, lowered, false},
		{"by the file alone", lowered, admin, false},
		{"by both", admin, admin, true},
	} {
		wk, path := spacesConfig(t, c.inEffect)
		if err := os.WriteFile(path, []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		bob, did := access.AsUser("bob"), 0
		both := []error{
			wk.WhileAdmin(bob, func() error {
				did++
				if unlock, err := store.LockFileNow(path + ".lock"); err == nil {
					unlock()
					t.Errorf("%s: the settings lock isn't held while it is done", c.name)
				}
				return nil
			}),
			wk.ChangeAsAdmin(bob, func(f *settingsfile.File) error { did++; f.Set("", "editor", people.EditorVisual); return nil }),
		}
		for _, err := range both {
			if c.made && err != nil || !c.made && !errors.Is(err, refusal.ErrNotFound) {
				t.Errorf("%s: %v", c.name, err)
			}
		}
		if c.made != (did == 2) || !c.made && did != 0 {
			t.Errorf("%s: %d of the two done", c.name, did)
		}
	}
}

// Where the settings' lock can't be had, or their file can't be read,
// whether the asker is an admin isn't known: nothing is done, and the error
// is no "not found".
func TestWhileAdminWithoutTheLockOrTheFileDoesNothing(t *testing.T) {
	for _, gone := range []string{"", ".lock"} { // a folder in its place
		wk, path := spacesConfig(t, "[user alice]\npassword = "+people.HashPassword("a-password-1")+"\nrole = admin\n")
		if err := os.RemoveAll(path + gone); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path+gone, 0o700); err != nil {
			t.Fatal(err)
		}
		err := wk.WhileAdmin(access.AsUser("alice"), func() error {
			t.Errorf("config%s can't be had, and it is done", gone)
			return nil
		})
		if err == nil || errors.Is(err, refusal.ErrNotFound) {
			t.Errorf("config%s: %v", gone, err)
		}
	}
}
