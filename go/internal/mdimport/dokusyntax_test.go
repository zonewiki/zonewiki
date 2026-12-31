package mdimport

import (
	"fmt"
	"reflect"
	"regexp"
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
		{name: "items without text", in: "  * a\n    * \n    * %% %%\n    * %%\nb%%\n  - \n    - c",
			want: "- a\n  - b\n  1. c"},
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
		{name: "after literal text, after a lone \\r", in: "%%a%% <code>x</code>\r<file>y</file>", want: "a\n\n```\nx\n```\n\n```\ny\n```"},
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
		{name: "a code block in a note", in: "<note>\n<code>\nx\n\ny\n</code>\n</note>", want: "> [!NOTE]\n> ```\n> x\n>\n> y\n> ```"},
		{name: "a note of an odd kind, one never closed", in: "<note odd>x</note>\n<note>y", want: "> [!NOTE]\n> x\n\n\\<note\\>y",
			lost: []string{"`<note>`, a plugin's syntax, is kept as text"}},
		{name: "a note in a note's first line", in: "<note><note tip>x</note></note>", want: "\\<note\\>\\<note tip\\>x\\</note\\>\\</note\\>",
			lost: []string{"`<note>`, a plugin's syntax, is kept as text"}},
		{name: "in a later line", in: "<note>\n<note tip>x</note>", want: "\\<note\\>\n\n> [!TIP]\n> x",
			lost: []string{"`<note>`, a plugin's syntax, is kept as text"}},
	})
}

func TestADokuWikisTables(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{
		{name: "lines of literal text in a cell", in: "| %%a\nb%% | ''%%|\n%%'' |", want: "|  |  |\n|---|---|\n| a b | `\\| ` |"},
		{name: "a header, alignment", in: "^ Name ^ Value ^ Note ^\n| a |  1| x  |\n| b |  22|  y  |\nafter",
			want: "| Name | Value | Note |\n|---|--:|---|\n| a | 1 | x |\n| b | 22 | y |\n\nafter"},
		{name: "centred", in: "|  a  |\n|  b  |", want: "|  |\n|:-:|\n| a |\n| b |"},
		{name: "no header", in: "| a | b |\n| c |", want: "|  |  |\n|---|---|\n| a | b |\n| c |"},
		{name: "pipes in cells", in: "^ L ^\n| [[:other|O]] %%|%% {{wiki:logo.png?20|a}} |",
			want: "| L |\n|---|\n| [[dw/other\\|O]] &#124; ![a\\|20](/_assets/logo.png) |"},
		{name: "literal text after a URL's cell", in: "|http://x.org/a|%%b|c%%|", want: "|  |  |\n|---|---|\n| <http://x.org/a> | b&#124;c |"},
		{name: "merged cells and headers below", in: "^ A ^ B ^\n^ x | y |\n| ::: ||",
			want: "| A | B |\n|---|---|\n| **x** | y |\n|  |  |",
			lost: []string{"`:::` or `||`, a merged table cell, is an empty cell", "`^`, a header cell outside a table's first row, is a bold cell"}},
	})
}

