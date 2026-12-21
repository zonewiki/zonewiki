package shared

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// tasksInPart4g2Shared: a wiki on two roots, the stores main and dev,
// each its own repository; alice in the group dev; the shared task m1
// written, committed. Skipped without git, or where the wiki is kept in
// another store.
func tasksInPart4g2Shared(t *testing.T) *Shared {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	sh := spacedCallersShared(t)
	withGroups(t, sh, nil, "alice:dev")
	sh.Cfg.Caps.History = true
	if err := sh.GitSetup(); err != nil {
		t.Fatal(err)
	}
	sh.HistoryKeys()
	sh.TaskFiles.CatchUp = nil
	sh.TaskFiles.Lock()
	defer sh.TaskFiles.Unlock()
	if err := sh.TaskFiles.WriteOpenLocked(access.AsUser("alice"), []*access.Task{{ID: "m1", Title: "M", Owner: taskmodel.SharedOwner()}}, "Add task"); err != nil {
		t.Fatal(err)
	}
	return sh
}

// LandFiles with task files moved across stores, as a sequence, whose
// later part fails (main's tasks folder unwritable once dev's part
// landed): made in part, it is answered ErrTasksMadeInPart, a change of
// the task files, never as written anyway (saved), though dev's part is.
// A rewrite (a tag's rename) made in part so is answered as the store
// did (written anyway): its caller says what was made.
func TestLandFilesTasksMadeInPartNotSaved(t *testing.T) {
	for _, kind := range []string{store.SequenceTasks, store.SequenceMove, store.SequenceTag} {
		t.Run(kind, func(t *testing.T) { tasksInPart4g2Land(t, kind) })
	}
}

// tasksInPart4g2Land: TestLandFilesTasksMadeInPartNotSaved with a
// sequence of kind.
func tasksInPart4g2Land(t *testing.T, kind string) {
	sh := tasksInPart4g2Shared(t)
	dir := filepath.Join(sh.Cfg.Data, "main", "_tasks")
	sh.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepPart && len(l.Writes) > 0 && strings.HasPrefix(l.Writes[0].Rel, "dev/") {
			return os.Chmod(dir, 0o555)
		}
		return nil
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	var err error
	sh.TaskFiles.Lock()
	tl, err := sh.TaskFiles.PlanLocked(access.AsUser("alice"), []taskmodel.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")}, func(t *access.Task) bool {
		if t.ID != "m1" {
			return false
		}
		t.Owner = taskmodel.SpaceOwner("dev")
		return true
	})
	if err == nil {
		seq := &store.Sequence{Kind: kind, Say: func(store.SequencePart) string { return "Move tasks to another space" }}
		var landed filesLanded
		sh.WithPagesLocked(func(ph PagesHeld) {
			_, landed, err = sh.LandFiles(ph, access.AsUser("alice"), nil, FileWrites{Asked: true, Tasks: tl, Sequence: seq}, store.Landing{User: "alice", Message: "Move tasks to another space"})
		})
		tl.Settle(landed.D, err)
	}
	sh.TaskFiles.Unlock()
	switch {
	case kind == store.SequenceTag && (errors.Is(err, ErrTasksMadeInPart) || !pagefiles.WrittenAnyway(err)):
		t.Fatalf("a rewrite made in part, answered %v; want written anyway, as the store said", err)
	case kind != store.SequenceTag && (!errors.Is(err, ErrTasksMadeInPart) || !errors.Is(err, storage.ErrChanged) || pagefiles.WrittenAnyway(err)):
		t.Fatalf("made in part, answered %v; want ErrTasksMadeInPart, not written anyway", err)
	}
	out, gitErr := exec.Command("git", "-C", filepath.Join(sh.Cfg.Data, "dev"), "log", "--format=%s").Output()
	if gitErr != nil || !strings.Contains(string(out), "Move tasks to another space") {
		t.Errorf("dev's history %q, %v: want its part landed", out, gitErr)
	}
}

// LandFiles with task files moved across stores whose every part landed
// but dev's commit was refused (its branch locked): the move is made
// whole, so it is answered as one store answers it, written but not
// committed, never ErrTasksMadeInPart.
func TestLandFilesTasksAcrossStoresNotCommittedWrittenAnyway(t *testing.T) {
	sh := tasksInPart4g2Shared(t)
	dev := filepath.Join(sh.Cfg.Data, "dev", ".git")
	head, err := os.ReadFile(filepath.Join(dev, "HEAD"))
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: ")
	if err != nil || !ok {
		t.Fatalf("dev's HEAD: %v %q", err, head)
	}
	if err := os.WriteFile(filepath.Join(dev, filepath.FromSlash(ref)+".lock"), nil, 0o666); err != nil {
		t.Fatal(err)
	}
	sh.TaskFiles.Lock()
	tl, err := sh.TaskFiles.PlanLocked(access.AsUser("alice"), []taskmodel.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")}, func(t *access.Task) bool {
		if t.ID != "m1" {
			return false
		}
		t.Owner = taskmodel.SpaceOwner("dev")
		return true
	})
	if err == nil {
		seq := &store.Sequence{Kind: store.SequenceTasks, Say: func(store.SequencePart) string { return "Move tasks to another space" }}
		var landed filesLanded
		sh.WithPagesLocked(func(ph PagesHeld) {
			_, landed, err = sh.LandFiles(ph, access.AsUser("alice"), nil, FileWrites{Asked: true, Tasks: tl, Sequence: seq}, store.Landing{User: "alice", Message: "Move tasks to another space"})
		})
		tl.Settle(landed.D, landed.Err)
	}
	sh.TaskFiles.Unlock()
	if errors.Is(err, ErrTasksMadeInPart) || !errors.Is(err, storage.ErrNotCommitted) || !pagefiles.WrittenAnyway(err) {
		t.Fatalf("made whole, dev's commit refused, answered %v; want written, not committed", err)
	}
}
