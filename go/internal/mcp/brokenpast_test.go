package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// history without a page, dev's history broken, says to who doesn't see
// dev what it said before, its line of the files not committed too; bob,
// who sees dev, is refused, and of zeta alone is told its changes and that
// what isn't committed can't be told.
func TestHistoryPastABrokenSpace(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's objects gone, and a file edited on disk")
	wk, tl := guidesApartWiki(t)
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "zeta", "AGENTS.md"), []byte("# By hand\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	before := map[string]string{}
	for who, user := range guidesApartAskers() {
		got, err := tl.recentChanges(wiki.ChangesOf{}, 20, user)
		if err != nil {
			t.Fatal(who, err)
		}
		before[who] = got
	}
	if !strings.Contains(before["alice"], "Not committed yet") || strings.Contains(before["alice"], "dev") {
		t.Fatalf("alice's before: %s", before["alice"])
	}
	guidesApartBroken["its git objects"].do(t, wk)
	for who, user := range guidesApartAskers() {
		if got, err := tl.recentChanges(wiki.ChangesOf{}, 20, user); err != nil || got != before[who] {
			t.Errorf("%s: %s, %v; want as before: %s", who, got, err, before[who])
		}
	}
	bob := access.AsUser("bob")
	if got, err := tl.recentChanges(wiki.ChangesOf{}, 20, bob); err == nil || strings.Contains(err.Error(), "dev") {
		t.Errorf("bob: %q, %v; want refused, by no name", got, err)
	}
	if got, err := tl.recentChanges(wiki.ChangesOf{Under: "zeta"}, 20, bob); err != nil || !strings.Contains(got, "Add zeta/AGENTS.md") || !strings.Contains(got, "Couldn't tell which files aren't committed yet") {
		t.Errorf("bob, of zeta: %s, %v", got, err)
	}
}

// Files put by hand into hidden folders, of the main space and of a shared
// one, are named to nobody in history's line of the files not committed;
// one beside them is.
func TestHistoryNamesNothingUncommittedInAHiddenFolder(t *testing.T) {
	wikitest.OnDiskOnly(t, "files put by hand on the disk")
	wk, tl := guidesApartWiki(t)
	for _, rel := range []string{"main/seen.md", "main/.x/secret.md", "main/.x/secret.txt", "zeta/.y/hidden.md"} {
		path := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("# Hush\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	askers := guidesApartAskers()
	askers["bob"] = access.AsUser("bob")
	for who, user := range askers {
		got, err := tl.recentChanges(wiki.ChangesOf{}, 20, user)
		if err != nil || !strings.Contains(got, "main/seen") {
			t.Errorf("%s: %s, %v; want main/seen", who, got, err)
		}
		for _, hidden := range []string{".x", "secret", ".y", "hidden", "hush"} {
			if strings.Contains(strings.ToLower(got), hidden) {
				t.Errorf("%s is told %q: %s", who, hidden, got)
			}
		}
	}
}