func TestADokuWikisFootnotesAndLiteralText(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{
		{name: "footnotes", in: "a((note //x//)) b(( two ))", want: "a[^1] b[^2]\n\n[^1]: note *x*\n\n[^2]: two"},
		{name: "a footnote's start", in: "a((- b)) c((1. d))", want: "a[^1] c[^2]\n\n[^1]: \\- b\n\n[^2]: 1\\. d"},
		{name: "a footnote at a line's start", in: "((n)): text\n  * ((m)): b", want: "[^1]\\: text\n\n- [^2]\\: b\n\n[^1]: n\n\n[^2]: m"},
		{name: "a URL at a footnote's end", in: "((see https://en.wikipedia.org/wiki/A_(b))) ((https://x.org/a))b ((https://x.org/a(b))c",
			want: "[^1] [^2]b [^3]c\n\n[^1]: see <https://en.wikipedia.org/wiki/A_(b)>\n\n[^2]: <https://x.org/a>\n\n[^3]: <https://x.org/a(b>"},
		{name: "a footnote around a link", in: "((see [[https://x.org/a))b|c]])) d", want: "[^1] d\n\n[^1]: see [c](https://x.org/a%29%29b)"},
		{name: "a footnote of literal lines", in: "a((%%b\n\n- c%%))", want: "a[^1]\n\n[^1]: b  - c"},
		{name: "a footnote in a footnote", in: "((a ((b)) c))", want: "[^1] c))\n\n[^1]: a ((b"},
		{name: "never closed, in a URL", in: "https://x.org/a((b", want: "<https://x.org/a((b>"},
		{name: "a parenthesis more than it closes", in: "((https://x.org/a)))", want: "[^1])\n\n[^1]: <https://x.org/a>"},
		{name: "a line break at its end", in: "((a\\\\))", want: "[^1]\n\n[^1]: a<br>"},
		{name: "nowiki", in: "%%**x** [y] # z%% <nowiki>//z// _a_ $1$</nowiki>", want: `\*\*x\*\* \[y\] \# z //z// \_a\_ \$1\$`},
		{name: "a literal line's start", in: "%%- not a list%%", want: `\- not a list`},
		{name: "literal lines start no block", in: "  * x %%\n\n     - y\n\n      1. z\n\n        code\n\n     a\n     :-:\n\t===%%",
			want: "- x \n\n\\- y\n\n1\\. z\n\ncode\n\na\n\\:-:\n\\==="},
		{name: "literal blanks at a start", in: "%%     a%%\n  * %%     b%%\n>      c", want: "a\n\n- b\n\n> c"},
		{name: "after what looks like a URL's scheme", in: "//Note://%%*x*%%\n**b://%%[[c]]%%", want: "*Note:*\\*x\\*\n\\*\\*b://\\[\\[c\\]\\]"},
		{name: "after a URL that monospace, a footnote or bold ends", in: "''http://x.org/a''%%*b*%% ((http://x.org/a))%%*b*%% **http://x.org/a**%%*b*%%",
			want: "`http://x.org/a`\\*b\\* [^1]\\*b\\* **<http://x.org/a>**\\*b\\*\n\n[^1]: <http://x.org/a>"},
	})
	dokuWithin(t, "monospace in a footnote", 5*time.Second, func() {
		dokuBlocks(t, []dokuBlockCase{
			{name: "monospace in a footnote", in: "x((see ''code'' here))", want: "x[^1]\n\n[^1]: see `code` here"},
			{name: "much of it", in: "x((''a'' ''b'' ''c'' ''d'' ''e''))", want: "x[^1]\n\n[^1]: `a` `b` `c` `d` `e`"},
			{name: "in a link's text", in: "x(([[https://x.org|''c'']]))", want: "x[^1]\n\n[^1]: [`c`](https://x.org)"},
			{name: "in a missing file's caption", in: "x(({{missing.png|''c''}}))", want: "x[^1]\n\n[^1]: `c` (missing file: `wiki/missing.png`)"},
		})
	})
}

