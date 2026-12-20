package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki/wikitest"
)

// Under SpaceStores the AGENTS.md at the top of the main space's folder
// (main/AGENTS) is the wiki's guide's: an assistant is given it with what
// it pulls in, as the write check reads it (the wiki's guide's reading),
// never the bare line; dev's own guide stays a space's, read as the
// spaces' guides are.
func TestGuidesSpacedMainAgentsPullsAsTheWikisGuide(t *testing.T) {
	wk := wikitest.New(t, map[string]string{
		"main/AGENTS": "# Top\n\n@style.md\n", "main/style": "# Style\n\nRule S.\n", "main/zz": "# Z\n",
		"dev/AGENTS": "# Dev\n\n@rules.md\n", "dev/rules": "# Rules\n\nRule D.\n", "dev/zz": "# DZ\n",
	})
	wikitest.OnSpaceStores(t, wk, "main", "dev")
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	alice := access.AsUser("alice")
	for page, want := range map[string]string{"main/zz": "Rule S.", "dev/zz": "Rule D."} {
		var text strings.Builder
		for _, g := range toolsFor(wk).folderGuides(page, alice) {
			text.WriteString(g.slug + ": " + g.text + "\n")
		}
		if !strings.Contains(text.String(), want) || strings.Contains(text.String(), "@style.md") || strings.Contains(text.String(), "@rules.md") {
			t.Errorf("%s: given:\n%s", page, text.String())
		}
	}
}
