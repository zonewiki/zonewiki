package wiki

import (
	"errors"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
)

// The share links a user made end before they are removed, another's stay.
// Links that can't be read refuse the removal before anything is changed,
// and ones that can't be written before anything else ends; where a later
// step fails, the links have ended and the answer says so. Tried again, the
// removal goes through.
func TestARemovalEndsTheUsersShareLinks(t *testing.T) {
	t.Parallel()
	noLock := func(of func(*Wiki) string) func(wk *Wiki) (func() error, error) {
		return func(wk *Wiki) (func() error, error) {
			lock := of(wk) + ".lock"
			if err := os.Remove(lock); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			return func() error { return os.Remove(lock) }, os.Mkdir(lock, 0o700)
		}
	}
	for name, c := range map[string]struct {
		block func(wk *Wiki) (mend func() error, err error)
		says  string
		noted bool // bob's name, as one removed
		ended string
	}{
		"nothing in the way": {},
		"half a file": {block: func(wk *Wiki) (func() error, error) {
			path := sharesPath(wk)
			return func() error { return os.Rename(path+".kept", path) }, errors.Join(os.Rename(path, path+".kept"), os.WriteFile(path, []byte("[{"), 0o600))
		}, says: ".zone/share-links"},
		"no lock":                  {block: noLock(sharesPath), says: ".zone/share-links", noted: true},
		"the connections' no lock": {block: noLock(func(wk *Wiki) string { return wk.Access.GrantsPath() }), says: ".zone/grants", noted: true, ended: " (already ended: the share links they made)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := testWiki(t, nil)
			if _, _, err := wk.Access.NewGrant("bob", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
				t.Fatal(err)
			}
			sharesLeft(t, wk, "alice", "bob")
			left := func() (shares string, connections int) {
				t.Helper()
				all, err := wk.Access.Shares()
				grants, grantsErr := wk.Access.ReadGrants()
				if err := errors.Join(err, grantsErr); err != nil {
					t.Fatal(err)
				}
				for _, l := range all {
					shares += l.ID + " "
				}
				return shares, len(grants)
			}
			if c.block != nil {
				mend, err := c.block(wk)
				if err != nil {
					t.Fatal(err)
				}
				ended, err := wk.BeginRemovalByCommand("bob")
				if err == nil || !strings.Contains(err.Error(), "bob isn't removed") || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), wk.Store.Cfg.Data) {
					t.Errorf("%v; want it refused, naming %s alone", err, c.says)
				}
				if ended != c.ended {
					t.Errorf("said to have ended: %q, want %q", ended, c.ended)
				}
				if noted := namingThere(wk.Store.StatePath("removed-users")); noted != c.noted {
					t.Errorf("bob is noted as removed: %v, want %v", noted, c.noted)
				}
				if err := mend(); err != nil {
					t.Fatal(err)
				}
				if shares, connections := left(); connections != 1 || strings.Contains(shares, "of-bob") != (c.ended == "") {
					t.Errorf("refused, %q and %d connections are left", shares, connections)
				}
			}
			if ended, err := wk.BeginRemovalByCommand("bob"); err != nil || strings.Contains(ended, "share links") != (c.ended == "") {
				t.Errorf("the removal: %q, %v", ended, err)
			}
			if shares, connections := left(); shares != "of-alice " || connections != 0 {
				t.Errorf("removed, %q and %d connections are left", shares, connections)
			}
		})
	}
}