func TestWhatMarkdownWouldMisreadInADokuWikiIsEscaped(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{
		{name: "a heading", in: "# not a heading", want: `\# not a heading`},
		{name: "list items", in: "- not\n+ a\n1. list\n2) either", want: "\\- not\n\\+ a\n1\\. list\n2\\) either"},
		{name: "underlines, a definition", in: "a\n===\nb\n---\n: c", want: "a\n\\===\nb\n\\---\n\\: c"},
		{name: "a rule", in: "-- --\n--- --\n--\t-\n  * a\n  * -- --", want: "\\-- --\n\\--- --\n\\--\t-\n\n- a\n- \\-- --"},
		{name: "emphasis", in: "a_b snake_case _x_ *y* 5 * 3 ***z***", want: `a\_b snake\_case \_x\_ \*y\* 5 \* 3 **\*z**\*`},
		{name: "code, math, strike, links", in: "`t` $a$ ~x~ [l](u) [x]", want: "\\`t\\` \\$a\\$ \\~x\\~ \\[l\\](u) \\[x\\]"},
		{name: "a sign alone too", in: "~/home costs $5 [", want: `\~/home costs \$5 \[`},
		{name: "html, entities, mentions", in: "<!-- c --> <del>d</del> &amp; @alice a@b.c (@bo) a<b",
			want: `\<\!-- c --\> <del>d</del> \&amp; \@alice a\@b.c (\@bo) a\<b`},
		{name: "plugins", in: "<WRAP center>x</WRAP> ~~NOTOC~~ {{tag>a b}}", want: `\<WRAP center\>x\</WRAP\> \~\~NOTOC\~\~ {{tag\>a b}}`,
			lost: []string{"`<WRAP>`, a plugin's syntax, is kept as text", "`{{tag>…}}`, a plugin's syntax, is kept as text",
				"`~~NOTOC~~`, a plugin's or DokuWiki's instruction, is kept as text"}},
		{name: "smileys stay", in: ":-) 8-) ;-)", want: ":-) 8-) ;-)"},
		{name: "an address as text", in: "%%http://x.org www.x.org%% xhttp: www. awww.a.b svn://a/www.b.c",
			want: "http\\://x.org www\\.x.org xhttp: www. awww.a.b svn://a/www.b.c"},
		{name: "a missing file's caption", in: "{{x.png|- a}}\n\n  * {{x.png|1. b}}\n> {{x.png|: c}}\nd(({{x.png|+ e}}))",
			want: "\\- a (missing file: `wiki/x.png`)\n\n- 1\\. b (missing file: `wiki/x.png`)\n\n> \\: c (missing file: `wiki/x.png`)\n\nd[^1]\n\n[^1]: \\+ e (missing file: `wiki/x.png`)"},
		{name: "a tag alone", in: "<del>\nx\n</del>", want: "<del>&#32;\nx\n</del>&#32;"},
	})
}

