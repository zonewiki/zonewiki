package wiki

import (
	"errors"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
)

// Connections that can be read but not ended (no lock on their file) refuse
// the removal as those that can't be read do, without the server's path;
// tried again, it ends them.
func TestARemovalIsRefusedWhileConnectionsCantBeEnded(t *testing.T) {
	wk := testWiki(t, nil)
	if _, _, err := wk.Access.NewGrant("bob", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	lock := wk.Access.GrantsPath() + ".lock"
	if err := errors.Join(os.Remove(lock), os.Mkdir(lock, 0o700)); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.BeginRemoval("bob"); err == nil || !strings.Contains(err.Error(), ".zone/grants") || strings.Contains(err.Error(), wk.Store.Cfg.Data) {
		t.Errorf("%v; want it refused, naming .zone/grants alone", err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.BeginRemoval("bob"); err != nil {
		t.Error(err)
	}
	if left, err := wk.Access.ReadGrants(); err != nil || len(left) != 0 {
		t.Errorf("connections left: %v, %v", left, err)
	}
}
