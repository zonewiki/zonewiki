// Search and retrieval: BM25 over pages and tasks
// (search.go), fused with the optional semantic index (embed.go), for the
// browser (doSearch) and for LLMs (retrieve: sections rather than pages).
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/gob"
	"encoding/hex"
	"errors"
	"fmt"
	"iter"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unique"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/textsearch"
)

// SearchDoc is a page, a page's section or a task as BM25 indexes it. A
// page's or section's text isn't kept, nor its tokens, nor what a section
// shows (its heading, path, anchor, semantic key): a big wiki has hundreds
// of thousands of sections, and they were most of its memory. They are read
// from its file again when asked for (body, tokens, section), which a search
// does only for the docs it shows.
type SearchDoc struct {
	Slug, Title string
	Mtime       time.Time       // a page's or section's file
	Tags        []string        // for #tag queries
	Tokens      func() []string // a task's tokens (and a test doc's); a page's and a section's come from its file (tokens)
	TaskRefs    bool            // a page with [[task:…]], or a section of one, indexed with the task app's titles
	Section     bool            // a section (the section index)
	nth         int32           // a section: which of its page's sections it is
	file        *pageFile       // a page's or section's file

	// A task: its record (Task: the task without what is long, its
	// description, comments and history; taskRecord), which is what a search
	// filters and sorts by and what a result shows, and what its doc adds
	// (tk). The whole task is read from its file when it is asked for
	// (fullTask): for a hit's text, its tokens when it is indexed, an
	// assistant's answer. So a wiki's closed tasks of years are a few
	// hundred bytes each in memory, as a page's sections are, not the tasks.
	Task *Task
	tk   *taskDocInfo

	key textsearch.DocKey // what its tokens are made from, hashed (docKey)
}

// taskDocInfo: what a task's doc holds beside its record: the task file it
// is in (path), its last activity (dates), and the hash of its searchable
// text (sem: what the semantic index knows its vector by). Its status and
// its archive's year follow from the record (taskStatus, taskYear).
type taskDocInfo struct{ path, edited, sem string }

// taskStatus: a task doc's status as search answers it: "open" or "done".
func (d *SearchDoc) taskStatus() string {
	if d.Task.IsOpen() {
		return "open"
	}
	return "done"
}

// taskYear: the year of a closed task's archive when it is an earlier one,
// else "".
func (d *SearchDoc) taskYear(wk *Wiki) string {
	if d.Task.IsOpen() {
		return ""
	}
	return wk.taskFiles.PastYear(d.Task)
}

// same: text as the one string every task with that text shares (a list's
// name, a user's, a tag, a day): a record's short words are few and said
// again and again, in tens of thousands of records. Of any type of text
// (an owner too).
func same[T ~string](text T) T {
	var none T
	if text == none {
		return none
	}
	return unique.Make(text).Value()
}

// taskRecord: a task as a search doc keeps it: all of it but what is long
// (its description, comments, history, and keys Zonewiki doesn't know), owner's.
// t is only read (it may be the store's own: taskfiles.Look).
func taskRecord(t *Task, owner Owner) *Task {
	r := *t
	r.Owner = same(owner)
	r.Description, r.History, r.Comments, r.Extra = "", nil, nil, nil
	r.List, r.Assignee, r.CreatedBy, r.Importance = same(t.List), same(t.Assignee), same(t.CreatedBy), same(t.Importance)
	r.StartDate, r.DueDate, r.LastDone = same(t.StartDate), same(t.DueDate), same(t.LastDone)
	r.Followers = slices.Clone(t.Followers)
	r.Tags = nil
	for _, tag := range t.Tags {
		r.Tags = append(r.Tags, same(tag))
	}
	return &r
}

// taskSearchText: a task's searchable text: its title, description and
// comments, its tags as "#tag" words (so a page's tag pill, /search?q=<tag>,
// finds the tasks with that tag too, and the excerpt can show the match),
// and its list's name (no tag: tag: doesn't match it), so a search for
// "shop" finds what is on the shop list.
func taskSearchText(t *Task) string {
	var comments, tags []string
	for _, c := range t.Comments {
		comments = append(comments, c.Text)
	}
	for _, tag := range t.Tags {
		tags = append(tags, "#"+tag)
	}
	return textsearch.StripLinkTargets(strings.TrimSpace(t.Title + " " + t.Description + " " +
		strings.Join(comments, " ") + " " + strings.Join(tags, " ") + " " + t.List))
}

// fullTask: a task doc's whole task, read from its file (a copy); nil when
// the file no longer holds it (the next search makes its doc anew), or for
// a page.
func (d *SearchDoc) fullTask() *Task {
	if d.tk == nil || d.Task == nil {
		return nil
	}
	return taskfiles.TaskIn(d.tk.path, d.Task.ID, d.Task.Owner)
}

// wholeTask: fullTask, or the record when its file no longer holds it.
func (d *SearchDoc) wholeTask() *Task {
	if t := d.fullTask(); t != nil {
		return t
	}
	return d.Task
}

// taskText: a task doc's searchable text, from its file.
func (d *SearchDoc) taskText() (string, bool) {
	t := d.fullTask()
	if t == nil {
		return "", false
	}
	return taskSearchText(t), true
}

func (d *SearchDoc) isTask() bool { return d.Task != nil }

// taskID: a task's id, "" for a page or section.
func (d *SearchDoc) taskID() string {
	if d.Task == nil {
		return ""
	}
	return d.Task.ID
}

// tokens: what BM25 indexes the doc by: a page's or section's from its file
// (indexed), a task's from its text.
func (d *SearchDoc) tokens(wk *Wiki) []string {
	if d.Tokens != nil {
		return d.Tokens()
	}
	if d.tk != nil {
		// A task's: from its text, read from its file, the title weighted.
		text, _ := d.taskText()
		return slices.Concat(textsearch.Tokenize(text), repeatTokens(mdtext.PlainTaskTitle(d.Task.Title), textsearch.TitleWeight))
	}
	if d.file != nil {
		toks, _, _ := d.indexed(wk)
		return toks
	}
	return nil
}

// body: a page's text as search sees it, a section's own text, a task's
// text. False when the page is gone; a page changed since the doc was made
// gives its text now (the next search makes its doc anew).
func (d *SearchDoc) body(wk *Wiki) (string, bool) {
	body, _, ok := d.bodyNow(wk)
	return body, ok
}

// read: the texts of a page's or section's file as it is now (docTexts),
// when it is still a file for the index the doc is in. What a doc is
// indexed and shown with is read here, after the doc was made, and the file
// may have been saved in between; the text read says a task's title only
// where the file read has a [[task:…]] (taskRefsAsTitles), and the doc is
// with the docs that say tasks' titles only if the file it was made from
// had one (TaskRefs, placeOfDoc). So the read tells whether its file has
// one, and a doc that says otherwise gets nothing of it: no text, token,
// heading or excerpt of a page that now refers to a task is given under a
// doc that the index without the tasks holds, whenever the save came and
// whatever the file's time says. The page's docs are then made anew by the
// next search (stale), which puts them where they belong.
func (d *SearchDoc) read(wk *Wiki) (fileTexts, bool) {
	t, ok := wk.docTexts.of(wk, d.file, d.Section)
	if ok && t.taskRefs != d.TaskRefs {
		d.file.stale.Store(true)
		return fileTexts{}, false
	}
	return t, ok
}

// bodyNow: body, and whether it is still what the doc was made from (false:
// the file changed since).
func (d *SearchDoc) bodyNow(wk *Wiki) (body string, same, ok bool) {
	if d.file == nil {
		if d.tk != nil {
			text, ok := d.taskText()
			return text, true, ok
		}
		return "", true, true
	}
	t, ok := d.read(wk)
	switch {
	case !ok:
		return "", false, false
	case int(d.nth) < len(t.texts):
		return t.texts[d.nth], t.same, true
	}
	return "", false, true
}

// section: a section's place in its page as its file has it now (its
// heading, path, level, text); none for a page or task, or a page gone.
func (d *SearchDoc) section(wk *Wiki) chunkSection {
	if !d.Section || d.file == nil {
		return chunkSection{}
	}
	t, ok := d.read(wk)
	if !ok || int(d.nth) >= len(t.secs) {
		return chunkSection{}
	}
	return t.secs[d.nth]
}

// heading, path, anchor: a section's heading, its path of headings, the
// #anchor it opens at (sectionAnchorOf); "" for a page or task.
func (d *SearchDoc) heading(wk *Wiki) string { return d.section(wk).Heading }
func (d *SearchDoc) path(wk *Wiki) string    { return d.section(wk).Path }
func (d *SearchDoc) anchor(wk *Wiki) string {
	if !d.Section {
		return ""
	}
	s := d.section(wk)
	return sectionAnchorOf(s.Heading, s.Level)
}

