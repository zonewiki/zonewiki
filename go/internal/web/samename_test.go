package web

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// Did you mean (sameNameOf): offered where the page linking resolves its
// link, from its own folder (Pages.LinksFrom), to the missing page; a
// page with no link to it gets none.
func TestSameNameOfResolvesFromTheLinkingPage(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{
		"main/journal/idea": "# Idea\n",
		"main/notes/x":      "# X\n\n[[Idea]]\n",
		"main/notes/z":      "# Z\n\n[i](../idea.md)\n",
		"main/notes/y":      "# Y\n\n[i](idea.md)\n",
	})
	wikitest.WithGroups(t, wk, nil, "alice")
	rq := &shared.Req{User: access.AsUser("alice")}
	for on, want := range map[string][]string{"main/notes/x": {"main/journal/idea"}, "main/notes/z": {"main/journal/idea"}, "main/notes/y": nil} {
		if got := web(wk).sameNameOf(rq, "main/idea", on); !slices.Equal(got, want) {
			t.Errorf("on %s: %q; want %q", on, got, want)
		}
	}
}
