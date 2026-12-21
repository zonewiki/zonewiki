package tasks

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared/sharedtest"
)

// While Zonewiki runs, its own task landing whose commit failed (as
// ArchiveOldClosed's at start) is committed by the next task write's
// catch-up as Zonewiki's, on its own: not taken into that writer's commit.
func TestTheNextTaskWriteCatchesUpZonewikisOwnFailedLanding(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	second, path := catchUpLeftover(t, ph, cn)
	cn.NoteDraft(path, "") // as ArchiveOldClosed's landing at start notes it: Zonewiki's
	data := jsonobj.Obj{}
	data.Set("title", "third")
	data.Set("list", "team")
	if _, err := cn.CreateTask(access.AsUser("bob"), data, "Create task"); err != nil {
		t.Fatal(err)
	}
	zonewiki := storeGitMain(t, cn, "log", "-1", "--format=%an", "--", "index.md").Stdout
	if got := storeGitMain(t, cn, "log", "-1", "--format=%an", "HEAD~1").Stdout; got != zonewiki {
		t.Errorf("Zonewiki's leftover not committed apart as Zonewiki's: HEAD~1 by %q, want %q", got, zonewiki)
	}
	if diff := storeGitMain(t, cn, "show", "-U0", "HEAD").Stdout; strings.Contains(diff, second.ID) {
		t.Errorf("bob's commit took Zonewiki's leftover in:\n%s", diff)
	}
}
