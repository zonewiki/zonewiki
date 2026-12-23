package reformat

// The old layout's links (oldlinks.go): the old wiki's own answers, as a
// table, and the converter from them to the new layout's.

import (
	_ "embed"
	"encoding/json"
	"slices"
	"testing"

	"zonewiki/internal/place"
)

//go:embed testdata/links.json
var oldLinksJSON []byte

// oldLinksRow: a row of testdata/links.json: a link or href in the page
// From (nil: the zero oldFrom) and what it named.
type oldLinksRow struct {
	From       *string
	Link, Href string
	Pages      []string
	Rel, Form  string
	OK         bool
}

func (r oldLinksRow) from() oldFrom {
	if r.From == nil {
		return oldFrom{}
	}
	return oldFromPage(*r.From)
}

// Every row of the table: a wikilink and a markdown link of the old layout
// name the page they named in the old wiki, written in the form read.
func TestOldLinksTable(t *testing.T) {
	t.Parallel()
	var table struct{ Links, Hrefs []oldLinksRow }
	if err := json.Unmarshal(oldLinksJSON, &table); err != nil || len(table.Links) == 0 || len(table.Hrefs) == 0 {
		t.Fatalf("the table: %v, %d links, %d hrefs", err, len(table.Links), len(table.Hrefs))
	}
	for _, r := range table.Links {
		isPage := func(rel string) bool { return slices.Contains(r.Pages, rel) }
		if rel, ok := r.from().resolveLink(r.Link, isPage); rel != r.Rel || ok != r.OK {
			t.Errorf("[[%s]] in %+v, pages %q: %q, %v; want %q, %v", r.Link, r.from(), r.Pages, rel, ok, r.Rel, r.OK)
		}
	}
	forms := map[string]place.HrefForm{"md": place.RelMd, "bare": place.RelBare, "abs": place.Abs}
	for _, r := range table.Hrefs {
		rel, form, ok := r.from().resolveHref(r.Href)
		want, known := forms[r.Form]
		if ok != r.OK || ok && (rel != r.Rel || !known || form != want) {
			t.Errorf("(%s) in %+v: %q, %v, %v; want %q, %s, %v", r.Href, r.from(), rel, form, ok, r.Rel, r.Form, r.OK)
		}
	}
}

// A text with no page (a task's, a setting's link) is read from the wiki's
// top.
func TestOldFromTopIsTheWikisTop(t *testing.T) {
	t.Parallel()
	if rel, _, ok := oldFromTop().resolveHref("../spaces/dev/x.md"); rel != "spaces/dev/x" || !ok {
		t.Errorf("%q, %v", rel, ok)
	}
	if got, page := oldFromTop(), oldFromPage("p"); got != page {
		t.Errorf("%+v, not a page's at the top (%+v)", got, page)
	}
}

// The converter: a link or href resolved
// under the old From, its rel moved, written under the new one; left as
// written where it doesn't resolve or moved has no place for it.
func TestConverterRewritesThroughMoved(t *testing.T) {
	t.Parallel()
	moved := func(rel string) (string, bool) {
		switch {
		case rel == "gone":
			return "", false
		case len(rel) > len("spaces/dev/") && rel[:len("spaces/dev/")] == "spaces/dev/":
			return "dev/" + rel[len("spaces/dev/"):], true
		}
		return "main/" + rel, true
	}
	oldDev := oldFromPage("spaces/dev/notes/p")
	newDev, _ := place.FromPage(place.SpaceStores, "dev/notes/p")
	oldMain := oldFromPage("recipes/soup")
	newMain, _ := place.FromPage(place.SpaceStores, "main/recipes/soup")
	pages := func(rel string) bool { return rel == "Meeting Notes" }
	for _, c := range []struct {
		from        oldFrom
		to          place.From
		link, want  string
		ok          bool
		href, wantH string
		okH         bool
	}{
		{oldDev, newDev, "spaces/dev/idea", "idea", true, "../idea.md", "../idea.md", true},
		{oldDev, newDev, "idea", "/main/idea", true, "/page/idea", "/page/main/idea", true},
		{oldDev, newDev, "/spaces/dev/idea", "/dev/idea", true, "/page/spaces/dev/x", "/page/dev/x", true},
		{oldDev, newDev, "Meeting Notes", "/main/Meeting Notes", true, "../../../x", "/page/main/x", true},
		{oldMain, newMain, "idea", "idea", true, "../idea", "../idea", true},
		{oldMain, newMain, "/idea", "/main/idea", true, "/page/recipes/x", "/page/main/recipes/x", true},
		{oldMain, newMain, "Spaces/Dev/X", "/dev/x", true, "../spaces/dev/x.md", "/page/dev/x", true},
		{oldMain, newMain, "gone", "gone", false, "../gone", "../gone", false},
		{oldMain, newMain, "", "", false, "https://example.com", "https://example.com", false},
		{oldMain, place.From{}, "idea", "idea", false, "../idea", "../idea", false},
		{oldFrom{}, newMain, "idea", "idea", false, "../idea", "../idea", false},
	} {
		conv := linkConverter{c.from, c.to, moved}
		if got, ok := conv.link(c.link, pages); got != c.want || ok != c.ok {
			t.Errorf("Link(%q): %q, %v; want %q, %v", c.link, got, ok, c.want, c.ok)
		}
		if got, ok := conv.href(c.href); got != c.wantH || ok != c.okH {
			t.Errorf("Href(%q): %q, %v; want %q, %v", c.href, got, ok, c.wantH, c.okH)
		}
	}
}
