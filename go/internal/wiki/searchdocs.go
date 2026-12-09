// What search indexes (docs/spec/search.md): a page, a page's section or a
// task as a doc (SearchDoc), its texts read again from its file when they
// are asked for (DocTexts), and the docs kept per page until its file
// changes (PageCache) and per task file (TaskSearchDocs, an archive's saved
// beside the index), or made at a start from what the index files keep of
// them (DocMeta, seedPageDocs). A doc is the same whoever searches. The
// index of each place's docs is in searchindex.go; what a search calls is
// in retrieval.go, how its rankings become one list in searchrank.go.

package wiki

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unique"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/render"
	"zonewiki/internal/semantic"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

// SearchDoc is a page, a page's section or a task as BM25 indexes it. A
// page's or section's text isn't kept, nor its tokens, nor what a section
// shows (its heading, path, anchor, semantic key): a big wiki has hundreds
// of thousands of sections, and they were most of its memory. They are read
// from its file again when asked for (Body, IndexTokens, section), which a search
// does only for the docs it shows.
type SearchDoc struct {
	Slug, Title string          // the page's slug (the tasks folder's for a task), and the title a hit shows
	Mtime       time.Time       // a page's or section's file
	Tags        []string        // for #tag queries
	Tokens      func() []string // a task's tokens (and a test doc's); a page's and a section's come from its file (IndexTokens)
	TaskRefs    bool            // a page with [[task:…]], or a section of one, indexed with the task app's titles
	Section     bool            // a section (the section index)
	Nth         int32           // a section: which of its page's sections it is
	File        *DocFile        // a page's or section's file

	// A task: its record (Task: the task without what is long, its
	// description, comments and history; taskRecord), which is what a search
	// filters and sorts by and what a result shows, and what its doc adds
	// (tk). The whole task is read from its file when it is asked for
	// (fullTask): for a hit's text, its tokens when it is indexed, an
	// assistant's answer. So a wiki's closed tasks of years are a few
	// hundred bytes each in memory, as a page's sections are, not the tasks.
	Task *access.Task
	Tk   *taskDocInfo // what a task's doc holds beside its record: its file, its last activity, its text's hash

	Key textsearch.DocKey // what its tokens are made from, hashed (DocKey)
}

// taskDocInfo: what a task's doc holds beside its record: the task file it
// is in (path), its last activity (dates), and the hash of its searchable
// text (sem: what the semantic index knows its vector by). Its status and
// its archive's year follow from the record (TaskStatus, TaskYear).
type taskDocInfo struct{ path, edited, sem string }

// TaskStatus: a task doc's status as search answers it: "open" or "done".
func (d *SearchDoc) TaskStatus() string {
	if d.Task.IsOpen() {
		return "open"
	}
	return "done"
}

