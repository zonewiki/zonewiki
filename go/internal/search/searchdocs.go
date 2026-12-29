// What search indexes (docs/spec/search.md): a page, a page's section or a
// task as a doc (SearchDoc), its texts read again from its file when they
// are asked for (DocTexts), and the docs kept per page until its file
// changes (PageCache) and per task record (TaskSearchDocs, of the records
// of taskrecords.go), or made at a start from what the index files keep of
// them (DocMeta, seedPageDocs). A doc is the same whoever searches. The
// index of each place's docs is in searchindex.go; what a search calls is
// in retrieval.go, how its rankings become one list in searchrank.go.

package search

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/embeds"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/render"
	"zonewiki/internal/semantic"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	taskspkg "zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

// SearchDoc is a page, a page's section or a task as BM25 indexes it. A
// page's or section's text isn't kept, nor its tokens, nor what a section
// shows (its heading, path, anchor, semantic key): a big wiki has hundreds
// of thousands of sections, and they were most of its memory. They are read
// from its file again when asked for (Body, IndexTokens, section), which a search
// does only for the docs it shows.
// Open to the doors as a type they are handed or their tests read.
//
//zone:door
type SearchDoc struct {
	Slug, Title string          // the page's slug (the tasks folder's for a task), and the title a hit shows
	Mtime       time.Time       // a page's or section's file, as shown
	Tags        []string        // for #tag queries
	Tokens      func() []string // a task's tokens (and a test doc's); a page's and a section's come from its file (IndexTokens)
	TaskRefs    bool            // a page with [[task:…]], or a section of one, indexed with the task app's titles
	Section     bool            // a section (the section index)
	Nth         int32           // a section: which of its page's sections it is
	File        *DocFile        // a page's or section's file

	// A task: the TaskRecord it is of (its file, its last activity, its
	// text's sum), nil for a page or section. Its task (Task: without what is
	// long, its description, comments and history) is what a search filters
	// and sorts by and what a result shows. The whole task is read from its
	// file when it is asked for (FullTask): for a hit's text, its tokens when
	// it is indexed, an assistant's answer. Both are the record's, so the
	// task whose text is shown is the one CanSeeTask was asked about.
	Tk     *taskspkg.TaskRecord
	unread uint32 // atomic, 1: its file is there and couldn't be read (DocFile.unread, a page's)

	Key textsearch.DocKey // what its tokens are made from, hashed (DocKey)
}

// Task: a task doc's task as its record has it, a copy; only for a task's doc
// (IsTask).
func (d *SearchDoc) Task() access.Task { return d.Tk.Task() }

// TaskStatus: a task doc's status as search answers it: "open" or "done".
func (d *SearchDoc) TaskStatus() string {
	if t := d.Task(); t.IsOpen() {
		return "open"
	}
	return "done"
}

// TaskYear: the year of a closed task's archive when it is an earlier one,
// else "".
func (d *SearchDoc) TaskYear(sr *Search) string {
	t := d.Task()
	if t.IsOpen() {
		return ""
	}
	return sr.TaskFiles.PastYear(&t)
}

// FullTask: a task doc's whole task, read from its file (a copy); nil when
// the file no longer holds it or can't be read (isUnread; either way the
// next search makes its doc anew), or for a page.
func (d *SearchDoc) fullTask() *access.Task {
	if !d.IsTask() {
		return nil
	}
	t, whole := d.Tk.FullTask()
	if !whole {
		atomic.StoreUint32(&d.unread, 1)
	}
	return t
}

// WholeTask: FullTask, or Task where there is none; nil for a page.
func (d *SearchDoc) WholeTask() *access.Task {
	if !d.IsTask() {
		return nil
	}
	if t := d.fullTask(); t != nil {
		return t
	}
	t := d.Task()
	return &t
}

// TaskText: a task doc's searchable text, from its file.
func (d *SearchDoc) TaskText() (string, bool) {
	t := d.fullTask()
	if t == nil {
		return "", false
	}
	return taskspkg.TaskSearchText(t), true
}

// IsTask: the doc is a task's, not a page's or a section's.
func (d *SearchDoc) IsTask() bool { return d.Tk != nil }

// TaskID: a task's id, "" for a page or section.
func (d *SearchDoc) TaskID() string {
	if !d.IsTask() {
		return ""
	}
	return d.Task().ID
}

// semTaskKey: what the semantic index knows a task doc by: its owner and its
// id, as two owners' tasks may have one id, and neither is to be ranked by
// the other's text, which its reader may not see.
func (d *SearchDoc) semTaskKey() string {
	t := d.Task()
	return t.Owner.String() + "\x00" + t.ID
}

// IndexTokens: what BM25 indexes the doc by, from its file (Indexed).
func (d *SearchDoc) IndexTokens(sr *Search) []string {
	if d.Tokens != nil {
		return d.Tokens()
	}
	if d.File != nil || d.IsTask() {
		toks, _, _ := d.Indexed(sr)
		return toks
	}
	return nil
}

