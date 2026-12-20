package pages

// The text walks split from a move's (design-6c, piece 6c0): WalkLinks
// and WalkUploads, called by rebaseLinks and TakenText with the same side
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
		if href, ok := pg.rebasedHref(s, from, to, source, newSource, m.href, moves); ok {
			return m.prefix + href + m.rest
		}
		return text[m.start:m.end]
	})
	return mdtext.UnmaskCode(text, stash)
}

// textWalksTakenBefore: TakenText as it was before its edit list was
// split out (WalkUploads).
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
	for _, r := range UploadRefs(masked, plan.host, there) {
		if name, ok := plan.names[oldSlug][r.Folder+"/"+r.File]; ok {
			u := pagefiles.UploadURL(to, name)
			if r.Addr {
				u = pagefiles.UploadAddressURL(to, name)
			}
			edits = append(edits, edit{r.start, r.end, r.Site + u + r.Keep})
		}
	}
	for _, r := range relativeUploadRefs(masked, there) {
		name, ok := pagefiles.ResolveUploadIn(plan.layout, from, oldSlug, r.Link)
		if !ok {
			continue
		}
		href, ok := movedUploadHref(plan.layout, plan.names[oldSlug], newSlug, from, to, seen, name, r.Link)
		if ok && href == r.Link {
			continue
		}
		if ok && r.HTML {
			href, ok = attrHref(href, r.Srcset)
		}
		if !ok {
			return "", fmt.Errorf("the link %q on %s to an upload can't be written for %s", r.Link, oldSlug, newSlug)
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
				if got := cn.rebaseLinks(s, text.String(), source, newSource, moves); got != want {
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

// TakenText through WalkUploads writes what its edit list wrote before,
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