func TestAnImageAsALinksTextIsOneOutsideTheWiki(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{
		{name: "external", in: "[[https://example.com|{{wiki:logo.png}}]]", want: "[![](/_assets/logo.png)](https://example.com)"},
		// A file's link would be one in a link, which markdown has none of.
		{name: "a file", in: "[[https://x.org|see {{:doc.pdf|D}}]]", want: "[see D](https://x.org)",
			lost: []string{"`{{:doc.pdf|D}}`, a file as a link's text, is its text"}},
		{name: "a link to an image", in: "[[https://x.org|{{wiki:logo.png?linkonly}}]]", want: "[logo.png](https://x.org)",
			lost: []string{"`{{wiki:logo.png?linkonly}}`, a file as a link's text, is its text"}},
	})
	if _, plan := dokuLine(t, "[[https://x.org|{{:doc.pdf|D}}]]"); len(plan.Files) != 0 {
		t.Errorf("a file no page links to is brought: %v", plan.Files)
	}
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
		"====== <img src=x onerror=alert(1)> ======",              // a heading
		"====== http://x.org/<img src=x onerror=alert(1)> ======", // an address in it
		"====== www.x.org/%%`%%<img src=x onerror=alert(1)> ======",
		"[[https://x.org|<img src=x onerror=alert(1)>]]",       // an external link's text
		"[[\\\\share\\x|<img src=x onerror=alert(1)>]]",        // a Windows share's text
		"[[foo>bar|<img src=x onerror=alert(1)>]]",             // an unknown shortcut's text
		"{{https://x.org/a.pdf|<img src=x onerror=alert(1)>}}", // a file's caption
		"text <img\nsrc=x onerror=alert(1)>",                   // a tag over two lines
		"<div\nonmouseover=alert(1)>x</div>",                   // an HTML block's start
		"<del onmouseover=alert(1)>x</del>",                    // a kept tag with attributes
		// A "\" before what is held aside: its own escape stays.
		`\%%<img src=x onerror=alert(1)>%%`,
		`\<nowiki><img src=x onerror=alert(1)></nowiki>`,
		`\''<img src=x onerror=alert(1)>''`,
		`====== \%%<img src=x onerror=alert(1)>%% ======`,
		`| \%%<img src=x onerror=alert(1)>%% |`,
		`  * \%%<img src=x onerror=alert(1)>%%`,
		`> \%%<img src=x onerror=alert(1)>%%`,
		`((\%%<img src=x onerror=alert(1)>%%))`,
		`\[[\\share\x|<img src=x onerror=alert(1)>]]`,
		`\[[foo>bar|<img src=x onerror=alert(1)>]]`,
		// The same "\" at a bare URL's end, which isn't escaped.
		`https://x.org/\[[foo>bar|<img src=x onerror=alert(1)>]]`,
		`https://x.org/\%%<img src=x onerror=alert(1)>%%`,
		`https://x.org/\{{missing.png|<img src=x onerror=alert(1)>}}`,
		// Text as written within a URL.
		`[[https://x.org/\%%<img src=x onerror=alert(1)>%%|a]]`,
		`{{https://x.org/\<nowiki><img src=x onerror=alert(1)></nowiki>|a}}`,
		"[[https://x.org/\t$x$<img src=x onerror=alert(1)>|a]]",
		`{{https://x.org/\[[foo>bar|<img src=x onerror=alert(1)>]]|a}}`,
		`[[wp>\%%<img src=x onerror=alert(1)>%%|a]]`,
		// A file the DokuWiki hasn't: its caption, escaped.
		`{{missing.png|<img src=x onerror=alert(1)>}}`,
		`[[https://x.org|{{missing.png|<img src=x onerror=alert(1)>}}]]`,
		// A code block's language with a backtick.
		"<code x`y>\n<img src=x onerror=alert(1)>\n</code>",
		"<code\t`>\n\n<img src=x onerror=alert(1)>\n\n</code>",
		"<file`>\n\n<img src=x onerror=alert(1)>\n\n</file>",
		// A "<" before a bare URL.
		`<javascript://%0aalert(1)>`,
		// A code block in a note: its lines in the note's quote too.
		"<note>\n<code>\n<img src=x onerror=alert(1)>\n</code>\n</note>",
		"<note tip>a <file>\n<img src=x onerror=alert(1)>\n</file> b</note>",
		// A tag the converter writes alone on a line: no HTML block of the
		// lines after it.
		"<del>\n<img src=x onerror=alert(1)//>\n</del>",
		"a\n\n\\\\\n<img src=x onerror=alert(1)//>",
		"> </sub>\n> <img src=x onerror=alert(1)//>",
		"  * <sup>\n<img src=x onerror=alert(1)//>",
		"((<del>))\n<img src=x onerror=alert(1)//>",
		// The same, its line's end in text as written.
		"<del>%%\n<img src=x onerror=alert(1)>%%",
		"\\\\ %%\n<img src=x onerror=alert(1)>%%",
		"<del>%%\r<img src=x onerror=alert(1)>%%",
		"  * <del>%%\n<img src=x onerror=alert(1)>%%",
		"> <del>%%\n<img src=x onerror=alert(1)>%%",
		"<note><del>%%\n<img src=x onerror=alert(1)>%%</note>",
		"((<del>%%\n<img src=x onerror=alert(1)>%%))",
		// Monospace that would end early: beside monospace, in a wikilink's
		// text, by a blank line in it.
		"''a''''`<img src=x onerror=alert(1)>''",
		"[[wiki:syntax|''[''<img src=x onerror=alert(1)>]]",
		"[[wiki:syntax|''[[''<img src=x onerror=alert(1)>]]",
		"[[wiki:syntax|''a]]b''<img src=x onerror=alert(1)>]]",
		"''%%\n\n<img src=x onerror=alert(1)>%%''",
		// The same across what comes out as text: an unknown shortcut, a
		// share, a missing file's caption.
		"''a''[[foo>x|''`<img src=x onerror=alert(1)>'']]",
		"[[foo>x|''a'']]''`<img src=x onerror=alert(1)>''",
		"[[foo>x|''a'']][[foo>x|''`<img src=x onerror=alert(1)>'']]",
		`''a''[[\\srv\x|''` + "`<img src=x onerror=alert(1)>'']]",
		"''a''{{nope.png|''`<img src=x onerror=alert(1)>''}}",
		"[[https://x.org|''a''{{nope.png|''`<img src=x onerror=alert(1)>''}}]]",
		// An address the renderer would link, up to the backtick after it.
		"www.x.org/''<img src=x onerror=alert(1)>''",
		"%%http://x.org/%%''<img src=x onerror=alert(1)>''",
		"<nowiki>https://x.org/</nowiki>''<img src=x onerror=alert(1)>''",
		"svn://a(http://x.org/''<img src=x onerror=alert(1)>''",
		"| %%ftp://x.org/%%''<img src=x onerror=alert(1)>'' |",
		"((%%http://x.org/%%''<img src=x onerror=alert(1)>''))",
		"[[foo>x|www.x.org/''<img src=x onerror=alert(1)>'']]",
		"{{nope.png|www.x.org/''<img src=x onerror=alert(1)>''}}",
		"[[foo>http://x.org/]]''<img src=x onerror=alert(1)>''",
		// A mail address from text into code.
		"a''@x.org<img src=x onerror=alert(1)>''",
		"**a**''b@x.org<img src=x onerror=alert(1)>''",
		"(a**''@x.org<img src=x onerror=alert(1)>''**",
		"a''b''**''@x.org<img src=x onerror=alert(1)>''**",
		// The address of two pieces of text.
		"ww%%w.x.org/%%''<img src=x onerror=alert(1)>''",
		"http%%://x.org/%%''<img src=x onerror=alert(1)>''",
		"http://%%x.org/%%''<img src=x onerror=alert(1)>''",
		"http:[[foo>x|//x.org/]]''<img src=x onerror=alert(1)>''",
		// A tag alone in a list item's lines, at any depth.
		"  * x %%\n\n     %%<del>%%\n     <img src=x onerror=alert(1)>%%",
		"  * x\n%%\n     %%<del>%%\n     <img src=x onerror=alert(1)>%%",
		"  * x %%\n\n     %%\\\\ %%\n     <img src=x onerror=alert(1)>%%",
		"  - x %%\n\n      %%<del>%%\n      <img src=x onerror=alert(1)>%%",
		"  * x\n    * y %%\n\n       %%<del>%%\n       <img src=x onerror=alert(1)>%%",
		"  * x %%\n\n\t%%<del>%%\n\t<img src=x onerror=alert(1)>%%",
		// A URL whose scheme makes no autolink.
		"[[x://a`]] ''<img src=x onerror=alert(1)>''",
		"[[abcdefghijklmnopqrstuvwxyzabcdefg://a`]] ''<img src=x onerror=alert(1)>''",
	} {
		md, html := dokuRendered(t, in)
		html = strings.ReplaceAll(strings.ReplaceAll(html, `<div class="footnotes"`, ""), `<div class="markdown-alert`, "")
		if strings.Contains(html, "<img") || strings.Contains(html, "<div") || strings.Contains(html, "<del ") || strings.Contains(html, `href="javascript`) {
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
		"| {{https://x.org/a.png|a|300}} |",
		"| {{https://x.org/a.png|a\\|300}} |",
		// Pieces of text that pair across what the converter writes.
		"[[https://x.org|a $b]] c$ d",
		"x://a$b c$",
		"https://x.org/\x01$x$", // a control character ends an autolink
		"$a x://b$c",
		"<del>a</del>@bob __u__@bob x\\\\ @bob",
		"%%a%%@bob [[https://x.org|y]]@bob",
		"[[x [[wiki:syntax]]",
		"{{missing.png|@bob $x$ *y* `z` [[a]]}}",
	} {
		md, html := dokuRendered(t, in)
		// The converter's own code span, a missing file's path.
		html = strings.Replace(html, "(missing file: <code>wiki/missing.png</code>)", "", 1)
		for _, bad := range []string{`class="mention"`, "math", "<em>", "<code>", `class="wikilink">a<`, "width:300px", `class="wikilink">x`} {
			if strings.Contains(html, bad) {
				t.Errorf("%q: %s on the page\nmd   %q\nhtml %s", in, bad, md, html)
			}
		}
	}
}

