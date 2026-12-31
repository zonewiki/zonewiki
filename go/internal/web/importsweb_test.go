package web

import (
	"archive/zip"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// While an upload is worked on Zonewiki doesn't exit for being idle, as its
// uploader may have closed the page, and the upload's address shows it; the
// time without a request counts anew from its end. A failure that is no
// refusal is answered as the server's, without its details.
func TestAnImportsWorkKeepsZonewikiUp(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	sv := New(wk)
	at := wikitest.Clock(t, wk, time.Unix(5_000_000, 0))
	was := idle.last.Load()
	t.Cleanup(func() { idle.last.Store(was) })
	idle.last.Store(at.UnixNano())
	*at = at.Add(time.Hour)
	file := filepath.Join(t.TempDir(), "v.zip")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	if _, err := zw.Create("n/a.md"); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	size, _ := f.Seek(0, 1)
	f.Close()
	start := func(id, file string, link func(string) (string, bool)) *wiki.ImportJob {
		wi := wiki.WaitingImport{ID: strings.Repeat(id, 32), User: "alice", Folder: "v"}
		if err := os.MkdirAll(wi.Dir(wk), 0o700); err != nil {
			t.Fatal(err)
		}
		return wk.StartImport(access.AsUser("alice"), wiki.ImportUpload{Waiting: wi,
			Options: mdimport.Options{Folder: "v", Link: link}, Zip: file, Size: size, Name: "v"})
	}
	if !sv.idleLongEnough(time.Minute) {
		t.Fatal("not idle before any upload")
	}
	hold := make(chan struct{})
	job := start("a", file, func(slug string) (string, bool) { <-hold; return slug, true })
	if sv.idleLongEnough(time.Minute) {
		t.Error("idle while an upload is worked on")
	}
	w := httptest.NewRecorder()
	id := strings.Repeat("a", 32)
	sv.importForm(w, withUser(httptest.NewRequest("GET", "/import?id="+id, nil), "alice"))
	if !strings.Contains(w.Body.String(), `id="import-working" data-progress="/import/progress?id=`+id+`"`) {
		t.Errorf("%d %s; want the page of an upload worked on", w.Code, w.Body)
	}
	close(hold)
	if err := job.Wait(); err != nil {
		t.Fatal(err)
	}
	if sv.idleLongEnough(time.Minute) {
		t.Error("idle as soon as the upload's work ended, which an exit throws away")
	}
	*at = at.Add(time.Minute)
	if !sv.idleLongEnough(time.Minute) {
		t.Error("not idle a minute after the upload's work ended")
	}

	if start("b", file+".gone", nil).Wait() == nil {
		t.Fatal("a zip that isn't there was unpacked")
	}
	w = httptest.NewRecorder()
	sv.importProgress(w, withUser(httptest.NewRequest("GET", "/import/progress?id="+strings.Repeat("b", 32), nil), "alice"))
	if w.Code != 500 || !strings.Contains(w.Body.String(), `"error"`) || strings.Contains(w.Body.String(), ".gone") {
		t.Errorf("%d %s; want 500 with an error that names no file", w.Code, w.Body)
	}
}