// Body: a page's text as search sees it, a section's own text, a task's
// text. False when the page is gone; a page changed since the doc was made
// gives its text now (the next search makes its doc anew).
func (d *SearchDoc) Body(sr *Search) (string, bool) {
	body, _, ok := d.bodyNow(sr)
	return body, ok
}

// read: the texts of a page's or section's file as it is now (DocTexts),
// when it is still a file for the index the doc is in. What a doc is
// indexed and shown with is read here, after the doc was made, and the file
// may have been saved in between; the text read says a task's title only
// where the file read has a [[task:…]] (pageWords), and the doc is
// with the docs that say tasks' titles only if the file it was made from
// had one (TaskRefs, PlaceOfDoc). So the read tells whether its file has
// one, and a doc that says otherwise gets nothing of it: no text, token,
// heading or excerpt of a page that now refers to a task is given under a
// doc that the index without the tasks holds, whenever the save came and
// whatever the file's time says. The page's docs are then made anew by the
// next search (stale), which puts them where they belong.
func (d *SearchDoc) read(sr *Search) (fileTexts, bool) {
	t, ok := sr.DocTexts.of(sr, d.File, d.Section)
	if ok && t.taskRefs != d.TaskRefs {
		d.File.stale.Store(true)
		return fileTexts{}, false
	}
	return t, ok
}

// isUnread: the doc's page or task file is there, and its text couldn't be
// read: why Body has none, where it isn't gone.
func (d *SearchDoc) isUnread() bool {
	return d.File != nil && d.File.unread.Load() || atomic.LoadUint32(&d.unread) == 1
}

// bodyNow: body, and whether it is still what the doc was made from (false:
// the file changed since, or a task's text couldn't be had).
func (d *SearchDoc) bodyNow(sr *Search) (body string, same, ok bool) {
	if d.File == nil {
		if d.Tk != nil {
			text, ok := d.TaskText()
			return text, ok, ok
		}
		return "", true, true
	}
	t, ok := d.read(sr)
	switch {
	case !ok:
		return "", false, false
	case int(d.Nth) < len(t.texts):
		return t.texts[d.Nth], t.same, true
	}
	return "", false, true
}

// section: a section's place in its page as its file has it now (its
// heading, path, level, text); none for a page or task, or a page gone.
func (d *SearchDoc) section(sr *Search) semantic.ChunkSection {
	if !d.Section || d.File == nil {
		return semantic.ChunkSection{}
	}
	t, ok := d.read(sr)
	if !ok || int(d.Nth) >= len(t.secs) {
		return semantic.ChunkSection{}
	}
	return t.secs[d.Nth]
}

// Heading, path, anchor: a section's heading, its path of headings, the
// #anchor it opens at (SectionAnchorOf); "" for a page or task.
func (d *SearchDoc) Heading(sr *Search) string { return d.section(sr).Heading }

// Path: a section's path of headings, as Heading says.
func (d *SearchDoc) Path(sr *Search) string { return d.section(sr).Path }

// Anchor: the #anchor a section opens at, as Heading says.
func (d *SearchDoc) Anchor(sr *Search) string {
	if !d.Section {
		return ""
	}
	s := d.section(sr)
	return SectionAnchorOf(s.Heading, s.Level)
}

// SemKey: a section's key in the semantic index, the hash its vector has
// (semantic.ChunkKey).
func (d *SearchDoc) SemKey(sr *Search) string {
	s := d.section(sr)
	return semantic.ChunkKey(d.Title, semantic.ChunkText(s.Path, s.Body))
}

// Text: the searchable text.
func (d *SearchDoc) Text(sr *Search) string {
	body, _ := d.Body(sr)
	if d.Section {
		return d.Title + "\n" + d.Heading(sr) + "\n" + body
	}
	return body
}

// Indexed: a doc's tokens and its searchable text squashed,
// from its file, folded once for both (Squash and fold work rune by rune,
// so a section's text squashed is its title's and its own, one after the
// other). same: false when its file changed since the doc was made, or
// can't be read, so they aren't what its key says.
func (d *SearchDoc) Indexed(sr *Search) (toks []string, squashed string, same bool) {
	body, same, _ := d.bodyNow(sr)
	own := body
	if d.Section {
		own = d.Heading(sr) + "\n" + body
	}
	toks, squashed = textsearch.TokensAndSquash(own)
	if title := textsearch.Squash(d.Title); d.Section && title != "" {
		squashed = strings.TrimSuffix(title+" "+squashed, " ")
	}
	if d.IsTask() {
		return slices.Concat(toks, textsearch.RepeatTokens(mdtext.PlainTaskTitle(d.Task().Title), textsearch.TitleWeight)), squashed, same
	}
	return slices.Concat(toks, textsearch.RepeatTokens(d.Title, textsearch.TitleWeight), textsearch.Tokenize(d.Slug)), squashed, same
}

// squashed: the searchable text squashed, for phrases.
func (d *SearchDoc) squashed(sr *Search) string { return sr.DocTexts.squashed(sr, d) }

