package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// commitFiles writes each file (by its path in the wiki) and commits them
// all, in alice's name.
func commitFiles(t *testing.T, wk *Wiki, msg string, files map[string]string) {
	t.Helper()
	var paths []string
	for rel, text := range files {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if err := wk.GitCommit("alice", msg, paths...); err != nil {
		t.Fatal(err)
	}
}

// A git that doesn't answer whole when the main space's folder's past is
// first asked about (here HEAD names no commit for that one call: a time
// limit, a git that isn't there) keeps nothing: that past stays closed to
// everyone, and once git answers the ids are made from the whole history,
// alice's private task's among them.
func TestTheMainFoldersPastStaysClosedUntilGitAnswers(t *testing.T) {
	wk := oldLayoutWiki(t)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	branch := gitOut(wk, "symbolic-ref", "HEAD")
	gitOut(wk, "symbolic-ref", "HEAD", "refs/heads/none")
	if _, known := wk.mixedPast(); known {
		t.Error("the ids are known without git's answer")
	}
	gitOut(wk, "symbolic-ref", "HEAD", branch)
	if Exists(wk.StatePath(mixedPastFile)) {
		t.Fatalf("%s is kept without git's answer", mixedPastFile)
	}
	rel := "_tasks/files/t-alice/_assets/scan.png" // alice's private task's file, from before the upgrade
	if wk.CanSeeInHistory(AsUser("bob"), rel) || wk.CanSeeInHistory(AsUser("alice"), rel) {
		t.Errorf("the past of %s is read before git answered", rel)
	}
	wk.mixedTaskPast.triedAt = time.Now().Add(-mixedPastRetry) // a minute later
	if wk.CanSeeInHistory(AsUser("bob"), rel) {
		t.Errorf("bob reads the past of alice's private task's file %s", rel)
	}
	if raw, _ := os.ReadFile(wk.StatePath(mixedPastFile)); !strings.Contains(string(raw), `"t-alice"`) {
		t.Errorf("the ids kept once git answered: %s", raw)
	}
}
