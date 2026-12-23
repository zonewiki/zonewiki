package mcp

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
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
		{"the wiki's", "main/zz", []string{"main/wiki-guide", "main/CLAUDE", "main/AGENTS", "main/a", "main/b", "main/c", "main/d", "main/e", "main/sub/f"}, 3},
		{"a space's", layouttest.Space("dev", "sub/zz"), []string{layouttest.Space("dev", "CLAUDE"), layouttest.Space("dev", "sub/AGENTS"), layouttest.Space("dev", "a"), layouttest.Space("dev", "b"), layouttest.Space("dev", "c"), layouttest.Space("dev", "sub/d"), layouttest.Space("dev", "sub/e")}, 2},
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
			alice := access.AsUser("alice")
			var text strings.Builder
			for _, g := range toolsFor(wk).folderGuides(c.page, alice) {
				text.WriteString(g.text + "\n")
			}
			for i, f := range c.files {
				given := strings.Count(text.String(), "Rule-"+f+"-end")
				counted := i < c.guides || wk.Access.ReadOnly(alice, f)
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
		"main/wiki-guide": "# G\n\n@a.md\n", "main/a": "# A\n\n@b.md\n", "main/b": "# B\n\n@p.md\n",
		"main/CLAUDE": "# Root\n\n@p.md\n", "main/p": "# P\n\n@q.md\n", "main/q": "# Q\n\nRule Q.\n",
	})
	var text strings.Builder
	for _, g := range toolsFor(wk).folderGuides("main/zz", asker.Asker{}) {
		text.WriteString(g.text + "\n")
	}
	if !strings.Contains(text.String(), "Rule Q.") || strings.Contains(text.String(), "@q.md") {
		t.Errorf("given:\n%s", text.String())
	}
}

// A page named wiki-guide in another case at the top is given as the
// wiki's guide, with what it pulls in, as the write check reads it.
func TestTheWikisGuideInAnotherCaseIsGiven(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/Wiki-Guide": "# G\n\n@style.md\n", "main/style": "# Style\n\nRule S.\n"})
	var text strings.Builder
	for _, g := range toolsFor(wk).folderGuides("main/zz", asker.Asker{}) {
		text.WriteString(g.slug + ": " + g.text + "\n")
	}
	if !strings.Contains(text.String(), "main/Wiki-Guide: # G\n\n# Style\n\nRule S.") {
		t.Errorf("given:\n%s", text.String())
	}
	if folders, _ := toolsFor(wk).guidedFolders(asker.Asker{}); len(folders) != 1 || folders[0][0] != "main" {
		t.Errorf("guided folders: %v", folders)
	}
}

// A guide changed on disk (a line "@y.md" added by hand) is read anew by
// the write check within a second; until then an assistant isn't given y
// as the guide's either: what is given is what the check counts, read
// once.
func TestAGuideChangedOnDiskIsGivenAsTheCheckCountsIt(t *testing.T) {
	for _, c := range []struct{ name, guide, y, page string }{
		{"the wiki's", "main/wiki-guide", "main/y", "main/zz"},
		{"a space's", layouttest.Space("dev", "CLAUDE"), layouttest.Space("dev", "y"), layouttest.Space("dev", "zz")},
	} {
		wk := wikitest.New(t, map[string]string{
			c.guide: "# G\n\nRule G.\n", c.y: "# Y\n\nRule-Y-end\n", c.page: "# P\n",
		})
		wikitest.WithGroups(t, wk, nil, "alice:dev")
		alice := access.AsUser("alice")
		if wk.Access.ReadOnly(alice, c.y) { // reads (and keeps) what the guides pull in
			t.Fatalf("%s: y counted before", c.name)
		}
		guide := "# G\n\nRule G.\n\n@y.md\n"
		wikitest.ByHand(t, wk, c.guide+".md", &guide)
		given := strings.Contains(guidesText(wk, c.page, alice), "Rule-Y-end")
		if counted := wk.Access.ReadOnly(alice, c.y); given != counted {
			t.Errorf("%s: y given %v, counted by the check %v", c.name, given, counted)
		}
	}
}

