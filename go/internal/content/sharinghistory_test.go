package content

// Changes and a page's history in sharing mode name no page not for
// sharing (What a commit says to whom in docs/spec/rendering.md).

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

// A page's rename whose summary names a hidden page reads as a rename in
// sharing mode too, without the summary: in Changes and at both names.
func TestSharingTellsARenameWithoutItsSummary(t *testing.T) {
	t.Parallel()
	cn := sharingPagesContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	pastContentWriteWikiFiles(t, cn, "Create main/one", "main/one.md", "# One\n\nSome text of the page.\n")
	if _, _, err := cn.RenamePageOp(ph, alice, "main/one", "main/two", ": as main/secret/plan says", ""); err != nil {
		t.Fatal(err)
	}
	for sharing, want := range map[bool]string{false: "Rename main/one to main/two: as main/secret/plan says", true: "Rename main/one to main/two"} {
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

// sharingPagesContent: a wiki whose sharing mode hides main/secret/ and
// main/r&d/ by their folder, main/tagged and main/how to quit by their tag.
func sharingPagesContent(t *testing.T) *Content {
	t.Helper()
	cn := importOpContent(t)
	cn.Settings().NoshareFolder = []string{"main/secret/", "main/r&d/"}
	pastContentWriteWikiFiles(t, cn, "Create main/secret/plan", "main/secret/plan.md", "# Plan\n")
	pastContentWriteWikiFiles(t, cn, "Create main/r&d/plan", "main/r&d/plan.md", "# Plan\n")
	pastContentWriteWikiFiles(t, cn, "Create main/tagged", "main/tagged.md", "---\ntags: [noshare]\n---\n# Tagged\n")
	pastContentWriteWikiFiles(t, cn, "Create a page", "main/how to quit.md", "---\ntags: [noshare]\n---\n# Quit\n")
	return cn
}

// A page hidden in sharing mode, by its folder or its tag, is named there
// by neither door, in no source and no summary, with an anchor or without;
// out of sharing mode both read as written.
func TestSharingNamesNoHiddenPageInTheHistory(t *testing.T) {
	t.Parallel()
	cn := sharingPagesContent(t)
	page := "# Plan\n"
	for _, c := range []struct{ msg, source, said, from string }{
		{"Say more", "main/secret/plan", "Say more", "a private page"},
		{"Say more", "main/tagged", "Say more", "a private page"},
		{"Say more", "https://zone.example/page/main/secret/plan", "Say more", "a private page"},
		{"Say more", "https://zone.example/page/main/tagged#x", "Say more", "a private page"},
		{"Say more", "https://zone.example/page/main/r&d/plan#x", "Say more", "a private page"},
		{"Say more", "https://zone.example/page/main/r%26d/plan", "Say more", "a private page"},
		{"Say more", "main/r&d/plan", "Say more", "a private page"},
		{"Say more", "main/plan#a, main/secret/plan", "Say more", "a private page"},
		{"Say more", "https://zone.example/page/secret/plan#x", "Say more", "a private page"},
		{"Say more", "https://zone.example/page/main/how%20to%20quit", "Say more", "a private page"},
		{"Update main/plan: from https://zone.example/page/main/how%20to%20quit", "", "Update main/plan", ""},
		{"Say more", "https://example.org/x?u=https://example.org/y", "Say more", "https://example.org/x?u=https://example.org/y"},
		{"Say more", "main/secret/plan#part", "Say more", "a private page"},
		{"Say more", "https://zone.example/main/secret/plan#part", "Say more", "a private page"},
		{"Say more", "main/how to quit#part", "Say more", "a private page"},
		{"Say more", "main/plan#part", "Say more", "main/plan#part"},
		{"Say more", "main/plan", "Say more", "main/plan"},
		{"Say more", "https://example.org/a/b?c=d#part", "Say more", "https://example.org/a/b?c=d#part"},
		{"Update main/plan: from main/secret/plan", "", "Update main/plan", ""},
		{"Update main/plan: from main/tagged", "", "Update main/plan", ""},
		{"Update main/plan: from [[/main/secret/plan|a plan]]", "main/plan", "Update main/plan", "main/plan"},
		{"Link to main/how to quit on main/plan", "", "Update main/plan", ""},
		{"Update main/plan: see [x](how%20to%20quit.md)", "", "Update main/plan", ""},
		{"Update main/plan: from main/other", "", "Update main/plan: from main/other", ""},
	} {
		page += "\nMore.\n"
		msg := c.msg
		if c.source != "" {
			msg += "\n\nAssistant: Claude\nSource: " + c.source
		}
		pastContentWriteWikiFiles(t, cn, msg, "main/plan.md", page)
		for sharing, want := range map[bool]string{false: c.msg + " | " + c.source, true: c.said + " | " + c.from} {
			if sharing == false && strings.Contains(c.source, "r&d") {
				continue // read as a name of the space d out of sharing mode
			}
			changes, log := sharingHistorySaid(t, cn, sharing)
			if !strings.HasPrefix(changes, want+"\n") || !strings.HasPrefix(log, want+"\n") {
				t.Errorf("sharing %v, %q from %q, want %q first in:\n%s\n%s", sharing, c.msg, c.source, want, changes, log)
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
