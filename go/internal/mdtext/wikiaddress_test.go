package mdtext

import (
	"strings"
	"testing"
)

// Every spelling of an address of the wiki's is hidden whole, and nothing
// that only looks like one.
func TestWikiAddressesAreHidden(t *testing.T) {
	a := AddressesOf([]string{"wiki.example:5080", "https://notes.example/", "nas", "[::1]:5080", ""})
	const x = AnotherPage
	for _, c := range [][2]string{
		{"see https://wiki.example/page/clients/acme.", "see " + x + "."},
		{"https://wiki.example:5080/page/a?x=1#b, then", x + ", then"},
		{"(http://notes.example/page/a_(b)) c", "(" + x + ") c"},
		{"HTTPS://WIKI.Example/page/A", x},
		{"//wiki.example/page/a", x},
		{"https://anna@wiki.example/page/a", x},
		{"https:/wiki.example/page/a", x},
		{"https://wiki.example./page/a", x},
		{"https://wiki.example", x},
		{"wiki.example/page/müller and", x + " and"},
		{"nas/page/a", x},
		{"http://[::1]:5080/page/a", x},
		{"https://t.example/?u=https%3A%2F%2Fwiki.example%2Fpage%2Facme", x},
		{"https://t.example/?u=https://wiki.example/page/acme", x},
		// After what is no name: quotes, dashes, arrows, blanks of any kind.
		{"„/page/clients/acme“ „wiki.example/page/clients/acme“ „https://wiki.example/page/x“", "„" + x + "“ „" + x + "“ „" + x + "“"},
		{"see “/uploads/main/acme.pdf” «/page/acme» ‘/page/acme’", "see “" + x + "” «" + x + "» ‘" + x + "’"},
		{"→/page/acme —/page/acme …/page/acme \u00a0/page/acme -/page/acme ../page/acme", "→" + x + " —" + x + " …" + x + " \u00a0" + x + " -" + x + " .." + x},
		{"https://wiki.example— https://wiki.example“", x + "— " + x + "“"},
		// Its rests.
		{"/uploads/main/Acme v1.2 offer final.pdf now", x + " now"},
		{"https://wiki.example/page/x[1]-acme] /page/a[1", x + "] " + x},
		{"/notes/x /private/x /users/x /tasks?tag=x /tasks#x /search?q=x /page-preview?page=x /_deleted/x", strings.Repeat(x+" ", 7) + x},
		{"/uploads/main/a.pdf(a b)[http://wiki.example:5080/page/acme now", x + " now"},
		{"file:///page/acme", x},
		{"**https://wiki.example/page/acme**", "**" + x + "**"},
		{"| https://wiki.example/page/acme|b |", "| " + x + "|b |"},
		{"at /page/clients/acme now", "at " + x + " now"},
		{"/uploads/dev/plan.pdf", x},
		{"/spaces/~anna/_assets/Our secret plan.pdf is", x + " is"},
		{"/_assets/Our plan.pdf (old)", x + " (old)"},
		{"/page/.acme", x},
		{`\href{https://wiki.example/page/a}{b} /page/{a}b`, `\href{` + x + `}{b} ` + x},
		{"/tasks/3f2a9c1b", x},
		// None of the wiki's.
		{"https://mywiki.example/page/acme", ""},
		{"https://wiki.example.com/page/acme", ""},
		{"https://en.example/nas/Berlin", ""},
		{"https://other.example/page/acme", ""},
		{"anna@wiki.example wrote", ""},
		{"wiki.example is up", ""},
		{"https://my-wiki.example/a https://wiki.example-x.org/a https://wiki.examplé/a old.wiki.example/a", ""},
		{"a homepage/x, müller/page/x", ""},
	} {
		want := c[1]
		if want == "" {
			want = c[0]
		}
		if got := a.Hide(c[0]); got != want {
			t.Errorf("Hide(%q) = %q, want %q", c[0], got, want)
		}
	}
	// No host is known: any with a path of the wiki's may be it.
	for _, hosts := range [][]string{nil, {"", ":5080"}} {
		const text = "/page/a https://wiki.example/page/a https://o.example/a wiki.example/page/a"
		if got, want := AddressesOf(hosts).Hide(text), x+" "+x+" https://o.example/a wiki.example"+x; got != want {
			t.Errorf("without a host: %q, want %q", got, want)
		}
	}
}

// What is written as a wikilink is found with brackets in it too, and what
// is none stays.
func TestBracketLinks(t *testing.T) {
	const x = AnotherPage
	for text, want := range map[string]string{
		"[[a]] b [[c|d]]": x + " b " + x, "[[a [old]]] b": x + " b", "[[a|Acme [1]]] b": x + " b", "[[a [[b]] c]]": x,
		"[[[a]]]": "[" + x + "]", "[[[old] a]] b": x + " b", "[[a [old]] b": x + " b", "[[a] b]] c": x + " c", "[[[a]] b": "[" + x + " b",
		"[[a\nb]]": x, "[ [[a]] ]": "[ " + x + " ]", "[[1](u) [2](v)]": "[[1](u) [2](v)]", "[[a\n \nb]]": "[[a\n \nb]]", "[[a": "[[a", "a]]": "a]]", "[[": "[[",
	} {
		if got := AddressesOf(nil).Neutral(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// OwnName says no folder, and never nothing.
func TestWikilinkOwnName(t *testing.T) {
	for in, want := range map[string]string{
		"[[a]]": "[[a]]", "[[a|b]]": "[[a|b]]", "[[x/a]]": "[[x/a|a]]", "[[x/a/]]": "[[x/a/|a]]", "[[a|]]": "[[a|a]]", "[[x/a| ]]": "[[x/a|a]]",
		"[[x/a#s]]": "[[x/a#s|a › s]]", "[[#s|]]": "[[#s|s]]", "[[#s]]": "[[#s]]",
	} {
		if got := ParseWikilink(in).OwnName().String(); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// Path takes the wiki's host off an address, and off nothing else.
func TestWikiAddressPath(t *testing.T) {
	a := AddressesOf([]string{"wiki.example:5080"})
	for target, want := range map[string]string{
		"https://wiki.example/page/a?b#c": "/page/a?b#c", "HTTP://WIKI.example:80": "/", "//wiki.example#c": "#c",
		"https://o.example/page/a": "", "/page//a": "", "ftp://wiki.example/a": "", "https://a@wiki.example/page/a": "", "page/a": "",
	} {
		if got, ok := a.Path(target); ok != (want != "") || ok && got != want {
			t.Errorf("Path(%q) = %q, %v, want %q", target, got, ok, want)
		}
	}
}
