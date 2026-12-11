package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
)

// The rest of these tests moved to go/internal/content
// (uploadstore_test.go); this one needs the wiki's start (MakeReady).

// An uploads folder that can't be read stops no start: the others are
// swept as ever (skipped for root, who reads it anyway).
func TestAStartGoesOnPastAnUnreadableUploadsFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder without read permission")
	}
	wk := importOpWiki(t)
	putFile(t, wk, "_assets/.a.png.tmp-5", []byte("half"))
	putFile(t, wk, "spaces/dev/_assets/.b.png.tmp-6", []byte("half"))
	shut := filepath.Join(wk.Cfg.Data, "_assets")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	format, err := wk.CheckWikiFormat()
	if err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(format, store.Named)
	if pagefiles.Exists(filepath.Join(wk.Cfg.Data, "spaces/dev/_assets/.b.png.tmp-6")) {
		t.Error("the readable uploads folder kept its temp file")
	}
	_ = os.Chmod(shut, 0o755)
	if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, "_assets/.a.png.tmp-5")) {
		t.Error("the unreadable folder's temp file is gone")
	}
}
