package pages

// The text walks split from a move's (design-6c, piece 6c0): WalkLinks
// and walkUploads, called by rebaseLinks and TakenText with the same side
// to read and to write, write what those wrote before the split, byte for
// byte (textWalksRebaseBefore and textWalksTakenBefore: their bodies as
// they were, frozen here).

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// textWalksRebaseBefore: rebaseLinks as it was before its walk was split
// out (WalkLinks).
func textWalksRebaseBefore(pg *Pages, s *people.Settings, text, source, newSource string, moves map[string]string) string {
	from, to := pg.LinksFrom(source), pg.LinksFrom(newSource)
	readers := pg.PlaceOf(newSource)
	text, stash := mdtext.MaskCode(text)
	text = mdtext.WikilinkRE.ReplaceAllStringFunc(text, func(m string) string {
		l := mdtext.ParseWikilink(m)
		page := strings.TrimSpace(l.Page)
		rel, ok := rebasedRel(from, to, page, moves)
		if !ok {
			return m
		}
		written := page
		if to.Layout() == place.OneStore {
			written = strings.TrimPrefix(page, "/")
		}
		link := place.LinkFor(to, written, rel)
		if link == "" {
			return m
		}
		l.Page = rel
		l = pg.keepWords(s, l, m, readers)
		l.Page = link
		return l.String()
	})
	text = replaceMdLinks(text, func(m mdLinkMatch) string {
		if href, ok, _ := pg.rebasedHref(s, from, to, source, newSource, m.href, moves); ok {
			return m.prefix + href + m.rest
		}
		return text[m.start:m.end]
	})
	return mdtext.UnmaskCode(text, stash)
}

// textWalksTakenBefore: TakenText as it was before its edit list was
// split out (walkUploads).
func textWalksTakenBefore(plan UploadPlan, oldSlug, newSlug string, from, to place.Place, seen bool, text string) (string, error) {
	masked, stash := mdtext.MaskCode(text)
	type edit struct {
		start, end int
		with       string
	}
	var edits []edit
	there := plan.takes(oldSlug, from)
	if !takesUploads(plan.layout, from, to) && plan.there != nil {
		there = plan.there(oldSlug, from)
	}
	for _, r := range uploadRefs(masked, plan.host, there) {
		if name, ok := plan.names[oldSlug][r.Folder+"/"+r.File]; ok {
			u := pagefiles.UploadURL(to, name)
			if r.Addr {
				u = pagefiles.UploadAddressURL(to, name)
			}
			edits = append(edits, edit{r.start, r.end, r.Site + u + r.Keep})
		}
	}
	for _, r := range relativeUploadRefs(masked, there.exists) {
		name, ok := pagefiles.ResolveUploadIn(plan.layout, from, oldSlug, r.link)
		if !ok {
			continue
		}
		href, ok := movedUploadHref(plan.layout, plan.names[oldSlug], newSlug, from, to, seen, name, r.link)
		if ok && href == r.link {
			continue
		}
		if ok && r.html {
			href, ok = AttrHref(href, r.srcset)
		}
		if !ok {
			return "", fmt.Errorf("the link %q on %s to an upload can't be written for %s", r.link, oldSlug, newSlug)
		}
		edits = append(edits, edit{r.start, r.end, href})
	}
	slices.SortStableFunc(edits, func(a, b edit) int { return a.start - b.start })
	var b strings.Builder
	at := 0
	for _, e := range edits {
		if e.start < at {
			return "", fmt.Errorf("two links to uploads overlap on %s", oldSlug)
		}
		b.WriteString(masked[at:e.start])
		b.WriteString(e.with)
		at = e.end
	}
	b.WriteString(masked[at:])
	return mdtext.UnmaskCode(b.String(), stash), nil
}

// textWalksTableForms: every link, href and written name of
// place/testdata/links.json (place/links_test.go's table), and every page
// its rows are written from.
func textWalksTableForms(t *testing.T) (links, sources []string) {
	t.Helper()
	data, err := os.ReadFile("../place/testdata/links.json")
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		From struct {
			Page *string `json:"page"`
		} `json:"from"`
		Link, Href, Written string
	}
	var table map[string]json.RawMessage
	if err := json.Unmarshal(data, &table); err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{"links", "hrefs", "linkFor", "hrefFor", "refuses"} {
		var rows []row
		if err := json.Unmarshal(table[section], &rows); err != nil {
			t.Fatal(section, err)
		}
		for _, r := range rows {
			for _, l := range []string{r.Link, r.Href, r.Written} {
				if l != "" && !slices.Contains(links, l) {
					links = append(links, l)
				}
			}
			if r.From.Page != nil && !slices.Contains(sources, *r.From.Page) {
				sources = append(sources, *r.From.Page)
			}
		}
	}
	if len(links) < 50 || len(sources) < 3 {
		t.Fatalf("the table's forms: %d links, %d sources", len(links), len(sources))
	}
	return links, sources
}

