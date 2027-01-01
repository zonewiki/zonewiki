package render

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// The first paragraph that says something, whatever a page starts with.
func TestOpeningPassesOverWhatIsNoParagraph(t *testing.T) {
	for name, before := range map[string]string{
		"nothing":                     "",
		"a heading":                   "## Beds\n\n",
		"a heading by its underline":  "Beds\n----\n\n",
		"a list":                      "- no\n- no\n\n",
		"a loose list":                "- no\n\n  no\n\n<!-- -->\n\n",
		"a table":                     "| no | no |\n|----|----|\n| no | no |\n\n",
		"fenced code":                 "```\nno\n```\n\n",
		"indented code":               "    no\n\n",
		"display math":                "$$\nno\n$$\n\n",
		"display math on a line":      "$$no$$\n\n",
		"a quote":                     "> no\n\n",
		"a callout":                   "> [!NOTE]\n> no\n\n",
		"raw HTML":                    "<div>no</div>\n\n",
		"a comment":                   "<!-- no -->\n\n",
		"a definition list":           "no\n: no\n\n<!-- -->\n\n",
		"a footnote":                  "[^1]: no\n\n",
		"a rule":                      "---\n\n",
		"an image":                    "![no](/uploads/no.png)\n\n",
		"images":                      "![no](/uploads/no.png)\n![no](no.png)\n\n",
		"a linked image":              "[![no](/uploads/no.png)](/page/no)\n\n",
		"another site's image":        "![no](https://no.example/no.png)\n\n",
		"another site's, without alt": "![](https://no.example/no.png)\n\n",
		"a paragraph of a comment":    "<b></b><!-- no -->\n\n",
	} {
		if heading, text, _ := Opening(before+"Yes.\n\nno\n", "", nil); heading != "" || text != "Yes." {
			t.Errorf("after %s: %q, %q; want \"\", \"Yes.\"", name, heading, text)
		}
		if _, text, _ := Opening(before, "", nil); text != "" {
			t.Errorf("%s alone: %q; want none", name, text)
		}
	}
}

// A paragraph as plain text: the words the page shows, no target, address,
// alt or markup.
func TestOpeningIsPlainText(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"Some *soft* and **strong** and ~~old~~ words", "Some soft and strong and old words"},
		{"Run `make  &amp; go` now", "Run make &amp; go now"},
		{"Salt &amp; &#112;epper \\*here\\*", "Salt & pepper *here*"},
		{"It's \"so\" -- yes", "It’s “so” – yes"},
		{"See [[secret/plan|the plan]] and [[Garden]]", "See the plan and Garden"},
		{"See [the file](/uploads/main/secret.pdf \"secret\")", "See the file"},
		{"See [it][ref]\n\n[ref]: /page/secret", "See it"},
		{"At https://user:pw@shop.example/secret?token=1 now", "At shop.example now"},
		{"At <https://shop.example/secret> now", "At shop.example now"},
		{"At <bob@shop.example> now", "At now"},
		{"Before ![secret](/uploads/x.png) after ![secret](https://x.example/secret.png)", "Before after"},
		{"Before ![](https://x.example/secret.png) after", "Before after"},
		{"Seen <!-- secret --> and <b title=\"secret\">bold</b>", "Seen and bold"},
		{"One\ntwo  \nthree\\\nfour   five", "One two three four five"},
		{"Ask @bob about $x^2$[^1]\n\n[^1]: secret", "Ask @bob about x^2"},
		{"<img src=x> &lt;img src=x&gt;", "<img src=x>"},
	} {
		if _, text, _ := Opening(c.src, "", nil); text != c.want {
			t.Errorf("Opening(%q) = %q; want %q", c.src, text, c.want)
		}
	}
}

// With an anchor: the section whose heading has the id the page gives it,
// and no other section's text.
func TestOpeningOfASection(t *testing.T) {
	const page = "Top.\n\n## Run `make` now\n\nMade.\n\n## Modal\n\n- no\n\n### Below\n\nIn it.\n\n" +
		"## Empty\n\n## Sources\n\nFirst.\n\n## Sources\n\nSecond.\n\n### Last\n\n# Whole\n\nEnd.\n\n> ## Quoted\n>\n> no\n"
	for _, c := range []struct{ anchor, heading, text string }{
		{"", "", "Top."},
		{"run-make-now", "Run make now", "Made."},
		{newHeadingIDs().unique("modal"), "Modal", "In it."},
		{"below", "Below", "In it."},
		{"empty", "Empty", ""},
		{"sources", "Sources", "First."},
		{"sources-1", "Sources", "Second."},
		{"last", "Last", ""},
		{"whole", "Whole", "End."},
		{"quoted", "", ""},
		{"nosuch", "", ""},
	} {
		if heading, text, found := Opening(page, c.anchor, nil); heading != c.heading || text != c.text || found != (c.anchor == "" || heading != "") {
			t.Errorf("#%s: %q, %q, %v; want %q, %q", c.anchor, heading, text, found, c.heading, c.text)
		}
	}
	if id := newHeadingIDs().unique("modal"); id == "modal" {
		t.Error("modal is no id Zonewiki keeps for itself any more: take another heading here")
	}
}

// What stands for something else in the text counts for a heading's id, and
// for no word: a paragraph or a heading of it alone says nothing.
func TestOpeningLeavesOutWhatStandsForSomethingElse(t *testing.T) {
	without := func(words string) string { return strings.ReplaceAll(words, "TOKEN", "") }
	const page = "TOKEN\n\nTop TOKEN it.\n\n## In TOKEN it\n\nTOKEN\n\nA.\n\n## TOKEN\n\nB.\n"
	for anchor, want := range map[string]string{"": "|Top it.|true", "in-token-it": "In it|A.|true", "token": "|B.|true", "in-it": "||false"} {
		heading, text, found := Opening(page, anchor, without)
		if got := fmt.Sprintf("%s|%s|%v", heading, text, found); got != want {
			t.Errorf("#%s: %s; want %s", anchor, got, want)
		}
	}
}

// Many equal headings get the ids they always had, each the first number free
// after its words, also beside headings that end in numbers themselves (links
// to sections hang on them), and none counts from 1 again.
func TestHeadingIDsOfManyNamesakes(t *testing.T) {
	first := func(slug string, seen map[string]bool) string { // as it is said, one number after the other
		u := HeadingID(slug)
		for i := 1; seen[u]; i++ {
			u = HeadingID(fmt.Sprintf("%s-%d", slug, i))
		}
		seen[u] = true
		return u
	}
	names := []string{"x", "x-1", "x-2", "x-1-1", "x-10", "x-01", "", "-1", "modal", "modal-1", "user-content-modal", "user-content-modal-1"}
	for seed := range uint64(300) {
		rnd := rand.New(rand.NewPCG(seed, 1))
		some := names[rnd.IntN(len(names)):]
		ids, seen, had := newHeadingIDs(), map[string]bool{}, []string{}
		for range 60 {
			slug := some[rnd.IntN(len(some))]
			had = append(had, slug)
			if got, want := ids.unique(slug), first(slug, seen); got != want {
				t.Fatalf("headings %q: the last one's id %q, want %q", had, got, want)
			}
		}
	}
	allocs := func(n int) float64 {
		return testing.AllocsPerRun(1, func() {
			ids := newHeadingIDs()
			for range n {
				ids.unique("x")
			}
		})
	}
	if few, many := allocs(200), allocs(4000); many > 40*few { // counted from 1 each time: 400 times as many
		t.Errorf("%v allocations for 4000 equal headings, %v for 200", many, few)
	}
}