// Date: the day for the date filters, a page's (or section's) last edit, a
// task's last activity.
func (d *SearchDoc) Date(sr *Search) string {
	if d.IsTask() {
		return d.Tk.Edited
	}
	return sr.FmtDate(d.Mtime)
}

// HasPhrase: the squashed text has the phrase.
func (d *SearchDoc) HasPhrase(sr *Search, phrase string) bool {
	return strings.Contains(d.squashed(sr), phrase)
}

// DocFile: the file a page's docs were made from, which their texts are
// read from again; the page doc has one, and its sections share another.
// at: the file's stamp when the docs were made. stale: the file was read
// since and is no longer one for the index its docs are in
// (SearchDoc.read), so they are made anew whatever its stamp says. unread:
// it is there and its texts couldn't be read again, so the docs may lack
// words, and are made anew likewise.
type DocFile struct {
	slug, Path    string
	at            storage.Stamp
	stale, unread atomic.Bool
}

// docTextsMax: how many bytes of texts read again DocTexts keeps. Past it,
// it starts over: a search reads the texts of the docs it shows and of those
// it checks for a phrase, and the next search mostly the same ones.
const docTextsMax = 16 << 20

// TextCache: the texts of docs read again from their files (a page's, or each
// of its sections'), and their squashed forms, which a search reads for the
// hits it shows and the docs it checks for a phrase; up to docTextsMax bytes,
// then it starts over. It has its lock: searches at once share it. The wiki
// keeps one (DocTexts).
// Open to wikitest, which empties a test's wiki's as a start finds it.
//
//zone:door wikitest
type TextCache struct {
	mu       sync.Mutex
	files    map[*DocFile]fileTexts
	squashes map[*SearchDoc]string
	bytes    int
}

// fileTexts: a page doc's text, or each of its sections' (nil: the file
// can't be read); same: the file read had the stamp its docs were made at;
// taskRefs: the file as read has a [[task:…]], so the texts may say tasks'
// titles (SearchDoc.read).
type fileTexts struct {
	texts    []string
	secs     []semantic.ChunkSection // a section's file: its sections (texts: their bodies)
	same     bool
	taskRefs bool
}

// keep: room for n more bytes, starting over when they don't fit.
func (c *TextCache) keep(n int) {
	if c.files == nil || c.bytes+n > docTextsMax {
		c.files, c.squashes, c.bytes = map[*DocFile]fileTexts{}, map[*SearchDoc]string{}, 0
	}
	c.bytes += n
}

// of: the texts of f (sections: its sections'), read from its file when not
// kept; false when it can't be read.
func (c *TextCache) of(sr *Search, f *DocFile, sections bool) (fileTexts, bool) {
	c.mu.Lock()
	t, ok := c.files[f]
	c.mu.Unlock()
	if ok {
		return t, t.texts != nil
	}
	sr.PageReads.Add(1)
	content, at, err := sr.PageStore().Read(context.Background(), f.slug)
	if err == nil {
		t.same = at == f.at // the stamp of what was read
		content = strings.ToValidUTF8(content, "�")
		t.taskRefs = tasksyntax.TaskRefRE.MatchString(content)
		if sections {
			t.secs = sr.searchSections(f.slug, content)
			for _, s := range t.secs {
				t.texts = append(t.texts, s.Body)
			}
		} else {
			t.texts = []string{sr.SearchText(f.slug, content)}
		}
	} else if !errors.Is(err, storage.ErrNotExist) {
		f.unread.Store(true)
		sr.SaidUnread(f.slug, err)
	}
	n := 0
	for _, s := range t.texts {
		n += len(s)
	}
	for _, s := range t.secs {
		n += len(s.Heading) + len(s.Path)
	}
	c.mu.Lock()
	c.keep(n)
	c.files[f] = t
	c.mu.Unlock()
	return t, t.texts != nil
}

func (c *TextCache) squashed(sr *Search, d *SearchDoc) string {
	c.mu.Lock()
	sq, ok := c.squashes[d]
	c.mu.Unlock()
	if ok {
		return sq
	}
	sq = textsearch.Squash(d.Text(sr))
	c.mu.Lock()
	c.keep(len(sq))
	c.squashes[d] = sq
	c.mu.Unlock()
	return sq
}

// pageWords: the text of the page slug with each embed as the words every
// reader of the page sees in its place (embeds.Kinds.Words): a [[task:…]]
// as its task's title, what the reader sees there and what search should
// match, and only where everyone who finds the page sees the task
// (TasksEveryReaderSees, the task kind's: a private page's owner's own, a
// page of the main space or the wiki's guide the main space's while every
// reader is in it), so the index can't carry a task's title to a reader
// that doesn't see it; a [[tasks: …]] as written. Not by way of another
// space: a connection of the owner's may be given their private pages, or
// one space, and not the space of a task's list (Asker.OnlySpaces), and the
// text is made once for all its readers, and kept while the task files and
// the spaces' files are the same (TasksMtimes), whoever joins or leaves a
// space meanwhile. Called after the page was read, never inside a walk of
// the store: the task kind reads the tasks.
func (sr *Search) pageWords(slug, content string) string {
	return sr.Kinds.Words(embeds.Site{Slug: slug}, content)
}

