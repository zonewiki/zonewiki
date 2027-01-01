package pages

import (
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/embeds"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/tasksyntax"
)

// shareKind: a kind of embed a later version might add.
type shareKind struct{ re *regexp.Regexp }

func (k shareKind) Name() string                         { return k.re.String() }
func (k shareKind) Pattern() *regexp.Regexp              { return k.re }
func (shareKind) Refs(string) []embeds.Ref               { return nil }
func (shareKind) Rewrite(t string, _ embeds.Move) string { return t }
func (shareKind) Words(_ embeds.Site, t string) string   { return t }
func (shareKind) ForReaders() bool                       { return true }
func (shareKind) Inline() bool                           { return true }

// shareTestView: a link to the folder dev/plans, read by two hosts of the
// wiki's.
func shareTestView(t *testing.T) shareView {
	t.Helper()
	from, ok := place.FromPage("dev/plans/roadmap")
	if !ok {
		t.Fatal("no From")
	}
	reached := map[string]bool{"dev/plans/roadmap": true, "dev/plans/next": true, "dev/plans/Big Plan": true}
	return shareView{
		from:    from,
		reaches: func(rel string) bool { return reached[rel] },
		kinds:   embeds.Of(shareKind{tasksyntax.TasksRE}, shareKind{tasksyntax.TaskRefRE}, shareKind{regexp.MustCompile(`\[\[chat:([^\]]*)\]\]`)}),
		own:     mdtext.AddressesOf([]string{"wiki.example:5080", "notes.example"}),
	}
}

// A page's text says nothing of what its link doesn't reach, and keeps its
// own words, its code among them.
func TestShareTextNeutral(t *testing.T) {
	v := shareTestView(t)
	const x = "(another page)"
	for _, c := range []struct{ name, text, want string }{
		{"wikilink", "a [[secret]] b", "a " + x + " b"},
		{"with a label", "[[secret|Acme is sold]]", x},
		{"with a section", "[[secret#Prices]] [[secret#Prices|p]]", x + " " + x},
		{"from the top", "[[/~/anna/home/diary]] [[/ops/x|y]] [[/nospace]]", x + " " + x + " " + x},
		{"of no page's name", "[[..]] [[|x]]", x + " [[|x]]"},
		{"holding code", "[[the `secret` one]]", x},
		{"over two lines", "[[secret\nplan]]", x},
		{"in a link's text", "[a [[secret]] b](https://o.example/)", "[a " + x + " b](https://o.example/)"},
		{"in brackets", "[[a [[secret]] b]]", x},
		{"embedded", "![[secret]]", "!" + x},
		{"in a heading", "## On [[secret]]", "## On " + x},
		{"in a table", "| a | b |\n|---|---|\n| [[secret|l]] | c |", "| a | b |\n|---|---|\n| " + x + " | c |"},
		{"in raw HTML", `<p title="[[secret]]">[[secret]]</p>`, `<p title="` + x + `">` + x + `</p>`},
		{"its own section", "[[#Costs]] [[#Costs|c]]", "[[#Costs]] [[#Costs|c]]"},
		{"reached", "[[plans/next|the next]]", "[[plans/next|the next]]"},
		{"reached, its folders not said", "[[plans/next]] [[/dev/plans/next#A]] [[plans/Big Plan]]",
			"[[plans/next|next]] [[/dev/plans/next|next]] [[plans/Big Plan|Big Plan]]"},
		{"without words", "[[plans/next/]] [[plans/next|]] [[plans/next| ]]", "[[plans/next/|next]] [[plans/next|next]] [[plans/next|next]]"},
		{"its section, which may be another's name", "[[plans/next#clients/acme]] [[plans/next#acme|n]] [[plans/roadmap#acme]]", "[[plans/next|next]] [[plans/next|n]] [[plans/roadmap#acme|roadmap › acme]]"},
		{"with brackets in it", "[[clients/acme [old]]] [[clients/acme|Acme [1]]] <p title=\"[[a [b]]]\">", x + " " + x + " <p title=\"" + x + "\">"},
		{"every kind of embed", "[[tasks: list=acme]] [[chat:acme]] [[task:3f2a9c1b]] [[task:nonsense|Acme]]", aTask + " " + aTask + " " + aTask + " " + x},

		{"bare address", "see https://wiki.example:5080/page/secret, and", "see " + x + ", and"},
		{"of another host of it", "http://NOTES.example/page/secret", x},
		{"without a host", "see /page/secret and /uploads/ops/acme.pdf", "see " + x + " and " + x},
		{"in angle brackets", "<https://wiki.example/page/secret>.", x + "."},
		{"as a link's words", "[https://wiki.example/page/secret](https://wiki.example/page/secret)", "[" + x + "](https://wiki.example/page/secret)"},
		{"behind words", "[words](https://wiki.example/page/secret) [w](/page/secret \"t\")", "[words](https://wiki.example/page/secret) [w](/page/secret \"t\")"},
		{"a reference's", "[w][r]\n\n[r]: https://wiki.example/page/secret", "[w][r]\n\n[r]: https://wiki.example/page/secret"},
		{"raw HTML's", `<a href="/page/secret" title="/page/secret">/page/secret</a>`, `<a href="/page/secret" title="` + x + `">` + x + `</a>`},
		{"another site's", "https://o.example/page/x", "https://o.example/page/x"},

		{"comments", "a <!-- secret --> b<!--t:2026-01-02T03:04:05 d:2026-01-02T03:04:05 by:anna-->", "a  b"},
		{"over lines", "a\n<!--\n[[secret]]\n-->\nb", "a\n\nb"},
		{"without its end", "a <!-- secret\n\nmore", "a "},
		{"one made by taking one out", "a <!<!-- x -->-- secret --> b", "a  b"},
		{"holding a fence", "<!--\n```\n-->\n[[secret]]\n```\n[[code]]\n```", "\n" + x + "\n```\n[[code]]\n```"},
		{"holding code", "a <!-- `x` secret --> [[secret]]", "a  " + x},
		{"ended in code, before another end", "a <!-- `-->` b --> c", "a ` b --> c"},
		{"ended in code", "a <!-- `-->` [[secret]]", "a ` " + x},

		{"code", "`[[secret]] <!-- c -->` and\n```\nhttps://wiki.example/page/x [[y]]\n<!-- c -->\n```", "`[[secret]] <!-- c -->` and\n```\nhttps://wiki.example/page/x [[y]]\n<!-- c -->\n```"},
		{"no more than it was", "@anna, 3 < 4 -- a_b [x] (y)", "@anna, 3 < 4 -- a_b [x] (y)"},
	} {
		if got := v.shareText(c.text, "dev/plans/roadmap").Text; got != c.want {
			t.Errorf("%s: %q\n got %q\nwant %q", c.name, c.text, got, c.want)
		}
	}
}

