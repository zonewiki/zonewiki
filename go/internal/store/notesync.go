// The line that closes a save in the saved note (gitstore's savednote.go)
// synced in the background, per repository: no save waits for it, and a
// power cut soon after a save finds the note saying which commit it made.

package store

import (
	"errors"
	"io/fs"
	"sync"
	"sync/atomic"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/oplog"
)

// NoteSync: the sync of a repository's saved note: whether one runs, and
// whether a line was closed since it began; its own lock, never held over a
// sync. Its fields are set before the first Soon.
type NoteSync struct {
	Dir    func() string // the repository's folder, asked before each sync
	Space  string        // the space's name, for the log
	Unsure *atomic.Bool  // Options.NoteUnsure

	mu             sync.Mutex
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
// Options.NoteClosed), where the server turned that on (KeepNotesSynced).
func (r *repo) syncNoteSoon() {
	if r.st.syncsNotes.Load() {
		r.noteSync.Soon()
	}
}

// Soon: the note synced in the background (Options.NoteClosed, under the
// commit lock, so it only marks it due): at once, or after the sync that
// runs, one for every line closed meanwhile.
func (n *NoteSync) Soon() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.again = true
	if !n.running {
		n.running = true
		go n.syncTillNoneDue()
	}
}

// syncTillNoneDue: the note synced till no line was closed since the last
// sync began. Without the commit lock: a line of the next save may go to the
// disk with it, early, which does no harm. A failure is no save's: logged,
// the first till one succeeds, and not tried again, as the next save writes
// the note anew (Options.NoteUnsure). A note that went away meanwhile is
// none: it was synced before it was renamed, or it isn't needed any more.
func (n *NoteSync) syncTillNoneDue() {
	for n.due() {
		err := gitstore.SyncSaved(n.Dir(), n.Unsure)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil && !n.failing {
			oplog.Logf("git: the end of the last save in the space %q may not be on disk yet (the save itself is): %v", n.Space, err)
		}
		n.failing = err != nil
	}
}

// Runs: whether a sync runs or is due, so that a failure may not be
// remembered yet.
func (n *NoteSync) Runs() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.running
}

// due: whether a line was closed since the last sync began; if not, none
// runs from now on.
func (n *NoteSync) due() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.running, n.again = n.again, false
	return n.running
}
