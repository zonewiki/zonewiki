package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// The tools print a version by the first 7 of its hash, and with its store
// where no page says it: the wiki-wide rows, not a page's own history or
// restore_page's answer. (A store that is the whole wiki has no name to
// print: TestOnSQLiteTheToolsPrintVersionsWithoutAStore.) Of more versions
// than the limit they say so.
func TestVersionsPrintedByTheToolsNameTheirStore(t *testing.T) {
	wikitest.OnDiskOnly(t, "git commit ids")
	wk := wikitest.ImportOpWiki(t) // with git, skipped without
	p := filepath.Join(wk.Store.Cfg.Data, "main", "p.md")
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	storetest.Commit(t, wk.Store, "", "Add p", p)
	first := wikitest.HeadSHA(t, wk, "main")
	if err := os.WriteFile(p, []byte("# P\n\nmore\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	storetest.Commit(t, wk.Store, "", "Edit p", p)
	head := wikitest.HeadSHA(t, wk, "main")
	tl, alice := toolsFor(wk), access.AsUser("alice")
	page, err := tl.history(storeReadsArgs("slug", "main/p"), "", alice)
	if err != nil {
		t.Fatal(err)
	}
	wide, err := tl.history(storeReadsArgs(), "", alice)
	if err != nil {
		t.Fatal(err)
	}
	for slug, want := range map[string]string{"main/p": "(1 of 2)", "": "newest first (1, the limit); "} {
		args := storeReadsArgs("slug", slug)
		args["limit"] = json.RawMessage("1")
		if got, err := tl.history(args, "", alice); err != nil || !strings.Contains(got, want) || strings.Contains(got, first[:7]) {
			t.Errorf("the history of %q, one row: %q, %v; want %q", slug, got, err, want)
		}
	}
	restored, err := writeHeld(tl, (*Tools).restorePage, storeReadsArgs("slug", "main/p", "version", first+"@main"), "", alice)
	if err != nil {
		t.Fatal(err)
	}
	for _, sha := range []string{first, head} {
		if !strings.Contains(page, "\n"+sha[:7]+" | ") || !strings.Contains(wide, " | "+sha[:7]+"@main | ") || strings.Contains(page+wide, sha[:8]) {
			t.Errorf("the history rows don't name %s by its first 7, the wiki's with its store: %s\n%s", sha, page, wide)
		}
	}
	if !strings.Contains(restored, "as of version "+first[:7]+" (") || strings.Contains(restored, first[:8]) {
		t.Errorf("restore_page doesn't name %s by its first 7: %s", first, restored)
	}
}