// semKey: a section's key in the semantic index, the hash its vector has
// (chunkKey).
func (d *SearchDoc) semKey(wk *Wiki) string {
	s := d.section(wk)
	return chunkKey(d.Title, chunkText(s.Path, s.Body))
}

// text: the searchable text.
func (d *SearchDoc) text(wk *Wiki) string {
	body, _ := d.body(wk)
	if d.Section {
		return d.Title + "\n" + d.heading(wk) + "\n" + body
	}
	return body
}

// indexed: a page's or section's tokens and its searchable text squashed,
// from its file, folded once for both (Squash and fold work rune by rune,
// so a section's text squashed is its title's and its own, one after the
// other). same: false when its file changed since the doc was made, so they
// are no longer what its key says.
func (d *SearchDoc) indexed(wk *Wiki) (toks []string, squashed string, same bool) {
	body, same, _ := d.bodyNow(wk)
	own := body
	if d.Section {
		own = d.heading(wk) + "\n" + body
	}
	toks, squashed = textsearch.TokensAndSquash(own)
	if title := textsearch.Squash(d.Title); d.Section && title != "" {
		squashed = strings.TrimSuffix(title+" "+squashed, " ")
	}
	return slices.Concat(toks, repeatTokens(d.Title, textsearch.TitleWeight), textsearch.Tokenize(d.Slug)), squashed, same
}

// squashed: the searchable text squashed, for phrases.
func (d *SearchDoc) squashed(wk *Wiki) string { return wk.docTexts.squashed(wk, d) }

// date: the day for the date filters, a page's (or section's) last edit, a
// task's last activity.
func (d *SearchDoc) date(wk *Wiki) string {
	if d.isTask() {
		return d.tk.edited
	}
	return wk.fmtDate(d.Mtime)
}

// hasPhrase: the squashed text has the phrase.
func (d *SearchDoc) hasPhrase(wk *Wiki, phrase string) bool {
	return strings.Contains(d.squashed(wk), phrase)
}

// pageFile: the file a page's docs were made from, which their texts are
// read from again; the page doc has one, and its sections share another.
// mtime: the file's when the docs were made. stale: the file was read since
// and is no longer one for the index its docs are in (SearchDoc.read), so
// they are made anew whatever its mtime says (two saves within one tick of
// the file system's clock leave it the same).
type pageFile struct {
	slug, path string
	mtime      time.Time
	stale      atomic.Bool
}

// docTextsMax: how many bytes of texts read again docTexts keeps. Past it,
// it starts over: a search reads the texts of the docs it shows and of those
// it checks for a phrase, and the next search mostly the same ones.
const docTextsMax = 16 << 20

type textCache struct {
	mu       sync.Mutex
	files    map[*pageFile]fileTexts
	squashes map[*SearchDoc]string
	bytes    int
}

// fileTexts: a page doc's text, or each of its sections' (nil: the file
// can't be read); same: the file still had the mtime its docs were made at;
// taskRefs: the file as read has a [[task:…]], so the texts may say tasks'
// titles (SearchDoc.read).
type fileTexts struct {
	texts    []string
	secs     []chunkSection // a section's file: its sections (texts: their bodies)
	same     bool
	taskRefs bool
}

// keep: room for n more bytes, starting over when they don't fit.
func (c *textCache) keep(n int) {
	if c.files == nil || c.bytes+n > docTextsMax {
		c.files, c.squashes, c.bytes = map[*pageFile]fileTexts{}, map[*SearchDoc]string{}, 0
	}
	c.bytes += n
}

// of: the texts of f (sections: its sections'), read from its file when not
// kept; false when it can't be read.
func (c *textCache) of(wk *Wiki, f *pageFile, sections bool) (fileTexts, bool) {
	c.mu.Lock()
	t, ok := c.files[f]
	c.mu.Unlock()
	if ok {
		return t, t.texts != nil
	}
	wk.pageReads.Add(1)
	content, err := readText(f.path)
	if err == nil {
		// Its mtime after the read: if it's the docs', so is what was read.
		st, err := os.Stat(f.path)
		t.same = err == nil && st.ModTime().Equal(f.mtime)
		content = strings.ToValidUTF8(content, "�")
		t.taskRefs = taskRefRE.MatchString(content)
		if sections {
			t.secs = wk.searchSections(f.slug, content)
			for _, s := range t.secs {
				t.texts = append(t.texts, s.Body)
			}
		} else {
			t.texts = []string{wk.searchText(f.slug, content)}
		}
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

func (c *textCache) squashed(wk *Wiki, d *SearchDoc) string {
	c.mu.Lock()
	sq, ok := c.squashes[d]
	c.mu.Unlock()
	if ok {
		return sq
	}
	sq = textsearch.Squash(d.text(wk))
	c.mu.Lock()
	c.keep(len(sq))
	c.squashes[d] = sq
	c.mu.Unlock()
	return sq
}

// taskRefsAsTitles: the text of the page slug with each [[task:…]]
// replaced by its task's title, what the reader sees there and what search
// should match; only tasks everyone who sees the page sees (a private
// page's owner's own, else shared ones), so the index can't carry a
// private task's title into a shared page. Not by way of a group: a
// connection of the owner's may see their private pages but not a group's
// list for some (asker.OnlyGroups), and the text is made once for all its
// readers, and kept while the task files are the same, whoever joins or
// leaves a group meanwhile.
func (wk *Wiki) taskRefsAsTitles(slug, content string) string {
	ms := taskRefRE.FindAllStringSubmatch(content, -1)
	if ms == nil {
		return content
	}
	refs := make([]string, len(ms))
	for i, m := range ms {
		refs[i] = strings.ToLower(m[1])
	}
	tasks := wk.placeOf(slug).tasksEveryReaderSees(wk, refs)
	return taskRefRE.ReplaceAllStringFunc(content, func(s string) string {
		if t := tasks[strings.ToLower(taskRefRE.FindStringSubmatch(s)[1])]; t != nil {
			return mdtext.PlainTaskTitle(t.Title)
		}
		return ""
	})
}

// indexKeyVersion: changes when what a doc's tokens are made of, or how
// they are made (textsearch.Tokenize), changes, so that no index file on disk
// is taken for docs it no longer fits.
const indexKeyVersion = "1"

// docKey: a doc's key in an index file, a hash of its kind and of what its
// tokens are made from: equal keys, equal tokens.
func docKey(kind string, parts ...string) textsearch.DocKey {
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

// pageCache keeps a value per page until its file changes (by mtime, so
// edits made outside the app count), or until fresh says it is stale.
type pageCache[T any] struct {
	mu     sync.Mutex
	m      map[string]*pageCached[T]
	seeded map[string]seededPage // the pages a start found in the pages' index files (seedPageDocs)
}

// seededPage: a page as an index file of a start has it: its file's mtime
// then, and whether it had [[task:…]].
type seededPage struct {
	mtime    time.Time
	taskRefs bool
}

type pageCached[T any] struct {
	mtime time.Time
	value T
	key   string
}

// perPage: build(slug, content, mtime) for every page of pages (listed with
// their mtimes, rq.pageStats), from the cache where it is fresh. Entries of
// pages that are gone are dropped. One bad file must not fail every search:
// a page deleted meanwhile is skipped, one that isn't UTF-8 is read with
// stand-ins for the undecodable bytes.
func perPage[T any](wk *Wiki, c *pageCache[T], pages []pageStat, build func(slug, path, content string, mtime time.Time) T,
	key string, fresh func(T, string) bool) []T {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*pageCached[T]{}
	}
	var out []T
	seen := map[string]bool{}
	for _, p := range pages {
		mtime := p.Mtime
		cached := c.m[p.Slug]
		if cached == nil || !cached.mtime.Equal(mtime) || fresh != nil && !fresh(cached.value, cached.key) {
			wk.pageReads.Add(1)
			content, err := readText(p.Path)
			if err != nil {
				continue
			}
			content = strings.ToValidUTF8(content, "�")
			cached = &pageCached[T]{mtime, build(p.Slug, p.Path, content, mtime), key}
			c.m[p.Slug] = cached
		}
		seen[p.Slug] = true
		out = append(out, cached.value)
	}
	for slug := range c.m {
		if !seen[slug] {
			delete(c.m, slug)
		}
	}
	return out
}

// pageMade: what was made of a page beside what its file was read for
// (pageCache.take): the file's mtime as it was listed, and the value.
type pageMade[T any] struct {
	slug  string
	mtime time.Time
	value T
}

// take: keeps the values made of pages whose files were read for another
// cache (a page's sections made with its doc, its doc with its sections: one
// read of the file gives both), each as perPage would have made it then,
// under key; not where the cache has the page's from that file already and
// it is fresh. So what a search's first index read, its second doesn't.
func (c *pageCache[T]) take(made []pageMade[T], key string, fresh func(T, string) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*pageCached[T]{}
	}
	for _, m := range made {
		if cached := c.m[m.slug]; cached != nil && cached.mtime.Equal(m.mtime) && fresh(cached.value, cached.key) {
			continue
		}
		c.m[m.slug] = &pageCached[T]{m.mtime, m.value, key}
	}
}

func repeatTokens(text string, times int) []string {
	t := textsearch.Tokenize(text)
	out := make([]string, 0, len(t)*times)
	for i := 0; i < times; i++ {
		out = append(out, t...)
	}
	return out
}

// searchText: a page's text as search sees it: [[task:…]] as the tasks'
// titles, without link targets.
func (wk *Wiki) searchText(slug, content string) string {
	return textsearch.StripLinkTargets(wk.taskRefsAsTitles(slug, content))
}

// pageSearchDoc: a page as a BM25 document, its text, its title
// (titleWeight extra times) and the words of its slug once, so a page is
// found by its file and folder names too without those outranking what the
// page says. Its text and tokens are read from the file again when asked for.
func (wk *Wiki) pageSearchDoc(slug, path, content string, mtime time.Time) *SearchDoc {
	// Clones: the title and tags are pieces of content, and would keep the whole
	// file in memory for as long as the doc lives.
	title := strings.Clone(mdtext.PageTitle(content, slug))
	tags := mdtext.PageTags(content)
	for i, tag := range tags {
		tags[i] = strings.Clone(tag)
	}
	return &SearchDoc{Slug: slug, Title: title, Mtime: mtime, TaskRefs: taskRefRE.MatchString(content),
		Tags: tags, file: &pageFile{slug: slug, path: path, mtime: mtime}, key: docKey("page", slug, title, wk.searchText(slug, content))}
}

// pageSearchDocs: every page as a BM25 document. A page with [[task:…]] is
// indexed with the task app's titles, so it is stale when the tasks changes too,
// and so is a page whose file was read as another than its doc says (stale).
// A page read for its doc gives its sections from the same read (chunkDocs
// takes them), as one read for its sections gives its doc: a page's doc and
// its sections are stale together, and neither costs a read of its own.
func (wk *Wiki) pageSearchDocs(rq *Req) []*SearchDoc {
	wk.seedChunkDocs() // the pages' docs too (seededPages); before the sections' cache takes any
	tasksKey := rq.tasksKey(wk)
	var sections []pageMade[[]*SearchDoc]
	docs := perPage(wk, &wk.searchDocCache, rq.pageStats(wk), func(slug, path, content string, mtime time.Time) *SearchDoc {
		sections = append(sections, pageMade[[]*SearchDoc]{slug, mtime, wk.pageChunks(slug, path, content, mtime)})
		return wk.pageSearchDoc(slug, path, content, mtime)
	}, tasksKey, freshDoc(tasksKey))
	wk.chunkDocCache.take(sections, tasksKey, freshChunks(tasksKey))
	return docs
}

// freshDoc: a page's doc is still the one to search while the tasks are as
// they were when it was made (tasksKey: tasksMtimes), for a page with
// [[task:…]], and while its file wasn't read as another than it says.
func freshDoc(tasksKey string) func(*SearchDoc, string) bool {
	return func(d *SearchDoc, key string) bool { return !d.file.stale.Load() && (!d.TaskRefs || key == tasksKey) }
}

// freshChunks: freshDoc for a page's sections, which say the tasks' titles
// as its doc does (a page has a section at least).
func freshChunks(tasksKey string) func([]*SearchDoc, string) bool {
	fresh := freshDoc(tasksKey)
	return func(chunks []*SearchDoc, key string) bool { return fresh(chunks[0], key) }
}

// tasksKey: tasksMtimes as a search's page docs and their sections are held
// to it (freshDoc), asked once per request (rq nil: now), as the pages are
// listed once (pageStats): the page index and the section index of one
// search go by the same tasks, and the task files are looked at once for
// both.
func (rq *Req) tasksKey(wk *Wiki) string {
	if rq == nil {
		return wk.tasksMtimes()
	}
	if rq.tasksTimes == "" {
		rq.tasksTimes = wk.tasksMtimes()
	}
	return rq.tasksTimes
}

// tasksMtimes: every owner's tasks files' paths and mtimes, archives
// included (a cache key).
func (wk *Wiki) tasksMtimes() string {
	var b strings.Builder
	for _, f := range wk.taskFiles.Files(wk.taskFiles.EveryOwner()) {
		p := f.Path
		if st, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, "%s\x00%d\x00", p, st.ModTime().UnixNano())
		} else {
			fmt.Fprintf(&b, "%s\x00-\x00", p)
		}
	}
	// Zonewiki's own writes by their count too: two within one tick of the file
	// system's clock are two.
	var every []taskfiles.Place
	for _, o := range wk.taskFiles.EveryOwner() {
		every = append(every, taskfiles.Place{Owner: o, Every: true})
	}
	return b.String() + wk.taskFiles.Word(taskfiles.Everyone, every)
}

