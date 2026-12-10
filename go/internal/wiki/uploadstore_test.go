package wiki

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
)

// cutReader: an upload's body that fails after n bytes (a full disk, a
// connection lost); no WriteTo, which io.Copy would take over Read.
type cutReader struct {
	r *bytes.Reader
	n int
}

func (c *cutReader) Seek(off int64, whence int) (int64, error) { return c.r.Seek(off, whence) }

func (c *cutReader) Read(p []byte) (int, error) {
	if c.n <= 0 {
		return 0, errors.New("cut off")
	}
	if len(p) > c.n {
		p = p[:c.n]
	}
	n, err := c.r.Read(p)
	c.n -= n
	return n, err
}

// assetNames: the names in the main space's uploads folder.
func assetNames(t *testing.T, wk *Wiki) []string {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, "_assets"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// An upload cut off while it is written leaves what was there: no file
// for a new name, the old file's bytes whole for one it replaces, and no
// temp file beside them.
func TestAnUploadCutOffLeavesWhatWasThere(t *testing.T) {
	wk := importOpWiki(t)
	main := wk.PlaceOf("index")
	body := bytes.Repeat([]byte("n"), 64<<10)
	err := wk.StoreUpload(access.AsUser("alice"), main, "new.bin", &cutReader{bytes.NewReader(body), 4096}, "")
	if err == nil {
		t.Fatal("a cut-off upload was stored")
	}
	if names := assetNames(t, wk); len(names) != 0 {
		t.Errorf("a cut-off new upload left %q", names)
	}
	old := bytes.Repeat([]byte("o"), 4000)
	putFile(t, wk, "_assets/old.bin", old)
	if err := wk.StoreUpload(access.AsUser("alice"), main, "old.bin", &cutReader{bytes.NewReader(body), 4096}, ""); err == nil {
		t.Fatal("a cut-off overwrite was stored")
	}
	if got, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, "_assets/old.bin")); !bytes.Equal(got, old) {
		t.Errorf("a cut-off overwrite left %d bytes of %q…", len(got), got[:min(len(got), 8)])
	}
	if names := assetNames(t, wk); len(names) != 1 {
		t.Errorf("a cut-off overwrite left %q", names)
	}
	if err := wk.StoreUpload(access.AsUser("alice"), main, "old.bin", bytes.NewReader(body), ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, "_assets/old.bin")); !bytes.Equal(got, body) {
		t.Errorf("an overwrite wrote %d bytes", len(got))
	}
}

// A temp file a kill left beside an upload is no upload: not served, not
// offered for commit, and taken away at a start.
func TestAnUploadsTempFileIsNoUpload(t *testing.T) {
	wk := importOpWiki(t)
	main := wk.PlaceOf("index")
	temp := "_assets/.a.png.tmp-123"
	putFile(t, wk, temp, []byte("half"))
	if _, ok := wk.UploadPath(main, filepath.Base(temp)); ok {
		t.Error("the temp file is an upload's name")
	}
	if files := wk.GitUncommittedFiles(); len(files) != 0 {
		t.Errorf("offered for commit: %+v", files)
	}
	wk.DropStagedCopies()
	if pagefiles.Exists(filepath.Join(wk.Cfg.Data, temp)) {
		t.Error("the temp file is left after a start")
	}
}

// A file git tracks is no write's temp file, whatever its name: a start
// leaves it, and takes away the temp file beside it that git doesn't know.
func TestAStartLeavesATrackedTempLikeFile(t *testing.T) {
	wk := importOpWiki(t)
	putFile(t, wk, "_assets/.x.tmp-12", []byte("kept"))
	putFile(t, wk, "_assets/.a.png.tmp-5", []byte("half"))
	gitIn(t, wk, "add", "-f", "_assets/.x.tmp-12")
	gitIn(t, wk, "commit", "-q", "-m", "Keep it", "--", "_assets/.x.tmp-12")
	wk.DropStagedCopies()
	if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, "_assets/.x.tmp-12")) {
		t.Error("a start took away a file git tracks")
	}
	if pagefiles.Exists(filepath.Join(wk.Cfg.Data, "_assets/.a.png.tmp-5")) {
		t.Error("a start left a temp file git doesn't know")
	}
}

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

// A git that can't say what it tracks (a broken index) leaves every
// temp-like file where it is: none is taken for a temp file unasked.
func TestAStartLeavesTempLikeFilesGitCantTell(t *testing.T) {
	wk := importOpWiki(t)
	putFile(t, wk, "_assets/.a.png.tmp-5", []byte("half"))
	putFile(t, wk, ".git/index", []byte("broken"))
	wk.DropStagedCopies()
	if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, "_assets/.a.png.tmp-5")) {
		t.Error("a start took away a file git couldn't say it doesn't track")
	}
}