// indexKeyVersion: changes when what a doc's tokens are made of, or how
// they are made (textsearch.Tokenize), changes, so that no index file on disk
// is taken for docs it no longer fits.
const indexKeyVersion = "2" // 2: the docs' metas keep their files' stamps (MetaVersion 2): every index file is written anew once

// DocKey: a doc's key in an index file, a hash of its kind and of what its
// tokens are made from: equal keys, equal tokens.
func DocKey(kind string, parts ...string) textsearch.DocKey {
	h := sha256.New()
	h.Write([]byte(indexKeyVersion + "\x00" + kind))
	for _, p := range parts {
		h.Write([]byte{0})
		h.Write([]byte(p))
	}
	var k textsearch.DocKey
	copy(k[:], h.Sum(nil))
	return k
}

// PageCache keeps a value per page until its file changes (by its stamp,
// so edits made outside the app count, their times kept or not), or until
// fresh says it is stale.
// Open to wikitest, which empties a test's wiki's as a start finds it.
//
//zone:door wikitest
type PageCache[T any] struct {
	mu     sync.Mutex
	m      map[string]*pageCached[T]
	seeded map[string]seededPage // the pages a start found in the pages' index files (seedPageDocs)
}

// seededPage: a page as an index file of a start has it: its file's stamp
// then, and whether it had [[task:…]].
type seededPage struct {
	at       storage.Stamp
	taskRefs bool
}

type pageCached[T any] struct {
	at    storage.Stamp
	value T
	key   string
}

// PerPage: build(page, content) for every page of pages (listed with
// their stamps, rq.ListedStats), from the cache where it is fresh, read
// through the store otherwise and kept under the stamp of what was read.
// Entries of pages that are gone are dropped; of those whose being there
// can't be told (unlisted) they are kept as they are, neither read nor held
// to fresh, and follow the listed ones by slug: a space that can't be read
// has its own back unread once it can be. One bad file must not fail
// every search: a page deleted meanwhile is skipped, and so is one that
// can't be read, which is logged and among unread, whoever sees it (read
// again at each call: nothing is kept of it); one that
// isn't UTF-8 is read with stand-ins for the undecodable bytes.
func PerPage[T any](sr *Search, c *PageCache[T], pages []pagefiles.PageStat, unlisted access.Unlisted, build func(p pagefiles.PageStat, content string) T,
	key string, fresh func(T, string) bool) (out []T, unread []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*pageCached[T]{}
	}
	seen := map[string]bool{}
	for _, p := range pages {
		cached := c.m[p.Slug]
		if cached == nil || cached.at != p.At || fresh != nil && !fresh(cached.value, cached.key) {
			sr.PageReads.Add(1)
			content, at, err := sr.PageStore().Read(context.Background(), p.Slug)
			if err != nil {
				if !errors.Is(err, storage.ErrNotExist) {
					unread = append(unread, p.Slug)
					sr.SaidUnread(p.Slug, err)
				}
				continue
			}
			p.At = at
			content = strings.ToValidUTF8(content, "�")
			cached = &pageCached[T]{at, build(p, content), key}
			c.m[p.Slug] = cached
		}
		seen[p.Slug] = true
		out = append(out, cached.value)
	}
	for _, slug := range slices.Sorted(maps.Keys(c.m)) {
		switch {
		case seen[slug]:
		case unlisted.Has(slug):
			out = append(out, c.m[slug].value)
		default:
			delete(c.m, slug)
		}
	}
	return out, unread
}

// notePagesUnread keeps with rq the pages its docs lack (PerPage's unread).
func notePagesUnread(rq *shared.Req, unread []string) {
	if rq != nil {
		rq.PagesUnread = append(rq.PagesUnread, unread...)
	}
}

// pageMade: what was made of a page beside what its file was read for
// (PageCache.take): the file's stamp as it was read, and the value.
type pageMade[T any] struct {
	slug  string
	at    storage.Stamp
	value T
}

// take: keeps the values made of pages whose files were read for another
// cache (a page's sections made with its doc, its doc with its sections: one
// read of the file gives both), each as PerPage would have made it then,
// under key; not where the cache has the page's from that file already and
// it is fresh. So what a search's first index read, its second doesn't.
func (c *PageCache[T]) take(made []pageMade[T], key string, fresh func(T, string) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*pageCached[T]{}
	}
	for _, m := range made {
		if cached := c.m[m.slug]; cached != nil && cached.at == m.at && fresh(cached.value, cached.key) {
			continue
		}
		c.m[m.slug] = &pageCached[T]{m.at, m.value, key}
	}
}

// SearchText: a page's text as search sees it: its embeds as their words
// (pageWords: [[task:…]] as the tasks' titles), without link targets.
func (sr *Search) SearchText(slug, content string) string {
	return textsearch.StripLinkTargets(sr.pageWords(slug, content))
}

