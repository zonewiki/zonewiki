package mdimport

import (
	"errors"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"zonewiki/internal/render"
)

// dokuFixture: a small DokuWiki's data/ folder: a start page, a namespace
// wiki with its start, a page with sections and one without a heading
// below, a namespace ns2 started by ns2:ns2, and media.
var dokuFixture = map[string]string{
	"pages/start.txt":         "====== Home ======\nWelcome.\n",
	"pages/other.txt":         "====== Other ======\n",
	"pages/wiki/start.txt":    "====== Wiki ======\n",
	"pages/wiki/syntax.txt":   "====== Formatting Syntax ======\n===== Links and more =====\n",
	"pages/wiki/sub/deep.txt": "deep text\n",
	"pages/ns2/ns2.txt":       "====== Ns2 ======\n",
	"media/wiki/logo.png":     "png",
	"media/doc.pdf":           "pdf",
	"media/unused.png":        "png",
}

// dokuConvert: the plan of the DokuWiki of these files (beside
// dokuFixture's unless alone), into the folder dw.
func dokuConvert(t *testing.T, alone bool, files map[string]string) *Plan {
	t.Helper()
	fsys := fstest.MapFS{}
	if !alone {
		for name, text := range dokuFixture {
			fsys[name] = &fstest.MapFile{Data: []byte(text)}
		}
	}
	for name, text := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(text)}
	}
	o := options()
	o.Folder = "dw"
	plan, err := Convert(fsys, o)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// dokuLine: what the line becomes in the page wiki:syntax (a block's
// blank line after the headings above it gone), and the plan.
func dokuLine(t *testing.T, line string) (string, *Plan) {
	t.Helper()
	plan := dokuConvert(t, false, map[string]string{"pages/wiki/syntax.txt": dokuFixture["pages/wiki/syntax.txt"] + line + "\n"})
	text := page(t, plan, "dw/wiki/syntax")
	text = strings.TrimPrefix(strings.TrimPrefix(text, "# Formatting Syntax\n## Links and more\n"), "\n")
	return strings.TrimSuffix(text, "\n"), plan
}

func TestADokuWikiIsToldByItsPages(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{
		"data/pages/a.txt":     "{{p.png}}\n",
		"data/media/p.png":     "png",
		"data/attic/a.1.txt":   "old",
		"data/meta/a.meta":     "x",
		"conf/local.md":        "# not a page\n",
		"data/cache/x/y.xhtml": "<p>cached</p>",
		"lib/tpl/x/readme.txt": "x",
	})
	if plan.Report.Source != DokuWiki || len(plan.Pages) != 1 || plan.Pages[0].Slug != "dw/a" {
		t.Fatalf("%v %v", plan.Report.Source, plan.Pages)
	}
	if want := []File{{Src: "data/media/p.png", Name: "p.png"}}; !reflect.DeepEqual(plan.Files, want) {
		t.Errorf("files %v", plan.Files)
	}
	if want := []string{"`data/attic/`: the pages' older versions, their history in the DokuWiki"}; !reflect.DeepEqual(plan.Report.LeftOut, want) {
		t.Errorf("left out %q", plan.Report.LeftOut)
	}
	if !strings.Contains(plan.Index.Text, "Imported from a DokuWiki: 1 page.") {
		t.Errorf("index %q", plan.Index.Text)
	}
	for _, files := range []map[string]string{
		{"pages/a.md": "# A\n"},
		{"notes/a.txt": "x", "a.md": "# A\n"},
	} {
		if plan := convert(t, false, files); plan.Report.Source != Markdown {
			t.Errorf("%v: %v", files, plan.Report.Source)
		}
	}
}

