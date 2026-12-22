package search_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// dropPut: text written at path, with its folders.
func dropPut(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// dropText: the file at path, "" where it isn't there.
func dropText(path string) string { b, _ := os.ReadFile(path); return string(b) }

// The query log's lines whose folder, results or query name the space go
// from both files, every other line stays as it was written.
func TestDropSpaceTakesTheQueriesThatNameIt(t *testing.T) {
	wk := testSearch(t, nil)
	line := func(q, under, result string) string {
		return `{"at":"2026-11-15T09:30:00","q":"` + q + `","under":"` + under + `","results":["main/x","` + result + `"]}` + "\n"
	}
	dev := []string{line("a", "dev", "main/y"), line("a", "dev/sub", "main/y"), line("a", "", "dev/plan#top"), line("what is in dev", "", "main/y"), line("dev/plan", "", "main/y")}
	alice := []string{line("a", "~/alice/dev", "main/y"), line("a", "", "~/alice/dev/plan"), line("see ~/alice/dev.", "", "main/y")}
	stay := []string{line("dev2 dev-x my-dev Dev devs", "dev2", "dev-x/plan"), line("b", "~/alicia/dev", "~/alicia/dev/plan"), line("ü", "Dev", "Dev/plan"),
		`{"q":"spaced",  "later":1, "results":null}` + "\n", "\n"}
	older := filepath.Join(filepath.Dir(wk.QueryLogPath()), "queries.1.jsonl")
	all := strings.Join(dev, "") + stay[0] + strings.Join(alice, "") + strings.Join(stay[1:], "")
	for key, want := range map[storage.StoreKey]string{
		"dev":         stay[0] + strings.Join(alice, "") + strings.Join(stay[1:], ""),
		"~/alice/dev": strings.Join(dev, "") + strings.Join(stay, ""),
	} {
		dropPut(t, wk.QueryLogPath(), all)
		dropPut(t, older, all)
		for range 2 {
			if err := wk.DropSpace(key); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{wk.QueryLogPath(), older} {
				if got := dropText(path); got != want {
					t.Errorf("%s: %s is\n%s\nwant\n%s", key, filepath.Base(path), got, want)
				}
			}
		}
	}
	bad := dev[0] + `{"q":"markedpage` + "\n"
	dropPut(t, older, bad)
	dropPut(t, wk.QueryLogPath(), all)
	if err := wk.DropSpace("dev"); err == nil || strings.Contains(err.Error(), "markedpage") || dropText(older) != bad {
		t.Errorf("a line that can't be read: %v, %q", err, dropText(older))
	}
	if strings.Contains(dropText(wk.QueryLogPath()), dev[0]) {
		t.Error("the other file wasn't done")
	}
}

// The space's index files go with their folder, a neighbour's stay, a link
// in their place goes and not what it leads to, and a search afterwards
// works.
func TestDropSpaceTakesItsIndexFiles(t *testing.T) {
	wk := testSearch(t, map[string]string{"main/golf": "# Golf\n"})
	file := func(name string) string { return wk.StatePath("index", "spaces", name, "pages.idx") }
	for _, name := range []string{"dev", "dev2", "dev-x"} {
		dropPut(t, file(name), "marked")
	}
	for range 2 {
		if err := wk.DropSpace("dev"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Dir(file("dev"))); err == nil || dropText(file("dev2")) == "" || dropText(file("dev-x")) == "" {
		t.Error("not the space's files alone went")
	}
	if err := wk.DropSpace("~/alice/dev2"); err != nil || dropText(file("dev2")) == "" {
		t.Errorf("a private space of the name: %v", err)
	}
	outside := t.TempDir()
	dropPut(t, filepath.Join(outside, "pages.idx"), "kept")
	if err := os.Symlink(outside, filepath.Dir(file("dev"))); err != nil {
		t.Fatal(err)
	}
	if err := wk.DropSpace("dev"); err != nil || dropText(filepath.Join(outside, "pages.idx")) != "kept" {
		t.Errorf("through a link: %v", err)
	}
	if hits := wk.Retrieve(nil, "golf", 5, "", false); len(hits) != 1 {
		t.Errorf("a search afterwards: %d hits", len(hits))
	}
}

// The semantic index that runs loses the space's pages from memory and its
// file, and so does the file alone where none runs.
func TestDropSpaceTakesItsVectors(t *testing.T) {
	wk := testSearch(t, map[string]string{"main/golf": "# Golf\n\nMechaniker, Bremsen.\n"})
	searchWithGroups(t, wk, nil, "alice:dev")
	storetest.GitOn(t, wk.Store, "dev")
	searchWritePageNow(t, wk, "dev/plan", "# Plan\n\nMechaniker markedtext.\n")
	x := searchSemanticIndex(t, wk)
	if !x.Sync() || !strings.Contains(dropText(x.CachePath), "markedtext") {
		t.Fatal("the space's page isn't embedded")
	}
	before := dropText(x.CachePath)
	for _, running := range []bool{true, false} {
		dropPut(t, x.CachePath, before)
		if wk.Semantic = nil; running {
			wk.Semantic = x
		}
		for range 2 {
			if err := wk.DropSpace("dev"); err != nil {
				t.Fatal(err)
			}
		}
		if got := dropText(x.CachePath); strings.Contains(got, "dev/plan") || strings.Contains(got, "markedtext") || !strings.Contains(got, "main/golf") {
			t.Errorf("running %v: %s", running, got)
		}
	}
	for _, h := range x.SearchWhere("Mechaniker", func(string, bool) bool { return true }, 10) {
		if h.Slug != "main/golf" {
			t.Errorf("still found: %s", h.Slug)
		}
	}
}