// pageSearchDoc: a page as a BM25 document, its text, its title
// (titleWeight extra times) and the words of its slug once, so a page is
// found by its file and folder names too without those outranking what the
// page says. Its text and tokens are read from the file again when asked for.
func (sr *Search) pageSearchDoc(p pagefiles.PageStat, content string) *SearchDoc {
	slug := p.Slug
	// Clones: the title and tags are pieces of content, and would keep the whole
	// file in memory for as long as the doc lives.
	title := strings.Clone(mdtext.PageTitle(content, slug))
	tags := mdtext.PageTags(content)
	for i, tag := range tags {
		tags[i] = strings.Clone(tag)
	}
	return &SearchDoc{Slug: slug, Title: title, Mtime: p.Mtime, TaskRefs: tasksyntax.TaskRefRE.MatchString(content),
		Tags: tags, File: &DocFile{slug: slug, Path: p.Path, at: p.At}, Key: DocKey("page", slug, title, sr.SearchText(slug, content))}
}

// PageSearchDocs: every page as a BM25 document. A page with [[task:…]] is
// indexed with the task app's titles, so it is stale when the tasks changes too,
// and so is a page whose file was read as another than its doc says (stale).
// A page read for its doc gives its sections from the same read (ChunkDocs
// takes them), as one read for its sections gives its doc: a page's doc and
// its sections are stale together, and neither costs a read of its own.
// None where the pages couldn't be listed (pageDocs).
func (sr *Search) PageSearchDocs(rq *shared.Req) []*SearchDoc {
	docs, _ := sr.pageDocs(rq)
	return docs
}

// pageDocs: PageSearchDocs, or the error PagesListed answers rq with, which
// leaves the caches of the pages' docs and sections as they were: kept
// for every request, they would lose every page. The docs of a space that
// couldn't be listed are the kept ones (PerPage), in the index of their
// place, which only who sees that space would search. The pages that
// couldn't be read are noted on rq (PagesUnread).
func (sr *Search) pageDocs(rq *shared.Req) ([]*SearchDoc, error) {
	listed, err := sr.listedFor(rq)
	if err != nil {
		return nil, err
	}
	sr.seedChunkDocs() // the pages' docs too (seededPages); before the sections' cache takes any
	tasksKey := listed.tasksKey
	var sections []pageMade[[]*SearchDoc]
	docs, unread := PerPage(sr, &sr.SearchDocCache, listed.stats, listed.unlisted, func(p pagefiles.PageStat, content string) *SearchDoc {
		sections = append(sections, pageMade[[]*SearchDoc]{p.Slug, p.At, sr.PageChunks(p, content)})
		return sr.pageSearchDoc(p, content)
	}, tasksKey, freshDoc(tasksKey))
	notePagesUnread(rq, unread)
	sr.ChunkDocCache.take(sections, tasksKey, freshChunks(tasksKey))
	return docs, nil
}

// freshDoc: a page's doc is still the one to search while the tasks are as
// they were when it was made (tasksKeyFor: TasksMtimes), for a page with
// [[task:…]], and while its file wasn't read as another than it says, nor
// failed to be read again.
func freshDoc(tasksKey string) func(*SearchDoc, string) bool {
	return func(d *SearchDoc, key string) bool {
		return !d.File.stale.Load() && !d.File.unread.Load() && (!d.TaskRefs || key == tasksKey)
	}
}

// freshChunks: freshDoc for a page's sections, which say the tasks' titles
// as its doc does (a page has a section at least).
func freshChunks(tasksKey string) func([]*SearchDoc, string) bool {
	fresh := freshDoc(tasksKey)
	return func(chunks []*SearchDoc, key string) bool { return fresh(chunks[0], key) }
}

// tasksKeyFor: TasksMtimes as a search's page docs and their sections are held
// to it (freshDoc), and whose tasks couldn't all be read, asked once per
// request (rq nil: now), as the pages are listed once (StatsApart): the page
// index and the section index of one search go by the same tasks, and the
// task files are looked at once for both.
func tasksKeyFor(rq *shared.Req, sr *Search) (key string, unread []access.Owner) {
	if rq == nil {
		return sr.TasksMtimes()
	}
	if rq.TasksTimes == "" {
		rq.TasksTimes, rq.TasksUnread = sr.TasksMtimes()
	}
	return rq.TasksTimes, rq.TasksUnread
}

// TaskSearchDocs: every task as a BM25 document, the title weighted; every
// owner's (searches keep those their user sees: CanSeeTask), in the order of
// their records (TaskRecords). A record's doc is kept while the record is
// the one it was made of (the same pointer: its task didn't change) and its
// text could be read, so the index can tell what did (the pointers are what it compares). Under
// TaskDocs.Mu, which is taken before the records' own lock.
func (sr *Search) TaskSearchDocs() []*SearchDoc {
	docs, _, _, _ := sr.taskDocs()
	return docs
}