func TestADokuWikisPagesAndNamespaces(t *testing.T) {
	fsys := map[string]string{
		"pages/start.txt":         "Welcome.\n",
		"pages/index.txt":         "y\n",
		"pages/con.txt":           "c\n",
		"pages/b%C3%BCcher.txt":   "====== Bücher ======\n",
		"pages/notes.html":        "<p>N</p>",
		"pages/wiki/index.txt":    "x\n",
		"pages/wiki/start.txt":    "====== Wiki ======\n",
		"pages/wiki/sub/deep.txt": "deep\n",
		"attic/start.1.txt":       "old",
	}
	plan := dokuConvert(t, true, fsys)
	var slugs []string
	for _, p := range plan.Pages {
		slugs = append(slugs, p.Slug)
	}
	want := []string{"dw/b-cher", "dw/con-", "dw/index-2", "dw/wiki/index-2", "dw/wiki/index", "dw/wiki/sub/deep"}
	if !reflect.DeepEqual(slugs, want) {
		t.Errorf("slugs %q", slugs)
	}
	if got := page(t, plan, "dw/wiki/sub/deep"); got != "# deep\n\ndeep\n" {
		t.Errorf("a page without a heading: %q", got)
	}
	if got := page(t, plan, "dw/b-cher"); got != "# Bücher\n" {
		t.Errorf("a heading: %q", got)
	}
	wantRenamed := []string{
		"`pages/con.txt` → `dw/con-` (not a name a page may have)",
		"`pages/index.txt` → `dw/index-2` (the folder's index page has the name)",
		"`pages/wiki/index.txt` → `dw/wiki/index-2` (another has the name)",
	}
	if !reflect.DeepEqual(plan.Report.Renamed, wantRenamed) {
		t.Errorf("renamed %q", plan.Report.Renamed)
	}
	wantIndex := "# Dw\n\nWelcome.\n\nImported from a DokuWiki: 6 pages.\n\n## Pages\n\n" +
		"- [[dw/b-cher|bücher]]\n- [[dw/con-|con]]\n- [[dw/index-2|index]]\n" +
		"- [[dw/wiki/index-2|wiki:index]]\n- [[dw/wiki/index|wiki:start]]\n- [[dw/wiki/sub/deep|wiki:sub:deep]]\n"
	if !strings.HasPrefix(plan.Index.Text, wantIndex) {
		t.Errorf("index:\n%s\nwant it to start\n%s", plan.Index.Text, wantIndex)
	}
	if !strings.Contains(plan.Index.Text, "- `pages/notes.html`: not a DokuWiki page\n") {
		t.Errorf("left out %q", plan.Report.LeftOut)
	}
	if plan := dokuConvert(t, false, nil); !strings.HasPrefix(plan.Index.Text, "# Home\nWelcome.\n\nImported from a DokuWiki: 5 pages.") {
		t.Errorf("the start page's heading is the index's title: %q", plan.Index.Text)
	}
}

func TestADokuWikisLinksToItsPages(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"[[:other]]", "[[dw/other|Other]]"},
		{"[[..:other]]", "[[dw/other|Other]]"},
		{"[[.:sub:deep]]", "[[dw/wiki/sub/deep|deep]]"},
		{"[[Wiki:Sub:Deep|the text]]", "[[dw/wiki/sub/deep|the text]]"},
		{"[[wiki;sub;deep]]", "[[dw/wiki/sub/deep|deep]]"},
		{"[[wiki:]]", "[[dw/wiki/index|Wiki]]"},
		{"[[start]]", "[[dw/wiki/index|Wiki]]"},
		{"[[ns2:]]", "[[dw/ns2/ns2|Ns2]]"},
		{"[[:start]]", "[[dw/index|Home]]"},
		{"[[wiki:syntax#links_and_more]]", "[[dw/wiki/syntax#Links and more|Formatting Syntax › Links and more]]"},
		{"[[#links_and_more|here]]", "[[dw/wiki/syntax#Links and more|here]]"},
		{"[[:other#no_such]]", "[[dw/other#no such|Other › no such]]"},
	} {
		if got, plan := dokuLine(t, c.in); got != c.want || len(plan.Report.Missing) != 0 {
			t.Errorf("%s → %s, want %s (missing %q)", c.in, got, c.want, plan.Report.Missing)
		}
	}
	for _, c := range []struct{ in, want string }{
		{"[[other]]", "[[dw/wiki/other|other]]"}, // no ":": in the page's own namespace
		{"[[sub:deep]]", "[[dw/sub/deep|sub:deep]]"},
		{"[[My Page#a_b|x]]", "[[dw/wiki/my_page#a b|x]]"},
	} {
		got, plan := dokuLine(t, c.in)
		want := []string{"`pages/wiki/syntax.txt`: `" + c.in + "` finds no page"}
		if got != c.want || !reflect.DeepEqual(plan.Report.Missing, want) {
			t.Errorf("%s → %s, want %s (missing %q)", c.in, got, c.want, plan.Report.Missing)
		}
	}
}

