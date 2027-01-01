package mcp

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// The assistant of an admin outside the main space reads the versions of
// the wiki's guide, is told neither another page of a commit of it nor the
// commit's message, and takes none back, which the admin does in the browser; a connection of theirs without the main space, and an
// editor outside it, are told as little as of a page that isn't there.
func TestTheGuidesPastForAnAdminsAssistantOutsideMain(t *testing.T) {
	t.Parallel()
	wk := unversionedWiki(t, "")
	file := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, place.MainSpaceFile)
	if err := os.WriteFile(file, []byte("members = alice:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev", "carol:dev") // the file taken up
	wk.Store.Settings().Users["bob"].Role = people.RoleAdmin
	land := func(message string, texts map[string]*string) string {
		t.Helper()
		wikitest.LandTexts(t, wk, "alice", message, texts)
		return storetest.HeadSHA(t, wk.Store, "main")
	}
	land("Say it first", map[string]*string{"main/wiki-guide.md": plaintest.TextPtr("# Guide\n\nfirst\n")})
	mixed := land("Update main/plans as agreed", map[string]*string{"main/wiki-guide.md": plaintest.TextPtr("# Guide\n\nsecond\n"), "main/plans.md": plaintest.TextPtr("# Quince\n")})
	last := land("Say it last", map[string]*string{"main/wiki-guide.md": plaintest.TextPtr("# Guide\n\nthird\n")})
	wikitest.WritePageNow(t, wk, "main/plans", "# Quince draft\n")
	bob, hidden := access.AsUser("bob"), regexp.MustCompile(`(?i)plans|quince|agreed|drafts`)
	bob.ByToken = true
	ask := func(who access.Asker, tool string, args map[string]any) (string, bool) {
		t.Helper()
		got, failed := spacedToolsCall(t, wk, tool, args, who)
		if _, id, asked := strings.Cut(got, `guides set to ["`); asked { // the guide as it is now, whose id the write names
			id, _, _ = strings.Cut(id, `"`)
			args["guides"] = []string{id}
			got, failed = spacedToolsCall(t, wk, tool, args, who)
		}
		if found := hidden.FindString(got); found != "" {
			t.Errorf("%v, %s %v names %q: %s", who, tool, args, found, got)
		}
		return got, failed
	}
	slug := "main/wiki-guide"
	// The page main/AGENTS.md, in the file main/AGENTS.md.md, is no guide.
	wikitest.WritePageNow(t, wk, "main/AGENTS.md", "# Quince\n")
	for _, who := range []access.Asker{bob, bob.WithSpaces([]string{"dev"}), access.AsUser("carol")} {
		if got, failed := ask(who, "read_page", map[string]any{"slug": "main/AGENTS.md.md"}); !failed {
			t.Errorf("%v reads the page main/AGENTS.md: %s", who, got)
		}
		if got, failed := ask(who, "append_to_page", map[string]any{"slug": "main/AGENTS.md.md", "content": "more"}); !failed {
			t.Errorf("%v appends to the page main/AGENTS.md: %s", who, got)
		}
	}
	for _, c := range []struct {
		args map[string]any
		says []string
	}{
		{map[string]any{}, []string{"Say it first", "Update main/wiki-guide", "Say it last"}},
		{map[string]any{"slug": slug}, []string{"Say it first", "Say it last", mixed[:7], "all 3"}},
		{map[string]any{"slug": slug, "version": mixed}, []string{"-first", "+second"}},
	} {
		got, failed := ask(bob, "history", c.args)
		for _, word := range c.says {
			if failed || !strings.Contains(got, word) {
				t.Errorf("history %v doesn't say %q: %s", c.args, word, got)
			}
		}
		for _, who := range []access.Asker{bob.WithSpaces([]string{"dev"}), access.AsUser("carol")} {
			if got, _ := ask(who, "history", c.args); strings.Contains(got, "Say it") || strings.Contains(got, "second") {
				t.Errorf("%v, history %v: %s", who, c.args, got)
			}
		}
	}
	undo := func(who access.Asker, sha string) (string, bool) {
		got, failed := ask(who, "undo_changes", map[string]any{"versions": []string{sha + "@main"}})
		return strings.ReplaceAll(got, sha, "SHA"), failed
	}
	none, _ := undo(bob, strings.Repeat("0", 40))
	if got, failed := undo(bob, mixed); !failed || got != none {
		t.Errorf("undoing the mixed change: %s; one not there: %s", got, none)
	}
	if got, failed := undo(bob.WithSpaces([]string{"dev"}), last); !failed || got != none {
		t.Errorf("a connection without the main space undoes the guide's change: %s", got)
	}
	if got, failed := undo(bob, last); !failed || !strings.Contains(got, "changes it in the browser") {
		t.Errorf("undoing the guide's change: %s", got)
	}
	if got, failed := ask(bob, "restore_page", map[string]any{"slug": slug, "version": mixed}); !failed || !strings.Contains(got, "changes it in the browser") {
		t.Errorf("restoring the guide: %s", got)
	}
	if text, err := os.ReadFile(filepath.Join(wk.Store.Cfg.Data, "main", "wiki-guide.md")); err != nil || string(text) != "# Guide\n\nthird\n" {
		t.Errorf("the guide, which no assistant changes: %q, %v", text, err)
	}
}
