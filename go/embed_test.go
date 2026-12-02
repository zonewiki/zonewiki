package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/textsearch"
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

func (r *recorder) EmbedDocs(texts []string) ([][]float32, error) {
	vecs, err := r.conceptEmbedder.EmbedDocs(texts)
	if err == nil {
		r.calls = append(r.calls, texts...)
	}
	return vecs, err
}

func newRecorder() *recorder {
	return &recorder{conceptEmbedder: conceptEmbedder{name: "fake:concepts", model: "fake", concepts: testConcepts, dim: 4}}
}

func cachePath(wk *Wiki) string {
	return filepath.Join(wk.cfg.Data, ".zone", "index", "embeddings.json")
}

func testIndex(wk *Wiki, emb embedder, tasks func() []semTask) *semanticIndex {
	return newSemanticIndex(emb, cachePath(wk), testSource(wk, tasks), 0.5, 0.5, 0.5, 0)
}

// testSource: what the wiki hands the index, its tasks those of tasks.
func testSource(wk *Wiki, tasks func() []semTask) semSource {
	src := wk.semanticSource()
	src.Tasks = tasks
	return src
}

var semanticPages = map[string]string{
	"git-remote": "# Git remote\n\nSet ZONE_GIT_REMOTE, then push to copy every commit.\n",
	"golf":       "# Golf\n\n## Werkstatt\n\nTermin beim Mechaniker, Bremsen quietschen.\n",
	"evening":    "# Evening routine\n\nNo screens late, bed by eleven.\n",
	"money":      "# Budget\n\nRent and savings.\n",
}

func putPage(t *testing.T, wk *Wiki, slug, text string) string {
	t.Helper()
	p := filepath.Join(wk.cfg.Data, slug+".md")
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	// A later mtime than the last write's, however coarse the clock.
	later := time.Now().Add(time.Duration(len(text)) * time.Second)
	_ = os.Chtimes(p, later, later)
	return p
}

func hitSlugs(hits []semHit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Slug)
	}
	return out
}

func ids(hits []idScore) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.ID)
	}
	return out
}