func TestADokuWikisLinksElsewhere(t *testing.T) {
	for _, c := range []struct{ in, want, lost string }{
		// A URL is taken as written, whatever stands in it.
		{"[[https://x.org/%%a b)<c>%%/''d''\\e((f))|''t'']]", "[`t`](https://x.org/%%a%20b%29%3Cc%3E%%/''d''%5Ce%28%28f%29%29)", ""},
		{"{{https://x.org/<nowiki>a</nowiki>.png|t}}", "![t](https://x.org/%3Cnowiki%3Ea%3C/nowiki%3E.png)", ""},
		{"[[wp>%%a%%|t]] [[google>''a''|t]]", "[t](https://en.wikipedia.org/wiki/%%a%%) [t](https://www.google.com/search?q=%27%27a%27%27)", ""},
		{"https://x.org/%%a%%b, %%*c*%% (https://x.org)%%*d*%%", "<https://x.org/%%a%%b>, \\*c\\* (<https://x.org>)\\*d\\*", ""},
		{"https://x.org/a?b=c&d=%20e_f~g#h", "<https://x.org/a?b=c&d=%20e_f~g#h>", ""},
		{"[[https://example.com/a b|Ex]]", "[Ex](https://example.com/a%20b)", ""},
		{"[[https://example.com]]", "<https://example.com>", ""},
		{"[[www.example.com]]", "<http://www.example.com>", ""},
		{"[[someone@example.com]]", "<mailto:someone@example.com>", ""},
		{"[[mailto:someone@example.com|mail]]", "[mail](mailto:someone@example.com)", ""},
		{"[[wp>Main Page]]", "[Main Page](https://en.wikipedia.org/wiki/Main%20Page)", ""},
		{"[[doku>syntax|DW]]", "[DW](https://www.dokuwiki.org/syntax)", ""},
		{"[[google>two words]]", "[two words](https://www.google.com/search?q=two+words)", ""},
		{"[[amazon>0123]]", "[0123](https://www.amazon.com/dp/0123)", ""},
		{"[[foo>bar]]", `foo\>bar`, "a link by a shortcut Zonewiki doesn't know, is its text"},
		{`[[\\server\share|S]]`, "S", "a link to a Windows share, is its text"},
		{"[[:other|{{wiki:logo.png}}]]", "[[dw/other|Other]]", "an image as a link's text, is a link"},
		{"[[wiki:syntax|''`[`'']]", "[[dw/wiki/syntax|``` `` ```]]", ""},
		{"[[:other|x(({{wiki:logo.png}}))]]", "[[dw/other|x]][^1]\n\n[^1]: ![](/_assets/logo.png)", ""},
		{"[[x://a_`]] [[https://x.org/`a]]", "[x://a\\_\\`](x://a_%60) <https://x.org/%60a>", ""},
		{"see www.example.com/a_b, //www.x.org// (www.x.org)", "see [www.example.com/a\\_b](http://www.example.com/a_b), *[www.x.org](http://www.x.org)* ([www.x.org](http://www.x.org))", ""},
		{"www.x.org/''X'' www.x.org/[[:other|T]] www.x.org/((n))", "[www.x.org/](http://www.x.org/)`X` [www.x.org/](http://www.x.org/)[[dw/other|T]] [www.x.org/](http://www.x.org/)[^1]\n\n[^1]: n", ""},
		{"[[:other|www.x.org]] [[https://x.org|www.y.org]]", "[[dw/other|www\\.x.org]] [www.y.org](https://x.org)", ""},
		// After its host only a port and a path go on in an address.
		{"www.x.org's „www.x.org“ www.x.org–b www.x.org… www.x.org\u00a0b", "[www.x.org](http://www.x.org)'s „[www.x.org](http://www.x.org)“ [www.x.org](http://www.x.org)–b [www.x.org](http://www.x.org)… [www.x.org](http://www.x.org)\u00a0b", ""},
		{"http://x.org's „http://x.org“ http://x.org–b http://x.org… http://x.org\u00a0b", "<http://x.org>'s „<http://x.org>“ <http://x.org>–b <http://x.org>… <http://x.org>\u00a0b", ""},
		{"**www.x.org**x **http://x.org**x //see http://x.org// //http://x.org/a//", "**[www.x.org](http://www.x.org)**x **<http://x.org>**x *see <http://x.org>* *<http://x.org/a>*", ""},
		{"www.x.org,b http://x.org;b http://x.org:b http://x.org=b http://x.org(b) http://x.org&b", "[www.x.org](http://www.x.org),b <http://x.org>;b <http://x.org>:b <http://x.org>=b <http://x.org>(b) <http://x.org>\\&b", ""},
		{"www.x.org:80/a www.x.org?b http://x.org:80,b http://x.org#a|b http://bücher.de/ü", "[www.x.org:80/a](http://www.x.org:80/a) [www.x.org?b](http://www.x.org?b) <http://x.org:80>,b <http://x.org#a|b> <http://bücher.de/ü>", ""},
		{"http://localhost:8080/a http://my_nas/a ftp://me:p,w@x.org/a http:///a file:///a//b //Note://%%a_b@c%%", "<http://localhost:8080/a> <http://my_nas/a> <ftp://me:p,w@x.org/a> <http:///a> file:///a//b *Note:*a\\_b\\@c", ""},
		{`www.x.org\\ b http://x.org\\ b www.x.org/a\\ b http://x.org/a\\ b http://x.org/a\\b http://x.org/a\\`, `[www.x.org](http://www.x.org)<br>b <http://x.org><br>b [www.x.org/a](http://www.x.org/a)<br>b <http://x.org/a><br>b <http://x.org/a\\b> <http://x.org/a><br>`, ""},
		{`((www.x.org/a\\))`, "[^1]\n\n[^1]: [www.x.org/a](http://www.x.org/a)<br>", ""},
		// The page's "%%" and its lines see the same addresses.
		{"a www.x.org/%%a_b%% http://x.org%%*b*%% www.x.org,%%*c*%%", "a [www.x.org/%%a\\_b%%](http://www.x.org/%%a_b%%) <http://x.org>\\*b\\* [www.x.org](http://www.x.org),\\*c\\*", ""},
		{"a+www.x.org a%www.x.org a~www.x.org a#www.x.org a=www.x.org a&www.x.org", "a+www\\.x.org a%www\\.x.org a\\~www\\.x.org a\\#www\\.x.org a=www\\.x.org a\\&www\\.x.org", ""},
		{"[[abcdefghijklmnopqrstuvwxyzabcdefg://a]]", "[abcdefghijklmnopqrstuvwxyzabcdefg://a](abcdefghijklmnopqrstuvwxyzabcdefg://a)", ""},
		{"[[foo>x| b ]]", "b", "a link by a shortcut Zonewiki doesn't know, is its text"},
	} {
		got, plan := dokuLine(t, c.in)
		var lost []string
		if c.lost != "" {
			lost = []string{"`pages/wiki/syntax.txt`: " + code(c.in) + ", " + c.lost}
		}
		if got != c.want || !reflect.DeepEqual(plan.Report.Lost, lost) {
			t.Errorf("%s → %s, want %s (lost %q)", c.in, got, c.want, plan.Report.Lost)
		}
	}
}

