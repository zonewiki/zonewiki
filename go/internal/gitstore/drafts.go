// Who wrote a rel's uncommitted text (docs/spec/editor.md, Several
// editors): noted by a draft's Land and by a Land that failed with its
// writes in place, forgotten by the commit that takes the rel, so a later
// commit names its author, and since when (the last write that left the
// text unversioned). In memory only, per rel (never per page name: a
// page's file and an upload beside it are two writers' apart). A note
// holds the hash of the bytes Zonewiki left in the file: where the file
// holds others now (a hand edit, a commit made by hand and an edit
// after, the file removed), the note is no one's draft and is forgotten.

package gitstore

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"time"
	"zonewiki/internal/storage"
)

// DraftMap: the drafts a wiki's git store knows, rel -> its writer and
// since when, under its own lock (a reader holds no commit lock); the
// zero DraftMap is empty.
type DraftMap struct {
	mu sync.Mutex
	by map[string]draftNote
}

// draftNote: a draft's writer, the wall time of its last write, and the
// hash of the file as that write left it (DraftHash).
type draftNote struct {
	writer string
	since  time.Time
	hash   string
}

// DraftHash: the hash of the file rel under root as it is now; "" where
// it isn't there or can't be read (a draft's removal is noted so, and
// holds while no file is there).
func DraftHash(root, rel string) string {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// DraftAuthor: who the note of rel names ("": none, or Zonewiki), as
// kept, the file unread: the tests' look at what a Land noted.
func (d *DraftMap) DraftAuthor(rel string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.by[rel].writer
}

// DraftOf: who wrote rel's uncommitted text under root and since when
// ("" and the zero time: none noted), where the file still holds what
// that write left (DraftHash); a note the file no longer bears out is
// forgotten, unless a write noted rel again meanwhile.
func (d *DraftMap) DraftOf(root, rel string) (string, time.Time) {
	d.mu.Lock()
	n, noted := d.by[rel]
	d.mu.Unlock()
	if !noted || DraftHash(root, rel) == n.hash {
		return n.writer, n.since
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.by[rel] == n {
		delete(d.by, rel)
	}
	return "", time.Time{}
}

// NoteDraft: user wrote rel without committing it, now (the machine's
// wall time, as a version's time is), leaving the file whose DraftHash
// is hash.
func (d *DraftMap) NoteDraft(rel, user, hash string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.by == nil {
		d.by = map[string]draftNote{}
	}
	d.by[rel] = draftNote{writer: user, since: time.Now(), hash: hash}
}

// KeepDraft: a Land by user that failed left rel uncommitted, its file
// now of DraftHash hash: a writer noted stays (Zonewiki's "" too), else
// user is noted; the time and hash move to now's where the Land wrote
// rel, and stay where it only meant to commit it (a failed commit is no
// typing), all under the map's lock.
func (d *DraftMap) KeepDraft(rel, user, hash string, wrote bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.by == nil {
		d.by = map[string]draftNote{}
	}
	n, noted := d.by[rel]
	switch {
	case !noted:
		d.by[rel] = draftNote{writer: user, since: time.Now(), hash: hash}
	case wrote:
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

// All: the drafts under root (rel -> its Rel, Writer and Since; How is
// not known here), each as DraftOf reads it (a note the file no longer
// bears out left out and forgotten), for a reader that walks them
// without the map's lock.
func (d *DraftMap) All(root string) map[string]storage.Unversioned {
	d.mu.Lock()
	rels := make([]string, 0, len(d.by))
	for rel := range d.by {
		rels = append(rels, rel)
	}
	d.mu.Unlock()
	all := make(map[string]storage.Unversioned, len(rels))
	for _, rel := range rels {
		if writer, since := d.DraftOf(root, rel); !since.IsZero() {
			all[rel] = storage.Unversioned{Rel: rel, Writer: writer, Since: since}
		}
	}
	return all
}
