package reformat

// The format's rewrite of a page's links (design-6c section 3, 6c2a):
// each link still opens the page it opened, read under the old layout
// from the page's old place and under the new from its new one.

import (
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/mdtext"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
)

// reformatLinksRels: the old head's files the links tests resolve
// against: pages of main, dev, alice's personal and private spaces, and
// an orphan's (carol is no user).
var reformatLinksRels = []string{
	"idea.md", "Meeting Notes.md", "projects/plan.md",
	"spaces/dev/idea.md", "spaces/dev/Big Idea.md", "spaces/dev/notes/a.md",
	"spaces/~/alice/todo.md", "spaces/~/alice/journal/day.md",
	"spaces/~/carol/x.md",
}

// reformatLinksPlan: the plan of reformatPlanWiki over reformatLinksRels.
func reformatLinksPlan(t *testing.T) *Plan {
	return reformatPlanOf(t, reformatPlanWiki(t), reformatLinksRels, nil)
}

// reformatLinksFound: every link of text as WalkFormatLinks finds it:
// a wikilink whole, a markdown link by its href.
func reformatLinksFound(text string) (wikilinks, hrefs []string) {
	pages.WalkFormatLinks(text, func(m string) string {
		wikilinks = append(wikilinks, m)
		return m
	}, func(h string) (string, bool) {
		hrefs = append(hrefs, h)
		return "", false
	}, func(string) {})
	return wikilinks, hrefs
}

// The property of settled 1 over every link form: moved(resolve(OneStore,
// old)) == resolve(SpaceStores, new), from a page of each space; a link
// left is one whose old side resolves to nothing or to an orphan, and its
// text is as written.
func TestReformatLinksResolveToMoved(t *testing.T) {
	pl := reformatLinksPlan(t)
	newFiles := map[string]bool{}
	for _, rel := range reformatLinksRels {
		if n, ok := pl.Moved(rel); ok {
			newFiles[n] = true
		}
	}
	oldIsPage := func(rel string) bool { return slices.Contains(reformatLinksRels, rel+".md") }
	newIsPage := func(rel string) bool { return newFiles[rel+".md"] }
	wikilinks := []string{"idea", "Idea", " idea ", "Meeting Notes", "meeting notes", "/idea", "/Meeting Notes",
		"projects/plan", "Projects/Plan", "spaces/dev/idea", "/spaces/dev/idea", "Spaces/Dev/Idea", "spaces/dev/Big Idea",
		"spaces/dev/big idea", "spaces/dev/notes/a", "spaces/~/alice/todo", "spaces/~/Alice/todo",
		"spaces/~/alice/journal/day", "nothing yet", "dev/idea", "spaces/~/carol/x", "spaces/dev"}
	hrefs := []string{"/page/idea", "/page/spaces/dev/idea", "/page/Spaces/Dev/idea", "/page/spaces/~/alice/todo",
		"idea", "idea.md", "./idea.md", "../idea", "../idea.md", "../../idea.md", "../../../idea", "../../../../projects/plan.md",
		"notes/a.md", "a", "../notes/a", "../../~/alice/todo.md", "../journal/day", "../../gone/x.md", "../../~/carol/x", "/page/spaces/~/carol/x"}
	var texts []string
	for _, w := range wikilinks {
		texts = append(texts, "[["+w+"]]", "[["+w+"#Top|words]]")
	}
	for _, h := range hrefs {
		texts = append(texts, "[w]("+h+")", "[w]("+h+"#Top \"T\")")
	}
	sources := []string{"idea.md", "projects/plan.md", "spaces/dev/idea.md", "spaces/dev/notes/a.md",
		"spaces/~/alice/todo.md", "spaces/~/alice/journal/day.md"}
	for _, src := range sources {
		newSrc, _ := pl.Moved(src)
		from, _ := place.FromPage(place.OneStore, src)
		to, ok := place.FromPage(place.SpaceStores, newSrc)
		if !ok {
			t.Fatalf("no From for %q", newSrc)
		}
		for _, text := range texts {
			out, report := Text(pl, src, text)
			oldW, oldH := reformatLinksFound(text)
			newW, newH := reformatLinksFound(out)
			if len(oldW) != len(newW) || len(oldH) != len(newH) || len(oldW)+len(oldH) != 1 {
				t.Fatalf("%s: %q became %q: links %q %q, now %q %q", src, text, out, oldW, oldH, newW, newH)
			}
			var oldRel, newRel string
			var oldOK, newOK bool
			if len(oldW) == 1 {
				oldRel, oldOK = place.ResolveLink(from, strings.TrimSpace(mdtext.ParseWikilink(oldW[0]).Page), oldIsPage)
				newRel, newOK = place.ResolveLink(to, strings.TrimSpace(mdtext.ParseWikilink(newW[0]).Page), newIsPage)
			} else {
				oldRel, _, oldOK = place.ResolveHref(from, oldH[0])
				newRel, _, newOK = place.ResolveHref(to, newH[0])
			}
			moved, laid := pl.Moved(oldRel)
			there := oldIsPage(oldRel)
			switch {
			case len(report.Left) > 0:
				if out != text || len(report.Left) != 1 || oldOK && laid && there {
					t.Errorf("%s: %q left as %q, reported %q, though it resolves to %q, laid out as %q", src, text, out, report.Left, oldRel, moved)
				}
			case !oldOK || !laid || !there:
				t.Errorf("%s: %q (to %q, an orphan's, none or no page) became %q, not reported", src, text, oldRel, out)
			case !newOK || newRel != moved:
				t.Errorf("%s: %q opened %q, laid out as %q; written %q it opens %q (%v)", src, text, oldRel, moved, out, newRel, newOK)
			case (out != text) != (report.Rewritten == 1):
				t.Errorf("%s: %q became %q, but says %d rewritten", src, text, out, report.Rewritten)
			}
		}
	}
}

