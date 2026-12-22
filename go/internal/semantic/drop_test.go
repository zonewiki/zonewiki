package semantic

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The cache file loses the pages and tasks named and the vectors only they
// used, and keeps what another version wrote; one that isn't a cache goes,
// and one that can't be read is an error and stays.
func TestDropSavedTakesPagesTasksAndTheirVectors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "embeddings.json")
	gone := func(slug string) bool { return strings.HasPrefix(slug, "dev/") }
	there := func(id string) bool { return id == "t1" }
	if err := DropSaved(path, gone, there); err != nil {
		t.Fatalf("no file: %v", err)
	}
	cache := `{"later":7,"model":"other","pages":{"dev/plan":{"stamp":"1","chunks":[["h1","markedtext"],["h2","both"]]},"dev2/plan":{"stamp":"2","chunks":[["h2","both"]]}},` +
		`"tasks":{"t1":"h3","t2":"h4"},"vectors":{"h1":"a","h2":"b","h3":"c","h4":"d","h5":"e"},"version":1}`
	if err := os.WriteFile(path, []byte(cache), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := DropSaved(path, gone, there); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(path)
		want := `{"later":7,"model":"other","pages":{"dev2/plan":{"stamp":"2","chunks":[["h2","both"]]}},"tasks":{"t1":"h3"},"vectors":{"h2":"b","h3":"c","h5":"e"},"version":1}`
		if string(b) != want {
			t.Fatalf("%s\nwant\n%s", b, want)
		}
	}
	for _, bad := range []string{`{"pages":{"dev/markedpage"`, `{}`, ``, `{"pages":{"dev/markedpage":3}}`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := DropSaved(path, gone, there); err != nil || exists(path) {
			t.Errorf("a damaged one, %q: there %v, %v", bad, exists(path), err)
		}
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := DropSaved(path, gone, there); err == nil || !exists(path) {
		t.Errorf("one that can't be read: %v", err)
	}
}

// dropDev: the arguments of a Drop of the pages p<n> with n below 10, and
// of no task.
func dropDev(slug string) bool { return len(slug) == len("p1") }

func dropNoTask(string) bool { return true }

// dropEnds: Drop, which must end by itself; a test's failure where it
// doesn't.
func dropEnds(t *testing.T, x *Index) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- x.Drop(dropDev, dropNoTask) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the drop waits for the sync")
	}
}

