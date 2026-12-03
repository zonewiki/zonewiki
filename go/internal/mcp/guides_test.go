package mcp

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The guides an assistant is given (folderGuides) and what the write check
// counts as a guide's (here: what alice, who writes the page's folder but
// no guide, may only read) are the same pages, the guides' own and those
// they pull in: so a line "@page.md" is never given bare where page is the
// guide's, and nothing is given as the guide's that the check doesn't
// count. Over random guides that pull each other in, with cycles, files
// pulled in at several depths, from several guides at once and from a
// folder below.
func TestTheGuidesGivenAreThoseTheCheckCounts(t *testing.T) {
	cases := []struct {
		name, page string
		files      []string // by their slugs, the guides first
		guides     int
	}{
		{"the wiki's", "zz", []string{"wiki-guide", "CLAUDE", "AGENTS", "a", "b", "c", "d", "e", "sub/f"}, 3},
		{"a space's", "spaces/dev/sub/zz", []string{"spaces/dev/CLAUDE", "spaces/dev/sub/AGENTS", "spaces/dev/a", "spaces/dev/b", "spaces/dev/c", "spaces/dev/sub/d", "spaces/dev/sub/e"}, 2},
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for _, c := range cases {
		for round := 0; round < 150; round++ {
			pages := map[string]string{c.page: "# Page\n"}
			for _, f := range c.files {
				lines := []string{"# " + f, "", "Rule-" + f + "-end"}
				for k := rng.IntN(4); k > 0; k-- {
					lines = append(lines, "@"+relSpec(f, c.files[rng.IntN(len(c.files))])+".md")
				}
				pages[f] = strings.Join(lines, "\n") + "\n"
			}
			wk := wikitest.New(t, pages)
			wikitest.WithGroups(t, wk, nil, "alice:dev")
			alice := wiki.AsUser("alice")
			var text strings.Builder
			for _, g := range toolsFor(wk).folderGuides(c.page, alice) {
				text.WriteString(g.text + "\n")
			}
			for i, f := range c.files {
				given := strings.Count(text.String(), "Rule-"+f+"-end")
				counted := i < c.guides || wk.ReadOnly(alice, f)
				if given > 1 || (given == 1) != counted {
					t.Fatalf("%s, round %d: %s given %d times, counted by the check: %v\ngiven:\n%s\nfiles: %v", c.name, round, f, given, counted, text.String(), pages)
				}
			}
		}
	}
}

// relSpec: how a line in the page from names the page to (both slugs).
func relSpec(from, to string) string {
	dir := strings.Split(from, "/")
	dir = dir[:len(dir)-1]
	parts := strings.Split(to, "/")
	n := 0
	for n < len(dir) && n < len(parts)-1 && dir[n] == parts[n] {
		n++
	}
	return strings.Join(append(slices.Repeat([]string{".."}, len(dir)-n), parts[n:]...), "/")
}

// A page the root CLAUDE.md pulls in one step and wiki-guide in three is
// given with what it pulls in, as the check reads its lines: not as a bare
// line "@q.md".
func TestAPageAnotherTopGuidePullsInNearerIsGivenWhole(t *testing.T) {
	wk := wikitest.New(t, map[string]string{
		"wiki-guide": "# G\n\n@a.md\n", "a": "# A\n\n@b.md\n", "b": "# B\n\n@p.md\n",
		"CLAUDE": "# Root\n\n@p.md\n", "p": "# P\n\n@q.md\n", "q": "# Q\n\nRule Q.\n",
	})
	var text strings.Builder
	for _, g := range toolsFor(wk).folderGuides("zz", asker.Asker{}) {
		text.WriteString(g.text + "\n")
	}
	if !strings.Contains(text.String(), "Rule Q.") || strings.Contains(text.String(), "@q.md") {
		t.Errorf("given:\n%s", text.String())
	}
}

// A page named wiki-guide in another case at the top is given as the
// wiki's guide, with what it pulls in, as the write check reads it.
func TestTheWikisGuideInAnotherCaseIsGiven(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"Wiki-Guide": "# G\n\n@style.md\n", "style": "# Style\n\nRule S.\n"})
	var text strings.Builder
	for _, g := range toolsFor(wk).folderGuides("zz", asker.Asker{}) {
		text.WriteString(g.slug + ": " + g.text + "\n")
	}
	if !strings.Contains(text.String(), "Wiki-Guide: # G\n\n# Style\n\nRule S.") {
		t.Errorf("given:\n%s", text.String())
	}
	if folders := toolsFor(wk).guidedFolders(asker.Asker{}); len(folders) != 1 || folders[0][0] != "" {
		t.Errorf("guided folders: %v", folders)
	}
}
