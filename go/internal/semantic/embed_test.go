package semantic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/mdtext"
)

// The semantic index (embed.go), with the tests' fake embedder (as
// tests/semantic.py's): words map to a few "concepts", so texts sharing no
// words can still be similar.

var testConcepts = map[string]int{
	"backup": 0, "remote": 0, "push": 0, "copy": 0, "git": 0,
	"car": 1, "repair": 1, "werkstatt": 1, "mechaniker": 1, "bremsen": 1, "golf": 1,
	"sleep": 2, "bed": 2, "tired": 2, "evening": 2, "routine": 2,
	"money": 3, "budget": 3, "rent": 3, "savings": 3, "insurance": 3,
}

// recorder is the concept embedder, keeping every text it embeds as a
// document.
type recorder struct {
	conceptEmbedder
	calls []string
}

func (r *recorder) EmbedDocs(ctx context.Context, texts []string) ([][]float32, error) {
	vecs, err := r.conceptEmbedder.EmbedDocs(ctx, texts)
	if err == nil {
		r.calls = append(r.calls, texts...)
	}
	return vecs, err
}

func newRecorder() *recorder {
	return &recorder{conceptEmbedder: conceptEmbedder{name: "fake:concepts", model: "fake", concepts: testConcepts, dim: 4}}
}

// testWiki: a folder of pages for the index to read, slug.md each, as a
// wiki's are.
type testWiki struct{ dir string }

// newTestWiki: a folder of its own for the test, with these pages (slug →
// text).
func newTestWiki(t *testing.T, pages map[string]string) *testWiki {
	t.Helper()
	wk := &testWiki{t.TempDir()}
	for slug, text := range pages {
		putPage(t, wk, slug, text)
	}
	return wk
}

// source: what a wiki would hand the index of the folder: its pages, each
// titled by its "# " heading (the wiki's own texts, SemanticText, are
// package main's to test), a [[task:…]] as a reference to a task, and the
// tasks of tasks; no settings, so the floor is the index's own.
func (wk *testWiki) source(tasks func() []Task) Source {
	return Source{
		Files: func() (map[string]File, []string, func(string) bool, error) {
			current := map[string]File{}
			var order []string
			names, _ := filepath.Glob(filepath.Join(wk.dir, "*.md"))
			for _, p := range names {
				st, err := os.Stat(p)
				if err != nil {
					continue
				}
				slug := strings.TrimSuffix(filepath.Base(p), ".md")
				current[slug] = File{p, fmt.Sprintf("%d/%d", st.ModTime().UnixNano(), st.Size())}
				order = append(order, slug)
			}
			return current, order, func(string) bool { return false }, nil
		},
		ReadText: func(path string) (string, error) {
			b, err := os.ReadFile(path)
			return string(b), err
		},
		Text: func(content, slug string) (string, string) {
			return mdtext.PageTitle(content, slug), mdtext.StripH1(content)
		},
		TaskRefs: func(content string) bool { return strings.Contains(content, "[[task:") },
		Tasks: func() ([]Task, bool) {
			if tasks == nil {
				return nil, true
			}
			return tasks(), true
		},
	}
}

func cachePath(wk *testWiki) string {
	return filepath.Join(wk.dir, ".zone", "index", "embeddings.json")
}

func testIndex(wk *testWiki, emb Embedder, tasks func() []Task) *Index {
	return NewIndex(emb, cachePath(wk), wk.source(tasks), 0.5, 0.5, 0.5, 0)
}

var semanticPages = map[string]string{
	"git-remote": "# Git remote\n\nSet ZONE_GIT_REMOTE, then push to copy every commit.\n",
	"golf":       "# Golf\n\n## Werkstatt\n\nTermin beim Mechaniker, Bremsen quietschen.\n",
	"evening":    "# Evening routine\n\nNo screens late, bed by eleven.\n",
	"money":      "# Budget\n\nRent and savings.\n",
}

func putPage(t *testing.T, wk *testWiki, slug, text string) string {
	t.Helper()
	p := filepath.Join(wk.dir, slug+".md")
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	// A later mtime than the last write's, however coarse the clock.
	later := time.Now().Add(time.Duration(len(text)) * time.Second)
	_ = os.Chtimes(p, later, later)
	return p
}

func hitSlugs(hits []Hit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Slug)
	}
	return out
}

