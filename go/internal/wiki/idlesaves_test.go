package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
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

	path := filepath.Join(wk.Store.Cfg.Data, "main", "p.md")
	writeTestPage(t, wk, "main/p.md")
	wk.Store.NoteDraft(path, "alice")
	later := time.Now().Add(time.Hour)
	stopped := make(chan struct{})
	close(stopped)
	wk.saveIdleDrafts(later, stopped)
	if !idleSavesUncommitted(t, wk, path) {
		t.Error("a look told to stop saved a draft")
	}
	wk.saveIdleDrafts(later, make(chan struct{}))
	if got := strings.TrimSpace(storetest.GitIn(t, wk.Store, "main", "log", "-1", "--format=%an: %s", "--", "p.md").Stdout); got != "alice: Save main/p" {
		t.Errorf("the idle draft's version: %q; want alice's Save main/p", got)
	}
}

// A task written while a stopped git's lock, too young for the start to
// remove, fails its commit is committed, as a start does, its writer named,
// by the look that finds the lock lying there still after its minute; not before.
func TestTheLoopCommitsWhatAStoppedGitsLockKeptBack(t *testing.T) {
	t.Parallel()
	if storetest.KeptWhole() {
		t.Skip("no git holds a lock on this store")
	}
	wk := importOpWiki(t)
	const home = "~/alice/home"
	lock := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(home), ".git", "index.lock")
	if err := errors.Join(os.WriteFile(lock, nil, 0o666), wk.Store.GitSetup()); err != nil { // the next start
		t.Fatal(err)
	}
	data := JSONObj{}
	data.Set("title", "Water the plants")
	data.Set("list", "")                                                    // the Inbox, in her home
	_, _ = wk.Tasks.CreateTask(access.AsUser("alice"), data, "Create task") // in its file, uncommitted
	last := func() string {
		return strings.TrimSpace(storetest.GitIn(t, wk.Store, home, "log", "-1", "--format=%an: %s%n%(trailers:key=Co-authored-by,valueonly)", "--", "_tasks/tasks.json").Stdout)
	}
	now := time.Now()
	wk.idleLook(now.Add(30*time.Second), nil)
	if got := last(); got != "" {
		t.Errorf("within the lock's minute: committed as %q", got)
	}
	wk.idleLook(now.Add(2*time.Minute), nil)
	if got := last(); !strings.HasPrefix(got, "Zonewiki: Save tasks not committed before\nalice") {
		t.Errorf("after the lock's minute the task's commit is %q; want Zonewiki's, with alice", got)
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
// once, and once more when it goes through. Not parallel: plaintest.StderrOf
// swaps the process's standard error.
func TestAFailingIdleSaveBacksOff(t *testing.T) {
	wk := importOpWiki(t)
	path := filepath.Join(wk.Store.Cfg.Data, "main", "p.md")
	writeTestPage(t, wk, "main/p.md")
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
		return plaintest.StderrOf(t, func() { wk.saveIdleDrafts(at.Add(after), never) })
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

// A draft written again after its save failed (its Since moved) is tried
// at once and its failure logged anew, its wait back at a minute; the
// wait doubles up to an hour and stays there. Not parallel: plaintest.StderrOf
// swaps the process's standard error.
func TestAnIdleSaveBackoffStartsAnewAndStopsAtAnHour(t *testing.T) {
	wk := &Wiki{}
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	d := storage.Unversioned{Rel: "p.md", Writers: []string{"alice"}, Since: at.Add(-time.Hour)}
	failed := errors.New("the commit refused")
	if said := plaintest.StderrOf(t, func() { wk.idleSaveTried(d, at, failed) }); !strings.Contains(said, "couldn't be saved") {
		t.Errorf("the first failure said %q", said)
	}
	again := d
	again.Since = at.Add(10 * time.Second)
	if !wk.idleSaveDue(again, at.Add(20*time.Second)) || wk.idleSaveDue(d, at.Add(20*time.Second)) {
		t.Error("written again: not tried at once, or the old draft tried before its minute")
	}
	if said := plaintest.StderrOf(t, func() { wk.idleSaveTried(again, at.Add(20*time.Second), failed) }); !strings.Contains(said, "couldn't be saved") ||
		wk.idleSaves.failed["p.md"].wait != time.Minute {
		t.Errorf("written again and failed: said %q, wait %v; want logged anew, a minute", said, wk.idleSaves.failed["p.md"].wait)
	}
	now := at
	for range 10 {
		now = wk.idleSaves.failed["p.md"].next
		wk.idleSaveTried(again, now, failed)
	}
	if f := wk.idleSaves.failed["p.md"]; f.wait != time.Hour || !f.next.Equal(now.Add(time.Hour)) ||
		wk.idleSaveDue(again, now.Add(59*time.Minute)) || !wk.idleSaveDue(again, now.Add(time.Hour)) {
		t.Errorf("after ten failures: wait %v, next %v from %v; want an hour", f.wait, f.next, now)
	}
}
