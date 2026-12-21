package pages

import (
	"testing"

	"zonewiki/internal/access"
)

// moveLinksText: a page's text with a link of each kind, written in
// main/notes/p, in code too.
const moveLinksText = "[[idea]] [[Idea|w]] [[/main/idea]] [[other]] [[../x]]\n" +
	"[a](../idea.md) [b](sib.md) [c](/page/main/idea#h) [d](/page/main/other) [e](img.png) [f](../../up.md)\n" +
	"`[[idea]]` `[g](sib.md)`\n"

// A move inside a space rebases what must still point where it did: a
// moved page's wikilinks only where their target moved (written bare,
// "/"-led or not), its relative hrefs from where it is now (a file's too),
// "/page/" ones where their page moved; one that climbs out of the space
// (up.md) still does, and names no page; code stays.
func TestMoveLinksInOneSpaceByKind(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	for _, c := range []struct {
		to    string
		moves map[string]string
		want  string
	}{
		{"main/arch/deep/p", map[string]string{"main/notes/p": "main/arch/deep/p", "main/idea": "main/ideas/new"},
			"[[ideas/new]] [[ideas/new|w]] [[/main/ideas/new]] [[other]] [[../x]]\n" +
				"[a](../../ideas/new.md) [b](../../notes/sib.md) [c](/page/main/ideas/new#h) [d](/page/main/other) [e](../../notes/img.png) [f](../../../up.md)\n" +
				"`[[idea]]` `[g](sib.md)`\n"},
		{"main/notes/p", map[string]string{"main/idea": "main/ideas/new"},
			"[[ideas/new]] [[ideas/new|w]] [[/main/ideas/new]] [[other]] [[../x]]\n" +
				"[a](../ideas/new.md) [b](sib.md) [c](/page/main/ideas/new#h) [d](/page/main/other) [e](img.png) [f](../../up.md)\n" +
				"`[[idea]]` `[g](sib.md)`\n"},
		{"main/top", map[string]string{"main/notes/p": "main/top"},
			"[[idea]] [[Idea|w]] [[/main/idea]] [[other]] [[../x]]\n" +
				"[a](idea.md) [b](notes/sib.md) [c](/page/main/idea#h) [d](/page/main/other) [e](notes/img.png) [f](../../up.md)\n" +
				"`[[idea]]` `[g](sib.md)`\n"},
	} {
		if got, _ := cn.RebaseLinks(moveLinksText, "main/notes/p", c.to, c.moves); got != c.want {
			t.Errorf("main/notes/p → %s:\n got %q\nwant %q", c.to, got, c.want)
		}
	}
}

