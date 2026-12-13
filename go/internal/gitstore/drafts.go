// Who wrote a rel's uncommitted text (docs/spec/editor.md, Several
// editors): noted by a draft's Land and by a Land that failed with its
// writes in place, forgotten by the commit that takes the rel, so a later
// commit names its author. In memory only, per rel (never per page name:
// a page's file and an upload beside it are two writers' apart).

package gitstore

import (
	"maps"
	"sync"
)

// DraftMap: the drafts a wiki's git store knows, rel -> writer, under its
// own lock (a reader holds no commit lock); the zero DraftMap is empty.
type DraftMap struct {
	mu sync.Mutex
	by map[string]string
}

// DraftAuthor: who wrote rel's uncommitted text ("": unknown, or Zonewiki).
func (d *DraftMap) DraftAuthor(rel string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.by[rel]
}

// DraftNoted: a writer of rel's uncommitted text is noted (Zonewiki's
// "" too).
func (d *DraftMap) DraftNoted(rel string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, ok := d.by[rel]
	return ok
}

// NoteDraft: user wrote rel without committing it.
func (d *DraftMap) NoteDraft(rel, user string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.by == nil {
		d.by = map[string]string{}
	}
	d.by[rel] = user
}

// ForgetDrafts: rels were committed.
func (d *DraftMap) ForgetDrafts(rels ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, rel := range rels {
		delete(d.by, rel)
	}
}

// All: a copy of the drafts, for a reader that walks them without the
// map's lock.
func (d *DraftMap) All() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return maps.Clone(d.by)
}
