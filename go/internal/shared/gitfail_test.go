package shared

import (
	"path/filepath"
	"strings"
	"testing"
)

// A write to many pages that can't learn which of them hold text not in
// git yet is refused: its commit would take their text as its author's.
func TestPendingPagesGitCantNameRefuseTheWrite(t *testing.T) {
	storeOnDiskOnly(t, "git status failing: only git has it")
	cn := testShared(t, nil)
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cn.Cfg.Data, "p.md")
	writeTestPage(t, cn, "p.md")
	failingGit(t, "status")
	var err error
	said := stderrOf(t, func() {
		cn.WithPagesLocked(func(ph PagesHeld) { _, err = cn.KeepPendingPages(ph, []string{path}, "p") })
	})
	if err == nil {
		t.Fatal("kept nothing, said nothing")
	}
	// git status reads the whole wiki: what it says may name a file of a
	// space the writer isn't in (an assistant reads the error whole).
	if strings.Contains(err.Error(), "purpose") || !strings.Contains(said, "purpose") {
		t.Errorf("told %q, logged %q", err, said)
	}
}