// dropWait: until is true soon.
func dropWait(t *testing.T, what string, until func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !until(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

// heldEmbedder: the concept embedder, its second batch held until its sync
// is ended, and done then.
type heldEmbedder struct {
	conceptEmbedder
	held    chan struct{} // closed once the second batch is in hand
	batches atomic.Int32
}

func (h *heldEmbedder) EmbedDocs(ctx context.Context, texts []string) ([][]float32, error) {
	if h.batches.Add(1) == 2 {
		close(h.held)
		<-ctx.Done()
	}
	return h.conceptEmbedder.EmbedDocs(ctx, texts)
}

// dropHeld: an index of n pages whose embedder holds its second batch.
func dropHeld(t *testing.T, n int) (*testWiki, *Index, *heldEmbedder) {
	t.Helper()
	wk := newTestWiki(t, nil)
	for i := range n {
		putPage(t, wk, "p"+strconv.Itoa(i), "# P"+strconv.Itoa(i)+"\n\nbackup "+strconv.Itoa(i)+"\n")
	}
	emb := &heldEmbedder{conceptEmbedder: newRecorder().conceptEmbedder, held: make(chan struct{})}
	return wk, testIndex(wk, emb, nil), emb
}

// dropFiles deletes the files of the pages dropDev says are gone.
func dropFiles(t *testing.T, wk *testWiki) {
	t.Helper()
	for i := range 10 {
		if err := os.Remove(filepath.Join(wk.dir, "p"+strconv.Itoa(i)+".md")); err != nil {
			t.Fatal(err)
		}
	}
}

// A Drop ends a sync that embeds after the batch in hand: what is done
// stays, the pages dropped are in neither index nor file, and the rest are
// embedded by the sync that follows by itself.
func TestDropEndsASyncBetweenBatches(t *testing.T) {
	const pages = 200 // four batches of 64
	wk, x, emb := dropHeld(t, pages)
	var listing atomic.Pointer[chan struct{}] // what the next sync waits for
	files := x.src.Files
	x.src.Files = func() (map[string]File, []string, func(string) bool, error) {
		if c := listing.Load(); c != nil {
			<-*c
		}
		return files()
	}
	x.Start()
	<-emb.held
	next := make(chan struct{})
	listing.Store(&next)
	dropFiles(t, wk)
	dropEnds(t, x)
	if n := emb.batches.Load(); n != 2 {
		t.Errorf("%d batches, want the two done before the end", n)
	}
	indexed := func() (n, dropped int) {
		x.mu.Lock()
		defer x.mu.Unlock()
		for slug, p := range x.pages {
			if n++; dropDev(slug) {
				dropped++
			}
			if x.vecs[p.Chunks[0][0]] == nil {
				t.Errorf("%s has no vector", slug)
			}
		}
		return n, dropped
	}
	if n, dropped := indexed(); n == 0 || n > 128 || dropped > 0 {
		t.Errorf("%d pages kept of the batches done, %d of them dropped ones", n, dropped)
	}
	if text := readFile(t, x.CachePath); strings.Contains(text, `"p1"`) || !strings.Contains(text, `"p1`) {
		t.Error("the file isn't the index without the pages dropped")
	}
	if x.Failing() {
		t.Error("an ended sync is told as a failing model")
	}
	if x.Ready() {
		t.Error("ready with a part of the pages")
	}
	close(next)
	dropWait(t, "the ended sync didn't run again", func() bool { n, _ := indexed(); return n == pages-10 })
	x.syncMu.Lock() // until it has written its file
	defer x.syncMu.Unlock()
	if !x.Ready() {
		t.Error("not ready after the sync that ran again")
	}
}

// A first sync a Drop ends in its last batch leaves the next one nothing to
// embed; that one marks the index ready all the same.
func TestDropInTheLastBatchLeavesTheIndexToBecomeReady(t *testing.T) {
	wk, x, emb := dropHeld(t, 100) // two batches of 64
	x.Start()
	<-emb.held
	dropFiles(t, wk)
	dropEnds(t, x)
	dropWait(t, "never ready", x.Ready)
	if n := emb.batches.Load(); n != 2 {
		t.Errorf("%d batches, want all done by the ended sync", n)
	}
	x.syncMu.Lock()
	defer x.syncMu.Unlock()
}

// An index that was ready stays so when a Drop ends a later sync.
func TestDropLeavesAReadyIndexReady(t *testing.T) {
	wk, x, emb := dropHeld(t, 20)
	x.Sync()
	if !x.Ready() {
		t.Fatal("not ready after its first sync")
	}
	putPage(t, wk, "p20", "# P20\n\nbackup twenty\n")
	ended := make(chan bool)
	go func() { _, e := x.sync(); ended <- e }()
	<-emb.held
	dropEnds(t, x)
	if !<-ended {
		t.Error("the sync wasn't ended")
	}
	if !x.Ready() {
		t.Error("no longer ready")
	}
}

// What is indexed is said once, by the first sync that runs to its end, not
// by one a Drop ended.
func TestAnEndedSyncDoesntSayWhatIsIndexed(t *testing.T) {
	wk, x, emb := dropHeld(t, 100)
	log, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	was := os.Stderr
	os.Stderr = log
	defer func() { os.Stderr = was }()
	ended := make(chan bool)
	go func() { ended <- x.safeSync(true) }()
	<-emb.held
	dropFiles(t, wk)
	dropEnds(t, x)
	if !<-ended {
		t.Error("the sync wasn't ended")
	}
	if said := readFile(t, log.Name()); said != "" {
		t.Errorf("the ended sync said %q", said)
	}
	for _, first := range []bool{true, false} {
		if x.safeSync(first) {
			t.Error("a whole sync told as ended")
		}
	}
	if said := readFile(t, log.Name()); said != "[semantic] 90 pages (90 sections) and 0 tasks indexed\n" {
		t.Errorf("the whole syncs said %q", said)
	}
}

// A Drop that can't write the file is an error, a damaged file is written
// anew from the index, and the tasks that are no more go from memory too.
func TestDropWritesItsFile(t *testing.T) {
	wk := newTestWiki(t, map[string]string{"p1": "# P1\n\nbackup\n", "p10": "# P10\n\ncar\n"})
	x := testIndex(wk, newRecorder(), func() []Task {
		return []Task{{ID: "t1", Hash: "h1", Text: func() string { return "sleep" }}, {ID: "t2", Hash: "h2", Text: func() string { return "money" }}}
	})
	x.Sync()
	folder := filepath.Dir(x.CachePath)
	tmp := filepath.Join(folder, strings.TrimSuffix(filepath.Base(x.CachePath), ".json")+"."+strconv.Itoa(os.Getpid())+".tmp")
	if err := os.Mkdir(tmp, 0o700); err != nil { // in the way of its write
		t.Fatal(err)
	}
	there := func(id string) bool { return id == "t1" }
	if err := x.Drop(dropDev, there); err == nil {
		t.Error("a file that can't be written is no error")
	}
	if _, ok := x.tasks["t2"]; ok || x.vecs["h2"] != nil || x.vecs["h1"] == nil || len(x.taskOrder) != 1 {
		t.Errorf("the tasks: %v", x.taskOrder)
	}
	if err := os.WriteFile(x.CachePath, []byte(`{"pages":{"p1`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := x.Drop(dropDev, there); err == nil {
		t.Error("a damaged file that can't be written anew is no error")
	}
	if err := os.Remove(tmp); err != nil {
		t.Fatal(err)
	}
	if err := x.Drop(dropDev, there); err != nil {
		t.Fatal(err)
	}
	again := testIndex(wk, newRecorder(), nil)
	if again.pages["p1"] != nil || again.pages["p10"] == nil || again.vecs["h1"] == nil || again.vecs["h2"] != nil {
		t.Error("the damaged file isn't the index's")
	}
}
