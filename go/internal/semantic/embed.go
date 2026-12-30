// Zonewiki's semantic search: embeddings of page
// sections, searched by meaning. Opt-in via ZONE_SEMANTIC_SEARCH
// (Wiki.SemanticFromEnv). Each page is cut into sections (ChunkSections),
// each section turned into a vector by an embedding model (embed_model.go),
// and a query is compared against every vector (cosine similarity, brute
// force). That is plenty fast at wiki scale, so there is no vector
// database: the vectors live in memory and in a rebuildable cache file,
// .zone/index/embeddings.json in the wiki (kept out of git), the same file
// the Python Zonewiki kept: its cache stays valid.
//
// Vectors are content-addressed: a section's vector is keyed by a hash of
// its text, so editing one section re-embeds only that section, and a page
// renamed or touched without changes re-embeds nothing. Embedding runs in a
// goroutine (Start); requests only poke it and query whatever is ready, so
// a slow model never blocks a page view.
//
// It knows no wiki: what the index needs of one (its pages on disk and
// their texts as embedded, its tasks, the settings' floor) is handed to it
// when it is made, in a Source (Wiki.SemanticSource). The wiki's search
// (its searchrank.go) fuses these results with BM25, and its retrieval.go
// shows each page's nearest neighbours as Related pages.

package semantic

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/render"
	"zonewiki/internal/textsearch"
)

// MaxChunkChars: sections longer than this are split at paragraphs. Small
// models only read the first ~128–512 tokens of an input, so a long
// section's tail would be lost.
const MaxChunkChars = 800

var (
	// An ATX heading: its #s and its text (manual.go reads the docs' with it too).
	chunkLinkRE = regexp.MustCompile(`(!?\[[^\]]*\])\([^)]*\)`)
	paragraphRE = regexp.MustCompile(`\n` + mdtext.SpaceClass + `*\n`)
)

// splitLong: text cut at blank lines into pieces of at most maxChars
// characters (a single longer paragraph is cut at whitespace).
func splitLong(text string, maxChars int) []string {
	var pieces []string
	cur := ""
	for _, para := range paragraphRE.Split(text, -1) {
		p := []rune(strings.TrimSpace(para))
		if len(p) == 0 {
			continue
		}
		for len(p) > maxChars {
			cut := -1
			for i := maxChars - 1; i >= 0; i-- {
				if p[i] == ' ' {
					cut = i
					break
				}
			}
			if cut <= maxChars/2 {
				cut = maxChars
			}
			if cur != "" {
				pieces = append(pieces, cur)
				cur = ""
			}
			pieces = append(pieces, strings.TrimSpace(string(p[:cut])))
			p = []rune(strings.TrimSpace(string(p[cut:])))
		}
		para := string(p)
		if cur != "" && textsearch.RuneLen(cur)+2+len(p) > maxChars {
			pieces = append(pieces, cur)
			cur = ""
		}
		if cur != "" {
			cur += "\n\n" + para
		} else {
			cur = para
		}
	}
	if cur != "" {
		pieces = append(pieces, cur)
	}
	return pieces
}

// ChunkSection is one of ChunkSections' pieces: before the first heading,
// the heading is "" and the level 0. Path is the heading after those it
// sits under ("Problems › Windows"): a section headed "Windows" or "Next
// steps" says little on its own.
type ChunkSection struct {
	Heading, Body string
	Level         int
	Path          string
}

type headingLevel struct {
	level int
	text  string
}

// ChunkSections: a page body (no frontmatter) cut into sections at its
// headings, as the parser finds them, long sections further at paragraphs;
// link targets dropped, their text kept.
func ChunkSections(text string, maxChars int) []ChunkSection {
	headings := render.HeadingsIn(text)
	textUntil := func(i int) int {
		if i < len(headings) {
			return headings[i].Start
		}
		return len(text)
	}
	var chunks []ChunkSection
	var parents []headingLevel // the open headings above
	for i := -1; i < len(headings); i++ {
		heading, level, from := "", 0, 0
		if i >= 0 {
			heading, level, from = headings[i].Text, headings[i].Level, headings[i].Body
			var kept []headingLevel
			for _, p := range parents {
				if p.level < level {
					kept = append(kept, p)
				}
			}
			parents = append(kept, headingLevel{level, heading})
		}
		section := text[from:textUntil(i+1)]
		path := ""
		if heading != "" {
			names := make([]string, len(parents))
			for i, p := range parents {
				names[i] = p.text
			}
			path = strings.Join(names, " › ")
		}
		body := strings.TrimSpace(chunkLinkRE.ReplaceAllString(section, "${1}"))
		if body == "" {
			continue
		}
		for _, piece := range splitLong(body, maxChars) {
			chunks = append(chunks, ChunkSection{heading, piece, level, path})
		}
	}
	return chunks
}

// ChunkText: a section as it is embedded and indexed, its heading path
// then its text.
func ChunkText(path, body string) string {
	if path != "" {
		return path + "\n" + body
	}
	return body
}

// ChunkKey: a chunk's identity, the hash its vector is stored under.
func ChunkKey(title, chunk string) string {
	if chunk != "" {
		return SHA1Hex(title + "\n" + chunk)
	}
	return SHA1Hex(title)
}

// emptyTextHash: the hash of no text: a task with none is not embedded.
var emptyTextHash = SHA1Hex("")

