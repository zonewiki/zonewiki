package pages

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// landFilesWrite: text written to rel in cn's wiki by hand (its folders
// made), as an edit on disk would.
func landFilesWrite(t *testing.T, cn *Pages, rel, text string) {
	t.Helper()
	accesstest.ByHand(t, cn.Access, rel, &text)
}

// landFilesStopAtKeep: cn's store runs do at the commit of the text kept
// first (a Landing of files on disk, the first to reach its step commit).
func landFilesStopAtKeep(cn *Pages, do func()) {
	done := false
	cn.Steps = func(step store.Step, l store.Landing) error {
		// On a store that keeps no text outside its versions there is
		// none to keep first: the operation's own landing, at its commit.
		if step == store.StepCommit && (len(l.Writes) == 0 || storetest.KeptWhole()) && !done {
			done = true
			do()
		}
		return nil
	}
}

// A write of three new pages whose second can't be written (its folder
// refuses) leaves none of them, nor a folder made for them: all or none
// (before B6.1a2 the first stayed, uncommitted).
func TestAWriteOfPagesLeavesNoneWhereOneCantBeWritten(t *testing.T) {
	storeOnDiskOnly(t, "a folder whose mode refuses a write")
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	locked := filepath.Join(cn.Cfg.Data, "main", "b")
	if err := os.Mkdir(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if f, err := os.Create(filepath.Join(locked, "probe")); err == nil {
		f.Close()
		t.Skip("the folder's mode keeps nobody out here (root?)")
	}
	_, err := cn.WritePagesOp(ph, access.AsUser("alice"), PagesWrite{Message: "Create three", Pages: []PageWrite{
		{Slug: "main/a/one", Text: "# One\n", IsNew: true}, {Slug: "main/b/two", Text: "# Two\n", IsNew: true}, {Slug: "main/c/three", Text: "# Three\n", IsNew: true},
	}})
	if err == nil || pagefiles.WrittenAnyway(err) {
		t.Errorf("%v: want the write's error, nothing written", err)
	}
	for _, rel := range []string{"main/a/one.md", "main/a", "main/b/two.md", "main/c/three.md", "main/c"} {
		if _, err := os.Lstat(filepath.Join(cn.Cfg.Data, rel)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s left: %v", rel, err)
		}
	}
}

// A page changed by hand after the text written over it was read (At, the
// read's stamp) is not overwritten: refused as changed meanwhile, its
// text kept.
func TestAWriteOfPagesRefusesAPageChangedSinceItsRead(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	_, at, err := cn.PageStore().Read(context.Background(), "main/index")
	if err != nil {
		t.Fatal(err)
	}
	landFilesWrite(t, cn, "main/index.md", "# Home\n\nTyped by hand meanwhile.\n")
	_, err = cn.WritePagesOp(ph, access.AsUser("alice"), PagesWrite{Message: "Change index", What: "main/index",
		Pages: []PageWrite{{Slug: "main/index", Text: "# Home\n\nWelcome, again.\n", At: at}}})
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || err.Error() != MsgPageChangedMeanwhile.With("main/index").String() {
		t.Errorf("%v: want %q", err, MsgPageChangedMeanwhile.With("main/index"))
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/index.md"); got != "# Home\n\nTyped by hand meanwhile.\n" {
		t.Errorf("index.md holds %q", got)
	}
}

// A new page made by hand while the write commits the text kept first
// (between its look and its write) is not overwritten: the write is
// refused as the page existing, nothing of it written, and an import so
// refused takes its uploads away again.
func TestAWriteOfPagesRefusesAPageMadeMeanwhile(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	landFilesWrite(t, cn, "main/index.md", "# Home\n\nAn auto-save.\n")
	landFilesStopAtKeep(cn, func() { landFilesWrite(t, cn, "main/n.md", "# Mine\n") })
	_, err := cn.WritePagesOp(ph, access.AsUser("alice"), PagesWrite{Message: "Two", What: "main/index", Pages: []PageWrite{
		{Slug: "main/index", Text: "# Home\n\nNew.\n"}, {Slug: "main/n", Text: "# Theirs\n", IsNew: true},
	}})
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedExists {
		t.Errorf("%v: want n refused as existing", err)
	}
	for rel, text := range map[string]string{"main/n.md": "# Mine\n", "main/index.md": "# Home\n\nAn auto-save.\n"} {
		if got, _ := accesstest.DataFile(t, cn.Access, rel); got != text {
			t.Errorf("%s holds %q, want %q", rel, got, text)
		}
	}

	landFilesWrite(t, cn, "main/index.md", "# Home\n\nAnother auto-save.\n")
	landFilesStopAtKeep(cn, func() { landFilesWrite(t, cn, "main/my-vault/garden.md", "# Mine\n") })
	if _, err := cn.ImportOp(ph, access.AsUser("alice"), "main/my-vault", moveVaultPlan("main/my-vault"), moveVaultFiles, "My Vault", ""); err == nil || pagefiles.WrittenAnyway(err) {
		t.Errorf("%v: want the import refused, nothing written", err)
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/my-vault/garden.md"); got != "# Mine\n" {
		t.Errorf("garden.md holds %q", got)
	}
	if _, ok := accesstest.DataFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "pic.png")); ok {
		t.Error("the import's upload left after it was refused")
	}
}

// An import whose pages are placed but not committed (a stop at the step
// commit) says so (written anyway), and keeps its uploads, its pages and
// both as alice's drafts: never "nothing written".
func TestAnImportNotCommittedKeepsItsUploads(t *testing.T) {
	t.Parallel()
	anImportNotCommittedKeepsItsUploads(t)
}

// TestAnImportNotCommittedKeepsItsUploads on SQLite.
func TestOnSQLiteAnImportNotCommittedKeepsItsUploads(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAnImportNotCommittedKeepsItsUploads")
	anImportNotCommittedKeepsItsUploads(t)
}

