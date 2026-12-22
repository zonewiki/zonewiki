package render

import "testing"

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
		if heading, text := Opening(before+"Yes.\n\nno\n", ""); heading != "" || text != "Yes." {
			t.Errorf("after %s: %q, %q; want \"\", \"Yes.\"", name, heading, text)
		}
		if _, text := Opening(before, ""); text != "" {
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
		if _, text := Opening(c.src, ""); text != c.want {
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
		{uniqueSlug("modal", map[string]bool{}), "Modal", "In it."},
		{"below", "Below", "In it."},
		{"empty", "Empty", ""},
		{"sources", "Sources", "First."},
		{"sources-1", "Sources", "Second."},
		{"last", "Last", ""},
		{"whole", "Whole", "End."},
		{"quoted", "", ""},
		{"nosuch", "", ""},
	} {
		if heading, text := Opening(page, c.anchor); heading != c.heading || text != c.text {
			t.Errorf("#%s: %q, %q; want %q, %q", c.anchor, heading, text, c.heading, c.text)
		}
	}
	if id := uniqueSlug("modal", map[string]bool{}); id == "modal" {
		t.Error("modal is no id Zonewiki keeps for itself any more: take another heading here")
	}
}
