package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// guidesApartWiki: a guide in main and in the spaces dev and zeta: alice
// is in zeta, bob in both, carol an admin in neither.
func guidesApartWiki(t *testing.T) (*wiki.Wiki, *Tools) {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/wiki-guide": "# Wiki guide\n\nBe brief.\n", "main/a": "# A\n"})
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta", "carol")
	wk.Store.Settings().Users["carol"].Role = people.RoleAdmin
	storetest.GitOn(t, wk.Store, "dev", "zeta")
	for rel, text := range map[string]string{"dev/AGENTS.md": "# How dev writes\n", "dev/b.md": "# B\n", "zeta/AGENTS.md": "# How zeta writes\n"} {
		wikitest.LandTexts(t, wk, "", "Add "+rel, map[string]*string{rel: &text})
	}
	return wk, toolsFor(wk)
}

// guidesApartAskers: the askers who don't see dev: alice, an admin outside
// it, a visitor, and bob over a connection given the main space alone.
func guidesApartAskers() map[string]asker.Asker {
	main := access.AsUser("bob").WithSpaces([]string{"main"})
	main.NoPrivate = true
	return map[string]asker.Asker{"alice": access.AsUser("alice"), "carol, an admin": access.AsUser("carol"), "a visitor": access.AsUser(store.Visitor), "bob for main": main}
}

// guidesApartAnswers: the whole tool list user is given, and read_guides
// of the wiki, of each space, and of a page and a name that isn't there.
func guidesApartAnswers(tl *Tools, user asker.Asker) map[string]string {
	out := map[string]string{"tools/list": jsonobj.Text(tl.toolList(user))}
	for _, slug := range []string{"", "main/a", "zeta", "zeta/", "dev", "dev/", "dev/b", "nosuch"} {
		got, err := tl.readGuides(storeReadsArgs("slug", slug), "", user)
		if err != nil {
			got += "\nerror: " + err.Error()
		}
		out["read_guides "+slug] = got
	}
	return out
}

// guidesApartBroken: the ways dev breaks: its first page or its guide
// can't be listed (on git its folder), and on git its objects alone, which
// takes no page from a listing.
var guidesApartBroken = map[string]struct {
	do     func(t *testing.T, wk *wiki.Wiki)
	listed bool
}{
	"its guide": {func(t *testing.T, wk *wiki.Wiki) { wikitest.Unlisted(t, wk, "dev", "dev/AGENTS") }, false},
	"a page":    {func(t *testing.T, wk *wiki.Wiki) { wikitest.Unlisted(t, wk, "dev", "dev/b") }, false},
	"its git objects": {func(t *testing.T, wk *wiki.Wiki) {
		wikitest.OnDiskOnly(t, "git's objects")
		objects := filepath.Join(wk.Store.Cfg.Data, "dev", ".git", "objects")
		if err := os.Rename(objects, objects+"-away"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(objects, 0o755); err != nil {
			t.Fatal(err)
		}
	}, true},
}

// dev broken changes no word of the tool list or of read_guides for who
// doesn't see it; bob, who does, still gets the other guides, is told that
// a part couldn't be read, by no name, and is refused dev's guides, never
// told there are none.
func TestGuidesPastAnUnlistedSpaceOnSQLiteToo(t *testing.T) {
	for name, broken := range guidesApartBroken {
		t.Run(name, func(t *testing.T) {
			wk, tl := guidesApartWiki(t)
			bob, before := access.AsUser("bob"), map[string]map[string]string{}
			for who, user := range guidesApartAskers() {
				before[who] = guidesApartAnswers(tl, user)
			}
			if !strings.Contains(before["alice"]["tools/list"], `- zeta/: \"How zeta writes\"`) || strings.Contains(before["alice"]["tools/list"], "How dev writes") {
				t.Fatalf("all listed, alice's tools: %s", before["alice"]["tools/list"])
			}
			bobs := guidesApartAnswers(tl, bob)
			if !strings.Contains(bobs["tools/list"], `- dev/: \"How dev writes\"`) || strings.Contains(bobs["tools/list"], guidesUnread) {
				t.Fatalf("all listed, bob's tools: %s", bobs["tools/list"])
			}
			broken.do(t, wk)
			for who, user := range guidesApartAskers() {
				for ask, got := range guidesApartAnswers(tl, user) {
					if got != before[who][ask] {
						t.Errorf("%s, %s: %q; want as before: %q", who, ask, got, before[who][ask])
					}
				}
			}
			now := guidesApartAnswers(tl, bob)
			if broken.listed {
				if now["tools/list"] != bobs["tools/list"] {
					t.Errorf("bob's tools, dev listed: %s", now["tools/list"])
				}
				return
			}
			if got := now["tools/list"]; !strings.Contains(got, "How zeta writes") || !strings.Contains(got, guidesUnread) || strings.Contains(got, "- dev/") {
				t.Errorf("bob's tools: %s", got)
			}
			if got := now["read_guides dev/"]; !strings.Contains(got, "error: ") || strings.Contains(got, "No guides apply") {
				t.Errorf("bob's guides of dev: %q; want refused", got)
			}
			if now["read_guides zeta/"] != bobs["read_guides zeta/"] {
				t.Errorf("bob's guides of zeta: %q", now["read_guides zeta/"])
			}
		})
	}
}