// taskDocs: TaskSearchDocs, the owners whose tasks aren't all among them, as
// a folder couldn't be listed (unread) or a file read (broken), and whether
// they are all there are (TaskRecords).
func (sr *Search) taskDocs() (docs []*SearchDoc, unread, broken []access.Owner, whole bool) {
	sr.TaskDocs.Mu.Lock()
	defer sr.TaskDocs.Mu.Unlock()
	recs, unread, broken, whole := sr.TaskRecords()
	if sr.TaskDocs.Done && !slices.ContainsFunc(sr.TaskDocs.Docs, (*SearchDoc).isUnread) && len(recs) == len(sr.TaskDocs.of) && (len(recs) == 0 || &recs[0] == &sr.TaskDocs.of[0]) {
		return sr.TaskDocs.Docs, unread, broken, whole
	}
	previous := map[*taskspkg.TaskRecord]*SearchDoc{}
	for _, d := range sr.TaskDocs.Docs {
		if !d.isUnread() {
			previous[d.Tk] = d
		}
	}
	docs = make([]*SearchDoc, len(recs))
	for i, r := range recs {
		if docs[i] = previous[r]; docs[i] == nil {
			docs[i] = taskDoc(r)
		}
	}
	sr.TaskDocs.of, sr.TaskDocs.Docs, sr.TaskDocs.Done = recs, docs, true
	return docs, unread, broken, whole
}

// taskDocsFor: TaskSearchDocs for the index rq searches. Whose tasks couldn't
// be read by now is kept with the request, so PagesListed says so after the
// search too; and the owners of a file that couldn't (TasksLeftOut).
func (sr *Search) taskDocsFor(rq *shared.Req) []*SearchDoc {
	docs, unread, broken, _ := sr.taskDocs()
	if rq != nil {
		rq.TasksUnread = slices.Concat(rq.TasksUnread, unread)
		rq.TasksBroken = slices.Concat(rq.TasksBroken, broken)
	}
	return docs
}

// taskDoc: the search doc of the task record r, its key made of the task's
// id, title and its text's sum (what its tokens are made from).
func taskDoc(r *taskspkg.TaskRecord) *SearchDoc {
	t := r.Task()
	return newTaskDoc(r, DocKey("task", t.ID, mdtext.PlainTaskTitle(t.Title), r.Sum))
}

// newTaskDoc: the doc of a task's record, with its key; its status and year
// follow from the record.
func newTaskDoc(r *taskspkg.TaskRecord, key textsearch.DocKey) *SearchDoc {
	rec := r.Task()
	title := mdtext.PlainTaskTitle(rec.Title)
	var lowTags []string
	for _, tag := range rec.Tags {
		lowTags = append(lowTags, taskspkg.SharedText(strings.ToLower(tag)))
	}
	// The record's own tags where they are lowercase already (most are).
	if slices.Equal(lowTags, rec.Tags) {
		lowTags = rec.Tags
	}
	return &SearchDoc{Slug: taskfiles.DirName, Title: "[Task] " + title, Tk: r, Tags: lowTags, Key: key}
}

// SearchDocs: the docs the page search is over: every page and every task.
func (sr *Search) SearchDocs(rq *shared.Req) []*SearchDoc {
	return append(sr.PageSearchDocs(rq), sr.TaskSearchDocs()...)
}

// SemanticText: a page as (title, body) for embedding and the section
// index: the tldr and tags lead, the frontmatter block and the H1 (the
// title already) are dropped, and so are the embeds whose words don't depend
// on the reader, [[tasks: …]] (markup, not content: pages holding nothing
// but a task list embed came out as each other's closest match), code
// included; a [[task:…]] is its task's title there (pageWords).
func (sr *Search) SemanticText(content, slug string) (string, string) {
	meta, body := mdtext.ParseFrontmatter(sr.pageWords(slug, content))
	var lead []string
	for _, s := range []string{meta.Tldr, strings.Join(meta.Tags, " ")} {
		if s != "" {
			lead = append(lead, s)
		}
	}
	body = sr.Kinds.Strip(mdtext.StripH1(body), func(k embeds.Kind) bool { return !k.ForReaders() })
	if len(lead) > 0 {
		body = strings.Join(lead, "\n") + "\n\n" + body
	}
	return mdtext.PageTitle(content, slug), body
}

// The section index: like the page search, but over sections rather than
// pages, with their full text. An LLM needs the passages, and the best
// ones may share a page; the browser search takes a result's section from
// it too.

// SectionAnchorOf: "#<id>" of a section's heading as the rendered page has
// it, or "" when there is none: no heading, or one deeper than h3, which
// carries no id.
func SectionAnchorOf(heading string, level int) string {
	if heading == "" || level > 3 {
		return ""
	}
	return "#" + render.SectionAnchor(heading)
}