func TestSemanticSearch(t *testing.T) {
	wk := testWiki(t, semanticPages)
	x := testIndex(wk, newRecorder(), nil)
	if x.ready.Load() || len(x.search("car", nil, 30)) > 0 {
		t.Fatal("ready before the first sync")
	}
	if !x.sync() {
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
	wk := testWiki(t, map[string]string{"long": "# Long\n\n## One\n\nFirst.\n\n## Two\n\nSecond.\n"})
	r := newRecorder()
	x := testIndex(wk, r, nil)
	x.sync()
	r.calls = nil
	if x.sync() || r.calls != nil {
		t.Fatalf("unchanged pages: sync changed something, embedded %q", r.calls)
	}
	putPage(t, wk, "long", "# Long\n\n## One\n\nFirst.\n\n## Two\n\nChanged.\n")
	if !x.sync() || !reflect.DeepEqual(r.calls, []string{"Long\nTwo\nChanged."}) {
		t.Errorf("embedded %q", r.calls)
	}
	os.Remove(filepath.Join(wk.cfg.Data, "long.md"))
	x.sync()
	if _, ok := x.pageVecs["long"]; ok {
		t.Error("a deleted page kept its vector")
	}
}

func TestSemanticCache(t *testing.T) {
	wk := testWiki(t, semanticPages)
	testIndex(wk, newRecorder(), nil).sync()

	r := newRecorder()
	fresh := testIndex(wk, r, nil)
	if !fresh.ready.Load() || hitSlugs(fresh.search("car repair", nil, 30))[0] != "golf" || fresh.sync() || r.calls != nil {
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
	if chunk[0] != chunkKey("Golf", "Werkstatt\nTermin beim Mechaniker, Bremsen quietschen.") {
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
	o.sync()
	if other.calls == nil {
		t.Error("nothing embedded for another model")
	}

	// A corrupt one is ignored and written anew.
	os.WriteFile(cachePath(wk), []byte("{not json"), 0o666)
	if x := testIndex(wk, newRecorder(), nil); x.ready.Load() {
		t.Error("corrupt cache used")
	} else if x.sync(); !strings.Contains(readFile(t, cachePath(wk)), `"model":"fake:concepts"`) {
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
	wk := testWiki(t, pages)
	x := testIndex(wk, newRecorder(), nil)
	x.sync()
	if !x.pages["plan"].TaskRefs || x.pages["golf"].TaskRefs {
		t.Fatalf("plan refers to a task (%v), golf to none (%v)", x.pages["plan"].TaskRefs, x.pages["golf"].TaskRefs)
	}
	plain := func(slug string, tasks bool) bool { return !tasks }
	if got := hitSlugs(x.searchWhere("car repair", plain, 30)); !reflect.DeepEqual(got, []string{"golf"}) {
		t.Errorf("car repair without the pages that say tasks: %v", got)
	}
	if got := hitSlugs(x.search("car repair", nil, 30)); !reflect.DeepEqual(got, []string{"golf", "plan"}) {
		t.Errorf("car repair: %v", got)
	}
	if got := ids(x.relatedWhere("golf", plain, nil, 5)); len(got) != 0 || len(x.relatedWhere("plan", plain, nil, 5)) != 0 {
		t.Errorf("related to golf without the pages that say tasks: %v", got)
	}
	if got := ids(x.related("golf", nil, nil, 5)); !reflect.DeepEqual(got, []string{"plan"}) {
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
	fresh.sync()
	if r.calls != nil {
		t.Errorf("embedded %q: the texts are unchanged", r.calls)
	}
	if p := fresh.pages["plan"]; p == nil || !p.TaskRefs || fresh.pages["golf"] == nil || fresh.pages["golf"].TaskRefs {
		t.Errorf("after the pages were read again: plan %+v", p)
	}
	if got := hitSlugs(fresh.searchWhere("car repair", plain, 30)); !reflect.DeepEqual(got, []string{"golf"}) {
		t.Errorf("car repair without the pages that say tasks, after: %v", got)
	}
}

// A cache of an older chunking keeps its vectors but re-chunks every page.
func TestSemanticCacheOfAnOlderChunking(t *testing.T) {
	wk := testWiki(t, semanticPages)
	testIndex(wk, newRecorder(), nil).sync()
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
	fresh.sync()
	if r.calls != nil {
		t.Errorf("embedded %q: the texts are unchanged", r.calls)
	}
	keys := map[string]bool{}
	for _, d := range wk.chunkIndex(nil).all() {
		keys[d.semKey(wk)] = true
	}
	hits := fresh.searchChunks("car repair", nil, 30)
	if len(hits) == 0 || !keys[hits[0].ID] {
		t.Errorf("hits %v", hits)
	}
}

func TestSemanticEmbeddingFailure(t *testing.T) {
	wk := testWiki(t, semanticPages)
	r := newRecorder()
	x := testIndex(wk, r, nil)
	x.sync()
	r.fail = true
	putPage(t, wk, "garage", "# Garage\n\nMechaniker und Bremsen.\n")
	x.sync()
	if _, ok := x.pageVecs["golf"]; !ok || x.pages["garage"] != nil || !x.failing() {
		t.Error("a failure lost old vectors or kept the new page")
	}
	if len(x.search("repair the car", nil, 30)) > 0 {
		t.Error("a query that can't be embedded found something")
	}
	r.fail = false
	putPage(t, wk, "garage", "# Garage\n\nMechaniker und Bremsen!\n")
	x.sync()
	if got := hitSlugs(x.search("car repair", nil, 30)); !reflect.DeepEqual(got, []string{"garage", "golf"}) || x.failing() {
		t.Errorf("retried: %v, failing %v", got, x.failing())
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

func TestSemanticRelated(t *testing.T) {
	wk := testWiki(t, semanticPages)
	r := newRecorder()
	x := testIndex(wk, r, nil)
	putPage(t, wk, "brakes", "# Brakes\n\nBremsen beim Mechaniker.\n")
	x.sync()
	if got := ids(x.related("golf", nil, nil, 5)); !reflect.DeepEqual(got, []string{"brakes"}) {
		t.Errorf("related: %v", got)
	}
	if len(x.related("golf", nil, map[string]bool{"brakes": true}, 5)) > 0 {
		t.Error("exclude ignored")
	}

	os.Remove(filepath.Join(wk.cfg.Data, "brakes.md"))
	x.sync()
	text := "# Brakes\n\nBremsen beim Mechaniker.\n"
	if got := ids(x.relatedToText("brakes", text, nil, nil, 5)); !reflect.DeepEqual(got, []string{"golf"}) {
		t.Errorf("relatedToText: %v", got)
	}
	before := len(r.calls)
	x.relatedToText("brakes", text, nil, nil, 5)
	if len(r.calls) != before+1 {
		t.Errorf("embedded %q: its section, not the whole wiki", r.calls[before:])
	}
	if got := ids(x.relatedToText("x", "# Sleep\n\nTired in bed.\n", nil, nil, 5)); !reflect.DeepEqual(got, []string{"evening"}) {
		t.Errorf("sleep: %v", got)
	}
	if len(x.relatedToText("x", "# Notes\n\nNothing in particular.\n", nil, nil, 5)) > 0 {
		t.Error("nothing similar, yet related")
	}
	r.fail = true
	if len(x.relatedToText("brakes", text, nil, nil, 5)) > 0 {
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
	wk := testWiki(t, map[string]string{
		"golf": "# Golf\n\n" + long + "\n", "brakes": "# Brakes\n\n" + long + "\n",
		"garage": "# Garage\n\nMechaniker.\n",
		"index":  "# Home\n\n" + strings.Join(hub, "\n") + "\n- https://example.com/werkstatt/mechaniker\n",
	})
	x := newSemanticIndex(newRecorder(), cachePath(wk), testSource(wk, nil), 0.5, 0.5, 0.5, relatedMinChars)
	x.sync()
	if got := ids(x.related("golf", nil, nil, 5)); !reflect.DeepEqual(got, []string{"brakes"}) {
		t.Errorf("golf: %v", got)
	}
	if len(x.related("garage", nil, nil, 5)) > 0 || len(x.related("index", nil, nil, 5)) > 0 {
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
	wk := testWiki(t, map[string]string{"index": "# Home\n"})
	tasks := []semTask{semTaskOf("t1", "Book the Werkstatt"), semTaskOf("t2", "Buy milk"), semTaskOf("t3", "Evening routine: bed early")}
	r := newRecorder()
	x := testIndex(wk, r, func() []semTask { return tasks })
	x.sync()
	if got := ids(x.searchTasks("car repair", nil, 30)); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Errorf("car repair: %v", got)
	}
	if len(x.searchTasks("xqzt", nil, 30)) > 0 || len(x.searchTasks("car repair", map[string]bool{"t2": true}, 30)) > 0 {
		t.Error("nonsense or a filtered task found")
	}
	r.calls = nil
	if x.sync() || r.calls != nil {
		t.Error("unchanged tasks cost something")
	}
	tasks = []semTask{semTaskOf("t1", "Book the Werkstatt"), semTaskOf("t2", "Buy oat milk")}
	if !x.sync() || !reflect.DeepEqual(r.calls, []string{"Buy oat milk"}) || len(x.tasks) != 2 {
		t.Errorf("embedded %q, tasks %v", r.calls, x.tasks)
	}
	r2 := newRecorder()
	fresh := testIndex(wk, r2, func() []semTask { return tasks })
	if fresh.sync() || r2.calls != nil || ids(fresh.searchTasks("car repair", nil, 30))[0] != "t1" {
		t.Error("not cached across restarts")
	}

	// A task under its own floor; one that failed is retried.
	floor := newSemanticIndex(newRecorder(), filepath.Join(t.TempDir(), "c.json"),
		testSource(wk, func() []semTask { return []semTask{semTaskOf("t1", "Werkstatt and milk and bed")} }), 0.5, 0.5, 0.9, 0)
	floor.sync()
	if len(floor.searchTasks("car repair", nil, 30)) > 0 {
		t.Error("found under the task floor")
	}
	failing := newRecorder()
	failing.fail = true
	f := newSemanticIndex(failing, filepath.Join(t.TempDir(), "c.json"), testSource(wk, func() []semTask { return tasks }), 0.5, 0.5, 0.5, 0)
	f.sync()
	if len(f.searchTasks("car repair", nil, 30)) > 0 {
		t.Error("found while failing")
	}
	failing.fail = false
	f.queries = map[string][]float32{}
	f.sync()
	if got := ids(f.searchTasks("car repair", nil, 30)); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Errorf("retried: %v", got)
	}
}

func TestSemanticWorker(t *testing.T) {
	wk := testWiki(t, semanticPages)
	x := testIndex(wk, newRecorder(), nil)
	x.start()
	waitFor(t, func() bool { return x.ready.Load() })
	putPage(t, wk, "brakes", "# Brakes\n\nBremsen beim Mechaniker.\n")
	x.poke()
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
	wk := testWiki(t, nil)
	for _, v := range []string{"", "off", "0", "no", "false"} {
		if m, err := parseSemanticSpec(v); m != "" || err != nil {
			t.Errorf("%q: %q %v", v, m, err)
		}
	}
	for _, v := range []string{"on", " ON ", "1", "true", "yes"} {
		if m, err := parseSemanticSpec(v); m != defaultModel || err != nil {
			t.Errorf("%q: %q %v", v, m, err)
		}
	}
	if _, err := parseSemanticSpec("bogus:x"); err == nil || err.Error() != "ZONE_SEMANTIC_SEARCH: expected on or off, got \"bogus:x\"" {
		t.Errorf("bogus: %v", err)
	}
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if wk.semanticFromEnv(env(nil)) != nil || wk.semanticFromEnv(env(map[string]string{"ZONE_SEMANTIC_SEARCH": "bogus"})) != nil {
		t.Error("on without being asked")
	}
	if modelDir(env(map[string]string{"ZONE_MODEL_DIR": "/opt/zonewiki-model"})) != "/opt/zonewiki-model" {
		t.Error("ZONE_MODEL_DIR ignored")
	}
	// The cache: ~/.cache/zonewiki, per revision.
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got, want := modelDir(env(nil)), filepath.Join(home, ".cache/zonewiki/jinaai--jina-embeddings-v2-base-de@3f9eede87572"); got != want {
		t.Errorf("model dir %s, want %s", got, want)
	}
	x := wk.semanticFromEnv(env(map[string]string{"ZONE_SEMANTIC_SEARCH": "on"}))
	if x == nil || x.minScore != 0.25 || x.relatedMinScore != 0.25 || x.taskMinScore != 0.3 {
		t.Errorf("index %+v", x)
	}
	if newSemanticIndex(newRecorder(), cachePath(wk), testSource(wk, nil), math.NaN(), math.NaN(), math.NaN(), 0).minScore != 0.4 {
		t.Error("another model's floors aren't the default's")
	}
}

// The model's files are checked against their hashes, and those there are
// not fetched again.
func TestDownloadModel(t *testing.T) {
	files := map[string]string{"sub/model.safetensors": "weights", "tokenizer.json": "vocab"}
	var fetched []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		fetched = append(fetched, name)
		w.Write([]byte(files[name]))
	}))
	defer srv.Close()
	oldURL, oldFiles := modelURL, modelFiles
	t.Cleanup(func() { modelURL, modelFiles = oldURL, oldFiles })
	modelURL = func(name string) string { return srv.URL + "/" + name }
	sum := func(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
	modelFiles = []struct{ name, sha256 string }{
		{"sub/model.safetensors", sum("weights")}, {"tokenizer.json", sum("vocab")}}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "tokenizer.json"), []byte("vocab"), 0o666)
	if err := downloadModel(dir); err != nil || !reflect.DeepEqual(fetched, []string{"sub/model.safetensors"}) {
		t.Fatalf("fetched %v: %v", fetched, err)
	}
	if readFile(t, filepath.Join(dir, "sub", "model.safetensors")) != "weights" || !modelPresent(dir) {
		t.Error("not downloaded")
	}

	files["sub/model.safetensors"] = "tampered"
	dir = t.TempDir()
	if err := downloadModel(dir); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("a changed file: %v", err)
	}
	if exists(filepath.Join(dir, "sub", "model.safetensors")) || exists(filepath.Join(dir, "sub", "model.safetensors.part")) {
		t.Error("a changed file kept")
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
func chunks(wk *Wiki, text string, maxChars int) []string {
	var out []string
	for _, s := range chunkSections(text, maxChars) {
		out = append(out, chunkText(s.Path, s.Body))
	}
	return out
}

func TestChunkPage(t *testing.T) {
	wk := newWiki()
	if got := chunks(wk, "Intro text.\n\n## Setup\n\nDo this.\n\n### Detail\n\nAnd that.\n", maxChunkChars); !reflect.DeepEqual(got,
		[]string{"Intro text.", "Setup\nDo this.", "Setup › Detail\nAnd that."}) {
		t.Errorf("headings: %q", got)
	}
	if got := chunks(wk, "## Empty\n\n## Full\n\nText.\n", maxChunkChars); !reflect.DeepEqual(got, []string{"Full\nText."}) {
		t.Errorf("empty sections: %q", got)
	}
	// A fence closes only on its own kind: a ```python line inside a
	// ```` block doesn't, and the "# comment" after it is no heading.
	var heads []string
	for _, s := range chunkSections("## Example\n\n````md\n```python\n# not a heading\n```\n````\n\n## Next\n\nText.\n", maxChunkChars) {
		heads = append(heads, s.Heading)
	}
	if !reflect.DeepEqual(heads, []string{"Example", "Next"}) {
		t.Errorf("fence: %q", heads)
	}
	// A long section is split at paragraphs, one huge paragraph cut.
	var paras []string
	for i := range 10 {
		paras = append(paras, "Paragraph "+itoa(i)+" "+strings.Repeat("word ", 30))
	}
	got := chunks(wk, "## Long\n\n"+strings.Join(paras, "\n\n"), 400)
	if len(got) < 2 || strings.Count(strings.Join(got, ""), "Paragraph") != 10 {
		t.Errorf("long section: %q", got)
	}
	for _, c := range got {
		if !strings.HasPrefix(c, "Long\n") || len([]rune(c)) > 400+len("Long\n") {
			t.Errorf("long section's chunk %q", c)
		}
	}
	got = chunks(wk, strings.Repeat("x ", 1000), 300)
	if len(got) < 2 {
		t.Errorf("huge paragraph: %q", got)
	}
	for _, c := range got {
		if len([]rune(c)) > 300 {
			t.Errorf("huge paragraph's chunk of %d", len([]rune(c)))
		}
	}
	got = chunks(wk, "See [the docs](https://example.com/page) and ![img](/_assets/a.png).", maxChunkChars)
	if strings.Contains(got[0], "example.com") || strings.Contains(got[0], "_assets") || !strings.Contains(got[0], "the docs") {
		t.Errorf("links: %q", got)
	}
}

func TestSemanticText(t *testing.T) {
	wk := testWiki(t, nil)
	// Tasks embeds are markup: pages of only an embed were each other's closest match.
	_, body := wk.semanticText("# Zonewiki\n\nNotes [[Tasks: tag=leaf view=open]] here.\n\n[[tasks:]]\n", "leaf")
	if strings.Contains(strings.ToLower(body), "tasks") || !strings.Contains(body, "Notes  here.") {
		t.Errorf("task list embeds: %q", body)
	}
	if _, body := wk.semanticText("# Zonewiki\n\n[[Tasks: tag=leaf]]\n", "leaf"); strings.TrimSpace(body) != "" {
		t.Errorf("only an embed: %q", body)
	}
	title, body := wk.semanticText("---\ntags: [cars, repair]\ntldr: Notes on the car\n---\n# Golf\n\nBody.\n", "golf")
	if title != "Golf" || !strings.HasPrefix(body, "Notes on the car\ncars repair") || strings.Contains(body, "# Golf") || strings.Contains(body, "---") {
		t.Errorf("frontmatter: %q %q", title, body)
	}
}

func TestFuse(t *testing.T) {
	if got := textsearch.Fuse([][]string{{"a", "b"}, {"c", "b"}}); got[0] != "b" {
		t.Errorf("in both lists wins: %q", got)
	}
	if got := textsearch.Fuse([][]string{{"a"}, {"b"}}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("ties keep the first list's order: %q", got)
	}
	if got := textsearch.Fuse([][]string{{"a"}, {"a"}}); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("no duplicates: %q", got)
	}
}

// A question's docs that the fusion scores the same go by meaning: ranks
// swapped between the two rankings, and the best by words alone against the
// best by meaning alone. A doc high in both still comes first.
func TestAQuestionsTiesGoByMeaning(t *testing.T) {
	wk := newWiki()
	a, b, c, d := &SearchDoc{Slug: "a"}, &SearchDoc{Slug: "b"}, &SearchDoc{Slug: "c"}, &SearchDoc{Slug: "d"}
	slugs := func(docs []*SearchDoc) string {
		var out []string
		for _, d := range docs {
			out = append(out, d.Slug)
		}
		return strings.Join(out, " ")
	}
	q := textsearch.ParseQuery("what stays out of the compost heap")
	for _, c := range []struct {
		name            string
		ranked, meaning []*SearchDoc
		want            string
	}{
		{"swapped ranks", []*SearchDoc{a, b, c, d}, []*SearchDoc{d, c, b, a}, "d a c b"},
		{"each ranking's own best", []*SearchDoc{a}, []*SearchDoc{b}, "b a"},
		{"in both beats one's best", []*SearchDoc{a, b}, []*SearchDoc{c, a}, "a c b"},
	} {
		var hits []docScore
		for i, d := range c.meaning {
			hits = append(hits, docScore{d, 0.9 - float64(i)/10})
		}
		if got := slugs(wk.hybrid(c.ranked, hits, q, nil)); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// .zone/ (the cache, the session key, the settings file) is in
// .git/info/exclude, once.
func TestExcludeFromGit(t *testing.T) {
	dir := t.TempDir()
	excludeState(dir)
	if exists(filepath.Join(dir, ".git")) {
		t.Fatal("made a .git")
	}
	info := filepath.Join(dir, ".git", "info")
	_ = os.MkdirAll(info, 0o777)
	_ = os.WriteFile(filepath.Join(info, "exclude"), []byte("# *~"), 0o666)
	excludeState(dir)
	excludeState(dir)
	if b, _ := os.ReadFile(filepath.Join(info, "exclude")); string(b) != "# *~\n/.zone/*\n" {
		t.Errorf("exclude %q", b)
	}
}

// semantic-min-score in the settings file overrides the model's floor, as
// it reloads.
func TestSearchFloor(t *testing.T) {
	wk := testWiki(t, nil)
	x := newSemanticIndex(newRecorder(), cachePath(wk), testSource(wk, nil), math.NaN(), math.NaN(), math.NaN(), 0)
	if x.searchFloor() != 0.4 {
		t.Errorf("default %v", x.searchFloor())
	}
	score := 0.7
	wk.settings().SemanticMinScore = &score
	if x.searchFloor() != 0.7 {
		t.Errorf("set %v", x.searchFloor())
	}
}

// semTaskOf: a task for the semantic index with this text.
func semTaskOf(id, text string) semTask {
	return semTask{id, sha1Hex(text), func() string { return text }}
}

// Search's chunks and the names of sections tasks link to: the same headings.
func TestChunksGoByTheParser(t *testing.T) {
	got := chunkSections("Intro\n\nTwo\nlines\n---\n\nbody\n\n   ## Indented\n\nmore\n\n##\u00a0no heading\n\n<!--\n## hidden\n-->\n", maxChunkChars)
	want := []chunkSection{
		{"", "Intro", 0, ""},
		{"Two lines", "body", 2, "Two lines"},
		{"Indented", "more\n\n##\u00a0no heading\n\n<!--\n## hidden\n-->", 2, "Indented"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}