func TestADokuWikisLinkTextShowsAsWritten(t *testing.T) {
	for in, want := range map[string]string{
		"[[wiki:syntax|a &amp; <b>]]":   `|a &amp;amp; &lt;b&gt;</a>`,
		"[[wiki:syntax|a\\]]":           `|a\</a>`,
		"[[https://x.org|a\\]]":         `<a href="https://x.org" target="_blank" rel="noopener noreferrer">a\</a>`,
		"| {{wiki:logo.png|a|300}} |":   `alt="a|300" />`,
		"| {{wiki:logo.png?300|a\\}} |": `alt="a\" style="max-width:100%;width:300px"`,
		"see http://x.org/a_b. Then":    `see <a href="http://x.org/a_b" target="_blank" rel="noopener noreferrer">http://x.org/a_b</a>. Then`,
	} {
		if md, html := dokuRendered(t, in); !strings.Contains(html, want) {
			t.Errorf("%q: want %s\nmd   %q\nhtml %s", in, want, md, html)
		}
	}
}

func TestAWideDokuWikiTableIsPaddedOnlyInItsHeader(t *testing.T) {
	in := "|" + strings.Repeat("a|", 3000) + "\n" + strings.Repeat("|a|\n", 3000)
	if md, _ := dokuLine(t, in); len(md) > 10*len(in) {
		t.Errorf("%d bytes of markdown for a table of %d", len(md), len(in))
	}
}

