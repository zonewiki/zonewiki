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

// DraftSince: when rel's uncommitted text was last written by a noted
// writer (the zero time: none noted).
func (d *DraftMap) DraftSince(rel string) time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.by[rel].since
}

// DraftNoted: a writer of rel's uncommitted text is noted (Zonewiki's
// "" too).
func (d *DraftMap) DraftNoted(rel string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, ok := d.by[rel]
	return ok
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
