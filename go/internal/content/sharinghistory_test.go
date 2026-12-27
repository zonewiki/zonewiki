package content

// Changes and a page's history say in sharing mode what they say out of it
// (What a commit says to whom in docs/spec/rendering.md).

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
)

// sharingHistorySaid: what the rows of Changes and of main/plan's history
// say to alice, and where the text of each is from.
func sharingHistorySaid(t *testing.T, cn *Content, sharing bool) (changes, log string) {
	t.Helper()
	alice := access.AsUser("alice")
	for _, e := range plaintest.Must(cn.WikiChanges(alice, history.ChangesOf{Sharing: sharing}, 100)) {
		changes += e.Msg + " | " + e.Source + "\n"
	}
	for _, e := range plaintest.Must(cn.PageLog(alice, sharing, filepath.Join(cn.Cfg.Data, "main", "plan.md"))) {
		log += e.Msg + " | " + e.Source + "\n"
	}
	return changes, log
}

// Lists' names are said in sharing mode: a list's own commit, a page's
// message and its source read as written.
func TestSharingNamesListsInTheHistory(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	mustList(t, sharedtest.HoldPages(t, cn), cn, "alice", "layoffs", false)
	pastContentWriteWikiFiles(t, cn, "Update main/plan: for #layoffs\n\nAssistant: Claude\nSource: https://zone.example/tasks?list=layoffs", "main/plan.md", "# Plan\n")
	changes, log := sharingHistorySaid(t, cn, true)
	row := "Update main/plan: for #layoffs | https://zone.example/tasks?list=layoffs\n"
	if !strings.HasPrefix(changes, row) || !strings.HasPrefix(log, row) || !strings.Contains(changes, "Create list #layoffs | \n") {
		t.Errorf("sharing, want %q and the list's own commit in:\n%s\n%s", row, changes, log)
	}
}

// A page's rename whose summary names a hidden page reads with it in
// sharing mode too: in Changes and at both names.
func TestSharingTellsARenameWithItsSummary(t *testing.T) {
	t.Parallel()
	cn := sharingPagesContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	pastContentWriteWikiFiles(t, cn, "Create main/one", "main/one.md", "# One\n\nSome text of the page.\n")
	if _, _, err := cn.RenamePageOp(ph, alice, "main/one", "main/two", ": as main/secret/plan says", ""); err != nil {
		t.Fatal(err)
	}
	const want = "Rename main/one to main/two: as main/secret/plan says"
	for _, sharing := range []bool{false, true} {
		if got := plaintest.Must(cn.WikiChanges(alice, history.ChangesOf{Sharing: sharing}, 1)); len(got) != 1 || got[0].Msg != want {
			t.Errorf("sharing %v, Changes: %+v, want %q", sharing, got, want)
		}
		for _, page := range []string{"one.md", "two.md"} {
			if got := plaintest.Must(cn.PageLog(alice, sharing, filepath.Join(cn.Cfg.Data, "main", page))); len(got) == 0 || got[0].Msg != want {
				t.Errorf("sharing %v, the history of %s: %+v, want %q", sharing, page, got, want)
			}
		}
	}
}

// sharingPagesContent: a wiki whose sharing mode hides main/secret/ by
// its folder, main/tagged by its tag.
func sharingPagesContent(t *testing.T) *Content {
	t.Helper()
	cn := importOpContent(t)
	cn.Settings().NoshareFolder = []string{"main/secret/"}
	pastContentWriteWikiFiles(t, cn, "Create main/secret/plan", "main/secret/plan.md", "# Plan\n")
	pastContentWriteWikiFiles(t, cn, "Create main/tagged", "main/tagged.md", "---\ntags: [noshare]\n---\n# Tagged\n")
	return cn
}

// A commit of a shown page that names a hidden one, by its folder or its
// tag, in its message or its source, reads the same with sharing mode on
// and off, in Changes and in the page's history.
func TestSharingChangesNoMessageOrSource(t *testing.T) {
	t.Parallel()
	cn := sharingPagesContent(t)
	page := "# Plan\n"
	for _, c := range []struct{ msg, source string }{
		{"Update main/plan: from main/secret/plan", ""},
		{"Update main/plan: from https://zone.example/page/main/tagged#x", ""},
		{"Update main/plan: from [[/main/secret/plan|a plan]]", "main/plan"},
		{"Say more", "main/plan#a, main/secret/plan"},
		{"Say more", "main/secret/plan (2nd part)"},
	} {
		page += "\nMore.\n"
		msg := c.msg
		if c.source != "" {
			msg += "\n\nAssistant: Claude\nSource: " + c.source
		}
		pastContentWriteWikiFiles(t, cn, msg, "main/plan.md", page)
		want := c.msg + " | " + c.source + "\n"
		for _, sharing := range []bool{false, true} {
			if changes, log := sharingHistorySaid(t, cn, sharing); !strings.HasPrefix(changes, want) || !strings.HasPrefix(log, want) {
				t.Errorf("sharing %v, want %q first in:\n%s\n%s", sharing, want, changes, log)
			}
		}
	}
}

// What Zonewiki writes about pages its reader sees reads in sharing mode as
// out of it, beside hidden pages: a page made, changed, renamed, deleted,
// and one whose name starts as a hidden page's does.
func TestSharingTellsZonewikisWordsOfShownPages(t *testing.T) {
	t.Parallel()
	cn := sharingPagesContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	pastContentWriteWikiFiles(t, cn, "Create main/one", "main/one.md", "# One\n\nSome text of the page.\n")
	pastContentWriteWikiFiles(t, cn, "Update main/one", "main/one.md", "# One\n\nSome other text of the page.\n")
	pastContentWriteWikiFiles(t, cn, "Update main/tagged, too", "main/tagged, too.md", "# Too\n")
	pastContentWriteWikiFiles(t, cn, "Update main/main/tagged", "main/main/tagged.md", "# Main\n")
	if _, _, err := cn.RenamePageOp(ph, alice, "main/one", "main/two", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.DeletePageOp(ph, alice, "main/two", ""); err != nil {
		t.Fatal(err)
	}
	rows := func(sharing bool) (out []string) {
		for _, e := range plaintest.Must(cn.WikiChanges(alice, history.ChangesOf{Sharing: sharing}, 6)) {
			out = append(out, e.Msg)
		}
		return out
	}
	want := []string{"Delete main/two", "Rename main/one to main/two", "Update main/main/tagged", "Update main/tagged, too", "Update main/one", "Create main/one"}
	for _, sharing := range []bool{false, true} {
		if got := rows(sharing); !slices.Equal(got, want) {
			t.Errorf("sharing %v: %q, want %q", sharing, got, want)
		}
		log := plaintest.Must(cn.PageLog(alice, sharing, filepath.Join(cn.Cfg.Data, "main", "two.md")))
		if len(log) < 2 || log[0].Msg != want[0] || log[1].Msg != want[1] {
			t.Errorf("sharing %v, the deleted page's history: %+v", sharing, log)
		}
	}
}
