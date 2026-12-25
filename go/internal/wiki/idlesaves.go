// The idle saves' loop (docs/spec/editor.md, Saved after 10 minutes):
// every idleSaveEvery it saves the drafts that sat idle long enough as
// versions in their writers' names (content's CommitIdleDraft), each under
// the page lock taken for it alone, so an editor's save waits at most one
// commit; before them it looks again at the git locks the start left
// (idleLook). Started by main beside the morning mails' loop, stopped by
// Settle. It is no request: it neither counts as use for the idle exit
// nor wakes a Zonewiki started on a socket.

package wiki

import (
	"slices"
	"time"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// idleSaveEvery: how often the loop looks for drafts left idle. One whose
// save failed waits longer after each failure (shared.RetryWait).
const idleSaveEvery = 30 * time.Second

// idleSaveFailure: a draft whose save failed: its Since then, the wait
// before the next try and when that is. An alias, so the field of Wiki
// that holds them names no type of the wiki's (the doors' guard).
type idleSaveFailure = struct {
	since, next time.Time
	wait        time.Duration
}

// StartIdleSaves starts the loop that saves drafts left idle, once: a
// second call while it runs starts nothing.
func (wk *Wiki) StartIdleSaves() {
	wk.idleSaves.mu.Lock()
	defer wk.idleSaves.mu.Unlock()
	if wk.idleSaves.stop != nil {
		return
	}
	stop, done := make(chan struct{}), make(chan struct{})
	wk.idleSaves.stop, wk.idleSaves.done = stop, done
	go func() {
		defer close(done)
		tick := time.NewTicker(idleSaveEvery)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				wk.idleLook(time.Now(), stop)
			}
		}
	}()
}

// idleLook: one look of the loop at now, the machine's time: its wall time
// as a draft's Since is, its monotonic one for the locks of a stopped git
// the start left (ClearLeftLocks). Where one goes, the task files whose
// commits failed beside it are committed as a start does
// (CommitLeftTaskFiles), who wrote them named beside; a page's text is a draft, as after any failed
// commit, saved like the others (saveIdleDrafts).
func (wk *Wiki) idleLook(now time.Time, stop <-chan struct{}) {
	if wk.Store.ClearLeftLocks(now) {
		wk.Tasks.CommitLeftTaskFiles()
	}
	wk.saveIdleDrafts(now, stop)
}

// stopIdleSaves ends the loop and waits for it (a save under way
// finishes); nothing where none runs.
func (wk *Wiki) stopIdleSaves() {
	wk.idleSaves.mu.Lock()
	stop, done := wk.idleSaves.stop, wk.idleSaves.done
	wk.idleSaves.stop, wk.idleSaves.done = nil, nil
	wk.idleSaves.mu.Unlock()
	if stop != nil {
		close(stop)
		<-done
	}
}

// saveIdleDrafts: idleLook's saves: the drafts that may be due
// read without the lock, then each saved under a hold of its own
// (CommitIdleDraft), until stop is closed; one that failed waits out its
// backoff (idleSaveDue, idleSaveTried).
func (wk *Wiki) saveIdleDrafts(now time.Time, stop <-chan struct{}) {
	ds, err := wk.Content.IdleDrafts(now)
	if err != nil {
		oplog.Logf("the drafts left idle can't be read: %v", err)
		return
	}
	wk.idleSavesForgetGone(ds)
	for _, d := range ds {
		select {
		case <-stop:
			return
		default:
		}
		if !wk.idleSaveDue(d, now) {
			continue
		}
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.Content.CommitIdleDraft(ph, d.Rel, now) })
		wk.idleSaveTried(d, now, err)
	}
}

// idleSaveDue: whether d is tried at now: not while the save of the same
// draft (its Since unchanged) failed and its backoff hasn't passed.
func (wk *Wiki) idleSaveDue(d storage.Unversioned, now time.Time) bool {
	wk.idleSaves.mu.Lock()
	defer wk.idleSaves.mu.Unlock()
	f, failed := wk.idleSaves.failed[d.Rel]
	return !failed || !f.since.Equal(d.Since) || !now.Before(f.next)
}

// idleSaveTried notes how the save of d at now went (err): a failure
// tried again after a minute, then after twice the wait each time, up to
// an hour, logged at its first; a draft written again starts anew; one
// that failed before and now went through is logged once more.
func (wk *Wiki) idleSaveTried(d storage.Unversioned, now time.Time, err error) {
	wk.idleSaves.mu.Lock()
	defer wk.idleSaves.mu.Unlock()
	f, failed := wk.idleSaves.failed[d.Rel]
	switch {
	case err == nil && failed:
		delete(wk.idleSaves.failed, d.Rel)
		oplog.Logf("the draft of %s, idle, is past its failure: saved or left as it needs", d.Rel)
	case err == nil:
	case failed && f.since.Equal(d.Since):
		f.wait = shared.RetryWait(f.wait)
		f.next = now.Add(f.wait)
		wk.idleSaves.failed[d.Rel] = f
	default:
		if wk.idleSaves.failed == nil {
			wk.idleSaves.failed = map[string]idleSaveFailure{}
		}
		wait := shared.RetryWait(0)
		wk.idleSaves.failed[d.Rel] = idleSaveFailure{since: d.Since, wait: wait, next: now.Add(wait)}
		oplog.Logf("the draft of %s, idle, couldn't be saved as a version (tried again after a minute, then less often): %v", d.Rel, err)
	}
}

// idleSavesForgetGone: the failures of drafts no longer due (committed,
// written again, gone) forgotten, so the record holds the drafts there.
func (wk *Wiki) idleSavesForgetGone(ds []storage.Unversioned) {
	wk.idleSaves.mu.Lock()
	defer wk.idleSaves.mu.Unlock()
	for rel := range wk.idleSaves.failed {
		if !slices.ContainsFunc(ds, func(d storage.Unversioned) bool { return d.Rel == rel }) {
			delete(wk.idleSaves.failed, rel)
		}
	}
}