// What is written where Text rewrites: a link inside its space bare or
// relative, another space's from the top, a written name the old head
// has kept as written, and a link that already opens its page as it is.
func TestReformatLinksWrittenForTheirSpace(t *testing.T) {
	pl := reformatLinksPlan(t)
	for _, c := range []struct{ src, text, want string }{
		{"spaces/dev/idea.md", "[[spaces/dev/Big Idea]] [[Meeting Notes]] [[meeting notes|M]] [[idea]]",
			"[[Big Idea]] [[/main/Meeting Notes]] [[meeting notes|M]] [[/main/idea]]"},
		{"idea.md", "[[Meeting Notes]] [[/idea]] [[spaces/~/alice/journal/day#d]] | [[spaces/dev/idea\\|Dev]] |",
			"[[Meeting Notes]] [[/main/idea]] [[/~/alice/journal/day#d]] | [[/dev/idea\\|Dev]] |"},
		{"spaces/dev/notes/a.md", "[a](../idea.md) [b](/page/spaces/dev/idea) [c](/page/idea#x) [d](a)",
			"[a](../idea.md) [b](/page/dev/idea) [c](/page/main/idea#x) [d](a)"},
		{"spaces/~/alice/todo.md", "[[spaces/~/alice/todo]] [t](journal/day.md)",
			"[[todo]] [t](/page/~/alice/journal/day)"},
	} {
		if got, _ := Text(pl, c.src, c.text); got != c.want {
			t.Errorf("%s: %q\n got %q\nwant %q", c.src, c.text, got, c.want)
		}
	}
}

// Code, an escaped link (6c0 review L4: the render shows it as words),
// task embeds, anchors alone, external links, files and Zonewiki's own
// pages stay as written and are not reported, from a page of another
// space than main, where a page link would be rewritten.
func TestReformatLinksInCodeUntouched(t *testing.T) {
	pl := reformatLinksPlan(t)
	text := "`[[idea]]` `[a](/page/idea)`\n```\n[[idea]] [b](/page/idea)\n```\n" +
		"\\[[idea]] [[task:abcd1234]] [[Tasks: list=inbox]] [[#Top]] [[ ]]\n" +
		"[d](https://example.com/idea) [e](#top) [f](pic.png) [g](/page/_tasks) [h](/uploads/dev/x.png) [i](notes/)\n" +
		"\\[c](/page/idea)\n\n[b\\](spaces/dev/idea)\n\n\\[a](spaces/dev/idea)\n"
	out, report := Text(pl, "spaces/dev/idea.md", text)
	if out != text || report.Rewritten != 0 || report.Left != nil {
		t.Errorf("got %q, %+v; want it as written, nothing reported", out, report)
	}
	if out, _ := Text(pl, "spaces/dev/idea.md", "\\[[idea]] [[/idea]]"); out != "\\[[idea]] [[/main/idea]]" {
		t.Errorf("an escaped link beside a link: %q", out)
	}
}