// moveLinksSplit: renameLinksSplit's wiki (main, dev, ops on
// SpaceStores), with the pages given.
func moveLinksSplit(t *testing.T, pages map[string]string) *Pages {
	t.Helper()
	return renameLinksSplit(t, testPages(t, pages))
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
// point: a bare wikilink names its old space ("/dev/…", its written
// name where that is clean, else its slug; ".." a name), a "/"-led one stays, one to a moved page follows
// it, so does a "/page/" one; a relative href that climbs out of the
// space stays as written (refused, design-6b). Moved within its
// space, a bare wikilink names what it named (from the space's top) and
// stays; a relative href is recomputed from the page's new folder, one
// that climbs out climbs out by as much.
// A relative href into another space, and the words of an unlabelled
// wikilink, are the readers rule's: TestLinksReadersMoveRebasesByWhoSees.
func TestMoveLinksSpaceStoresKeepWhereTheyPoint(t *testing.T) {
	t.Parallel()
	cn := moveLinksSplit(t, nil)
	moves := map[string]string{"dev/idea": "dev/ideas/new"}
	for _, c := range []struct{ to, text, want string }{
		{"ops/p", moveLinksDevWiki + moveLinksDevAbs,
			"a b c d [[/ops/x|e]] [[/dev/plan|f]] g [[/main/x|h]]\n" +
				"[k](/page/dev/plan) [l](/page/dev/ideas/new) [m](../../x.md)"},
		{"dev/a/b/p", moveLinksDevWiki + moveLinksDevAbs + moveLinksDevRel,
			"[[plan|a]] [[Meeting Notes|b]] [[Some Idea|c]] [[ideas/new|d]] [[/ops/x|e]] [[/dev/plan|f]] [[ ../plan |g]] [[/main/x|h]]\n" +
				"[k](/page/dev/plan) [l](/page/dev/ideas/new) [m](../../../x.md) [i](../../plan.md) [j](../../ideas/new.md) [n](../../notes/plan)"},
	} {
		if got, _ := cn.RebaseLinks(c.text, "dev/notes/p", c.to, moves); got != c.want {
			t.Errorf("dev/notes/p → %s:\n got %q\nwant %q", c.to, got, c.want)
		}
	}
	// Into the space a "/"-led link names, it stays "/"-led (its writer's
	// words); a bare one is its words, as dev's readers don't all see ops.
	if got, _ := cn.RebaseLinks("[[/dev/plan|a]] [[plan|b]]", "ops/p", "dev/q", nil); got != "[[/dev/plan|a]] b" {
		t.Errorf("ops/p → dev/q: %q", got)
	}
	// To or from no one's page (FromPage refuses it), or a page moved to
	// a rel no space's (no link can name it): nothing is rebased.
	const text = "[[plan|a]] [b](plan.md) [c](/page/dev/plan)"
	for _, c := range []struct {
		from, to string
		moves    map[string]string
	}{
		{"dev/p", "spaces/dev/p", map[string]string{"dev/plan": "dev/new"}},
		{"spaces/dev/p", "ops/p", nil},
		{"dev/p", "dev/q", map[string]string{"dev/plan": "spaces/dev/plan"}},
	} {
		if got, _ := cn.RebaseLinks(text, c.from, c.to, c.moves); got != text {
			t.Errorf("%s → %s: %q", c.from, c.to, got)
		}
	}
}

// A bare wikilink is written from its words alone, the same whether or
// not its written name's page is there: no store is asked, so the form
// tells no reader of the new space what the old one holds (to ops, where
// not all see dev, its label alone either way).
func TestMoveLinksSpaceStoresAskNoStore(t *testing.T) {
	t.Parallel()
	const text = "[[Meeting Notes|b]] [[Other Notes|c]]"
	const want = "b c"
	for _, pages := range []map[string]string{nil, {"dev/Meeting Notes": "# Meeting Notes\n"}} {
		if got, _ := moveLinksSplit(t, pages).RebaseLinks(text, "dev/notes/p", "ops/p", nil); got != want {
			t.Errorf("pages %v: %q, want %q", pages, got, want)
		}
	}
}

// A relative href that climbs out of its space from where its page was
// (refused) climbs out by as much from where it is now: one "../" more
// per folder deeper, so it names no page its writer didn't. From a
// shallower folder it climbs out as written.
func TestMoveLinksSpaceStoresRefusedHrefStaysRefused(t *testing.T) {
	t.Parallel()
	cn := moveLinksSplit(t, nil)
	const text = "[m](../../x.md) [n](../../x)"
	for _, c := range []struct{ to, want string }{
		{"dev/a/b/c/p", "[m](../../../../x.md) [n](../../../../x)"},
		{"ops/a/b/c/p", "[m](../../../../x.md) [n](../../../../x)"},
		{"ops/p", text},
		{"dev/notes/q", text},
	} {
		if got, _ := cn.RebaseLinks(text, "dev/notes/p", c.to, nil); got != c.want {
			t.Errorf("dev/notes/p → %s: %q, want %q", c.to, got, c.want)
		}
	}
}

// A note appended to a page under SpaceStores has its links rebased from
// the note's space (its writer's home) to the page's (noteLinksFiled):
// a bare wikilink is its words where not every reader of the page sees
// the home, listed; a "/"-led one stays.
func TestMoveLinksNoteFiledRebasesFromItsSpace(t *testing.T) {
	t.Parallel()
	cn := moveLinksSplit(t, nil)
	const note = "~/alice/home/2026-01-02_10-00-00_idea"
	got, plain := cn.noteLinksFiled(access.AsUser("alice"), note, "dev/x", "## Idea\n\n[[plan|a]] [[/dev/y|b]] `[[plan]]`\n")
	if want := "## Idea\n\na [[/dev/y|b]] `[[plan]]`\n"; got != want || len(plain) != 1 || plain[0] != "[[plan|a]]" {
		t.Errorf("got %q %q, want %q", got, plain, want)
	}
}

// A task embed ([[tasks: …]], [[task:…]], in any case) is no page's link:
// a page moved to another space, one of a folder's, and a note filed into
// another space's page keep it as written, so no "/dev/tasks: …" names
// the space it left on a page others read (what its lists become is the
// kinds' rewrite's, movedText's and AppendAsked's).
func TestMoveLinksSpaceStoresLeaveTaskEmbeds(t *testing.T) {
	t.Parallel()
	cn := moveLinksSplit(t, nil)
	const embeds = "[[tasks: list=todo]] [[Tasks: list=Board view=open]] [[task:abcd1234]] [[tasks: list=main/todo|x]]"
	for _, c := range []struct {
		from, to string
		moves    map[string]string
	}{
		{"dev/plan", "main/out", nil},
		{"dev/notes/a", "ops/notes/a", map[string]string{"dev/notes/a": "ops/notes/a", "dev/notes/b": "ops/notes/b"}},
		{"~/alice/home/mine", "main/mine", nil},
	} {
		if got, _ := cn.RebaseLinks(embeds+" [[plan|p]]", c.from, c.to, c.moves); got != embeds+" p" { // none of the new readers sees the old space
			t.Errorf("%s → %s: %q", c.from, c.to, got)
		}
	}
	const note = "~/alice/home/2026-01-02_10-00-00_idea"
	if got, _ := cn.noteLinksFiled(access.AsUser("alice"), note, "main/pantry", "## Jam\n\n"+embeds+"\n"); got != "## Jam\n\n"+embeds+"\n" {
		t.Errorf("a note filed: %q", got)
	}
}