// The title, the tldr and the sources are read as the text is, and the
// first two hold no target, as they are shown as they are.
func TestShareTextTitleTldrSources(t *testing.T) {
	v := shareTestView(t)
	for form, want := range map[string]string{
		"[[secret|Acme]]":                                       "(another page)",
		"[[plans/next]]":                                        "next",
		"[[tasks: list=acme]]":                                  "(a task)",
		"https://wiki.example/page/acme":                        "(another page)",
		"[w](https://wiki.example/page/acme)":                   "w",
		"[w](../acme.md)":                                       "w",
		"[acme.pdf](../_assets/acme.pdf)":                       "(another page)",
		"[acme](../clients/acme.md) [acme](acme%20.md)":         "(another page) (another page)",
		"[next.md](next.md) [a.pdf](https://o.example/a.pdf)":   "next.md a.pdf",
		"[acme](https://t.example/acme?u=/page/acme)":           "(another page)",
		`<a href="next.md">next</a> <a href="acme.md">acme</a>`: "next (another page)",
		"[next](https://wiki.example/page/dev/plans/next)":      "next",
		"[w [1]](../acme.md)":                                   "w [1]",
		"[w](../clients(old)/acme.md)":                          "w",
		"[w](/page/a(b)/acme)":                                  "w",
		`A [b](<../clients/acme (x).md> "t")`:                   "A b",
		"~~~ [w](/page/acme)":                                   "~~~ w",
		"``` [w](/page/acme)":                                   "``` w",
		"[w](../clients/acme plan.md)":                          "[w]",
		"[w](../_assets/Our acme.pdf)":                          "w",
		"[[acme [old]]]":                                        "(another page)",
		"[[#clients/acme]] [[plans/acme#clients/x]]":            "(another page) (another page)",
		"[[plans/next#clients/acme]]":                           "next",
		"**A** & <style>acme</style>b":                          "A & b",
		"![acme.png](../_assets/acme.png)":                      "(an image)",
		`<a href="../acme.md">w</a>`:                            "w",
		`<img src="/_assets/acme.png">w`:                        "(an image)w",
		"w<!-- acme -->":                                        "w",
		"w <!-- acme":                                           "w",
		"w /page/acme":                                          "w (another page)",
		"w `/page/x`":                                           "w /page/x",
		"[https://wiki.example/page/acme](/page/acme) end":      "(another page) end",
	} {
		got := v.shareText("---\ntags: [acme]\ntldr: "+form+"\nsources:\n  - "+form+"\n---\n# "+form+"\n\ntext\n", "dev/plans/acme")
		if got.Tldr != want {
			t.Errorf("tldr %q: %q, want %q", form, got.Tldr, want)
		}
		if got.Title != want {
			t.Errorf("title %q: %q, want %q", form, got.Title, want)
		}
		if short := v.titleOf("# "+form+"\n\ntext\n", "dev/plans/acme"); short != want {
			t.Errorf("title for a list %q: %q, want %q", form, short, want)
		}
		if strings.Contains(got.Text, "tags") {
			t.Errorf("%q: the frontmatter is in the text: %q", form, got.Text)
		}
		if len(got.Sources) != 1 || got.Sources[0] != v.markdown(form) {
			t.Errorf("sources %q: %q", form, got.Sources)
		}
	}
	// Frontmatter that noshare is read from is none of the text, whatever is
	// before it; without one the text is as it was.
	for _, before := range []string{"", "\ufeff", "\n\n", "\n \t\ufeff\n", "\u200b\n\f\u00a0\n"} {
		if got := v.shareText(before+"---\ntags: [acme]\ntldr: short\n---\n# Plan\n", "dev/plans/road-map"); got.Text != "# Plan\n" || got.Title != "Plan" || got.Tldr != "short" {
			t.Errorf("frontmatter after %q: %+v", before, got)
		}
	}
	for _, text := range []string{"\n    code\n\ntext", "\ufeff# Plan\n", "\n---\nnever: closed\n"} {
		if got := v.shareText(text, "dev/plans/road-map").Text; got != text {
			t.Errorf("%q without frontmatter: %q", text, got)
		}
	}
	// A comment's heading is no title; a page without one has its own name.
	if got := v.shareText("<!--\n# Acme\n-->\ntext", "dev/plans/road-map").Title; got != "Road Map" {
		t.Errorf("title of a page without a heading: %q", got)
	}
}

