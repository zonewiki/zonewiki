package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki/wikitest"
)

// replace_in_pages over pages of two spaces, each its own store, says
// it landed in two commits, one per space; over one space's pages, in
// one commit. Alice is in dev, an editor of main.
func TestReplaceSpacedSaysItsCommits(t *testing.T) {
	for _, c := range []struct{ under, want string }{
		{"", "in 2 commits, one per space: "},
		{"dev", "in one commit: "},
	} {
		wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nBUG-1\n", "dev/b": "# B\n\nBUG-2\n"})
		wikitest.OnSpaceStores(t, wk, "main", "dev")
		wikitest.WithGroups(t, wk, nil, "alice:dev")
		args, _ := jsonobj.Parse([]byte(`{"find": "BUG", "replace": "ISSUE", "dry_run": false, "under": "` + c.under + `"}`))
		out, err := writeHeld(toolsFor(wk), (*Tools).replaceInPages, args, "", asker.User("alice"))
		if err != nil || !strings.Contains(out, c.want) {
			t.Errorf("under %q: told %q %v, want %q", c.under, out, err, c.want)
		}
	}
}
