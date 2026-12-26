// The search indexes (docs/spec/search.md): BM25 over the docs of each
// place (DocIndex, IndexCache: everyone's, a group's, a user's own, a
// place's tasks beside its pages), kept as a base and its changes
// (DocSet), in files in .zone/index/ or in memory (PlacePath), and the
// view of the places an asker sees (IndexCache.Get) that a search reads.
// The docs themselves are made in searchdocs.go; what a search calls is
// in retrieval.go, how its rankings become one list in searchrank.go.

package search

import (
	"errors"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

// DocIndex is BM25 over docs: an index, and which doc each of its numbers
// is. A viewer's (IndexCache.Get) is put together from parts others share:
// the docs of each place the viewer sees.
// Open to the doors as a type they are handed or their tests read.
//
//zone:door
type DocIndex struct {
	Ix    *textsearch.Index
	Own   []*SearchDoc // the docs of ix itself (not a view's layers), by number
	added []*SearchDoc // a view's: the docs added since to the place it starts from (its delta), numbered on from own
	parts []docPart    // every doc it is over: the first part's, and what is beside them
}

// docPart: docs of an index, in the order they come in among all docs.
type docPart struct {
	docs  []*SearchDoc
	ids   []int32 // each one's number in the index, counted from first (nil: its place here)
	first int
	pos   []int32 // each one's place among all the docs (nil: the only part)
	// A place's: its docs by number, counted from first: those of its base
	// (the ones gone from it too, which no search finds), then the ones
	// added since.
	own, added []*SearchDoc
}

func (p *docPart) id(i int) int {
	if p.ids != nil {
		return p.first + int(p.ids[i])
	}
	return p.first + i
}

// NewDocIndex: a BM25 index over docs, numbered in their order, each by the
// tokens it is indexed by (IndexTokens).
func (sr *Search) NewDocIndex(docs []*SearchDoc) *DocIndex {
	return &DocIndex{Own: docs, parts: []docPart{{docs: docs}}, Ix: textsearch.NewIndexOf(len(docs), func(i int) []string { return docs[i].IndexTokens(sr) })}
}

// Count: how many docs it is over.
func (x *DocIndex) Count() int {
	n := 0
	for i := range x.parts {
		n += len(x.parts[i].docs)
	}
	return n
}

// Doc: the doc numbered id.
func (x *DocIndex) Doc(id int) *SearchDoc {
	if id < len(x.Own) {
		return x.Own[id]
	}
	if i := id - len(x.Own); i < len(x.added) {
		return x.added[i]
	}
	// One of a place's docs: the parts after the first, each numbered on
	// from the one before.
	i := len(x.parts) - 1
	for i > 1 && id < x.parts[i].first {
		i--
	}
	p := &x.parts[i]
	if id -= p.first; id < len(p.own) {
		return p.own[id]
	}
	return p.added[id-len(p.own)]
}

// All: every doc it is over with its number, in the order the docs come in
// (pages, then tasks; what a search without words keeps). The parts are
// each in that order: they are merged by their docs' places.
func (x *DocIndex) All() iter.Seq2[int, *SearchDoc] {
	return func(yield func(int, *SearchDoc) bool) {
		if len(x.parts) == 1 {
			p := &x.parts[0]
			for i, d := range p.docs {
				if !yield(p.id(i), d) {
					return
				}
			}
			return
		}
		at := make([]int, len(x.parts))
		for {
			next := -1
			for k := range x.parts {
				p := &x.parts[k]
				if at[k] < len(p.docs) && (next < 0 || p.pos[at[k]] < x.parts[next].pos[at[next]]) {
					next = k
				}
			}
			if next < 0 {
				return
			}
			p := &x.parts[next]
			if !yield(p.id(at[next]), p.docs[at[next]]) {
				return
			}
			at[next]++
		}
	}
}

// Search: the best `limit` docs for the query text.
func (x *DocIndex) Search(text string, limit int) []*SearchDoc {
	return x.SearchWhere(text, limit, nil)
}

// SearchWhere: search among the docs accept is true for (nil: all).
func (x *DocIndex) SearchWhere(text string, limit int, accept func(*SearchDoc) bool) []*SearchDoc {
	if accept == nil {
		return x.searchWhereID(text, limit, nil)
	}
	return x.searchWhereID(text, limit, func(_ int, d *SearchDoc) bool { return accept(d) })
}

// searchWhereID: SearchWhere, accept told each doc's number in the index too.
func (x *DocIndex) searchWhereID(text string, limit int, accept func(id int, d *SearchDoc) bool) []*SearchDoc {
	var ok func(int) bool
	if accept != nil {
		ok = func(i int) bool { return accept(i, x.Doc(i)) }
	}
	hits := x.Ix.SearchWhere(text, limit, ok)
	out := make([]*SearchDoc, len(hits))
	for i, h := range hits {
		out[i] = x.Doc(h.Doc)
	}
	return out
}

// IndexCache keeps the BM25 indexes over the current docs.
//
// Every doc is in a place (PlaceOfDoc: the shared pages, the shared tasks,
// a user's private pages, their private tasks, a group's folder, a group's
// lists' tasks, no one's; a place's pages that say tasks' titles are with
// its tasks), and each place's docs have an index of their own (PlaceDocs),
// the shared place's as any other's. A search reads the indexes of the places
// its asker sees (SeenBy: Sees, SeesTasksAt), and no other: the words, counts and lengths
// of what a viewer doesn't see take no part in their ranking (document
// frequencies, lengths and the vocabulary typo matching draws on would
// otherwise show through). No index is taken to be every asker's: the
// shared one is read because its place says who asks sees it.
//
// A place's index is made when someone who sees the place first searches,
// and kept: every viewer who sees the place searches the same one, so a
// group's pages are indexed once, not once per member, and nothing is kept
// per viewer. A search puts its view together from what is there (view: the
// index of one of its places, the others' as layers of it,
// textsearch.Layer), which costs a few words: no viewer waits for an index
// to be made because others searched since.
//
// A change to a page or task doesn't build its place's index again
// (DocSet): it keeps the one made at the last rebuild (base), leaves out
// the docs that are gone from it (dead) and adds the new ones (delta, one
// more layer), searched with the statistics of what is left, exactly as an
// index built over that would. Only when the changes pass a few percent of
// its docs (MaxChanges) is it built again. Docs don't keep their tokens, so
// a change and a rebuild work out the ones they need.
//
// Where a place's index is kept is PlacePath's to say: the shared place's
// are files in .zone/index/ (file, and its tasks' beside it), mapped into
// memory rather than read into Go's heap, and written anew by a rebuild; a
// group's places have files of their own in the group's folder there, which
// only its members' searches read. What is one user's own is kept in memory. A start finds
// the files there: the docs whose key (DocKey) a file has get their numbers
// back, and the others are changes, as after an edit. Where no file can be
// written, a base is kept in memory.
//
// The doc caches hand back the same docs until their file changes, so the
// docs' pointers are the key.
// Open to the doors as a type their tests read.
//
//zone:door
type IndexCache struct {
	File     string // the name of a place's file: in .zone/index/, a group's place's in its folder there (PlacePath)
	Mu       sync.Mutex
	started  bool                         // startFiles was asked
	found    map[string]*textsearch.Index // the files as a start found them, by path, for load
	swept    bool                         // the files of places that are gone were removed (sweep)
	arranged bool                         // the docs were split by their places once
	users    string                       // what the docs were split by (placesKey)
	all      []*SearchDoc

	// The docs by their places, the shared place's among them, split when
	// a doc changes (arrange), not when someone searches.
	Places map[DocPlace]*PlaceDocs
	order  []DocPlace // the places that have docs, in the order their first docs come
}

// DocSet: an index over docs that change, without building it again for
// each change: the one made at the last rebuild (base, a file where path
// names one, else in memory), the docs gone from it since (dead) and the new
// ones (delta, searched as one more layer). The docs of each place are one.
type DocSet struct {
	Path      string            // the base's file ("": it is kept in memory)
	opened    *textsearch.Index // the file as a start found it, for load
	docs      []*SearchDoc      // the docs now, in order
	Base      *DocIndex         // over the docs as they were at the last rebuild
	baseID    map[*SearchDoc]int
	Reordered bool // base's docs (from its file) are in another order than now: ties go by the order now
	// The file was written for another split: it has docs that are another
	// set's now (elsewhere says so of their keys). It is written anew before
	// anyone searches it (update).
	elsewhere func(keys map[textsearch.DocKey]bool) bool
	Moved     bool
	Dead      []int        // base docs no longer among docs, by number
	Delta     []*SearchDoc // docs that are not in base, in order

	removed     *textsearch.Removed // dead, as the views leave them out (nil: none)
	removedOf   *DocIndex           // the base and the dead docs removed was made for
	removedDead []int
	changes     *textsearch.Layer // delta's layer, made on first use
	changesOf   []*SearchDoc      // the docs changes was made of
}

// DocPlace: whose docs are: the place of a page (the shared one, a user's
// private folder, a group's, no one's) or of a task (OwnerPlace: the shared
// one, a user's private tasks, a group's). Who sees one doc of a place sees
// them all (CanSee and CanSeeTask ask the place), so a place's docs are
// indexed together and searched by whoever sees them (SeenBy). A place's
// tasks have an index beside its pages' (tasks), every place's, and with
// them are the place's pages that say tasks' titles (a page with
// [[task:…]], indexed with the titles in the references' place,
// pageWords): what has a task's words is read by who sees tasks
// there, so a public wiki's visitor, who sees no task, searches an index
// that has nothing of one: no word, count or length of a task or of such a
// page takes part in what they find.
// Open to wikitest, which names the shared place's docs in an index by it:
// a key, no limit or lock.
//
//zone:door wikitest
type DocPlace struct {
	place.Place
	Tasks bool // the place's tasks, and its pages that say tasks' titles
}

// PlaceOfDoc: the index a doc goes in: a task's the tasks of its owner's
// place (OwnerPlace), a page's or a section's its page's place, with the
// tasks where it says tasks' titles.
func (sr *Search) PlaceOfDoc(d *SearchDoc) DocPlace {
	if d.IsTask() {
		return DocPlace{Place: sr.OwnerPlace(d.Task().Owner), Tasks: true}
	}
	return DocPlace{Place: sr.PlaceOf(d.Slug), Tasks: d.TaskRefs}
}

// SeenBy: user's search reads the place's docs: who finds what is there
// (Finds: the wiki's guide only who is in the main space), and its
// tasks, with the pages that say tasks' titles, who sees tasks there
// (SeesTasksAt: no visitor) and finds what is there: a page of the wiki's
// guide that names a task is no more found than one that doesn't.
func (p DocPlace) SeenBy(sr *Search, user access.Asker) bool {
	return sr.Finds(p.Place, user) && (!p.Tasks || sr.SeesTasksAt(user, p.Place))
}

// PlaceDocs: the docs of a place, in order, with their index: made when
// someone who sees them first searches, and kept: a doc that changes after
// is a change to it (DocSet), not a reason to make it again. pos is each
// doc's place among all the docs now.
// Open to wikitest, whose SharedIn hands the shared place's.
//
//zone:door wikitest
type PlaceDocs struct {
	DocSet
	pos     []int32
	current bool // the base, dead and delta are those of docs as they are
	ready   bool // and so are part and layers

	part    docPart              // the docs with their numbers, counted from the place's first
	basePos []int32              // each of the base's docs' place among all the docs, by number
	layers  []textsearch.LayerAt // the base's docs without the dead ones, then the delta's
	layer   *textsearch.Layer    // the base as a layer
	layerOf *DocIndex            // the base and what is left out of it that layer was made for
	layerRm *textsearch.Removed
}

// prepare: the place's index for its docs as they are now (under the
// cache's lock): on first use the base is made, or read from its file;
// after a change, only what differs from it is worked out.
func (p *PlaceDocs) prepare(sr *Search) {
	if p.ready {
		return
	}
	if !p.current {
		p.update(sr)
		p.settle()
		p.current = true
	}
	if p.layer == nil || p.layerOf != p.Base || p.layerRm != p.removed {
		p.layer, p.layerOf, p.layerRm = p.Base.Ix.Layer(p.removed), p.Base, p.removed
	}
	n := len(p.Base.Own)
	deltaID := make(map[*SearchDoc]int32, len(p.Delta))
	for i, d := range p.Delta {
		deltaID[d] = int32(n + i)
	}
	basePos := make([]int32, n)
	var deltaPos []int32
	ids := make([]int32, len(p.docs))
	for i, d := range p.docs {
		if id, ok := p.baseID[d]; ok {
			basePos[id], ids[i] = p.pos[i], int32(id)
		} else {
			deltaPos, ids[i] = append(deltaPos, p.pos[i]), deltaID[d]
		}
	}
	p.basePos = basePos
	p.layers = []textsearch.LayerAt{{Layer: p.layer, Pos: basePos}}
	if len(p.Delta) > 0 {
		p.layers = append(p.layers, textsearch.LayerAt{Layer: p.deltaLayer(sr), Pos: deltaPos})
	}
	p.part = docPart{docs: p.docs, ids: ids, pos: p.pos, own: p.Base.Own, added: p.Delta}
	p.ready = true
}

// MaxChanges: how many docs may differ from the base before it is built
// again; more only slow every search down, fewer rebuild too often.
func MaxChanges(n int) int { return max(32, n/50) }

// placesKey: what the docs' places (PlaceOfDoc) are read from besides the
// docs: which users there are, the spaces' files as read (spaceBook.key),
// and the pages the wiki's guide pulls in (WikiGuidePulls), so that a
// settings reload, a space file's change or a line of the guide splits the
// docs again though none changed. No settings yet: "", which the first
// load changes.
func (sr *Search) placesKey() string {
	s := sr.Settings()
	if s == nil {
		return ""
	}
	return "users:" + strings.Join(tasksyntax.SortedKeys(s.Users), ",") + "\x00spaces:" + s.Spaces().Key() +
		"\x00guide:" + strings.Join(tasksyntax.SortedKeys(sr.WikiGuidePulls()), ",")
}

// Get: the index rq searches (nil: Zonewiki itself, over everything): that
// of the places rq's asker sees, each asked (DocPlace.SeenBy).
func (c *IndexCache) Get(sr *Search, rq *shared.Req, docs []*SearchDoc) *DocIndex {
	return c.View(sr, docs, func(p DocPlace) bool { return rq == nil || p.SeenBy(sr, rq.User) })
}

// View: the index over the docs of the places sees takes, and of no other:
// the index of one of them, without the docs gone from it since it was
// built, and the others' as layers of it, with the docs added to each.
// Nothing is kept of a view. It starts from the place with the most docs,
// so that the many are searched as an index is and the few beside them
// (which of them it starts from changes no hit, score or order).
func (c *IndexCache) View(sr *Search, docs []*SearchDoc, sees func(DocPlace) bool) *DocIndex {
	c.Mu.Lock()
	defer c.Mu.Unlock()
	// What the docs are split by: the users, the spaces' files, the guide's
	// pulls (a list moved to another place moves its tasks' files, so its
	// docs are other ones).
	if key := sr.placesKey(); !c.arranged || key != c.users || !slices.Equal(c.all, docs) {
		c.users, c.all, c.arranged = key, slices.Clone(docs), true
		c.arrange(sr)
	}
	var seen []*PlaceDocs
	start := 0
	for _, at := range c.order {
		if !sees(at) {
			continue
		}
		p := c.Places[at]
		if len(seen) > 0 && len(p.docs) > len(seen[start].docs) {
			start = len(seen)
		}
		seen = append(seen, p)
	}
	if len(seen) == 0 {
		return sr.NewDocIndex(nil)
	}
	first := seen[start]
	first.prepare(sr)
	if len(seen) == 1 && len(first.Delta) == 0 && first.removed == nil && !first.Reordered {
		return first.Base
	}
	parts := make([]docPart, 1, len(seen))
	parts[0] = first.part
	var layers []textsearch.LayerAt
	layers = append(layers, first.layers[1:]...) // its delta's docs, numbered on from the base's
	next := len(first.Base.Own) + len(first.Delta)
	for _, p := range seen {
		if p == first {
			continue
		}
		p.prepare(sr)
		part := p.part
		part.first = next
		parts = append(parts, part)
		layers = append(layers, p.layers...)
		next += len(p.Base.Own) + len(p.Delta)
	}
	return &DocIndex{Ix: first.Base.Ix.View(first.removed, first.basePos, layers), Own: first.Base.Own, added: first.Delta, parts: parts}
}

// arrange: the docs as they are now (c.all) by their places, each with its
// place among all the docs. A place keeps its index: the docs that are
// other ones now are its changes, found when someone who sees it next
// searches. One pass over the docs, once per change.
func (c *IndexCache) arrange(sr *Search) {
	places, order := map[DocPlace]*PlaceDocs{}, []DocPlace(nil)
	for i, d := range c.all {
		p := sr.PlaceOfDoc(d)
		l := places[p]
		if l == nil {
			l = &PlaceDocs{}
			places[p], order = l, append(order, p)
		}
		l.docs, l.pos = append(l.docs, d), append(l.pos, int32(i))
	}
	for p, l := range places {
		old := c.Places[p]
		if old == nil {
			l.Path = c.PlacePath(sr, p)
			l.opened = c.takeFound(l.Path)
			l.elsewhere = func(keys map[textsearch.DocKey]bool) bool { return c.elsewhere(sr, p, keys) }
			continue
		}
		if !slices.Equal(old.docs, l.docs) {
			old.docs, old.current, old.ready = l.docs, false, false
		}
		if !slices.Equal(old.pos, l.pos) {
			old.pos, old.ready = l.pos, false
		}
		places[p] = old
	}
	c.sweep(sr, places)
	c.Places, c.order = places, order
}

// elsewhere: one of the keys is that of a doc which is in another place
// than p now (under the cache's lock): what a place's file from an earlier
// start may hold of docs that are no longer the place's (DocSet.Load).
func (c *IndexCache) elsewhere(sr *Search, p DocPlace, keys map[textsearch.DocKey]bool) bool {
	for _, d := range c.all {
		if keys[d.Key] && sr.PlaceOfDoc(d) != p {
			return true
		}
	}
	return false
}

// hasFiles: the indexes are kept in files (not without a wiki, nor an
// index without a name).
func (c *IndexCache) hasFiles(sr *Search) bool { return sr.Cfg.Data != "" && c.File != "" }

// groupIndexes: the folder of the groups' index files, a folder a group
// (.zone/index/spaces/<group>/, as its pages are in <group>/).
const groupIndexes = "spaces"

// groupIndexDirs: the names of the folders among the groups' index files.
// Only a folder is one: a link there (which Zonewiki never makes) would
// have a group's index read, written and removed wherever it points, so it
// is removed, itself and nothing it points to, and a file is left alone.
// One that isn't removed (it can't be, or nothing is to be written:
// WriteIndexFiles), or comes later, is followed by nothing (throughLink).
func (sr *Search) groupIndexDirs() []string {
	entries, _ := os.ReadDir(sr.StatePath("index", groupIndexes))
	var names []string
	for _, e := range entries {
		switch {
		case e.Type()&os.ModeSymlink != 0:
			if !sr.WriteIndexFiles {
				continue
			}
			os.Remove(sr.StatePath("index", groupIndexes, e.Name()))
		case e.IsDir():
			names = append(names, e.Name())
		}
	}
	return names
}

// placeFile: the name of the file of a place's pages' index, or of its
// tasks' where they have one of their own, in the place's folder.
func (c *IndexCache) placeFile(tasks bool) string {
	if tasks {
		return "tasks-" + c.File
	}
	return c.File
}

// throughLink: whether path, a group's index file, is in a folder that is
// a link now (put there since the start, or one a start could not remove).
// Asked before a group's file is opened, written or removed, each time:
// such a place's index is kept in memory, and nothing is done to the file.
func (sr *Search) throughLink(path string) bool {
	dir := filepath.Dir(path)
	if filepath.Dir(dir) != sr.StatePath("index", groupIndexes) {
		return false
	}
	fi, err := os.Lstat(dir)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// PlacePath: where the index of a place's docs is kept: the shared
// place's in .zone/index/ itself (its pages', and its tasks' beside it,
// which no visitor's search opens), a group's pages' and its lists' tasks' in
// the group's folder in .zone/index/spaces/, read by its members' searches
// alone. "": in memory, as what is one user's own always is.
func (c *IndexCache) PlacePath(sr *Search, p DocPlace) string {
	if !c.hasFiles(sr) {
		return ""
	}
	if p.Shared() {
		return sr.StatePath("index", c.placeFile(p.Tasks))
	}
	if name := p.IndexName(); name != "" {
		if path := sr.StatePath("index", groupIndexes, name, c.placeFile(p.Tasks)); !sr.throughLink(path) {
			return path
		}
	}
	return ""
}

// takeFound: the file at path as a start opened it (nil: it didn't),
// handed over once.
func (c *IndexCache) takeFound(path string) *textsearch.Index {
	ix := c.found[path]
	delete(c.found, path)
	return ix
}

// sweep: removes the index files of the places that are gone (a group
// removed or renamed, a folder emptied): those
// among the places before that aren't among places, and once, after a
// start, whatever is in the groups' folder for no place. Only this index's
// files; a group's folder goes with its last one.
func (c *IndexCache) sweep(sr *Search, places map[DocPlace]*PlaceDocs) {
	if !c.hasFiles(sr) || !sr.WriteIndexFiles {
		return
	}
	drop := func(path string) {
		if !sr.throughLink(path) && os.Remove(path) == nil {
			os.Remove(filepath.Dir(path)) // when it is empty
		}
	}
	for p, old := range c.Places {
		if places[p] == nil && old.Path != "" {
			drop(old.Path)
		}
	}
	if c.swept {
		return
	}
	c.swept, c.found = true, nil
	kept := map[string]bool{}
	for p := range places {
		if path := c.PlacePath(sr, p); path != "" {
			kept[path] = true
		}
	}
	for _, dir := range sr.groupIndexDirs() {
		for _, tasks := range []bool{false, true} {
			if path := sr.StatePath("index", groupIndexes, dir, c.placeFile(tasks)); !kept[path] {
				drop(path)
			}
		}
	}
}

// update: the docs are s.docs now. Finds what differs from the base, or
// builds it again (when that is more than MaxChanges, or the file a start
// found has another set's docs: moved). Without a base yet, it is the
// file's, when there is one.
func (s *DocSet) update(sr *Search) {
	if s.Base != nil || s.Load(sr) {
		in := make(map[*SearchDoc]bool, len(s.docs))
		for _, d := range s.docs {
			in[d] = true
		}
		var dead []int
		for id, d := range s.Base.Own {
			if !in[d] {
				dead = append(dead, id)
			}
		}
		var delta []*SearchDoc
		for _, d := range s.docs {
			if _, ok := s.baseID[d]; !ok {
				delta = append(delta, d)
			}
		}
		if !s.Moved && len(dead)+len(delta) <= MaxChanges(len(s.Base.Own)) {
			s.Dead, s.Delta = dead, delta
			return
		}
	}
	s.build(sr)
}

// settle: what the dead docs take from the base's statistics: a pass over
// its postings, so only when they are other docs than last time.
func (s *DocSet) settle() {
	if s.removedOf != s.Base || !slices.Equal(s.removedDead, s.Dead) {
		dead := make(map[int]bool, len(s.Dead))
		for _, id := range s.Dead {
			dead[id] = true
		}
		s.removed, s.removedOf, s.removedDead = s.Base.Ix.Without(dead), s.Base, s.Dead
	}
}

// deltaLayer: the layer over the delta's docs, made on first use (under
// the cache's lock) and kept while they are the same ones.
func (s *DocSet) deltaLayer(sr *Search) *textsearch.Layer {
	if s.changes == nil || !slices.Equal(s.changesOf, s.Delta) {
		docs := s.Delta
		s.changes, s.changesOf = textsearch.NewLayer(len(docs), func(i int) []string { return sr.viewTokens.of(sr, docs[i]) }), docs
	}
	return s.changes
}

// goneDoc stands in the base for a doc of its file that is no longer there:
// it is among no docs, so it is left out (dead).
var goneDoc = &SearchDoc{}

// Load: the base from its file, the docs it still has numbered as there.
// False when there is none to use: then it is built.
func (s *DocSet) Load(sr *Search) bool {
	if s.Path == "" || sr.throughLink(s.Path) {
		s.opened = nil
		return false
	}
	ix, err := s.opened, error(nil)
	s.opened = nil
	if ix == nil {
		ix, err = textsearch.OpenIndex(s.Path)
	}
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			oplog.Logf("search index: %v; building it again", err)
		}
		return false
	}
	keys := ix.Keys()
	ids := make(map[textsearch.DocKey][]int, len(keys))
	for id, k := range keys {
		ids[k] = append(ids[k], id)
	}
	docs := make([]*SearchDoc, len(keys))
	baseID := make(map[*SearchDoc]int, len(s.docs))
	last, reordered := -1, false
	for _, d := range s.docs {
		same := ids[d.Key]
		if len(same) == 0 {
			continue
		}
		id := same[0]
		ids[d.Key] = same[1:]
		// In another order than now (a task moved in its list, say): equal
		// scores go by the order now, as in an index built anew (view).
		reordered = reordered || id < last
		last, docs[id], baseID[d] = id, d, id
	}
	// The docs of the file that are none of these now: gone or changed since
	// (left out, as after an edit), unless one of them is another set's doc
	// now. Then the file was written for another split of the docs (by a
	// Zonewiki that kept a place's tasks with its pages, or before users
	// were added), and what it holds beside these docs is not for everyone
	// who reads these: it is written anew without them, before a search
	// reads it. (A page that got its first [[task:…]] meanwhile is no such
	// doc: its text is another, so its key is, and the doc the file has of
	// it, without a task's word, is one gone.)
	unclaimed := map[textsearch.DocKey]bool{}
	for id, d := range docs {
		if d == nil {
			docs[id] = goneDoc
			if keys[id] != (textsearch.DocKey{}) {
				unclaimed[keys[id]] = true
			}
		}
	}
	s.Base, s.baseID, s.Dead, s.Delta = &DocIndex{Own: docs, parts: []docPart{{docs: docs}}, Ix: ix}, baseID, nil, nil
	s.Reordered = reordered
	s.Moved = len(unclaimed) > 0 && s.elsewhere != nil && s.elsewhere(unclaimed)
	return true
}

