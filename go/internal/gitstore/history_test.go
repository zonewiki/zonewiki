package gitstore

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"zonewiki/internal/storage/storagetest"
)

// historyStampOf: st's history stamp, failing the test on an error.
func historyStampOf(t *testing.T, st *Store) string {
	t.Helper()
	at, err := st.Stamp(context.Background())
	if err != nil || at.IsZero() {
		t.Fatalf("Stamp: %v %v", at, err)
	}
	return at.String()
}

// historyWriteAnew: the file p written anew as git writes its index (a new
// file renamed over it), with the same size and modification time.
func historyWriteAnew(t *testing.T, p string) {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p+".lock", text, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p+".lock", st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(p+".lock", p); err != nil {
		t.Fatal(err)
	}
}

// The history's stamp moves with the reflog (a commit, a reset) and with
// git's index written anew (an add, a checkout), though its size and time
// stay (on Linux, by the change time and inode); it stays through a hand edit of a page, which the page's own stamp
// speaks for (storage.History.Stamp).
func TestGitstoreHistoryStampMovesWithTheLogAndTheIndex(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{
		"main/notes/a.md": "# A\n", ".git/logs/HEAD": "0 1 commit\n", ".git/index": "DIRC",
	})
	ctx := context.Background()
	first := historyStampOf(t, st)
	if again := historyStampOf(t, st); again != first {
		t.Errorf("unchanged: %s, then %s", first, again)
	}
	page, err := st.Stat(ctx, "main/notes/a")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(st.root, "main", "notes", "a.md"), []byte("# Bee\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if now, err := st.Stat(ctx, "main/notes/a"); err != nil || now.At == page.At {
		t.Errorf("the page's stamp after a hand edit: %v %v", now.At, err)
	}
	if now := historyStampOf(t, st); now != first {
		t.Errorf("a hand edit moved the history's stamp: %s, then %s", first, now)
	}
	historyWriteAnew(t, filepath.Join(st.root, ".git", "index"))
	added := historyStampOf(t, st)
	// Only Linux's stamp has the change time and the inode (stamp_linux.go);
	// elsewhere the modification time and size, which this write keeps.
	if added == first && runtime.GOOS == "linux" {
		t.Error("the index written anew left the stamp")
	}
	log, err := os.OpenFile(filepath.Join(st.root, ".git", "logs", "HEAD"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	log.WriteString("1 2 commit\n")
	log.Close()
	if now := historyStampOf(t, st); now == added || now == first {
		t.Error("a commit left the stamp")
	}
	if now, err := RepoStamp(ctx, st.root); err != nil || now.String() != historyStampOf(t, st) {
		t.Errorf("RepoStamp of the folder: %v %v", now, err)
	}
	// No index yet (git init, nothing added): a stamp, not an error.
	if err := os.Remove(filepath.Join(st.root, ".git", "index")); err != nil {
		t.Fatal(err)
	}
	historyStampOf(t, st)
}

// Where the history's stamp can't be told it is an error, never a stamp a
// cache would take for "unchanged": no reflog, an index that can't be
// looked at (here a link to itself), a context ended.
func TestGitstoreHistoryStampFailsWhereItCantTell(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"main/notes/a.md": "# A\n"})
	ctx := context.Background()
	if at, err := st.Stamp(ctx); !errors.Is(err, fs.ErrNotExist) || !at.IsZero() {
		t.Errorf("no repository: %v %v", at, err)
	}
	gitstoreWithFile(t, st.root, ".git/logs/HEAD")
	historyStampOf(t, st)
	index := filepath.Join(st.root, ".git", "index")
	if err := os.Symlink("index", index); err != nil {
		t.Fatal(err)
	}
	if at, err := st.Stamp(ctx); err == nil || !at.IsZero() {
		t.Errorf("an index that can't be looked at: %v %v", at, err)
	}
	ended, cancel := context.WithCancel(ctx)
	cancel()
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if at, err := st.Stamp(ended); !errors.Is(err, context.Canceled) || !at.IsZero() {
		t.Errorf("an ended context: %v %v", at, err)
	}
}

// gitstoreWithFile: an empty file at rel in the folder dir.
func gitstoreWithFile(t *testing.T, dir, rel string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}
