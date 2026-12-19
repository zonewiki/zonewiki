package wiki

import (
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/layouttest"
)

// A task file an earlier run left uncommitted (killed between its write
// and its commit) is committed by the start in Zonewiki's name, before
// any other commit of the start, so none of those takes it in under
// other words.
func TestAStartCommitsALeftTaskFileFirst(t *testing.T) {
	wk := tabStepStartWiki(t, `{"lists": [{"name": "shop"}]}`)
	head := strings.TrimSpace(wk.Store.RunGit("rev-parse", "HEAD").Stdout)
	putFile(t, wk, layouttest.TasksFile(layouttest.Main), []byte(`[{"id": "left1", "title": "Left behind", "list": "shop"}]`))
	mineSeedStart(t, wk)
	log := strings.Split(strings.TrimSpace(wk.Store.RunGit("log", "--reverse", "--format=%an %s", head+"..HEAD").Stdout), "\n")
	if len(log) < 2 || log[0] != "Zonewiki "+commitwords.TasksUncommittedSaved.Say() {
		t.Fatalf("the start's commits, oldest first: %q", log)
	}
	first := strings.TrimSpace(wk.Store.RunGit("rev-list", "--reverse", head+"..HEAD").Stdout)
	first, _, _ = strings.Cut(first, "\n")
	if show := wk.Store.RunGit("show", first).Stdout; !strings.Contains(show, "Left behind") || !strings.Contains(show, "Task: left1") {
		t.Errorf("the catch-up commit:\n%s", show)
	}
}