// build: the base anew over the docs, written to its file and mapped, or
// kept in memory when that fails or there is no file for it. With a base
// from a file, the new file is merged from it (MergeIndex): only the docs
// it doesn't have are read and tokenized.
func (s *DocSet) build(sr *Search) {
	docs := s.docs
	var ix *textsearch.Index
	if s.Path != "" && sr.WriteIndexFiles && !sr.throughLink(s.Path) {
		indexDoc := func(d *SearchDoc) textsearch.IndexDoc {
			if d.File != nil {
				toks, squashed, same := d.Indexed(sr)
				key := d.Key
				if !same {
					// Its file changed since the doc was made: the next search
					// makes it anew; a start must not take these for the doc
					// its key names (no doc has the zero key).
					key = textsearch.DocKey{}
				}
				return textsearch.IndexDoc{Tokens: toks, Key: key, Text: squashed, Meta: DocMeta(d)}
			}
			return textsearch.IndexDoc{Tokens: d.IndexTokens(sr), Key: d.Key, Text: textsearch.Squash(d.Text(sr))}
		}
		err := errors.New("no file to merge with")
		if s.Base != nil && s.Base.Ix.Keys() != nil {
			// The docs the file has already come from it: only the others
			// are read and tokenized.
			old := s.Base
			err = textsearch.MergeIndex(s.Path, old.Ix, len(docs), func(i int) textsearch.MergeDoc {
				if id, ok := s.baseID[docs[i]]; ok {
					return textsearch.MergeDoc{Old: id}
				}
				return textsearch.MergeDoc{Old: -1, Doc: indexDoc(docs[i])}
			})
		}
		if err != nil {
			err = textsearch.WriteIndex(s.Path, len(docs), func(i int) textsearch.IndexDoc { return indexDoc(docs[i]) })
		}
		if err == nil {
			ix, err = textsearch.OpenIndex(s.Path)
		}
		if err != nil {
			oplog.Logf("search index: %v; kept in memory", err)
		}
	}
	if ix == nil {
		ix = textsearch.NewIndexOf(len(docs), func(i int) []string { return sr.viewTokens.of(sr, docs[i]) })
	}
	s.Base, s.Reordered, s.Moved = &DocIndex{Own: docs, parts: []docPart{{docs: docs}}, Ix: ix}, false, false
	s.baseID = make(map[*SearchDoc]int, len(docs))
	for id, d := range docs {
		s.baseID[d] = id
	}
	s.Dead, s.Delta = nil, nil
}