// taskDocFile: the docs of one task file, as it was when they were made
// (stamp: its time and size).
type taskDocFile struct {
	stamp string
	docs  []*SearchDoc
}

// taskSearchDocs: every task as a BM25 document, the title weighted; every
// owner's (searches keep those their user sees: canSeeTask). Kept file by
// file: when a task file changes, that file's docs are made anew (from what
// the store has parsed, without a copy of the tasks: taskfiles.Look), and
// every other file's stay, unread. An archive's docs are also kept in Zonewiki's
// folder (archiveDocs), so a start doesn't read the wiki's closed tasks of
// years to know them.
func (wk *Wiki) taskSearchDocs() []*SearchDoc {
	key := wk.tasksMtimes()
	wk.taskDocs.mu.Lock()
	defer wk.taskDocs.mu.Unlock()
	if wk.taskDocs.done && wk.taskDocs.key == key {
		return wk.taskDocs.docs
	}
	// A task that didn't change keeps its doc, so the index can tell what
	// did (the pointers are what it compares).
	previous := map[string]*SearchDoc{}
	for _, d := range wk.taskDocs.docs {
		previous[d.Task.ID] = d
	}
	files := map[string]*taskDocFile{}
	var open, closed, archived []*SearchDoc
	for _, f := range wk.taskFiles.Files(wk.taskFiles.EveryOwner()) {
		st, err := os.Stat(f.Path)
		if err != nil {
			wk.forgetArchiveDocs(f.Path)
			continue
		}
		stamp := fmt.Sprintf("%d-%d", st.ModTime().UnixNano(), st.Size())
		kept := wk.taskDocs.files[f.Path]
		if kept == nil || kept.stamp != stamp {
			kept = &taskDocFile{stamp: stamp}
			archive := taskfiles.IsArchive(f.Path)
			if docs, ok := wk.archiveDocs(f.Path, f.Owner, stamp); archive && ok {
				kept.docs = docs
			} else {
				taskfiles.Look(f.Path, f.Owner, func(t *Task) { kept.docs = append(kept.docs, taskDoc(t, f.Path, f.Owner)) })
				if archive {
					wk.saveArchiveDocs(f.Path, stamp, kept.docs)
				}
			}
			for i, d := range kept.docs {
				if old := previous[d.Task.ID]; old != nil && old.key == d.key && *old.tk == *d.tk && reflect.DeepEqual(old.Task, d.Task) {
					kept.docs[i] = old
				}
			}
		}
		files[f.Path] = kept
		switch name := filepath.Base(f.Path); {
		case name == "tasks.json":
			open = append(open, kept.docs...)
		case name == "closed.json":
			closed = append(closed, kept.docs...)
		default:
			archived = append(archived, kept.docs...)
		}
	}
	// The open ones first, in the order they were made (as the store reads
	// them), then this month's closed ones, then the archives'; one task in
	// two files (a write that stopped between them) is one doc.
	slices.SortStableFunc(open, func(a, b *SearchDoc) int {
		return cmp.Or(cmp.Compare(ownerRank(a.Task.Owner), ownerRank(b.Task.Owner)), cmp.Compare(a.Task.CreatedAt, b.Task.CreatedAt))
	})
	seen := map[string]bool{}
	docs := []*SearchDoc{}
	for _, d := range slices.Concat(open, closed, archived) {
		if !seen[d.Task.ID] {
			seen[d.Task.ID] = true
			docs = append(docs, d)
		}
	}
	wk.taskDocs.key, wk.taskDocs.docs, wk.taskDocs.files, wk.taskDocs.done = key, docs, files, true
	return docs
}

// ownerRank: the shared tasks before a group's and a user's own, as the
// store reads them (Store.Owners).
func ownerRank(owner Owner) int {
	switch {
	case owner.Shared():
		return 0
	case owner.Personal():
		return 1
	}
	return 2
}