// searchSections: a page's sections as the section index has them
// (semantic.ChunkSections of SemanticText), at least one.
func (sr *Search) searchSections(slug, content string) []semantic.ChunkSection {
	_, body := sr.SemanticText(content, slug)
	sections := semantic.ChunkSections(body, semantic.MaxChunkChars)
	if len(sections) == 0 {
		sections = []semantic.ChunkSection{{}}
	}
	return sections
}

// PageChunks: a page's sections (searchSections) as BM25 documents. Their
// text and tokens, and their headings, paths, anchors and semantic keys, are
// read from the file again when asked for (section): a doc holds only
// what all of its page's share and which section it is.
func (sr *Search) PageChunks(p pagefiles.PageStat, content string) []*SearchDoc {
	slug := p.Slug
	// Clones, as in pageSearchDoc: the title and tags are pieces of content,
	// and would keep the whole file in memory for as long as the sections
	// live.
	title, _ := sr.SemanticText(content, slug)
	title = strings.Clone(title)
	tags := mdtext.PageTags(content)
	for i, tag := range tags {
		tags[i] = strings.Clone(tag)
	}
	file := &DocFile{slug: slug, Path: p.Path, at: p.At}
	// Every section of a page with [[task:…]] is one that may say a task's
	// title, as the page's own doc is (PlaceOfDoc).
	taskRefs := tasksyntax.TaskRefRE.MatchString(content)
	var chunks []*SearchDoc
	for i, s := range sr.searchSections(slug, content) {
		chunks = append(chunks, &SearchDoc{Slug: slug, Title: title, Section: true, Tags: tags, Mtime: p.Mtime, TaskRefs: taskRefs,
			Key: DocKey("section", slug, title, s.Heading, s.Body), File: file, Nth: int32(i)})
	}
	return chunks
}

// ChunkDocs: the docs the section index is over: every page's sections and
// every task. A page's sections are stale when its own doc is
// (PageSearchDocs, freshDoc): those of a page with [[task:…]] say the tasks'
// titles too, so they are made anew when the tasks change, from the read
// that makes the page's doc anew. Only the tasks' where the pages couldn't
// be listed (chunkDocs).
func (sr *Search) ChunkDocs(rq *shared.Req) []*SearchDoc {
	docs, _ := sr.chunkDocs(rq)
	return append(docs, sr.TaskSearchDocs()...)
}

// chunkDocs: ChunkDocs' pages' sections, or the error PagesListed
// answers rq with, the caches left as they were (pageDocs).
func (sr *Search) chunkDocs(rq *shared.Req) ([]*SearchDoc, error) {
	listed, err := sr.listedFor(rq)
	if err != nil {
		return nil, err
	}
	sr.seedChunkDocs()
	tasksKey := listed.tasksKey
	var pages []pageMade[*SearchDoc]
	var docs []*SearchDoc
	made, unread := PerPage(sr, &sr.ChunkDocCache, listed.stats, listed.unlisted, func(p pagefiles.PageStat, content string) []*SearchDoc {
		pages = append(pages, pageMade[*SearchDoc]{p.Slug, p.At, sr.pageSearchDoc(p, content)})
		return sr.PageChunks(p, content)
	}, tasksKey, freshChunks(tasksKey))
	for _, chunks := range made {
		docs = append(docs, chunks...)
	}
	notePagesUnread(rq, unread)
	sr.SearchDocCache.take(pages, tasksKey, freshDoc(tasksKey))
	return docs, nil
}

// MetaVersion: changes when DocMeta does, so an older file's metas are
// read as none (the docs are made from the pages then). 2: the file's
// stamp beside its mtime.
const MetaVersion = 2

// DocMeta: what makes a page's or section's doc again without reading its
// file (DocFromMeta), kept with it in the index file; nil for a task, whose
// doc comes from the tasks' files anyway.
// Open to the doors as a pure function of a doc.
//
//zone:door
func DocMeta(d *SearchDoc) []byte {
	if d.File == nil {
		return nil
	}
	b := []byte{MetaVersion, 0}
	if d.Section {
		b[1] |= 1
	}
	if d.TaskRefs {
		b[1] |= 2
	}
	b = binary.AppendUvarint(b, uint64(d.Nth))
	b = binary.AppendVarint(b, d.Mtime.UnixNano())
	b = binary.AppendUvarint(b, uint64(len(d.Tags)))
	for _, s := range append([]string{d.File.at.String(), d.Slug, d.Title}, d.Tags...) {
		b = binary.AppendUvarint(b, uint64(len(s)))
		b = append(b, s...)
	}
	return b
}