func ids(hits []IDScore) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.ID)
	}
	return out
}

func TestSemanticSearch(t *testing.T) {
	wk := newTestWiki(t, semanticPages)
	x := testIndex(wk, newRecorder(), nil)
	if x.ready.Load() || len(x.search("car", nil, 30)) > 0 {
		t.Fatal("ready before the first sync")
	}
	if !x.Sync() {
		t.Fatal("first sync changed nothing")
	}
	if got := hitSlugs(x.search("car repair", nil, 30)); !reflect.DeepEqual(got, []string{"golf"}) {
		t.Errorf("car repair: %v", got)
	}
	if h := x.search("car repair", nil, 30); h[0].Text != "Werkstatt\nTermin beim Mechaniker, Bremsen quietschen." {
		t.Errorf("its section: %q", h[0].Text)
	}
	if len(x.search("xqzt blorf", nil, 30)) > 0 {
		t.Error("nonsense found something")
	}
	if len(x.search("car repair", map[string]bool{"money": true}, 30)) > 0 {
		t.Error("known didn't filter")
	}
}

func TestSemanticSyncEmbedsOnlyWhatChanged(t *testing.T) {
	wk := newTestWiki(t, map[string]string{"long": "# Long\n\n## One\n\nFirst.\n\n## Two\n\nSecond.\n"})
	r := newRecorder()
	x := testIndex(wk, r, nil)
	x.Sync()
	r.calls = nil
	if x.Sync() || r.calls != nil {
		t.Fatalf("unchanged pages: sync changed something, embedded %q", r.calls)
	}
	putPage(t, wk, "long", "# Long\n\n## One\n\nFirst.\n\n## Two\n\nChanged.\n")
	if !x.Sync() || !reflect.DeepEqual(r.calls, []string{"Long\nTwo\nChanged."}) {
		t.Errorf("embedded %q", r.calls)
	}
	os.Remove(filepath.Join(wk.dir, "long.md"))
	x.Sync()
	if _, ok := x.pageVecs["long"]; ok {
		t.Error("a deleted page kept its vector")
	}
}

func TestSemanticCache(t *testing.T) {
	wk := newTestWiki(t, semanticPages)
	testIndex(wk, newRecorder(), nil).Sync()

	r := newRecorder()
	fresh := testIndex(wk, r, nil)
	if !fresh.ready.Load() || hitSlugs(fresh.search("car repair", nil, 30))[0] != "golf" || fresh.Sync() || r.calls != nil {
		t.Errorf("the cache wasn't used: ready %v, embedded %q", fresh.ready.Load(), r.calls)
	}

	// As Python reads it: version, chunking, model, pages with mtime and
	// [hash, text] chunks, vectors base64 float32.
	var c map[string]any
	b, _ := os.ReadFile(cachePath(wk))
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if c["version"] != 1.0 || c["chunking"] != 2.0 || c["model"] != "fake:concepts" {
		t.Errorf("cache header: %v %v %v", c["version"], c["chunking"], c["model"])
	}
	golf := c["pages"].(map[string]any)["golf"].(map[string]any)
	chunk := golf["chunks"].([]any)[0].([]any)
	if chunk[0] != ChunkKey("Golf", "Werkstatt\nTermin beim Mechaniker, Bremsen quietschen.") {
		t.Errorf("golf's chunk: %v", chunk)
	}
	if v, _ := decodeVec(c["vectors"].(map[string]any)[chunk[0].(string)].(string)); !reflect.DeepEqual(v, []float32{0, 1, 0, 0}) {
		t.Errorf("golf's vector: %v", v)
	}

	// Another model's cache is not used.
	other := newRecorder()
	other.name = "fake:other"
	o := testIndex(wk, other, nil)
	if o.ready.Load() {
		t.Error("another model's cache used")
	}
	o.Sync()
	if other.calls == nil {
		t.Error("nothing embedded for another model")
	}

	// A corrupt one is ignored and written anew.
	os.WriteFile(cachePath(wk), []byte("{not json"), 0o666)
	if x := testIndex(wk, newRecorder(), nil); x.ready.Load() {
		t.Error("corrupt cache used")
	} else if x.Sync(); !strings.Contains(readFile(t, cachePath(wk)), `"model":"fake:concepts"`) {
		t.Error("cache not rewritten")
	}
}

