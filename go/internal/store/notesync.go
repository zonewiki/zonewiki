// Whether the line that closes a save in the saved note is synced in the
// background (gitstore's NoteSync, one per repository): a server's alone.

package store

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