// TaskYear: the year of a closed task's archive when it is an earlier one,
// else "".
func (d *SearchDoc) TaskYear(wk *Wiki) string {
	if d.Task.IsOpen() {
		return ""
	}
	return wk.TaskFiles.PastYear(d.Task)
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
func taskRecord(t *access.Task, owner access.Owner) *access.Task {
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
func taskSearchText(t *access.Task) string {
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
func (d *SearchDoc) fullTask() *access.Task {
	if d.Tk == nil || d.Task == nil {
		return nil
	}
	return taskfiles.TaskIn(d.Tk.path, d.Task.ID, d.Task.Owner)
}

// WholeTask: fullTask, or the record when its file no longer holds it.
func (d *SearchDoc) WholeTask() *access.Task {
	if t := d.fullTask(); t != nil {
		return t
	}
	return d.Task
}

// TaskText: a task doc's searchable text, from its file.
func (d *SearchDoc) TaskText() (string, bool) {
	t := d.fullTask()
	if t == nil {
		return "", false
	}
	return taskSearchText(t), true
}

// IsTask: the doc is a task's, not a page's or a section's.
func (d *SearchDoc) IsTask() bool { return d.Task != nil }

// TaskID: a task's id, "" for a page or section.
func (d *SearchDoc) TaskID() string {
	if d.Task == nil {
		return ""
	}
	return d.Task.ID
}

// IndexTokens: what BM25 indexes the doc by: a page's or section's from its file
// (indexed), a task's from its text.
func (d *SearchDoc) IndexTokens(wk *Wiki) []string {
	if d.Tokens != nil {
		return d.Tokens()
	}
	if d.Tk != nil {
		// A task's: from its text, read from its file, the title weighted.
		text, _ := d.TaskText()
		return slices.Concat(textsearch.Tokenize(text), repeatTokens(mdtext.PlainTaskTitle(d.Task.Title), textsearch.TitleWeight))
	}
	if d.File != nil {
		toks, _, _ := d.Indexed(wk)
		return toks
	}
	return nil
}

// Body: a page's text as search sees it, a section's own text, a task's
// text. False when the page is gone; a page changed since the doc was made
// gives its text now (the next search makes its doc anew).
func (d *SearchDoc) Body(wk *Wiki) (string, bool) {
	body, _, ok := d.bodyNow(wk)
	return body, ok
}

// read: the texts of a page's or section's file as it is now (DocTexts),
// when it is still a file for the index the doc is in. What a doc is
// indexed and shown with is read here, after the doc was made, and the file
// may have been saved in between; the text read says a task's title only
// where the file read has a [[task:…]] (taskRefsAsTitles), and the doc is
// with the docs that say tasks' titles only if the file it was made from
// had one (TaskRefs, PlaceOfDoc). So the read tells whether its file has
// one, and a doc that says otherwise gets nothing of it: no text, token,
// heading or excerpt of a page that now refers to a task is given under a
// doc that the index without the tasks holds, whenever the save came and
// whatever the file's time says. The page's docs are then made anew by the
// next search (stale), which puts them where they belong.
func (d *SearchDoc) read(wk *Wiki) (fileTexts, bool) {
	t, ok := wk.DocTexts.of(wk, d.File, d.Section)
	if ok && t.taskRefs != d.TaskRefs {
		d.File.stale.Store(true)
		return fileTexts{}, false
	}
	return t, ok
}

// bodyNow: body, and whether it is still what the doc was made from (false:
// the file changed since).
func (d *SearchDoc) bodyNow(wk *Wiki) (body string, same, ok bool) {
	if d.File == nil {
		if d.Tk != nil {
			text, ok := d.TaskText()
			return text, true, ok
		}
		return "", true, true
	}
	t, ok := d.read(wk)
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
func (d *SearchDoc) section(wk *Wiki) semantic.ChunkSection {
	if !d.Section || d.File == nil {
		return semantic.ChunkSection{}
	}
	t, ok := d.read(wk)
	if !ok || int(d.Nth) >= len(t.secs) {
		return semantic.ChunkSection{}
	}
	return t.secs[d.Nth]
}

// Heading, path, anchor: a section's heading, its path of headings, the
// #anchor it opens at (SectionAnchorOf); "" for a page or task.
func (d *SearchDoc) Heading(wk *Wiki) string { return d.section(wk).Heading }

// Path: a section's path of headings, as Heading says.
func (d *SearchDoc) Path(wk *Wiki) string { return d.section(wk).Path }

// Anchor: the #anchor a section opens at, as Heading says.
func (d *SearchDoc) Anchor(wk *Wiki) string {
	if !d.Section {
		return ""
	}
	s := d.section(wk)
	return SectionAnchorOf(s.Heading, s.Level)
}

// SemKey: a section's key in the semantic index, the hash its vector has
// (semantic.ChunkKey).
func (d *SearchDoc) SemKey(wk *Wiki) string {
	s := d.section(wk)
	return semantic.ChunkKey(d.Title, semantic.ChunkText(s.Path, s.Body))
}

// Text: the searchable text.
func (d *SearchDoc) Text(wk *Wiki) string {
	body, _ := d.Body(wk)
	if d.Section {
		return d.Title + "\n" + d.Heading(wk) + "\n" + body
	}
	return body
}

// Indexed: a page's or section's tokens and its searchable text squashed,
// from its file, folded once for both (Squash and fold work rune by rune,
// so a section's text squashed is its title's and its own, one after the
// other). same: false when its file changed since the doc was made, so they
// are no longer what its key says.
func (d *SearchDoc) Indexed(wk *Wiki) (toks []string, squashed string, same bool) {
	body, same, _ := d.bodyNow(wk)
	own := body
	if d.Section {
		own = d.Heading(wk) + "\n" + body
	}
	toks, squashed = textsearch.TokensAndSquash(own)
	if title := textsearch.Squash(d.Title); d.Section && title != "" {
		squashed = strings.TrimSuffix(title+" "+squashed, " ")
	}
	return slices.Concat(toks, repeatTokens(d.Title, textsearch.TitleWeight), textsearch.Tokenize(d.Slug)), squashed, same
}

// squashed: the searchable text squashed, for phrases.
func (d *SearchDoc) squashed(wk *Wiki) string { return wk.DocTexts.squashed(wk, d) }

// Date: the day for the date filters, a page's (or section's) last edit, a
// task's last activity.
func (d *SearchDoc) Date(wk *Wiki) string {
	if d.IsTask() {
		return d.Tk.edited
	}
	return wk.FmtDate(d.Mtime)
}

// HasPhrase: the squashed text has the phrase.
func (d *SearchDoc) HasPhrase(wk *Wiki, phrase string) bool {
	return strings.Contains(d.squashed(wk), phrase)
}

// DocFile: the file a page's docs were made from, which their texts are
// read from again; the page doc has one, and its sections share another.
// mtime: the file's when the docs were made. stale: the file was read since
// and is no longer one for the index its docs are in (SearchDoc.read), so
// they are made anew whatever its mtime says (two saves within one tick of
// the file system's clock leave it the same).
type DocFile struct {
	slug, Path string
	mtime      time.Time
	stale      atomic.Bool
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
type TextCache struct {
	mu       sync.Mutex
	files    map[*DocFile]fileTexts
	squashes map[*SearchDoc]string
	bytes    int
}

// fileTexts: a page doc's text, or each of its sections' (nil: the file
// can't be read); same: the file still had the mtime its docs were made at;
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
func (c *TextCache) of(wk *Wiki, f *DocFile, sections bool) (fileTexts, bool) {
	c.mu.Lock()
	t, ok := c.files[f]
	c.mu.Unlock()
	if ok {
		return t, t.texts != nil
	}
	wk.PageReads.Add(1)
	content, err := pagefiles.ReadText(f.Path)
	if err == nil {
		// Its mtime after the read: if it's the docs', so is what was read.
		st, err := os.Stat(f.Path)
		t.same = err == nil && st.ModTime().Equal(f.mtime)
		content = strings.ToValidUTF8(content, "�")
		t.taskRefs = tasksyntax.TaskRefRE.MatchString(content)
		if sections {
			t.secs = wk.searchSections(f.slug, content)
			for _, s := range t.secs {
				t.texts = append(t.texts, s.Body)
			}
		} else {
			t.texts = []string{wk.SearchText(f.slug, content)}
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

func (c *TextCache) squashed(wk *Wiki, d *SearchDoc) string {
	c.mu.Lock()
	sq, ok := c.squashes[d]
	c.mu.Unlock()
	if ok {
		return sq
	}
	sq = textsearch.Squash(d.Text(wk))
	c.mu.Lock()
	c.keep(len(sq))
	c.squashes[d] = sq
	c.mu.Unlock()
	return sq
}

// taskRefsAsTitles: the text of the page slug with each [[task:…]]
// replaced by its task's title, what the reader sees there and what search
// should match; only tasks everyone who finds the page sees
// (tasksEveryReaderSees: a private page's owner's own, a page of the main
// space or the wiki's guide the main space's while every reader is in it),
// so the index can't carry a task's title to a reader that doesn't see it.
// Not by way of another space: a connection of the owner's may be given
// their private pages, or one space, and not the space of a task's list
// (Asker.OnlySpaces), and the text is made once for all its readers, and
// kept while the task files and the spaces' files are the same
// (tasksMtimes), whoever joins or leaves a space meanwhile.
func (wk *Wiki) taskRefsAsTitles(slug, content string) string {
	ms := tasksyntax.TaskRefRE.FindAllStringSubmatch(content, -1)
	if ms == nil {
		return content
	}
	refs := make([]string, len(ms))
	for i, m := range ms {
		refs[i] = strings.ToLower(m[1])
	}
	tasks := wk.tasksEveryReaderSees(wk.PlaceOf(slug), refs)
	return tasksyntax.TaskRefRE.ReplaceAllStringFunc(content, func(s string) string {
		if t := tasks[strings.ToLower(tasksyntax.TaskRefRE.FindStringSubmatch(s)[1])]; t != nil {
			return mdtext.PlainTaskTitle(t.Title)
		}
		return ""
	})
}

// indexKeyVersion: changes when what a doc's tokens are made of, or how
// they are made (textsearch.Tokenize), changes, so that no index file on disk
// is taken for docs it no longer fits.
const indexKeyVersion = "1"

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

// PageCache keeps a value per page until its file changes (by mtime, so
// edits made outside the app count), or until fresh says it is stale.
type PageCache[T any] struct {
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

// PerPage: build(slug, content, mtime) for every page of pages (listed with
// their mtimes, rq.PageStats), from the cache where it is fresh. Entries of
// pages that are gone are dropped. One bad file must not fail every search:
// a page deleted meanwhile is skipped, one that isn't UTF-8 is read with
// stand-ins for the undecodable bytes.
func PerPage[T any](wk *Wiki, c *PageCache[T], pages []pagefiles.PageStat, build func(slug, path, content string, mtime time.Time) T,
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
			wk.PageReads.Add(1)
			content, err := pagefiles.ReadText(p.Path)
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
// (PageCache.take): the file's mtime as it was listed, and the value.
type pageMade[T any] struct {
	slug  string
	mtime time.Time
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

// SearchText: a page's text as search sees it: [[task:…]] as the tasks'
// titles, without link targets.
func (wk *Wiki) SearchText(slug, content string) string {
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
	return &SearchDoc{Slug: slug, Title: title, Mtime: mtime, TaskRefs: tasksyntax.TaskRefRE.MatchString(content),
		Tags: tags, File: &DocFile{slug: slug, Path: path, mtime: mtime}, Key: DocKey("page", slug, title, wk.SearchText(slug, content))}
}

// PageSearchDocs: every page as a BM25 document. A page with [[task:…]] is
// indexed with the task app's titles, so it is stale when the tasks changes too,
// and so is a page whose file was read as another than its doc says (stale).
// A page read for its doc gives its sections from the same read (ChunkDocs
// takes them), as one read for its sections gives its doc: a page's doc and
// its sections are stale together, and neither costs a read of its own.
func (wk *Wiki) PageSearchDocs(rq *Req) []*SearchDoc {
	wk.seedChunkDocs() // the pages' docs too (seededPages); before the sections' cache takes any
	tasksKey := rq.tasksKey(wk)
	var sections []pageMade[[]*SearchDoc]
	docs := PerPage(wk, &wk.SearchDocCache, rq.PageStats(wk), func(slug, path, content string, mtime time.Time) *SearchDoc {
		sections = append(sections, pageMade[[]*SearchDoc]{slug, mtime, wk.PageChunks(slug, path, content, mtime)})
		return wk.pageSearchDoc(slug, path, content, mtime)
	}, tasksKey, freshDoc(tasksKey))
	wk.ChunkDocCache.take(sections, tasksKey, freshChunks(tasksKey))
	return docs
}

// freshDoc: a page's doc is still the one to search while the tasks are as
// they were when it was made (tasksKey: tasksMtimes), for a page with
// [[task:…]], and while its file wasn't read as another than it says.
func freshDoc(tasksKey string) func(*SearchDoc, string) bool {
	return func(d *SearchDoc, key string) bool { return !d.File.stale.Load() && (!d.TaskRefs || key == tasksKey) }
}

// freshChunks: freshDoc for a page's sections, which say the tasks' titles
// as its doc does (a page has a section at least).
func freshChunks(tasksKey string) func([]*SearchDoc, string) bool {
	fresh := freshDoc(tasksKey)
	return func(chunks []*SearchDoc, key string) bool { return fresh(chunks[0], key) }
}

// tasksKey: tasksMtimes as a search's page docs and their sections are held
// to it (freshDoc), asked once per request (rq nil: now), as the pages are
// listed once (PageStats): the page index and the section index of one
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
// included, and the spaces' files as read (spaceBook.key: which tasks
// every reader of a page sees goes by the lists, tasksEveryReaderSees): a
// cache key.
func (wk *Wiki) tasksMtimes() string {
	var b strings.Builder
	for _, f := range wk.TaskFiles.Files(wk.TaskFiles.EveryOwner()) {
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
	for _, o := range wk.TaskFiles.EveryOwner() {
		every = append(every, taskfiles.Place{Owner: o, Every: true})
	}
	spaces := ""
	if s := wk.Settings(); s != nil {
		spaces = s.Spaces().Key()
	}
	return b.String() + wk.TaskFiles.Word(taskfiles.Everyone, every) + "\x00" + spaces
}

// taskDocFile: the docs of one task file, as it was when they were made
// (stamp: its time and size).
type taskDocFile struct {
	stamp string
	docs  []*SearchDoc
}

// TaskSearchDocs: every task as a BM25 document, the title weighted; every
// owner's (searches keep those their user sees: CanSeeTask). Kept file by
// file: when a task file changes, that file's docs are made anew (from what
// the store has parsed, without a copy of the tasks: taskfiles.Look), and
// every other file's stay, unread. An archive's docs are also kept in Zonewiki's
// folder (archiveDocs), so a start doesn't read the wiki's closed tasks of
// years to know them.
func (wk *Wiki) TaskSearchDocs() []*SearchDoc {
	key := wk.tasksMtimes()
	wk.TaskDocs.Mu.Lock()
	defer wk.TaskDocs.Mu.Unlock()
	if wk.TaskDocs.Done && wk.TaskDocs.key == key {
		return wk.TaskDocs.Docs
	}
	// A task that didn't change keeps its doc, so the index can tell what
	// did (the pointers are what it compares).
	previous := map[string]*SearchDoc{}
	for _, d := range wk.TaskDocs.Docs {
		previous[d.Task.ID] = d
	}
	files := map[string]*taskDocFile{}
	var open, closed, archived []*SearchDoc
	for _, f := range wk.TaskFiles.Files(wk.TaskFiles.EveryOwner()) {
		st, err := os.Stat(f.Path)
		if err != nil {
			wk.forgetArchiveDocs(f.Path)
			continue
		}
		stamp := fmt.Sprintf("%d-%d", st.ModTime().UnixNano(), st.Size())
		kept := wk.TaskDocs.Files[f.Path]
		if kept == nil || kept.stamp != stamp {
			kept = &taskDocFile{stamp: stamp}
			archive := taskfiles.IsArchive(f.Path)
			if docs, ok := wk.archiveDocs(f.Path, f.Owner, stamp); archive && ok {
				kept.docs = docs
			} else {
				taskfiles.Look(f.Path, f.Owner, func(t *access.Task) { kept.docs = append(kept.docs, taskDoc(t, f.Path, f.Owner)) })
				if archive {
					wk.SaveArchiveDocs(f.Path, stamp, kept.docs)
				}
			}
			for i, d := range kept.docs {
				if old := previous[d.Task.ID]; old != nil && old.Key == d.Key && *old.Tk == *d.Tk && reflect.DeepEqual(old.Task, d.Task) {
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
	wk.TaskDocs.key, wk.TaskDocs.Docs, wk.TaskDocs.Files, wk.TaskDocs.Done = key, docs, files, true
	return docs
}

// ownerRank: the shared tasks before a group's and a user's own, as the
// store reads them (Store.Owners).
func ownerRank(owner access.Owner) int {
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
func taskDoc(t *access.Task, path string, owner access.Owner) *SearchDoc {
	text := taskSearchText(t)
	return newTaskDoc(taskRecord(t, owner), &taskDocInfo{path: path, edited: LastActivity(t), sem: semantic.SHA1Hex(text)},
		DocKey("task", t.ID, mdtext.PlainTaskTitle(t.Title), text))
}

// newTaskDoc: the doc of a task's record, with what was read from the task
// (info) and its key; its status and year follow from the record.
func newTaskDoc(rec *access.Task, info *taskDocInfo, key textsearch.DocKey) *SearchDoc {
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
	return &SearchDoc{Slug: taskfiles.DirName, Title: "[Task] " + title, Task: rec, Tk: info, Tags: lowTags, Key: key}
}

// An archive's docs in Zonewiki's folder (.zone/index/tasks/<hash>.gob): the
// records of its tasks with their keys, as they were made from the file
// with that stamp. An archive rarely changes and a wiki has years of them:
// with these a start, and a change elsewhere, don't read them. Whose the
// tasks are is never taken from here: it is the folder the archive is in.
// Written by encoding/gob: small, and read without the work a file of
// JSON as large as the archives would be. Docs is the gob of the
// []savedTaskDoc, Sum its CRC-32: the file is written without a sync, and
// a crash can leave it of its full length with zeros where its text was,
// which gob may read without an error.
type savedTaskDocs struct {
	Version, Path, Stamp string
	Sum                  uint32
	Docs                 []byte
}

type savedTaskDoc struct {
	Task        access.Task
	Key         textsearch.DocKey
	Edited, Sem string
}

// savedTaskDocsVersion: what the saved docs were made by: the keys' version
// and this file's format.
const savedTaskDocsVersion = indexKeyVersion + "/3"

// ArchiveDocsPath: the file the docs of the task archive at path are saved
// in, .zone/index/tasks/<hash of its path>.gob; "" for a path outside the
// wiki, or a wiki without a folder.
func (wk *Wiki) ArchiveDocsPath(path string) string {
	rel, ok := wk.WikiRel(path)
	if !ok || wk.Cfg.Data == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(rel))
	return wk.StatePath("index", "tasks", hex.EncodeToString(sum[:12])+".gob")
}

// archiveDocs: the docs saved for the archive at path, owner's, when they
// were made from the file as it is now (stamp).
func (wk *Wiki) archiveDocs(path string, owner access.Owner, stamp string) ([]*SearchDoc, bool) {
	file := wk.ArchiveDocsPath(path)
	if file == "" {
		return nil, false
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	var saved savedTaskDocs
	var list []savedTaskDoc
	rel, _ := wk.WikiRel(path)
	if gob.NewDecoder(bufio.NewReader(f)).Decode(&saved) != nil || saved.Version != savedTaskDocsVersion || saved.Path != rel || saved.Stamp != stamp ||
		crc32.ChecksumIEEE(saved.Docs) != saved.Sum || gob.NewDecoder(bytes.NewReader(saved.Docs)).Decode(&list) != nil {
		return nil, false
	}
	docs := make([]*SearchDoc, len(list))
	for i := range list {
		d := &list[i]
		if d.Task.ID == "" {
			return nil, false
		}
		docs[i] = newTaskDoc(taskRecord(&d.Task, owner), &taskDocInfo{path: path, edited: d.Edited, sem: d.Sem}, d.Key)
	}
	return docs, true
}

// SaveArchiveDocs keeps the docs made from the archive at path (stamp: the
// file they were made from). A failure is nothing: the next start reads the
// archive.
func (wk *Wiki) SaveArchiveDocs(path, stamp string, docs []*SearchDoc) {
	file := wk.ArchiveDocsPath(path)
	if file == "" || !wk.WriteIndexFiles {
		return
	}
	list := make([]savedTaskDoc, len(docs))
	for i, d := range docs {
		rec := *d.Task
		rec.Owner = taskmodel.SharedOwner // not kept: the folder says whose
		list[i] = savedTaskDoc{Task: rec, Key: d.Key, Edited: d.Tk.edited, Sem: d.Tk.sem}
	}
	var enc, b bytes.Buffer
	if gob.NewEncoder(&enc).Encode(list) != nil {
		return
	}
	saved := savedTaskDocs{Version: savedTaskDocsVersion, Stamp: stamp, Sum: crc32.ChecksumIEEE(enc.Bytes()), Docs: enc.Bytes()}
	saved.Path, _ = wk.WikiRel(path)
	if gob.NewEncoder(&b).Encode(saved) != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err == nil {
		_ = atomicfile.WriteOwnerOnly(file, b.String()) // private tasks' records too; archiveDocs checks it
	}
}

// forgetArchiveDocs removes what was saved for an archive that is gone.
func (wk *Wiki) forgetArchiveDocs(path string) {
	if file := wk.ArchiveDocsPath(path); file != "" && taskfiles.IsArchive(path) && wk.WriteIndexFiles {
		_ = os.Remove(file)
	}
}

// SearchDocs: the docs the page search is over: every page and every task.
func (wk *Wiki) SearchDocs(rq *Req) []*SearchDoc {
	return append(wk.PageSearchDocs(rq), wk.TaskSearchDocs()...)
}

// SemanticText: a page as (title, body) for embedding and the section
// index: the tldr and tags lead, the frontmatter block and the H1 (the
// title already) are dropped, and so are [[tasks: …]] directives (markup, not
// content: pages holding nothing but a task list embed came out as each other's
// closest match).
func (wk *Wiki) SemanticText(content, slug string) (string, string) {
	meta, body := mdtext.ParseFrontmatter(wk.taskRefsAsTitles(slug, content))
	var lead []string
	for _, s := range []string{meta.Tldr, strings.Join(meta.Tags, " ")} {
		if s != "" {
			lead = append(lead, s)
		}
	}
	body = tasksyntax.TasksRE.ReplaceAllString(mdtext.StripH1(body), "")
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
func (wk *Wiki) searchSections(slug, content string) []semantic.ChunkSection {
	_, body := wk.SemanticText(content, slug)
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
func (wk *Wiki) PageChunks(slug, path, content string, mtime time.Time) []*SearchDoc {
	// Clones, as in pageSearchDoc: the title and tags are pieces of content,
	// and would keep the whole file in memory for as long as the sections
	// live.
	title, _ := wk.SemanticText(content, slug)
	title = strings.Clone(title)
	tags := mdtext.PageTags(content)
	for i, tag := range tags {
		tags[i] = strings.Clone(tag)
	}
	file := &DocFile{slug: slug, Path: path, mtime: mtime}
	// Every section of a page with [[task:…]] is one that may say a task's
	// title, as the page's own doc is (PlaceOfDoc).
	taskRefs := tasksyntax.TaskRefRE.MatchString(content)
	var chunks []*SearchDoc
	for i, s := range wk.searchSections(slug, content) {
		chunks = append(chunks, &SearchDoc{Slug: slug, Title: title, Section: true, Tags: tags, Mtime: mtime, TaskRefs: taskRefs,
			Key: DocKey("section", slug, title, s.Heading, s.Body), File: file, Nth: int32(i)})
	}
	return chunks
}

// ChunkDocs: the docs the section index is over: every page's sections and
// every task. A page's sections are stale when its own doc is
// (PageSearchDocs, freshDoc): those of a page with [[task:…]] say the tasks'
// titles too, so they are made anew when the tasks change, from the read
// that makes the page's doc anew.
func (wk *Wiki) ChunkDocs(rq *Req) []*SearchDoc {
	wk.seedChunkDocs()
	tasksKey := rq.tasksKey(wk)
	var pages []pageMade[*SearchDoc]
	var docs []*SearchDoc
	for _, chunks := range PerPage(wk, &wk.ChunkDocCache, rq.PageStats(wk), func(slug, path, content string, mtime time.Time) []*SearchDoc {
		pages = append(pages, pageMade[*SearchDoc]{slug, mtime, wk.pageSearchDoc(slug, path, content, mtime)})
		return wk.PageChunks(slug, path, content, mtime)
	}, tasksKey, freshChunks(tasksKey)) {
		docs = append(docs, chunks...)
	}
	wk.SearchDocCache.take(pages, tasksKey, freshDoc(tasksKey))
	return append(docs, wk.TaskSearchDocs()...)
}

// MetaVersion: changes when DocMeta does, so an older file's metas are
// read as none (the docs are made from the pages then).
const MetaVersion = 1

// DocMeta: what makes a page's or section's doc again without reading its
// file (DocFromMeta), kept with it in the index file; nil for a task, whose
// doc comes from the tasks' files anyway.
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
	for _, s := range append([]string{d.Slug, d.Title}, d.Tags...) {
		b = binary.AppendUvarint(b, uint64(len(s)))
		b = append(b, s...)
	}
	return b
}

// DocFromMeta: the doc DocMeta describes, with the key the file has for
// it; false for a meta that isn't one (a task's, another version's, cut).
func (wk *Wiki) DocFromMeta(b []byte, key textsearch.DocKey) (*SearchDoc, bool) {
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
	strs := make([]string, 2+ntags)
	for i := range strs {
		l, ok := num()
		if !ok || l > uint64(len(b)) {
			return nil, false
		}
		strs[i], b = string(b[:l]), b[l:]
	}
	d := &SearchDoc{Slug: strs[0], Title: strs[1], Mtime: time.Unix(0, mtime), Section: flags&1 != 0,
		TaskRefs: flags&2 != 0, Nth: int32(nth), Key: key}
	if ntags > 0 {
		d.Tags = strs[2:]
	}
	d.File = &DocFile{slug: d.Slug, Path: filepath.Join(wk.Cfg.Data, filepath.FromSlash(d.Slug)+".md"), mtime: d.Mtime}
	return d, true
}

// seedPageDocs: at a start, the page docs from the pages index's file
// instead of from the pages, for each page it names (PerPage keeps them
// while the page's mtime is the one they were made at), so the first search
// reads no page that hasn't changed since. A page with [[task:…]] isn't
// taken from the file: its doc depends on the tasks too (that it has one is
// kept, for its sections: seededPages), and so do its sections, which the
// read for its doc makes with it (PageSearchDocs).
func (wk *Wiki) seedPageDocs() {
	wk.SearchDocCache.mu.Lock()
	defer wk.SearchDocCache.mu.Unlock()
	if wk.SearchDocCache.m != nil {
		return
	}
	wk.SearchDocCache.m, wk.SearchDocCache.seeded = map[string]*pageCached[*SearchDoc]{}, map[string]seededPage{}
	for _, ix := range wk.SearchIndexCache.startFiles(wk) {
		for id, key := range ix.Keys() {
			meta, _ := ix.Meta(id)
			d, ok := wk.DocFromMeta(meta, key)
			if !ok || d.Section || key == (textsearch.DocKey{}) {
				continue
			}
			wk.SearchDocCache.seeded[d.Slug] = seededPage{d.Mtime, d.TaskRefs}
			if !d.TaskRefs {
				wk.SearchDocCache.m[d.Slug] = &pageCached[*SearchDoc]{d.Mtime, d, ""}
			}
		}
	}
}

// seededPages: the pages a start found in the pages' index files, each
// with its mtime there and whether it had [[task:…]].
func (wk *Wiki) seededPages() map[string]seededPage {
	wk.seedPageDocs()
	wk.SearchDocCache.mu.Lock()
	defer wk.SearchDocCache.mu.Unlock()
	return maps.Clone(wk.SearchDocCache.seeded)
}

// seedChunkDocs: seedPageDocs for the sections index: each page's sections,
// one after the other in the file, become its docs, sharing its file, title
// and tags as PageChunks' do. Whether they are a page's with [[task:…]]
// (which says whose index they are in, PlaceOfDoc) is what the pages' file
// says of the page as it was at that mtime (seededPages), not the sections'
// own file, which didn't always say; sections of a page the pages' files
// don't have so are made from the page. Those of a page with [[task:…]] are
// stale from the start, as nothing says the tasks are as they were
// (freshChunks): the page is read once, for its doc and for them.
func (wk *Wiki) seedChunkDocs() {
	wk.ChunkDocCache.mu.Lock()
	defer wk.ChunkDocCache.mu.Unlock()
	if wk.ChunkDocCache.m != nil {
		return
	}
	wk.ChunkDocCache.m = map[string]*pageCached[[]*SearchDoc]{}
	pages := wk.seededPages()
	var page []*SearchDoc
	whole := true
	flush := func() {
		if len(page) > 0 && whole {
			if p, ok := pages[page[0].Slug]; ok && p.mtime.Equal(page[0].Mtime) {
				for _, d := range page {
					d.TaskRefs = p.taskRefs
				}
				wk.ChunkDocCache.m[page[0].Slug] = &pageCached[[]*SearchDoc]{page[0].Mtime, page, ""}
			}
		}
		page, whole = nil, true
	}
	for _, ix := range wk.ChunkIndexCache.startFiles(wk) {
		for id, key := range ix.Keys() {
			meta, _ := ix.Meta(id)
			d, ok := wk.DocFromMeta(meta, key)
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
				if !d.Mtime.Equal(first.Mtime) {
					whole = false
				}
				d.Slug, d.Title, d.Tags, d.File = first.Slug, first.Title, first.Tags, first.File
			}
			page = append(page, d)
		}
		flush()
	}
}