// SHA1Hex: s's SHA-1 in hex: the key a chunk's vector is kept under
// (ChunkKey), and how a task's text is told to have changed. Not for
// anything secret.
func SHA1Hex(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// ── The model and the settings ──────────────────────────────────────────────

// The only model: German and English, also mixed. Its files at a fixed
// revision, each checked against its SHA-256 (the Containerfile downloads
// the same; tests/test_image.py checks they agree).
const (
	defaultModel  = "jinaai/jina-embeddings-v2-base-de"
	modelRevision = "3f9eede875721714945b6a99a3198299243cf2be"
)

var modelFiles = []struct{ name, sha256 string }{
	{"model.safetensors", "0ffca9240c502ef64a63917baf0e60648a7a438dfd49a4f91ad4d5dab3428cf8"}, // gitleaks:allow
	{"tokenizer.json", "376c53a06d6911569afc19f584002a11dbcd6b871afb6d96b8600eb3c4e7e7a7"},    // gitleaks:allow
}

// Similarity floors per model, (search, related, tasks):
//   - search: a query↔section similarity below this is not a hit. Vector
//     search always has a "nearest" page, so without a floor every query,
//     even gibberish, would fill the results. semantic-min-score in the
//     settings file overrides it (searchFloor).
//   - related: pages less similar than this (page↔page, each page the mean
//     of its sections) are not listed as related.
//   - tasks: as search, for tasks. Their texts are a few words, and
//     short texts let nonsense score higher, so the floor sits higher.
//
// Measured on a test wiki: the floor sits above what nonsense queries and
// unrelated pages score, below what the right page scores. Another model
// (the tests' concept embedder) gets a guess.
var (
	thresholds        = map[string][3]float64{defaultModel: {0.25, 0.25, 0.3}}
	defaultThresholds = [3]float64{0.4, 0.4, 0.4}
)

// lookupFloors: per model, how similar a doc found by meaning alone must be
// to follow a short query's word matches (package main's hybrid). Higher
// than the search floor: a lone word is about as similar to any text as
// nonsense is. On a wiki of 350 pages a word's best guesses reached 0.36
// and nonsense 0.32, where a word's translation or synonym had 0.41 to 0.47
// ("Krankenstand" for sick leave). At 0.4 no lookup of a test set lost its
// answer and 40% of the guesses among its results went. Another model has
// none: its search floor is all.
var lookupFloors = map[string]float64{defaultModel: 0.4}

// RelatedMinChars: a page with less prose than this neither gets a Related
// list nor appears in one; search still finds it. A page that is only a
// title, or a hub that is only a list of links, has a vector that is little
// more than its title or an average of everything it links to.
const RelatedMinChars = 100

const (
	cacheVersion = 1
	// How pages are cut into chunks; raise it when ChunkSections or the
	// wiki's Source.Text change what a chunk's text is. A cache of another
	// chunking keeps its vectors (keyed by the text) but re-chunks every page.
	chunking = 2
)

// What doesn't count as prose: [[wikilinks]], [labels] (chunks keep a
// link's label, its target is already gone), image alts, and bare URLs.
var linkishRE = regexp.MustCompile(`\[\[[^\]]*\]\]|!?\[[^\]]*\]|https?://` + mdtext.NonSpaceClass + `+|www\.` + mdtext.NonSpaceClass + `+`)

// proseChars: letters and digits in text outside links (RelatedMinChars).
func proseChars(text string) int {
	n := 0
	for _, r := range linkishRE.ReplaceAllString(text, " ") {
		if textsearch.WordRune(r) {
			n++
		}
	}
	return n
}

// Logf writes a line of the semantic index's log, "[semantic] " and the
// line, to the standard error.
func Logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[semantic] "+format+"\n", args...)
}

// ParseSpec: the model ZONE_SEMANTIC_SEARCH turns on, defaultModel
// for on (1, true, yes), "" for off (0, false, no, empty); anything else is
// an error.
func ParseSpec(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "0", "off", "false", "no":
		return "", nil
	case "1", "on", "true", "yes":
		return defaultModel, nil
	}
	return "", fmt.Errorf("ZONE_SEMANTIC_SEARCH: expected on or off, got %s", strconv.Quote(value))
}

// ModelDir: where the model's files are, ZONE_MODEL_DIR (the image's
// /opt/zonewiki-model), else a cache folder in the home directory, per
// revision (~/.cache/zonewiki).
func ModelDir(getenv func(string) string) string {
	if d := getenv("ZONE_MODEL_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	rev := strings.ReplaceAll(defaultModel, "/", "--") + "@" + modelRevision[:12]
	return filepath.Join(home, ".cache", "zonewiki", rev)
}

func modelPresent(folder string) bool {
	for _, f := range modelFiles {
		if _, err := os.Stat(filepath.Join(folder, f.name)); err != nil {
			return false
		}
	}
	return true
}

// ── Vectors ──────────────────────────────────────────────────────────────────

// normalize is embed._normalize, which the index applies to every vector:
// the norm summed in float64, each value divided in float64, kept float32.
func normalize(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	norm := math.Sqrt(sum)
	if norm == 0 {
		norm = 1
	}
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(float64(x) / norm)
	}
	return out
}

