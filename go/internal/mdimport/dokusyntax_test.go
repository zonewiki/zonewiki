package mdimport

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/render"
)

// dokuBlockCase: a DokuWiki text, its markdown, the report's Lost lines
// for it (without the page's path).
type dokuBlockCase struct {
	name, in, want string
	lost           []string
}

// dokuBlocks runs each case through the page wiki:syntax.
func dokuBlocks(t *testing.T, cases []dokuBlockCase) {
	t.Helper()
	for _, c := range cases {
		got, plan := dokuLine(t, c.in)
		var lost []string
		for _, l := range c.lost {
			lost = append(lost, "`pages/wiki/syntax.txt`: "+l)
		}
		if got != c.want || !reflect.DeepEqual(plan.Report.Lost, lost) {
			t.Errorf("%s: %q\ngot  %q\nwant %q\nlost %q", c.name, c.in, got, c.want, plan.Report.Lost)
		}
	}
}

func TestADokuWikisLists(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{
		{name: "nested, mixed", in: "  * a\n    - b\n    - c\n      * d\n  * e\ntext",
			want: "- a\n  1. b\n  1. c\n     - d\n- e\n\ntext"},
		{name: "a level skipped", in: "  * a\n      * deep\n\t* tab", want: "- a\n  - deep\n- tab"},
		{name: "after text, its own text escaped", in: "text\n  - # one\n  -two", want: "text\n\n1. \\# one\n1. two"},
	})
}

func TestADokuWikisPreformattedTextAndCode(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{
		{name: "preformatted", in: "text\n  pre //x// %%y%%\n\tline2\nafter",
			want: "text\n\n```\npre //x// %%y%%\nline2\n```\n\nafter"},
		{name: "code with a language and a file", in: "<code php a.php>\n$x = 1;\n</code>", want: "```php a.php\n$x = 1;\n```"},
		{name: "no language", in: "<code - a.txt [enable_line_numbers=\"true\"]>x</code>", want: "```\nx\n```"},
		{name: "in a line", in: "see <code>x</code> here", want: "see\n\n```\nx\n```\n\nhere"},
		{name: "backticks inside", in: "<file>\na ``` b\n</file>", want: "````\na ``` b\n````"},
		{name: "html", in: "<html><b>x</b></html>\n<PHP>echo 1;</PHP>", want: "```html\n<b>x</b>\n```\n\n```php\necho 1;\n```",
			lost: []string{"`<PHP>`, raw HTML or PHP, is a code block", "`<html>`, raw HTML or PHP, is a code block"}},
	})
}

func TestADokuWikisQuotesRulesAndNotes(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{
		{name: "quotes", in: "> a\n> a2\n>> b\n> # c\nd", want: "> a\n> a2\n>\n> > b\n>\n> \\# c\n\nd"},
		{name: "a rule", in: "a\n----\nb\n------  ", want: "a\n\n---\n\nb\n\n---"},
		{name: "a note", in: "<note tip>\nBe **careful**.\n\n  * one\n</note>\nafter",
			want: "> [!TIP]\n> Be **careful**.\n>\n> - one\n\nafter"},
		{name: "a note in a line", in: "<note>one line</note>", want: "> [!NOTE]\n> one line"},
		{name: "a note of an odd kind, one never closed", in: "<note odd>x</note>\n<note>y", want: "> [!NOTE]\n> x\n\n\\<note>y",
			lost: []string{"`<note>`, a plugin's syntax, is kept as text"}},
	})
}

func TestADokuWikisTables(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{
		{name: "a header, alignment", in: "^ Name ^ Value ^ Note ^\n| a |  1| x  |\n| b |  22|  y  |\nafter",
			want: "| Name | Value | Note |\n|---|--:|---|\n| a | 1 | x |\n| b | 22 | y |\n\nafter"},
		{name: "centred", in: "|  a  |\n|  b  |", want: "|  |\n|:-:|\n| a |\n| b |"},
		{name: "no header", in: "| a | b |\n| c |", want: "|  |  |\n|---|---|\n| a | b |\n| c |  |"},
		{name: "pipes in cells", in: "^ L ^\n| [[:other|O]] %%|%% {{wiki:logo.png?20|a}} |",
			want: "| L |\n|---|\n| [[dw/other\\|O]] \\| ![a\\|20](/_assets/logo.png) |"},
		{name: "merged cells and headers below", in: "^ A ^ B ^\n^ x | y |\n| ::: ||",
			want: "| A | B |\n|---|---|\n| **x** | y |\n|  |  |",
			lost: []string{"`:::` or `||`, a merged table cell, is an empty cell", "`^`, a header cell outside a table's first row, is a bold cell"}},
	})
}

