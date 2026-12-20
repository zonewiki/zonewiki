package mcp

// undo_changes of a part of a move across stores (a commit marked
// Zone-Move) is refused, also asked together with a plain edit: the
// whole ask is refused and nothing is undone (pages' UndoRefusal, which
// every undo door asks).

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
)

// undoMovedPartVersions: undo_changes' arguments naming versions.
func undoMovedPartVersions(versions ...string) jsonobj.Obj {
	o := jsonobj.Obj{}
	o["versions"], _ = json.Marshal(versions)
	return o
}

// Alice's edit of dev/b, then a commit in dev marked as a move's part
// (dev/c gained): undo_changes of the part alone, or of the edit and
// the part together, is refused as a page moved, dev/b keeps her edit
// and dev/c stays.
func TestUndoChangesRefusesAMovePartWithAnEdit(t *testing.T) {
	wk, tl, edit := historySpacedWiki(t)
	dev := filepath.Join(wk.Store.Cfg.Data, "dev")
	if err := os.WriteFile(filepath.Join(dev, "c.md"), []byte("# C\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "c.md"}, {"commit", "-q", "-m", "Move the page dev/c in from another space", "-m", "Zone-Move: 0123456789abcdef"}} {
		cmd := exec.Command("git", append([]string{"-C", dev}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=alice", "GIT_AUTHOR_EMAIL=alice@zone", "GIT_COMMITTER_NAME=alice", "GIT_COMMITTER_EMAIL=alice@zone")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	head, err := exec.Command("git", "-C", dev, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	part := strings.TrimSpace(string(head))
	want := "Change " + part[:7] + "@dev moved a page: rename it back instead." // pages.MsgUndoMovedPage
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
