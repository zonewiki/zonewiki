// The idle saves' loop (docs/spec/editor.md, Saved after 10 minutes):
// every idleSaveEvery it saves the drafts that sat idle long enough as
// versions in their writers' names (content's CommitIdleDraft), each under
// the page lock taken for it alone, so an editor's save waits at most one
// commit. Started by main beside the morning mails' loop, stopped by
// Settle. It is no request: it neither counts as use for the idle exit
// nor wakes a Zonewiki started on a socket.

package wiki

import (
	"time"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
)

// idleSaveEvery: how often the loop looks for drafts left idle.
const idleSaveEvery = 30 * time.Second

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
				// The machine's wall time, as a draft's Since is.
				wk.saveIdleDrafts(time.Now(), stop)
			}
		}
	}()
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

// saveIdleDrafts: one look of the loop at now: the drafts that may be due
// read without the lock, then each saved under a hold of its own
// (CommitIdleDraft, which logs a failure), until stop is closed.
func (wk *Wiki) saveIdleDrafts(now time.Time, stop <-chan struct{}) {
	rels, err := wk.Content.IdleDrafts(now)
	if err != nil {
		oplog.Logf("the drafts left idle can't be read: %v", err)
		return
	}
	for _, rel := range rels {
		select {
		case <-stop:
			return
		default:
		}
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { _ = wk.Content.CommitIdleDraft(ph, rel, now) })
	}
}