// A link to an orphan, one that resolves to nothing and one the new
// layout can't write are left as written and named in the report, each
// once a time it is written; the rest of the text is rewritten.
func TestReformatLinksLeftReported(t *testing.T) {
	pl := reformatLinksPlan(t)
	text := "[[spaces/~/carol/x]] [o](/page/spaces/~/carol/x) [[!!!]] [p](a%2E) [[spaces/~/carol/x]] [[/idea]]"
	out, report := Text(pl, "idea.md", text)
	want := "[[spaces/~/carol/x]] [o](/page/spaces/~/carol/x) [[!!!]] [p](a%2E) [[spaces/~/carol/x]] [[/main/idea]]"
	if out != want {
		t.Errorf("got %q\nwant %q", out, want)
	}
	if left := []string{"[[spaces/~/carol/x]]", "[[!!!]]", "[[spaces/~/carol/x]]", "/page/spaces/~/carol/x", "a%2E"}; !slices.Equal(report.Left, left) || report.Rewritten != 1 {
		t.Errorf("reported %+v, want left %q and 1 rewritten", report, left)
	}
	if out, report := Text(pl, "spaces/~/carol/x.md", "[[idea]]"); out != "[[idea]]" || report.Left != nil || report.Rewritten != 0 {
		t.Errorf("an orphan's own text: %q, %+v; want it as it is, never laid out", out, report)
	}
}

// A relative link that climbs above its space's top, which the new
// layout would refuse, opens what it opened from the top: "/page/<key>/…".
func TestReformatLinkAboveSpaceTopAbsolute(t *testing.T) {
	pl := reformatLinksPlan(t)
	for _, c := range []struct{ src, href, want string }{
		{"spaces/dev/notes/a.md", "../../../idea.md", "/page/main/idea"},
		{"spaces/dev/notes/a.md", "../../../../../projects/plan", "/page/main/projects/plan"},
		{"spaces/dev/idea.md", "../~/alice/todo.md", "/page/~/alice/home/todo"},
		{"spaces/~/alice/journal/day.md", "../todo", "/page/~/alice/home/todo"},
		{"spaces/~/alice/todo.md", "../../dev/idea.md", "/page/dev/idea"},
	} {
		out, report := Text(pl, c.src, "[w]("+c.href+")")
		if want := "[w](" + c.want + ")"; out != want || report.Rewritten != 1 {
			t.Errorf("%s: %q became %q (%+v), want %q", c.src, c.href, out, report, want)
		}
		newSrc, _ := pl.Moved(c.src)
		to, _ := place.FromPage(place.SpaceStores, newSrc)
		if !place.RefusesHref(to, c.href) {
			t.Errorf("%s: %q isn't refused under the new layout: not a case of climbing out", c.src, c.href)
		}
	}
}

