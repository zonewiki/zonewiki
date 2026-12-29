package shared

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// tasksInPart4g2Shared: a wiki on two roots, the stores main and dev,
// each its own repository; alice in the group dev; the shared task m1
// written, committed. Skipped without git, or where the wiki is kept in
// another store.
func tasksInPart4g2Shared(t *testing.T) *Shared {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || storetest.KeptWhole() {
		t.Skip("no git, or the wiki kept in another store")
	}
	sh := spacedCallersShared(t)
	accesstest.Groups(t, sh.Access, nil, "alice:dev")
	storetest.GitOn(t, sh.Store)
	sh.HistoryKeys()
	sh.TaskFiles.CatchUp = nil
	lockRead(sh.TaskFiles, "alice")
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
		seq := &store.Sequence{Kind: kind, Say: func(store.SequencePart) commitwords.Subject { return "Move tasks to another space" }}
		var landed filesLanded
		sh.WithPagesLocked(func(ph PagesHeld) {
			_, landed, err = sh.LandFiles(ph, nil, FileWrites{Tasks: tl, Sequence: seq}, store.Landing{User: "alice", Message: "Move tasks to another space"})
		})
		tl.Settle(landed.D, err)
	}
	sh.TaskFiles.Unlock()
	switch {
	case kind == store.SequenceTag && (errors.Is(err, ErrTasksMadeInPart) || !pagefiles.WrittenAnyway(err)):
		t.Fatalf("a rewrite made in part, answered %v; want written anyway, as the store said", err)
	case kind != store.SequenceTag && (!errors.Is(err, ErrTasksMadeInPart) || !errors.Is(err, taskfiles.ErrInBoth) || pagefiles.WrittenAnyway(err)):
		t.Fatalf("made in part, answered %v; want ErrTasksMadeInPart, not written anyway", err)
	}
	out, gitErr := exec.Command("git", "-C", filepath.Join(sh.Cfg.Data, "dev"), "log", "--format=%s").Output()
	if gitErr != nil || !strings.Contains(string(out), "Move tasks to another space") {
		t.Errorf("dev's history %q, %v: want its part landed", out, gitErr)
	}
}

// LandFiles with task files moved across stores whose every part landed
// but whose last commit was refused (main's branch locked): the move is made
// whole, so it is answered as one store answers it, written but not
// committed, never ErrTasksMadeInPart. With dev's refused, its first, it
// stops there, and is ErrTasksMadeInPart.
func TestLandFilesTasksAcrossStoresNotCommittedWrittenAnyway(t *testing.T) {
	for _, locked := range []string{"dev", "main"} {
		sh := tasksInPart4g2Shared(t)
		branchlocktest.Lock(t, filepath.Join(sh.Cfg.Data, locked))
		err := tasksInPart4g2Uncommitted(sh)
		if inPart := locked == "dev"; errors.Is(err, ErrTasksMadeInPart) != inPart || errors.Is(err, storage.ErrNotCommitted) == inPart || pagefiles.WrittenAnyway(err) == inPart {
			t.Errorf("%s's commit refused, answered %v", locked, err)
		}
	}
}

// tasksInPart4g2Uncommitted: m1 moved to dev by LandFiles; its answer.
func tasksInPart4g2Uncommitted(sh *Shared) error {
	sh.TaskFiles.Lock()
	tl, err := sh.TaskFiles.PlanLocked(access.AsUser("alice"), []taskmodel.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")}, func(t *access.Task) bool {
		if t.ID != "m1" {
			return false
		}
		t.Owner = taskmodel.SpaceOwner("dev")
		return true
	})
	if err == nil {
		seq := &store.Sequence{Kind: store.SequenceTasks, Say: func(store.SequencePart) commitwords.Subject { return "Move tasks to another space" }}
		var landed filesLanded
		sh.WithPagesLocked(func(ph PagesHeld) {
			_, landed, err = sh.LandFiles(ph, nil, FileWrites{Tasks: tl, Sequence: seq}, store.Landing{User: "alice", Message: "Move tasks to another space"})
		})
		tl.Settle(landed.D, landed.Err)
	}
	sh.TaskFiles.Unlock()
	return err
}
