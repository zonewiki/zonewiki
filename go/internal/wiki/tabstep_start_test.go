package wiki

import (
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// tabStepStartWiki: mineSeedStartWiki's wiki in format 2, with alice's
// registry of before format 3 (My tasks named Mine and Now, opening on
// open) and the shared one's text shared, committed by hand.
func tabStepStartWiki(t *testing.T, shared string) *Wiki {
	t.Helper()
	wk := mineSeedStartWiki(t)
	if _, err := wk.Store.WriteWikiFormat(store.SpacesFormat); err != nil {
		t.Fatal(err)
	}
	putFile(t, wk, layouttest.ListsFile(layouttest.Own("alice")), []byte(`{"lists": [], "mine": {"labels": "Mine,Now", "view": "open"}}`))
	putFile(t, wk, layouttest.ListsFile(layouttest.Main), []byte(shared))
	if r := wk.Store.RunGit("add", "-A"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := wk.Store.RunGit("commit", "-qm", "By hand"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return wk
}

// tabStepStartFormat: what .zone-format says, and whether git has it as
// it is.
func tabStepStartFormat(t *testing.T, wk *Wiki) string {
	t.Helper()
	if st := wk.Store.RunGit("status", "--porcelain", "--", store.FormatFileName).Stdout; st != "" {
		t.Errorf(".zone-format uncommitted: %q", st)
	}
	return fileText(t, wk.Store.FormatPath())
}

// tabStepStartStep: the step of a start of a format-2 wiki, as MakeReady
// takes it.
func tabStepStartStep(wk *Wiki) (err error) {
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.stepToTabs(ph, store.SpacesFormat) })
	return err
}

// A registry the step can't read stops it: the error names the file and
// says to mend it, the format stays 2, nothing is written; mended, the
// next start takes it over.
func TestAStepThatStopsLeavesTheFormat(t *testing.T) {
	wk := tabStepStartWiki(t, `{"lists": [`)
	log := wk.Store.RunGit("log", "--format=%s").Stdout
	err := tabStepStartStep(wk)
	if err == nil || !strings.Contains(err.Error(), layouttest.ListsFile(layouttest.Main)) || !strings.Contains(err.Error(), "mend that and start again") {
		t.Fatalf("the step: %v", err)
	}
	if got := tabStepStartFormat(t, wk); got != "2\n" {
		t.Errorf(".zone-format after a stop: %q", got)
	}
	if again := wk.Store.RunGit("log", "--format=%s").Stdout; again != log {
		t.Errorf("a stopped step wrote:\n%s", again)
	}
	putFile(t, wk, layouttest.ListsFile(layouttest.Main), []byte(`{"lists": []}`))
	if err := tabStepStartStep(wk); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, wk.Store.FormatPath()); got != "3\n" {
		t.Errorf(".zone-format after the mend: %q", got)
	}
	reg := wk.Tasks.TaskFiles.ReadLists(taskmodel.UserOwner("alice"))
	if reg.Raw("mine_tabs") == nil {
		t.Error("alice's My tasks wasn't taken over after the mend")
	}
}
