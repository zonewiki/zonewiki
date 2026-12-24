package content

// Changes and a page's history in sharing mode name no list set to Hide
// when sharing (What a commit says to whom in docs/spec/rendering.md).

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/shared/sharedtest"
)

// sharingListsSaid: what the rows of Changes and of main/plan's history
// say to alice, and where the text of each is from.
func sharingListsSaid(t *testing.T, cn *Content, sharing bool) (changes, log string) {
	t.Helper()
	alice := access.AsUser("alice")
	for _, e := range must(cn.WikiChanges(alice, history.ChangesOf{Sharing: sharing}, 100)) {
		changes += e.Msg + " | " + e.Source + "\n"
	}
	for _, e := range must(cn.PageLog(alice, sharing, filepath.Join(cn.Cfg.Data, "main", "plan.md"))) {
		log += e.Msg + " | " + e.Source + "\n"
	}
	return changes, log
}

// A list hidden in sharing mode, renamed since, and one deleted since: no
// row names them there, nor quotes their commits; a shown list's rows are
// as ever, and all of them out of sharing mode.
func TestSharingNamesNoHiddenListInTheHistory(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	for _, name := range []string{"layoffs", "doomed", "board"} {
		mustList(t, ph, cn, "alice", name, false)
	}
	for _, name := range []string{"layoffs", "doomed"} {
		if err := cn.SetListSettingsOp(alice, name, map[string]string{"noshare": "1"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := cn.SetListSettingsOp(alice, "board", map[string]string{"view": "board"}); err != nil {
		t.Fatal(err)
	}
	page := "# Plan\n\n[[tasks: list=layoffs]]\n"
	pastContentWriteWikiFiles(t, cn, "Update main/plan: for #board", "main/plan.md", page)
	page += "\nMore.\n"
	pastContentWriteWikiFiles(t, cn, "Update main/plan: for #layoffs\n\nAssistant: Claude\nSource: https://zone.example/tasks?list=layoffs", "main/plan.md", page)
	pastContentWriteWikiFiles(t, cn, "Undo 1234567: Create list #doomed", "main/other.md", "# Other\n")
	if _, err := cn.RenameListOp(ph, alice, "layoffs", "reorg", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.DeleteListOp(ph, alice, "doomed", "", false, "", ""); err != nil {
		if _, err := cn.DeleteListOp(ph, alice, "doomed", "", false, askDigest(t, err), ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, sharing := range []bool{false, true, false} {
		changes, log := sharingListsSaid(t, cn, sharing)
		for _, said := range []string{"Create list #layoffs", "Change the settings of list #layoffs", "Rename list #layoffs to #reorg",
			"Delete list #doomed", "Undo 1234567: Create list #doomed", "Update main/plan: for #layoffs", "tasks?list=layoffs"} {
			if strings.Contains(changes, said) == sharing {
				t.Errorf("sharing %v, %q in Changes:\n%s", sharing, said, changes)
			}
		}
		for _, said := range []string{"Create list #board", "Change the settings of list #board", "Update main/plan: for #board"} {
			if !strings.Contains(changes, said) {
				t.Errorf("sharing %v, no %q in Changes:\n%s", sharing, said, changes)
			}
		}
		for _, said := range []string{"Rename list #layoffs to #reorg", "for #layoffs", "tasks?list=layoffs"} {
			if strings.Contains(log, said) == sharing {
				t.Errorf("sharing %v, %q in the page's history:\n%s", sharing, said, log)
			}
		}
		if !strings.Contains(log, "Update main/plan: for #board") {
			t.Errorf("sharing %v, the shown list isn't in the page's history:\n%s", sharing, log)
		}
		if !sharing {
			continue
		}
		for _, hidden := range []string{"layoffs", "reorg", "doomed"} {
			if strings.Contains(changes+log, hidden) {
				t.Errorf("sharing names %s:\n%s\n%s", hidden, changes, log)
			}
		}
		// A list's own commit says that a list changed; another's reads by
		// the files it changed.
		if want := access.MsgListChangedHidden.With().String() + " | \n"; !strings.HasPrefix(log, want) || !strings.Contains(changes, want) {
			t.Errorf("no %q:\n%s\n%s", want, changes, log)
		}
		if !strings.Contains(log, "Update main/plan | a private page\n") || !strings.Contains(changes, "Create main/other | \n") {
			t.Errorf("a page's commit that names a hidden list:\n%s\n%s", changes, log)
		}
	}
}

// A page's rename whose summary has a "#" word reads as a rename in sharing
// mode too, without the summary: in Changes and at both names.
func TestSharingTellsARenameWithoutItsSummary(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	pastContentWriteWikiFiles(t, cn, "Create main/one", "main/one.md", "# One\n\nSome text of the page.\n")
	if _, _, err := cn.RenamePageOp(ph, alice, "main/one", "main/two", ": as ticket #12 says", ""); err != nil {
		t.Fatal(err)
	}
	for sharing, want := range map[bool]string{false: "Rename main/one to main/two: as ticket #12 says", true: "Rename main/one to main/two"} {
		if got := must(cn.WikiChanges(alice, history.ChangesOf{Sharing: sharing}, 1)); len(got) != 1 || got[0].Msg != want {
			t.Errorf("sharing %v, Changes: %+v, want %q", sharing, got, want)
		}
		for _, page := range []string{"one.md", "two.md"} {
			if got := must(cn.PageLog(alice, sharing, filepath.Join(cn.Cfg.Data, "main", page))); len(got) == 0 || got[0].Msg != want {
				t.Errorf("sharing %v, the history of %s: %+v, want %q", sharing, page, got, want)
			}
		}
	}
}
