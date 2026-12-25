package shared

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store/storetest"
)

// A write to many pages that can't learn which of them hold text not in
// git yet is refused: its commit would take their text as its author's.
func TestPendingPagesGitCantNameRefuseTheWrite(t *testing.T) {
	storetest.OnDiskOnly(t, "git status failing: only git has it")
	cn := testShared(t, nil)
	storetest.GitOn(t, cn.Store)
	path := filepath.Join(cn.Cfg.Data, "main", "p.md")
	accesstest.WritePage(t, cn.Access, "main/p.md")
	plaintest.FailingGit(t, "status")
	var err error
	said := plaintest.StderrOf(t, func() {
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
