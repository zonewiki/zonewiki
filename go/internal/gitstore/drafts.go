// Who wrote a rel's uncommitted text (docs/spec/editor.md, Several
// editors): noted by a draft's Land and by a Land that failed with its
// writes in place, forgotten by the commit that takes the rel, so a later
// commit names its author, and since when (the last write that left the
// text unversioned). In memory only, per rel (never per page name: a
// page's file and an upload beside it are two writers' apart).

package gitstore

import (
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

// draftNote: a draft's writer, and the wall time of its last write.
type draftNote struct {
	writer string
	since  time.Time
}

// DraftAuthor: who wrote rel's uncommitted text ("": unknown, or Zonewiki).
func (d *DraftMap) DraftAuthor(rel string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.by[rel].writer
}

// DraftOf: who wrote rel's uncommitted text and since when, read at
// once ("" and the zero time: none noted).
func (d *DraftMap) DraftOf(rel string) (string, time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := d.by[rel]
	return n.writer, n.since
}

// NoteDraft: user wrote rel without committing it, now (the machine's
// wall time, as a version's time is).
func (d *DraftMap) NoteDraft(rel, user string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.by == nil {
		d.by = map[string]draftNote{}
	}
	d.by[rel] = draftNote{writer: user, since: time.Now()}
}

// KeepDraft: a Land by user that failed left rel uncommitted: a writer
// noted stays (Zonewiki's "" too), else user is noted; the time moves
// to now where the Land wrote rel, and stays where it only meant to
// commit it (a failed commit is no typing), all under the map's lock.
func (d *DraftMap) KeepDraft(rel, user string, wrote bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.by == nil {
		d.by = map[string]draftNote{}
	}
	n, noted := d.by[rel]
	switch {
	case !noted:
		d.by[rel] = draftNote{writer: user, since: time.Now()}
	case wrote:
		n.since = time.Now()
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

// All: a copy of the drafts (rel -> its Rel, Writer and Since; How is
// not known here), for a reader that walks them without the map's lock.
func (d *DraftMap) All() map[string]storage.Unversioned {
	d.mu.Lock()
	defer d.mu.Unlock()
	all := make(map[string]storage.Unversioned, len(d.by))
	for rel, n := range d.by {
		all[rel] = storage.Unversioned{Rel: rel, Writer: n.writer, Since: n.since}
	}
	return all
}
