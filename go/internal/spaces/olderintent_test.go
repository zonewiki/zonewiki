package spaces

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// An intent of a direction this version doesn't know, as an older one's
// that moved a space to another key, is said at each start with its id and
// its direction, as one this version can't finish, and kept as it is; the space it names isn't made or removed
// meanwhile, on git and on SQLite.
func TestAnOlderVersionsOpenIntentIsKeptAndHolds(t *testing.T) {
	for _, direction := range []string{"share", "private", "burn"} {
		t.Run(direction, func(t *testing.T) {
			wk, id := openIntentWiki(t)
			at := filepath.Join(wk.StatePath("sequences"), id, "intent.json")
			text := `{"format": 1, "id": "` + id + `", "kind": "space", "user": "alice", "at": "", "rename": ["~/alice/garden", "garden"], "direction": "` + direction + `", "file": {}, "stage": "files"}`
			if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				said := spacesStderrOf(t, func() { wk.WithPagesLocked(wk.FinishSpaceMove) })
				if !strings.Contains(said, id) || !strings.Contains(said, `direction "`+direction+`", not known: an older version of Zonewiki began it and this version can't finish it, so an admin must look at it`) {
					t.Errorf("the log: %q", said)
				}
			}
			alice := access.AsUser("alice")
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if err := wk.RemovePrivateSpaceOp(ph, alice, "garden", ""); !spacesRefusedWith(err, refusal.RefusedConflict) {
					t.Errorf("Remove: %v", err)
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
