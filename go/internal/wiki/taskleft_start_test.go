package wiki

import (
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/store/storetest"
)

// A task file an earlier run left uncommitted (killed between its write
// and its commit) is committed by the start in Zonewiki's name, before
// any other commit of the start, so none of those takes it in under
// other words.
func TestAStartCommitsALeftTaskFileFirst(t *testing.T) {
	wk := mineSeedStartWiki(t)
	putFile(t, wk, layouttest.ListsFile(layouttest.Main), []byte(`{"lists": [{"name": "shop"}]}`))
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "By hand"}} {
		if r := storetest.GitIn(t, wk.Store, layouttest.Main, args...); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	head := storetest.HeadSHA(t, wk.Store, layouttest.Main)
	putFile(t, wk, layouttest.TasksFile(layouttest.Main), []byte(`[{"id": "left1", "title": "Left behind", "list": "shop"}]`))
	mineSeedStart(t, wk)
	log := strings.Split(strings.TrimSpace(storetest.GitIn(t, wk.Store, layouttest.Main, "log", "--reverse", "--format=%an %s", head+"..HEAD").Stdout), "\n")
	if len(log) < 2 || log[0] != "Zonewiki "+commitwords.TasksUncommittedSaved.Words() {
		t.Fatalf("the start's commits, oldest first: %q", log)
	}
	first := strings.TrimSpace(storetest.GitIn(t, wk.Store, layouttest.Main, "rev-list", "--reverse", head+"..HEAD").Stdout)
	first, _, _ = strings.Cut(first, "\n")
	if show := storetest.GitIn(t, wk.Store, layouttest.Main, "show", first).Stdout; !strings.Contains(show, "Left behind") || !strings.Contains(show, "Task: left1") {
		t.Errorf("the catch-up commit:\n%s", show)
	}
}