// dokuHostilePieces: DokuWiki text that would make HTML or Zonewiki
// syntax if the converter let it through, or pair with another piece.
var dokuHostilePieces = []string{
	"<img src=x onerror=alert(1)>", `\`, "$", "@bob", "[[a]]", "[", "]", "<", "%%", "''", "**", "((", "))",
	"http://x.org/$a", "{{missing.png|", "}}",
	"$x", "#tag", "|", ">", "<nowiki>", "</nowiki>", "//", "__", "<del>", "</del>", `\\ `,
	"x://a", "{{missing.png}}", "<javascript:alert(1)>", "~~", "&amp;", "`", "*", "_", "!", "\uE002" + "0\uE003",
	"''a''", "((''a''))", "%%a\nb%%", ":",
	"www.x.org/", "%%http://x.org/%%", "[[foo>x|''`a'']]", `[[\\srv\x|''a'']]`, "{{nope.png|''`a''}}", "%%\n\n     %%",
}

// dokuHostileContexts: where a DokuWiki's text stands, %s the text.
var dokuHostileContexts = []string{
	"%s", "====== %s ======", "| %s |", "  * %s", "> %s", "((%s))", "<note>%s</note>",
	"[[https://x.org|%s]]", "[[wiki:syntax|%s]]", "{{https://x.org/a.pdf|%s}}",
	// Within a URL.
	`[[https://x.org/\%%%s%%|a]]`, `{{https://x.org/\<nowiki>%s</nowiki>|a}}`, `[[https://x.org/\''%s''|a]]`,
	`[[wp>\%%%s%%|a]]`, `[[google>\%%%s%%|a]]`, `[[mailto:a@b.org?s=\%%%s%%|a]]`, `https://x.org/\%%%s%% b`,
}

