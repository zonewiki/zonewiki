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

// A start of a format-2 wiki takes the step before My tasks' seed: a
// user's My tasks keeps its names and the tab it opened on, not the
// seed's Open and Today; the format says 3 in a commit of its own; a
// second start writes nothing.
func TestAStartTakesTheStepBeforeTheSeed(t *testing.T) {
	wk := tabStepStartWiki(t, `{"lists": [{"name": "shop"}]}`)
	mineSeedStart(t, wk)
	if tabs, view := mineSeedStartTabs(wk, "alice"); tabs != "Mine,Now" || view != "open" {
		t.Errorf("alice's My tasks after the start: %q, opens on %q", tabs, view)
	}
	if got := tabStepStartFormat(t, wk); got != "3\n" {
		t.Errorf(".zone-format: %q", got)
	}
	log := wk.Store.RunGit("log", "--format=%an %s").Stdout
	noted, given := strings.Index(log, "Zonewiki Note the format of the wiki's files\n"), strings.Index(log, "Zonewiki Give every task view its tabs")
	if noted < 0 || given < noted || strings.Count(log, "Zonewiki Give every task view its tabs") != 2 { // newest first: noted after the landings
		t.Errorf("the history:\n%s", log)
	}
	mineSeedStart(t, wk)
	if again := wk.Store.RunGit("log", "--format=%an %s").Stdout; again != log {
		t.Errorf("a second start wrote:\n%s", again)
	}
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

// A start that names a wiki notes format 2, and the step after it notes 3,
// by the rules of the format before the naming: only what is stored
// changes, so All tasks is given no set.
func TestAStartThatNamesTheWikiNotesThree(t *testing.T) {
	wk := mineSeedStartWiki(t)
	wk.MakeReady(0, store.NameNow)
	if got := tabStepStartFormat(t, wk); got != "3\n" {
		t.Errorf(".zone-format: %q", got)
	}
	log := wk.Store.RunGit("log", "--format=%an %s", "--", store.FormatFileName).Stdout
	if log != "Zonewiki Note the format of the wiki's files\nZonewiki Note the format of the wiki's files\n" {
		t.Errorf("the format's history:\n%s", log)
	}
	if raw := wk.Tasks.TaskFiles.ReadLists(taskmodel.SharedOwner()).Raw("all_tabs"); raw != nil {
		t.Errorf("All tasks was given a set at the naming: %s", raw)
	}
}
