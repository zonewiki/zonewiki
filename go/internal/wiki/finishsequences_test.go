package wiki_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki/wikitest"
)

// finishSequencesGit: git's answer to args in the folder dir, trimmed.
func finishSequencesGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// On main and dev a move of main/p.md stopped after dev's gain, and a
// task file left uncommitted in main: the start finishes the move
// (main's loss landed, the intent gone) before it commits the task
// file, so the loss's commit comes first in main's history.
func TestMakeReadyFinishesBeforeLeftTaskFiles(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.OnSpaceStores(t, wk, "main", "dev")
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil { // each store's repository, as a start before makes them
		t.Fatal(err)
	}
	wk.Access.PageStore() // opened, as the doors open it before a landing
	text := "# p\n"
	if _, err := wk.Store.LandWrites(t.Context(), store.Landing{User: "alice", Message: "Add p", Writes: []storage.Write{{Rel: "main/p.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	wk.Store.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return errors.New("killed")
		}
		return nil
	}
	say := func(p store.SequencePart) string { return string(p.Key) + " moves p" }
	if _, err := wk.Store.LandSequence(t.Context(), store.Landing{User: "alice", Writes: []storage.Write{{Rel: "main/p.md"}, {Rel: "dev/p.md", Text: &text}}},
		store.Sequence{Kind: store.SequenceMove, Say: say}); err == nil || !strings.Contains(err.Error(), "killed") {
		t.Fatalf("%v, want the stop's error", err)
	}
	wk.Store.Steps = nil
	file := filepath.Join(wk.Tasks.TaskFiles.Dir(taskmodel.SharedOwner()), "tasks.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("[]\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	format, err := wk.Store.CheckWikiFormat()
	if err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(format, store.Named)
	mainDir := filepath.Join(wk.Store.Cfg.Data, "main")
	if _, err := os.Stat(filepath.Join(mainDir, "p.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("main/p.md: %v, want gone", err)
	}
	if es, _ := os.ReadDir(wk.Store.StatePath("sequences")); len(es) != 0 {
		t.Errorf("intents %v left", es)
	}
	loss := finishSequencesGit(t, mainDir, "log", "-1", "--format=%H", "--grep=Zone-Move")
	tasks := finishSequencesGit(t, mainDir, "log", "-1", "--format=%H", "--", file)
	if loss == "" || tasks == "" || loss == tasks {
		t.Fatalf("main's loss %q, task file's commit %q", loss, tasks)
	}
	if err := exec.Command("git", "-C", mainDir, "merge-base", "--is-ancestor", loss, tasks).Run(); err != nil {
		t.Error("the task file was committed before the move was finished")
	}
}

// With one store the start never looks at .zone/sequences: a folder
// there (part files, no intent.json, which a start of several stores
// removes) stays as it was.
func TestMakeReadyOneStoreLeavesSequencesAlone(t *testing.T) {
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	dir := wk.Store.StatePath("sequences", "0123456789abcdef")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "part-1.json"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	format, err := wk.Store.CheckWikiFormat()
	if err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(format, store.Named)
	if _, err := os.Stat(filepath.Join(dir, "part-1.json")); err != nil {
		t.Errorf("the start under one store touched .zone/sequences: %v", err)
	}
}
