package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// What git couldn't say of a page (its status failed) is not kept for the
// page's next view: that view asks again, and shows the page's change as
// git then says it (F6).
func TestLastChangedKeepsNoFailedAnswer(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's status failing, of a page left uncommitted on disk")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	storetest.GitOn(t, wk.Store)
	path := filepath.Join(wk.Store.Cfg.Data, "main/p.md")
	wikitest.WritePage(t, wk, "main/p.md") // never committed
	sv := web(wk)
	realPath := os.Getenv("PATH")
	wikitest.FailingGit(t, "status")
	sv.lastChanged("main/p", path, "P")
	t.Setenv("PATH", realPath)
	before := sv.changeLookups.Load()
	if _, commit, _ := sv.lastChanged("main/p", path, "P"); commit == nil || sv.changeLookups.Load()-before != 1 {
		t.Errorf("after a failed status: %v, asked %d", commit, sv.changeLookups.Load()-before)
	}
}
