package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// The git store's Upkeep is the start's git work: AtStart makes the
// repository with its first commit, .zone/ excluded and out of it; Soon
// starts the start's pack in the background, which Busy says runs until
// it ends.
func TestTheGitStoresUpkeepIsTheStartsGitWork(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	// A raw store: a new wiki's folder, before its first start.
	st, err := NewIn(t.TempDir(), map[string]string{"index.md": "# Home\n"}, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps.History = true
	up, ok := storage.UpkeepOf(st.Side())
	if !ok {
		t.Fatal("the git store has no Upkeep")
	}
	ctx := context.Background()
	if err := up.Check(ctx); err != nil {
		t.Fatalf("a new wiki's folder refused: %v", err)
	}
	if warnings, err := up.AtStart(ctx); err != nil || len(warnings) > 0 {
		t.Fatalf("AtStart: %v, %v", warnings, err)
	}
	if r := st.RunGit("log", "-1", "--format=%s"); r.Code != 0 || strings.TrimSpace(r.Stdout) == "" {
		t.Errorf("no first commit: %q %s", r.Stdout, r.Stderr)
	}
	if b, _ := os.ReadFile(filepath.Join(st.Cfg.Data, ".git", "info", "exclude")); !strings.Contains(string(b), "/.zone/") {
		t.Errorf(".zone/ isn't excluded:\n%s", b)
	}
	if r := st.RunGit("ls-files", "--", ".zone/"); r.Stdout != "" {
		t.Errorf("git tracks .zone/: %s", r.Stdout)
	}
	if up.Busy() {
		t.Error("busy before any pack")
	}
	st.Packing.Lock()
	st.Packing.Running = true // as a pack holds it: Busy says so
	st.Packing.Unlock()
	if !up.Busy() {
		t.Error("not busy while a pack runs")
	}
	st.Packing.Lock()
	st.Packing.Running = false
	st.Packing.Unlock()
	up.Soon()
	if !packed(st, 30*time.Second) || up.Busy() {
		t.Error("the start's pack didn't end, or Busy still says it runs")
	}
}

// A start of a wiki whose git tracks Zonewiki's own files in .zone/ (an
// older Zonewiki's) untracks them in the git store's AtStart
// (UntrackState): the settings and the secret key leave git's index.
func TestTheGitStoresAtStartUntracksZonewikisFiles(t *testing.T) {
	st := trackedStateStore(t)
	up, ok := storage.UpkeepOf(st.Side())
	if !ok {
		t.Fatal("the git store has no Upkeep")
	}
	if _, err := up.AtStart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, st, "ls-files", "--", ".zone/"); got != "" {
		t.Errorf("git still tracks .zone/ after AtStart: %q", got)
	}
}
