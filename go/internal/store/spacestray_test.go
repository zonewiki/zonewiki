package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// spaceStrayFile: a file named name put in st's .zone/sequences, which
// is no sequence.
func spaceStrayFile(t *testing.T, st *Store, name string) {
	t.Helper()
	top := st.StatePath(sequencesFolder)
	if err := os.MkdirAll(top, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(top, name), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A file in .zone/sequences is no sequence to every reader of the
// folder, as to the space intents': the moves' check of the open losses
// reads none, the admin's list shows none, the start finishes and keeps
// none (it stays on disk), said once.
func TestSpaceStraySkippedByEveryReader(t *testing.T) {
	st, _, _, _ := routedStore(t)
	spaceStrayFile(t, st, ".DS_Store")
	out := finishStderr(t, func() {
		if err := st.FinishSequences(t.Context()); err != nil {
			t.Error(err)
		}
	})
	if strings.Contains(out, "isn't finished") || !strings.Contains(out, "no sequence: skipped") {
		t.Errorf("the start's log:\n%s", out)
	}
	if losses, err := st.openLosses(); err != nil || len(losses) != 0 {
		t.Errorf("openLosses beside a stray file: %v, %v", losses, err)
	}
	if open, err := st.OpenSequences(); err != nil || len(open) != 0 {
		t.Errorf("OpenSequences beside a stray file: %+v, %v", open, err)
	}
	if _, err := os.Stat(st.StatePath(sequencesFolder, ".DS_Store")); err != nil {
		t.Errorf("the stray file: %v", err)
	}
}

// A stray file is said in the log once, not at every landing; again
// after a reload (tookSettings).
func TestSpaceStrayLoggedOnce(t *testing.T) {
	st, _, _, _ := routedStore(t)
	spaceStrayFile(t, st, "notes.txt")
	out := finishStderr(t, func() {
		for _, rel := range []string{"main/a.md", "main/b.md", "main/c.md"} {
			if err := spaceIntentLand(t, st, rel); err != nil {
				t.Fatal(err)
			}
		}
	})
	if n := strings.Count(out, "notes.txt is no folder"); n != 1 {
		t.Errorf("said %d times in three landings:\n%s", n, out)
	}
	out = finishStderr(t, func() {
		st.tookSettings(st.Settings(), st.Settings())
		if err := spaceIntentLand(t, st, "main/d.md"); err != nil {
			t.Fatal(err)
		}
	})
	if n := strings.Count(out, "notes.txt is no folder"); n != 1 {
		t.Errorf("said %d times after a reload:\n%s", n, out)
	}
}

// While a space's intent is open, a landing of a file under the wiki's
// folder that no store holds, or of one outside the wiki, is refused as
// held (never skipped as no store's).
func TestSpaceIntentRefusesPathsNoStoreHolds(t *testing.T) {
	st, _, _, _ := routedStore(t)
	spaceIntentWrite(t, st, "dev", "~/alice/plans")
	for name, p := range map[string]string{
		"in no store":      filepath.Join(st.Cfg.Data, "loose.md"),
		"outside the wiki": filepath.Join(t.TempDir(), "x.md"),
	} {
		err := st.spaceWaits(Landing{User: "alice", Message: "Write x", Also: []string{p}})
		if !errors.Is(err, storage.ErrSpaceMoving) {
			t.Errorf("%s: %v, want refused as held", name, err)
		}
	}
}