// A link to a private space's bare folder path names a page there, as
// the old wiki opens it (/page/<slug> with no file opens its editor),
// which the old head hasn't: left and reported (review 1, I1). A link to the
// folder itself ("/page/<folder>/") is laid out as a folder (6c4a's
// watched folders alike): a space's own folder is its top; one the new
// layout refuses from the page (another space's), or that holds another
// space's folder (a user's, holding their private spaces), is left and
// reported.
func TestReformatLinkToPrivateSpaceFolder(t *testing.T) {
	pl := reformatLinksPlan(t)
	for _, c := range []struct {
		src, text, want string
		left            []string
	}{
		{"idea.md", "[[spaces/~/alice/journal]] [j](/page/spaces/~/alice/journal)",
			"[[spaces/~/alice/journal]] [j](/page/spaces/~/alice/journal)", []string{"[[spaces/~/alice/journal]]", "/page/spaces/~/alice/journal"}},
		{"spaces/~/alice/journal/day.md", "[f](/page/spaces/~/alice/journal/) [g](/page/Spaces/~/Alice/journal/x/) [h](../)",
			"[f](/page/~/alice/journal/) [g](/page/Spaces/~/Alice/journal/x/) [h](../)", []string{"/page/Spaces/~/Alice/journal/x/", "../"}},
		{"idea.md", "[a](spaces/dev/) [p](projects/)", "[a](spaces/dev/) [p](projects/)", []string{"spaces/dev/"}},
		{"spaces/~/alice/todo.md", "[j](journal/)", "[j](journal/)", []string{"journal/"}},
		{"spaces/dev/notes/a.md", "[u](../) [v](../notes/)", "[u](../) [v](../notes/)", nil},
		{"spaces/dev/idea.md", "[d](/page/spaces/dev/) [m](/page/projects/) [t](/page/_tasks/)",
			"[d](/page/dev/) [m](/page/projects/) [t](/page/_tasks/)", []string{"/page/projects/"}},
		{"spaces/~/alice/todo.md", "[f](/page/spaces/~/alice/journal/) [a](/page/spaces/~/alice/) [o](/page/spaces/~/carol/) [s](/page/spaces/)",
			"[f](/page/spaces/~/alice/journal/) [a](/page/spaces/~/alice/) [o](/page/spaces/~/carol/) [s](/page/spaces/)",
			[]string{"/page/spaces/~/alice/journal/", "/page/spaces/~/alice/", "/page/spaces/~/carol/", "/page/spaces/"}},
		{"idea.md", "[m](/page/projects/)", "[m](/page/main/projects/)", nil},
	} {
		out, report := Text(pl, c.src, c.text)
		if out != c.want || !slices.Equal(report.Left, c.left) {
			t.Errorf("%s: %q\n got %q, left %q\nwant %q, left %q", c.src, c.text, out, report.Left, c.want, c.left)
		}
	}
}

// Every link the render takes is walked (review 1): a reference
// definition, raw HTML, a destination in "<…>", the site's own address
// (scheme and host in any case, in a markdown link, an autolink or bare;
// written by that address as written; another site's as written), an even run of
// backslashes before a wikilink; a link to a page the old head hasn't is
// left and reported, an escaped wikilink as written.
func TestReformatLinksEveryFormWalked(t *testing.T) {
	s := reformatPlanWiki(t)
	s.BaseURL = "https://wiki.example.org"
	pl := reformatPlanOf(t, s, reformatLinksRels, nil)
	text := "[x][r]\n\n[r]: /page/spaces/dev/idea\n[q]: spaces/dev/idea.md \"T\"\n" +
		"<a href=\"/page/spaces/dev/idea#h\">i</a> [a](<spaces/dev/Big Idea>) " +
		"[s](https://wiki.example.org/page/spaces/dev/idea) [S](HTTPS://Wiki.Example.org/page/spaces/dev/idea) " +
		"<https://wiki.example.org/page/spaces/dev/idea> https://wiki.example.org/page/spaces/dev/idea. [o](https://other.example.org/page/spaces/dev/idea) " +
		"\\\\[[spaces/dev/idea]] \\[[spaces/dev/idea]] [[nothing yet]] [n](spaces/dev/none)"
	want := "[x][r]\n\n[r]: /page/dev/idea\n[q]: /page/dev/idea \"T\"\n" +
		"<a href=\"/page/dev/idea#h\">i</a> [a](</page/dev/Big Idea>) " +
		"[s](https://wiki.example.org/page/dev/idea) [S](HTTPS://Wiki.Example.org/page/dev/idea) " +
		"<https://wiki.example.org/page/dev/idea> https://wiki.example.org/page/dev/idea. [o](https://other.example.org/page/spaces/dev/idea) " +
		"\\\\[[/dev/idea]] \\[[spaces/dev/idea]] [[nothing yet]] [n](spaces/dev/none)"
	out, report := Text(pl, "idea.md", text)
	if out != want {
		t.Errorf("got  %q\nwant %q", out, want)
	}
	if left := []string{"[[nothing yet]]", "spaces/dev/none"}; !slices.Equal(report.Left, left) || report.Rewritten != 9 {
		t.Errorf("reported %+v, want left %q, 9 rewritten", report, left)
	}
}

