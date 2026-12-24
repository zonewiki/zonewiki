package render

// What a move reads of a page's relative upload links agrees with what
// the render resolves (pages' TakenText, design 6a finding 12).

import (
	"slices"
	"strings"
	"testing"
)

// The render asks Env.Uploads of a markdown destination as written:
// a backslash escape and a character reference are handed on undecoded
// (the resolver refuses them), as a move reads them too.
func TestUploadsIsAskedOfTheDestinationAsWritten(t *testing.T) {
	t.Parallel()
	var asked []string
	render(t, "[e](\\_assets/e.png) [n](&#95;assets/n.png) ![i](<_assets/a b.png>)\n\n[r][x]\n\n[x]: _assets/r.png\n",
		Env{Uploads: func(h string) (string, bool) { asked = append(asked, h); return "", false }})
	for _, w := range []string{`\_assets/e.png`, `&#95;assets/n.png`, `_assets/a b.png`, `_assets/r.png`} {
		if !slices.Contains(asked, w) {
			t.Errorf("not asked %q: asked %q", w, asked)
		}
	}
}

// AttrLinks finds each link the render resolves in raw HTML, decoded,
// also after markup that runs on (an unclosed comment, which markdown
// takes for text), where a reading from the text's start would stop.
func TestAttrLinksFindsWhatTheRenderResolves(t *testing.T) {
	t.Parallel()
	text := "a <!-- b\n\n<img src=\"_assets/&#97;.png\" srcset=\"_assets/s.png 2x\"> <video poster=_assets/p.png>\n"
	var got []string
	for _, a := range AttrLinks([]byte(text)) {
		got = append(got, a.Link)
		if text[a.Start:a.End] == "" {
			t.Errorf("%q spans nothing", a.Link)
		}
	}
	if w := []string{"_assets/a.png", "_assets/s.png", "_assets/p.png"}; !slices.Equal(got, w) {
		t.Errorf("%q, want %q", got, w)
	}
	var resolved []string
	render(t, text, Env{Uploads: func(h string) (string, bool) { resolved = append(resolved, h); return "", false }})
	for _, r := range resolved {
		if !slices.Contains(got, r) {
			t.Errorf("the render resolves %q, which AttrLinks misses", r)
		}
	}
}

// EveryAttrLink finds what AttrLinks does and also the links it leaves
// out (a space, quote or backtick written in the value), decoded and
// marked Refused, which a move's walk (pages' linkRefs) still checks.
func TestEveryAttrLinkKeepsRefused(t *testing.T) {
	t.Parallel()
	text := "<a href=\"/page/Big Idea\">b</a> <a href='/page/x\"y'>q</a> <a href=/page/x`y>t</a> <img src=\"_assets/a.png\">"
	var got []string
	for _, a := range EveryAttrLink([]byte(text)) {
		got = append(got, a.Link)
		if text[a.Start:a.End] != a.Link || a.Refused != (a.Link != "_assets/a.png") {
			t.Errorf("%q at %q, refused %v", a.Link, text[a.Start:a.End], a.Refused)
		}
	}
	if w := []string{"/page/Big Idea", "/page/x\"y", "/page/x`y", "_assets/a.png"}; !slices.Equal(got, w) {
		t.Errorf("%q, want %q", got, w)
	}
	if a := AttrLinks([]byte(text)); len(a) != 1 || a[0].Refused {
		t.Errorf("AttrLinks: %+v, want the upload alone", a)
	}
}

// EncodeAttrSyntax percent-encodes what SafeUploadURL refuses of the
// attribute's syntax, so that it takes the address; the rest stays.
func TestEncodeAttrSyntaxMakesItSafe(t *testing.T) {
	t.Parallel()
	got := EncodeAttrSyntax("/page/a b\"c'd<e>f`g\th%20&")
	if want := "/page/a%20b%22c%27d%3Ce%3Ef%60g%09h%20&"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if _, ok := SafeUploadURL(got, false); !ok {
		t.Errorf("SafeUploadURL refuses %q", got)
	}
}

// LinkifiedURLs finds the bare URLs the render links, each ending where
// the render's link ends, and not one the render leaves as words.
func TestLinkifiedURLsAsTheRenderLinks(t *testing.T) {
	t.Parallel()
	text := "see https://w.org/page/a. (https://w.org/page/b) *https://w.org/page/c?x=1&amp;* http://w/page/d, x" +
		"https://w.org/page/e \"https://w.org/page/f\" https://w.org/page/(g)) HTTPS://w.org/page/h ftp://w.org/i! \\<https://w.org/page/j>\n"
	var got []string
	for _, s := range LinkifiedURLs(text) {
		got = append(got, text[s[0]:s[1]])
	}
	want := []string{"https://w.org/page/a", "https://w.org/page/b", "https://w.org/page/c?x=1", "http://w/page/d",
		"https://w.org/page/f\"", "https://w.org/page/(g)", "ftp://w.org/i"}
	if !slices.Equal(got, want) {
		t.Errorf("%q\nwant %q", got, want)
	}
	html := render(t, text, Env{})
	for _, u := range want {
		if !strings.Contains(html, ">"+strings.ReplaceAll(u, "\"", "&quot;")+"</a>") {
			t.Errorf("the render doesn't link %q: %s", u, html)
		}
	}
	if n := strings.Count(html, "</a>"); n != len(want) {
		t.Errorf("the render links %d, LinkifiedURLs %d: %s", n, len(want), html)
	}
}
