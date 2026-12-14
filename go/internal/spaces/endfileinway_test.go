package spaces

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
)

// An end's move into a folder past a file (spaces/shed/raw a file, the
// folder raw/beds) tells its owner, who writes there, that a file is in
// the way, not that the folder's name is none a page may have
// (moveFolderInto's UnsafeRefusal). The end itself is refused before it
// (the place's folder check, in its own words): nothing moves and the
// space doesn't end.
func TestAnEndIntoAFolderPastAFileSaysTheFileIsInTheWay(t *testing.T) {
	spacesNotYetOnSQLite(t, "a folder move past a file at a folder's name on its way goes ahead on SQLite (content's MoveFolder: no file-in-the-way check through the store); owed b6-8b3")
	wk := spacesOpsWiki(t)
	alice := access.AsUser("alice")
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\n")
	spacesByHand(t, wk, "spaces/garden/beds.md", "# P\n") // spacesOpsWiki's, in the store that keeps the wiki
	spacesByHand(t, wk, "spaces/shed/raw", "raw")
	_, err := spacesEndIt(t, wk, alice, "garden", SpacePagesMove, "shed", "raw/beds")
	_, direct := wk.moveFolderInto(alice, "spaces/garden", "spaces/shed/raw/beds", nil, "moved", "left", "ending")
	if err == nil {
		t.Error("the end went ahead")
	}
	if got := fmt.Sprint(direct); !strings.Contains(got, "a file is where a folder on its way would be") {
		t.Errorf("its move: %s", got)
	}
	if !spacesThere(t, wk, "spaces/garden/beds.md") {
		t.Error("the garden's page isn't there")
	}
	if b := spacesTextOf(t, wk, "spaces/shed/raw"); b != "raw" {
		t.Errorf("the file in the way: %q", b)
	}
	if sp, _ := wk.Space("garden"); sp.Ended {
		t.Error("the garden ended")
	}
}

// An end's move whose pages went, but whose removal of the rest of the
// folder can't be done whole (an inner repository's .git, which the store
// never names), says the pages moved and nothing else was deleted: the
// rest left as it was, never "nothing moved".
func TestAnEndsMoveSaysTheRestIsLeftWhereItCantGoWhole(t *testing.T) {
	spacesOnDiskOnly(t, "an inner repository's .git, which only a disk holds")
	wk := spacesOpsWiki(t)
	alice := access.AsUser("alice")
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\n")
	spacesPutFile(t, wk, "spaces/garden/inner/.git/HEAD", []byte("ref"))
	spacesPutFile(t, wk, "spaces/garden/notes.txt", []byte("notes"))
	paths, _, _ := wk.FolderHolds("spaces/garden")
	uncommitted, err := wk.moveFolderInto(alice, "spaces/garden", "spaces/shed/beds", paths, "moved", "left", "ending")
	if err != nil || !strings.HasPrefix(fmt.Sprint(uncommitted), "The pages moved, but nothing else of spaces/garden was deleted") {
		t.Errorf("the move: %v, %v", uncommitted, err)
	}
	for rel, want := range map[string]bool{"spaces/shed/beds/beds.md": true, "spaces/garden/beds.md": false, "spaces/garden/notes.txt": true} {
		if _, err := os.Stat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))); (err == nil) != want {
			t.Errorf("%s there: %v", rel, err == nil)
		}
	}
}
