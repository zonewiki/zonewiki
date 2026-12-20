package mcp

import (
	"errors"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/shared"
)

// A page moved from main to dev across stores, at MCP's history (the
// wiki's rows and the page's, at the old name and the new), per reader:
// alice, who reads both, is told a rename in each; bob, who reads main
// alone, and alice's connection given main alone, are told at main that
// it moved to another space, with no name of dev's, and nothing at dev.
func TestMoveRowAtDoorsNoNameForUnseenSide(t *testing.T) {
	wk, tl, _ := historySpacedWiki(t)
	alice := access.AsUser("alice")
	var ask *shared.AskError
	if _, _, err := wk.Pages.CheckRename(alice, "main/a", "dev/a", ""); !errors.As(err, &ask) {
		t.Fatalf("the move asks nothing: %v", err)
	}
	var err error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		_, _, err = wk.Pages.RenamePageOp(ph, alice, "main/a", "dev/a", "", ask.Digest())
	})
	if err != nil {
		t.Fatal(err)
	}
	narrowed := asker.Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"main"}}
	for _, c := range []struct {
		who       string
		user      asker.Asker
		slug      string
		has, hasn string
	}{
		{"alice", alice, "", "Moved to “dev/a”", "another space"},
		{"alice", alice, "", "Moved from “main/a”", "Rename"},
		{"alice", alice, "main/a", "Moved to “dev/a”", "another space"},
		{"alice", alice, "dev/a", "Moved from “main/a”", "another space"},
		{"bob", access.AsUser("bob"), "", "Move the page main/a to another space", "dev/"},
		{"bob", access.AsUser("bob"), "main/a", "Move the page main/a to another space", "dev/"},
		{"alice's connection given main", narrowed, "", "Move the page main/a to another space", "dev/"},
		{"alice's connection given main", narrowed, "main/a", "Move the page main/a to another space", "dev/"},
	} {
		args := storeReadsArgs()
		if c.slug != "" {
			args = storeReadsArgs("slug", c.slug)
		}
		out, err := tl.history(args, "", c.user)
		if err != nil || !strings.Contains(out, c.has) || strings.Contains(out, c.hasn) {
			t.Errorf("%s's history of %q: %v, want %q, no %q:\n%s", c.who, c.slug, err, c.has, c.hasn, out)
		}
	}
	for _, user := range []asker.Asker{access.AsUser("bob"), narrowed} {
		if out, err := tl.history(storeReadsArgs("slug", "dev/a"), "", user); err == nil {
			t.Errorf("%+v reads dev/a's history: %q", user, out)
		}
	}
}