func readFile(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A cache whose pages don't say whether they had a [[task:…]] (an earlier
// Zonewiki's) keeps its vectors, and every page is read again for it: a
// page's vectors that say tasks' titles are for who sees tasks alone.
func TestSemanticCacheWithoutThePagesTaskRefs(t *testing.T) {
	pages := maps.Clone(semanticPages)
	pages["plan"] = "# Plan\n\nBremsen, see [[task:a1b2c3d4]].\n"
	wk := newTestWiki(t, pages)
	x := testIndex(wk, newRecorder(), nil)
	x.Sync()
	if !x.pages["plan"].TaskRefs || x.pages["golf"].TaskRefs {
		t.Fatalf("plan refers to a task (%v), golf to none (%v)", x.pages["plan"].TaskRefs, x.pages["golf"].TaskRefs)
	}
	plain := func(slug string, tasks bool) bool { return !tasks }
	if got := hitSlugs(x.SearchWhere("car repair", plain, 30)); !reflect.DeepEqual(got, []string{"golf"}) {
		t.Errorf("car repair without the pages that say tasks: %v", got)
	}
	if got := hitSlugs(x.search("car repair", nil, 30)); !reflect.DeepEqual(got, []string{"golf", "plan"}) {
		t.Errorf("car repair: %v", got)
	}
	if got := ids(x.RelatedWhere("golf", plain, nil, 5)); len(got) != 0 || len(x.RelatedWhere("plan", plain, nil, 5)) != 0 {
		t.Errorf("related to golf without the pages that say tasks: %v", got)
	}
	if got := ids(x.Related("golf", nil, nil, 5)); !reflect.DeepEqual(got, []string{"plan"}) {
		t.Errorf("related to golf: %v", got)
	}

	var c map[string]any
	json.Unmarshal([]byte(readFile(t, cachePath(wk))), &c)
	if c["task_refs"] != true || c["pages"].(map[string]any)["plan"].(map[string]any)["task_refs"] != true {
		t.Fatalf("the cache doesn't say which pages refer to tasks: %v", c["task_refs"])
	}
	delete(c, "task_refs")
	delete(c["pages"].(map[string]any)["plan"].(map[string]any), "task_refs")
	b, _ := json.Marshal(c)
	os.WriteFile(cachePath(wk), b, 0o666)
	r := newRecorder()
	fresh := testIndex(wk, r, nil)
	if fresh.ready.Load() {
		t.Error("ready with pages that don't say whether they refer to tasks")
	}
	fresh.Sync()
	if r.calls != nil {
		t.Errorf("embedded %q: the texts are unchanged", r.calls)
	}
	if p := fresh.pages["plan"]; p == nil || !p.TaskRefs || fresh.pages["golf"] == nil || fresh.pages["golf"].TaskRefs {
		t.Errorf("after the pages were read again: plan %+v", p)
	}
	if got := hitSlugs(fresh.SearchWhere("car repair", plain, 30)); !reflect.DeepEqual(got, []string{"golf"}) {
		t.Errorf("car repair without the pages that say tasks, after: %v", got)
	}
}

// A cache of an older chunking keeps its vectors but re-chunks every page.
func TestSemanticCacheOfAnOlderChunking(t *testing.T) {
	wk := newTestWiki(t, semanticPages)
	testIndex(wk, newRecorder(), nil).Sync()
	var c map[string]any
	json.Unmarshal([]byte(readFile(t, cachePath(wk))), &c)
	c["chunking"] = chunking - 1
	c["pages"].(map[string]any)["golf"].(map[string]any)["chunks"] = [][]string{{"stale-key", "Werkstatt"}}
	b, _ := json.Marshal(c)
	os.WriteFile(cachePath(wk), b, 0o666)
	r := newRecorder()
	fresh := testIndex(wk, r, nil)
	if fresh.ready.Load() {
		t.Error("ready with no pages")
	}
	fresh.Sync()
	if r.calls != nil {
		t.Errorf("embedded %q: the texts are unchanged", r.calls)
	}
	keys := map[string]bool{} // the pages' chunks as they are cut now
	src := wk.source(nil)
	files, _, _, _ := src.Files()
	for slug, f := range files {
		content, _ := src.ReadText(f.Path)
		for _, c := range semanticChunks(src.Text(content, slug)) {
			keys[c[0]] = true
		}
	}
	hits := fresh.searchChunks("car repair", nil, 30)
	if len(hits) == 0 || !keys[hits[0].ID] {
		t.Errorf("hits %v", hits)
	}
}

func TestSemanticEmbeddingFailure(t *testing.T) {
	wk := newTestWiki(t, semanticPages)
	r := newRecorder()
	x := testIndex(wk, r, nil)
	x.Sync()
	r.fail = true
	putPage(t, wk, "garage", "# Garage\n\nMechaniker und Bremsen.\n")
	x.Sync()
	if _, ok := x.pageVecs["golf"]; !ok || x.pages["garage"] != nil || !x.Failing() {
		t.Error("a failure lost old vectors or kept the new page")
	}
	if len(x.search("repair the car", nil, 30)) > 0 {
		t.Error("a query that can't be embedded found something")
	}
	r.fail = false
	putPage(t, wk, "garage", "# Garage\n\nMechaniker und Bremsen!\n")
	x.Sync()
	if got := hitSlugs(x.search("car repair", nil, 30)); !reflect.DeepEqual(got, []string{"garage", "golf"}) || x.Failing() {
		t.Errorf("retried: %v, failing %v", got, x.Failing())
	}
}

// What a sync wants embedded: no hash it has a vector for, each other hash
// once, in the order first wanted, with the text it was wanted with last.
func TestEmbedTodoWantsWhatHasNoVector(t *testing.T) {
	todo := &embedTodo{have: map[string][]float32{"a": {1}}, texts: map[string]string{}}
	todo.want("b", "B")
	todo.want("a", "A")
	todo.want("c", "C")
	todo.want("b", "B again")
	if !reflect.DeepEqual(todo.order, []string{"b", "c"}) ||
		!reflect.DeepEqual(todo.texts, map[string]string{"b": "B again", "c": "C"}) {
		t.Errorf("order %q, texts %q", todo.order, todo.texts)
	}
}

// After a failed embedding, a page with a section that has no vector goes
// back to the index's version, or out when the index had none; a page
// whose every section has one, old or new, stays as read.
func TestRetryUnembedded(t *testing.T) {
	page := func(hashes ...string) *semPage {
		p := &semPage{}
		for _, h := range hashes {
			p.Chunks = append(p.Chunks, [2]string{h, ""})
		}
		return p
	}
	oldChanged := page("o")
	done, changed, added := page("had", "got"), page("had", "lost"), page("lost")
	pages := map[string]*semPage{"done": done, "changed": changed, "added": added}
	old := map[string]*semPage{"changed": oldChanged}
	retryUnembedded(pages, old, map[string][]float32{"had": {1}}, map[string][]float32{"got": {1}})
	if want := map[string]*semPage{"done": done, "changed": oldChanged}; !maps.Equal(pages, want) {
		t.Errorf("pages %v, want %v", pages, want)
	}
}

// Related: RelatedWhere among the pages known (nil: all).
func (x *Index) Related(slug string, known, exclude map[string]bool, limit int) []IDScore {
	return x.RelatedWhere(slug, among(known), exclude, limit)
}

func TestSemanticRelated(t *testing.T) {
	wk := newTestWiki(t, semanticPages)
	r := newRecorder()
	x := testIndex(wk, r, nil)
	putPage(t, wk, "brakes", "# Brakes\n\nBremsen beim Mechaniker.\n")
	x.Sync()
	if got := ids(x.Related("golf", nil, nil, 5)); !reflect.DeepEqual(got, []string{"brakes"}) {
		t.Errorf("related: %v", got)
	}
	if len(x.Related("golf", nil, map[string]bool{"brakes": true}, 5)) > 0 {
		t.Error("exclude ignored")
	}

	os.Remove(filepath.Join(wk.dir, "brakes.md"))
	x.Sync()
	text := "# Brakes\n\nBremsen beim Mechaniker.\n"
	if got := ids(x.RelatedToText("brakes", text, nil, nil, 5)); !reflect.DeepEqual(got, []string{"golf"}) {
		t.Errorf("relatedToText: %v", got)
	}
	before := len(r.calls)
	x.RelatedToText("brakes", text, nil, nil, 5)
	if len(r.calls) != before+1 {
		t.Errorf("embedded %q: its section, not the whole wiki", r.calls[before:])
	}
	if got := ids(x.RelatedToText("x", "# Sleep\n\nTired in bed.\n", nil, nil, 5)); !reflect.DeepEqual(got, []string{"evening"}) {
		t.Errorf("sleep: %v", got)
	}
	if len(x.RelatedToText("x", "# Notes\n\nNothing in particular.\n", nil, nil, 5)) > 0 {
		t.Error("nothing similar, yet related")
	}
	r.fail = true
	if len(x.RelatedToText("brakes", text, nil, nil, 5)) > 0 {
		t.Error("related despite failing")
	}
}

// Thin pages and link hubs neither get a Related list nor appear in one.
func TestSemanticRelatedNeedsProse(t *testing.T) {
	long := strings.Repeat("Werkstatt beim Mechaniker, Bremsen quietschen, Termin am Dienstag. ", 3)
	var hub []string
	for i := range 10 {
		hub = append(hub, "- [[Werkstatt Mechaniker "+string(rune('0'+i))+"]]\n- [Bremsen](golf-x.md)")
	}
	wk := newTestWiki(t, map[string]string{
		"golf": "# Golf\n\n" + long + "\n", "brakes": "# Brakes\n\n" + long + "\n",
		"garage": "# Garage\n\nMechaniker.\n",
		"index":  "# Home\n\n" + strings.Join(hub, "\n") + "\n- https://example.com/werkstatt/mechaniker\n",
	})
	x := NewIndex(newRecorder(), cachePath(wk), wk.source(nil), 0.5, 0.5, 0.5, RelatedMinChars)
	x.Sync()
	if got := ids(x.Related("golf", nil, nil, 5)); !reflect.DeepEqual(got, []string{"brakes"}) {
		t.Errorf("golf: %v", got)
	}
	if len(x.Related("garage", nil, nil, 5)) > 0 || len(x.Related("index", nil, nil, 5)) > 0 {
		t.Error("a thin page or hub got a list")
	}
	if got := hitSlugs(x.search("car repair", nil, 30)); !reflect.DeepEqual(got, []string{"brakes", "garage", "golf", "index"}) {
		t.Errorf("search: %v", got)
	}
}

func TestProseChars(t *testing.T) {
	for text, want := range map[string]int{
		"- [[People and Teams]]\n- [Projects]\n- ![img]\n- https://x.org/a": 0,
		"See [[State]] for the plan, ok?":                                   len("Seefortheplanok"),
		"Werkstatt_2026":                                                    len("Werkstatt2026"),
	} {
		if got := proseChars(text); got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
}

func TestSemanticTasks(t *testing.T) {
	wk := newTestWiki(t, map[string]string{"index": "# Home\n"})
	tasks := []Task{semTaskOf("t1", "Book the Werkstatt"), semTaskOf("t2", "Buy milk"), semTaskOf("t3", "Evening routine: bed early")}
	r := newRecorder()
	x := testIndex(wk, r, func() []Task { return tasks })
	x.Sync()
	if got := ids(x.SearchTasks("car repair", nil, 30)); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Errorf("car repair: %v", got)
	}
	if len(x.SearchTasks("xqzt", nil, 30)) > 0 || len(x.SearchTasks("car repair", map[string]bool{"t2": true}, 30)) > 0 {
		t.Error("nonsense or a filtered task found")
	}
	r.calls = nil
	if x.Sync() || r.calls != nil {
		t.Error("unchanged tasks cost something")
	}
	tasks = []Task{semTaskOf("t1", "Book the Werkstatt"), semTaskOf("t2", "Buy oat milk")}
	if !x.Sync() || !reflect.DeepEqual(r.calls, []string{"Buy oat milk"}) || len(x.tasks) != 2 {
		t.Errorf("embedded %q, tasks %v", r.calls, x.tasks)
	}
	// One whose text can't be read is left for the next sync, nothing kept under its hash.
	late, read := semTaskOf("t4", "Repair the car"), false
	tasks = append(tasks, Task{late.ID, late.Hash, func() string {
		if !read {
			return ""
		}
		return late.Text()
	}})
	if x.Sync() || x.vecs[late.Hash] != nil || len(x.taskOrder) != 2 {
		t.Errorf("unread: tasks %v", x.tasks)
	}
	read = true
	if got := ids(x.SearchTasks("golf", nil, 30)); !x.Sync() || len(got) != 1 || len(x.SearchTasks("golf", nil, 30)) != 2 {
		t.Errorf("read again: tasks %v, before it golf found %v", x.tasks, got)
	}
	tasks = tasks[:2]
	x.Sync()
	r2 := newRecorder()
	fresh := testIndex(wk, r2, func() []Task { return tasks })
	if fresh.Sync() || r2.calls != nil || ids(fresh.SearchTasks("car repair", nil, 30))[0] != "t1" {
		t.Error("not cached across restarts")
	}

	// A task under its own floor; one that failed is retried.
	floor := NewIndex(newRecorder(), filepath.Join(t.TempDir(), "c.json"),
		wk.source(func() []Task { return []Task{semTaskOf("t1", "Werkstatt and milk and bed")} }), 0.5, 0.5, 0.9, 0)
	floor.Sync()
	if len(floor.SearchTasks("car repair", nil, 30)) > 0 {
		t.Error("found under the task floor")
	}
	failing := newRecorder()
	failing.fail = true
	f := NewIndex(failing, filepath.Join(t.TempDir(), "c.json"), wk.source(func() []Task { return tasks }), 0.5, 0.5, 0.5, 0)
	f.Sync()
	if len(f.SearchTasks("car repair", nil, 30)) > 0 {
		t.Error("found while failing")
	}
	failing.fail = false
	f.queries = map[string][]float32{}
	f.Sync()
	if got := ids(f.SearchTasks("car repair", nil, 30)); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Errorf("retried: %v", got)
	}
}