func TestADokuWikisMedia(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"{{logo.png}}", "![](/_assets/logo.png)"},
		{"{{wiki:logo.png?200|The logo}}", "![The logo|200](/_assets/logo.png)"},
		{"{{ wiki:logo.png?200x100&nolink }}", "![|200](/_assets/logo.png)"},
		{"{{wiki:logo.png?linkonly}}", "[logo.png](/_assets/logo.png)"},
		{"{{ :doc.pdf |The doc}}", "[The doc](/_assets/doc.pdf)"},
		{"{{..:doc.pdf}}", "[doc.pdf](/_assets/doc.pdf)"},
		{"{{https://example.com/x.png?50}}", "![|50](https://example.com/x.png)"},
		{"{{https://example.com/x.zip}}", "[x.zip](https://example.com/x.zip)"},
	} {
		if got, plan := dokuLine(t, c.in); got != c.want || len(plan.Report.Missing) != 0 {
			t.Errorf("%s → %s, want %s (missing %q)", c.in, got, c.want, plan.Report.Missing)
		}
	}
	for _, c := range []struct{ in, want string }{
		{"{{:ns:interviews:Bob_Interview.mp4|Bob Martin}}", "Bob Martin (missing file: `ns/interviews/bob_interview.mp4`)"},
		{"{{ nowhere.png?200&nolink |*A* pic}}", "\\*A\\* pic (missing file: `wiki/nowhere.png`)"},
		{"[[https://example.com|{{:nowhere.png|A pic}}]]", "[A pic (missing file: `nowhere.png`)](https://example.com)"},
		{"| {{:nowhere.png|a|b}} |", "|  |\n|---|\n| a&#124;b (missing file: `nowhere.png`) |"},
		{"{{:nowhere.png| a }}", "a (missing file: `nowhere.png`)"},
		{"{{:nowhere.png|''m'' x((note))}}", "`m` x (missing file: `nowhere.png`)[^1]\n\n[^1]: note"},
		{"{{:''x''%%y%%.png|a}}", "a (missing file: `x_y_.png`)"},
		// What names no file stays as written.
		{"{{ }}", "{{ }}"},
		{"{{?200|a}}", "{{?200&#124;a}}"},
	} {
		if got, plan := dokuLine(t, c.in); got != c.want || len(plan.Report.Missing) != 1 {
			t.Errorf("%s → %s, want %s (missing %q)", c.in, got, c.want, plan.Report.Missing)
		}
	}
	// The report names the reference as written, on one line.
	_, plan := dokuLine(t, "{{x.png|''m'' %%b\nc%%}} [[:nope|''m'' <nowiki>b</nowiki>]]")
	if want := []string{"`pages/wiki/syntax.txt`: `[[:nope|''m'' <nowiki>b</nowiki>]]` finds no page",
		"`pages/wiki/syntax.txt`: `{{x.png|''m'' %%b c%%}}` finds no file"}; !reflect.DeepEqual(plan.Report.Missing, want) {
		t.Errorf("missing %q", plan.Report.Missing)
	}
	got, plan := dokuLine(t, "{{nowhere.png}} {{wiki:logo.png}} {{:doc.pdf}}")
	if got != "(missing file: `wiki/nowhere.png`) ![](/_assets/logo.png) [doc.pdf](/_assets/doc.pdf)" {
		t.Errorf("got %s", got)
	}
	if want := []string{"`pages/wiki/syntax.txt`: `{{nowhere.png}}` finds no file"}; !reflect.DeepEqual(plan.Report.Missing, want) {
		t.Errorf("missing %q", plan.Report.Missing)
	}
	if want := []File{{Src: "media/doc.pdf", Name: "doc.pdf"}, {Src: "media/wiki/logo.png", Name: "logo.png"}}; !reflect.DeepEqual(plan.Files, want) {
		t.Errorf("files %v", plan.Files)
	}
	if want := []string{"`media/unused.png`: no page links to it"}; !reflect.DeepEqual(plan.Report.LeftOut, want) {
		t.Errorf("left out %q", plan.Report.LeftOut)
	}
}