const viewTokensMax = 400_000

type tokenCache struct {
	sync.Mutex
	m map[textsearch.DocKey][]string
	n int
}

func (c *tokenCache) of(sr *Search, d *SearchDoc) []string {
	if d.Tk == nil || d.Tokens != nil {
		return d.IndexTokens(sr) // a page's come from the texts kept of its file (DocTexts)
	}
	c.Lock()
	toks, ok := c.m[d.Key]
	c.Unlock()
	if ok {
		return toks
	}
	toks = d.IndexTokens(sr)
	c.Lock()
	if c.m == nil || c.n+len(toks) > viewTokensMax {
		c.m, c.n = map[textsearch.DocKey][]string{}, 0
	}
	c.m[d.Key] = toks
	c.n += len(toks)
	c.Unlock()
	return toks
}

// ErrPartUnread: a part of the wiki the asker sees, pages or tasks, couldn't
// be read (why is in the log): a search is refused, as what it would leave
// out is not "no results". It names no place.
// Open to the doors, which each say it in their own words.
//
//zone:door
var ErrPartUnread = errors.New("a part of the wiki the asker sees couldn't be read")

// searchedPages: what a search's docs are made of: the pages listed, those
// that couldn't be, and the tasks' state (tasksKeyFor).
type searchedPages struct {
	stats    []pagefiles.PageStat
	unlisted access.Unlisted
	tasksKey string
}