func TestSemanticWorker(t *testing.T) {
	wk := newTestWiki(t, semanticPages)
	x := testIndex(wk, newRecorder(), nil)
	x.Start()
	waitFor(t, func() bool { return x.ready.Load() })
	putPage(t, wk, "brakes", "# Brakes\n\nBremsen beim Mechaniker.\n")
	x.Poke()
	waitFor(t, func() bool {
		x.mu.Lock()
		defer x.mu.Unlock()
		return x.pages["brakes"] != nil
	})
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal("timed out")
}

func TestSemanticSettings(t *testing.T) {
	for _, v := range []string{"", "off", "0", "no", "false"} {
		if m, err := ParseSpec(v); m != "" || err != nil {
			t.Errorf("%q: %q %v", v, m, err)
		}
	}
	for _, v := range []string{"on", " ON ", "1", "true", "yes"} {
		if m, err := ParseSpec(v); m != defaultModel || err != nil {
			t.Errorf("%q: %q %v", v, m, err)
		}
	}
	if _, err := ParseSpec("bogus:x"); err == nil || err.Error() != "ZONE_SEMANTIC_SEARCH: expected on or off, got \"bogus:x\"" {
		t.Errorf("bogus: %v", err)
	}
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if ModelDir(env(map[string]string{"ZONE_MODEL_DIR": "/opt/zonewiki-model"})) != "/opt/zonewiki-model" {
		t.Error("ZONE_MODEL_DIR ignored")
	}
	// The cache: ~/.cache/zonewiki, per revision.
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got, want := ModelDir(env(nil)), filepath.Join(home, ".cache/zonewiki/jinaai--jina-embeddings-v2-base-de@3f9eede87572"); got != want {
		t.Errorf("model dir %s, want %s", got, want)
	}
	// The model's floors, as package main's SemanticFromEnv makes its index.
	x := NewIndex(NewModelEmbedder(ModelDir(env(nil))), filepath.Join(t.TempDir(), "c.json"), Source{},
		math.NaN(), math.NaN(), math.NaN(), RelatedMinChars)
	if x.minScore != 0.25 || x.relatedMinScore != 0.25 || x.taskMinScore != 0.3 || x.lookupMinScore != 0.4 {
		t.Errorf("index %+v", x)
	}
	if NewIndex(newRecorder(), filepath.Join(t.TempDir(), "c.json"), Source{}, math.NaN(), math.NaN(), math.NaN(), 0).minScore != 0.4 {
		t.Error("another model's floors aren't the default's")
	}
}