// anImportNotCommittedKeepsItsUploads: TestAnImportNotCommittedKeepsItsUploads, on the store in use.
func anImportNotCommittedKeepsItsUploads(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && len(l.Writes) > 0 {
			return errors.New("stopped at commit")
		}
		return nil
	}
	_, err := cn.ImportOp(ph, access.AsUser("alice"), "main/my-vault", moveVaultPlan("main/my-vault"), moveVaultFiles, "My Vault", "")
	if storetest.KeptWhole() { // a landing whole: stopped at its commit, nothing of it written
		if err == nil || pagefiles.WrittenAnyway(err) {
			t.Errorf("%v: want refused, nothing written", err)
		}
		for _, rel := range []string{layouttest.Uploads(layouttest.Main, "pic.png"), "main/my-vault/garden.md"} {
			if _, ok := accesstest.DataFile(t, cn.Access, rel); ok {
				t.Errorf("%s written", rel)
			}
		}
		return
	}
	if !pagefiles.WrittenAnyway(err) {
		t.Errorf("%v: want written, not committed", err)
	}
	for _, rel := range []string{layouttest.Uploads(layouttest.Main, "pic.png"), "main/my-vault/garden.md"} {
		p := filepath.Join(cn.Cfg.Data, rel)
		if _, ok := accesstest.DataFile(t, cn.Access, rel); !ok || draftWriterOf(cn, p) != "alice" {
			t.Errorf("%s: there %v, draft of %q", rel, ok, draftWriterOf(cn, p))
		}
	}
}

// landFilesEditOnOpen: an import's files, but the second Open of name
// (the copy's: the first is the look before the home is read) runs open
// first, a hand edit during the copy of the uploads.
type landFilesEditOnOpen struct {
	fs.FS
	open   func(name string)
	name   string
	opens  int
	edited bool
}

// Open: the file name of src, after the hand edit at the second open.
func (e *landFilesEditOnOpen) Open(name string) (fs.File, error) {
	if name == e.name {
		if e.opens++; e.opens == 2 {
			e.edited = true
			e.open(name)
		}
	}
	return e.FS.Open(name)
}

// The home page edited by hand while an import copies its uploads (after
// the home was read, before its line is written) is not overwritten: the
// import is refused as the home changed meanwhile, its uploads taken
// away again (the import's text was built on the home as it was read).
func TestAnImportRefusesAHomeChangedDuringItsCopy(t *testing.T) {
	t.Parallel()
	anImportRefusesAHomeChangedDuringItsCopy(t)
}

// TestAnImportRefusesAHomeChangedDuringItsCopy on SQLite.
func TestOnSQLiteAnImportRefusesAHomeChangedDuringItsCopy(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAnImportRefusesAHomeChangedDuringItsCopy")
	anImportRefusesAHomeChangedDuringItsCopy(t)
}

// anImportRefusesAHomeChangedDuringItsCopy: TestAnImportRefusesAHomeChangedDuringItsCopy, on the store in use.
func anImportRefusesAHomeChangedDuringItsCopy(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	edit := func(string) { landFilesWrite(t, cn, "main/index.md", "# Home\n\nTyped by hand during the copy.\n") }
	src := &landFilesEditOnOpen{FS: moveVaultFiles, name: "My Vault/attachments/pic.png", open: edit}
	if storetest.KeptWhole() {
		// SQLite copies the uploads inside its landing's transaction, whose
		// one write connection a hand's Land waits for: the hand edit lands
		// at the import's own step commit, before that transaction.
		src.edited = true
		src.name = ""
		landFilesStopAtKeep(cn, func() { edit("") })
	}
	_, err := cn.ImportOp(ph, access.AsUser("alice"), "main/my-vault", moveVaultPlan("main/my-vault"), src, "My Vault", "")
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || err.Error() != msgImportChangedMeanwhile.With("main/index").String() {
		t.Errorf("%v: want %q", err, msgImportChangedMeanwhile.With("main/index"))
	}
	if !src.edited {
		t.Fatal("the upload was never opened")
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/index.md"); got != "# Home\n\nTyped by hand during the copy.\n" {
		t.Errorf("index.md holds %q", got)
	}
	for _, rel := range []string{layouttest.Uploads(layouttest.Main, "pic.png"), "main/my-vault/garden.md"} {
		if _, ok := accesstest.DataFile(t, cn.Access, rel); ok {
			t.Errorf("%s left after the import was refused", rel)
		}
	}
}

// A note whose name is taken meanwhile (storage.ErrChanged) is tried
// again once; taken again on the second try, it is refused as the name
// taken, not answered as the store's error; one written all the same
// (ErrNotCommitted) is never tried again, whatever else it wraps.
func TestANoteWhoseNameStaysTakenIsRefused(t *testing.T) {
	t.Parallel()
	changed := fmt.Errorf("%q is there: %w", "n.md", storage.ErrChanged)
	written := pagefiles.NotCommitted(fmt.Errorf("%w: %w", storage.ErrNotCommitted, changed))
	if retry, err := noteLanded("n", written, 1); retry || err != written {
		t.Errorf("written all the same: retry %v, %v; want its error, no retry", retry, err)
	}
	if retry, err := noteLanded("n", changed, 1); !retry || err != nil {
		t.Errorf("first try: retry %v, %v", retry, err)
	}
	retry, err := noteLanded("n", changed, 2)
	if r, ok := refusal.RefusalOf(err); retry || !ok || r.Kind != refusal.RefusedExists || err.Error() != msgPageExists.With("n").String() {
		t.Errorf("second try: retry %v, %v: want %q", retry, err, msgPageExists.With("n"))
	}
}