func TestADokuWikisFootnotesAndLiteralText(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{
		{name: "footnotes", in: "a((note //x//)) b(( two ))", want: "a[^1] b[^2]\n\n[^1]: note *x*\n\n[^2]: two"},
		{name: "nowiki", in: "%%**x** [y] # z%% <nowiki>//z// _a_ $1$</nowiki>", want: `\*\*x\*\* \[y\] # z //z// \_a\_ \$1\$`},
		{name: "a literal line's start", in: "%%- not a list%%", want: `\- not a list`},
	})
}

func TestWhatMarkdownWouldMisreadInADokuWikiIsEscaped(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{
		{name: "a heading", in: "# not a heading", want: `\# not a heading`},
		{name: "list items", in: "- not\n+ a\n1. list\n2) either", want: "\\- not\n\\+ a\n1\\. list\n2\\) either"},
		{name: "underlines, a definition", in: "a\n===\nb\n---\n: c", want: "a\n\\===\nb\n\\---\n\\: c"},
		{name: "emphasis", in: "a_b snake_case _x_ *y* 5 * 3 ***z***", want: `a_b snake_case \_x\_ \*y\* 5 * 3 **\*z**\*`},
		{name: "code, math, strike, links", in: "`t` $a$ ~x~ [l](u) [x]", want: "\\`t\\` \\$a$ \\~x~ \\[l\\](u) \\[x\\]"},
		{name: "a sign once", in: "~/home costs $5 [", want: "~/home costs $5 ["},
		{name: "html, entities, mentions", in: "<!-- c --> <del>d</del> &amp; @alice a@b.c (@bo) a<b",
			want: `\<!-- c --> <del>d</del> \&amp; \@alice a@b.c (\@bo) a\<b`},
		{name: "plugins", in: "<WRAP center>x</WRAP> ~~NOTOC~~ {{tag>a b}}", want: `\<WRAP center>x\</WRAP> \~\~NOTOC\~\~ {{tag\>a b}}`,
			lost: []string{"`<WRAP>`, a plugin's syntax, is kept as text", "`{{tag>…}}`, a plugin's syntax, is kept as text",
				"`~~NOTOC~~`, a plugin's or DokuWiki's instruction, is kept as text"}},
		{name: "smileys stay", in: ":-) 8-) ;-)", want: ":-) 8-) ;-)"},
	})
}

func TestAnImageAsALinksTextIsOneOutsideTheWiki(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{
		{name: "external", in: "[[https://example.com|{{wiki:logo.png}}]]", want: "[![](/_assets/logo.png)](https://example.com)"},
	})
}

func TestARuleOnAPagesFirstLineIsNoFrontmatter(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{"pages/a.txt": "----\nx\n----\n"})
	if got, want := page(t, plan, "dw/a"), "# a\n\n---\n\nx\n\n---\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// dokuRendered: line converted on the page wiki:syntax, rendered as a
// page is (wikilinks and mentions on).
func dokuRendered(t *testing.T, line string) (string, string) {
	t.Helper()
	md, _ := dokuLine(t, line)
	env := &render.Env{HeadingIDs: render.HeadingNoID,
		Wikilink: func(inner string) (string, string, string) { return `<a class="wikilink">`, inner, "</a>" },
		Mention:  func(string) (bool, bool) { return true, false }}
	return md, render.Markdown(md, env, false)
}

// dokuWithin fails when f runs longer than d (a bound far above what f
// takes, so only a hang or a quadratic loop fails it).
func dokuWithin(t *testing.T, name string, d time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		t.Errorf("%s: still running after %v", name, d)
	}
}