func TestVectorCodec(t *testing.T) {
	v := []float32{0.5, -1.25, 3e-8, 0}
	// As Python's array("f", v).tobytes(), base64.
	if s := encodeVec(v); s != "AAAAPwAAoL9Z2QAzAAAAAA==" {
		t.Errorf("encoded %s", s)
	}
	back, err := decodeVec(encodeVec(v))
	if err != nil || !reflect.DeepEqual(back, v) {
		t.Errorf("round trip: %v %v", back, err)
	}
	if got := normalize([]float32{3, 4}); !reflect.DeepEqual(got, []float32{0.6, 0.8}) {
		t.Errorf("normalize: %v", got)
	}
	if got := normalize([]float32{0, 0}); !reflect.DeepEqual(got, []float32{0, 0}) {
		t.Errorf("normalize zero: %v", got)
	}
}

// chunks: a text's sections as embedded, heading path then text.
func chunks(text string, maxChars int) []string {
	var out []string
	for _, s := range ChunkSections(text, maxChars) {
		out = append(out, ChunkText(s.Path, s.Body))
	}
	return out
}

func TestChunkPage(t *testing.T) {
	if got := chunks("Intro text.\n\n## Setup\n\nDo this.\n\n### Detail\n\nAnd that.\n", MaxChunkChars); !reflect.DeepEqual(got,
		[]string{"Intro text.", "Setup\nDo this.", "Setup › Detail\nAnd that."}) {
		t.Errorf("headings: %q", got)
	}
	if got := chunks("## Empty\n\n## Full\n\nText.\n", MaxChunkChars); !reflect.DeepEqual(got, []string{"Full\nText."}) {
		t.Errorf("empty sections: %q", got)
	}
	// A fence closes only on its own kind: a ```python line inside a
	// ```` block doesn't, and the "# comment" after it is no heading.
	var heads []string
	for _, s := range ChunkSections("## Example\n\n````md\n```python\n# not a heading\n```\n````\n\n## Next\n\nText.\n", MaxChunkChars) {
		heads = append(heads, s.Heading)
	}
	if !reflect.DeepEqual(heads, []string{"Example", "Next"}) {
		t.Errorf("fence: %q", heads)
	}
	// A long section is split at paragraphs, one huge paragraph cut.
	var paras []string
	for i := range 10 {
		paras = append(paras, "Paragraph "+strconv.Itoa(i)+" "+strings.Repeat("word ", 30))
	}
	got := chunks("## Long\n\n"+strings.Join(paras, "\n\n"), 400)
	if len(got) < 2 || strings.Count(strings.Join(got, ""), "Paragraph") != 10 {
		t.Errorf("long section: %q", got)
	}
	for _, c := range got {
		if !strings.HasPrefix(c, "Long\n") || len([]rune(c)) > 400+len("Long\n") {
			t.Errorf("long section's chunk %q", c)
		}
	}
	got = chunks(strings.Repeat("x ", 1000), 300)
	if len(got) < 2 {
		t.Errorf("huge paragraph: %q", got)
	}
	for _, c := range got {
		if len([]rune(c)) > 300 {
			t.Errorf("huge paragraph's chunk of %d", len([]rune(c)))
		}
	}
	got = chunks("See [the docs](https://example.com/page) and ![img](/_assets/a.png).", MaxChunkChars)
	if strings.Contains(got[0], "example.com") || strings.Contains(got[0], "_assets") || !strings.Contains(got[0], "the docs") {
		t.Errorf("links: %q", got)
	}
}