// Every link form of place's table, as a wikilink (bare, with words, with
// an anchor) and as a markdown link (with an anchor and a title), in code
// too, rebased under OneStore from every page the table writes from to
// where pages move (deeper, to the top, into a space, beside it), with
// and without its target moved: WalkLinks writes what the walk before it
// wrote, byte for byte.
func TestWalkLinksOneStoreBothSidesSameAsRebase(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	if cn.Layout() != place.OneStore {
		t.Skip("OneStore's walk")
	}
	links, sources := textWalksTableForms(t)
	var text strings.Builder
	text.WriteString(moveLinksText)
	for _, l := range links {
		fmt.Fprintf(&text, "[[%s]] [[%s|w]] [[%s#h]] [t](%s) [t](%s#h \"T\") ![i](%s) `[[%s]]` `[c](%s)`\n", l, l, l, l, l, l, l, l)
	}
	sources = append(sources, "notes/p", "p", "spaces/dev/notes/p", "spaces/~/alice/x")
	s := cn.Settings()
	changed := 0
	for _, source := range sources {
		for _, newSource := range []string{source, "arch/deep/p", "top", "spaces/dev/q", "spaces/~/alice/deep/p", source + "-2"} {
			for _, moves := range []map[string]string{nil, {source: newSource, "idea": "ideas/new", "dev/idea": "spaces/ops/idea", "spaces/dev/idea": "x/y"}} {
				want := textWalksRebaseBefore(cn, s, text.String(), source, newSource, moves)
				if got, _ := cn.rebaseLinks(s, text.String(), source, newSource, moves); got != want {
					t.Errorf("%s → %s (moves %v):\n got %q\nwant %q", source, newSource, moves, got, want)
				}
				if want != text.String() {
					changed++
				}
			}
		}
	}
	if changed == 0 {
		t.Error("no rebase changed a link: the table proves nothing")
	}
}

// TakenText through walkUploads writes what its edit list wrote before,
// byte for byte, for every form of link to an upload, absolute (to a file
// taken along or not, the wiki's address before it, another site's) and
// relative (markdown, references, raw HTML, srcset, escapes, above the
// space), moved within a space, into one and out to the main space; an
// overlap and a link it can't write fail as before.
func TestTakenTextEditsSameAsBefore(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	cn.Settings().BaseURL = "https://wiki.example.org"
	for _, f := range []string{"a.png", "b.png", "doc.pdf", "My Deck.pdf"} {
		movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, f), []byte(f))
		movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), f), []byte("dev "+f))
	}
	texts := []string{
		"![a](/_assets/a.png) ![a](/_assets/a.png \"t\") [a](</_assets/a.png>) <img src=\"/_assets/a.png\"> <a href='/_assets/a.png'>a</a>\n",
		"[x]: /_assets/a.png\n\n[x]\n| h |\n|---|\n| ![a](/_assets/a.png) |\n<img src=/_assets/a.png>\n",
		"[p](/_assets/doc.pdf#page=2) [v](/_assets/a.png?v=2) [Deck](</_assets/My Deck.pdf>) [Deck](/_assets/My Deck.pdf) [Deck](/_assets/My%20Deck.pdf)\n",
		"<img srcset=\"/_assets/a.png 1x,/_assets/b.png 2x\"> [w](https://wiki.example.org/_assets/a.png) [r](https://example.com/go?to=/_assets/a.png)\n",
		"[o](https://example.com/_assets/a.png) `/_assets/a.png` [u](/uploads/main/doc.pdf?v=2#page=3) [u](https://wiki.example.org/uploads/main/a.png)\n",
		"[u](https://example.com/uploads/main/a.png) [u](/uploads/dev/a.png) ![d](/spaces/dev/_assets/a.png) [n](/_assets/none.png)\n",
		"[d](_assets/doc.pdf) ![i](./_assets/a.png \"t\") [q](_assets/b.png?v=1#f) [s](<_assets/My Deck.pdf>) [w](\n  _assets/a.png)\n\n[r]: _assets/b.png\n\n",
		"<img src=\"_assets/a.png\" srcset=\"_assets/a.png 1x, _assets/b.png 2x\"> <video poster=_assets/a.png></video> <a href='_assets/&#97;.png'>a</a>\n",
		"[e](\\_assets/a.png) [n](&#95;assets/a.png) [up](../_assets/a.png) [far](sub/_assets/a.png) `_assets/a.png` [m](_assets/missing.png)\n",
		"<a href=_assets/a.png?](_assets/b.png)>a</a>\n",
		"<a href=\"_assets/My Deck.pdf\">d</a> ![s](_assets/My Deck.pdf)\n",
	}
	changed, refused := 0, 0
	for _, mv := range [][2]string{
		{"x", layouttest.Space("dev", "x")}, {"x", "deep/er/x"}, {layouttest.Space("dev", "x"), "x"},
		{layouttest.Space("dev", "x"), layouttest.Space("dev", "deep/x")}, {layouttest.Space("dev", "x"), layouttest.Own("alice") + "/x"},
	} {
		for _, text := range texts {
			movesPutFile(t, cn, mv[0]+".md", []byte(text))
			plan, err := cn.PlanUploads(map[string]string{mv[0]: mv[1]})
			if err != nil {
				t.Fatal(err)
			}
			from, to := cn.PlaceOf(mv[0]), cn.PlaceOf(mv[1])
			for _, seen := range []bool{true, false} {
				want, wantErr := textWalksTakenBefore(plan, mv[0], mv[1], from, to, seen, text)
				got, err := TakenText(plan, mv[0], mv[1], from, to, seen, text)
				if got != want || fmt.Sprint(err) != fmt.Sprint(wantErr) {
					t.Errorf("%s → %s (seen %v) %q:\n got %q, %v\nwant %q, %v", mv[0], mv[1], seen, text, got, err, want, wantErr)
				}
				if wantErr != nil {
					refused++
				} else if want != text {
					changed++
				}
			}
		}
	}
	if changed == 0 || refused == 0 {
		t.Errorf("the table proves little: %d texts changed, %d refused", changed, refused)
	}
}

