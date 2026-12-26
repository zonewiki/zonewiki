// The line that closes a save in the saved note (gitstore's savednote.go)
// synced in the background, per repository: no save waits for it, and a
// power cut soon after a save finds the note saying which commit it made.

package store

import (
	"errors"
	"io/fs"
	"sync"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/oplog"
)

// noteSync: the sync of a repository's saved note: whether one runs, and
// whether a line was closed since it began; its own lock, never held over a
// sync.
type noteSync struct {
	sync.Mutex
	running, again bool
	failing        bool // the last one failed: said in the log; the running one's alone
}

// KeepNotesSynced: from now on a line that closes a save's in a saved note
// is synced, in the background. For the start of a server alone, once the
// wiki is ready: a command ends before it, and a test that swaps
// atomicfile.SyncFile would swap it under the sync.
//
//zone:door main
func (st *Store) KeepNotesSynced() { st.syncsNotes.Store(true) }

// syncNoteSoon: r's saved note synced in the background (gitstore's
// Options.NoteClosed, under CommitMu, so it only marks it due): at once, or
// after the sync that runs, one for every line closed meanwhile.
func (r *repo) syncNoteSoon() {
	if !r.st.syncsNotes.Load() {
		return
	}
	n := &r.noteSync
	n.Lock()
	defer n.Unlock()
	n.again = true
	if !n.running {
		n.running = true
		go r.syncNotes()
	}
}

// syncNotes: r's note synced till no line was closed since the last sync
// began. Without CommitMu: a line of the next save may go to the disk with
// it, early, which does no harm. A failure is no save's: logged, the first
// till one succeeds, and not tried again, as the next save writes the note
// anew (gitstore's Options.NoteUnsure). A note that went away meanwhile is
// none: it was synced before it was renamed, or it isn't needed any more.
func (r *repo) syncNotes() {
	for r.noteSync.due() {
		err := gitstore.SyncSaved(r.dir(), &r.noteUnsure)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil && !r.noteSync.failing {
			oplog.Logf("git: the end of the last save in the space %q may not be on disk yet (the save itself is): %v", r.key, err)
		}
		r.noteSync.failing = err != nil
	}
}

// runs: whether a sync runs or is due, so that a failure may not be
// remembered yet.
func (n *noteSync) runs() bool {
	n.Lock()
	defer n.Unlock()
	return n.running
}

// due: whether a line was closed since the last sync began; if not, none
// runs from now on.
func (n *noteSync) due() bool {
	n.Lock()
	defer n.Unlock()
	n.running, n.again = n.again, false
	return n.running
}
