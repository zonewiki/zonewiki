package mcp

import (
	"context"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// restore_page refuses a version that isn't one of the page's, be it no
// version at all or another page's, for a page that is there and for a
// deleted one, and writes nothing.
func TestRestorePageRefusesAVersionThatIsntThePages(t *testing.T) {
	t.Parallel()
	wk := wikitest.ImportOpWiki(t)
	alice := access.AsUser("alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, slug := range []string{"dev/there", "dev/gone", "dev/other"} {
			if err := wk.Pages.CreatePageOp(ph, alice, slug, "# Words of "+slug+"\n", ""); err != nil {
				t.Fatal(slug, err)
			}
		}
		if _, err := wk.Pages.DeletePageOp(ph, alice, "dev/gone", ""); err != nil {
			t.Fatal(err)
		}
	})
	versions := func(slug string) []string {
		t.Helper()
		log, err := wk.Pages.GitLog(wk.Access.PagePathKey(slug), 10)
		if err != nil {
			t.Fatal(slug, err)
		}
		var ids []string
		for _, e := range log {
			ids = append(ids, string(e.Sha.ID))
		}
		return ids
	}
	others := versions("dev/other")
	if len(others) != 1 {
		t.Fatalf("dev/other has the versions %q; want one", others)
	}
	for slug, kept := range map[string]int{"dev/there": 1, "dev/gone": 2} {
		for _, version := range []string{"1a2b3c4", others[0]} {
			text, failed := spacedToolsCall(t, wk, "restore_page", map[string]any{"slug": slug, "version": version}, alice)
			if !failed || !strings.Contains(text, "is not a version of "+slug+";") {
				t.Errorf("restore_page of %s to %s: failed %v, %q", slug, version, failed, text)
			}
		}
		if got := versions(slug); len(got) != kept {
			t.Errorf("%s has the versions %q after; want %d", slug, got, kept)
		}
	}
	read := func(slug string) (string, error) {
		text, _, err := wk.Access.PageStore().Read(context.Background(), slug)
		return text, err
	}
	if text, err := read("dev/there"); err != nil || text != "# Words of dev/there\n" {
		t.Errorf("dev/there after: %q (%v); want it as it was", text, err)
	}
	if text, err := read("dev/gone"); err == nil {
		t.Errorf("dev/gone is there again: %q", text)
	}
}
