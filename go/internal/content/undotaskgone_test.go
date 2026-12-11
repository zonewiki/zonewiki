package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
)

// The files of a task that isn't there (deleted for good, or never made)
// are the main space's past, read by its members but written on disk for
// no one: the undo of a commit of them is refused in words that say so,
// none of the upgrade's that once moved folders into spaces/.
func TestUndoOfAGoneTasksFilesSaysTheTaskIsGone(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	rel := "_tasks/files/t-gone/_assets/g.txt"
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte("g\n"), 0o666) != nil {
		t.Fatal(rel)
	}
	if err := cn.GitCommit("alice", "Attach g.txt", p); err != nil {
		t.Fatal(err)
	}
	sha := headSHA(t, cn)
	alice := access.AsUser("alice")
	if cn.CanSeePath(alice, rel) || !cn.CanSeeInHistoryAt(alice, rel, sha) {
		t.Fatalf("alice should read %s in its past alone", rel)
	}
	err := cn.CheckUndo(alice, []string{sha})
	if err == nil || strings.Contains(err.Error(), "upgrade") || !strings.Contains(err.Error(), "task") {
		t.Errorf("the undo of a gone task's files: %v", err)
	}
}