// A page's title in a folder's list is the one the page has, whatever stands
// before it or reaches past it, and what is behind it isn't cleaned for it.
func TestShareTitleIsThePagesOwn(t *testing.T) {
	v := shareTestView(t)
	const slug = "dev/plans/road-map"
	for text, want := range map[string]string{
		"# Plan\n\n[[secret]]":                             "Plan",
		"intro\n\n# Plan at /page/acme\n# Two\n":           "Plan at (another page)",
		"---\ntags: [a]\n---\n\n# Plan\n":                  "Plan",
		"\ufeff---\n# tags\n---\n# Plan\n":                 "Plan",
		"\n \n---\n# tags\n---\n# Plan\n":                  "Plan",
		"---\ntags: [a]\n---\n---\n# In\n---\n# Plan\n":    "Plan",
		"---\n# Plan\n<!--x-->---\n# Two\n":                "Two",
		"<!--\n# Acme\n-->\n# Plan\n":                      "Plan",
		"# Plan <!-- a\n# Acme -->\n":                      "Plan",
		"<!-- a -->\n# Plan\n":                             "Plan",
		"<!-- a -->#  Plan\n# Two\n":                       "Plan",
		"<!-- a\n# Acme":                                   "Road Map",
		"```\n# Acme\n```\n# Plan\n":                       "Plan",
		"```\n# Acme":                                      "Road Map",
		"$$\n# Acme\n$$\n# Plan\n":                         "Plan",
		"<!--\n```\n-->\n# Plan\n```\n# Two\n":             "Plan",
		"# On [[secret\nplan]] x\n":                        "On (another page) x",
		"a [[secret\n# plan]] x\n# Two\n":                  "Two",
		"# See https://wiki.example/page/a\u2028 and on\n": "See (another page) and on",
		"# See [x](\nhttps://wiki.example/page/acme)\n":    "See [x]",
		"no heading /page/acme\n":                          "Road Map",
		"/page/acme\u2028# Plan\n# Two\n":                  "Two", // the address goes on over that end of a line
		"# Last":                                           "Last",
		"# With\r\nend":                                    "With",
	} {
		page, listed := v.of(text, slug).Title, v.titleOf(text, slug)
		if page != want || listed != page {
			t.Errorf("%q: the page's title %q, in the list %q, want %q", text, page, listed, want)
		}
	}
	allocs := func(text string) float64 { return testing.AllocsPerRun(5, func() { v.titleOf(text, slug) }) }
	short, long := allocs("# Plan\n\n[[secret]] b\n"), allocs("# Plan\n\n"+strings.Repeat("[[secret]] b\n", 1000))
	if long > short+1000 { // 14,000 cleaned whole; go test -race adds up to some hundred by chance
		t.Errorf("%v allocations for a title before a long text, %v before a short one", long, short)
	}
}

// A page that is hidden and one that was never written leave the same
// bytes, and only their names are asked for.
func TestShareTextTellsNothingOfWhatIsThere(t *testing.T) {
	v := shareTestView(t)
	text := func(name string) string {
		return strings.ReplaceAll("# [[NAME]]\n[[NAME|a]] https://wiki.example/page/dev/NAME /page/dev/NAME [[/dev/NAME#s]]\n", "NAME", name)
	}
	if a, b := v.shareText(text("secret"), "dev/plans/x"), v.shareText(text("never-written-at-all"), "dev/plans/x"); a.Text != b.Text || a.Title != b.Title {
		t.Errorf("they differ:\n%q\n%q", a, b)
	}
}

// Text made to be read again and again is cut, not read forever, and
// shows no comment and no link.
func TestShareTextRounds(t *testing.T) {
	v := shareTestView(t)
	if got := v.markdown(strings.Repeat("<!--\n```\n-->\n", 200)); strings.Contains(got, "<!--") {
		t.Errorf("comments left: %.80q", got)
	}
	deep := strings.Repeat("[[a ", 200) + "secret" + strings.Repeat(" b]]", 200)
	if got := v.markdown(deep); strings.Contains(got, "[[") || strings.Contains(got, "secret") {
		t.Errorf("links left: %.80q", got)
	}
}