// A guide written through Zonewiki counts what it pulls in at once, for
// the check and for what an assistant is given.
func TestAGuideWrittenCountsWhatItPullsInAtOnce(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/wiki-guide": "# G\n\nRule G.\n", "main/y": "# Y\n\nRule-Y-end\n", "main/zz": "# P\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "root")
	wk.Store.Settings().Users["root"].Role = people.RoleAdmin
	alice := access.AsUser("alice")
	if wk.Access.ReadOnly(alice, "main/y") {
		t.Fatal("y counted before")
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, _, _, err := wk.Pages.ChangePageOp(ph, access.AsUser("root"), "main/wiki-guide", "edit", "", func(old string) (string, error) {
			return old + "\n@y.md\n", nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	if !wk.Access.ReadOnly(alice, "main/y") || !strings.Contains(guidesText(wk, "main/zz", alice), "Rule-Y-end") {
		t.Errorf("y counted %v; given:\n%s", wk.Access.ReadOnly(alice, "main/y"), guidesText(wk, "main/zz", alice))
	}
}

// guidesText: the guides' texts an assistant is given for a page at slug.
func guidesText(wk *wiki.Wiki, slug string, user asker.Asker) string {
	var text strings.Builder
	for _, g := range toolsFor(wk).folderGuides(slug, user) {
		text.WriteString(g.text + "\n")
	}
	return text.String()
}

// On git, as on SQLite, the guides are found and read in the store
// (mcpGuidesGiven); a guide the store can't read refuses the write and
// read_guides, never answered as no guide.
func TestTheGuidesAreReadFromTheStoreAndAnUnreadOneRefuses(t *testing.T) {
	wk := wikitest.New(t, mcpGuidesPages)
	wikitest.WithUsers(t, wk, "alice", "bob")
	tl := toolsFor(wk)
	mcpGuidesGiven(t, tl)
	wikitest.OnDiskOnly(t, "a guide's file whose mode refuses its reading")
	p := filepath.Join(wk.Store.Cfg.Data, "main", "garden", "AGENTS.md")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	alice := access.AsUser("alice")
	// In either check's words: what the guides pull in, read a second ago
	// or longer (a slow machine), is read again and refuses first.
	if err := tl.checkGuides(storeReadsArgs(), []string{"main/garden/beds"}, alice); err == nil ||
		!strings.Contains(err.Error(), "couldn't all be read") && !strings.Contains(err.Error(), "can't be changed just now") {
		t.Errorf("a write under an unreadable guide: %v, want refused", err)
	}
	if out, err := tl.readGuides(storeReadsArgs("slug", "main/garden"), "", alice); err == nil {
		t.Errorf("read_guides of an unreadable guide: %.200q, want refused", out)
	}
}

// A guide's line pulling in a path that can be no page's file (garden/sub.md
// a folder) stays as written, on git and on SQLite: never read as a guide
// that couldn't be read, which would refuse every write under garden/.
func TestAGuideLineOnNoPageFileStaysAsWritten(t *testing.T) {
	pages := map[string]string{"main/garden/sub.md/x": "# X\n"}
	for k, v := range mcpGuidesPages {
		pages[k] = v
	}
	pages["main/garden/AGENTS"] = "# Garden rules\n\nName the bed.\n@sub.md\n"
	t.Run("git", func(t *testing.T) {
		wk := wikitest.New(t, pages)
		wikitest.WithUsers(t, wk, "alice", "bob")
		mcpGuidesNoPageFileKept(t, toolsFor(wk))
	})
	t.Run("sqlite", func(t *testing.T) {
		_, tl := mcpOnSQLite(t, pages)
		mcpGuidesNoPageFileKept(t, tl)
	})
}

// mcpGuidesNoPageFileKept: garden's guide, whose line @sub.md names no
// page's file, is given with that line and asked by the write check.
func mcpGuidesNoPageFileKept(t *testing.T, tl *Tools) {
	t.Helper()
	alice := access.AsUser("alice")
	err := tl.checkGuides(storeReadsArgs(), []string{"main/garden/beds"}, alice)
	if err == nil || !strings.Contains(err.Error(), "Name the bed.") {
		t.Errorf("a write under a guide pulling in no page's file: %v, want its guides asked", err)
	}
	out, err := tl.readGuides(storeReadsArgs("slug", "main/garden"), "", alice)
	for _, want := range []string{"Name the bed.", "@sub.md"} {
		mcpSQLiteSays(t, "read_guides", out, err, want)
	}
}
