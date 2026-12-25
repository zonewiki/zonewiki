package spaces

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// An intent of a direction this version doesn't know, as an older one's
// that moved a space to another key, or of an older format, a deletion's
// too, is said at each start with its id and what it is, as one this
// version can't finish, and kept as it is; the space it names isn't made
// or closed meanwhile, on git and on SQLite.
func TestAnOlderVersionsOpenIntentIsKeptAndHolds(t *testing.T) {
	for name, c := range map[string][2]string{ // the end of its intent, and what the log calls it
		"share":   {`"direction": "share", "file": {}, "stage": "files"`, `direction "share", not known: `},
		"private": {`"direction": "private", "file": {}, "stage": "files"`, `direction "private", not known: `},
		"burn":    {`"direction": "burn", "file": {}, "stage": "files"`, `direction "burn", not known: `},
		"erase":   {`"direction": "erase", "erase": {"owner": "alice", "half": "garden", "lists": null, "archives": null}, "stage": "clean"`, `format 1: `},
	} {
		t.Run(name, func(t *testing.T) {
			wk, id := openIntentWiki(t)
			at := filepath.Join(wk.StatePath("sequences"), id, "intent.json")
			text := `{"format": 1, "id": "` + id + `", "kind": "space", "user": "alice", "at": "", "rename": ["~/alice/garden", "garden"], ` + c[0] + `}`
			if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				said := plaintest.StderrOf(t, func() { wk.WithPagesLocked(func(ph shared.PagesHeld) { wk.FinishSpaceMove(ph, deleteSearch) }) })
				if !strings.Contains(said, id) || !strings.Contains(said, c[1]+`an older version of Zonewiki began it and this version can't finish it, so an admin must look at it`) {
					t.Errorf("the log: %q", said)
				}
			}
			alice := access.AsUser("alice")
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if err := wk.EndSpaceOp(ph, alice, "~alice/garden", ""); !spacesRefusedWith(err, refusal.RefusedConflict) {
					t.Errorf("Close: %v", err)
				}
				if _, err := wk.MakePrivateSpaceOp(ph, alice, "shelf", ""); err == nil {
					t.Error("a private space made")
				}
			})
			if b, err := os.ReadFile(at); err != nil || string(b) != text {
				t.Errorf("the intent: %q, %v", b, err)
			}
		})
	}
}
