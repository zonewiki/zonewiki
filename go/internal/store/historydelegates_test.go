package store

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
)

// What the history itself answers is held where it is written: the
// contract storagetest.RunHistory and gitstore's history tests. Here only
// that the store hands on "couldn't say" as it opens it (storeHistory).

// historyDelegatesRefuse: each read of st's history (versionReadsRepo's,
// its .git or folder gone) says it couldn't, never "none".
func historyDelegatesRefuse(t *testing.T, st *Store, wrote, changed string) {
	t.Helper()
	if sha, err := portHeadErr(st); err == nil {
		t.Errorf("Head: %q", sha)
	}
	if cs, err := portChanges(st, storage.LogAsk{In: storage.Whole(), Max: 1}); err == nil {
		t.Errorf("Log: %v", cs)
	}
	if cs, err := portChanges(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(wrote), Max: 1}); err == nil {
		t.Errorf("Log after a version: %v", cs)
	}
	if cs, err := portChangesOf(st, []string{changed}, true); err == nil {
		t.Errorf("Changes: %v", cs)
	}
	if text, err := portText(st, changed, "a.md"); err == nil {
		t.Errorf("TextAt: %q", text)
	}
	h, ctx, cancel, err := portHistory(st)
	if err != nil {
		return // it couldn't be opened, and says so
	}
	defer cancel()
	n := 0
	if err := h.Deleted(ctx, storage.DeletedAsk{In: storage.Whole()}, func(storage.Removal) bool { n++; return true }); err == nil {
		t.Errorf("Deleted: no error, %d handed out", n)
	}
}

// Where the wiki's .git is gone under a running wiki, its history says it
// couldn't: "no .git" is never read as "no history", though git works.
func TestHistoryDelegatesRefuseWithoutTheRepository(t *testing.T) {
	t.Parallel()
	st, wrote, changed, _ := versionReadsRepo(t)
	dotGit := filepath.Join(gitStoreMain(st).dir(), ".git")
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil {
		t.Fatal(err)
	}
	historyDelegatesRefuse(t, st, wrote, changed)
}

// The same where the wiki's folder can't be opened (gone, as a volume
// unmounted under a running wiki).
func TestHistoryDelegatesRefuseWithoutTheFolder(t *testing.T) {
	t.Parallel()
	st, wrote, changed, _ := versionReadsRepo(t)
	st.Cfg.Data = filepath.Join(t.TempDir(), "gone")
	historyDelegatesRefuse(t, st, wrote, changed)
}
