// Who wrote a rel's uncommitted text (docs/spec/editor.md, Several
// editors): noted by a draft's Land and by a Land that failed with its
// writes in place, forgotten by the commit that takes the rel, so a later
// commit names its author (the last writer of the set a shared draft
// names: a write onto a note the file bears out joins it), and since when (the last write that left the
// text unversioned). In memory only, per rel (never per page name: a
// page's file and an upload beside it are two writers' apart). A note
// holds the hash of the bytes Zonewiki left in the file: where the file
// holds others now (a hand edit, a commit made by hand and an edit
// after, the file removed), the note is no one's draft and is forgotten.

package gitstore

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"
	"zonewiki/internal/storage"
)

// DraftMap: the drafts a wiki's git store knows, rel -> its writers and
// since when, under its own lock (a reader holds no commit lock); the
// zero DraftMap is empty.
type DraftMap struct {
	mu sync.Mutex
	by map[string]draftNote
}

// draftNote: a draft's writers (storage.Unversioned's Writers: the last
// last, none for Zonewiki's own), the wall time of its last write, and
// the hash of the file as that write left it (draftHash). Its writers
// are never changed in place: a change notes a new slice, so a set
// handed out (All, DraftOf) stays as it was.
type draftNote struct {
	writers []string
	since   time.Time
	hash    string
}

// draftUnread: the hash a note keeps where the file couldn't be read
// when noted: no file read bears it out.
const draftUnread = "unread"

// draftHash: the hash of the file rel under root as it is now, "" where
// none is there (a draft's removal is noted so, and holds while no file
// is there); ok false where it can't be read (a folder, no permission):
// never "the file noted", so a note fails closed.
func draftHash(root, rel string) (hash string, ok bool) {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", true
	case err != nil:
		return draftUnread, false
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), true
}

// bears: whether the file rel under root still holds what n's write
// left.
func (n draftNote) bears(root, rel string) bool {
	hash, ok := draftHash(root, rel)
	return ok && hash == n.hash
}

// DraftOf: who wrote rel's uncommitted text under root and since when
// (none and the zero time: none noted; none and a time: Zonewiki's
// own), where the file still holds what that write left (draftHash),
// the set as noted (never changed later: draftNote); a note the file no longer bears out is
// left out, not forgotten: a reader without the pages lock must not
// forget a note a failed Land is about to keep (KeepDraft).
func (d *DraftMap) DraftOf(root, rel string) ([]string, time.Time) {
	d.mu.Lock()
	n := d.by[rel]
	d.mu.Unlock()
	if n.bears(root, rel) {
		return n.writers, n.since
	}
	return nil, time.Time{}
}

// DraftOfHeld: DraftOf, for a caller under the pages lock, where no
// Land runs (store.Store.ForgettingDraft, for shared.Shared.DraftHeld,
// which takes the lock's PagesHeld): a note the file was read and no
// longer bears out is forgotten too, unless a write noted rel again
// meanwhile. A file that can't be read tells no writer and forgets
// nothing: a read error is no hand edit.
func (d *DraftMap) DraftOfHeld(root, rel string) ([]string, time.Time) {
	d.mu.Lock()
	n, noted := d.by[rel]
	d.mu.Unlock()
	if !noted {
		return nil, time.Time{}
	}
	hash, ok := draftHash(root, rel)
	if !ok {
		return nil, time.Time{}
	}
	if hash == n.hash {
		return n.writers, n.since
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if now := d.by[rel]; now.hash == n.hash && now.since.Equal(n.since) {
		delete(d.by, rel)
	}
	return nil, time.Time{}
}

// WritersBefore: the writers a write onto rel under root, about to be
// placed, joins (Land reads it under the commit lock before placing):
// the note's where the file still bears it out, and also where the file
// can't be read (fail closed: an unread file never drops a writer from
// the set); none where nothing is noted or the file holds others (a
// hand edit since: the write's writer is alone, as before the join).
func (d *DraftMap) WritersBefore(root, rel string) []string {
	d.mu.Lock()
	n, noted := d.by[rel]
	d.mu.Unlock()
	if !noted {
		return nil
	}
	if hash, ok := draftHash(root, rel); ok && hash != n.hash {
		return nil
	}
	return n.writers
}

// NoteDraft: user wrote rel under root without committing it, now (the
// machine's wall time, as a version's time is), the note holding the
// file as the write left it and the writers before (WritersBefore) with
// user joined (storage.JoinWriters: Zonewiki's "" joins none).
func (d *DraftMap) NoteDraft(root, rel, user string, before []string) {
	hash, _ := draftHash(root, rel)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.by == nil {
		d.by = map[string]draftNote{}
	}
	d.by[rel] = draftNote{writers: storage.JoinWriters(before, user), since: time.Now(), hash: hash}
}

// KeepDraft: a Land by user that failed left rel under root uncommitted.
// Where nobody is noted, user is. Where the Land wrote rel, user joins
// the writers noted (storage.JoinWriters), but for Zonewiki's own draft
// (none named), which stays its own, so the exit's CommitDrafts doesn't
// commit Zonewiki's change under the user's name; the time and the
// file's hash move to now's. Where it only meant to commit rel, the note
// stays as it was (a failed commit is no typing). All under the map's
// lock.
func (d *DraftMap) KeepDraft(root, rel, user string, wrote bool) {
	hash, _ := draftHash(root, rel)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.by == nil {
		d.by = map[string]draftNote{}
	}
	n, noted := d.by[rel]
	switch {
	case !noted:
		d.by[rel] = draftNote{writers: storage.JoinWriters(nil, user), since: time.Now(), hash: hash}
	case wrote:
		if len(n.writers) > 0 {
			n.writers = storage.JoinWriters(n.writers, user)
		}
		n.since, n.hash = time.Now(), hash
		d.by[rel] = n
	}
}

// ForgetDrafts: rels were committed.
func (d *DraftMap) ForgetDrafts(rels ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, rel := range rels {
		delete(d.by, rel)
	}
}

// All: the drafts under root (rel -> its Rel, Writers and Since; How is
// not known here), each where the file still bears its note out (as
// DraftOf reads it), for a reader that walks them without the map's
// lock or the pages lock: a stale note is left out, not forgotten (only
// DraftOfHeld forgets).
func (d *DraftMap) All(root string) map[string]storage.Unversioned {
	d.mu.Lock()
	notes := maps.Clone(d.by)
	d.mu.Unlock()
	all := make(map[string]storage.Unversioned, len(notes))
	for rel, n := range notes {
		if n.bears(root, rel) {
			all[rel] = storage.Unversioned{Rel: rel, Writers: n.writers, Since: n.since}
		}
	}
	return all
}
