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

// A task that carries its uploads moved across stores is refused whole,
// nothing written in either store: its files go along as moves
// (carryTaskFiles: Write.From), which no landing makes across stores
// (storage.ErrAcrossStores). So is a swap carrying uploads both ways,
// which would hold an upload's bytes in two stores' parts were they
// copied (store.LandSequence refuses that too: bodyFirst).
func TestTaskCarryingUploadsAcrossStoresRefused(t *testing.T) {
	shared, dev := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")
	for _, c := range []struct {
		name string
		m, d taskmodel.Owner
	}{
		{"m1 to dev", dev, dev},
		{"a swap, both ways", dev, shared},
	} {
		t.Run(c.name, func(t *testing.T) {
			sh := taskSwap4g1Shared(t)
			before := taskSwap4g1State(t, sh)
			if err := taskSwap4g1Write(sh, c.m, c.d); !errors.Is(err, storage.ErrAcrossStores) {
				t.Errorf("the move answers %v, want it refused across stores", err)
			}
			if now := taskSwap4g1State(t, sh); now != before {
				t.Errorf("written:\n%s\nwas:\n%s", now, before)
			}
			if got := sh.TaskFiles.Find("m1"); got == nil || got.Owner != shared {
				t.Errorf("m1 is %+v after the refusal", got)
			}
			moved := []taskfiles.Moved{{ID: "m1", From: shared, To: c.m}}
			if c.d != dev {
				moved = append(moved, taskfiles.Moved{ID: "d1", From: dev, To: c.d})
			}
			writes, err := sh.carryTaskFiles(moved)
			if err != nil || len(writes) != len(moved) {
				t.Fatalf("carried %+v, %v", writes, err)
			}
			for _, w := range writes {
				if w.From == "" || strings.SplitN(w.From, "/", 2)[0] == strings.SplitN(w.Rel, "/", 2)[0] {
					t.Errorf("carried %+v: want a move from the other store", w)
				}
			}
		})
	}
}
