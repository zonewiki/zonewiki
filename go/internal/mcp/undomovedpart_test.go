package mcp

// undo_changes of a part of a move across stores (a commit marked
// Zone-Move) is refused, also asked together with a plain edit: the
// whole ask is refused and nothing is undone (pages' UndoRefusal, which
// every undo door asks).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/store/storetest"
)

// undoMovedPartVersions: undo_changes' arguments naming versions.
func undoMovedPartVersions(versions ...string) jsonobj.Obj {
	o := jsonobj.Obj{}
	o["versions"], _ = json.Marshal(versions)
	return o
}

// Alice's edit of dev/b, then a commit in dev marked as a move's part
// (dev/c gained): undo_changes of the part alone, or of the edit and
// the part together, is refused as a page moved, perhaps not whole, dev/b keeps her edit
// and dev/c stays.
func TestUndoChangesRefusesAMovePartWithAnEdit(t *testing.T) {
	wk, tl, edit := historySpacedWiki(t)
	dev := filepath.Join(wk.Store.Cfg.Data, "dev")
	if err := os.WriteFile(filepath.Join(dev, "c.md"), []byte("# C\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "c.md"}, {"commit", "-q", "-m", "Move the page dev/c in from another space", "-m", "Zone-Move: 0123456789abcdef"}} {
		if r := storetest.GitIn(t, wk.Store, "dev", append([]string{"-c", "user.name=alice", "-c", "user.email=alice@zone"}, args...)...); r.Code != 0 {
			t.Fatalf("git %v: exit %d\n%s", args, r.Code, r.Stderr)
		}
	}
	part := storetest.HeadSHA(t, wk.Store, "dev")
	want := "Change " + part[:7] + "@dev moved a page: rename it back instead. If you still find all that was moved at its old place too, compare the two copies of each page or task and delete only the one you don't want instead."
	for _, asked := range [][]string{{part + "@dev"}, {edit + "@dev", part + "@dev"}} {
		out, err := writeHeld(tl, (*Tools).undoChangesTool, undoMovedPartVersions(asked...), "", access.AsUser("alice"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("alice's undo_changes of %q: %q, %v; want %q", asked, out, err, want)
		}
		if b, _ := os.ReadFile(filepath.Join(dev, "b.md")); string(b) != "# B\n\nalice in dev\n" {
			t.Errorf("after the refused undo of %q, dev/b holds %q", asked, b)
		}
		if _, err := os.Stat(filepath.Join(dev, "c.md")); err != nil {
			t.Errorf("after the refused undo of %q, dev/c: %v", asked, err)
		}
	}
}
