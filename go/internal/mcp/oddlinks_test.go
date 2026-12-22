package mcp

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// oddLinksSaid: what the page tools say to user, in order, of pages with
// links no store can look up (too long, a loop, another case) and of such
// names themselves, on a fresh wiki whose space dev is broken or whole.
func oddLinksSaid(t *testing.T, user asker.Asker, broken bool) []string {
	t.Helper()
	wk, tl := guidesApartWiki(t)
	long := strings.Repeat("x", 300)
	odd := "[[" + long + "]] [[" + long + "/a]] [[/main/" + long + "]] [[loop]] [[A]] [[a/b]] [[/dev/" + long + "]] [[/dev/B]] [[/Dev/b]] [[/dev/b]] [[/nospace/" + long + "]] [m](" + long + ") [m](/dev/" + long + ")"
	text := "# Odd\n\nWORD " + odd + "\n"
	wikitest.LandTexts(t, wk, "bob", "Odd", map[string]*string{"main/odd.md": &text})
	wikitest.LinkLoops(t, wk, "main")
	if broken {
		wikitest.Unlisted(t, wk, "dev", "dev/b")
	}
	var out []string
	said := func(name, text string, err error) {
		if err != nil {
			text += "\nerror: " + err.Error()
		}
		text = strings.ReplaceAll(text, wk.Store.Cfg.Data, "WIKI") // each wiki's own folder
		out = append(out, strings.ReplaceAll(name+": "+text, long, "LONG"))
	}
	names := []string{"main/" + long, long, "main/loop", "main/A", "main/a/b", "dev/" + long, "dev/B", "Dev/b", "dev/b", "nospace/" + long}
	for _, slug := range append([]string{"main/odd"}, names...) {
		got, err := tl.readPage(storeReadsArgs("slug", slug), "", user)
		said("read_page "+slug, got, err)
	}
	type tool = func(*Tools, shared.PagesHeld, jsonobj.Obj, string, asker.Asker) (string, error)
	guide := ""
	write := func(name string, do tool, kv ...string) {
		if guide != "" {
			kv = append(kv, "guides", guide)
		}
		got, err := writeHeld(tl, do, storeReadsArgs(kv...), "", user)
		said(name, got, err)
	}
	write("no guide named", (*Tools).writePage, "slug", "main/new", "content", "# New\n")
	guide = regexp.MustCompile(`main/wiki-guide:\w+`).FindString(out[len(out)-1])
	write("write_page", (*Tools).writePage, "slug", "main/new", "content", "# New\n\n"+odd+"\n")
	write("edit_page", (*Tools).editPageTool, "slug", "main/a", "old_string", "# A", "new_string", "# A\n\n"+odd)
	for _, slug := range names {
		write("write_page "+slug, (*Tools).writePage, "slug", slug, "content", "# N\n")
		write("edit_page "+slug, (*Tools).editPageTool, "slug", slug, "old_string", "N", "new_string", "M")
		write("rename_page to "+slug, (*Tools).renamePageTool, "slug", "main/new", "new_slug", slug)
	}
	write("rename_page", (*Tools).renamePageTool, "slug", "main/odd", "new_slug", "main/odder")
	return out
}

// Who doesn't see dev is told the same by every page tool with dev broken as
// with it whole, whatever odd name a link or a call has.
func TestNoOddNameTellsAToolsOutsiderOfABrokenSpaceOnSQLiteToo(t *testing.T) {
	askers := guidesApartAskers()
	for _, who := range slices.Sorted(maps.Keys(askers)) {
		t.Run(who, func(t *testing.T) {
			whole, broken := oddLinksSaid(t, askers[who], false), oddLinksSaid(t, askers[who], true)
			for _, said := range []string{"\nwrite_page: Created", "\nedit_page: Edited", "\nrename_page: Renamed", "pages that don't exist (yet): [[/main/LONG]]"} {
				if all := strings.Join(whole, "\n"); who == "alice" && !strings.Contains(all, said) {
					t.Fatalf("not said: %q in %.9000s", said, all)
				}
			}
			for i, was := range whole {
				if broken[i] != was {
					t.Errorf("changed: %.1500q\nwas %.1500q", broken[i], was)
				}
			}
		})
	}
}