// PagesListed: why rq's search can't be answered, asked before it is, never
// as no results: ErrPartUnread where a space's pages or tasks couldn't be
// read and rq's user sees it (for Zonewiki itself, any), or the error of a
// listing that says nothing of any page (the request ended:
// shared.Req.StatsApart). Nil otherwise: who doesn't see that space is
// answered in full and not told. What was listed is kept for rq, so the
// indexes then take that listing. A door asks it again once it has searched:
// the tasks are read after the listing, and may have failed since.
func (sr *Search) PagesListed(rq *shared.Req) error {
	_, err := sr.listedFor(rq)
	return err
}

// listedFor: what rq's search is made of, or PagesListed's error.
func (sr *Search) listedFor(rq *shared.Req) (searchedPages, error) {
	stats, unlisted, err := rq.StatsApart(sr.Content.Shared)
	if err != nil {
		return searchedPages{}, err
	}
	user := rq.Who()
	key, unread := tasksKeyFor(rq, sr)
	// Of the wiki's root something is unlisted where anything is.
	if user.Name == "" && unlisted.Has("") || unlisted.SeenBy(user) || sr.SeesTasksOfOne(user, unread) {
		return searchedPages{}, ErrPartUnread
	}
	return searchedPages{sr.inPartOrder(stats), unlisted, key}, nil
}

