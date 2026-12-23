package content

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pages"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// uploadLandingFile: the bytes at rel in cn's wiki, "" where none.
func uploadLandingFile(t *testing.T, cn *Content, rel string) string {
	t.Helper()
	got, _ := storeRead(cn, rel)
	return got
}

// uploadLandingLocked: dir (a rel) set to mode for the test (0: EACCES on a
// look into it; 0o555: on a write into it), given back after it. Skips where
// the mode doesn't stop the test (root without the cap drop).
func uploadLandingLocked(t *testing.T, cn *Content, dir string, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(dir))
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o777) })
	switch mode {
	case 0:
		if _, err := os.ReadDir(path); err == nil {
			t.Skip("the folder can still be read (root without the cap drop)")
		}
	case 0o555:
		if f, err := os.CreateTemp(path, ".probe-"); err == nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
			t.Skip("the folder can still be written (root without the cap drop)")
		}
	}
}

// uploadLandingNoSeek: a body whose size can't be told (a Seek to its
// end fails; one to its start doesn't).
type uploadLandingNoSeek struct{ *strings.Reader }

func (r uploadLandingNoSeek) Seek(off int64, whence int) (int64, error) {
	if whence == io.SeekEnd {
		return 0, errors.New("no seek")
	}
	return r.Reader.Seek(off, whence)
}

// uploadLandingFS: an import's source whose file named at, once opened,
// first calls then (a page or a file made meanwhile), or fails to open.
type uploadLandingFS struct {
	fstest.MapFS
	at   string
	then func()
}

func (f uploadLandingFS) Open(name string) (fs.File, error) {
	if name == f.at {
		if f.then == nil {
			return nil, errors.New("can't be read")
		}
		f.then()
	}
	return f.MapFS.Open(name)
}

// uploadLandingUndoable: a page and an upload of alice's, made, then
// changed in one commit: that commit's sha.
func uploadLandingUndoable(t *testing.T, cn *Content, upload string, before, after []byte) string {
	t.Helper()
	undoHistoryCommit(t, cn, "Create", map[string]string{layouttest.Own("alice", "Notes.md"): "# Notes\n", upload: string(before)})
	return undoHistoryCommit(t, cn, "Save", map[string]string{layouttest.Own("alice", "Notes.md"): "# Notes\n\ntwo\n", upload: string(after)})
}

// An undo of a page and an upload whose upload can't be written (its
// folder read-only) writes neither: one landing, all or none.
func TestUndoLandingIsAllOrNone(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	upload := layouttest.Uploads(layouttest.Own("alice"), "x.bin")
	sha := uploadLandingUndoable(t, cn, upload, []byte("one"), []byte("two"))
	if storetest.KeptWhole() { // no folder's mode: the landing fails at its commit
		cn.Steps = func(step store.Step, l store.Landing) error {
			if step == store.StepCommit && len(l.Writes) > 0 {
				return errors.New("stopped at commit")
			}
			return nil
		}
	} else {
		uploadLandingLocked(t, cn, layouttest.Uploads(layouttest.Own("alice")), 0o555)
	}
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtOf(t, cn, upload, sha), "", nil); err == nil {
		t.Fatal("undone")
	}
	if got := uploadLandingFile(t, cn, layouttest.Own("alice", "Notes.md")); got != "# Notes\n\ntwo\n" {
		t.Errorf("the page: %q", got)
	}
	if got := uploadLandingFile(t, cn, upload); got != "two" {
		t.Errorf("the upload: %q", got)
	}
}

// An undo whose upload's folder is a link (to another's uploads) is
// refused, the folder it leads to left as it was.
func TestUndoLandingRefusesALinkOnTheWay(t *testing.T) {
	storeOnDiskOnly(t, "a folder made a symlink on disk")
	t.Parallel()
	cn := importOpContent(t)
	upload := layouttest.Uploads(layouttest.Own("alice"), "x.bin")
	sha := uploadLandingUndoable(t, cn, upload, []byte("one"), []byte("two"))
	dir := filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Own("alice")))
	elsewhere := filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Own("bob")))
	if err := os.MkdirAll(filepath.Dir(elsewhere), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, dir); err != nil {
		t.Fatal(err)
	}
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtOf(t, cn, upload, sha), "", nil); err == nil {
		t.Error("undone through a link")
	}
	if got, _ := os.ReadFile(filepath.Join(elsewhere, "x.bin")); string(got) != "two" { // bob's home has no store yet: read on disk
		t.Errorf("the file the link leads to: %q", got)
	}
}

