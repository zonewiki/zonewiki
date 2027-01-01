package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
)

// Links that can't be read refuse a removal before anything is changed,
// never read as if there were none: a folder in the file's place, half a
// file, a link that leads nowhere. Links that can be read but not written
// (no lock on their file) refuse it too, and what has ended by then is
// said. Tried again, the removal ends the link.
func TestARemovalIsRefusedWhileTheLinkCantBeEnded(t *testing.T) {
	for _, c := range []struct {
		name  string
		block func(links string) error
		mend  func(links string) error
		ended bool // the connections have ended as it is refused
	}{
		{"a folder", func(l string) error { return errors.Join(os.Rename(l, l+".kept"), os.Mkdir(l, 0o700)) },
			func(l string) error { return errors.Join(os.Remove(l), os.Rename(l+".kept", l)) }, false},
		{"half a file", func(l string) error { return errors.Join(os.Rename(l, l+".kept"), os.WriteFile(l, []byte("["), 0o600)) },
			func(l string) error { return os.Rename(l+".kept", l) }, false},
		{"a link that leads nowhere", func(l string) error {
			return errors.Join(os.Rename(l, l+".kept"), os.Symlink(filepath.Join(filepath.Dir(l), "nowhere"), l))
		}, func(l string) error { return os.Rename(l+".kept", l) }, false},
		{"no lock", func(l string) error { return errors.Join(os.Remove(l+".lock"), os.Mkdir(l+".lock", 0o700)) },
			func(l string) error { return os.Remove(l + ".lock") }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := testWiki(t, nil)
			if _, _, err := wk.Access.NewGrant("bob", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
				t.Fatal(err)
			}
			nobody := &people.Settings{Users: map[string]*people.User{}}
			if _, err := wk.Spaces.MakeLink(nobody, "invite", "bob", people.RoleEditor, ""); err != nil {
				t.Fatal(err)
			}
			links := wk.Store.StatePath("links")
			if err := c.block(links); err != nil {
				t.Fatal(err)
			}
			ended, err := wk.BeginRemovalByCommand("bob")
			if err == nil || !strings.Contains(err.Error(), "bob isn't removed") || !strings.Contains(err.Error(), ".zone/links") ||
				strings.Contains(err.Error(), wk.Store.Cfg.Data) {
				t.Errorf("%v; want it refused, naming .zone/links alone", err)
			}
			if said := strings.Contains(ended, "connections"); said != c.ended || strings.Contains(ended, "open link") {
				t.Errorf("said to have ended: %q", ended)
			}
			if left, err := wk.Access.ReadGrants(); err != nil || (len(left) == 0) != c.ended {
				t.Errorf("connections left: %v, %v", left, err)
			}
			if _, err := os.Lstat(wk.Store.StatePath("removed-users")); !c.ended && !os.IsNotExist(err) {
				t.Errorf("bob is noted as removed: %v", err)
			}
			if err := c.mend(links); err != nil {
				t.Fatal(err)
			}
			if ended, err := wk.BeginRemovalByCommand("bob"); err != nil || !strings.Contains(ended, "open link") {
				t.Errorf("mended: %q, %v", ended, err)
			}
			if left, err := wk.Spaces.ReadLinks(); err != nil || len(left) != 0 {
				t.Errorf("links left: %v, %v", left, err)
			}
			if ended, err := wk.BeginRemovalByCommand("bob"); err != nil || ended != "" {
				t.Errorf("with nothing left to end: %q, %v", ended, err)
			}
		})
	}
}