func TestADokuWikisHeadings(t *testing.T) {
	got, _ := dokuLine(t, "======= Seven =======\n==== Three ====\n=== Four ===\n  == Five ==  \n== ==\n"+
		"== www.x.org and https://x.org:80/a ==\n== www.x.org/<b> ==")
	if want := "# Seven\n### Three\n#### Four\n##### Five\n== ==\n" +
		"##### www.x.org and https://x.org:80/a\n##### www.x.org/\\<b\\>"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	plan := dokuConvert(t, true, map[string]string{"pages/a.txt": "x\n== www.x.org ==\n"})
	if got, want := page(t, plan, "dw/a"), "# www.x.org\n\nx\n##### www.x.org\n"; got != want {
		t.Errorf("a title on top: got %q, want %q", got, want)
	}
}

func TestADokuWikisInlineFormatting(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"**bold** //it// ''mono'' __under__", "**bold** *it* `mono` <u>under</u>"},
		{"see https://example.com/a//b and //x//", "see <https://example.com/a//b> and *x*"},
		{"[[https://example.com/a//b|x]] //y//", "[x](https://example.com/a//b) *y*"},
		{"// spaced // ** out **", " *spaced*   **out** "},
		{"''//as `written`//''", "`` //as `written`// ``"},
		{"<del>d</del> <sup>2</sup> <sub>i</sub>", "<del>d</del> <sup>2</sup> <sub>i</sub>"},
		{`a\\ b\\`, "a<br>b<br>"},
		{"''%%a*b%%'' ''a''''b'' x''%%%%''y", "`a*b` `ab` xy"},
		{"''a@b.c'' (''@b'') x''@b.c''", "`a@b.c` (`@b`) x<wbr>`@b.c`"},
		{"**a****b** //a////b// **a //b** c//", "**ab** *ab* **a *b** c*"},
		{"**a%% %%%% %%** b", "**a**   b"},
		// What comes out as text has no signs that pair with those around it.
		{"**a [[foo>x|b** ''c'']]''d''", "\\*\\*a b\\*\\* `cd`"},
		{`\\server`, `\\\\server`}, // no line break: two backslashes, each escaped
	} {
		if got, _ := dokuLine(t, c.in); got != c.want {
			t.Errorf("%s → %s, want %s", c.in, got, c.want)
		}
	}
}

func TestWhatADokuWikiTakesAsWrittenStaysSo(t *testing.T) {
	in := "<code>\n//x// [[a]]\n====== no ======\n</code>\n%%**x**%% <nowiki>//y//</nowiki>\n<file txt a.txt>\n{{b.png}}\n</file>"
	want := "```\n//x// [[a]]\n====== no ======\n```\n\n\\*\\*x\\*\\* //y//\n\n```txt a.txt\n{{b.png}}\n```"
	got, plan := dokuLine(t, in)
	if got != want || len(plan.Report.Missing) != 0 {
		t.Errorf("got\n%s\n(missing %q)", got, plan.Report.Missing)
	}
	if text := page(t, dokuConvert(t, true, map[string]string{"pages/a.txt": "<code>\n====== no ======\n</code>\n"}), "dw/a"); !strings.HasPrefix(text, "# a\n") {
		t.Errorf("a heading in code is no title: %q", text)
	}
}