// taskDoc: the search doc of the task t (only read here), which is in the
// task file at path and owner's.
func taskDoc(t *Task, path string, owner Owner) *SearchDoc {
	text := taskSearchText(t)
	return newTaskDoc(taskRecord(t, owner), &taskDocInfo{path: path, edited: lastActivity(t), sem: sha1Hex(text)},
		docKey("task", t.ID, mdtext.PlainTaskTitle(t.Title), text))
}

// newTaskDoc: the doc of a task's record, with what was read from the task
// (info) and its key; its status and year follow from the record.
func newTaskDoc(rec *Task, info *taskDocInfo, key textsearch.DocKey) *SearchDoc {
	title := mdtext.PlainTaskTitle(rec.Title)
	var lowTags []string
	for _, tag := range rec.Tags {
		lowTags = append(lowTags, same(strings.ToLower(tag)))
	}
	// The record's own tags where they are lowercase already (most are).
	if slices.Equal(lowTags, rec.Tags) {
		lowTags = rec.Tags
	}
	info.edited = same(info.edited)
	return &SearchDoc{Slug: taskfiles.DirName, Title: "[Task] " + title, Task: rec, tk: info, Tags: lowTags, key: key}
}

// An archive's docs in Zonewiki's folder (.zone/index/tasks/<hash>.gob): the
// records of its tasks with their keys, as they were made from the file
// with that stamp. An archive rarely changes and a wiki has years of them:
// with these a start, and a change elsewhere, don't read them. Whose the
// tasks are is never taken from here: it is the folder the archive is in.
// Written by encoding/gob: small, and read without the work a file of
// JSON as large as the archives would be.
type savedTaskDocs struct {
	Version, Path, Stamp string
	Docs                 []savedTaskDoc
}

type savedTaskDoc struct {
	Task        Task
	Key         textsearch.DocKey
	Edited, Sem string
}

// savedTaskDocsVersion: what the saved docs were made by: the keys' version
// and this file's format.
const savedTaskDocsVersion = indexKeyVersion + "/2"

func (wk *Wiki) archiveDocsPath(path string) string {
	rel, ok := wk.wikiRel(path)
	if !ok || wk.cfg.Data == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(rel))
	return wk.statePath("index", "tasks", hex.EncodeToString(sum[:12])+".gob")
}