// DocFromMeta: the doc DocMeta describes, with the key the file has for
// it; false for a meta that isn't one (a task's, another version's, cut).
func (sr *Search) DocFromMeta(b []byte, key textsearch.DocKey) (*SearchDoc, bool) {
	if len(b) < 2 || b[0] != MetaVersion {
		return nil, false
	}
	flags, b := b[1], b[2:]
	num := func() (uint64, bool) {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			return 0, false
		}
		b = b[n:]
		return v, true
	}
	nth, ok1 := num()
	mtime, n := binary.Varint(b)
	if !ok1 || n <= 0 || nth > math.MaxInt32 {
		return nil, false
	}
	b = b[n:]
	ntags, ok := num()
	if !ok || ntags > uint64(len(b)) {
		return nil, false
	}
	strs := make([]string, 3+ntags)
	for i := range strs {
		l, ok := num()
		if !ok || l > uint64(len(b)) {
			return nil, false
		}
		strs[i], b = string(b[:l]), b[l:]
	}
	at, err := storage.ParseStamp(strs[0])
	if err != nil {
		return nil, false
	}
	d := &SearchDoc{Slug: strs[1], Title: strs[2], Mtime: time.Unix(0, mtime), Section: flags&1 != 0,
		TaskRefs: flags&2 != 0, Nth: int32(nth), Key: key}
	if ntags > 0 {
		d.Tags = strs[3:]
	}
	d.File = &DocFile{slug: d.Slug, Path: filepath.Join(sr.Cfg.Data, filepath.FromSlash(d.Slug)+".md"), at: at}
	return d, true
}

// seedPageDocs: at a start, the page docs from the pages index's file
// instead of from the pages, for each page it names (PerPage keeps them
// while the page's stamp is the one they were made at), so the first search
// reads no page that hasn't changed since. A page with [[task:…]] isn't
// taken from the file: its doc depends on the tasks too (that it has one is
// kept, for its sections: seededPages), and so do its sections, which the
// read for its doc makes with it (PageSearchDocs).
func (sr *Search) seedPageDocs() {
	sr.SearchDocCache.mu.Lock()
	defer sr.SearchDocCache.mu.Unlock()
	if sr.SearchDocCache.m != nil {
		return
	}
	sr.SearchDocCache.m, sr.SearchDocCache.seeded = map[string]*pageCached[*SearchDoc]{}, map[string]seededPage{}
	for _, ix := range sr.SearchIndexCache.startFiles(sr) {
		for id, key := range ix.Keys() {
			meta, _ := ix.Meta(id)
			d, ok := sr.DocFromMeta(meta, key)
			if !ok || d.Section || key == (textsearch.DocKey{}) {
				continue
			}
			sr.SearchDocCache.seeded[d.Slug] = seededPage{d.File.at, d.TaskRefs}
			if !d.TaskRefs {
				sr.SearchDocCache.m[d.Slug] = &pageCached[*SearchDoc]{d.File.at, d, ""}
			}
		}
	}
}

// seededPages: the pages a start found in the pages' index files, each
// with its stamp there and whether it had [[task:…]].
func (sr *Search) seededPages() map[string]seededPage {
	sr.seedPageDocs()
	sr.SearchDocCache.mu.Lock()
	defer sr.SearchDocCache.mu.Unlock()
	return maps.Clone(sr.SearchDocCache.seeded)
}

// seedChunkDocs: seedPageDocs for the sections index: each page's sections,
// one after the other in the file, become its docs, sharing its file, title
// and tags as PageChunks' do. Whether they are a page's with [[task:…]]
// (which says whose index they are in, PlaceOfDoc) is what the pages' file
// says of the page as it was at that stamp (seededPages), not the sections'
// own file, which didn't always say; sections of a page the pages' files
// don't have so are made from the page. Those of a page with [[task:…]] are
// stale from the start, as nothing says the tasks are as they were
// (freshChunks): the page is read once, for its doc and for them.
//
//zone:complex 17
func (sr *Search) seedChunkDocs() {
	sr.ChunkDocCache.mu.Lock()
	defer sr.ChunkDocCache.mu.Unlock()
	if sr.ChunkDocCache.m != nil {
		return
	}
	sr.ChunkDocCache.m = map[string]*pageCached[[]*SearchDoc]{}
	pages := sr.seededPages()
	var page []*SearchDoc
	whole := true
	flush := func() {
		if len(page) > 0 && whole {
			if p, ok := pages[page[0].Slug]; ok && p.at == page[0].File.at {
				for _, d := range page {
					d.TaskRefs = p.taskRefs
				}
				sr.ChunkDocCache.m[page[0].Slug] = &pageCached[[]*SearchDoc]{page[0].File.at, page, ""}
			}
		}
		page, whole = nil, true
	}
	for _, ix := range sr.ChunkIndexCache.startFiles(sr) {
		for id, key := range ix.Keys() {
			meta, _ := ix.Meta(id)
			d, ok := sr.DocFromMeta(meta, key)
			if !ok || !d.Section {
				flush()
				continue
			}
			if len(page) > 0 && d.Slug != page[0].Slug {
				flush()
			}
			if int(d.Nth) != len(page) || key == (textsearch.DocKey{}) {
				whole = false
			}
			if len(page) > 0 { // what a page's sections share, once
				first := page[0]
				if d.File.at != first.File.at {
					whole = false
				}
				d.Slug, d.Title, d.Tags, d.File = first.Slug, first.Title, first.Tags, first.File
			}
			page = append(page, d)
		}
		flush()
	}
}