func TestNoRawHTMLComesOfADokuWikisText(t *testing.T) {
	for _, in := range []string{
		"====== <img src=x onerror=alert(1)> ======",           // a heading
		"[[https://x.org|<img src=x onerror=alert(1)>]]",       // an external link's text
		"[[\\\\share\\x|<img src=x onerror=alert(1)>]]",        // a Windows share's text
		"[[foo>bar|<img src=x onerror=alert(1)>]]",             // an unknown shortcut's text
		"{{https://x.org/a.pdf|<img src=x onerror=alert(1)>}}", // a file's caption
		"text <img\nsrc=x onerror=alert(1)>",                   // a tag over two lines
		"<div\nonmouseover=alert(1)>x</div>",                   // an HTML block's start
		"<del onmouseover=alert(1)>x</del>",                    // a kept tag with attributes
	} {
		if md, html := dokuRendered(t, in); strings.Contains(html, "<img") || strings.Contains(html, "<div") || strings.Contains(html, "<del ") {
			t.Errorf("%q: raw HTML on the page\nmd   %q\nhtml %s", in, md, html)
		}
	}
}

func TestADokuWikisTextMakesNoZonewikiSyntax(t *testing.T) {
	for _, in := range []string{
		"====== @bob $x$ [[a]] ======",     // a heading: DokuWiki shows it as text
		"[[wiki:syntax|@bob $x$ *y* `z`]]", // a wikilink's text
		"[[https://x.org|@bob $x$ *y*]]",   // a link's text
		"{{https://x.org/a.png|@bob $x$}}", // an image's caption
		"{{https://x.org/a.png|a|300}}",    // a caption that reads as a width
	} {
		md, html := dokuRendered(t, in)
		for _, bad := range []string{`class="mention"`, "math", "<em>", "<code>", `class="wikilink">a<`, "width:300px"} {
			if strings.Contains(html, bad) {
				t.Errorf("%q: %s on the page\nmd   %q\nhtml %s", in, bad, md, html)
			}
		}
	}
}

func TestAFenceLineInADokuWikiStaysText(t *testing.T) {
	for _, in := range []string{"~~~\n  * a list\n==== A heading ====", "$$\n  * a list"} {
		if md, html := dokuRendered(t, in); !strings.Contains(html, "<li>a list</li>") {
			t.Errorf("%q: the rest of the page swallowed\nmd   %q\nhtml %s", in, md, html)
		}
	}
}

func TestADokuWikiPageWithABOMKeepsItsHeading(t *testing.T) {
	plan := dokuConvert(t, false, map[string]string{"pages/b.txt": "\ufeff====== BOM Title ======\ntext\n"})
	if got := page(t, plan, "dw/b"); !strings.HasPrefix(got, "# BOM Title\n") {
		t.Errorf("got %q", got)
	}
}

func TestTheConvertersMarksInADokuWikiPageAreText(t *testing.T) {
	for _, in := range []string{"%%\uE0000\uE001%%", "''\uE0020\uE003''"} {
		dokuWithin(t, strings.ToValidUTF8(in, "?"), 5*time.Second, func() { dokuLine(t, in) })
	}
}

func TestLongDokuWikiInputsConvertInLinearTime(t *testing.T) {
	for name, in := range map[string]string{
		// Each a second or so if quadratic at a tenth of the size: minutes here.
		"200,000 unclosed <note> lines": strings.Repeat("<note>\n", 200000),
		"4 MB of [ without ]":           strings.Repeat("[a", 2000000),
	} {
		dokuWithin(t, name, 20*time.Second, func() { dokuLine(t, in) })
	}
}

func TestAShortHeaderRowIsPadded(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{{name: "short header", in: "^ A ^\n| 1 | 2 |", want: "| A |  |\n|---|---|\n| 1 | 2 |"}})
}

func TestAnUnclosedCodeBlockIsText(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{{name: "unclosed", in: "<code>\nx", want: "\\<code>\nx",
		lost: []string{"`<code>`, never closed, is kept as text"}}})
}