// textWalksSpaceRel: a OneStore rel as SpaceStores names the same page
// (the test's own mapping; the format step's is moved, design-6c).
func textWalksSpaceRel(rel string) string {
	if inner, ok := strings.CutPrefix(rel, "spaces/"); ok {
		return inner
	}
	return "main/" + rel
}

// WalkLinks reads with the funcs' one side and writes with their other:
// links of a page in dev read under OneStore (from the wiki's top) are
// written under SpaceStores from the page's new rel (bare within dev,
// "/main/…" into the main space), each in its form, the words, anchors
// and titles kept; a link the funcs leave, an image and code stay.
func TestWalkLinksReadsOneSideWritesAnother(t *testing.T) {
	t.Parallel()
	oldRel, newRel := "spaces/dev/notes/p", "dev/notes/p"
	from, _ := place.FromPage(place.OneStore, oldRel)
	to, _ := place.FromPage(place.SpaceStores, newRel)
	link := func(m string) string {
		l := mdtext.ParseWikilink(m)
		cands := place.LinkCandidates(from, strings.TrimSpace(l.Page))
		if cands == nil {
			return m
		}
		rel := textWalksSpaceRel(cands[0])
		if l.Page = place.LinkFor(to, rel[strings.LastIndex(rel, "/")+1:], rel); l.Page == "" {
			return m
		}
		return l.String()
	}
	href := func(h string) (string, bool) {
		rel, form, ok := place.ResolveHref(from, h)
		if !ok {
			return "", false
		}
		out := place.HrefFor(to, textWalksSpaceRel(rel), form)
		return out, out != "" && out != h
	}
	text := "[[idea]] [[spaces/dev/plan|p]] [[spaces/dev/plan#h]] [[https://x]]\n" +
		"[a](../plan.md#h \"T\") [b](/page/idea) [c](/page/spaces/dev/plan) [d](https://example.com/x) ![i](../plan.md)\n" +
		"`[[idea]]` `[e](/page/idea)`\n"
	want := "[[/main/idea]] [[plan|p]] [[plan#h]] [[https://x]]\n" +
		"[a](../plan.md#h \"T\") [b](/page/main/idea) [c](/page/dev/plan) [d](https://example.com/x) ![i](../plan.md)\n" +
		"`[[idea]]` `[e](/page/idea)`\n"
	if got := WalkLinks(text, link, href); got != want {
		t.Errorf("read under OneStore, written under SpaceStores:\n got %q\nwant %q", got, want)
	}
}

