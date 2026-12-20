package shared

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// taskSwap4g1Shared: a wiki on two roots, the stores main and dev, each
// its own repository; alice in the group dev; the shared task m1 and
// dev's d1 written, each with an upload in its task's folder, committed.
// Skipped without git, or where the wiki is kept in another store.
func taskSwap4g1Shared(t *testing.T) *Shared {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	sh := spacedCallersShared(t, "main/_tasks/files/m1/_assets/a.png", "dev/_tasks/files/d1/_assets/b.png")
	withGroups(t, sh, nil, "alice:dev")
	sh.Cfg.Caps.History = true
	if err := sh.GitSetup(); err != nil {
		t.Fatal(err)
	}
	sh.HistoryKeys()
	sh.TaskFiles.CatchUp = nil // nothing left uncommitted to catch up
	if err := taskSwap4g1Write(sh, taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")); err != nil {
		t.Fatal(err)
	}
	return sh
}

// taskSwap4g1Write: m1 written as m's, d1 as d's, by alice.
func taskSwap4g1Write(sh *Shared, m, d taskmodel.Owner) error {
	sh.TaskFiles.Lock()
	defer sh.TaskFiles.Unlock()
	return sh.TaskFiles.WriteOpenLocked(access.AsUser("alice"), []*access.Task{{ID: "m1", Title: "M", Owner: m}, {ID: "d1", Title: "D", Owner: d}}, "Move tasks to another space")
}

// taskSwap4g1State: each store's head and status, and every file below
// the wiki's folder but the repositories' own, with its bytes.
func taskSwap4g1State(t *testing.T, sh *Shared) string {
	t.Helper()
	var b strings.Builder
	for _, key := range []string{"main", "dev"} {
		out, err := exec.Command("git", "-C", filepath.Join(sh.Cfg.Data, key), "log", "--format=%H", "-1").Output()
		if err != nil {
			t.Fatal(err)
		}
		st, _ := exec.Command("git", "-C", filepath.Join(sh.Cfg.Data, key), "status", "--porcelain").Output()
		b.WriteString(key + " " + string(out) + string(st))
		err = filepath.WalkDir(filepath.Join(sh.Cfg.Data, key), func(path string, e os.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case e.IsDir() && e.Name() == ".git":
				return filepath.SkipDir
			case !e.IsDir():
				text, err := os.ReadFile(path)
				b.WriteString(path + "=" + string(text) + "\n")
				return err
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

// A swap of two tasks across stores, each carrying an upload, is refused
// whole, nothing written in either store: each upload's bytes would go
// in its new store's part, and only a sequence's first part may hold an
// upload's bytes (store.LandSequence: bodyFirst), refused as a change
// across stores (storage.ErrAcrossStores). Their files go along as
// copies into the other store (carryTaskFiles: a Body there, the old
// file's removal after).
func TestTaskCarryingUploadsSwapRefused(t *testing.T) {
	shared, dev := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")
	sh := taskSwap4g1Shared(t)
	before := taskSwap4g1State(t, sh)
	if err := taskSwap4g1Write(sh, dev, shared); !errors.Is(err, storage.ErrAcrossStores) {
		t.Errorf("the swap answers %v, want it refused across stores", err)
	}
	if now := taskSwap4g1State(t, sh); now != before {
		t.Errorf("written:\n%s\nwas:\n%s", now, before)
	}
	if got := sh.TaskFiles.Find("m1"); got == nil || got.Owner != shared {
		t.Errorf("m1 is %+v after the refusal", got)
	}
	writes, _, err := sh.carryTaskFiles([]taskfiles.Moved{{ID: "m1", From: shared, To: dev}, {ID: "d1", From: dev, To: shared}})
	if err != nil || len(writes) != 4 {
		t.Fatalf("carried %+v, %v; want a copy and a removal each", writes, err)
	}
	for _, w := range writes {
		if w.From != "" || w.Body == nil && !w.Removes() {
			t.Errorf("carried %+v: want a copy's bytes or a removal, no move across stores", w)
		}
	}
}

// A task that carries an upload moved one way across stores (the shared
// m1 to dev) lands as a sequence: dev's part first, m1 in its file and
// the upload's bytes copied into its new folder, then main's, m1 out of
// its file and the old upload removed. Stopped between the parts (a
// kill), the start finishes it forward: m1 in dev's file alone, the
// upload in dev's folder with its bytes, none left in main, both
// repositories clean, no intent left.
func TestTaskCarryingUploadsMovesAcrossStores(t *testing.T) {
	sh := taskSwap4g1Shared(t)
	killed := errors.New("killed")
	sh.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return killed
		}
		return nil
	}
	if err := taskSwap4g1Write(sh, taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("dev")); !errors.Is(err, killed) {
		t.Fatalf("the move answers %v, want it stopped after its first part", err)
	}
	sh.Steps = nil
	data := sh.Cfg.Data
	moved, old := filepath.Join(data, "dev/_tasks/files/m1/_assets/a.png"), filepath.Join(data, "main/_tasks/files/m1/_assets/a.png")
	if b, err := os.ReadFile(moved); err != nil || string(b) != "bytes" {
		t.Errorf("stopped: the upload in dev %q, %v; want its bytes there, dev's part first", b, err)
	}
	sh.TaskFiles.Lock()
	err := sh.FinishSequences(t.Context())
	sh.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(moved); err != nil || string(b) != "bytes" {
		t.Errorf("after the start: the upload in dev %q, %v", b, err)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after the start: the old upload in main %v; want it removed", err)
	}
	if got := sh.TaskFiles.Find("m1"); got == nil || got.Owner != taskmodel.SpaceOwner("dev") {
		t.Errorf("after the start: m1 is %+v", got)
	}
	main, _ := os.ReadFile(filepath.Join(data, "main/_tasks/tasks.json"))
	if strings.Contains(string(main), "m1") {
		t.Errorf("after the start main's file holds m1: %s", main)
	}
	for _, key := range []string{"main", "dev"} {
		if st, err := exec.Command("git", "-C", filepath.Join(data, key), "status", "--porcelain").Output(); err != nil || len(st) > 0 {
			t.Errorf("%s not clean: %q, %v", key, st, err)
		}
	}
	if es, err := os.ReadDir(sh.StatePath("sequences")); err == nil && len(es) > 0 {
		t.Errorf("intents left after the start: %v", es)
	}
}