func dot(a, b []float32) float64 {
	var s float64
	for i := range min(len(a), len(b)) {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

// meanVec: the normalised mean of vecs, nil for none.
func meanVec(vecs [][]float32) []float32 {
	if len(vecs) == 0 {
		return nil
	}
	acc := make([]float64, len(vecs[0]))
	for _, v := range vecs {
		for i := range min(len(acc), len(v)) {
			acc[i] += float64(v[i])
		}
	}
	f := make([]float32, len(acc))
	for i, x := range acc {
		f[i] = float32(x)
	}
	return normalize(f)
}

// encodeVec, decodeVec: a vector as the cache keeps it, base64 of its
// float32s, little-endian.
func encodeVec(v []float32) string {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return base64.StdEncoding.EncodeToString(b)
}

func decodeVec(s string) ([]float32, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b)%4 != 0 {
		return nil, errors.New("not a vector")
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v, nil
}

// ── Embedders ────────────────────────────────────────────────────────────────

// Embedder turns texts into vectors: the model (embed_model.go) or the
// tests' concept embedder (embedtest.go).
type Embedder interface {
	Name() string      // the cache file is per name
	ModelName() string // the similarity floors are per model
	// EmbedDocs: a vector for each text; an error once ctx ends, where it
	// waits for something (the model's download).
	EmbedDocs(ctx context.Context, texts []string) ([][]float32, error)
	EmbedQuery(text string) ([]float32, error)
}

// ── The index ────────────────────────────────────────────────────────────────

// semPage is a page in the index: its file's stamp (File.Stamp) and its
// chunks, [hash, text] each, and whether the file they were made
// from had a [[task:…]]: then they say its tasks' titles (Source.Text), and
// so do their vectors, which are for who sees tasks alone (SearchWhere,
// RelatedWhere). It is the fact of the read the chunks came from, not of
// the page as it is now, which may have been saved since.
type semPage struct {
	Stamp    string      `json:"stamp"` // "" in a cache from before stamps (it kept "mtime"): read again once, its vectors kept
	Chunks   [][2]string `json:"chunks"`
	TaskRefs bool        `json:"task_refs,omitempty"`
	prose    int         // proseChars of its chunks
}

func newSemPage(stamp string, chunks [][2]string) *semPage {
	p := &semPage{Stamp: stamp, Chunks: chunks}
	p.countProse()
	return p
}

func (p *semPage) countProse() {
	p.prose = 0
	for _, c := range p.Chunks {
		p.prose += proseChars(c[1])
	}
}

// semCache is the cache file, .zone/index/embeddings.json.
type semCache struct {
	Version  int                 `json:"version"`
	Chunking *int                `json:"chunking,omitempty"`
	TaskRefs bool                `json:"task_refs,omitempty"` // its pages say whether they had a [[task:…]] (semPage.TaskRefs)
	Model    string              `json:"model"`
	Pages    map[string]*semPage `json:"pages"`
	Tasks    map[string]string   `json:"tasks"`
	Vectors  map[string]string   `json:"vectors"`
}

// Source: what the index needs of the wiki, handed to it when it is made
// (package wiki's Wiki.SemanticSource). Each is asked when the index needs it,
// so a page saved, a task changed or the settings reloaded is seen: Files,
// ReadText, Text, TaskRefs and Tasks by a sync, with syncMu held and mu
// not; Text also by RelatedToText, MinScore by a query, with neither.
type Source struct {
	// Files: the pages on disk by slug, and their slugs in the wiki's
	// order; which of the others can't be told gone (a space that couldn't be
	// listed): a sync keeps those as the index has them, unread; an error
	// where nothing could be listed, and a sync then keeps the index as it
	// is (it would drop every page).
	Files func() (files map[string]File, order []string, unlisted func(slug string) bool, err error)
	// ReadText: a page file's text.
	ReadText func(path string) (string, error)
	// Text: a page's text as it is embedded, its title and its body.
	Text func(content, slug string) (title, body string)
	// TaskRefs: whether a page's text refers to a task ([[task:…]]): then
	// Text says its tasks' titles (semPage.TaskRefs).
	TaskRefs func(content string) bool
	// Tasks: every task for the index, and whether they are all: where some
	// couldn't be read, those missing keep their vectors. Nil for none.
	Tasks func() (tasks []Task, all bool)
	// MinScore: the settings' semantic-min-score as they are at the
	// moment, nil when it isn't set; without MinScore the model's floor
	// holds always.
	MinScore func() *float64
}

// Task: a task for the semantic index: its id among all it is given (the
// search's: owner and id), the hash of its text (what its vector is known
// by: SHA1Hex), and its text, read when it has no vector yet, "" where it
// can't be.
type Task struct {
	ID, Hash string
	Text     func() string
}

type chunkRow struct {
	slug, hash, text string
	vec              []float32
	tasks            bool // its page's text says tasks' titles (semPage.TaskRefs)
}

type taskRow struct {
	id  string
	vec []float32
}

type queryScores struct {
	gen          int
	chunk, tasks []float64
}

// Hit is a page found by meaning: its best section's score and text.
type Hit struct {
	Slug  string
	Score float64
	Text  string
}

// IDScore is a section (by its key), a task (by its id) or a page (by its
// slug) and its similarity; a section's page too (Slug).
type IDScore struct {
	ID    string
	Score float64
	Slug  string
}

// Index holds the section vectors of every page, kept fresh by a
// background worker. A page's sections are embedded as "title\nsection",
// so each carries its page's topic along; each task is one vector, its
// search text.
type Index struct {
	emb             Embedder
	CachePath       string
	src             Source
	minScore        float64
	relatedMinScore float64
	taskMinScore    float64
	lookupMinScore  float64
	relatedMinChars int

	syncMu sync.Mutex // one sync at a time; it alone replaces the state below
	mu     sync.Mutex // guards the state below
	pages  map[string]*semPage
	vecs   map[string][]float32 // chunk hash → unit vector
	// slug → the mean of its chunks
	pageVecs  map[string][]float32
	tasks     map[string]string // task id → hash of its text
	taskOrder []string          // the ids as the tasks lists them
	queries   map[string][]float32
	// Scoring: rows per index generation, and the scores of recent
	// queries, so one search scores each vector once.
	gen, rowsGen int
	chunkRows    []chunkRow
	taskRows     []taskRow
	scores       map[string]queryScores

	// What a sync runs under, and what ends it (endSyncs); both under mu.
	syncCtx context.Context
	endSync context.CancelFunc

	wake    chan struct{}
	started atomic.Bool
	failed  atomic.Bool
	ready   atomic.Bool
}

// NewIndex: the index for emb over what src hands it, its vectors
// from the cache file when that is of this model. Floors not given (NaN)
// are the model's.
func NewIndex(emb Embedder, cachePath string, src Source,
	minScore, relatedMinScore, taskMinScore float64, minChars int) *Index {
	floors, ok := thresholds[emb.ModelName()]
	if !ok {
		floors = defaultThresholds
	}
	for i, given := range []float64{minScore, relatedMinScore, taskMinScore} {
		if !math.IsNaN(given) {
			floors[i] = given
		}
	}
	x := &Index{emb: emb, CachePath: cachePath, src: src,
		minScore: floors[0], relatedMinScore: floors[1], taskMinScore: floors[2], relatedMinChars: minChars,
		lookupMinScore: lookupFloors[emb.ModelName()],
		pages:          map[string]*semPage{}, vecs: map[string][]float32{}, pageVecs: map[string][]float32{},
		tasks: map[string]string{}, queries: map[string][]float32{}, rowsGen: -1,
		scores: map[string]queryScores{}, wake: make(chan struct{}, 1)}
	x.newSyncs()
	x.loadCache()
	return x
}

// Failing: whether the last try to embed failed (the model is missing or
// broken).
func (x *Index) Failing() bool { return x.failed.Load() }

// Ready: whether the index has vectors to search, from the cache file or a
// sync.
func (x *Index) Ready() bool { return x.ready.Load() }

//zone:complex 19
func (x *Index) loadCache() {
	b, err := os.ReadFile(x.CachePath)
	if err != nil {
		return
	}
	var c semCache
	if json.Unmarshal(b, &c) != nil || c.Version != cacheVersion || c.Model != x.emb.Name() || c.Vectors == nil {
		return
	}
	vecs := map[string][]float32{}
	for h, s := range c.Vectors {
		v, err := decodeVec(s)
		if err != nil {
			return
		}
		vecs[h] = v
	}
	pages := map[string]*semPage{}
	// A cache whose pages don't say whether they had a [[task:…]] (an
	// earlier Zonewiki's) keeps its vectors, as one of another chunking
	// does, and every page is read again for the fact.
	if c.TaskRefs && (c.Chunking == nil && chunking == 1 || c.Chunking != nil && *c.Chunking == chunking) {
		if c.Pages == nil {
			return
		}
		for slug, p := range c.Pages {
			if p == nil {
				return
			}
			p.countProse()
			pages[slug] = p
		}
	}
	x.vecs, x.pages = vecs, pages
	if c.Tasks != nil {
		x.tasks = c.Tasks
	}
	x.taskOrder = slices.Sorted(maps.Keys(x.tasks))
	for slug, p := range pages {
		if v := x.meanOf(p, vecs); v != nil {
			x.pageVecs[slug] = v
		}
	}
	x.ready.Store(len(pages) > 0)
}

// saveCache writes the index as its cache file; the caller says an error.
func (x *Index) saveCache() error {
	vectors := make(map[string]string, len(x.vecs))
	for h, v := range x.vecs {
		vectors[h] = encodeVec(v)
	}
	ch := chunking
	b, err := json.Marshal(semCache{Version: cacheVersion, Chunking: &ch, TaskRefs: true, Model: x.emb.Name(),
		Pages: x.pages, Tasks: x.tasks, Vectors: vectors})
	if err == nil {
		err = os.MkdirAll(filepath.Dir(x.CachePath), 0o777)
	}
	if err == nil {
		err = writeCache(x.CachePath, b)
	}
	return err
}

// writeCache writes b as the cache file at path, whole into place.
func writeCache(path string, b []byte) error {
	tmp := strings.TrimSuffix(path, filepath.Ext(path)) + "." + strconv.Itoa(os.Getpid()) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil { // owner-only: every page's slug, private ones too
		return err
	}
	return os.Rename(tmp, path)
}

func (x *Index) meanOf(p *semPage, vecs map[string][]float32) []float32 {
	var vs [][]float32
	for _, c := range p.Chunks {
		if v, ok := vecs[c[0]]; ok {
			vs = append(vs, v)
		}
	}
	return meanVec(vs)
}

// semanticChunks: a page's (title, body) as the index's chunks, [hash,
// text] each; a page with only a title is one chunk of its title.
func semanticChunks(title, body string) [][2]string {
	var chunks [][2]string
	for _, s := range ChunkSections(body, MaxChunkChars) {
		c := ChunkText(s.Path, s.Body)
		chunks = append(chunks, [2]string{ChunkKey(title, c), c})
	}
	if len(chunks) == 0 && title != "" {
		chunks = [][2]string{{ChunkKey(title, ""), ""}}
	}
	return chunks
}

// Sync brings the vectors in line with the pages on disk: it embeds new and
// changed sections and drops deleted pages. Whether anything changed. One a
// Drop ends keeps what it has embedded and leaves the rest as it was, for
// the sync the Drop asks for.
func (x *Index) Sync() bool {
	changed, _ := x.sync()
	return changed
}

// sync: Sync, and whether a Drop ended it.
func (x *Index) sync() (changed, ended bool) {
	x.syncMu.Lock()
	defer x.syncMu.Unlock()
	x.mu.Lock()
	ctx := x.syncCtx
	x.mu.Unlock()
	changed = x.doSync(ctx)
	return changed, ctx.Err() != nil
}

// doSync: sync's work, called with syncMu held. It reads the index's state
// without mu, as only a sync replaces it, and takes mu only to replace it
// (replaceState).
func (x *Index) doSync(ctx context.Context) bool {
	current, order, unlisted, err := x.src.Files()
	if err != nil {
		Logf("the pages couldn't be listed, the index kept as it is: %v", err)
		return false
	}
	pages := map[string]*semPage{}
	for slug, p := range x.pages {
		if _, ok := current[slug]; ok || unlisted(slug) {
			pages[slug] = p
		}
	}
	changed := len(pages) != len(x.pages)
	todo := &embedTodo{have: x.vecs, texts: map[string]string{}}
	if x.readChangedPages(ctx, current, order, pages, todo) {
		changed = true
	}
	tasks, taskOrder := x.wantTasks(todo)
	changed = changed || !maps.Equal(tasks, x.tasks)
	newVecs := x.embedWanted(ctx, todo, pages)
	if !changed && len(newVecs) == 0 {
		if ctx.Err() == nil && len(x.vecs) > 0 { // an ended sync may have left nothing to do but this
			x.ready.Store(true)
		}
		return false
	}
	x.replaceState(ctx, pages, tasks, taskOrder, newVecs)
	return true
}

// File: a page's file as a sync finds it on disk: its path, and its stamp
// written down (storage.Stamp.String), which changes when the file does,
// a hand edit that keeps its time too.
type File struct {
	Path  string
	Stamp string
}

// embedTodo: what a sync has to embed, the text by its hash, and the hashes
// in the order first wanted. have is the index's vectors as the sync found
// them: a hash among them is never wanted.
type embedTodo struct {
	have  map[string][]float32
	texts map[string]string
	order []string
}

// want asks for text to be embedded under its hash h, unless it has a
// vector; asked again, the hash keeps its place and takes the later text.
func (t *embedTodo) want(h, text string) {
	if _, ok := t.have[h]; ok {
		return
	}
	if _, ok := t.texts[h]; !ok {
		t.order = append(t.order, h)
	}
	t.texts[h] = text
}

// readChangedPages reads the pages whose file is new or has another stamp
// than pages has for it, makes each its chunks in pages, and wants the
// chunks that have no vector. Whether it read any. Once ctx ends the rest
// stay as pages has them. Called with syncMu held; it reads no index state
// but through todo.
func (x *Index) readChangedPages(ctx context.Context, current map[string]File, order []string, pages map[string]*semPage, todo *embedTodo) bool {
	changed := false
	for _, slug := range order {
		if ctx.Err() != nil {
			break
		}
		f := current[slug]
		if old := pages[slug]; old != nil && old.Stamp == f.Stamp {
			continue
		}
		content, err := x.src.ReadText(f.Path)
		if err != nil {
			continue
		}
		content = strings.ToValidUTF8(content, "�")
		title, body := x.src.Text(content, slug)
		chunks := semanticChunks(title, body)
		for _, c := range chunks {
			todo.want(c[0], strings.TrimSpace(title+"\n"+c[1]))
		}
		pages[slug] = newSemPage(f.Stamp, chunks)
		pages[slug].TaskRefs = x.src.TaskRefs(content) // of the read its chunks are from
		changed = true
	}
	return changed
}

// wantTasks: the tasks as the task store has them now, the hash of each
// one's text by id and the ids in its order, wanting the texts that have
// no vector. A task is known by the hash of its text (its doc has it): a
// changed task has a new hash and only that one is read and embedded. One
// whose text read isn't its hash's is left out, for the next sync: a vector
// kept under that hash would stay the wrong text's. Where
// not all could be read, the index's others follow, as it has them. Called with syncMu held.
func (x *Index) wantTasks(todo *embedTodo) (map[string]string, []string) {
	tasks := map[string]string{}
	var taskOrder []string
	if x.src.Tasks != nil {
		listed := map[string]bool{}
		now, all := x.src.Tasks()
		for _, t := range now {
			listed[t.ID] = true
			if t.Hash == emptyTextHash {
				continue
			}
			// Its text only when it has no vector yet: a task that didn't
			// change is not read for this.
			_, had := todo.have[t.Hash]
			if _, wanted := todo.texts[t.Hash]; !had && !wanted {
				text := t.Text()
				if SHA1Hex(text) != t.Hash {
					continue // couldn't be read, or changed since
				}
				todo.want(t.Hash, text)
			}
			if _, ok := tasks[t.ID]; !ok {
				taskOrder = append(taskOrder, t.ID)
			}
			tasks[t.ID] = t.Hash
		}
		for _, id := range slices.Sorted(maps.Keys(x.tasks)) {
			if !all && !listed[id] {
				tasks[id] = x.tasks[id]
				taskOrder = append(taskOrder, id)
			}
		}
	}
	return tasks, taskOrder
}

// embedWanted embeds what todo wants and says in the log when embedding
// starts or stops failing (failed); ended by ctx is no failure. The vectors it made; on a failure,
// or ended, those of the batches done, and pages has the pages whose sections it
// couldn't embed as the index had them (retryUnembedded). Called with
// syncMu held.
func (x *Index) embedWanted(ctx context.Context, todo *embedTodo, pages map[string]*semPage) map[string][]float32 {
	newVecs := map[string][]float32{}
	if len(todo.order) > 0 {
		err := x.embedAll(ctx, todo.order, todo.texts, newVecs)
		if err == nil {
			if x.failed.Swap(false) {
				Logf("embedding works again")
			}
		} else {
			if ctx.Err() == nil && !x.failed.Swap(true) {
				Logf("embedding failed, search falls back to keywords: %v", err)
			}
			retryUnembedded(pages, x.pages, x.vecs, newVecs)
		}
	}
	return newVecs
}

// retryUnembedded: pages whose sections couldn't be embedded are retried
// next time. A page in pages with a chunk in neither had (the vectors the
// index has) nor got (those just made) goes back to the index's, old, or
// out of pages when the index has none.
func retryUnembedded(pages, old map[string]*semPage, had, got map[string][]float32) {
	for slug, p := range pages {
		for _, c := range p.Chunks {
			_, inHad := had[c[0]]
			if _, inGot := got[c[0]]; !inHad && !inGot {
				if o := old[slug]; o != nil {
					pages[slug] = o
				} else {
					delete(pages, slug)
				}
				break
			}
		}
	}
}

// replaceState makes pages and tasks the index's (takeState), marks it
// ready and writes the cache. A sync ended by ctx leaves an index that
// wasn't ready so: it may have only a part, and a query would wait for the
// model the next sync still loads. Called with syncMu held.
func (x *Index) replaceState(ctx context.Context, pages map[string]*semPage, tasks map[string]string, taskOrder []string, newVecs map[string][]float32) {
	x.takeState(pages, tasks, taskOrder, newVecs)
	if ctx.Err() == nil {
		x.ready.Store(true)
	}
	if err := x.saveCache(); err != nil {
		Logf("could not write %s: %v", x.CachePath, err)
	}
}

// takeState makes pages and tasks the index's, with the vectors they use
// of those it had and newVecs. Called with syncMu held; it takes mu for
// the replacing alone.
func (x *Index) takeState(pages map[string]*semPage, tasks map[string]string, taskOrder []string, newVecs map[string][]float32) {
	// A task whose embedding failed keeps its hash and is retried next time.
	used := map[string]bool{}
	for _, p := range pages {
		for _, c := range p.Chunks {
			used[c[0]] = true
		}
	}
	for _, h := range tasks {
		used[h] = true
	}
	vecs := map[string][]float32{}
	for _, m := range []map[string][]float32{x.vecs, newVecs} {
		for h, v := range m {
			if used[h] {
				vecs[h] = v
			}
		}
	}
	pageVecs := map[string][]float32{}
	for slug, p := range pages {
		if v, ok := x.pageVecs[slug]; ok && x.pages[slug] == p {
			pageVecs[slug] = v
		} else if v := x.meanOf(p, vecs); v != nil {
			pageVecs[slug] = v
		}
	}
	x.mu.Lock()
	x.pages, x.vecs, x.pageVecs, x.tasks, x.taskOrder = pages, vecs, pageVecs, tasks, taskOrder
	x.gen++
	x.mu.Unlock()
}

// embedDocs: the texts' unit vectors, one per text.
func (x *Index) embedDocs(ctx context.Context, texts []string) ([][]float32, error) {
	vecs, err := x.emb.EmbedDocs(ctx, texts)
	if err == nil && len(vecs) != len(texts) {
		err = fmt.Errorf("%d vectors for %d texts", len(vecs), len(texts))
	}
	if err != nil {
		return nil, err
	}
	for i, v := range vecs {
		vecs[i] = normalize(v)
	}
	return vecs, nil
}

// embedAll embeds the texts of hashes in batches of 64 into out; on an
// error, ctx's end between two among them, out keeps the batches done.
func (x *Index) embedAll(ctx context.Context, hashes []string, texts map[string]string, out map[string][]float32) error {
	for i := 0; i < len(hashes); i += 64 {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch := hashes[i:min(i+64, len(hashes))]
		in := make([]string, len(batch))
		for j, h := range batch {
			in[j] = texts[h]
		}
		vecs, err := x.embedDocs(ctx, in)
		if err != nil {
			return err
		}
		for j, h := range batch {
			out[h] = vecs[j]
		}
	}
	return nil
}

// Start runs sync in a goroutine, now and after every poke.
func (x *Index) Start() {
	if x.started.Swap(true) {
		return
	}
	go func() {
		first := true
		for {
			first = x.safeSync(first) && first
			<-x.wake
		}
	}()
}

// safeSync: a sync whose panic is a line in the log; whether a Drop ended
// it. The first one that ran to its end says what is indexed.
func (x *Index) safeSync(first bool) (ended bool) {
	defer func() {
		if e := recover(); e != nil {
			Logf("sync failed: %v", e)
		}
	}()
	_, ended = x.sync()
	if first && !ended {
		x.mu.Lock()
		sections := 0
		for _, p := range x.pages {
			sections += len(p.Chunks)
		}
		Logf("%d pages (%d sections) and %d tasks indexed", len(x.pages), sections, len(x.tasks))
		x.mu.Unlock()
	}
	return ended
}

// Poke asks the worker to check for changed pages (it doesn't wait).
func (x *Index) Poke() {
	select {
	case x.wake <- struct{}{}:
	default:
	}
}

// ── Queries ──────────────────────────────────────────────────────────────────

func queryKey(q string) string { return strings.ToLower(strings.TrimSpace(q)) }

func (x *Index) queryVec(query string) []float32 {
	key := queryKey(query)
	x.mu.Lock()
	v := x.queries[key]
	x.mu.Unlock()
	if v != nil {
		return v
	}
	raw, err := x.emb.EmbedQuery(query)
	if err != nil {
		if !x.failed.Swap(true) {
			Logf("query embedding failed, search falls back to keywords: %v", err)
		}
		return nil
	}
	v = normalize(raw)
	x.mu.Lock()
	if len(x.queries) >= 128 {
		clear(x.queries)
	}
	x.queries[key] = v
	x.mu.Unlock()
	return v
}

// scored: the chunk rows, their scores, the task rows and theirs for the
// query, scoring every vector once per query and index generation (a
// search asks several times: pages, tasks, sections for the links). Rows
// are in the pages' A–Z order, the task app's in theirs.
func (x *Index) scored(query string) ([]chunkRow, []float64, []taskRow, []float64) {
	key := queryKey(query)
	x.mu.Lock()
	gen := x.gen
	if x.rowsGen != gen {
		x.chunkRows, x.taskRows = nil, nil
		for _, slug := range slices.Sorted(maps.Keys(x.pages)) {
			for _, c := range x.pages[slug].Chunks {
				if v, ok := x.vecs[c[0]]; ok {
					x.chunkRows = append(x.chunkRows, chunkRow{slug, c[0], c[1], v, x.pages[slug].TaskRefs})
				}
			}
		}
		for _, id := range x.taskOrder {
			if v, ok := x.vecs[x.tasks[id]]; ok {
				x.taskRows = append(x.taskRows, taskRow{id, v})
			}
		}
		x.rowsGen, x.scores = gen, map[string]queryScores{}
	}
	chunkRows, taskRows := x.chunkRows, x.taskRows
	cached, ok := x.scores[key]
	x.mu.Unlock()
	if ok && cached.gen == gen {
		return chunkRows, cached.chunk, taskRows, cached.tasks
	}
	q := x.queryVec(query)
	if q == nil {
		return nil, nil, nil, nil
	}
	cs, ts := make([]float64, len(chunkRows)), make([]float64, len(taskRows))
	for i, r := range chunkRows {
		cs[i] = dot(q, r.vec)
	}
	for i, r := range taskRows {
		ts[i] = dot(q, r.vec)
	}
	x.mu.Lock()
	if len(x.scores) >= 32 {
		clear(x.scores)
	}
	x.scores[key] = queryScores{gen, cs, ts}
	x.mu.Unlock()
	return chunkRows, cs, taskRows, ts
}

type chunkScore struct {
	row   chunkRow
	score float64
}

// searchFloor: the similarity a section needs to be a hit: the settings
// file's semantic-min-score (MinScore), else the model's floor (minScore).
func (x *Index) searchFloor() float64 {
	if x.src.MinScore != nil {
		if s := x.src.MinScore(); s != nil {
			return *s
		}
	}
	return x.minScore
}

// LookupFloor: the similarity a doc found by meaning alone needs to follow
// a short query's word matches: the model's (lookupFloors), and never under
// the search floor.
func (x *Index) LookupFloor() float64 {
	return max(x.lookupMinScore, x.searchFloor())
}

// among: takes for the pages in known (nil: every page), whatever their
// texts say.
func among(known map[string]bool) func(string, bool) bool {
	return func(slug string, _ bool) bool { return known == nil || known[slug] }
}

// chunkScores: the sections at least searchFloor similar to the query, of
// the pages takes says yes to, in row order. takes is asked with the page
// and whether the text its vectors were made of says tasks' titles (tasks:
// semPage.TaskRefs), which is so of these very vectors: asking the page as
// it is now instead would miss one saved since they were made.
func (x *Index) chunkScores(query string, takes func(slug string, tasks bool) bool) []chunkScore {
	if !x.ready.Load() || strings.TrimSpace(query) == "" {
		return nil
	}
	rows, scores, _, _ := x.scored(query)
	var out []chunkScore
	for i, r := range rows {
		if scores[i] >= x.searchFloor() && takes(r.slug, r.tasks) {
			out = append(out, chunkScore{r, scores[i]})
		}
	}
	return out
}

// search: the pages whose best section is at least minScore similar to
// the query, best first; of those in known, unless nil.
func (x *Index) search(query string, known map[string]bool, limit int) []Hit {
	return x.SearchWhere(query, among(known), limit)
}

// SearchWhere: search among the pages takes says yes to (chunkScores).
func (x *Index) SearchWhere(query string, takes func(slug string, tasks bool) bool, limit int) []Hit {
	best := map[string]*Hit{}
	var order []string
	for _, c := range x.chunkScores(query, takes) {
		if b := best[c.row.slug]; b == nil {
			best[c.row.slug] = &Hit{c.row.slug, c.score, c.row.text}
			order = append(order, c.row.slug)
		} else if c.score > b.Score {
			b.Score, b.Text = c.score, c.row.text
		}
	}
	hits := make([]Hit, len(order))
	for i, slug := range order {
		hits[i] = *best[slug]
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	return hits[:min(limit, len(hits))]
}

// SearchTasks: the tasks at least taskMinScore similar to the query (of
// those in known, unless nil), best first, as (id, score).
func (x *Index) SearchTasks(query string, known map[string]bool, limit int) []IDScore {
	if !x.ready.Load() || strings.TrimSpace(query) == "" {
		return nil
	}
	_, _, rows, scores := x.scored(query)
	var hits []IDScore
	for i, r := range rows {
		if scores[i] >= x.taskMinScore && (known == nil || known[r.id]) {
			hits = append(hits, IDScore{ID: r.id, Score: scores[i]})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	return hits[:min(limit, len(hits))]
}

// searchChunks: the sections most similar to the query, best first, as
// (key, score); several may come from one page (retrieval for an LLM wants
// passages).
func (x *Index) searchChunks(query string, known map[string]bool, limit int) []IDScore {
	return x.SearchChunksWhere(query, among(known), limit)
}

// SearchChunksWhere: searchChunks among the pages takes says yes to
// (chunkScores).
func (x *Index) SearchChunksWhere(query string, takes func(slug string, tasks bool) bool, limit int) []IDScore {
	hits := x.chunkScores(query, takes)
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	out := make([]IDScore, min(limit, len(hits)))
	for i := range out {
		out[i] = IDScore{hits[i].row.hash, hits[i].score, hits[i].row.slug}
	}
	return out
}

func (x *Index) hasContent(p *semPage) bool {
	return p != nil && p.prose >= x.relatedMinChars
}

// RelatedWhere: the pages most similar to slug (by their mean vectors),
// best first, of those takes says yes to, the page itself one of them (none
// without). Pages with little prose (relatedMinChars) take no part, either
// way. Each is asked with whether its vector is of a
// text that says tasks' titles, as chunkScores asks.
func (x *Index) RelatedWhere(slug string, takes func(slug string, tasks bool) bool, exclude map[string]bool, limit int) []IDScore {
	x.mu.Lock()
	pages, pageVecs := x.pages, x.pageVecs
	x.mu.Unlock()
	me := pageVecs[slug]
	if me == nil || !x.hasContent(pages[slug]) || !takes(slug, pages[slug].TaskRefs) {
		return nil
	}
	return x.nearest(me, pages, pageVecs, slug, takes, exclude, limit)
}

// RelatedToText is RelatedWhere for a page's text, which the index may not have
// yet (a page just written; the worker catches up later): its sections are
// embedded now, those the index knows reused. None for little prose, or
// when embedding fails.
func (x *Index) RelatedToText(slug, content string, known, exclude map[string]bool, limit int) []IDScore {
	if !x.ready.Load() {
		return nil
	}
	title, body := x.src.Text(content, slug)
	var chunks []string
	prose := 0
	for _, s := range ChunkSections(body, MaxChunkChars) {
		c := ChunkText(s.Path, s.Body)
		chunks = append(chunks, c)
		prose += proseChars(c)
	}
	if prose < x.relatedMinChars {
		return nil
	}
	x.mu.Lock()
	pages, vecs, pageVecs := x.pages, x.vecs, x.pageVecs
	x.mu.Unlock()
	keys := make([]string, len(chunks))
	var missing, texts []string
	for i, c := range chunks {
		keys[i] = ChunkKey(title, c)
		if _, ok := vecs[keys[i]]; !ok {
			missing = append(missing, keys[i])
			texts = append(texts, strings.TrimSpace(title+"\n"+c))
		}
	}
	fresh := map[string][]float32{}
	if len(missing) > 0 {
		got, err := x.embedDocs(context.Background(), texts)
		if err != nil {
			Logf("embedding failed, no related pages for %s: %v", slug, err)
			return nil
		}
		for i, h := range missing {
			fresh[h] = got[i]
		}
	}
	all := make([][]float32, len(keys))
	for i, h := range keys {
		if v, ok := vecs[h]; ok {
			all[i] = v
		} else {
			all[i] = fresh[h]
		}
	}
	me := meanVec(all)
	if me == nil {
		return nil
	}
	return x.nearest(me, pages, pageVecs, slug, among(known), exclude, limit)
}

func (x *Index) nearest(me []float32, pages map[string]*semPage, pageVecs map[string][]float32,
	slug string, takes func(slug string, tasks bool) bool, exclude map[string]bool, limit int) []IDScore {
	var scored []IDScore
	for _, other := range slices.Sorted(maps.Keys(pageVecs)) {
		if other == slug || exclude[other] || !x.hasContent(pages[other]) || !takes(other, pages[other].TaskRefs) {
			continue
		}
		if s := dot(me, pageVecs[other]); s >= x.relatedMinScore {
			scored = append(scored, IDScore{ID: other, Score: s})
		}
	}
	sort.SliceStable(scored, func(i, j int) bool { return scored[i].Score > scored[j].Score })
	return scored[:min(limit, len(scored))]
}
