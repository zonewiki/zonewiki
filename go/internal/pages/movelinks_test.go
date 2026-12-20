package pages

import (
	"testing"

	"zonewiki/internal/access"
)

// moveLinksText: a page's text with a link of each kind, written in
// notes/p (OneStore), in code too.
const moveLinksText = "[[idea]] [[Idea|w]] [[/idea]] [[other]] [[../x]]\n" +
	"[a](../idea.md) [b](sib.md) [c](/page/idea#h) [d](/page/other) [e](img.png) [f](../../up.md)\n" +
	"`[[idea]]` `[g](sib.md)`\n"

// Under OneStore a move rebases what it rebased before: a moved page's
// wikilinks only where their target moved (written bare, "/"-led or not),
// its relative hrefs from where it is now (a file's too, outside the
// uploads), "/page/" ones where their page moved; code stays.
func TestMoveLinksOneStoreAsBefore(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	for _, c := range []struct {
		to    string
		moves map[string]string
		want  string
	}{
		{"arch/deep/p", map[string]string{"notes/p": "arch/deep/p", "idea": "ideas/new"},
			"[[ideas/new]] [[ideas/new|w]] [[ideas/new]] [[other]] [[../x]]\n" +
				"[a](../../ideas/new.md) [b](../../notes/sib.md) [c](/page/ideas/new#h) [d](/page/other) [e](../../notes/img.png) [f](../../up.md)\n" +
				"`[[idea]]` `[g](sib.md)`\n"},
		{"notes/p", map[string]string{"idea": "ideas/new"},
			"[[ideas/new]] [[ideas/new|w]] [[ideas/new]] [[other]] [[../x]]\n" +
				"[a](../ideas/new.md) [b](sib.md) [c](/page/ideas/new#h) [d](/page/other) [e](img.png) [f](../../up.md)\n" +
				"`[[idea]]` `[g](sib.md)`\n"},
		{"top", map[string]string{"notes/p": "top"},
			"[[idea]] [[Idea|w]] [[/idea]] [[other]] [[../x]]\n" +
				"[a](idea.md) [b](notes/sib.md) [c](/page/idea#h) [d](/page/other) [e](notes/img.png) [f](up.md)\n" +
				"`[[idea]]` `[g](sib.md)`\n"},
	} {
		if got := cn.RebaseLinks(moveLinksText, "notes/p", c.to, c.moves); got != c.want {
			t.Errorf("notes/p → %s:\n got %q\nwant %q", c.to, got, c.want)
		}
	}
}

// moveLinksSplit: renameLinksSplit's wiki (main, dev, ops on
// SpaceStores) with the page dev/Meeting Notes, whose written name a
// link resolves to (place.ResolveLink).
func moveLinksSplit(t *testing.T) *Pages {
	t.Helper()
	return renameLinksSplit(t, testPages(t, map[string]string{"dev/Meeting Notes": "# Meeting Notes\n"}))
}

// moveLinksDevWiki, Abs and Rel: links of each kind in a text of
// dev/notes/p under SpaceStores; every wikilink has its words, so no
// access answer is asked of (keepWords; design-6b: 6b5's).
const (
	moveLinksDevWiki = "[[plan|a]] [[Meeting Notes|b]] [[Some Idea|c]] [[idea|d]] [[/ops/x|e]] [[/dev/plan|f]] [[ ../plan |g]] [[/main/x|h]]\n"
	moveLinksDevAbs  = "[k](/page/dev/plan) [l](/page/dev/idea) [m](../../x.md)"
	moveLinksDevRel  = " [i](../plan.md) [j](../idea.md) [n](plan)"
)

// Under SpaceStores a page moved to another space keeps where its links
// point: a bare wikilink names its old space ("/dev/…", the page it
// resolves to: the written name where that page is there, else its
// slug; ".." a name), a "/"-led one stays, one to a moved page follows
// it, so does a "/page/" one; a relative href that climbs out of the
// space stays as written (refused, design-6b). Moved within its
// space, a bare wikilink names what it named (from the space's top) and
// stays; a relative href is recomputed from the page's new folder.
// A relative href into another space is left out: whether it is
// rebased is the readers rule's, an access answer under SpaceStores
// (6b5's).
func TestMoveLinksSpaceStoresKeepWhereTheyPoint(t *testing.T) {
	t.Parallel()
	cn := moveLinksSplit(t)
	moves := map[string]string{"dev/idea": "dev/ideas/new"}
	for _, c := range []struct{ to, text, want string }{
		{"ops/p", moveLinksDevWiki + moveLinksDevAbs,
			"[[/dev/plan|a]] [[/dev/Meeting Notes|b]] [[/dev/some-idea|c]] [[/dev/ideas/new|d]] [[/ops/x|e]] [[/dev/plan|f]] [[/dev/plan|g]] [[/main/x|h]]\n" +
				"[k](/page/dev/plan) [l](/page/dev/ideas/new) [m](../../x.md)"},
		{"dev/a/b/p", moveLinksDevWiki + moveLinksDevAbs + moveLinksDevRel,
			"[[plan|a]] [[Meeting Notes|b]] [[Some Idea|c]] [[ideas/new|d]] [[/ops/x|e]] [[/dev/plan|f]] [[ ../plan |g]] [[/main/x|h]]\n" +
				"[k](/page/dev/plan) [l](/page/dev/ideas/new) [m](../../x.md) [i](../../plan.md) [j](../../ideas/new.md) [n](../../notes/plan)"},
	} {
		if got := cn.RebaseLinks(c.text, "dev/notes/p", c.to, moves); got != c.want {
			t.Errorf("dev/notes/p → %s:\n got %q\nwant %q", c.to, got, c.want)
		}
	}
	// Into the space a "/"-led link names, it stays "/"-led (its writer's
	// words); a bare one names the space it came from.
	if got, want := cn.RebaseLinks("[[/dev/plan|a]] [[plan|b]]", "ops/p", "dev/q", nil), "[[/dev/plan|a]] [[/ops/plan|b]]"; got != want {
		t.Errorf("ops/p → dev/q: %q, want %q", got, want)
	}
	// To or from no one's page (FromPage refuses it): nothing is rebased.
	for _, c := range [][2]string{{"dev/p", "spaces/dev/p"}, {"spaces/dev/p", "ops/p"}} {
		if got := cn.RebaseLinks("[[plan|a]] [b](plan.md)", c[0], c[1], nil); got != "[[plan|a]] [b](plan.md)" {
			t.Errorf("%s → %s: %q", c[0], c[1], got)
		}
	}
}

// A note appended to a page under SpaceStores has its links rebased from
// the note's space (its writer's home) to the page's (noteLinksFiled):
// a bare wikilink names the home, a "/"-led one stays.
func TestMoveLinksNoteFiledRebasesFromItsSpace(t *testing.T) {
	t.Parallel()
	cn := moveLinksSplit(t)
	const note = "~/alice/home/2026-01-02_10-00-00_idea"
	got := cn.noteLinksFiled(access.AsUser("alice"), note, "dev/x", "## Idea\n\n[[plan|a]] [[/dev/y|b]] `[[plan]]`\n")
	if want := "## Idea\n\n[[/~/alice/home/plan|a]] [[/dev/y|b]] `[[plan]]`\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
