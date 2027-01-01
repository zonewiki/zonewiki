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

// Connections that can be read but not ended (no lock on their file) refuse
// the removal as those that can't be read do, without the server's path;
// tried again, it ends them.
func TestARemovalIsRefusedWhileConnectionsCantBeEnded(t *testing.T) {
	wk := testWiki(t, nil)
	proposal := proposalLeft(t, wk)
	if _, _, err := wk.Access.NewGrant("bob", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	lock := wk.Access.GrantsPath() + ".lock"
	if err := errors.Join(os.Remove(lock), os.Mkdir(lock, 0o700)); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.BeginRemovalByCommand("bob"); err == nil || !strings.Contains(err.Error(), ".zone/grants") || strings.Contains(err.Error(), wk.Store.Cfg.Data) {
		t.Errorf("%v; want it refused, naming .zone/grants alone", err)
	}
	if _, err := os.Stat(proposal); err != nil {
		t.Errorf("refused, what their assistants proposed is gone: %v", err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if ended, err := wk.BeginRemovalByCommand("bob"); err != nil || ended != " (already ended: their assistants' connections and the changes of guides they proposed)" {
		t.Errorf("%q, %v", ended, err)
	}
	if _, err := os.Stat(proposal); !os.IsNotExist(err) {
		t.Errorf("what their assistants proposed is left: %v", err)
	}
	if left, err := wk.Access.ReadGrants(); err != nil || len(left) != 0 {
		t.Errorf("connections left: %v, %v", left, err)
	}
}

// Changes of guides that can't be dropped refuse the removal too, with what
// has ended by then; tried again, it drops them.
func TestARemovalIsRefusedWhileProposalsCantBeDropped(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	if _, _, err := wk.Access.NewGrant("bob", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	folder := wk.Store.StatePath("guide-proposals")
	if err := os.WriteFile(folder, nil, 0o600); err != nil { // no folder: nothing in it can be told or dropped
		t.Fatal(err)
	}
	ended, err := wk.BeginRemovalByCommand("bob")
	if err == nil || !strings.Contains(err.Error(), ".zone/guide-proposals") || strings.Contains(err.Error(), wk.Store.Cfg.Data) || ended != " (already ended: their assistants' connections)" {
		t.Errorf("%q, %v; want it refused, naming .zone/guide-proposals alone", ended, err)
	}
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	proposal := proposalLeft(t, wk)
	if _, err := wk.BeginRemovalByCommand("bob"); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(proposal); !os.IsNotExist(err) {
		t.Errorf("what their assistants proposed is left: %v", err)
	}
}

// proposalLeft: the file of a change of a guide bob's assistant proposed.
func proposalLeft(t *testing.T, wk *Wiki) string {
	t.Helper()
	file := wk.Store.StatePath("guide-proposals", "bob", "main", "wiki-guide.json")
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, []byte("{}"), 0o600)); err != nil {
		t.Fatal(err)
	}
	return file
}