// No pair or triple of hostile pieces, in any place a DokuWiki's text
// stands, makes raw HTML, a mention, math or a wikilink the converter
// didn't write. Each context is one page of all its texts, a paragraph
// each; a page that fails is told apart text by text.
func TestNoPiecesOfADokuWikisTextMakeSyntaxTogether(t *testing.T) {
	var texts []string
	for _, a := range dokuHostilePieces {
		for _, b := range dokuHostilePieces {
			texts = append(texts, a+b)
		}
	}
	core := dokuHostilePieces[:16] // triples of these: of all, a minute
	for _, a := range core {
		for _, b := range core {
			for _, c := range core {
				texts = append(texts, a+b+c)
			}
		}
	}
	for _, ctx := range dokuHostileContexts {
		var page strings.Builder
		for _, x := range texts {
			page.WriteString(strings.ReplaceAll(ctx, "%s", x) + "\n\n")
		}
		if dokuHostileSyntax(t, page.String()) == "" {
			continue
		}
		for _, x := range texts {
			in := strings.ReplaceAll(ctx, "%s", x)
			if bad := dokuHostileSyntax(t, in); bad != "" {
				t.Errorf("%q: %s", in, bad)
				break
			}
		}
	}
}

// dokuHostileSyntax: what of HTML or Zonewiki syntax the page text makes
// that the converter didn't write, "" for none.
func dokuHostileSyntax(t *testing.T, text string) string {
	t.Helper()
	md, bad := "", ""
	dokuWithin(t, "hostile text", 10*time.Second, func() { md, _ = dokuLine(t, text) })
	if strings.ContainsAny(md, "\uE000\uE001\uE002\uE003") {
		bad = "a mark of the converter's"
	}
	env := &render.Env{HeadingIDs: render.HeadingNoID,
		Wikilink: func(inner string) (string, string, string) {
			if !wikilinkByConverterRE.MatchString(inner) {
				bad = "a wikilink [[" + inner + "]]"
			}
			return "<a>", "", "</a>"
		},
		Mention: func(string) (bool, bool) { return true, false }}
	html := render.Markdown(md, env, false)
	for _, s := range []string{"<img", `class="mention`, `class="math`, `href="javascript`, "<nowiki"} {
		if strings.Contains(html, s) {
			bad = s
		}
	}
	if bad != "" && len(text) < 200 {
		bad += fmt.Sprintf("\nmd   %q\nhtml %s", md, html)
	}
	return bad
}

// wikilinkByConverterRE: a wikilink the converter writes (PageWikilink
// to a page under dw/).
var wikilinkByConverterRE = regexp.MustCompile(`^dw/[^|]*\|`)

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

// A block of code parts the line, on the page and for its title alike.
func TestALineACodeBlockPartsIsNoTitle(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{"pages/p.txt": "== a <code>x</code> ==\n"})
	if got, want := page(t, plan, "dw/p"), "# p\n\n== a\n\n```\nx\n```\n\n\\==\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheConvertersMarksInADokuWikiPageAreText(t *testing.T) {
	for _, in := range []string{"%%\uE0000\uE001%%", "''\uE0020\uE003''"} {
		dokuWithin(t, strings.ToValidUTF8(in, "?"), 5*time.Second, func() { dokuLine(t, in) })
	}
}