// A raw-HTML link to a page whose name has a space is rewritten with
// the space percent-encoded, written plainly or as a reference (review
// 2, N1, N2); one the attribute can't take (a "," in a srcset) is left
// as written, reported and not counted as rewritten.
func TestReformatLinksAttrSpacesEncoded(t *testing.T) {
	pl := reformatPlanOf(t, reformatPlanWiki(t), append(slices.Clone(reformatLinksRels), "spaces/dev/a,b.md"), nil)
	text := "<a href=\"/page/spaces/dev/Big Idea\">b</a> <a href=\"/page/spaces/dev/Big&#32;Idea#h\">c</a> <img srcset=\"/page/spaces/dev/a,b 2x\">"
	want := "<a href=\"/page/dev/Big%20Idea\">b</a> <a href=\"/page/dev/Big%20Idea#h\">c</a> <img srcset=\"/page/spaces/dev/a,b 2x\">"
	out, report := Text(pl, "idea.md", text)
	if out != want || report.Rewritten != 2 || !slices.Equal(report.Left, []string{"/page/spaces/dev/a,b"}) {
		t.Errorf("got %q, %+v\nwant %q, 2 rewritten, a,b left", out, report, want)
	}
}

// A link's path is read percent-decoded, as the browser opens it, so a
// page whose name has a space, written %20, resolves (review 2, I); the
// rewritten link keeps that encoding, one that still opens it stays.
func TestReformatLinksPercentDecoded(t *testing.T) {
	pl := reformatLinksPlan(t)
	for _, c := range []struct{ src, text, want string }{
		{"idea.md", "[a](spaces/dev/Big%20Idea) [b](/page/spaces/dev/Big%20Idea#x) [c](spaces/dev/Big%20Idea.md)",
			"[a](/page/dev/Big%20Idea) [b](/page/dev/Big%20Idea#x) [c](/page/dev/Big%20Idea)"},
		{"idea.md", "[m](Meeting%20notes) [p](spaces/dev/no%20page) [q](spaces/dev/Big%2FIdea)", ""},
		{"spaces/dev/notes/a.md", "[d](../Big%20Idea) [e](/page/spaces/dev/Big%20idea)", "[d](../Big%20Idea) [e](/page/spaces/dev/Big%20idea)"},
	} {
		if c.want == "" {
			c.want = c.text
		}
		out, report := Text(pl, c.src, c.text)
		if out != c.want {
			t.Errorf("%s: %q\n got %q (%+v)\nwant %q", c.src, c.text, out, report, c.want)
		}
	}
}

// A link to Zonewiki's own folders and views is no page's: it stays as
// written and is not reported. Under a base-url with a path, a link is
// by the site's address only where its path starts with that path.
func TestReformatLinksOwnViewsAndBasePath(t *testing.T) {
	s := reformatPlanWiki(t)
	s.BaseURL = "https://wiki.example.org/zone"
	pl := reformatPlanOf(t, s, reformatLinksRels, nil)
	text := "[t](_tasks) [s](HTTPS://WIKI.example.org/zone/page/spaces/dev/idea) [o](https://wiki.example.org/zonx/page/spaces/dev/idea)"
	want := "[t](_tasks) [s](HTTPS://WIKI.example.org/zone/page/dev/idea) [o](https://wiki.example.org/zonx/page/spaces/dev/idea)"
	out, report := Text(pl, "idea.md", text)
	if out != want || report.Rewritten != 1 || len(report.Left) != 0 {
		t.Errorf("got %q, %+v\nwant %q, 1 rewritten, none left", out, report, want)
	}
}
