package reformat

// The format's rewrite of links to uploads (design-6c section 3, 6c2b):
// each link opens the file it opened, of the space it named, read under
// the old layout from the page's old place and under the new from its
// new one.

import (
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// reformatUploadsRels: reformatLinksRels and the uploads of main, dev,
// alice's personal and private spaces and of an orphan (carol).
var reformatUploadsRels = append(slices.Clone(reformatLinksRels),
	"_assets/m.png", "spaces/dev/_assets/d.png", "spaces/dev/_assets/My Deck.pdf",
	"spaces/dev/_assets/a&b.pdf",
	"spaces/~/alice/_assets/a.png", "spaces/~/alice/journal/_assets/j.png", "spaces/~/carol/_assets/c.png")

// reformatUploadsPlan: the plan of reformatPlanWiki over
// reformatUploadsRels with renames, its base-url base.
func reformatUploadsPlan(t *testing.T, base string, renames map[string]string) *Plan {
	s := reformatPlanWiki(t)
	s.BaseURL = base
	return reformatPlanOf(t, s, reformatUploadsRels, renames)
}

// reformatUploadsCase: a link in the text of the page src and what Text
// writes for it ("" where it stays as written and is reported).
type reformatUploadsCase struct{ src, text, want string }

// reformatUploadsRun: each case's text through Text, as want says, the
// links left reported, every one rewritten counted.
func reformatUploadsRun(t *testing.T, pl *Plan, cases []reformatUploadsCase) {
	t.Helper()
	for _, c := range cases {
		got, rep := Text(pl, c.src, c.text)
		want, left := c.want, 0
		if want == "" {
			want, left = c.text, 1
		}
		if got != want || len(rep.Left) != left || rep.Rewritten != 1-left {
			t.Errorf("Text(%s, %q) = %q %+v, want %q (left %d)", c.src, c.text, got, rep, want, left)
		}
	}
}

// reformatUploadsOpens: the old rel of the file the absolute link href
// (an address, the site's or not) opens under the new layout, by the
// address it is written as; false for a relative one.
func reformatUploadsOpens(pl *Plan, href string) (string, bool) {
	p := strings.TrimSuffix(href[strings.Index(href, place.UploadsPrefix):], ")")
	at, ok := place.ParseUploadPath(strings.ReplaceAll(p, "%20", " "))
	if !ok {
		return "", false
	}
	folder, ok := place.SpaceStores.AddressedFolder(at.Space)
	if at.Main {
		folder, ok = place.MainSpaceName, true
	}
	return folder + "/_assets/" + at.File, ok
}

// A link to an upload of the page's own space, in the old absolute form
// (/_assets/x, /spaces/<space>/_assets/x) or the address (/uploads/…),
// becomes relative from the page's new place (UploadHref), and opens the
// file the old link opened.
func TestReformatOldUploadOwnSpaceRelative(t *testing.T) {
	pl := reformatUploadsPlan(t, "", nil)
	reformatUploadsRun(t, pl, []reformatUploadsCase{
		{"idea.md", "![m](/_assets/m.png)", "![m](_assets/m.png)"},
		{"projects/plan.md", "![m](/_assets/m.png \"T\")", "![m](../_assets/m.png \"T\")"},
		{"idea.md", "[m](/uploads/main/m.png#p=1)", "[m](_assets/m.png#p=1)"},
		{"spaces/dev/notes/a.md", "![d](/spaces/dev/_assets/d.png)", "![d](../_assets/d.png)"},
		{"spaces/dev/idea.md", "[d](/uploads/dev/My%20Deck.pdf)", "[d](_assets/My%20Deck.pdf)"},
		{"spaces/dev/idea.md", "[d](/spaces/dev/_assets/My Deck.pdf)", "[d](_assets/My%20Deck.pdf)"},
		{"spaces/~/alice/todo.md", "![a](/spaces/~alice/_assets/a.png)", "![a](_assets/a.png)"},
		{"spaces/~/alice/journal/day.md", "![j](/spaces/~alice/journal/_assets/j.png)", "![j](_assets/j.png)"},
	})
	for _, c := range [][2]string{{"spaces/dev/notes/a.md", "/spaces/dev/_assets/d.png"}, {"spaces/~/alice/journal/day.md", "/spaces/~alice/journal/_assets/j.png"}} {
		got, _ := Text(pl, c[0], "![x]("+c[1]+")")
		href := strings.TrimSuffix(strings.TrimPrefix(got, "![x]("), ")")
		newRel, _ := pl.Moved(c[0])
		sp, _ := pl.spaceOf(c[0])
		name, ok := pagefiles.ResolveUploadIn(place.SpaceStores, pl.renamed(sp.Place), newRel, href)
		oldFile := strings.TrimPrefix(c[1], "/")
		oldFile = strings.Replace(oldFile, "spaces/~alice", "spaces/~/alice", 1)
		wantRel, _ := pl.Moved(oldFile)
		if !ok || sp.Key+"/_assets/"+name != wantRel {
			t.Errorf("%s: %q opens %s/_assets/%s (%v), want %s", c[0], href, sp.Key, name, ok, wantRel)
		}
	}
}

// A link to another space's upload becomes that space's address
// (/uploads/<space>/<file>, a renamed space's new name), which opens the
// file the old link opened, in the space it named; an orphan's file and
// a file the old head hasn't stay as written and are reported.
func TestReformatUploadOtherSpaceAddress(t *testing.T) {
	pl := reformatUploadsPlan(t, "", map[string]string{"dev": "tools"})
	cases := []reformatUploadsCase{
		{"idea.md", "![d](/spaces/dev/_assets/d.png)", "![d](/uploads/tools/d.png)"},
		{"idea.md", "![d](/uploads/dev/d.png)", "![d](/uploads/tools/d.png)"},
		{"spaces/dev/idea.md", "![m](/_assets/m.png)", "![m](/uploads/main/m.png)"},
		{"spaces/~/alice/todo.md", "![j](/spaces/~alice/journal/_assets/j.png)", "![j](/uploads/~alice/journal/j.png)"},
		{"spaces/~/alice/journal/day.md", "![a](/spaces/~alice/_assets/a.png)", "![a](/uploads/~alice/a.png)"},
		{"idea.md", "![c](/spaces/~carol/_assets/c.png)", ""},
		{"idea.md", "![g](/spaces/dev/_assets/gone.png)", ""},
		{"idea.md", "![g](/_assets/gone.png)", ""},
		{"idea.md", "![g](/uploads/dev/gone.png)", ""},
	}
	reformatUploadsRun(t, pl, cases)
	for _, c := range cases[:5] {
		got, _ := Text(pl, c.src, c.text)
		opens, ok := reformatUploadsOpens(pl, got)
		oldFile := strings.TrimSuffix(c.text[strings.Index(c.text, "(")+2:], ")")
		oldFile = strings.Replace(strings.Replace(oldFile, "spaces/~alice", "spaces/~/alice", 1), "uploads/dev/", "spaces/dev/_assets/", 1)
		want, _ := pl.Moved(oldFile)
		if !ok || opens != want {
			t.Errorf("%s: %q opens %s, want %s (the space the old link named)", c.src, got, opens, want)
		}
	}
}

// A link by the site's own address (the settings' base-url; its host in
// any case) is rewritten as one without: own space's relative, another
// space's by the site's address before its new one. Another site's
// address is no upload's: as written, not reported.
func TestReformatUploadWithBaseURL(t *testing.T) {
	pl := reformatUploadsPlan(t, "https://wiki.example.org", nil)
	reformatUploadsRun(t, pl, []reformatUploadsCase{
		{"idea.md", "![d](https://wiki.example.org/spaces/dev/_assets/d.png)", "![d](https://wiki.example.org/uploads/dev/d.png)"},
		{"idea.md", "<https://WIKI.example.org/spaces/dev/_assets/d.png>", "<https://WIKI.example.org/uploads/dev/d.png>"},
		{"idea.md", "![m](https://wiki.example.org/_assets/m.png)", "![m](_assets/m.png)"},
		{"spaces/dev/idea.md", "see https://wiki.example.org/_assets/m.png now", "see https://wiki.example.org/uploads/main/m.png now"},
	})
	text := "![o](https://example.com/_assets/m.png) ![p](https://example.com/spaces/dev/_assets/d.png)"
	if got, rep := Text(pl, "idea.md", text); got != text || len(rep.Left) != 0 || rep.Rewritten != 0 {
		t.Errorf("another site's: %q %+v", got, rep)
	}
}

// In raw HTML a link to an upload is rewritten in a link's attribute
// (src, a srcset's each, href), read as the browser decodes it and
// escaped for it; a name with a space written plainly there too, as the
// browser opens it.
func TestReformatUploadInRawHTML(t *testing.T) {
	pl := reformatUploadsPlan(t, "", nil)
	reformatUploadsRun(t, pl, []reformatUploadsCase{
		{"idea.md", `<img src="/spaces/dev/_assets/d.png">`, `<img src="/uploads/dev/d.png">`},
		{"idea.md", `<a href='/_assets/m.png'>m</a>`, `<a href='_assets/m.png'>m</a>`},
		{"spaces/dev/idea.md", `<a href="/spaces/dev/_assets/My Deck.pdf">`, `<a href="_assets/My%20Deck.pdf">`}, // the render leaves it, the browser opens it
		{"idea.md", `<a href="/spaces/dev/_assets/a&amp;b.pdf?x=1&amp;y=2">`, `<a href="/uploads/dev/a%26b.pdf?x=1&amp;y=2">`},
	})
	got, rep := Text(pl, "idea.md", `<img srcset="/spaces/dev/_assets/d.png 1x, /_assets/m.png 2x">`)
	if want := `<img srcset="/uploads/dev/d.png 1x, _assets/m.png 2x">`; got != want || rep.Rewritten != 2 || len(rep.Left) != 0 {
		t.Errorf("srcset: %q %+v, want %q", got, rep, want)
	}
}

// A task's file's old address (/_tasks/files/<id>/_assets/<file>)
// becomes its address under /uploads/_tasks/<id>/, in a page's text and a
// task's, by the site's address too and in raw HTML; one already there
// stays.
func TestReformatTaskAssetsToUploadsTasks(t *testing.T) {
	pl := reformatUploadsPlan(t, "https://wiki.example.org", nil)
	reformatUploadsRun(t, pl, []reformatUploadsCase{
		{"idea.md", "[f](/_tasks/files/abc123/_assets/f.pdf)", "[f](/uploads/_tasks/abc123/f.pdf)"},
		{"spaces/dev/idea.md", "[f](/_tasks/files/abc123/_assets/My%20f.pdf#p=2)", "[f](/uploads/_tasks/abc123/My%20f.pdf#p=2)"},
		{"idea.md", `<a href="/_tasks/files/abc123/_assets/f.pdf">f</a>`, `<a href="/uploads/_tasks/abc123/f.pdf">f</a>`},
		{"idea.md", "<https://wiki.example.org/_tasks/files/abc123/_assets/f.pdf>", "<https://wiki.example.org/uploads/_tasks/abc123/f.pdf>"},
	})
	text := "[f](/uploads/_tasks/abc123/f.pdf)"
	if got, rep := Text(pl, "idea.md", text); got != text || rep.Rewritten != 0 || len(rep.Left) != 0 {
		t.Errorf("already an address: %q %+v", got, rep)
	}
	if got, _ := TaskText(pl, taskmodel.SpaceOwner("dev"), "see [f](/_tasks/files/abc123/_assets/f.pdf)"); got != "see [f](/uploads/_tasks/abc123/f.pdf)" {
		t.Errorf("a task's text: %q", got)
	}
}

// A relative link to an upload stays as written, and opens the same file
// from the page's new place (ResolveUploadIn) as it did from its old one:
// one that would leave its space resolves from neither.
func TestReformatRelativeUploadsUntouchedAndResolve(t *testing.T) {
	pl := reformatUploadsPlan(t, "", nil)
	// each: the page, the link, and the upload it opened from the page's old
	// place ("" where it opened none)
	cases := [][3]string{
		{"idea.md", "_assets/m.png", "m.png"}, {"projects/plan.md", "../_assets/m.png", "m.png"},
		{"spaces/dev/idea.md", "_assets/d.png", "d.png"}, {"spaces/dev/notes/a.md", "../_assets/My%20Deck.pdf", "My Deck.pdf"},
		{"spaces/~/alice/todo.md", "_assets/a.png", "a.png"}, {"spaces/~/alice/journal/day.md", "_assets/j.png", "j.png"},
		{"spaces/dev/idea.md", "../../_assets/m.png", ""}, {"spaces/~/alice/journal/day.md", "../_assets/a.png", ""},
	}
	for _, c := range cases {
		text := "![x](" + c[1] + ") <img src=\"" + c[1] + "\">"
		if got, rep := Text(pl, c[0], text); got != text || rep.Rewritten != 0 || len(rep.Left) != 0 {
			t.Errorf("%s: %q became %q %+v", c[0], text, got, rep)
		}
		sp, _ := pl.spaceOf(c[0])
		newRel, _ := pl.Moved(c[0])
		name, ok := pagefiles.ResolveUploadIn(place.SpaceStores, pl.renamed(sp.Place), newRel, c[1])
		if ok != (c[2] != "") || name != c[2] {
			t.Errorf("%s: %q opened %q before, %q (%v) after", c[0], c[1], c[2], name, ok)
		}
	}
}

// An upload's old path where no link stands stays byte for byte, and is
// reported (the move's wide reading, UploadRefs, takes it): in words, in
// an attribute that is no link's (alt, title, data-*, an inline style's
// url(), its quotes written as entities or not), after a task box's
// words ("[x]: … done today" is no reference definition). Where a link
// stands it is rewritten.
func TestReformatUploadPathInWordsUntouched(t *testing.T) {
	pl := reformatUploadsPlan(t, "https://wiki.example.org", map[string]string{"dev": "tools"})
	for text, left := range map[string]int{
		"see /_assets/m.png now and /spaces/dev/_assets/d.png.":                       2,
		`<img alt="/_assets/m.png" src="x.png">`:                                      1,
		`<div data-note="old /_assets/m.png path">x</div>`:                            1,
		`<div title="see /spaces/dev/_assets/d.png here">x</div>`:                     1,
		`<img data-src="/spaces/dev/_assets/d.png"> <img title="/uploads/dev/d.png">`: 2,
		"- [x]: /spaces/dev/_assets/d.png done today":                                 1,
		"see /uploads/dev/d.png, then https://other.org/_assets/m.png":                1,
		`<div style="background:url(/spaces/dev/_assets/d.png)">x</div>`:              1,
		`<span style='background-image: url("/_assets/m.png")'>x</span>`:              1,
		`<div style="background:url(&quot;/spaces/dev/_assets/d.png&quot;)">x</div>`:  1,
		`<div style="background:url(&#39;/_assets/m.png&#39;)">x</div>`:               1,
	} {
		if got, rep := Text(pl, "idea.md", text); got != text || rep.Rewritten != 0 || len(rep.Left) != left {
			t.Errorf("Text(%q) = %q %+v, want it as written, %d reported", text, got, rep, left)
		}
	}
	reformatUploadsRun(t, pl, []reformatUploadsCase{
		{"idea.md", "see https://wiki.example.org/spaces/dev/_assets/d.png now", "see https://wiki.example.org/uploads/tools/d.png now"},
		{"idea.md", "- [d]: /spaces/dev/_assets/d.png\n\n![x][d]", "- [d]: /uploads/tools/d.png\n\n![x][d]"},
		{"idea.md", "[deck](/spaces/dev/_assets/My Deck.pdf)", "[deck](/uploads/tools/My%20Deck.pdf)"},
	})
}

// Two links to uploads that overlap (a link's destination in a raw-HTML
// link's value) can't both be rewritten: the text stays as written and
// is reported.
func TestReformatUploadLinksOverlapKept(t *testing.T) {
	pl := reformatUploadsPlan(t, "", nil)
	text := `<a href="/_assets/m.png?[y](/spaces/dev/_assets/d.png)">x</a>`
	if got, rep := Text(pl, "spaces/dev/idea.md", text); got != text || !slices.Contains(rep.Left, "two links to uploads that overlap") {
		t.Errorf("Text(%q) = %q %+v, want it as written and reported", text, got, rep)
	}
}

// A reference definition's destination in angle brackets is a link's
// (CommonMark), for an upload and a page alike: rewritten.
func TestReformatAngleRefDefRewritten(t *testing.T) {
	pl := reformatUploadsPlan(t, "", map[string]string{"dev": "tools"})
	reformatUploadsRun(t, pl, []reformatUploadsCase{
		{"idea.md", "[a]: </spaces/dev/_assets/d.png>\n\n[x][a]", "[a]: </uploads/tools/d.png>\n\n[x][a]"},
		{"idea.md", "[a]: </spaces/dev/_assets/d.png> 'title'\n\n[x][a]", "[a]: </uploads/tools/d.png> 'title'\n\n[x][a]"},
		{"idea.md", "[a]: </page/spaces/dev/idea>\n\n[x][a]", "[a]: </page/tools/idea>\n\n[x][a]"},
	})
}

// An upload's old path where no link stands isn't reported where the
// run moves no file of that name, or where it still names its file (an
// address of a space not renamed).
func TestReformatUnlinkedUploadOfNoMovedFileQuiet(t *testing.T) {
	pl := reformatUploadsPlan(t, "", map[string]string{"dev": "tools"})
	for _, text := range []string{
		"see /spaces/dev/_assets/nothere.png",
		`<img alt="/_assets/gone.png" src="x.png">`,
		"see /uploads/main/m.png",
	} {
		if got, rep := Text(pl, "idea.md", text); got != text || rep.Rewritten != 0 || len(rep.Left) != 0 {
			t.Errorf("Text(%q) = %q %+v, want it as written, none reported", text, got, rep)
		}
	}
}

// The rewrite's edges of an upload link: a name with a space written
// plainly in a markdown destination is taken whole, a title after it
// too (the plan's files tell where it ends); an address in words in the /uploads/ form of a
// space the run renames is reported as written; a
// base-url that can't be read is no host, so only the wiki's own paths
// are its links.
func TestReformatUploadEdges(t *testing.T) {
	pl := reformatUploadsPlan(t, "", map[string]string{"dev": "tools"})
	if got, rep := Text(pl, "idea.md", "[d](/spaces/dev/_assets/My Deck.pdf)"); rep.Rewritten != 1 || !strings.Contains(got, "/uploads/tools/My") {
		t.Errorf("a spaced name: %q %+v", got, rep)
	}
	if got, rep := Text(pl, "idea.md", "[d](/spaces/dev/_assets/My Deck.pdf (v1))"); rep.Rewritten != 1 || !strings.Contains(got, "/uploads/tools/My") {
		t.Errorf("a spaced name a title follows: %q %+v", got, rep)
	}
	if got, rep := Text(pl, "idea.md", "see /uploads/dev/d.png in words"); got != "see /uploads/dev/d.png in words" || !slices.Contains(rep.Left, "/uploads/dev/d.png") {
		t.Errorf("an /uploads/ address in words: %q %+v", got, rep)
	}
	bad := reformatUploadsPlan(t, "http://[::1", nil)
	if got, rep := Text(bad, "idea.md", "![d](/spaces/dev/_assets/d.png)"); got != "![d](/uploads/dev/d.png)" || rep.Rewritten != 1 {
		t.Errorf("an unreadable base-url: %q %+v", got, rep)
	}
}

// A link to an upload of the page's own space whose name no page may
// link to (a hidden file's, pagefiles.UploadNamed) stays as written and
// is reported, by the address it was written as: the main space's too.
func TestReformatUploadUnlinkableNameLeft(t *testing.T) {
	s := reformatPlanWiki(t)
	pl := reformatPlanOf(t, s, append(slices.Clone(reformatUploadsRels), "_assets/.m.png"), nil)
	for text, left := range map[string]string{
		"![m](/uploads/main/.m.png)": "/uploads/main/.m.png",
		"![m](/_assets/.m.png)":      "/_assets/.m.png",
	} {
		if got, rep := Text(pl, "idea.md", text); got != text || rep.Rewritten != 0 || !slices.Equal(rep.Left, []string{left}) {
			t.Errorf("Text(%q) = %q %+v, want it as written, %s reported", text, got, rep, left)
		}
	}
}
