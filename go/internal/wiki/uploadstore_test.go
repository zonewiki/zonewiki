package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// The rest of these tests moved to go/internal/content
// (uploadstore_test.go); this one needs the wiki's start (MakeReady).

// An uploads folder that can't be read stops no start: the others are
// swept as ever (skipped for root, who reads it anyway). The temp files
// are older than the process's start, as a kill before it left them, in
// the pages' folders too; one newer (a write running now) is left.
func TestAStartGoesOnPastAnUnreadableUploadsFolder(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("root reads a folder without read permission")
	}
	wk := importOpWiki(t)
	storetest.GitOn(t, wk.Store, "dev") // a made store: what lies in no store is left
	putFile(t, wk, layouttest.Uploads(layouttest.Main, ".a.png.tmp-5"), []byte("half"))
	putFile(t, wk, layouttest.Uploads(layouttest.Space("dev"), ".b.png.tmp-6"), []byte("half"))
	putFile(t, wk, "main/notes/.p.md.tmp-7", []byte("half"))
	putFile(t, wk, "main/notes/.q.md.tmp-8", []byte("running"))
	old := processStart.Add(-time.Hour)
	for _, rel := range []string{layouttest.Uploads(layouttest.Main, ".a.png.tmp-5"), layouttest.Uploads(layouttest.Space("dev"), ".b.png.tmp-6"), "main/notes/.p.md.tmp-7"} {
		if err := os.Chtimes(filepath.Join(wk.Store.Cfg.Data, rel), old, old); err != nil {
			t.Fatal(err)
		}
	}
	shut := filepath.Join(wk.Store.Cfg.Data, layouttest.Uploads(layouttest.Main))
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	format, err := wk.Store.CheckWikiFormat()
	if err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(format, store.Named)
	if pagefiles.Exists(filepath.Join(wk.Store.Cfg.Data, layouttest.Uploads(layouttest.Space("dev"), ".b.png.tmp-6"))) {
		t.Error("the readable uploads folder kept its temp file")
	}
	if pagefiles.Exists(filepath.Join(wk.Store.Cfg.Data, "main/notes/.p.md.tmp-7")) || !pagefiles.Exists(filepath.Join(wk.Store.Cfg.Data, "main/notes/.q.md.tmp-8")) {
		t.Error("a start left a page's cut-off temp file, or took away a running write's")
	}
	_ = os.Chmod(shut, 0o755)
	if !pagefiles.Exists(filepath.Join(wk.Store.Cfg.Data, layouttest.Uploads(layouttest.Main, ".a.png.tmp-5"))) {
		t.Error("the unreadable folder's temp file is gone")
	}
}

// putFile writes data at rel in the wiki, its folders made.
func putFile(t *testing.T, wk *Wiki, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o666); err != nil {
		t.Fatal(err)
	}
}