func TestADokuWikisOddNames(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{
		"pages/a.txt":         "[[nowhere:]] [[:A__B]] [[:日本]] // // {{.x.png}} {{bad.bin|B}}\n",
		"pages/con/x.txt":     "x\n",
		"pages/100%.txt":      "y\n",
		"pages/.hidden/h.txt": "h\n",
		"pages/.h.txt":        "h\n",
		"media/.thumbs/x.png": "png",
		"media/.x.png":        "png",
		"media/bad.bin":       "bin", // there, but given no name in the uploads
	})
	var slugs []string
	for _, p := range plan.Pages {
		slugs = append(slugs, p.Slug)
	}
	if want := []string{"dw/100", "dw/a", "dw/con-/x"}; !reflect.DeepEqual(slugs, want) {
		t.Errorf("slugs %q", slugs)
	}
	if want := "# a\n\n[[dw/nowhere/index|nowhere:]] [[dw/a_b|:A\\_\\_B]] [[dw|:日本]] // // (missing file: `x.png`) {{bad.bin&#124;B}}\n"; page(t, plan, "dw/a") != want {
		t.Errorf("got %q", page(t, plan, "dw/a"))
	}
	if want := "`pages/con/` → `dw/con-/` (not a name a page may have)"; !reflect.DeepEqual(plan.Report.Renamed, []string{want}) {
		t.Errorf("renamed %q", plan.Report.Renamed)
	}
	if len(plan.Report.Missing) != 4 || len(plan.Files) != 0 || !reflect.DeepEqual(plan.Report.LeftOut, []string{"`media/bad.bin`: no name a file in the wiki can have"}) {
		t.Errorf("missing %q, files %v, left out %q", plan.Report.Missing, plan.Files, plan.Report.LeftOut)
	}
}

func TestAFolderWithNotesIsNoDokuWiki(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{
		"Home.md": "# Home\n", "Project.md": "# Project\n", "pages/todo.txt": "buy milk\n",
	})
	if plan.Report.Source != Markdown || len(plan.Pages) != 2 {
		t.Fatalf("%v %v", plan.Report.Source, plan.Pages)
	}
	if want := []string{"`pages/todo.txt`: no note links to it"}; !reflect.DeepEqual(plan.Report.LeftOut, want) {
		t.Errorf("left out %q", plan.Report.LeftOut)
	}
	// A whole install's own code may hold .md files: they aren't notes.
	plan = dokuConvert(t, true, map[string]string{"data/pages/a.txt": "a\n", "lib/plugins/x/README.md": "# X\n", "vendor/y/README.md": "# Y\n"})
	if plan.Report.Source != DokuWiki {
		t.Errorf("an install: %v", plan.Report.Source)
	}
	// Nor is a .md file a page uploaded as media, here or in its old versions.
	for _, base := range []string{"", "data/"} {
		plan = dokuConvert(t, true, map[string]string{base + "pages/a.txt": "a\n", base + "media/notes.md": "# N\n", base + "media_attic/old.1.md": "# O\n"})
		if plan.Report.Source != DokuWiki {
			t.Errorf("%q: media's .md: %v", base, plan.Report.Source)
		}
	}
}

func TestAnEncodedSlashInADokuWikiNameIsRenamed(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{"pages/a%2Fb.txt": "x\n", "pages/a/b.txt": "y\n", "pages/c%2Fd/e.txt": "z\n"})
	var slugs []string
	for _, p := range plan.Pages {
		slugs = append(slugs, p.Slug)
	}
	if want := []string{"dw/a-b-", "dw/a/b", "dw/c-d-/e"}; !reflect.DeepEqual(slugs, want) {
		t.Errorf("slugs %q", slugs)
	}
	want := []string{
		"`pages/a%2Fb.txt` → `dw/a-b-` (not a name a page may have)",
		"`pages/c%2Fd/` → `dw/c-d-/` (not a name a page may have)",
	}
	if !reflect.DeepEqual(plan.Report.Renamed, want) {
		t.Errorf("renamed %q", plan.Report.Renamed)
	}
}

func TestADokuWikiLinkIsDeaccentedAsItsIDs(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{"pages/ueber.txt": "====== Über ======\n", "pages/a.txt": "[[Über]] [[Straße]] [[Ça va]]\n"})
	if got, want := page(t, plan, "dw/a"), "# a\n\n[[dw/ueber|Über]] [[dw/strasse|Straße]] [[dw/ca_va|Ça va]]\n"; got != want {
		t.Errorf("got %q", got)
	}
}

