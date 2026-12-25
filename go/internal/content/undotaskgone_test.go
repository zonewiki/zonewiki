package content

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
)

// The files of a task that isn't there (deleted for good, or never made)
// are the main space's past, read by its members but written on disk for
// no one: the undo of a commit of them is refused in words that say so,
// none of the upgrade's that once moved folders into spaces/.
func TestUndoOfAGoneTasksFilesSaysTheTaskIsGone(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	rel := layouttest.TaskUpload(layouttest.Main, "t-gone", "g.txt")
	sha := accesstest.Land(t, cn.Access, "alice", "Attach g.txt", map[string]*string{rel: plaintest.TextPtr("g\n")})
	alice := access.AsUser("alice")
	if cn.CanSeePath(alice, rel) || !cn.CanSeeInHistory(alice, rel) {
		t.Fatalf("alice should read %s in its past alone", rel)
	}
	err := cn.CheckUndo(alice, versionAtMain(t, cn, sha))
	if err == nil || strings.Contains(err.Error(), "upgrade") || !strings.Contains(err.Error(), "task") {
		t.Errorf("the undo of a gone task's files: %v", err)
	}
}
