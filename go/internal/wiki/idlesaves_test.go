package wiki

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/store"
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

// A draft whose save fails is tried again after a minute, then after
// twice the wait each time, not at every look; its failure is logged
// once, and once more when it goes through. Not parallel: stderrOf
// swaps the process's standard error.
func TestAFailingIdleSaveBacksOff(t *testing.T) {
	wk := importOpWiki(t)
	path := filepath.Join(wk.Store.Cfg.Data, "p.md")
	writeTestPage(t, wk, "p.md")
	wk.Store.NoteDraft(path, "alice")
	tries, fail := 0, true
	wk.Store.Steps = func(step store.Step, _ store.Landing) error {
		if step != store.StepCommit {
			return nil
		}
		tries++
		if fail {
			return errors.New("the commit refused")
		}
		return nil
	}
	at := time.Now().Add(time.Hour)
	never := make(chan struct{})
	look := func(after time.Duration) string {
		return stderrOf(t, func() { wk.saveIdleDrafts(at.Add(after), never) })
	}
	first, second := look(0), look(30*time.Second)
	if tries != 1 || strings.Count(first+second, "couldn't be saved") != 1 || second != "" {
		t.Errorf("two looks: %d tries, said %q then %q; want one try, one line", tries, first, second)
	}
	if look(61 * time.Second); tries != 2 {
		t.Errorf("after a minute: %d tries; want a second", tries)
	}
	if said := look(2 * time.Minute); tries != 2 || said != "" {
		t.Errorf("before the doubled wait: %d tries, said %q", tries, said)
	}
	fail = false
	if said := look(4 * time.Minute); tries != 3 || !strings.Contains(said, "past its failure") || idleSavesUncommitted(t, wk, path) {
		t.Errorf("once it goes through: %d tries, said %q", tries, said)
	}
	if len(wk.idleSaves.failed) != 0 {
		t.Errorf("failures kept: %v", wk.idleSaves.failed)
	}
}