func TestADokuWikiSectionIsFoundByItsAnchor(t *testing.T) {
	got, plan := dokuLine(t, "===== 1. Install v2.0 =====\n===== 42 =====\n===== Über uns =====\n[[#install_v20]] [[#section42]] [[#über_uns]]")
	want := "## 1. Install v2.0\n## 42\n## Über uns\n" +
		"[[dw/wiki/syntax#1. Install v2.0|1. Install v2.0]] [[dw/wiki/syntax#42|42]] [[dw/wiki/syntax#Über uns|Über uns]]"
	if got != want || len(plan.Report.Missing) != 0 {
		t.Errorf("got\n%s", got)
	}
}

// dokuBadMedia: a folder whose media/ can't be read.
type dokuBadMedia struct{ fstest.MapFS }

func (f dokuBadMedia) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == "media" {
		return nil, errors.New("permission denied")
	}
	return f.MapFS.ReadDir(name)
}

func TestAnUnreadableMediaFolderFailsTheImport(t *testing.T) {
	fsys := fstest.MapFS{"pages/a.txt": {Data: []byte("{{p.png}}\n")}, "media/p.png": {Data: []byte("png")}}
	if _, err := Convert(dokuBadMedia{fsys}, options()); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("err %v", err)
	}
	// readMedia itself, though the look for notes stops at it first.
	d := newDokuWiki(dokuBadMedia{fsys}, ".", &planner{o: options(), report: map[*[]string]map[string]bool{}})
	if _, err := d.readMedia(); err == nil {
		t.Error("an unreadable media/ taken for none")
	}
}

func TestADokuWikiLinksSlashAndTilde(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{"pages/a_b.txt": "x\n", "pages/c.txt": "[[a/b]]\n"})
	if got := page(t, plan, "dw/c"); got != "# c\n\n[[dw/a_b|a\\_b]]\n" {
		t.Errorf("a slash is no separator: %q", got)
	}
	if got, _ := dokuLine(t, "[[~sub]] [[~:deep]]"); got != `[[dw/wiki/syntax/sub|\~sub]] [[dw/wiki/syntax/deep|\~:deep]]` {
		t.Errorf("a tilde is below the page: %q", got)
	}
}

func TestADokuWikiPagesTitleIsItsHeading(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{
		"pages/x.txt": "===== Intro =====\ntext\n",
		"pages/y.txt": "text [[z]]\n===== Later =====\n",
		"pages/z.txt": "===== A <nowiki>**b**</nowiki> =====\n",
	})
	if got := page(t, plan, "dw/x"); got != "# Intro\ntext\n" {
		t.Errorf("a heading on top is the title: %q", got)
	}
	if got := page(t, plan, "dw/y"); got != "# Later\n\ntext [[dw/z|A <nowiki>\\*\\*b\\*\\*</nowiki>]]\n## Later\n" {
		t.Errorf("the first heading is the title: %q", got)
	}
}

func TestAnEncodedLineBreakInADokuWikiNameStaysEncoded(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{
		"pages/a%0A%0A<div onmouseover=alert(1)>.txt":         "x\n",
		"pages/n%0D%0A%0D%0A<div onmouseover=alert(2)>/c.txt": "y\n",
		"pages/b%E2%80%A9%0B.txt":                             "z\n",
	})
	env := &render.Env{Wikilink: func(inner string) (string, string, string) { return "<a>", "", "</a>" }}
	for _, p := range append(plan.Pages, plan.Index) {
		if html := render.Markdown(p.Text, env, false); strings.Contains(html, "<div") || strings.ContainsAny(p.Text, "\r\v\u2029") {
			t.Errorf("%s: md %q\nhtml %s", p.Slug, p.Text, html)
		}
	}
}

func TestAPageNamedStartOnlyEncodedIsNoStartPage(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{
		"pages/start.txt": "s1\n", "pages/%73tart.txt": "s2\n",
		"pages/ns/%73tart.txt": "x\n", "pages/ns/index.txt": "y\n",
	})
	slugs := map[string]bool{}
	for _, p := range plan.Pages {
		if slugs[p.Slug] {
			t.Errorf("two pages %s", p.Slug)
		}
		slugs[p.Slug] = true
	}
	if len(plan.Pages) != 3 || !strings.Contains(plan.Index.Text, "s1") {
		t.Errorf("pages %v, index %q", slugs, plan.Index.Text)
	}
}

