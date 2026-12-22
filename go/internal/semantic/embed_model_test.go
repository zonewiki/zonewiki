package semantic

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMeanPooled(t *testing.T) {
	// Two tokens of three floats: their mean (2, 0, 0) and (0, 0, 4) is
	// (1, 0, 2), normalised.
	got := meanPooled([]float32{2, 0, 0, 0, 0, 4}, 2, 3)
	want := []float64{1 / math.Sqrt(5), 0, 2 / math.Sqrt(5)}
	for i := range want {
		if math.Abs(float64(got[i])-want[i]) > 1e-7 {
			t.Fatalf("pooled %v, want %v", got, want)
		}
	}
	// No tokens, or tokens that cancel: zeros, not NaN.
	for _, v := range [][]float32{meanPooled(nil, 0, 3), meanPooled([]float32{1, -1, 0, -1, 1, 0}, 2, 3)} {
		for _, x := range v {
			if x != 0 {
				t.Errorf("pooled %v, want zeros", v)
			}
		}
	}
}

// The model's vectors are those onnxruntime 1.31.0 gave for the same texts
// (some of their components, written down when Zonewiki ran the model on
// it): a short text, a German one, and one cut at 512 tokens; a query is
// embedded like a passage, and a batch like each text alone. Needs the
// model's files (ZONE_MODEL_DIR, as in an image with semantic search, or
// ~/.cache/zonewiki); skipped without, never downloading them.
func TestModelVectorsAreOnnxruntimes(t *testing.T) {
	dir := ModelDir(os.Getenv)
	if !modelPresent(dir) {
		t.Skipf("no model in %s", dir)
	}
	texts := []string{
		"How do I reset the router?",
		"Die Heizung zeigt einen Fehler und der Druck ist zu niedrig.",
		strings.Repeat("Notes from the meeting: the bike shop orders spare parts on Mondays. ", 40),
	}
	// Components 0, 1, 2, 383, 766 and 767.
	at := []int{0, 1, 2, 383, 766, 767}
	golden := [][]float32{
		{-0.038642954, 0.043532934, -0.02279709, 0.03560765, -0.04385607, 0.004636185},
		{0.010394662, -0.024974164, 0.057378996, -0.012328721, -0.016501945, 0.008030963},
		{0.02263759, -0.02401325, -0.06701673, -0.012396742, -0.043436375, 0.0011556448},
	}
	emb := NewModelEmbedder(dir)
	vecs, err := emb.EmbedDocs(t.Context(), texts)
	if err != nil {
		t.Fatal(err)
	}
	check := func(what string, v, want []float32) {
		t.Helper()
		if len(v) != embedDim {
			t.Fatalf("%s: %d dimensions", what, len(v))
		}
		var sq float64
		for _, x := range v {
			sq += float64(x) * float64(x)
		}
		if math.Abs(sq-1) > 1e-5 {
			t.Errorf("%s: not a unit vector (%v)", what, sq)
		}
		for i, j := range at {
			if math.Abs(float64(v[j]-want[i])) > 5e-5 {
				t.Errorf("%s: component %d is %v, onnxruntime's %v", what, j, v[j], want[i])
			}
		}
	}
	for i := range texts {
		check(texts[i][:20], vecs[i], golden[i])
	}
	q, err := emb.EmbedQuery(texts[0])
	if err != nil {
		t.Fatal(err)
	}
	check("as a query", q, golden[0])
	alone, err := emb.EmbedDocs(t.Context(), texts[1:2])
	if err != nil {
		t.Fatal(err)
	}
	for j := range alone[0] {
		if alone[0][j] != vecs[1][j] {
			t.Fatalf("a text alone differs from itself in a batch at %d: %v, %v", j, alone[0][j], vecs[1][j])
		}
	}
	if none, err := emb.EmbedDocs(t.Context(), nil); err != nil || none != nil {
		t.Errorf("no texts: %v, %v", none, err)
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
	if err := downloadModel(t.Context(), dir); err != nil || !reflect.DeepEqual(fetched, []string{"sub/model.safetensors"}) {
		t.Fatalf("fetched %v: %v", fetched, err)
	}
	if readFile(t, filepath.Join(dir, "sub", "model.safetensors")) != "weights" || !modelPresent(dir) {
		t.Error("not downloaded")
	}

	files["sub/model.safetensors"] = "tampered"
	dir = t.TempDir()
	if err := downloadModel(t.Context(), dir); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("a changed file: %v", err)
	}
	if exists(filepath.Join(dir, "sub", "model.safetensors")) || exists(filepath.Join(dir, "sub", "model.safetensors.part")) {
		t.Error("a changed file kept")
	}
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// dropStalled: a server of model files whose first answers' bodies, stalls
// of them, stall until the request ends, and which has no file from then
// on; asked says how often it was.
func dropStalled(t *testing.T, stalls int32) (asked *atomic.Int32) {
	t.Helper()
	asked = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) > stalls {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("part"))
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}))
	was := modelURL
	modelURL = func(name string) string { return srv.URL + "/" + name }
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close(); modelURL = was })
	return asked
}

