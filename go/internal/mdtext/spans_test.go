package mdtext

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Code, and math with a [[ in it, are stashed for a token: a wikilink in
// them is no link to rewrite; everything comes back as written.
func TestMaskCode(t *testing.T) {
	t.Parallel()
	text := "see [[x]]\n```\n[[y]]\n```\n`[[z]]` and $[[m]]$ and $n$\na `b and \\$[[q]] costs $5\n"
	masked, stash := MaskCode(text)
	for _, hidden := range []string{"[[y]]", "[[z]]", "[[m]]"} {
		if strings.Contains(masked, hidden) {
			t.Errorf("%s not masked: %q", hidden, masked)
		}
	}
	for _, kept := range []string{"see [[x]]", "$n$", "a `b and \\$[[q]] costs $5"} {
		if !strings.Contains(masked, kept) {
			t.Errorf("%s masked: %q", kept, masked)
		}
	}
	for _, s := range []string{"[[y]]", "`[[z]]`", "$[[m]]$"} {
		if !slices.Contains(stash, s) {
			t.Errorf("%s not stashed: %q", s, stash)
		}
	}
	if got := UnmaskCode(masked, stash); got != text {
		t.Errorf("round trip %q", got)
	}
	// A token past the stash, or too long a number, stays as it is.
	for _, s := range []string{"\ue0007\ue001", "\ue00099999999999999999999\ue001"} {
		if got := UnmaskCode(s, stash); got != s {
			t.Errorf("UnmaskCode(%q) = %q", s, got)
		}
	}
}

// Inline math as the parser finds it: not in code, not at \$, not a price.
func TestInlineMathSpans(t *testing.T) {
	t.Parallel()
	line := "$a$ and `$b$` and \\$c$ and $$d$$"
	d := strings.Index(line, "$$d")
	cases := []struct {
		line string
		want [][3]int
	}{
		{line, [][3]int{{0, 3, 1}, {d, d + 5, 2}}},
		{"$5 and $10", nil},
		{"$x$1", nil},
		{"$ x$", nil},
		{"$a\\$b$", [][3]int{{0, 6, 1}}},
		{"$a\nb$", nil},
		{"`$a$` $b$", [][3]int{{6, 9, 1}}},
	}
	for _, c := range cases {
		if got := InlineMathSpans(c.line); !reflect.DeepEqual(got, c.want) {
			t.Errorf("InlineMathSpans(%q) = %v, want %v", c.line, got, c.want)
		}
	}
}

func TestMathFence(t *testing.T) {
	t.Parallel()
	cases := []struct {
		line         string
		opens, whole bool
	}{
		{"$$", true, false},
		{"   $$  \n", true, false},
		{"    $$", false, false}, // indented code
		{" \t$$", false, false},
		{"$$x^2$$", false, true},
		{"$$$$", false, false},
		{"$$ x", false, false},
		{"text", false, false},
	}
	for _, c := range cases {
		if opens, whole := MathFence(c.line); opens != c.opens || whole != c.whole {
			t.Errorf("MathFence(%q) = %v %v, want %v %v", c.line, opens, whole, c.opens, c.whole)
		}
	}
	for line, want := range map[string]bool{"x $$  \n": true, "$$": true, "$$x": false, "": false} {
		if got := MathFenceEnd(line); got != want {
			t.Errorf("MathFenceEnd(%q) = %v", line, got)
		}
	}
}

// A heading's id, and the one a [[Page#Section]] points at: the same
// letters, markdown and links taken off, code and math as their text.
func TestHeadingIDAndSectionAnchor(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Hello World!":  "hello-world",
		"  Café & Co  ": "café--co",
		"snake_case-x":  "snake_case-x",
		"1. Intro":      "1-intro",
		"":              "",
	} {
		if got := HeadingID(in); got != want {
			t.Errorf("HeadingID(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"**Bold** [[Page|label]] `a_b` $x_1$": "bold-label-a_b-x_1",
		"[[Page]] and [link](/x) _em_":        "page-and-link-em",
		"`` a ` b ``":                         "a--b",
		"Plain":                               "plain",
	} {
		if got := SectionAnchor(in); got != want {
			t.Errorf("SectionAnchor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPageTags(t *testing.T) {
	t.Parallel()
	if got := PageTags("---\ntags: [Work, home]\n---\n# T\n"); !reflect.DeepEqual(got, []string{"work", "home"}) {
		t.Errorf("tags %q", got)
	}
	if got := PageTags("# T\n\ntags: [x]\n"); got == nil || len(got) != 0 {
		t.Errorf("no frontmatter: %q", got)
	}
}

func TestTitleWords(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"my page": "My Page", "my_notes": "My_Notes", "it's 2nd": "It's 2nd", "it’s": "It’s",
		"élan vital": "Élan Vital", "a-b": "A-B", "": "", "ALL caps": "ALL Caps",
	} {
		if got := TitleWords(in); got != want {
			t.Errorf("TitleWords(%q) = %q, want %q", in, got, want)
		}
	}
}

// Small text helpers the layers above lean on.
func TestNameAndSpaceRunes(t *testing.T) {
	t.Parallel()
	for r, want := range map[rune]bool{'\\': true, '\n': true, '\x7f': true, 'a': false, '/': false, ' ': false} {
		if BadNameRune(r) != want {
			t.Errorf("BadNameRune(%q) != %v", r, want)
		}
	}
	for s, want := range map[string]bool{"a\nb": true, "a\u2028b": true, "a\rb": true, "a b": false, "": false} {
		if HasLineBreak(s) != want {
			t.Errorf("HasLineBreak(%q) != %v", s, want)
		}
	}
	for s, want := range map[string]bool{"\U0001F512 shop": true, "shop\U0001F513": true, "a\U0001F50Fb": true, "\U0001F510\uFE0F": true, "\U0001F511 keys": false, "\U0001F465 team": false, "lock": false, "": false} {
		if HasLockSign(s) != want {
			t.Errorf("HasLockSign(%q) != %v", s, want)
		}
	}
	if got := TrimRightSpace(" a \t\n\u00a0"); got != " a" {
		t.Errorf("TrimRightSpace %q", got)
	}
	if got := InlineCodeSpans("a `b` ``c`d`` `e\n`"); !reflect.DeepEqual(got, [][2]int{{2, 5}, {6, 13}}) {
		t.Errorf("InlineCodeSpans %v", got)
	}
}

// Math with a [[ in it is masked as code is, so no [[…]] in it is rewritten.
func TestMathMasked(t *testing.T) {
	masked, stash := MaskCode("see $[[e]]$, $$[[f]]$$ and [[g]], \\$[[h]] $ x\n$$\n[[i]]\n$$\n")
	expectNot(t, masked, "[[e]]", "[[f]]", "[[i]]")
	expectIn(t, masked, "[[g]]", "[[h]]")
	if UnmaskCode(masked, stash) != "see $[[e]]$, $$[[f]]$$ and [[g]], \\$[[h]] $ x\n$$\n[[i]]\n$$\n" {
		t.Error("unmask doesn't give the text back")
	}
	// Math without [[ needs no mask, and a link's own math stays in the link.
	if masked, _ := MaskCode("$x$ and [[h#Area $x_1$]]"); masked != "$x$ and [[h#Area $x_1$]]" {
		t.Errorf("masked %q", masked)
	}
	if got := InlineMathSpans("`$a$` $b$ \\$c$ $d$"); len(got) != 2 || got[0] != [3]int{6, 9, 1} {
		t.Errorf("InlineMathSpans = %v", got)
	}
}

// expectIn: each of want is in text.
func expectIn(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("missing %q in\n%s", w, text)
		}
	}
}

// expectNot: none of unwanted is in text.
func expectNot(t *testing.T, text string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(text, u) {
			t.Errorf("unexpected %q in\n%s", u, text)
		}
	}
}

// A link from the wiki's top ([[/idea]], [[ /idea|Idea]]) is masked with
// the code, any other link to idea stays; unmasked, every text is whole
// again: code inside a link, nested backticks, math, a lookalike token.
func TestMaskTopLinks(t *testing.T) {
	t.Parallel()
	text := "[[/idea|Idea]], [[ /idea]], [[idea]], [[spaces/dev/idea]] and `[[/x]]`\n"
	masked, _ := MaskTopLinks(MaskCode(text))
	if strings.Contains(masked, "[[/idea") || strings.Contains(masked, "[[ /idea") || strings.Contains(masked, "[[/x]]") {
		t.Errorf("a link from the top not masked: %q", masked)
	}
	if !strings.Contains(masked, "[[idea]], [[spaces/dev/idea]]") {
		t.Errorf("another link masked: %q", masked)
	}
	for _, text := range []string{
		text,
		"See [[/plan|`p`]] and [[plan]].\n",
		"[[/plan|``a `b` c``]] then `[[/x]]` and [[/y|$[[$]]\n",
		"[[/a|\ue0000\ue001]] \ue0001\ue001 `c` [[/b|`d` and `e`]]\r\n",
		"```\n[[/in|fence]]\n```\n[[/out|`x`]]\n",
	} {
		if m, stash := MaskTopLinks(MaskCode(text)); UnmaskCode(m, stash) != text {
			t.Errorf("unmasked %q, want %q", UnmaskCode(m, stash), text)
		}
	}
}

// Masking a text's code and its links from the top, then unmasking it,
// gives the text back byte for byte, whatever it holds; no link from the
// top is left to rewrite in the masked text.
func FuzzMaskTopLinks(f *testing.F) {
	for _, s := range []string{
		"See [[/plan|`p`]] and [[plan]].\n",
		"[[/plan|``a `b` c``]] then `[[/x]]` and [[/y|$[[$]]\n",
		"[[/a|0]] 1 `c` [[/b|`d` and `e`]]\r\n",
		"```\n[[/in|fence]]\n```\n[[/out|`x`]]\n",
		"[[/a]][[/b|`]]`]] [[ /ü|ß `x`]]`` `[[/c]]` ``\r\n$x$ [[/d|$y$]]",
		" 9 [[/e|]] ~~~\n[[/f]]\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		m, stash := MaskTopLinks(MaskCode(text))
		if got := UnmaskCode(m, stash); got != text {
			t.Fatalf("unmasked %q, want %q", got, text)
		}
		for _, l := range WikilinkRE.FindAllString(m, -1) {
			if TopLink(ParseWikilink(l).Page) {
				t.Fatalf("%q left in %q", l, m)
			}
		}
	})
}
