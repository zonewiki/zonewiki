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
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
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

// An upload rests on what its "replace?" question saw: a file put at the
// name since (where none was seen, as for unique=1 and an assistant's free
// name too), or changed since it was seen, refuses it as uploaded
// meanwhile, the file there kept; over the file seen it is written.
func TestUploadLandingRestsOnWhatWasSeen(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice, main := access.AsUser("alice"), cn.PlaceOf("index")
	seen, there, err := cn.SeeUpload(main, "a.png")
	if err != nil || there {
		t.Fatalf("nothing there yet: %v %v", there, err)
	}
	storeByHand(t, cn, "_assets/a.png", storeText("theirs"))
	if err := cn.StoreUpload(alice, main, "a.png", strings.NewReader("mine"), "", seen); !pages.UploadedMeanwhile(err) {
		t.Errorf("an upload over a file put there since: %v", err)
	}
	if got := uploadLandingFile(t, cn, "_assets/a.png"); got != "theirs" {
		t.Errorf("the file put there since holds %q", got)
	}
	if seen, _, err = cn.SeeUpload(main, "a.png"); err != nil {
		t.Fatal(err)
	}
	storeByHand(t, cn, "_assets/a.png", storeText("changed again"))
	if err := cn.StoreUpload(alice, main, "a.png", strings.NewReader("mine"), "", seen); !pages.UploadedMeanwhile(err) {
		t.Errorf("an upload over a file changed since it was seen: %v", err)
	}
	if got := uploadLandingFile(t, cn, "_assets/a.png"); got != "changed again" {
		t.Errorf("the file changed since holds %q", got)
	}
	if seen, _, err = cn.SeeUpload(main, "a.png"); err != nil {
		t.Fatal(err)
	}
	if err := cn.StoreUpload(alice, main, "a.png", strings.NewReader("mine"), "", seen); err != nil {
		t.Fatal(err)
	}
	if got := uploadLandingFile(t, cn, "_assets/a.png"); got != "mine" {
		t.Errorf("over the file seen: %q", got)
	}
	if name, err := cn.StoreFreeUpload(alice, main, "a.png", strings.NewReader("free"), ""); err != nil || name != "a-2.png" {
		t.Errorf("a free name: %q %v", name, err)
	}
}