// archiveDocs: the docs saved for the archive at path, owner's, when they
// were made from the file as it is now (stamp).
func (wk *Wiki) archiveDocs(path string, owner Owner, stamp string) ([]*SearchDoc, bool) {
	file := wk.archiveDocsPath(path)
	if file == "" {
		return nil, false
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	var saved savedTaskDocs
	rel, _ := wk.wikiRel(path)
	if gob.NewDecoder(bufio.NewReader(f)).Decode(&saved) != nil || saved.Version != savedTaskDocsVersion || saved.Path != rel || saved.Stamp != stamp {
		return nil, false
	}
	docs := make([]*SearchDoc, len(saved.Docs))
	for i := range saved.Docs {
		d := &saved.Docs[i]
		if d.Task.ID == "" {
			return nil, false
		}
		docs[i] = newTaskDoc(taskRecord(&d.Task, owner), &taskDocInfo{path: path, edited: d.Edited, sem: d.Sem}, d.Key)
	}
	return docs, true
}

// saveArchiveDocs keeps the docs made from the archive at path (stamp: the
// file they were made from). A failure is nothing: the next start reads the
// archive.
func (wk *Wiki) saveArchiveDocs(path, stamp string, docs []*SearchDoc) {
	file := wk.archiveDocsPath(path)
	if file == "" || !wk.writeIndexFiles {
		return
	}
	saved := savedTaskDocs{Version: savedTaskDocsVersion, Stamp: stamp, Docs: make([]savedTaskDoc, len(docs))}
	saved.Path, _ = wk.wikiRel(path)
	for i, d := range docs {
		rec := *d.Task
		rec.Owner = taskmodel.SharedOwner // not kept: the folder says whose
		saved.Docs[i] = savedTaskDoc{Task: rec, Key: d.key, Edited: d.tk.edited, Sem: d.tk.sem}
	}
	var b bytes.Buffer
	if gob.NewEncoder(&b).Encode(saved) != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err == nil {
		_ = atomicfile.WriteOwnerOnly(file, b.String()) // private tasks' records too
	}
}

// forgetArchiveDocs removes what was saved for an archive that is gone.
func (wk *Wiki) forgetArchiveDocs(path string) {
	if file := wk.archiveDocsPath(path); file != "" && taskfiles.IsArchive(path) && wk.writeIndexFiles {
		_ = os.Remove(file)
	}
}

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

// docVisible: user may see the search doc d (a page's, or a task's).
func (wk *Wiki) docVisible(user asker, d *SearchDoc) bool {
	if d.isTask() {
		return wk.canSeeTask(user, d.Task)
	}
	return wk.canSee(user, d.Slug)
}

// searchIndex: the index rq searches (nil: Zonewiki itself, over everything).
func (wk *Wiki) searchIndex(rq *Req) *docIndex {
	return wk.searchIndexCache.get(wk, rq, wk.searchDocs(rq))
}

// searchDocs: the docs the page search is over: every page and every task.
func (wk *Wiki) searchDocs(rq *Req) []*SearchDoc {
	return append(wk.pageSearchDocs(rq), wk.taskSearchDocs()...)
}

// semanticText: a page as (title, body) for embedding and the section
// index: the tldr and tags lead, the frontmatter block and the H1 (the
// title already) are dropped, and so are [[tasks: …]] directives (markup, not
// content: pages holding nothing but a task list embed came out as each other's
// closest match).
func (wk *Wiki) semanticText(content, slug string) (string, string) {
	meta, body := mdtext.ParseFrontmatter(wk.taskRefsAsTitles(slug, content))
	var lead []string
	for _, s := range []string{meta.Tldr, strings.Join(meta.Tags, " ")} {
		if s != "" {
			lead = append(lead, s)
		}
	}
	body = tasksRE.ReplaceAllString(mdtext.StripH1(body), "")
	if len(lead) > 0 {
		body = strings.Join(lead, "\n") + "\n\n" + body
	}
	return mdtext.PageTitle(content, slug), body
}

// fuseDepth: how deep each ranking goes into the fusion (semantic search).
const fuseDepth = 30

// hasPhrase: d, number id in x (-1: not known), has the phrase in its text
// squashed: the copy in the index file when there is one, else its own.
func (x *docIndex) hasPhrase(wk *Wiki, id int, d *SearchDoc, phrase string) bool {
	if has, known := x.ix.TextHas(id, phrase); known {
		return has
	}
	return d.hasPhrase(wk, phrase)
}

// filter: whether a doc (with its number in x; -1: not known) takes part in
// a search, it passes keep (when given) and the query's filters. The docs a
// -word excludes come from the index, so a filter is made once per search,
// not per doc.
func (x *docIndex) filter(wk *Wiki, q *textsearch.Query, keep func(*SearchDoc) bool) func(int, *SearchDoc) bool {
	excluded := map[*SearchDoc]bool{}
	for _, stem := range q.ExcludeStems {
		for _, id := range x.ix.DocsWith(stem) {
			excluded[x.doc(id)] = true
		}
	}
	filtered, where := q.HasFilters(), q.HasWhere()
	return func(id int, d *SearchDoc) bool {
		return (keep == nil || keep(d)) && !excluded[d] && (!where || wk.acceptsWhere(q, d)) &&
			(!filtered || q.AcceptsWith(func(p string) bool { return x.hasPhrase(wk, id, d, p) }, d.Tags, d.date(wk)))
	}
}

// acceptsWhere: the doc passes the query's is: and in: filters: its kind
// (a task, a note, any other page), its place (placeOfDoc) and a task's
// status (open, or done: done or won't do) as the query names them. They only narrow what the asker may see, which is left out
// before (docHider), so a place of no one's or someone else's never shows
// through them.
func (wk *Wiki) acceptsWhere(q *textsearch.Query, d *SearchDoc) bool {
	kind, status := textsearch.KindPage, ""
	switch {
	case d.isTask():
		kind, status = textsearch.KindTask, textsearch.StatusDone
		if d.Task.IsOpen() {
			status = textsearch.StatusOpen
		}
	case wk.isQuicknote(d.Slug):
		kind = textsearch.KindNote
	}
	return q.AcceptsWhere(kind, placeName(wk.placeOfDoc(d).place), status)
}

// phraseFirst: ranked with the docs containing the query as a phrase moved
// to the front (in BM25 order), including ones the ranking had cut off: a
// page saying exactly what was typed beats one that has the words apart.
func (wk *Wiki) phraseFirst(ranked []*SearchDoc, q *textsearch.Query, x *docIndex, keep func(*SearchDoc) bool) []*SearchDoc {
	phrase := q.Phrase()
	if phrase == "" {
		return ranked
	}
	var hits []*SearchDoc
	first := map[*SearchDoc]bool{}
	passes := x.filter(wk, q, keep)
	for _, d := range x.searchWhereID(q.RankingText(), x.count(), func(id int, d *SearchDoc) bool {
		return passes(id, d) && x.hasPhrase(wk, id, d, phrase)
	}) {
		hits = append(hits, d)
		first[d] = true
	}
	if hits == nil {
		return ranked
	}
	for _, d := range ranked {
		if !first[d] {
			hits = append(hits, d)
		}
	}
	return hits
}

// lookupWords: a query of at most this many words (stopwords counted) is a
// lookup of those words; a longer one is a question (hybrid).
const lookupWords = 3

// hybrid: a query's ranking from its BM25 ranking and its meaning hits (best
// first). A question's is the two fused. A short query's (lookupWords),
// when docs hold every word of it (HaveAll, among the BM25 ones), starts
// with those in BM25 order and goes on with the rest in fused order, the
// docs found by meaning alone only when they are similar enough for a
// lookup (lookupFloor). Fusion goes by ranks alone, so the doc most similar
// to a word came as high as the doc that says it most, and a lone word or a
// name is about as similar to any text as nonsense is: for "seccomp" that
// was the one page with the word and then twenty guesses; with more pages
// saying the word, guesses in between and the pages that were also among
// the guesses on top. A question is the other way round: any doc holds some
// of its words and meaning finds the answer (putting the docs with all of a
// question's words first lost answers on a test set: ./run.sh eval). A
// lookup of a word the wiki doesn't have ("Ferien" for a page about
// vacation) keeps every meaning hit: they are all there is.
//
// Docs the fusion scores the same (ranks swapped between the two rankings,
// first and second or second and third; the best by words alone and the
// best by meaning alone) go by meaning for a question, by BM25 for a
// lookup: each by the ranking that kind of query trusts. A question's
// words are in many docs, in an order that says little (four sections of
// one page, each with the page's title and nothing else of the question,
// ranked by their lengths), and on the sample wiki meaning alone has the
// answer first for 53 of 68 questions, BM25 for 44 (tests/retrieval).
func (wk *Wiki) hybrid(ranked []*SearchDoc, hits []docScore, q *textsearch.Query, x *docIndex) []*SearchDoc {
	meaning := make([]*SearchDoc, len(hits))
	for i, h := range hits {
		meaning[i] = h.doc
	}
	text := q.RankingText()
	if len(textsearch.Tokenize(text)) > lookupWords {
		return textsearch.Fuse([][]*SearchDoc{meaning, ranked})
	}
	fused := textsearch.Fuse([][]*SearchDoc{ranked, meaning})
	byWord := make(map[*SearchDoc]bool, len(ranked))
	for _, d := range ranked {
		byWord[d] = true
	}
	var ids []int
	for id, d := range x.all() {
		if byWord[d] {
			ids = append(ids, id)
		}
	}
	first := map[*SearchDoc]bool{}
	for id := range x.ix.HaveAll(text, ids) {
		first[x.doc(id)] = true
	}
	if len(first) == 0 {
		return fused
	}
	floor := wk.semantic.lookupFloor(wk)
	guess := map[*SearchDoc]bool{}
	for _, h := range hits {
		guess[h.doc] = !byWord[h.doc] && h.score < floor
	}
	out := make([]*SearchDoc, 0, len(fused))
	for _, d := range ranked {
		if first[d] {
			out = append(out, d)
		}
	}
	for _, d := range fused {
		if !first[d] && !guess[d] {
			out = append(out, d)
		}
	}
	return out
}

// sectionsPerPage: how many sections of one page search_wiki's results hold
// at most. A page about the query filled the list with its sections (five
// of eight for a person's name), where the reader wants to see what else
// there is, and can read the page for more; with 3 no question of a test
// set lost its answer, with 2 one did (./run.sh eval).
const sectionsPerPage = 3

// capPerPage: docs without the sections of a page after its first n.
func capPerPage(docs []*SearchDoc, n int) []*SearchDoc {
	seen := map[string]int{}
	var out []*SearchDoc
	for _, d := range docs {
		if !d.isTask() {
			if seen[d.Slug] >= n {
				continue
			}
			seen[d.Slug]++
		}
		out = append(out, d)
	}
	return out
}

// bm25: the best `depth` docs by BM25 for the query's ranking text, among
// those that pass its filters (and keep, when given).
func (wk *Wiki) bm25(x *docIndex, q *textsearch.Query, depth int, keep func(*SearchDoc) bool) []*SearchDoc {
	text := q.RankingText()
	if !q.HasFilters() && keep == nil {
		return x.search(text, depth)
	}
	return x.searchWhereID(text, depth, x.filter(wk, q, keep))
}

func firstN[T any](xs []T, n int) []T { return xs[:min(n, len(xs))] }

// rankedDocs: the `limit` best docs for the query by keywords. Docs that
// fail the query's filters, or keep when given, take no part.
func (wk *Wiki) rankedDocs(q *textsearch.Query, x *docIndex, keep func(*SearchDoc) bool, limit int) []*SearchDoc {
	if strings.TrimSpace(q.RankingText()) == "" {
		if !q.Lists() {
			return nil
		}
		// Only filters ("edited:2026-09", "is:task in:dev"): everything
		// that passes, newest first. There are no words to rank by.
		var docs []*SearchDoc
		passes := x.filter(wk, q, keep)
		for id, d := range x.all() {
			if passes(id, d) {
				docs = append(docs, d)
			}
		}
		sort.SliceStable(docs, func(i, j int) bool { return docs[i].date(wk) > docs[j].date(wk) })
		return firstN(docs, limit)
	}
	// Each ranking goes as deep as the fused list must be long.
	depth := limit
	if wk.semantic != nil {
		depth = max(fuseDepth, limit)
	}
	ranked := wk.bm25(x, q, depth, keep)
	if wk.semantic == nil {
		return firstN(wk.phraseFirst(ranked, q, x, keep), limit)
	}
	wk.semantic.poke()
	pages, tasks := map[string]*SearchDoc{}, map[string]*SearchDoc{}
	passes := x.filter(wk, q, keep)
	for id, d := range x.all() {
		if !passes(id, d) {
			continue
		}
		if d.isTask() {
			tasks[d.taskID()] = d
		} else {
			pages[d.Slug] = d
		}
	}
	text := q.RankingText()
	var pageHits []docScore
	says := make(map[string]bool, len(pages))
	for slug, d := range pages {
		says[slug] = d.TaskRefs
	}
	for _, h := range wk.semantic.searchWhere(wk, text, vectorsFor(says), depth) {
		pageHits = append(pageHits, docScore{pages[h.Slug], h.Score})
	}
	tHits := wk.taskHits(text, tasks, depth)
	if pageHits == nil && tHits == nil {
		return firstN(wk.phraseFirst(ranked, q, x, keep), limit)
	}
	return firstN(wk.phraseFirst(wk.hybrid(ranked, firstN(bySimilarity(pageHits, tHits), depth), q, x), q, x, keep), limit)
}

// vectorsFor: which of the semantic index's pages a search over docs looks
// at (chunkScores): those of the docs (says: each page, with whether its
// docs say tasks' titles, TaskRefs), and one whose vectors are of a text
// that says tasks' titles only when its docs say them too. A page's vectors
// may be of an earlier text than its docs' (the semantic index follows the
// pages on its own, after a save): vectors with a task's title in them rank
// a doc that only who sees tasks searches (placeOfDoc), and no other,
// whatever the page says now, so nothing of a task moves what a public
// wiki's visitor finds by meaning either. Asked where the vectors are
// scored, before the best are cut off, so the others are those a wiki
// without that page gives.
func vectorsFor(says map[string]bool) func(slug string, tasks bool) bool {
	return func(slug string, tasks bool) bool {
		docsSay, ok := says[slug]
		return ok && (docsSay || !tasks)
	}
}

// bestSections: for each page in slugs, the section a result should open:
// one whose own text has the query as a phrase, else the best BM25-scored
// section whose own text has a query word, else, for a page found by
// meaning, its most similar section. A page matched only by its title gets
// none (every section would match equally), so its link opens the top of
// the page.
func (wk *Wiki) bestSections(rq *Req, q *textsearch.Query, slugs map[string]bool) map[string]*SearchDoc {
	text := q.RankingText()
	x := wk.chunkIndex(rq)
	ranked := x.searchWhere(text, x.count(), func(d *SearchDoc) bool { return !d.isTask() && slugs[d.Slug] })
	best := map[string]*SearchDoc{}
	own := func(d *SearchDoc) string { // the section's own text
		body, _ := d.body(wk)
		return d.heading(wk) + "\n" + body
	}
	if phrase := q.Phrase(); phrase != "" {
		for _, d := range ranked {
			if best[d.Slug] == nil && strings.Contains(textsearch.Squash(own(d)), phrase) {
				best[d.Slug] = d
			}
		}
	}
	for _, d := range ranked {
		if best[d.Slug] == nil && textsearch.Matches(own(d), text) {
			best[d.Slug] = d
		}
	}
	if wk.semantic != nil && len(best) < len(slugs) {
		rest := map[string]bool{}
		for slug := range slugs {
			if best[slug] == nil {
				rest[slug] = true
			}
		}
		byKey, says := map[string]*SearchDoc{}, map[string]bool{}
		for _, d := range x.all() {
			if !d.isTask() && rest[d.Slug] {
				byKey[d.semKey(wk)], says[d.Slug] = d, d.TaskRefs
			}
		}
		for _, h := range wk.semantic.searchChunksWhere(wk, text, vectorsFor(says), max(len(byKey), 1)) {
			if d := byKey[h.ID]; d != nil && best[d.Slug] == nil {
				best[d.Slug] = d
			}
		}
	}
	return best
}

// hiddenDoc: a search result to leave out for rq (nil: Zonewiki, which sees
// all): another user's private task (canSeeTask), a page hiddenPage hides.
func (wk *Wiki) hiddenDoc(rq *Req, d *SearchDoc) bool {
	if d.isTask() {
		return rq != nil && !wk.canSeeTask(rq.user, d.Task)
	}
	return wk.hiddenPage(rq, d.Slug) || wk.visitorSkips(rq, d.Slug)
}

// docHider: hiddenDoc for the docs of one search, asking about each task
// owner once: who sees a task depends on its place alone (canSeeTask), and
// a group's place asks the settings. Not safe for use by several goroutines.
func (wk *Wiki) docHider(rq *Req) func(*SearchDoc) bool {
	byOwner := map[Owner]bool{} // a task's owner: hidden
	return func(d *SearchDoc) bool {
		if !d.isTask() || rq == nil {
			return wk.hiddenDoc(rq, d)
		}
		hidden, ok := byOwner[d.Task.Owner]
		if !ok {
			hidden = wk.hiddenDoc(rq, d)
			byOwner[d.Task.Owner] = hidden
		}
		return hidden
	}
}

// visitorSkips: search leaves the page slug out for rq, a public wiki's
// visitor: it refers to tasks ([[task:…]]), and search reads such a page
// with the tasks' titles in their place (taskRefsAsTitles), which a match
// or an excerpt would give away to someone who sees no task. The page
// itself they read, its references naming nothing. Its docs are in no index
// a visitor's search reads (placeOfDoc: with the place's tasks), so they
// take no part in a visitor's ranking either; this asks the page as it is
// now, for a result made from a doc of a moment before, and for what
// search's indexes don't answer (Related).
func (wk *Wiki) visitorSkips(rq *Req, slug string) bool {
	return seesNoTask(rq) && wk.pageMetaEntryOf(wk.safePath(slug), slug).taskRefs
}

// seesNoTask: rq is a public wiki's visitor's, who sees no task (nil:
// Zonewiki itself, which sees all).
func seesNoTask(rq *Req) bool { return rq != nil && rq.user.Name == visitor }

// taskStatus: "open", "done" or "won't do".
func taskStatus(t *Task) string {
	switch {
	case t.IsOpen():
		return "open"
	case t.WontDo:
		return "won't do"
	}
	return "done"
}

// resultMeta: the small line under a result's title, telling apart
// results whose titles look alike: a page's folder and last edit, and who
// made it when that is known (by, whoChanged; nil: not), a task's list and
// status ("Tasks · done 2026-05-01").
func (wk *Wiki) resultMeta(d *SearchDoc, names map[string]ListInfo, by func(slug string, mtime time.Time) string) string {
	if d.isTask() {
		status := taskStatus(d.Task)
		if status != "open" {
			status += " " + runePrefix(d.Task.ClosedAt, 10)
		}
		// Whose it is, as on its card and its list: 🔒 the user's own, 👥 a
		// group's (no result shows a task of anyone else's).
		where := "Tasks"
		if l := taskList(d.Task, names); l != "" {
			where += " › " + l
		}
		if icon := placeIcon(wk.ownerPlace(d.Task.Owner)); icon != "" {
			where = icon + " " + where
		}
		return where + " · " + status
	}
	edited := "edited " + wk.lastEdit(d, by)
	dir := ""
	if i := strings.LastIndex(d.Slug, "/"); i >= 0 {
		dir = d.Slug[:i]
	}
	// A user's own private page, or one of a group of theirs (no result
	// shows another's): its sign and whose it is, then the folder inside
	// that place: "👥 dev", "👥 dev/specs", "🔒 Private/notes".
	dir = folderLabel(wk.placeOf(d.Slug), dir)
	if dir != "" {
		return dir + " · " + edited
	}
	return edited
}

// lastEdit: a page result's last change, its day and who made it when by
// knows ("2026-10-02 by anna"), in the browser's results and search_wiki's.
func (wk *Wiki) lastEdit(d *SearchDoc, by func(slug string, mtime time.Time) string) string {
	day := wk.fmtDate(d.Mtime)
	if by != nil {
		if who := by(d.Slug, d.Mtime); who != "" {
			return day + " " + who
		}
	}
	return day
}

const (
	searchLimit      = 15   // results in the search modal (/api/search default)
	searchPageLimit  = 50   // results on the /search page ("All results")
	searchMaxLimit   = 100  //
	notesFilterLimit = 1000 // Notes page's filter lists every match
)

// doSearch: search results for the browser, at most limit. unlinked keeps
// only pages no other page links to (the search modal's "Unlinked only"),
// no tasks; quicknote only notes (Notes page's filter).
func (wk *Wiki) doSearch(rq *Req, raw string, unlinked bool, limit int, quicknote bool) []M {
	results := []M{}
	if strings.TrimSpace(raw) == "" {
		return results
	}
	q := textsearch.ParseQuery(raw)
	text := q.RankingText() // what excerpts mark: the words, without operators
	wk.lastCommitsSoon(rq)  // who changed the pages last, while the search ranks (whoChanged)
	var tests []func(*SearchDoc) bool
	if unlinked {
		linked := map[string]bool{}
		for slug, n := range wk.allBacklinkCounts(rq) {
			if n > 0 {
				linked[slug] = true
			}
		}
		tests = append(tests, func(d *SearchDoc) bool { return !d.isTask() && !linked[d.Slug] })
	}
	if quicknote {
		tests = append(tests, func(d *SearchDoc) bool { return !d.isTask() && wk.inQuicknote(rq.user, d.Slug) })
	}
	if rq.sharing || wk.settings().Users != nil {
		hidden := wk.docHider(rq)
		tests = append(tests, func(d *SearchDoc) bool { return !hidden(d) })
	}
	var keep func(*SearchDoc) bool
	if tests != nil {
		keep = func(d *SearchDoc) bool {
			for _, t := range tests {
				if !t(d) {
					return false
				}
			}
			return true
		}
	}
	docs := wk.rankedDocs(q, wk.searchIndex(rq), keep, limit)
	slugs := map[string]bool{}
	for _, d := range docs {
		if !d.isTask() {
			slugs[d.Slug] = true
		}
	}
	sections := wk.bestSections(rq, q, slugs)
	names := rq.taskLists(wk)
	var by func(string, time.Time) string
	if len(slugs) > 0 {
		by = wk.whoChanged(rq)
	}
	for _, d := range docs {
		var section *SearchDoc
		body, ok := d.body(wk)
		if !ok {
			continue // the page is gone
		}
		excerptOf := body
		if !d.isTask() {
			if section = sections[d.Slug]; section != nil {
				sectionBody, _ := section.body(wk)
				excerptOf = strings.TrimSpace(section.heading(wk) + "\n" + sectionBody)
			}
		}
		r := M{"slug": d.Slug, "title": d.Title, "excerpt": htmlOf(textsearch.Excerpt(excerptOf, text)),
			"meta": wk.resultMeta(d, names, by)}
		if d.isTask() {
			r["type"], r["task_id"], r["status"] = "task", d.taskID(), d.taskStatus()
			if d.taskYear(wk) != "" {
				r["year"] = d.taskYear(wk)
			}
			tab := "open"
			if d.taskStatus() == "done" {
				tab = "closed"
			}
			list := taskList(d.Task, names)
			if list != "" {
				r["list"] = list
			}
			r["href"] = taskHref(d.taskID(), tab, list, d.taskYear(wk))
		} else {
			href := pathURL("page", d.Slug)
			// The page highlights what matched (js/search.js); before the #anchor.
			if words := textsearch.MatchedWords(body, text, 10); len(words) > 0 {
				hl := make([]string, len(words))
				for i, w := range words {
					hl[i] = "hl=" + url.QueryEscape(w)
				}
				href += "?" + strings.Join(hl, "&")
			}
			if section != nil {
				href += section.anchor(wk)
			}
			r["href"] = href
		}
		results = append(results, r)
	}
	return results
}

// The section index: like the page search, but over sections rather than
// pages, with their full text. An LLM needs the passages, and the best
// ones may share a page; the browser search takes a result's section from
// it too.

// sectionAnchorOf: "#<id>" of a section's heading as the rendered page has
// it, or "" when there is none: no heading, or one deeper than h3, which
// carries no id.
func sectionAnchorOf(heading string, level int) string {
	if heading == "" || level > 3 {
		return ""
	}
	return "#" + sectionAnchor(heading)
}

// searchSections: a page's sections as the section index has them
// (chunkSections of semanticText), at least one.
func (wk *Wiki) searchSections(slug, content string) []chunkSection {
	_, body := wk.semanticText(content, slug)
	sections := wk.chunkSections(body, maxChunkChars)
	if len(sections) == 0 {
		sections = []chunkSection{{}}
	}
	return sections
}

// pageChunks: a page's sections (searchSections) as BM25 documents. Their
// text and tokens, and their headings, paths, anchors and semantic keys, are
// read from the file again when asked for (section): a doc holds only
// what all of its page's share and which section it is.
func (wk *Wiki) pageChunks(slug, path, content string, mtime time.Time) []*SearchDoc {
	// Clones, as in pageSearchDoc: the title and tags are pieces of content,
	// and would keep the whole file in memory for as long as the sections
	// live.
	title, _ := wk.semanticText(content, slug)
	title = strings.Clone(title)
	tags := mdtext.PageTags(content)
	for i, tag := range tags {
		tags[i] = strings.Clone(tag)
	}
	file := &pageFile{slug: slug, path: path, mtime: mtime}
	// Every section of a page with [[task:…]] is one that may say a task's
	// title, as the page's own doc is (placeOfDoc).
	taskRefs := taskRefRE.MatchString(content)
	var chunks []*SearchDoc
	for i, s := range wk.searchSections(slug, content) {
		chunks = append(chunks, &SearchDoc{Slug: slug, Title: title, Section: true, Tags: tags, Mtime: mtime, TaskRefs: taskRefs,
			key: docKey("section", slug, title, s.Heading, s.Body), file: file, nth: int32(i)})
	}
	return chunks
}

// chunkIndex: BM25 over page sections and tasks (a task is one
// result, like a section), as the browser search ranks pages and tasks
// together.
func (wk *Wiki) chunkIndex(rq *Req) *docIndex {
	return wk.chunkIndexCache.get(wk, rq, wk.chunkDocs(rq))
}

// chunkDocs: the docs the section index is over: every page's sections and
// every task. A page's sections are stale when its own doc is
// (pageSearchDocs, freshDoc): those of a page with [[task:…]] say the tasks'
// titles too, so they are made anew when the tasks change, from the read
// that makes the page's doc anew.
func (wk *Wiki) chunkDocs(rq *Req) []*SearchDoc {
	wk.seedChunkDocs()
	tasksKey := rq.tasksKey(wk)
	var pages []pageMade[*SearchDoc]
	var docs []*SearchDoc
	for _, chunks := range perPage(wk, &wk.chunkDocCache, rq.pageStats(wk), func(slug, path, content string, mtime time.Time) []*SearchDoc {
		pages = append(pages, pageMade[*SearchDoc]{slug, mtime, wk.pageSearchDoc(slug, path, content, mtime)})
		return wk.pageChunks(slug, path, content, mtime)
	}, tasksKey, freshChunks(tasksKey)) {
		docs = append(docs, chunks...)
	}
	wk.searchDocCache.take(pages, tasksKey, freshDoc(tasksKey))
	return append(docs, wk.taskSearchDocs()...)
}

// inFolder: slug is the page folder or below it (case ignored).
func inFolder(slug, folder string) bool {
	if folder == "" {
		return true
	}
	slug, folder = strings.ToLower(slug), strings.ToLower(folder)
	return slug == folder || strings.HasPrefix(slug, folder+"/")
}

// retrieve: the sections and tasks most relevant to the query, best first.
// The query syntax applies. With under, only sections of pages in that
// folder, with quicknote only of notes; either way no tasks. Only
// pages rq may see (nil: Zonewiki itself, which sees all).
func (wk *Wiki) retrieve(rq *Req, raw string, limit int, under string, quicknote bool) []*SearchDoc {
	q := textsearch.ParseQuery(raw)
	if strings.TrimSpace(q.RankingText()) == "" {
		return nil
	}
	x := wk.chunkIndex(rq)
	pagesOnly := under != "" || quicknote
	pageOK := func(slug string) bool {
		return inFolder(slug, under) && (!quicknote || wk.inQuicknote(rq.who(), slug)) && !wk.hiddenPage(rq, slug) && !wk.visitorSkips(rq, slug)
	}
	hidden := wk.docHider(rq)
	var keep func(*SearchDoc) bool
	if pagesOnly || rq != nil && wk.settings().Users != nil {
		keep = func(d *SearchDoc) bool {
			return d.isTask() && !pagesOnly && !hidden(d) || !d.isTask() && pageOK(d.Slug)
		}
	}
	ranked := wk.bm25(x, q, fuseDepth, keep)
	if wk.semantic != nil {
		wk.semantic.poke()
		text := q.RankingText()
		bySlug, says, tasks := map[string][]*SearchDoc{}, map[string]bool{}, map[string]*SearchDoc{}
		passes := x.filter(wk, q, nil)
		for id, d := range x.all() {
			switch {
			case !passes(id, d):
			case !d.isTask() && pageOK(d.Slug):
				bySlug[d.Slug], says[d.Slug] = append(bySlug[d.Slug], d), d.TaskRefs
			case d.isTask() && !pagesOnly && !hidden(d):
				tasks[d.taskID()] = d
			}
		}
		// A hit names its section by its key, which a doc works out from
		// its page (semKey): only for the pages hit.
		var hits, tHits []docScore
		keyed := map[string]map[string]*SearchDoc{}
		for _, h := range wk.semantic.searchChunksWhere(wk, text, vectorsFor(says), fuseDepth) {
			byKey := keyed[h.Slug]
			if byKey == nil {
				byKey = map[string]*SearchDoc{}
				for _, d := range bySlug[h.Slug] {
					byKey[d.semKey(wk)] = d
				}
				keyed[h.Slug] = byKey
			}
			if d := byKey[h.ID]; d != nil {
				hits = append(hits, docScore{d, h.Score})
			}
		}
		if !pagesOnly {
			tHits = wk.taskHits(text, tasks, fuseDepth)
		}
		if hits != nil || tHits != nil {
			ranked = wk.hybrid(ranked, firstN(bySimilarity(hits, tHits), fuseDepth), q, x)
		}
	}
	return firstN(capPerPage(wk.phraseFirst(ranked, q, x, keep), sectionsPerPage), limit)
}

// search_wiki's queries, one JSON line each (query-log in the settings file), for turning
// into questions for zonewiki eval (eval.go). In .zone/, so never in git.
// Past queryLogMax bytes the log moves to queries.1.jsonl (the one before
// is dropped), so it can't grow without end.
var queryLogMax int64 = 1_000_000

func (wk *Wiki) queryLogPath() string { return wk.statePath("queries.jsonl") }

// resultTarget: a result as the eval's questions name it, slug#anchor or
// task:<id>.
func (wk *Wiki) resultTarget(d *SearchDoc) string {
	if d.isTask() {
		return "task:" + d.taskID()
	}
	return d.Slug + d.anchor(wk)
}

// queryLogEntry: a line of the query log.
type queryLogEntry struct {
	At      string   `json:"at"`
	Q       string   `json:"q"`
	Under   string   `json:"under,omitempty"`
	Results []string `json:"results"`
}

// logQuery appends a search_wiki query and what it found to the query log.
func (wk *Wiki) logQuery(raw, under string, hits []*SearchDoc) {
	if !wk.settings().QueryLog {
		return
	}
	targets := make([]string, len(hits))
	for i, d := range hits {
		targets[i] = wk.resultTarget(d)
	}
	entry := queryLogEntry{At: wk.now().Format("2006-01-02T15:04:05"), Q: raw, Under: under, Results: targets}
	path := wk.queryLogPath()
	wk.queryLogMu.Lock()
	defer wk.queryLogMu.Unlock()
	err := os.MkdirAll(filepath.Dir(path), 0o777)
	if err == nil {
		if st, e := os.Stat(path); e == nil && st.Size() > queryLogMax {
			err = os.Rename(path, filepath.Join(filepath.Dir(path), "queries.1.jsonl"))
		}
	}
	var f *os.File
	if err == nil {
		// Owner-only: every user's queries, and what of theirs they found.
		f, err = os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	}
	if err == nil {
		if err = f.Chmod(0o600); err == nil { // a log from before
			_, err = f.WriteString(jsonobj.Text(entry) + "\n")
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "[queries] could not write %s: %v\n", path, err)
	}
}

// relatedSection: the "Related" section, the pages most similar in
// meaning (semantic search only). Pages already linked either way are left
// out; the point is connections you haven't written down.
func (wk *Wiki) relatedSection(rq *Req, slug, path string, backlinks []PageRef) *linkSection {
	// A page with [[task:…]] has its tasks' titles in its vector
	// (semanticText): to a visitor, who sees no task, it is related to
	// nothing and nothing to it (visitorSkips), or what is next to what would
	// tell of a title.
	if wk.semantic == nil || wk.visitorSkips(rq, slug) {
		return nil
	}
	wk.semantic.poke()
	// And a page's vector may be of an earlier text than the page's now, so
	// the vectors are asked too: none of a text that says tasks' titles is
	// compared for a visitor, whatever the page says now.
	plain := seesNoTask(rq)
	files := map[string]string{}
	known := map[string]bool{}
	for _, p := range wk.iterPages() {
		if !wk.hiddenPage(rq, p.Slug) && !wk.visitorSkips(rq, p.Slug) { // before the top five, so they are five the user may see
			files[p.Slug], known[p.Slug] = p.Path, true
		}
	}
	_, exclude := wk.pageMeta(path, slug)
	exclude = maps.Clone(exclude)
	for _, b := range backlinks {
		exclude[b.Slug] = true
	}
	var related []PageRef
	for _, r := range wk.semantic.relatedWhere(slug, func(other string, tasks bool) bool { return known[other] && !(plain && tasks) }, exclude, 5) {
		title, _ := wk.pageMeta(files[r.ID], r.ID)
		related = append(related, PageRef{Slug: r.ID, Title: title})
	}
	if related == nil {
		return nil
	}
	return &linkSection{ID: "related", Heading: "Related", Links: pageLinks(related)}
}

// bySimilarity: one semantic ranking from several (doc, similarity) lists,
// page sections and tasks: all come from the same model, so their cosine
// similarities compare directly.
func bySimilarity(hitLists ...[]docScore) []docScore {
	var all []docScore
	for _, hits := range hitLists {
		all = append(all, hits...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].score > all[j].score })
	return all
}