// UploadRefs tells a link in raw HTML (in any attribute of a tag: one the
// render reads, a srcset's value, data-src, title) from a markdown one,
// and a srcset= written outside a tag is text, its quoted words one name, so that a caller of walkUploads
// escapes what it writes there (AttrHref), as TakenText does for
// relative ones.
func TestUploadRefsSayWhichAreInHTML(t *testing.T) {
	t.Parallel()
	text := "![m](/_assets/m.png) [x]: /_assets/r.png <img src=\"/_assets/h.png\" srcset=\"/_assets/s1.png 1x, /uploads/dev/s2.png 2x\">\n" +
		"<a href=/_assets/u.png>u</a> <video poster='/_assets/p.png'></video> <https://wiki.example.org/_assets/auto.png> `<img src=\"/_assets/c.png\">`\n" +
		"<IMG SRC='/_assets/up.png'> <img SrcSet='/_assets/q1.png 1x,/_assets/q2.png 2x'> <img srcset=/_assets/n1.png> <A HREF=/_assets/a.png>a</A>\n" +
		"<img data-src=\"/_assets/d.png\" title='/_assets/t.png'> words srcset=\"/_assets/w.png 1x\"\n"
	masked, _ := mdtext.MaskCode(text)
	var got []string
	for _, r := range UploadRefs(masked, "wiki.example.org", nil) {
		got = append(got, fmt.Sprintf("%s html=%v srcset=%v", r.File, r.HTML, r.Srcset))
	}
	want := []string{"m.png html=false srcset=false", "r.png html=false srcset=false", "h.png html=true srcset=false",
		"s1.png html=true srcset=true", "s2.png html=true srcset=true", "u.png html=true srcset=false",
		"p.png html=true srcset=false", "auto.png html=false srcset=false",
		"up.png html=true srcset=false", "q1.png html=true srcset=true", "q2.png html=true srcset=true",
		"n1.png html=true srcset=true", "a.png html=true srcset=false",
		"d.png html=true srcset=false", "t.png html=true srcset=false", "w.png 1x html=false srcset=false"}
	if !slices.Equal(got, want) {
		t.Errorf("the refs:\n got %q\nwant %q", got, want)
	}
	if esc, ok := AttrHref("../_assets/a&b.png?v=1,2", true); !ok || esc != "../_assets/a&amp;b.png" {
		t.Errorf("a srcset's link escaped: %q, %v", esc, ok)
	}
}

// WalkFormatLinks hands every link the render may take: wikilinks but
// one escaped by an odd run of backslashes, markdown destinations bare or
// in "<…>", reference definitions and raw-HTML link attributes (escaped
// for the attribute), each up to its ?query or #fragment; code stays.
func TestWalkFormatLinksHandEveryLink(t *testing.T) {
	t.Parallel()
	text := "\\[[a]] \\\\[[b]] [x](/page/c#h) [y](<d e> \"T\")\n[r]: /page/f?q\n<a href=\"/page/g\">g</a> `[[e]]` `[z](/page/z)`"
	link := func(m string) string { return "[[" + strings.ToUpper(m[2:len(m)-2]) + "]]" }
	var hrefs []string
	href := func(h string) (string, bool) { hrefs = append(hrefs, h); return strings.ToUpper(h), true }
	want := "\\[[a]] \\\\[[B]] [x](/PAGE/C#h) [y](<D E> \"T\")\n[r]: /PAGE/F?q\n<a href=\"/PAGE/G\">g</a> `[[e]]` `[z](/page/z)`"
	if got := WalkFormatLinks(text, link, href, func(string) {}); got != want {
		t.Errorf("WalkFormatLinks:\n got %q\nwant %q", got, want)
	}
	if w := []string{"/page/c", "d e", "/page/f", "/page/g"}; !slices.Equal(hrefs, w) {
		t.Errorf("handed %q, want %q", hrefs, w)
	}
}

