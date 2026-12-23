package mcp

import (
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// Where each space is a store, a typed name with a climb ("." or "..") is refused
// in the tools' words, quoting what was typed, never slugged into another
// page's name (ops/../dev/diary as ops/dev/diary): a write, a page's
// rename and a folder's rename to one write nothing.
func TestToolsRefuseATypedClimb(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev, ops\n")
	wikitest.OnStores(t, wk, "main", "dev", "ops", "~/alice/home")
	alice := access.AsUser("alice")
	if said, failed := spacedToolsCall(t, wk, "write_page", map[string]any{"slug": "dev/f/a", "content": "# A\n"}, alice); failed {
		t.Fatalf("dev/f/a couldn't be written: %s", said)
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"write_page", map[string]any{"slug": "ops/../dev/diary", "content": "# D\n"}},
		{"write_page", map[string]any{"slug": "dev/./diary", "content": "# D\n"}},
		{"rename_page", map[string]any{"slug": "dev/f/a", "new_slug": "ops/../dev/diary"}},
		{"rename_page", map[string]any{"slug": "dev/f", "new_slug": "ops/../dev/g"}},
	} {
		typed := c.args["slug"].(string)
		if n, ok := c.args["new_slug"].(string); ok {
			typed = n
		}
		said, failed := spacedToolsCall(t, wk, c.tool, c.args, alice)
		if !failed || !strings.Contains(said, `"`+typed+`" is not a usable page name`) {
			t.Errorf("%s %v: %q (failed %v), want %q refused", c.tool, c.args, said, failed, typed)
		}
	}
	for _, slug := range []string{"ops/dev/diary", "ops/dev/g/a", "dev/diary"} {
		if there, err := wk.Pages.PageThere(nil, slug); there || err != nil {
			t.Errorf("%s: there %v, %v; want none", slug, there, err)
		}
	}
	if there, _ := wk.Pages.PageThere(nil, "dev/f/a"); !there {
		t.Error("dev/f/a moved")
	}
}
