package wiki

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The idle saves' loop starts once, and Settle stops it and waits for
// it, a second Settle finding nothing to stop; one look of it saves a
// draft left idle in its writer's name, under the page lock it takes
// itself, and stops at once where it is told to.
func TestIdleSavesStartOnceAndSettleStopsThem(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	wk.StartIdleSaves()
	stop, done := wk.idleSaves.stop, wk.idleSaves.done
	wk.StartIdleSaves()
	if stop == nil || wk.idleSaves.stop != stop {
		t.Fatal("the loop not started, or started twice")
	}
	wk.Settle()
	select {
	case <-done:
	default:
		t.Error("Settle returned while the loop still ran")
	}
	if wk.idleSaves.stop != nil {
		t.Error("the stopped loop still noted as running")
	}
	wk.Settle()

	path := filepath.Join(wk.Store.Cfg.Data, "p.md")
	writeTestPage(t, wk, "p.md")
	wk.Store.NoteDraft(path, "alice")
	later := time.Now().Add(time.Hour)
	stopped := make(chan struct{})
	close(stopped)
	wk.saveIdleDrafts(later, stopped)
	if !idleSavesUncommitted(t, wk, path) {
		t.Error("a look told to stop saved a draft")
	}
	wk.saveIdleDrafts(later, make(chan struct{}))
	if got := strings.TrimSpace(wk.Store.RunGit("log", "-1", "--format=%an: %s", "--", "p.md").Stdout); got != "alice: Save p" {
		t.Errorf("the idle draft's version: %q; want alice's Save p", got)
	}
}

// idleSavesUncommitted: whether the file at path holds text not in a
// version, failing the test where that can't be read.
func idleSavesUncommitted(t *testing.T, wk *Wiki, path string) bool {
	t.Helper()
	held, err := wk.Shared.IsUncommitted(path)
	if err != nil {
		t.Fatal(err)
	}
	return held
}