// An escaped markdown link is no link (\[a](x), [b\](x): the render shows
// it as words): WalkFormatLinks doesn't hand its destination, nor
// rewrite it; an even run of backslashes escapes nothing.
func TestWalkFormatLinksLeaveEscapedMdLinks(t *testing.T) {
	t.Parallel()
	text := "\\[a](/page/a) [b\\](/page/b) \\\\[c](/page/c) [d \\[e](/page/d) \\![f](/page/f)"
	var hrefs []string
	href := func(h string) (string, bool) { hrefs = append(hrefs, h); return strings.ToUpper(h), true }
	want := "\\[a](/page/a) [b\\](/page/b) \\\\[c](/PAGE/C) [d \\[e](/PAGE/D) \\![f](/PAGE/F)"
	if got := WalkFormatLinks(text, func(m string) string { return m }, href, func(string) {}); got != want {
		t.Errorf("WalkFormatLinks:\n got %q\nwant %q", got, want)
	}
	if w := []string{"/page/c", "/page/d", "/page/f"}; !slices.Equal(hrefs, w) {
		t.Errorf("handed %q, want %q", hrefs, w)
	}
}

// WalkFormatLinks hands a "]:" only where it ends a reference
// definition's label at a line's start (up to 3 spaces, in a quote or a
// list item too) whose destination ends the line or opens a title, and a
// "](" only after a link's own "[": not a wikilink's, a footnote's ([^1]),
// words after a "[x]:" in a list or a "](" no "[" opens (review 2, N3).
func TestWalkFormatLinksOnlyRealLinks(t *testing.T) {
	t.Parallel()
	text := "[[idea]]: notes here\n[^1]: footnote text\n- [x]: done today\n- [y]: /page/y\n2) [z]: /page/z \"T\"\ntext ]( /page/a)\n[[idea]](/page/b) [^2](/page/c)\n\n" +
		"[r]: /page/r\n   [s]: /page/s\n> [t]: /page/t\n    [u]: /page/u\n[v\\]]: /page/v\nw [x]: /page/x\n"
	var hrefs []string
	href := func(h string) (string, bool) { hrefs = append(hrefs, h); return h, true }
	if got := WalkFormatLinks(text, func(m string) string { return m }, href, func(string) {}); got != text {
		t.Errorf("WalkFormatLinks changed it: %q", got)
	}
	if w := []string{"/page/y", "/page/z", "/page/r", "/page/s", "/page/t", "/page/v"}; !slices.Equal(hrefs, w) {
		t.Errorf("handed %q, want %q", hrefs, w)
	}
}

// WalkFormatLinks hands a markdown link's destination only where the link
// is closed as the render reads it, in its paragraph, a title in any of
// the three forms before the ")" or none: words that only begin as a link
// ("[docs](tan") are left, and a link around them is still one.
func TestWalkFormatLinksOnlyClosedLinks(t *testing.T) {
	t.Parallel()
	text := " or [docs](tan\n\n[a](one two) [b](two \"T) [c](three (a(b)) [d](<four>x) [e](five\n\n) [f [g](six](/page/f)\n\n" +
		"[h](/page/h \"T\") [i](/page/i 'T\\' )') [j](/page/j (T)) [k](</page/k> \"T\" )\n> [l](/page/l\n> \"T\n> U\")\n\n![m]( /page/m\n) [n](/page/n(o))"
	var hrefs []string
	href := func(h string) (string, bool) { hrefs = append(hrefs, h); return h, true }
	if got := WalkFormatLinks(text, func(m string) string { return m }, href, func(string) {}); got != text {
		t.Errorf("WalkFormatLinks changed it: %q", got)
	}
	if w := []string{"/page/f", "/page/h", "/page/i", "/page/j", "/page/k", "/page/l", "/page/m", "/page/n(o)"}; !slices.Equal(hrefs, w) {
		t.Errorf("handed %q, want %q", hrefs, w)
	}
}

// A link to an upload written with spaces in its name, which the render
// encodes and so takes for one, is handed whole to both of the format's
// walks, from the top and relative alike, a title after it or none; as an
// upload only where its file is there.
func TestFormatWalksTakeASpacedUploadWhole(t *testing.T) {
	t.Parallel()
	text := "[d](/spaces/dev/_assets/My Deck.pdf) [r](../_assets/My Deck.pdf) [v](/_assets/My Deck.pdf (v1)) [w](/_assets/my words)\n"
	var hrefs, files []string
	href := func(h string) (string, bool) { hrefs = append(hrefs, h); return h, true }
	if got := WalkFormatLinks(text, func(m string) string { return m }, href, func(string) {}); got != text {
		t.Errorf("WalkFormatLinks changed it: %q", got)
	}
	if w := []string{"/spaces/dev/_assets/My Deck.pdf", "../_assets/My Deck.pdf"}; !slices.Equal(hrefs, w) {
		t.Errorf("handed the links %q, want %q", hrefs, w)
	}
	there := func(target string) bool { return strings.HasSuffix(target, "/My Deck.pdf") }
	out, ok := WalkFormatUploads(text, "", there, func(u UploadRef) (string, bool) {
		if !u.Unlinked {
			files = append(files, u.Folder+"|"+u.File)
		}
		return "/uploads/x.pdf", !u.Unlinked
	})
	if w := []string{"spaces/dev|My Deck.pdf", "|My Deck.pdf"}; !slices.Equal(files, w) {
		t.Errorf("handed the uploads %q, want %q", files, w)
	}
	if w := "[d](/uploads/x.pdf) [r](../_assets/My Deck.pdf) [v](/uploads/x.pdf (v1)) [w](/_assets/my words)\n"; !ok || out != w {
		t.Errorf("WalkFormatUploads: %v %q, want %q", ok, out, w)
	}
}