func TestLongDokuWikiInputsConvertInLinearTime(t *testing.T) {
	// Eight times the input in about eight times the time, not 64: a ratio,
	// not a bound, so the race detector and a busy machine don't fail it.
	for name, in := range map[string]func(n int) string{
		"notes in notes":          func(n int) string { return strings.Repeat("<note>", n) + "x" + strings.Repeat("</note>", n) },
		"www. and no host":        func(n int) string { return strings.Repeat("www.1,", n) },
		"many www.":               func(n int) string { return strings.Repeat("www.", 2*n) },
		"URLs, no blank between":  func(n int) string { return strings.Repeat("http://a@b,", n) },
		"a long host, \\\\ after": func(n int) string { return "http://" + strings.Repeat("a.", 5*n) + strings.Repeat(`\\`, 5*n) },
		"unclosed <note> lines":   func(n int) string { return strings.Repeat("<note>\n", n) },
		"[ without ]":             func(n int) string { return strings.Repeat("[a", 10*n) },
		"a bare URL, .) after":    func(n int) string { return "http://a" + strings.Repeat(".)", 10*n) },
		"links to a section":      func(n int) string { return strings.Repeat("[[#a]] ", n) },
		":// with no scheme":      func(n int) string { return strings.Repeat("://", 5*n) },
		"unclosed (( and links":   func(n int) string { return strings.Repeat("((a [[b]] ", n) },
		"unclosed <code>, links":  func(n int) string { return strings.Repeat("<code> [[b]] ", n) },
		"unclosed <nowiki>, URLs": func(n int) string { return strings.Repeat("<nowiki> https://x.org/a ", n) },
		"unclosed <code>, %%":     func(n int) string { return strings.Repeat("<code> %%a%% ", n) },
		"<code without >":         func(n int) string { return strings.Repeat("<code ", n) },
		"<code before one >":      func(n int) string { return strings.Repeat("<code ", n) + "></code" },
		"unclosed links, mono":    func(n int) string { return strings.Repeat("''a [[b| ", n) },
		"unclosed files, links":   func(n int) string { return strings.Repeat("{{a|x [[b|y ", n) },
		"unclosed ((, mono":       func(n int) string { return strings.Repeat("((''a'' ", n) },
		"overlapping emphasis":    func(n int) string { return strings.Repeat("**a //b ", n) },
	} {
		small, large := dokuTime(t, in(5000)), dokuTime(t, in(40000))
		// A load that came between the two is no square: the shortest of
		// more runs of both, side by side, still is one.
		for i := 0; i < 5 && large > 24*small; i++ {
			small, large = min(small, dokuTime(t, in(5000))), min(large, dokuTime(t, in(40000)))
		}
		if large > 24*small {
			t.Errorf("%s: 8 times the input took %.0f times as long (%v, %v)", name, float64(large)/float64(small), small, large)
		}
	}
}

// dokuTime: the shortest of three conversions of line, each within a
// minute.
func dokuTime(t *testing.T, line string) time.Duration {
	t.Helper()
	best := time.Duration(1 << 62)
	for range 3 {
		dokuWithin(t, "a long line", time.Minute, func() {
			start := time.Now()
			dokuLine(t, line)
			best = min(best, time.Since(start))
		})
	}
	return best
}

func TestAShortHeaderRowIsPadded(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{{name: "short header", in: "^ A ^\n| 1 | 2 |", want: "| A |  |\n|---|---|\n| 1 | 2 |"}})
}

func TestAnUnclosedCodeBlockIsText(t *testing.T) {
	dokuBlocks(t, []dokuBlockCase{{name: "unclosed", in: "<code>\nx", want: "\\<code\\>\nx",
		lost: []string{"`<code>`, never closed, is kept as text"}}})
}

func TestALinkToAHeadingWithBracketsStaysAWikilink(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{
		"pages/z.txt": "===== a] <img src=x onerror=alert(1)> =====\n",
		"pages/y.txt": "[[z#a_img_src_x_onerror_alert_1|x]]\n",
	})
	md := page(t, plan, "dw/y")
	html := render.Markdown(md, &render.Env{Wikilink: func(inner string) (string, string, string) { return "<a>", "", "</a>" }}, false)
	if strings.Contains(html, "<img") || !strings.Contains(html, "<a>") {
		t.Errorf("md %q\nhtml %s", md, html)
	}
}