// An upload whose place's folder can't be looked at (EACCES) is refused
// with the words for one that can't be written now, never as a bad name,
// and never read as nothing there (no "replace?" question, a free name
// taken for one): nothing is written.
func TestUploadLandingRefusesWhatItCantLookAt(t *testing.T) {
	storeOnDiskOnly(t, "a folder whose mode keeps it from being looked into; SQLite's case: TestOnSQLiteUploadLandingRefusesWhatItCantLookAt")
	t.Parallel()
	cn := importOpContent(t)
	alice, main := access.AsUser("alice"), cn.PlaceOf("index")
	putFile(t, cn, "_assets/a.png", []byte("kept"))
	uploadLandingLocked(t, cn, "_assets", 0)
	want := pages.MsgUploadUnwritable.With("a.png").String()
	if _, there, err := cn.SeeUpload(main, "a.png"); err == nil || err.Error() != want {
		t.Errorf("the question saw there=%v and %v, want %q", there, err, want)
	}
	if err := cn.StoreUpload(alice, main, "a.png", strings.NewReader("mine"), "", shared.UploadSeen{}); err == nil || err.Error() != want {
		t.Errorf("an upload into a folder it can't look at: %v, want %q", err, want)
	}
	if name, err := cn.StoreFreeUpload(alice, main, "a.png", strings.NewReader("mine"), ""); err == nil || err.Error() != want {
		t.Errorf("a free name in a folder it can't look at: %q %v, want %q", name, err, want)
	}
	if _, err := cn.FreeUploadName(main, "a.png"); err == nil {
		t.Error("a name the store can't look at was free")
	}
	_ = os.Chmod(filepath.Join(cn.Cfg.Data, "_assets"), 0o777)
	if names := moveAssetNames(t, cn); len(names) != 1 || uploadLandingFile(t, cn, "_assets/a.png") != "kept" {
		t.Errorf("the folder holds %q", names)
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

// An upload whose size can't be told is an error before the store is
// asked, nothing written: never a size 0 that asks no room.
func TestUploadLandingSizeUntoldRefuses(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	if err := cn.StoreUpload(access.AsUser("alice"), cn.PlaceOf("index"), "a.png", uploadLandingNoSeek{strings.NewReader("x")}, "", shared.UploadSeen{}); err == nil || errors.Is(err, storage.ErrBodySize) {
		t.Errorf("an upload whose size can't be told: %v", err)
	}
	if names := moveAssetNames(t, cn); len(names) != 0 {
		t.Errorf("written: %q", names)
	}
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

// An import's files land with its pages, in one landing: a file that
// can't be read, a page made meanwhile and a file uploaded meanwhile at
// one of its names each leave nothing of it, no page, no file.
func TestImportLandingIsAllOrNone(t *testing.T) {
	t.Parallel()
	for name, then := range map[string]func(t *testing.T, cn *Content) func(){
		"a file unread": func(*testing.T, *Content) func() { return nil },
		"a page meanwhile": func(t *testing.T, cn *Content) func() {
			return func() { putFile(t, cn, "vault/garden.md", []byte("# Theirs\n")) }
		},
		"a file meanwhile": func(t *testing.T, cn *Content) func() {
			return func() { putFile(t, cn, "_assets/deck.pdf", []byte("theirs")) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			if name != "a file unread" {
				storeOnDiskOnly(t, "a write between the landing's reads: SQLite's landing is one transaction, the write waits for it")
			}
			t.Parallel()
			cn := importOpContent(t)
			src := uploadLandingFS{MapFS: moveVaultFiles, at: "My Vault/deck.pdf", then: then(t, cn)}
			if _, err := cn.ImportOp(access.AsUser("alice"), "vault", moveVaultPlan("vault"), src, "", ""); err == nil {
				t.Fatal("imported")
			}
			if got := uploadLandingFile(t, cn, "_assets/pic.png"); got != "" {
				t.Errorf("a file of it left: %q", got)
			}
			if _, there := moveDataFile(t, cn, "vault/index.md"); there {
				t.Error("its index left")
			}
		})
	}
}

// An import whose place's uploads can't be looked at is refused with the
// cause (the name's planning fails), never its files left out as having
// no name.
func TestImportLandingNameUntoldRefuses(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unreadable")
	t.Parallel()
	cn := importOpContent(t)
	putFile(t, cn, "_assets/old.png", []byte("x"))
	uploadLandingLocked(t, cn, "_assets", 0)
	opts, err := cn.ImportOptions(access.AsUser("alice"), "vault")
	if err != nil {
		t.Fatal(err)
	}
	if name, err := opts.FileName("pic.png"); err == nil {
		t.Errorf("a name in a folder it can't look at: %q and no error", name)
	} else if _, ok := refusal.RefusalOf(err); !ok {
		t.Errorf("not said as a refusal: %v", err)
	}
}

// uploadLandingUndoable: a page and an upload of alice's, made, then
// changed in one commit: that commit's sha.
func uploadLandingUndoable(t *testing.T, cn *Content, upload string, before, after []byte) string {
	t.Helper()
	undoHistoryCommit(t, cn, "Create", map[string]string{"spaces/~/alice/Notes.md": "# Notes\n", upload: string(before)})
	return undoHistoryCommit(t, cn, "Save", map[string]string{"spaces/~/alice/Notes.md": "# Notes\n\ntwo\n", upload: string(after)})
}

// An undo of a page and an upload whose upload can't be written (its
// folder read-only) writes neither: one landing, all or none.
func TestUndoLandingIsAllOrNone(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	upload := "spaces/~/alice/_assets/x.bin"
	sha := uploadLandingUndoable(t, cn, upload, []byte("one"), []byte("two"))
	if store.OpenStore != nil { // no folder's mode: the landing fails at its commit
		cn.Steps = func(step store.Step, l store.Landing) error {
			if step == store.StepCommit && len(l.Writes) > 0 {
				return errors.New("stopped at commit")
			}
			return nil
		}
	} else {
		uploadLandingLocked(t, cn, "spaces/~/alice/_assets", 0o555)
	}
	if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{sha}, "", nil); err == nil {
		t.Fatal("undone")
	}
	if got := uploadLandingFile(t, cn, "spaces/~/alice/Notes.md"); got != "# Notes\n\ntwo\n" {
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
	upload := "spaces/~/alice/_assets/x.bin"
	sha := uploadLandingUndoable(t, cn, upload, []byte("one"), []byte("two"))
	dir := filepath.Join(cn.Cfg.Data, "spaces/~/alice/_assets")
	elsewhere := filepath.Join(cn.Cfg.Data, "spaces/~/bob/_assets")
	if err := os.MkdirAll(filepath.Dir(elsewhere), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{sha}, "", nil); err == nil {
		t.Error("undone through a link")
	}
	if got := uploadLandingFile(t, cn, "spaces/~/bob/_assets/x.bin"); got != "two" {
		t.Errorf("the file the link leads to: %q", got)
	}
}

// An undo of an upload holds no copy of its bytes: what it allocates for
// a 16 MiB upload is within 4 MiB of what it does for a 1 KiB one (git
// compares and streams them).
func TestUndoLandingHoldsNoCopy(t *testing.T) {
	storeNotYet(t, "an undo of an upload holds copies of its bytes (37 MiB for one of 16 MiB); owed b6-8b3 (content's undo or sqlitestore's reads)")
	alloc := func(size int) uint64 {
		cn := importOpContent(t)
		sha := uploadLandingUndoable(t, cn, "spaces/~/alice/_assets/x.bin", bytes.Repeat([]byte("o"), size), bytes.Repeat([]byte("n"), size))
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{sha}, "", nil); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		if got := uploadLandingFile(t, cn, "spaces/~/alice/_assets/x.bin"); len(got) != size || got[0] != 'o' {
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
	upload := "spaces/~/alice/_assets/x.bin"
	undoHistoryCommit(t, cn, "Upload", map[string]string{upload: "one"})
	changed := undoHistoryCommit(t, cn, "Upload again", map[string]string{upload: "two"})
	task := newTestTask(t, cn, "alice", "a task", false)
	if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{storeHead(t, cn), changed}, "", nil); err != nil {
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
	sha := uploadLandingUndoable(t, cn, "spaces/~/alice/_assets/x.bin", []byte("uno"), []byte("dos"))
	plan, err := cn.undoPlanOf(alice, []string{sha})
	if err != nil {
		t.Fatal(err)
	}
	for i := range plan.Steps {
		if plan.Steps[i].Body != nil {
			plan.Steps[i].Size--
		}
	}
	unread := pages.MsgUndoFileUnreadable.With("spaces/~/alice/_assets/x.bin").String()
	if _, err := cn.landUndo(alice, plan, nil, plan.Message()); err == nil || err.Error() == unread || !errors.Is(err, storage.ErrBodySize) {
		t.Errorf("a write failure answered %v", err)
	}
	if got := uploadLandingFile(t, cn, "spaces/~/alice/_assets/x.bin"); got != "dos" {
		t.Errorf("the upload: %q", got)
	}
}
