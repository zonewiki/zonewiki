package content

// Changes and a page's history in sharing mode name no list set to Hide
// when sharing (What a commit says to whom in docs/spec/rendering.md).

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

// sharingListsSaid: what the rows of Changes and of main/plan's history
// say to alice, and where the text of each is from.
func sharingListsSaid(t *testing.T, cn *Content, sharing bool) (changes, log string) {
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
		if _, err := cn.DeleteListOp(ph, alice, "doomed", "", false, sharedtest.AskDigest(t, err), ""); err != nil {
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

// A source's anchor is no list's name: in sharing mode both doors show the
// source of a shown page or an outside address with its anchor, and still
// not one that names a hidden list, nor an anchor on a page they hide.
func TestSharingShowsASourceWithItsAnchor(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "layoffs", false)
	if err := cn.SetListSettingsOp(access.AsUser("alice"), "layoffs", map[string]string{"noshare": "1"}); err != nil {
		t.Fatal(err)
	}
	cn.Settings().NoshareFolder = []string{"main/secret/"}
	pastContentWriteWikiFiles(t, cn, "Create main/source", "main/source.md", "# Source\n\n## Part\n")
	pastContentWriteWikiFiles(t, cn, "Create main/secret/plan", "main/secret/plan.md", "# Plan\n\n## Part\n")
	page := "# Plan\n"
	for source, said := range map[string]string{
		"main/source#part":                           "main/source#part",
		"https://example.org/x#part":                 "https://example.org/x#part",
		"main/source#layoffs":                        "a private page",
		"main/secret/plan#part":                      "a private page",
		"https://zone.example/main/secret/plan#part": "a private page",
		"/tasks?list=layoffs#part":                   "a private page",
	} {
		page += "\nMore.\n"
		pastContentWriteWikiFiles(t, cn, "Say more\n\nAssistant: Claude\nSource: "+source, "main/plan.md", page)
		for sharing, want := range map[bool]string{false: source, true: said} {
			changes, log := sharingListsSaid(t, cn, sharing)
			if row := "Say more | " + want + "\n"; !strings.HasPrefix(changes, row) || !strings.HasPrefix(log, row) {
				t.Errorf("sharing %v, the source %s, want %q first in:\n%s\n%s", sharing, source, row, changes, log)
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
		{"Say more", "main/plan", "Say more", "main/plan"},
		{"Say more", "https://example.org/a/b?c=d#part", "Say more", "https://example.org/a/b?c=d#part"},
		{"Update main/plan: from main/secret/plan", "", "Update main/plan", ""},
		{"Update main/plan: from main/tagged", "", "Update main/plan", ""},
		{"Update main/plan: from [[/main/secret/plan|a plan]]", "main/plan", "Update main/plan", "main/plan"},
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
			changes, log := sharingListsSaid(t, cn, sharing)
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