type docScore struct {
	doc   *SearchDoc
	score float64
}

// taskHits: the semantic index's tasks among those given, as docs.
func (wk *Wiki) taskHits(q string, tasks map[string]*SearchDoc, limit int) []docScore {
	var hits []docScore
	for _, h := range wk.semantic.searchTasks(q, keySet(tasks), limit) {
		hits = append(hits, docScore{tasks[h.ID], h.Score})
	}
	return hits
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

// metaVersion: changes when docMeta does, so an older file's metas are
// read as none (the docs are made from the pages then).
const metaVersion = 1

// docMeta: what makes a page's or section's doc again without reading its
// file (docFromMeta), kept with it in the index file; nil for a task, whose
// doc comes from the tasks' files anyway.
func docMeta(d *SearchDoc) []byte {
	if d.file == nil {
		return nil
	}
	b := []byte{metaVersion, 0}
	if d.Section {
		b[1] |= 1
	}
	if d.TaskRefs {
		b[1] |= 2
	}
	b = binary.AppendUvarint(b, uint64(d.nth))
	b = binary.AppendVarint(b, d.Mtime.UnixNano())
	b = binary.AppendUvarint(b, uint64(len(d.Tags)))
	for _, s := range append([]string{d.Slug, d.Title}, d.Tags...) {
		b = binary.AppendUvarint(b, uint64(len(s)))
		b = append(b, s...)
	}
	return b
}

// docFromMeta: the doc docMeta describes, with the key the file has for
// it; false for a meta that isn't one (a task's, another version's, cut).
func (wk *Wiki) docFromMeta(b []byte, key textsearch.DocKey) (*SearchDoc, bool) {
	if len(b) < 2 || b[0] != metaVersion {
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
	strs := make([]string, 2+ntags)
	for i := range strs {
		l, ok := num()
		if !ok || l > uint64(len(b)) {
			return nil, false
		}
		strs[i], b = string(b[:l]), b[l:]
	}
	d := &SearchDoc{Slug: strs[0], Title: strs[1], Mtime: time.Unix(0, mtime), Section: flags&1 != 0,
		TaskRefs: flags&2 != 0, nth: int32(nth), key: key}
	if ntags > 0 {
		d.Tags = strs[2:]
	}
	d.file = &pageFile{slug: d.Slug, path: filepath.Join(wk.cfg.Data, filepath.FromSlash(d.Slug)+".md"), mtime: d.Mtime}
	return d, true
}

// seedPageDocs: at a start, the page docs from the pages index's file
// instead of from the pages, for each page it names (perPage keeps them
// while the page's mtime is the one they were made at), so the first search
// reads no page that hasn't changed since. A page with [[task:…]] isn't
// taken from the file: its doc depends on the tasks too (that it has one is
// kept, for its sections: seededPages), and so do its sections, which the
// read for its doc makes with it (pageSearchDocs).
func (wk *Wiki) seedPageDocs() {
	wk.searchDocCache.mu.Lock()
	defer wk.searchDocCache.mu.Unlock()
	if wk.searchDocCache.m != nil {
		return
	}
	wk.searchDocCache.m, wk.searchDocCache.seeded = map[string]*pageCached[*SearchDoc]{}, map[string]seededPage{}
	for _, ix := range wk.searchIndexCache.startFiles(wk) {
		for id, key := range ix.Keys() {
			meta, _ := ix.Meta(id)
			d, ok := wk.docFromMeta(meta, key)
			if !ok || d.Section || key == (textsearch.DocKey{}) {
				continue
			}
			wk.searchDocCache.seeded[d.Slug] = seededPage{d.Mtime, d.TaskRefs}
			if !d.TaskRefs {
				wk.searchDocCache.m[d.Slug] = &pageCached[*SearchDoc]{d.Mtime, d, ""}
			}
		}
	}
}

// seededPages: the pages a start found in the pages' index files, each
// with its mtime there and whether it had [[task:…]].
func (wk *Wiki) seededPages() map[string]seededPage {
	wk.seedPageDocs()
	wk.searchDocCache.mu.Lock()
	defer wk.searchDocCache.mu.Unlock()
	return maps.Clone(wk.searchDocCache.seeded)
}

// seedChunkDocs: seedPageDocs for the sections index: each page's sections,
// one after the other in the file, become its docs, sharing its file, title
// and tags as pageChunks' do. Whether they are a page's with [[task:…]]
// (which says whose index they are in, placeOfDoc) is what the pages' file
// says of the page as it was at that mtime (seededPages), not the sections'
// own file, which didn't always say; sections of a page the pages' files
// don't have so are made from the page. Those of a page with [[task:…]] are
// stale from the start, as nothing says the tasks are as they were
// (freshChunks): the page is read once, for its doc and for them.
func (wk *Wiki) seedChunkDocs() {
	wk.chunkDocCache.mu.Lock()
	defer wk.chunkDocCache.mu.Unlock()
	if wk.chunkDocCache.m != nil {
		return
	}
	wk.chunkDocCache.m = map[string]*pageCached[[]*SearchDoc]{}
	pages := wk.seededPages()
	var page []*SearchDoc
	whole := true
	flush := func() {
		if len(page) > 0 && whole {
			if p, ok := pages[page[0].Slug]; ok && p.mtime.Equal(page[0].Mtime) {
				for _, d := range page {
					d.TaskRefs = p.taskRefs
				}
				wk.chunkDocCache.m[page[0].Slug] = &pageCached[[]*SearchDoc]{page[0].Mtime, page, ""}
			}
		}
		page, whole = nil, true
	}
	for _, ix := range wk.chunkIndexCache.startFiles(wk) {
		for id, key := range ix.Keys() {
			meta, _ := ix.Meta(id)
			d, ok := wk.docFromMeta(meta, key)
			if !ok || !d.Section {
				flush()
				continue
			}
			if len(page) > 0 && d.Slug != page[0].Slug {
				flush()
			}
			if int(d.nth) != len(page) || key == (textsearch.DocKey{}) {
				whole = false
			}
			if len(page) > 0 { // what a page's sections share, once
				first := page[0]
				if !d.Mtime.Equal(first.Mtime) {
					whole = false
				}
				d.Slug, d.Title, d.Tags, d.file = first.Slug, first.Title, first.Tags, first.file
			}
			page = append(page, d)
		}
		flush()
	}
}