// An undo of an upload holds no copy of its bytes: what it allocates for
// a 16 MiB upload is within 4 MiB of what it does for a 1 KiB one (git
// compares and streams them).
func TestUndoLandingHoldsNoCopy(t *testing.T) {
	storetest.NotYet(t, "an undo of an upload holds copies of its bytes (37 MiB for one of 16 MiB); owed b6-8b3 (content's undo or sqlitestore's reads)")
	alloc := func(size int) uint64 {
		cn := importOpContent(t)
		upload := layouttest.Uploads(layouttest.Own("alice"), "x.bin")
		sha := uploadLandingUndoable(t, cn, upload, bytes.Repeat([]byte("o"), size), bytes.Repeat([]byte("n"), size))
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		ph := sharedtest.HoldPages(t, cn)
		if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtOf(t, cn, upload, sha), "", nil); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		if got := uploadLandingFile(t, cn, layouttest.Uploads(layouttest.Own("alice"), "x.bin")); len(got) != size || got[0] != 'o' {
			t.Fatalf("undone to %d bytes", len(got))
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	small, large := alloc(1<<10), alloc(16<<20)
	if large > small+4<<20 {
		t.Errorf("an undo of 16 MiB allocated %d MiB, one of 1 KiB %d MiB", large>>20, small>>20)
	}
}

// An undo of a task and an upload together (written above the store and
// committed with the task files, until B6.1d2) writes the upload back as
// it was, its bytes streamed from the history.
func TestUndoLandingWithATaskWritesTheUploadBack(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	upload := layouttest.Uploads(layouttest.Own("alice"), "x.bin")
	undoHistoryCommit(t, cn, "Upload", map[string]string{upload: "one"})
	changed := undoHistoryCommit(t, cn, "Upload again", map[string]string{upload: "two"})
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "a task", false)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), append(versionAtMain(t, cn, storeHead(t, cn)), versionAtOf(t, cn, upload, changed)...), "", nil); err != nil {
		t.Fatal(err)
	}
	if got := uploadLandingFile(t, cn, upload); got != "one" {
		t.Errorf("the upload: %q", got)
	}
	if open := openByID(cn, "alice"); open[task.ID] != nil {
		t.Error("the task is still there")
	}
}

// An undo whose upload's write fails on the store's side (here more bytes
// than its size: ErrBodySize) is not worded as a file the history can't
// give: only a failure to read it is.
func TestUndoLandingWriteFailureIsNoUnreadFile(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	upload := layouttest.Uploads(layouttest.Own("alice"), "x.bin")
	sha := uploadLandingUndoable(t, cn, upload, []byte("uno"), []byte("dos"))
	plan, err := cn.undoPlanOf(alice, versionAtOf(t, cn, upload, sha))
	if err != nil {
		t.Fatal(err)
	}
	for i := range plan.Steps {
		if plan.Steps[i].Body != nil {
			plan.Steps[i].Size--
		}
	}
	unread := pages.MsgUndoFileUnreadable.With(layouttest.Uploads(layouttest.Own("alice"), "x.bin")).String()
	ph := sharedtest.HoldPages(t, cn)
	if _, _, _, err := cn.landUndo(ph, alice, plan, nil, ""); err == nil || err.Error() == unread || !errors.Is(err, storage.ErrBodySize) {
		t.Errorf("a write failure answered %v", err)
	}
	if got := uploadLandingFile(t, cn, layouttest.Uploads(layouttest.Own("alice"), "x.bin")); got != "dos" {
		t.Errorf("the upload: %q", got)
	}
}