// The settings' floor (Source.MinScore) overrides the model's, asked at
// each query, so a reload of the settings is seen.
func TestSearchFloor(t *testing.T) {
	var score *float64
	x := NewIndex(newRecorder(), filepath.Join(t.TempDir(), "c.json"), Source{MinScore: func() *float64 { return score }},
		math.NaN(), math.NaN(), math.NaN(), 0)
	if x.searchFloor() != 0.4 {
		t.Errorf("default %v", x.searchFloor())
	}
	set := 0.7
	score = &set
	if x.searchFloor() != 0.7 || x.LookupFloor() != 0.7 {
		t.Errorf("set %v, lookup %v", x.searchFloor(), x.LookupFloor())
	}
}

// semTaskOf: a task for the semantic index with this text.
func semTaskOf(id, text string) Task {
	return Task{id, SHA1Hex(text), func() string { return text }}
}

// Search's chunks and the names of sections tasks link to: the same headings.
func TestChunksGoByTheParser(t *testing.T) {
	got := ChunkSections("Intro\n\nTwo\nlines\n---\n\nbody\n\n   ## Indented\n\nmore\n\n##\u00a0no heading\n\n<!--\n## hidden\n-->\n", MaxChunkChars)
	want := []ChunkSection{
		{"", "Intro", 0, ""},
		{"Two lines", "body", 2, "Two lines"},
		{"Indented", "more\n\n##\u00a0no heading\n\n<!--\n## hidden\n-->", 2, "Indented"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestSplitLong(t *testing.T) {
	long := ""
	for i := 0; i < 30; i++ {
		long += "wörd "
	}
	eight := "wörd wörd wörd wörd wörd wörd wörd wörd"
	got := splitLong("short\n\n  \n"+long, 40) // Python's: embed._split_long
	want := []string{"short", eight, eight, eight, "wörd wörd wörd wörd wörd wörd"}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %q, want %q", i, got[i], want[i])
		}
	}
}

// A sync whose pages couldn't be listed as a whole keeps the index as it
// is: an empty listing would have dropped every page.
func TestSemanticSyncKeepsTheIndexWhereThePagesCantBeListed(t *testing.T) {
	wk := newTestWiki(t, semanticPages)
	src := wk.source(nil)
	files := src.Files
	failing := false
	src.Files = func() (map[string]File, []string, func(string) bool, error) {
		if failing {
			return map[string]File{}, nil, nil, errors.New("the wiki's folder can't be read")
		}
		return files()
	}
	x := NewIndex(newRecorder(), cachePath(wk), src, 0.5, 0.5, 0.5, 0)
	x.Sync()
	failing = true
	if x.Sync() {
		t.Error("a failed listing changed the index")
	}
	if got := hitSlugs(x.search("car repair", nil, 30)); !reflect.DeepEqual(got, []string{"golf"}) {
		t.Errorf("car repair after a failed listing: %v", got)
	}
}

// A page whose being there can't be told keeps its place and vectors, and
// so does a task where not all tasks could be read; nothing is embedded
// for that, nor when they are listed again. One gone from a listing that
// was whole goes.
func TestASyncKeepsWhatCantBeToldGone(t *testing.T) {
	wk := newTestWiki(t, semanticPages)
	tasks := []Task{semTaskOf("a", "alpha"), semTaskOf("b", "beta")}
	src := wk.source(nil)
	files := src.Files
	away, told := "", true
	src.Files = func() (map[string]File, []string, func(string) bool, error) {
		current, order, _, err := files()
		delete(current, away)
		order = slices.DeleteFunc(order, func(slug string) bool { return slug == away })
		return current, order, func(slug string) bool { return !told && slug == away }, err
	}
	src.Tasks = func() ([]Task, bool) {
		if away != "" {
			return tasks[1:], told
		}
		return tasks, true
	}
	r := newRecorder()
	x := NewIndex(r, cachePath(wk), src, 0.5, 0.5, 0.5, 0)
	x.Sync()
	pages, calls := len(x.pages), len(r.calls)
	away = slices.Sorted(maps.Keys(x.pages))[0]
	told = false
	if x.Sync() || len(x.pages) != pages || x.tasks["a"] != SHA1Hex("alpha") {
		t.Errorf("unread: %d pages of %d, tasks %v", len(x.pages), pages, x.tasks)
	}
	tasks[1] = semTaskOf("b", "gamma") // a task that changed meanwhile is taken, the other stays beside it
	if !x.Sync() || x.tasks["a"] != SHA1Hex("alpha") || x.tasks["b"] != SHA1Hex("gamma") || !slices.Equal(x.taskOrder, []string{"b", "a"}) || len(r.calls) != calls+1 {
		t.Errorf("a change beside it: tasks %v in the order %v, %d calls", x.tasks, x.taskOrder, len(r.calls)-calls)
	}
	was := away
	away = ""
	x.Sync()
	if len(r.calls) != calls+1 {
		t.Error("embedded again as it was back")
	}
	away, told = was, true
	if !x.Sync() || len(x.pages) != pages-1 || x.tasks["a"] != "" {
		t.Errorf("gone: %d pages, tasks %v", len(x.pages), x.tasks)
	}
}