// A raw-HTML link the move's walk leaves out (a space in the value) is
// handed to the format's walk all the same, decoded (review 2, N1).
func TestWalkFormatLinksHandRefusedAttrLinks(t *testing.T) {
	t.Parallel()
	text := "<a href=\"/page/spaces/dev/Big Idea\">b</a> <a href=\"/page/a&amp;b c#h\">c</a>"
	var hrefs []string
	href := func(h string) (string, bool) { hrefs = append(hrefs, h); return "/page/n", true }
	want := "<a href=\"/page/n\">b</a> <a href=\"/page/n#h\">c</a>"
	if got := WalkFormatLinks(text, func(m string) string { return m }, href, func(string) {}); got != want {
		t.Errorf("WalkFormatLinks:\n got %q\nwant %q", got, want)
	}
	if w := []string{"/page/spaces/dev/Big Idea", "/page/a&b c"}; !slices.Equal(hrefs, w) {
		t.Errorf("handed %q, want %q", hrefs, w)
	}
}

// In raw HTML, what href answers is written percent-encoded where it
// holds a byte the attribute's syntax refuses (a space); one AttrHref
// still can't write (a "," in a srcset) stays as written and goes to
// unwritten, as written (review 2, N2).
func TestWalkFormatLinksEncodeOrReportAttrHrefs(t *testing.T) {
	t.Parallel()
	text := "<a href=\"/page/a&#32;b?q=1\">a</a> <img srcset=\"/page/c 2x\"> [m](/page/m)"
	answers := map[string]string{"/page/a b": "/page/n b", "/page/c": "/page/c,d", "/page/m": "/page/n m"}
	href := func(h string) (string, bool) { return answers[h], true }
	var unwritten []string
	want := "<a href=\"/page/n%20b?q=1\">a</a> <img srcset=\"/page/c 2x\"> [m](/page/n m)"
	if got := WalkFormatLinks(text, func(m string) string { return m }, href, func(h string) { unwritten = append(unwritten, h) }); got != want {
		t.Errorf("WalkFormatLinks:\n got %q\nwant %q", got, want)
	}
	if w := []string{"/page/c"}; !slices.Equal(unwritten, w) {
		t.Errorf("unwritten %q, want %q", unwritten, w)
	}
}

// WalkFormatLinks hands an autolink's URL and a bare URL the render
// links, whole (review 2: a link by the site's own address); not one in
// a link's text, nor an escaped "<…>".
func TestWalkFormatLinksHandAutolinksAndBareURLs(t *testing.T) {
	t.Parallel()
	text := "<https://w.org/page/a> see https://w.org/page/b. (https://w.org/page/c) [https://w.org/page/d](/page/e) " +
		"x<https://w.org/page/f?q> \\<https://w.org/page/g> <mailto:x@w.org>"
	var hrefs []string
	href := func(h string) (string, bool) { hrefs = append(hrefs, h); return strings.ToUpper(h), true }
	want := "<HTTPS://W.ORG/PAGE/A> see HTTPS://W.ORG/PAGE/B. (HTTPS://W.ORG/PAGE/C) [https://w.org/page/d](/PAGE/E) " +
		"x<HTTPS://W.ORG/PAGE/F?q> \\<https://w.org/page/g> <MAILTO:X@W.ORG>"
	if got := WalkFormatLinks(text, func(m string) string { return m }, href, func(string) {}); got != want {
		t.Errorf("WalkFormatLinks:\n got %q\nwant %q", got, want)
	}
	if w := []string{"https://w.org/page/a", "https://w.org/page/b", "https://w.org/page/c", "/page/e", "https://w.org/page/f", "mailto:x@w.org"}; !slices.Equal(hrefs, w) {
		t.Errorf("handed %q, want %q", hrefs, w)
	}
}
