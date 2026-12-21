package pages

import "testing"

// TestLinksFromTopCounts: LinksFromTop counts the links whose target is
// written from the top ("/"-led), each where WalkFormatLinks finds a
// link (a wikilink's page part trimmed; a markdown link's, an image's
// and a raw HTML link's destination), and not one in code, an escaped
// wikilink, a bare or relative one, nor a "//" or scheme URL.
func TestLinksFromTopCounts(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]int{
		"[[/notes/a]] [[ /sp ]] [[/notes/a|A]]":             3,
		"[x](/notes/c) ![i](/img.png) [p](/page/dev/x#h)":   3,
		`<a href="/x">x</a>`:                                1,
		"[[notes/b]] [r](notes/c.md) [[a/b]]":               0,
		"[y](//cdn/x) [z](https://x.org/a) https://x.org/b": 0,
		"`[[/code]]` and\n\n```\n[[/fenced]]\n```\n":        0,
		`x \[[/escaped]]`:                                   0,
		"":                                                  0,
	} {
		if got := LinksFromTop(text); got != want {
			t.Errorf("LinksFromTop(%q) = %d, want %d", text, got, want)
		}
	}
}
