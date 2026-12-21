package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/reformat"
)

// formatRepoStopRun: a format run whose plan holds the one space a, its
// stage under a folder of its own, atStep its test's stop.
func formatRepoStopRun(t *testing.T, atStep func(string) error) *formatRun {
	t.Helper()
	return &formatRun{data: t.TempDir(), plan: &reformat.Plan{Spaces: []reformat.Space{{Key: "a"}}},
		stop: &transferStop{ctx: context.Background()}, atStep: atStep}
}

// A repository the stage can't make stops it in the format's own words,
// as before the maker moved to store: the folder's failure and a signal
// at the folder's step as the stage's, git init's as git's in the stage.
func TestFormatStageReposStopWords(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Run("the folder", func(t *testing.T) {
		r := formatRepoStopRun(t, nil)
		if err := os.MkdirAll(r.stageDir(), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.stageDir("new"), nil, 0o666); err != nil {
			t.Fatal(err)
		}
		_, err := r.stageRepos(1700000000)
		want := "stage: the folder of a can't be made (mkdir " + r.stageDir("new") + ": not a directory)"
		if err == nil || err.Error() != want {
			t.Errorf("err %v, want %q", err, want)
		}
	})
	t.Run("git init", func(t *testing.T) {
		r := formatRepoStopRun(t, nil)
		dir := r.stageDir("new", "a")
		if err := os.MkdirAll(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("no repository\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		_, err := r.stageRepos(1700000000)
		stop, ok := err.(formatStopped)
		if !ok || stop.word != "git" || !strings.HasPrefix(stop.text, "git init in the stage of a fails: ") || stop.text == "git init in the stage of a fails: " {
			t.Errorf("err %#v, want git's words for git init in the stage", err)
		}
	})
	t.Run("a signal at the folder", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		r := formatRepoStopRun(t, func(step string) error {
			if step == "repo a" {
				cancel()
			}
			return nil
		})
		r.stop.ctx = ctx
		_, err := r.stageRepos(1700000000)
		if want := "stage: the folder of a can't be made (signal: stopped)"; err == nil || err.Error() != want {
			t.Errorf("err %v, want %q", err, want)
		}
		if _, err := os.Lstat(r.stageDir("new", "a")); !os.IsNotExist(err) {
			t.Errorf("the folder was made after the signal: %v", err)
		}
	})
}
