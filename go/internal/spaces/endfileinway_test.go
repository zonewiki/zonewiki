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
	wk := spacesOpsWiki(t)
	alice := access.AsUser("alice")
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\n")
	spacesPutFile(t, wk, "spaces/shed/raw", []byte("raw"))
	_, err := spacesEndIt(t, wk, alice, "garden", SpacePagesMove, "shed", "raw/beds")
	_, direct := wk.moveFolderInto(alice, "spaces/garden", "spaces/shed/raw/beds", nil, "moved", "left", "ending")
	if err == nil {
		t.Error("the end went ahead")
	}
	if got := fmt.Sprint(direct); !strings.Contains(got, "a file is where a folder on its way would be") {
		t.Errorf("its move: %s", got)
	}
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, "spaces", "garden", "beds.md")); err != nil {
		t.Errorf("the garden's page: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(wk.Cfg.Data, "spaces", "shed", "raw")); err != nil || string(b) != "raw" {
		t.Errorf("the file in the way: %q, %v", b, err)
	}
	if sp, _ := wk.Space("garden"); sp.Ended {
		t.Error("the garden ended")
	}
}
