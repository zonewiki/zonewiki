package search_test

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/taskmodel"
)

// Search's two texts (SearchText, SemanticText) say a [[task:…]]'s title
// only where every reader of the page sees the task, a code block's
// reference too: alice's private task on her own page and nowhere else,
// the main space's task on a main page and not on a private one (never
// by way of another space), neither on a made
// space's page; a [[tasks: …]] stays in the full text and is dropped from
// the semantic one. A task file that can't be read gives no title: the
// read fails closed.
func TestSearchTextsSayATitleOnlyWhereEveryReaderSeesIt(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, nil, "alice:dev", "bob")
	own := searchNewTask(t, wk, "alice", "Zzown alice", true)
	team := searchNewTask(t, wk, "alice", "Zzteam main", false)
	ref := func(id string) string { return "[[task:" + id[:8] + "]]" }
	text := "---\ntldr: Gist\n---\n# Page\n\n[[tasks: list=team]] see " + ref(own.ID) + " and " + ref(team.ID) + ".\n\n```\n" + ref(own.ID) + "\n```\n"
	says := func(slug string, own, team bool) {
		t.Helper()
		full := wk.SearchText(slug, text)
		_, sem := wk.SemanticText(text, slug)
		for _, c := range []struct {
			title string
			want  bool
		}{{"Zzown alice", own}, {"Zzteam main", team}} {
			if strings.Contains(full, c.title) != c.want || strings.Contains(sem, c.title) != c.want {
				t.Errorf("%s: %q said %v, want %v:\n%q\n%q", slug, c.title, !c.want, c.want, full, sem)
			}
		}
		if n := strings.Count(full, "Zzown alice"); own && n != 2 {
			t.Errorf("%s: the code block's reference: %d titles in %q", slug, n, full)
		}
		if !strings.Contains(full, "[[tasks: list=team]]") || strings.Contains(sem, "[[tasks:") || !strings.HasPrefix(sem, "Gist\n\n") {
			t.Errorf("%s: the list's embed: %q, %q", slug, full, sem)
		}
	}
	says("main/notes/x", false, true)
	says("main/wiki-guide", false, true)
	says(layouttest.Own("alice", "x"), true, false)
	says(layouttest.Own("bob", "x"), false, false)
	says(layouttest.Space("dev", "x"), false, false)

	files, err := wk.TaskFiles.Files(wk.TaskFiles.EveryOwner())
	if err != nil {
		t.Fatal(err)
	}
	broken := "{not json"
	for _, f := range files {
		if f.Owner == taskmodel.SharedOwner() && filepath.Base(f.Path) == "tasks.json" {
			rel, err := filepath.Rel(wk.Cfg.Data, f.Path)
			if err != nil {
				t.Fatal(err)
			}
			searchByHand(t, wk, filepath.ToSlash(rel), &broken)
		}
	}
	says("main/notes/x", false, false)
}