// inPartOrder: stats, a listing of the pages, part by part (the space each
// lies in, A–Z), each part's as listed: the order of a listing made by the
// parts (StatsApart), so equal scores and days stand alike while a space
// can't be read as when all can. (Of the whole, SQLite lists by the pages'
// rels: main-x/a before main/a.) stats itself where it is in that order.
func (sr *Search) inPartOrder(stats []pagefiles.PageStat) []pagefiles.PageStat {
	last := ""
	part := func(p pagefiles.PageStat) string {
		if last == "" || !strings.HasPrefix(p.Slug, last+"/") {
			last, _, _ = place.StoreOf(p.Slug)
		}
		return last
	}
	if slices.IsSortedFunc(stats, func(a, b pagefiles.PageStat) int { return strings.Compare(part(a), part(b)) }) {
		return stats
	}
	of := map[string][]pagefiles.PageStat{}
	for _, p := range stats {
		of[part(p)] = append(of[part(p)], p)
	}
	out := make([]pagefiles.PageStat, 0, len(stats))
	for _, at := range slices.Sorted(maps.Keys(of)) {
		out = append(out, of[at]...)
	}
	return out
}

// TaskDocsFor: TaskSearchDocs, every owner's, for an answer to user, who
// is given only those they see (CanSeeTask); ErrPartUnread where a
// folder of tasks of a place they see couldn't be listed.
func (sr *Search) TaskDocsFor(user access.Asker) ([]*SearchDoc, error) {
	docs, unread, _ := sr.taskDocs()
	if sr.SeesTasksOfOne(user, unread) {
		return nil, ErrPartUnread
	}
	return docs, nil
}

