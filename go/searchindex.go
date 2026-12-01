// The search indexes (docs/spec/search.md): BM25 over the docs of each
// place (docIndex, indexCache: everyone's, a group's, a user's own, a
// place's tasks beside its pages), kept as a base and its changes
// (docSet), in files in .zone/index/ or in memory (placePath), and the
// view of the places an asker sees (indexCache.get) that a search reads.
// The docs themselves are made in searchdocs.go; what a search calls is
// in retrieval.go, how its rankings become one list in searchrank.go.
package main

import (
	"errors"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/textsearch"
)

// docIndex is BM25 over docs: an index, and which doc each of its numbers
// is. A viewer's (indexCache.get) is put together from parts others share:
// the docs of each place the viewer sees.
type docIndex struct {
	ix    *textsearch.Index
	own   []*SearchDoc // the docs of ix itself (not a view's layers), by number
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

func (wk *Wiki) newDocIndex(docs []*SearchDoc) *docIndex {
	return &docIndex{own: docs, parts: []docPart{{docs: docs}}, ix: textsearch.NewIndexOf(len(docs), func(i int) []string { return docs[i].tokens(wk) })}
}

// count: how many docs it is over.
func (x *docIndex) count() int {
	n := 0
	for i := range x.parts {
		n += len(x.parts[i].docs)
	}
	return n
}

// doc: the doc numbered id.
func (x *docIndex) doc(id int) *SearchDoc {
	if id < len(x.own) {
		return x.own[id]
	}
	if i := id - len(x.own); i < len(x.added) {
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

// all: every doc it is over with its number, in the order the docs come in
// (pages, then tasks; what a search without words keeps). The parts are
// each in that order: they are merged by their docs' places.
func (x *docIndex) all() iter.Seq2[int, *SearchDoc] {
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

// search: the best `limit` docs for the query text.
func (x *docIndex) search(text string, limit int) []*SearchDoc {
	return x.searchWhere(text, limit, nil)
}

// searchWhere: search among the docs accept is true for (nil: all).
func (x *docIndex) searchWhere(text string, limit int, accept func(*SearchDoc) bool) []*SearchDoc {
	if accept == nil {
		return x.searchWhereID(text, limit, nil)
	}
	return x.searchWhereID(text, limit, func(_ int, d *SearchDoc) bool { return accept(d) })
}

// searchWhereID: searchWhere, accept told each doc's number in the index too.
func (x *docIndex) searchWhereID(text string, limit int, accept func(id int, d *SearchDoc) bool) []*SearchDoc {
	var ok func(int) bool
	if accept != nil {
		ok = func(i int) bool { return accept(i, x.doc(i)) }
	}
	hits := x.ix.SearchWhere(text, limit, ok)
	out := make([]*SearchDoc, len(hits))
	for i, h := range hits {
		out[i] = x.doc(h.Doc)
	}
	return out
}

// indexCache keeps the BM25 indexes over the current docs.
//
// Every doc is in a place (placeOfDoc: the shared pages, the shared tasks,
// a user's private pages, their private tasks, a group's folder, a group's
// lists' tasks, no one's; a place's pages that say tasks' titles are with
// its tasks), and each place's docs have an index of their own (placeDocs),
// the shared place's as any other's. A search reads the indexes of the places
// its asker sees (seenBy: place.sees, seesTasksAt), and no other: the words, counts and lengths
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
// (docSet): it keeps the one made at the last rebuild (base), leaves out
// the docs that are gone from it (dead) and adds the new ones (delta, one
// more layer), searched with the statistics of what is left, exactly as an
// index built over that would. Only when the changes pass a few percent of
// its docs (maxChanges) is it built again. Docs don't keep their tokens, so
// a change and a rebuild work out the ones they need.
//
// Where a place's index is kept is placePath's to say: the shared place's
// are files in .zone/index/ (file, and its tasks' beside it), mapped into
// memory rather than read into Go's heap, and written anew by a rebuild; a
// group's places have files of their own in the group's folder there, which
// only its members' searches read. What is one user's own is kept in memory. A start finds
// the files there: the docs whose key (docKey) a file has get their numbers
// back, and the others are changes, as after an edit. Where no file can be
// written, a base is kept in memory.
//
// The doc caches hand back the same docs until their file changes, so the
// docs' pointers are the key.
type indexCache struct {
	file     string // the name of a place's file: in .zone/index/, a group's place's in its folder there (placePath)
	mu       sync.Mutex
	started  bool                         // startFiles was asked
	found    map[string]*textsearch.Index // the files as a start found them, by path, for load
	swept    bool                         // the files of places that are gone were removed (sweep)
	arranged bool                         // the docs were split by their places once
	users    string                       // who the docs were split for (usersKey)
	all      []*SearchDoc

	// The docs by their places, the shared place's among them, split when
	// a doc changes (arrange), not when someone searches.
	places map[docPlace]*placeDocs
	order  []docPlace // the places that have docs, in the order their first docs come
}

// docSet: an index over docs that change, without building it again for
// each change: the one made at the last rebuild (base, a file where path
// names one, else in memory), the docs gone from it since (dead) and the new
// ones (delta, searched as one more layer). The docs of each place are one.
type docSet struct {
	path      string            // the base's file ("": it is kept in memory)
	opened    *textsearch.Index // the file as a start found it, for load
	docs      []*SearchDoc      // the docs now, in order
	base      *docIndex         // over the docs as they were at the last rebuild
	baseID    map[*SearchDoc]int
	reordered bool // base's docs (from its file) are in another order than now: ties go by the order now
	// The file was written for another split: it has docs that are another
	// set's now (elsewhere says so of their keys). It is written anew before
	// anyone searches it (update).
	elsewhere func(keys map[textsearch.DocKey]bool) bool
	moved     bool
	dead      []int        // base docs no longer among docs, by number
	delta     []*SearchDoc // docs that are not in base, in order

	removed     *textsearch.Removed // dead, as the views leave them out (nil: none)
	removedOf   *docIndex           // the base and the dead docs removed was made for
	removedDead []int
	changes     *textsearch.Layer // delta's layer, made on first use
	changesOf   []*SearchDoc      // the docs changes was made of
}

// docPlace: whose docs are: the place of a page (the shared one, a user's
// private folder, a group's, no one's) or of a task (ownerPlace: the shared
// one, a user's private tasks, a group's). Who sees one doc of a place sees
// them all (canSee and canSeeTask ask the place), so a place's docs are
// indexed together and searched by whoever sees them (seenBy). A place's
// tasks have an index beside its pages' (tasks), every place's, and with
// them are the place's pages that say tasks' titles (a page with
// [[task:…]], indexed with the titles in the references' place,
// taskRefsAsTitles): what has a task's words is read by who sees tasks
// there, so a public wiki's visitor, who sees no task, searches an index
// that has nothing of one: no word, count or length of a task or of such a
// page takes part in what they find.
type docPlace struct {
	place
	tasks bool // the place's tasks, and its pages that say tasks' titles
}

func (wk *Wiki) placeOfDoc(d *SearchDoc) docPlace {
	if d.isTask() {
		return docPlace{place: wk.ownerPlace(d.Task.Owner), tasks: true}
	}
	return docPlace{place: wk.placeOf(d.Slug), tasks: d.TaskRefs}
}

// seenBy: user's search reads the place's docs: who sees the place, and its
// tasks, with the pages that say tasks' titles, who sees tasks there
// (seesTasksAt: no visitor).
func (p docPlace) seenBy(wk *Wiki, user asker) bool {
	if p.tasks {
		return wk.seesTasksAt(user, p.place)
	}
	return p.sees(wk, user)
}

// placeDocs: the docs of a place, in order, with their index: made when
// someone who sees them first searches, and kept: a doc that changes after
// is a change to it (docSet), not a reason to make it again. pos is each
// doc's place among all the docs now.
type placeDocs struct {
	docSet
	pos     []int32
	current bool // the base, dead and delta are those of docs as they are
	ready   bool // and so are part and layers

	part    docPart              // the docs with their numbers, counted from the place's first
	basePos []int32              // each of the base's docs' place among all the docs, by number
	layers  []textsearch.LayerAt // the base's docs without the dead ones, then the delta's
	layer   *textsearch.Layer    // the base as a layer
	layerOf *docIndex            // the base and what is left out of it that layer was made for
	layerRm *textsearch.Removed
}

// prepare: the place's index for its docs as they are now (under the
// cache's lock): on first use the base is made, or read from its file;
// after a change, only what differs from it is worked out.
func (p *placeDocs) prepare(wk *Wiki) {
	if p.ready {
		return
	}
	if !p.current {
		p.update(wk)
		p.settle()
		p.current = true
	}
	if p.layer == nil || p.layerOf != p.base || p.layerRm != p.removed {
		p.layer, p.layerOf, p.layerRm = p.base.ix.Layer(p.removed), p.base, p.removed
	}
	n := len(p.base.own)
	deltaID := make(map[*SearchDoc]int32, len(p.delta))
	for i, d := range p.delta {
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
	if len(p.delta) > 0 {
		p.layers = append(p.layers, textsearch.LayerAt{Layer: p.deltaLayer(wk), Pos: deltaPos})
	}
	p.part = docPart{docs: p.docs, ids: ids, pos: p.pos, own: p.base.own, added: p.delta}
	p.ready = true
}

// maxChanges: how many docs may differ from the base before it is built
// again; more only slow every search down, fewer rebuild too often.
func maxChanges(n int) int { return max(32, n/50) }

// usersKey: which users there are; what is private depends on it (nothing is
// without users), so a settings reload that adds or removes one splits the
// docs again though none changed.
func (wk *Wiki) usersKey() string {
	users := wk.settings().Users
	if users == nil {
		return ""
	}
	return "users:" + strings.Join(sortedKeys(users), ",")
}

// get: the index rq searches (nil: Zonewiki itself, over everything): that
// of the places rq's asker sees, each asked (docPlace.seenBy).
func (c *indexCache) get(wk *Wiki, rq *Req, docs []*SearchDoc) *docIndex {
	return c.view(wk, docs, func(p docPlace) bool { return rq == nil || p.seenBy(wk, rq.user) })
}

// view: the index over the docs of the places sees takes, and of no other:
// the index of one of them, without the docs gone from it since it was
// built, and the others' as layers of it, with the docs added to each.
// Nothing is kept of a view. It starts from the place with the most docs,
// so that the many are searched as an index is and the few beside them
// (which of them it starts from changes no hit, score or order).
func (c *indexCache) view(wk *Wiki, docs []*SearchDoc, sees func(docPlace) bool) *docIndex {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Who the docs are split for: the users (a list moved to another place
	// moves its tasks' files, so its docs are other ones).
	if key := wk.usersKey(); !c.arranged || key != c.users || !slices.Equal(c.all, docs) {
		c.users, c.all, c.arranged = key, slices.Clone(docs), true
		c.arrange(wk)
	}
	var seen []*placeDocs
	start := 0
	for _, at := range c.order {
		if !sees(at) {
			continue
		}
		p := c.places[at]
		if len(seen) > 0 && len(p.docs) > len(seen[start].docs) {
			start = len(seen)
		}
		seen = append(seen, p)
	}
	if len(seen) == 0 {
		return wk.newDocIndex(nil)
	}
	first := seen[start]
	first.prepare(wk)
	if len(seen) == 1 && len(first.delta) == 0 && first.removed == nil && !first.reordered {
		return first.base
	}
	parts := make([]docPart, 1, len(seen))
	parts[0] = first.part
	var layers []textsearch.LayerAt
	layers = append(layers, first.layers[1:]...) // its delta's docs, numbered on from the base's
	next := len(first.base.own) + len(first.delta)
	for _, p := range seen {
		if p == first {
			continue
		}
		p.prepare(wk)
		part := p.part
		part.first = next
		parts = append(parts, part)
		layers = append(layers, p.layers...)
		next += len(p.base.own) + len(p.delta)
	}
	return &docIndex{ix: first.base.ix.View(first.removed, first.basePos, layers), own: first.base.own, added: first.delta, parts: parts}
}

// arrange: the docs as they are now (c.all) by their places, each with its
// place among all the docs. A place keeps its index: the docs that are
// other ones now are its changes, found when someone who sees it next
// searches. One pass over the docs, once per change.
func (c *indexCache) arrange(wk *Wiki) {
	places, order := map[docPlace]*placeDocs{}, []docPlace(nil)
	for i, d := range c.all {
		p := wk.placeOfDoc(d)
		l := places[p]
		if l == nil {
			l = &placeDocs{}
			places[p], order = l, append(order, p)
		}
		l.docs, l.pos = append(l.docs, d), append(l.pos, int32(i))
	}
	for p, l := range places {
		old := c.places[p]
		if old == nil {
			l.path = c.placePath(wk, p)
			l.opened = c.takeFound(l.path)
			l.elsewhere = func(keys map[textsearch.DocKey]bool) bool { return c.elsewhere(wk, p, keys) }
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
	c.sweep(wk, places)
	c.places, c.order = places, order
}

// elsewhere: one of the keys is that of a doc which is in another place
// than p now (under the cache's lock): what a place's file from an earlier
// start may hold of docs that are no longer the place's (docSet.load).
func (c *indexCache) elsewhere(wk *Wiki, p docPlace, keys map[textsearch.DocKey]bool) bool {
	for _, d := range c.all {
		if keys[d.key] && wk.placeOfDoc(d) != p {
			return true
		}
	}
	return false
}

// hasFiles: the indexes are kept in files (not without a wiki, nor an
// index without a name).
func (c *indexCache) hasFiles(wk *Wiki) bool { return wk.cfg.Data != "" && c.file != "" }

// groupIndexes: the folder of the groups' index files, a folder a group.
const groupIndexes = "groups"

// groupIndexDirs: the names of the folders among the groups' index files.
// Only a folder is one: a link there (which Zonewiki never makes) would
// have a group's index read, written and removed wherever it points, so it
// is removed, itself and nothing it points to, and a file is left alone.
// One that isn't removed (it can't be, or nothing is to be written:
// writeIndexFiles), or comes later, is followed by nothing (throughLink).
func (wk *Wiki) groupIndexDirs() []string {
	entries, _ := os.ReadDir(wk.statePath("index", groupIndexes))
	var names []string
	for _, e := range entries {
		switch {
		case e.Type()&os.ModeSymlink != 0:
			if !wk.writeIndexFiles {
				continue
			}
			os.Remove(wk.statePath("index", groupIndexes, e.Name()))
		case e.IsDir():
			names = append(names, e.Name())
		}
	}
	return names
}

// placeFile: the name of the file of a place's pages' index, or of its
// tasks' where they have one of their own, in the place's folder.
func (c *indexCache) placeFile(tasks bool) string {
	if tasks {
		return "tasks-" + c.file
	}
	return c.file
}

// throughLink: whether path, a group's index file, is in a folder that is
// a link now (put there since the start, or one a start could not remove).
// Asked before a group's file is opened, written or removed, each time:
// such a place's index is kept in memory, and nothing is done to the file.
func (wk *Wiki) throughLink(path string) bool {
	dir := filepath.Dir(path)
	if filepath.Dir(dir) != wk.statePath("index", groupIndexes) {
		return false
	}
	fi, err := os.Lstat(dir)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// placePath: where the index of a place's docs is kept: the shared
// place's in .zone/index/ itself (its pages', and its tasks' beside it,
// which no visitor's search opens), a group's pages' and its lists' tasks' in
// the group's folder in .zone/index/groups/, read by its members' searches
// alone. "": in memory, as what is one user's own always is.
func (c *indexCache) placePath(wk *Wiki, p docPlace) string {
	if !c.hasFiles(wk) {
		return ""
	}
	if p.shared() {
		return wk.statePath("index", c.placeFile(p.tasks))
	}
	if name := p.indexName(); name != "" {
		if path := wk.statePath("index", groupIndexes, name, c.placeFile(p.tasks)); !wk.throughLink(path) {
			return path
		}
	}
	return ""
}

// takeFound: the file at path as a start opened it (nil: it didn't),
// handed over once.
func (c *indexCache) takeFound(path string) *textsearch.Index {
	ix := c.found[path]
	delete(c.found, path)
	return ix
}

// sweep: removes the index files of the places that are gone (a group
// removed or renamed, a folder emptied, a wiki without users now): those
// among the places before that aren't among places, and once, after a
// start, whatever is in the groups' folder for no place. Only this index's
// files; a group's folder goes with its last one.
func (c *indexCache) sweep(wk *Wiki, places map[docPlace]*placeDocs) {
	if !c.hasFiles(wk) || !wk.writeIndexFiles {
		return
	}
	drop := func(path string) {
		if !wk.throughLink(path) && os.Remove(path) == nil {
			os.Remove(filepath.Dir(path)) // when it is empty
		}
	}
	for p, old := range c.places {
		if places[p] == nil && old.path != "" {
			drop(old.path)
		}
	}
	if c.swept {
		return
	}
	c.swept, c.found = true, nil
	kept := map[string]bool{}
	for p := range places {
		if path := c.placePath(wk, p); path != "" {
			kept[path] = true
		}
	}
	for _, dir := range wk.groupIndexDirs() {
		for _, tasks := range []bool{false, true} {
			if path := wk.statePath("index", groupIndexes, dir, c.placeFile(tasks)); !kept[path] {
				drop(path)
			}
		}
	}
}

// update: the docs are s.docs now. Finds what differs from the base, or
// builds it again (when that is more than maxChanges, or the file a start
// found has another set's docs: moved). Without a base yet, it is the
// file's, when there is one.
func (s *docSet) update(wk *Wiki) {
	if s.base != nil || s.load(wk) {
		in := make(map[*SearchDoc]bool, len(s.docs))
		for _, d := range s.docs {
			in[d] = true
		}
		var dead []int
		for id, d := range s.base.own {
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
		if !s.moved && len(dead)+len(delta) <= maxChanges(len(s.base.own)) {
			s.dead, s.delta = dead, delta
			return
		}
	}
	s.build(wk)
}

// settle: what the dead docs take from the base's statistics: a pass over
// its postings, so only when they are other docs than last time.
func (s *docSet) settle() {
	if s.removedOf != s.base || !slices.Equal(s.removedDead, s.dead) {
		dead := make(map[int]bool, len(s.dead))
		for _, id := range s.dead {
			dead[id] = true
		}
		s.removed, s.removedOf, s.removedDead = s.base.ix.Without(dead), s.base, s.dead
	}
}

// deltaLayer: the layer over the delta's docs, made on first use (under
// the cache's lock) and kept while they are the same ones.
func (s *docSet) deltaLayer(wk *Wiki) *textsearch.Layer {
	if s.changes == nil || !slices.Equal(s.changesOf, s.delta) {
		docs := s.delta
		s.changes, s.changesOf = textsearch.NewLayer(len(docs), func(i int) []string { return wk.viewTokens.of(wk, docs[i]) }), docs
	}
	return s.changes
}

// goneDoc stands in the base for a doc of its file that is no longer there:
// it is among no docs, so it is left out (dead).
var goneDoc = &SearchDoc{}

// load: the base from its file, the docs it still has numbered as there.
// False when there is none to use: then it is built.
func (s *docSet) load(wk *Wiki) bool {
	if s.path == "" || wk.throughLink(s.path) {
		s.opened = nil
		return false
	}
	ix, err := s.opened, error(nil)
	s.opened = nil
	if ix == nil {
		ix, err = textsearch.OpenIndex(s.path)
	}
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logf("search index: %v; building it again", err)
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
		same := ids[d.key]
		if len(same) == 0 {
			continue
		}
		id := same[0]
		ids[d.key] = same[1:]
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
	s.base, s.baseID, s.dead, s.delta = &docIndex{own: docs, parts: []docPart{{docs: docs}}, ix: ix}, baseID, nil, nil
	s.reordered = reordered
	s.moved = len(unclaimed) > 0 && s.elsewhere != nil && s.elsewhere(unclaimed)
	return true
}

// build: the base anew over the docs, written to its file and mapped, or
// kept in memory when that fails or there is no file for it. With a base
// from a file, the new file is merged from it (MergeIndex): only the docs
// it doesn't have are read and tokenized.
func (s *docSet) build(wk *Wiki) {
	docs := s.docs
	var ix *textsearch.Index
	if s.path != "" && wk.writeIndexFiles && !wk.throughLink(s.path) {
		indexDoc := func(d *SearchDoc) textsearch.IndexDoc {
			if d.file != nil {
				toks, squashed, same := d.indexed(wk)
				key := d.key
				if !same {
					// Its file changed since the doc was made: the next search
					// makes it anew; a start must not take these for the doc
					// its key names (no doc has the zero key).
					key = textsearch.DocKey{}
				}
				return textsearch.IndexDoc{Tokens: toks, Key: key, Text: squashed, Meta: docMeta(d)}
			}
			return textsearch.IndexDoc{Tokens: d.tokens(wk), Key: d.key, Text: textsearch.Squash(d.text(wk))}
		}
		err := errors.New("no file to merge with")
		if s.base != nil && s.base.ix.Keys() != nil {
			// The docs the file has already come from it: only the others
			// are read and tokenized.
			old := s.base
			err = textsearch.MergeIndex(s.path, old.ix, len(docs), func(i int) textsearch.MergeDoc {
				if id, ok := s.baseID[docs[i]]; ok {
					return textsearch.MergeDoc{Old: id}
				}
				return textsearch.MergeDoc{Old: -1, Doc: indexDoc(docs[i])}
			})
		}
		if err != nil {
			err = textsearch.WriteIndex(s.path, len(docs), func(i int) textsearch.IndexDoc { return indexDoc(docs[i]) })
		}
		if err == nil {
			ix, err = textsearch.OpenIndex(s.path)
		}
		if err != nil {
			logf("search index: %v; kept in memory", err)
		}
	}
	if ix == nil {
		ix = textsearch.NewIndexOf(len(docs), func(i int) []string { return wk.viewTokens.of(wk, docs[i]) })
	}
	s.base, s.reordered, s.moved = &docIndex{own: docs, parts: []docPart{{docs: docs}}, ix: ix}, false, false
	s.baseID = make(map[*SearchDoc]int, len(docs))
	for id, d := range docs {
		s.baseID[d] = id
	}
	s.dead, s.delta = nil, nil
}

const viewTokensMax = 400_000

type tokenCache struct {
	sync.Mutex
	m map[textsearch.DocKey][]string
	n int
}

func (c *tokenCache) of(wk *Wiki, d *SearchDoc) []string {
	if d.tk == nil || d.Tokens != nil {
		return d.tokens(wk) // a page's come from the texts kept of its file (docTexts)
	}
	c.Lock()
	toks, ok := c.m[d.key]
	c.Unlock()
	if ok {
		return toks
	}
	toks = d.tokens(wk)
	c.Lock()
	if c.m == nil || c.n+len(toks) > viewTokensMax {
		c.m, c.n = map[textsearch.DocKey][]string{}, 0
	}
	c.m[d.key] = toks
	c.n += len(toks)
	c.Unlock()
	return toks
}

// searchIndex: the index rq searches (nil: Zonewiki itself, over everything).
func (wk *Wiki) searchIndex(rq *Req) *docIndex {
	return wk.searchIndexCache.get(wk, rq, wk.searchDocs(rq))
}

// chunkIndex: BM25 over page sections and tasks (a task is one
// result, like a section), as the browser search ranks pages and tasks
// together.
func (wk *Wiki) chunkIndex(rq *Req) *docIndex {
	return wk.chunkIndexCache.get(wk, rq, wk.chunkDocs(rq))
}

// startFiles: the places' index files as a start finds them (each place's
// pages' and its tasks', which has the pages that say tasks' titles), opened
// once, so that their docs' metas make the docs (seedPageDocs,
// seedChunkDocs) and load takes each from there without opening it again.
// Which files there are to find is asked as load asks it: of every place
// there is, where its index is kept (placePath: a user's own nowhere). The
// places are the task store's owners (everyone's, each user's, each
// group's) and the group of each folder among the groups' index files: a
// group no one is in any more has no lists, but its folder's pages are
// still its place's docs, and their files are still there. None where there
// is nothing to read.
func (c *indexCache) startFiles(wk *Wiki) []*textsearch.Index {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.started && c.hasFiles(wk) && !c.arranged {
		c.found = map[string]*textsearch.Index{}
		owners := wk.taskFiles.EveryOwner()
		for _, dir := range wk.groupIndexDirs() {
			owners = append(owners, taskmodel.GroupOwner(dir))
		}
		tried := map[string]bool{}
		for _, owner := range owners {
			for _, tasks := range []bool{false, true} {
				path := c.placePath(wk, docPlace{place: wk.ownerPlace(owner), tasks: tasks})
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