func TestAHeadingHoldingLinesOfVerbatimTextLinksOnOneLine(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{
		"pages/z.txt": "===== a %%\n\n<div onmouseover=alert(1)>%% =====\n",
		"pages/w.txt": "====== b <nowiki>\n\n<div onmouseover=alert(2)></nowiki> ======\n",
		"pages/y.txt": "[[z#a_div_onmouseover_alert_1]] [[w]]\n\n===== c %%\n\n<div onmouseover=alert(3)>%% =====\n[[#c_div_onmouseover_alert_3]]\n",
	})
	env := &render.Env{Wikilink: func(inner string) (string, string, string) { return "<a>", "", "</a>" }}
	md := page(t, plan, "dw/y")
	if html := render.Markdown(md, env, false); strings.Contains(html, "<div") || strings.Count(md, "]]") != 3 {
		t.Errorf("md %q\nhtml %s", md, html)
	}
}

// TestADokuWikisLinksAreWrittenByLink: a DokuWiki link to a page of the
// import, and one to a page it hasn't, have their page part from
// Options.Link, the section after it.
func TestADokuWikisLinksAreWrittenByLink(t *testing.T) {
	fsys := fstest.MapFS{
		"pages/a.txt": {Data: []byte("====== A ======\n===== Sec =====\n[[#sec]] [[b]] [[gone#x_y]]\n")},
		"pages/b.txt": {Data: []byte("====== B ======\n")},
	}
	o := options()
	o.Folder = "dw"
	o.Link = func(slug string) (string, bool) { return "/dev/" + slug, true }
	plan, err := Convert(fsys, o)
	if err != nil {
		t.Fatal(err)
	}
	text := page(t, plan, "dw/a")
	for _, want := range []string{"[[/dev/dw/a#Sec|Sec]]", "[[/dev/dw/b|B]]", "[[/dev/dw/gone#x y|gone]]"} {
		if !strings.Contains(text, want) {
			t.Errorf("a = %q, want %s in it", text, want)
		}
	}
}

func TestAMissingFilesPathIsOnOneLine(t *testing.T) {
	plan := dokuConvert(t, true, map[string]string{"pages/a\nb/p.txt": "{{x.png}}\n"})
	if len(plan.Pages) != 1 || !strings.HasSuffix(plan.Pages[0].Text, "(missing file: `a b/x.png`)\n") {
		t.Errorf("got %q", plan.Pages)
	}
}

// What an import reads of a DokuWiki is told by its paths alone: its pages/
// and media/, in the data/ folder of a whole install too; of notes all.
func TestWhatIsReadOfAFolderIsToldByItsPaths(t *testing.T) {
	for name, c := range map[string]struct {
		files, reads, not []string
		attic             bool
	}{
		"its data folder": {[]string{"pages/a.txt", "attic/a.1.txt.gz"}, []string{"pages", "pages/a.txt", "media/p.png"}, []string{"cache/x", "pagesold/a.txt", "attic/a.1.txt.gz"}, true},
		"an install":      {[]string{"data/pages/a.txt", "lib/README.md"}, []string{"data/media/p.png"}, []string{"lib/README.md", "pages/a.txt"}, false},
		"notes":           {[]string{"pages/a.txt", "b.md"}, []string{"cache/x", "b.md"}, nil, false},
	} {
		l := LookAt(slices.Values(c.files))
		if l.Attic != c.attic {
			t.Errorf("%s: attic %v", name, l.Attic)
		}
		for _, p := range c.reads {
			if !l.Reads(p) {
				t.Errorf("%s: %s isn't read", name, p)
			}
		}
		for _, p := range c.not {
			if l.Reads(p) {
				t.Errorf("%s: %s is read", name, p)
			}
		}
	}
}

// The progress goes up from none to all but the last page, and its error
// ends the conversion, in either of its two runs over the pages.
func TestConvertTellsItsProgressAndEndsOnItsError(t *testing.T) {
	fsys := fstest.MapFS{"a.md": {Data: []byte("a")}, "b.md": {Data: []byte("b")}}
	var told []int
	stop, stopAt := errors.New("cancelled"), -1
	o := options()
	o.Progress = func(done, total int) error {
		if len(told) == stopAt {
			return stop
		}
		told = append(told, done, total)
		return nil
	}
	if _, err := Convert(fsys, o); err != nil || !reflect.DeepEqual(told, []int{0, 2, 0, 2, 1, 2, 1, 2}) {
		t.Errorf("%v, %v", told, err)
	}
	for _, stopAt = range []int{0, 6} { // in the first run, in the second
		told = nil
		if _, err := Convert(fsys, o); !errors.Is(err, stop) {
			t.Errorf("stopped at %d: %v", stopAt, err)
		}
	}
}