// PageDocsFor: the search index's docs of the pages rq's user finds, asked
// of each now (CanFind), not as the index was made. ErrPartUnread where a
// page they find has none (it couldn't be read, or was made since), where a
// folder they see couldn't be listed, which the index only leaves out
// (StatsAround tells both), or as PagesListed says.
func (sr *Search) PageDocsFor(rq *shared.Req) ([]*SearchDoc, error) {
	all, err := sr.pageDocs(rq)
	if err != nil {
		return nil, err
	}
	there, unlisted := sr.Content.Shared.StatsAround(rq.Who())
	if len(unlisted) > 0 {
		return nil, ErrPartUnread
	}
	var docs []*SearchDoc
	read := map[string]bool{}
	for _, d := range all {
		read[d.Slug] = true
		if sr.CanFind(rq.Who(), d.Slug) {
			docs = append(docs, d)
		}
	}
	for _, p := range there {
		if !read[p.Slug] && sr.CanFind(rq.Who(), p.Slug) {
			return nil, ErrPartUnread
		}
	}
	return docs, nil
}

// SearchIndex: the index rq searches (nil: Zonewiki itself, over
// everything). An empty one where rq's search is refused (PagesListed),
// which a door asks first: the indexes kept for every request stay as they were.
func (sr *Search) SearchIndex(rq *shared.Req) *DocIndex {
	docs, err := sr.pageDocs(rq)
	if err != nil {
		return sr.NewDocIndex(nil)
	}
	return sr.SearchIndexCache.Get(sr, rq, append(docs, sr.taskDocsFor(rq)...))
}

