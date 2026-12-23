package spaces

import (
	"errors"
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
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
			wk.WhileAdmin(bob, func() error { did++; return nil }),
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
