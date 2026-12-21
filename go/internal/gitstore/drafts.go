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
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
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
// is there); draftUnread and the error where it can't be read (a folder,
// no permission): never "the file noted", so a note fails closed.
func draftHash(root, rel string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return draftUnread, err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// bears: whether the file rel under root still holds what n's write
// left.
func (n draftNote) bears(root, rel string) bool {
	hash, err := draftHash(root, rel)
	return err == nil && hash == n.hash
}

// DraftOf: who wrote rel's uncommitted text under root and since when
// (none and the zero time: none noted; none and a time: Zonewiki's
// own), where the file still holds what that write left (draftHash),
// the set as noted (never changed later: draftNote); a note the file no
// longer bears out is left out, not forgotten: a reader without the
// pages lock must not forget a note a failed Land is about to keep
// (KeepDraft). An error where rel is noted and its file can't be read:
// who wrote it can't be told, and a commit taking it would drop its
// writers (store's coWriterLines refuses on it). A rel with no note
// isn't read (store's LandWrites asks of every file it lands, an
// upload's too).
func (d *DraftMap) DraftOf(root, rel string) ([]string, time.Time, error) {
	d.mu.Lock()
	n, noted := d.by[rel]
	d.mu.Unlock()
	if !noted {
		return nil, time.Time{}, nil
	}
	hash, err := draftHash(root, rel)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("who wrote %s's draft can't be told: %w", rel, err)
	}
	if hash == n.hash {
		return slices.Clone(n.writers), n.since, nil
	}
	return nil, time.Time{}, nil
}

// DraftOfHeld: DraftOf, for a caller under the pages lock, where no
// Land runs (store.Store.ForgettingDraft, for shared.Shared.DraftHeld,
// which takes the lock's PagesHeld): a note the file was read and no
// longer bears out is forgotten too, unless a write noted rel again
// meanwhile. A file that can't be read is DraftOf's error and forgets
// nothing: a read error is no hand edit.
func (d *DraftMap) DraftOfHeld(root, rel string) ([]string, time.Time, error) {
	d.mu.Lock()
	n, noted := d.by[rel]
	d.mu.Unlock()
	if !noted {
		return nil, time.Time{}, nil
	}
	hash, err := draftHash(root, rel)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("who wrote %s's draft can't be told: %w", rel, err)
	}
	if hash == n.hash {
		return slices.Clone(n.writers), n.since, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if now := d.by[rel]; now.hash == n.hash && now.since.Equal(n.since) {
		delete(d.by, rel)
	}
	return nil, time.Time{}, nil
}

// WritersBefore: the writers a write onto rel under root, about to be
// placed, joins (Land reads it under the commit lock before placing),
// and whether a note holds there: the note's where the file still bears
// it out, and also where the file can't be read (fail closed: an unread
// file never drops a writer from the set); none and false where nothing
// is noted or the file holds others (a hand edit since: the write's
// writer is alone, as before the join).
func (d *DraftMap) WritersBefore(root, rel string) ([]string, bool) {
	d.mu.Lock()
	n, noted := d.by[rel]
	d.mu.Unlock()
	if !noted {
		return nil, false
	}
	if hash, err := draftHash(root, rel); err == nil && hash != n.hash {
		return nil, false
	}
	return slices.Clone(n.writers), true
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

// KeepDraft: a Land by user that failed left rel under root uncommitted
// without writing it (it only meant to commit it, or what it wrote
// there is not known): a note there stays as it was, time and all (a
// failed commit is no typing); where nobody is noted, user is, since
// now. A rel the Land wrote is noted by NoteDraft (Options.keepDrafts).
// Under the map's lock.
func (d *DraftMap) KeepDraft(root, rel, user string) {
	hash, _ := draftHash(root, rel)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.by == nil {
		d.by = map[string]draftNote{}
	}
	if _, noted := d.by[rel]; !noted {
		d.by[rel] = draftNote{writers: storage.JoinWriters(nil, user), since: time.Now(), hash: hash}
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

// HandOver: every note of d moved to to, in place of to's own (none
// left in d): a repository's folder renamed with its files, whose rels
// inside it stay (a space's move), keeps who wrote what isn't committed.
func (d *DraftMap) HandOver(to *DraftMap) {
	d.mu.Lock()
	notes := d.by
	d.by = nil
	d.mu.Unlock()
	to.mu.Lock()
	to.by = notes
	to.mu.Unlock()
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
			all[rel] = storage.Unversioned{Rel: rel, Writers: slices.Clone(n.writers), Since: n.since}
		}
	}
	return all
}