// ChunkIndex: BM25 over page sections and tasks (a task is one
// result, like a section), as the browser search ranks pages and tasks
// together. An empty one where rq's search is refused (SearchIndex).
func (sr *Search) ChunkIndex(rq *shared.Req) *DocIndex {
	docs, err := sr.chunkDocs(rq)
	if err != nil {
		return sr.NewDocIndex(nil)
	}
	return sr.ChunkIndexCache.Get(sr, rq, append(docs, sr.taskDocsFor(rq)...))
}

// startFiles: the places' index files as a start finds them (each place's
// pages' and its tasks', which has the pages that say tasks' titles), opened
// once, so that their docs' metas make the docs (seedPageDocs,
// seedChunkDocs) and load takes each from there without opening it again.
// Which files there are to find is asked as load asks it: of every place
// there is, where its index is kept (PlacePath: a user's own nowhere). The
// places are the task store's owners (everyone's, each user's, each
// group's) and the group of each folder among the groups' index files: a
// group no one is in any more has no lists, but its folder's pages are
// still its place's docs, and their files are still there. None where there
// is nothing to read.
func (c *IndexCache) startFiles(sr *Search) []*textsearch.Index {
	c.Mu.Lock()
	defer c.Mu.Unlock()
	if !c.started && c.hasFiles(sr) && !c.arranged {
		c.found = map[string]*textsearch.Index{}
		owners := sr.TaskFiles.EveryOwner()
		for _, dir := range sr.groupIndexDirs() {
			owners = append(owners, taskmodel.SpaceOwner(dir))
		}
		tried := map[string]bool{}
		for _, owner := range owners {
			for _, tasks := range []bool{false, true} {
				path := c.PlacePath(sr, DocPlace{Place: sr.OwnerPlace(owner), Tasks: tasks})
				if path == "" || tried[path] {
					continue
				}
				tried[path] = true
				if ix, err := textsearch.OpenIndex(path); err == nil { // load says what's wrong with one
					c.found[path] = ix
				}
			}
		}
	}
	c.started = true
	return slices.Collect(maps.Values(c.found))
}