// A Drop ends a sync whose model's download stalls, and the sync that
// follows asks for the file again.
func TestDropEndsAStalledDownload(t *testing.T) {
	asked := dropStalled(t, 1)
	wk := newTestWiki(t, map[string]string{"p1": "# P1\n", "p10": "# P10\n"})
	x := testIndex(wk, NewModelEmbedder(t.TempDir()), nil)
	x.Start()
	dropWait(t, "no download", func() bool { return asked.Load() == 1 })
	dropEnds(t, x)
	dropWait(t, "the ended sync didn't run again", x.Failing) // the second answer, a 404, is a failure
	x.syncMu.Lock()                                           // until it has written its file
	defer x.syncMu.Unlock()
	if n := asked.Load(); n != 2 {
		t.Errorf("asked %d times", n)
	}
}

// A Drop ends a sync that waits for the download a query began, too.
func TestDropEndsASyncBehindAQuerysDownload(t *testing.T) {
	asked := dropStalled(t, 1)
	wk := newTestWiki(t, map[string]string{"p10": "# P10\n"})
	emb := NewModelEmbedder(t.TempDir()).(*modelEmbedder)
	x := testIndex(wk, emb, nil)
	var synced sync.WaitGroup
	go func() { _, _ = emb.EmbedQuery("a query") }()
	dropWait(t, "no download", func() bool { return asked.Load() == 1 })
	synced.Go(func() { x.Sync() })
	dropWait(t, "no sync", func() bool {
		if x.syncMu.TryLock() {
			x.syncMu.Unlock()
			return false
		}
		return true
	})
	dropEnds(t, x)
	synced.Wait()
}

// After a Drop ended the first sync in its download, a query is answered
// at once, by keywords: it doesn't wait for the next sync's download.
func TestAQueryDoesntWaitForTheDownloadAfterADrop(t *testing.T) {
	asked := dropStalled(t, 2)
	wk := newTestWiki(t, map[string]string{"p1": "# P1\n", "p10": "# P10\n"})
	x := testIndex(wk, NewModelEmbedder(t.TempDir()), nil)
	x.Start()
	dropWait(t, "no download", func() bool { return asked.Load() == 1 })
	dropEnds(t, x)
	dropWait(t, "no second download", func() bool { return asked.Load() == 2 })
	if x.Ready() {
		t.Error("ready with nothing embedded")
	}
	answered := make(chan int, 1)
	go func() { answered <- len(x.search("plan", nil, 30)) }()
	select {
	case n := <-answered:
		if n > 0 || x.Failing() {
			t.Errorf("%d hits, failing %v", n, x.Failing())
		}
	case <-time.After(10 * time.Second):
		t.Error("the query waits for the download")
	}
	x.endSyncs()
	x.syncMu.Lock() // until the second download has ended
	defer x.syncMu.Unlock()
}
