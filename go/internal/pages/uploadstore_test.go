package pages

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// moveCutReader: an upload's body that fails after n bytes (a full disk, a
// connection lost); no WriteTo, which io.Copy would take over Read.
type moveCutReader struct {
	r *bytes.Reader
	n int
}

func (c *moveCutReader) Seek(off int64, whence int) (int64, error) { return c.r.Seek(off, whence) }

func (c *moveCutReader) Read(p []byte) (int, error) {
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

// moveAssetNames: the names in the main space's uploads folder (on disk,
// temp files too; in another store, the files it holds there).
func moveAssetNames(t *testing.T, cn *Pages) []string {
	t.Helper()
	var names []string
	if storetest.KeptWhole() {
		infos, _ := cn.FileStore().List(t.Context(), layouttest.Uploads(layouttest.Main))
		for _, f := range infos {
			names = append(names, path.Base(f.Rel))
		}
		return names
	}
	entries, _ := os.ReadDir(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main)))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// An upload cut off while it is written leaves what was there: no file
// for a new name, the old file's bytes whole for one it replaces, and no
// temp file beside them.
func TestAnUploadCutOffLeavesWhatWasThere(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	main := cn.PlaceOf("main/index")
	body := bytes.Repeat([]byte("n"), 64<<10)
	err := cn.StoreUpload(ph, access.AsUser("alice"), main, "new.bin", &moveCutReader{bytes.NewReader(body), 4096}, "", shared.UploadSeen{})
	if err == nil {
		t.Fatal("a cut-off upload was stored")
	}
	if names := moveAssetNames(t, cn); len(names) != 0 {
		t.Errorf("a cut-off new upload left %q", names)
	}
	old := bytes.Repeat([]byte("o"), 4000)
	accesstest.ByHand(t, cn.Access, layouttest.Uploads(layouttest.Main, "old.bin"), storeText(string(old)))
	seen, _, err := cn.SeeUpload(main, "old.bin")
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.StoreUpload(ph, access.AsUser("alice"), main, "old.bin", &moveCutReader{bytes.NewReader(body), 4096}, "", seen); err == nil {
		t.Fatal("a cut-off overwrite was stored")
	}
	if got, _ := accesstest.Read(cn.Access, layouttest.Uploads(layouttest.Main, "old.bin")); got != string(old) {
		t.Errorf("a cut-off overwrite left %d bytes of %q…", len(got), got[:min(len(got), 8)])
	}
	if names := moveAssetNames(t, cn); len(names) != 1 {
		t.Errorf("a cut-off overwrite left %q", names)
	}
	if err := cn.StoreUpload(ph, access.AsUser("alice"), main, "old.bin", bytes.NewReader(body), "", seen); err != nil {
		t.Fatal(err)
	}
	if got, _ := accesstest.Read(cn.Access, layouttest.Uploads(layouttest.Main, "old.bin")); got != string(body) {
		t.Errorf("an overwrite wrote %d bytes", len(got))
	}
}

// A temp file a kill left beside an upload is no upload: not served, not
// offered for commit, and taken away at a start.
func TestAnUploadsTempFileIsNoUpload(t *testing.T) {
	cn := importOpContent(t)
	main := cn.PlaceOf("main/index")
	temp := layouttest.Uploads(layouttest.Main, ".a.png.tmp-123")
	accesstest.PutFile(t, cn.Access, temp, []byte("half"))
	if _, ok := cn.UploadPath(main, filepath.Base(temp)); ok {
		t.Error("the temp file is an upload's name")
	}
	if files := must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})); len(files) != 0 {
		t.Errorf("offered for commit: %+v", files)
	}
	cn.SweepAtStart(time.Now().Add(time.Minute))
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, temp)) {
		t.Error("the temp file is left after a start")
	}
}

// A file git tracks is no write's temp file, whatever its name: a start
// leaves it, and takes away the temp file beside it that git doesn't know.
func TestAStartLeavesATrackedTempLikeFile(t *testing.T) {
	storeOnDiskOnly(t, "a temp-like file git tracks, and temp files on disk")
	cn := importOpContent(t)
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, ".x.tmp-12"), []byte("kept"))
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, ".a.png.tmp-5"), []byte("half"))
	moveGitIn(t, cn, "add", "-f", "_assets/.x.tmp-12")
	moveGitIn(t, cn, "commit", "-q", "-m", "Keep it", "--", "_assets/.x.tmp-12")
	cn.SweepAtStart(time.Now().Add(time.Minute))
	if !pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main, ".x.tmp-12"))) {
		t.Error("a start took away a file git tracks")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main, ".a.png.tmp-5"))) {
		t.Error("a start left a temp file git doesn't know")
	}
}

// A git that can't say what it tracks (a broken index) leaves every
// temp-like file where it is: none is taken for a temp file unasked.
func TestAStartLeavesTempLikeFilesGitCantTell(t *testing.T) {
	storeOnDiskOnly(t, "a broken .git/index, and temp files on disk")
	cn := importOpContent(t)
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, ".a.png.tmp-5"), []byte("half"))
	accesstest.PutFile(t, cn.Access, "main/.git/index", []byte("broken"))
	cn.SweepAtStart(time.Now().Add(time.Minute))
	if !pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main, ".a.png.tmp-5"))) {
		t.Error("a start took away a file git couldn't say it doesn't track")
	}
}

// moveGitIn: git's output of args in the main space's repository, failing
// the test where git fails (wiki's gitIn).
func moveGitIn(t *testing.T, cn *Pages, args ...string) string {
	t.Helper()
	r := storetest.GitIn(t, cn.Store, "main", args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}
