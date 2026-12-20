//go:build unix

package spaces

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// What lies at the name of the folder Make private or a move would go
// into but is no folder (a file) is in the way, and one the store can't
// see into (a link on the way) is refused, never "nothing there".
func TestAFolderTheStoreCantSeeIntoIsInTheWay(t *testing.T) {
	spacesOnDiskOnly(t, "a file and a link where a folder would be")
	wk := testSpaces(t, nil)
	ph := sharedtest.HoldPages(t, wk)
	wk.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	spacesWriteSpace(t, wk, "bare", "title = Bare\nmembers = alice:owns\n")
	alice := access.AsUser("alice")
	sp, p := privateChecksSpace(t, wk, "bare")
	private := filepath.Join(wk.Cfg.Data, "spaces", "~", "alice")
	if err := os.MkdirAll(private, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(private, "bare"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if again, _, _, err := wk.makePrivateAgain(alice, sp, p); again || err != nil {
		t.Errorf("a file at the folder's name: again %v, %v", again, err)
	}
	if err := wk.folderInTheWay(alice, sp, p); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("a file at the folder's name: %v, want refused as there", err)
	}
	elsewhere := t.TempDir()
	if err := os.RemoveAll(private); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, private); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := wk.makePrivateAgain(alice, sp, p); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("a link on the way: %v, want refused", err)
	}
	if _, err := wk.moveFolderInto(ph, alice, layouttest.Space("bare"), layouttest.Own("alice", "bare"), nil, "Move", "Out", "Left", "moving"); err == nil {
		t.Error("a move through a link on the way went ahead")
	}
}
