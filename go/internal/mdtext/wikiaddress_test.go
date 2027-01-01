package mdtext

import (
	"strings"
	"testing"
	"time"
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
		// Of a script that puts no blank before it.
		{"请看/page/acme 请看wiki.example/page/acme ü/page/acme", "请看" + x + " 请看" + x + " ü" + x},
		{"https://wiki.example:005080/page/acme wiki.example:/page/acme", x + " " + x},
		// Percent-encoded.
		{"%2Fpage%2Facme https://t.example/?next=%2Fpage%2Facme https://t.example/?u=https%253A%252F%252Fwiki.example%252Fpage%252Facme", x + " " + x + " " + x},
		{"wiki.example%2Fpage%2Facme https://t.example/?q=next%3D%2Fpage%2Facme", x + " " + x},
		{"wiki.example%3A5080%2Fpage%2Facme wiki.example%253A5080%252Fpage%252Facme", x + " " + x},
		{"https://wiki.example:80a/page/acme https%3A%2F%2Fwiki.example%3A80a/page/acme https%3A%2F%2Fwiki.example%3Aa", x + " " + x + " " + x}, // no port, and no other host
		{"https://t.example/?q=next%253Dwiki.example%252Fpage%252Facme next%253D%77iki.example/page/acme x%252F%77iki.example/page/acme", x + " next%253D" + x + " x%252F" + x},
		{"_wiki.example/page/acme_ _%77iki.example/page/acme_", "_" + x + "_ _" + x + "_"},
		{"see%5B::1%5D%3A5080%2Fpage%2Facme", "see" + x},
		// As a browser reads a host: full-width letters and the like, and what it drops.
		{"ｗｉｋｉ.example/page/acme https://ＷＩＫＩ．ｅｘａｍｐｌｅ/page/acme %EF%BD%97iki.example%2Fpage%2Facme 𝐰iki.example/page/acme", x + " " + x + " " + x + " " + x},
		{"wi\u00adki.example/page/acme https://wi\u200bki.example/page/acme wi%C2%ADki.example%2Fpage%2Facme wi%25C2%25ADki.example/page/acme", x + " " + x + " " + x + " " + x},
		{"https://\u2060wiki.example https://wiki\ufe0f.example/page/acme https://wi\u034fki.example/page/acme https://anna@\u00adwiki.example/a wiki.example\u00ad/page/acme", x + " " + x + " " + x + " " + x + " " + x},
		{"http://bo\u00adx.local/page/acme wiki.example。/page/acme", x + " " + x},
		{"see\u200bwiki.example/page/acme, https://wiki.example\u200band https://wiki.example。中 https://wiki.example%E3%80%82so and/%77iki.example/page/acme", "see\u200b" + x + ", " + x + " " + x + " " + x + " and/" + x},
		// On a host the settings needn't list.
		{"http://10.0.0.2:5080/page/acme 10.0.0.2/uploads/main/a.pdf 10.0.0.2:5080/page/acme", x + " " + x + " " + x},
		{"http://[fe80::1]:5080/page/acme [fe80::1]/page/acme", x + " " + x},
		{"http://box.local/page/acme a.box.lan:5080/page/acme https://w.corp.internal/page/acme w.home.arpa/page/acme", x + " " + x + " " + x + " " + x},
		{"http://box/page/acme //box/page/acme box:5080/page/acme http%3A%2F%2Fbox%3A5080%2Fpage%2Facme", x + " " + x + " " + x + " " + x},
		{"https://t.example/?u=http://10.0.0.2/page/acme", x},
		{"http://nas.local/page/acme", x},
		{"**https://wiki.example/page/acme**", "**" + x + "**"},
		{"| https://wiki.example/page/acme|b |", "| " + x + "|b |"},
		{"at /page/clients/acme now", "at " + x + " now"},
		{"/uploads/dev/plan.pdf", x},
		{"/spaces/~anna/_assets/Our secret plan.pdf is", x + " is"},
		{"/_assets/Our plan.pdf (old)", x + " (old)"},
		{"/page/.acme", x},
		{"_/uploads/main/Our secret plan.pdf_ is", "_" + x + "_ is"},
		{`\href{https://wiki.example/page/a}{b} /page/{a}b`, `\href{` + x + `}{b} ` + x},
		{"/tasks/3f2a9c1b", x},
		// None of the wiki's.
		{"https://mywiki.example/page/acme", ""},
		{"https://wiki.example.com/page/acme", ""},
		{"https://en.example/nas/Berlin", ""},
		{"https://other.example/page/acme", ""},
		{"https://gitlab.example/x/-/edit/main/a.md https://gitlab.example/notes/x/-/edit/main/-/new/a.md", ""},
		{"http://10.0.0.2/x http://box.local:80/x/y http://box/x http://10.0.0.2 box.local 1.2.3.4", ""},
		{"src/page/x docs/users/x box.local.example/page/x https://o.example/box.local/page/x", ""},
		{"anna@wiki.example wrote", ""},
		{"wiki.example is up", ""},
		{"https://my-wiki.example/a https://wiki.example-x.org/a https://wiki.examplé/a old.wiki.example/a", ""},
		{"https://my%77iki.example/page/acme https://my-%77iki.example/page/acme https://old.%77iki.example/page/acme", ""},
		{"https://wiki.example%2Ecom/page/acme https://wiki.example%252Ecom/page/acme", ""},
		{"https://wi\u00adkis.example/page/acme ｗｉｋｉｓ.example/page/acme a\u00adb %C2 %C2%AD %", ""},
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
	// Of two hosts one of which starts the other, the longer is read.
	if got := AddressesOf([]string{"nas", "nas.example"}).Hide("https://nas.example/x https://nas/x"); got != x+" "+x {
		t.Errorf("a host that starts another: %q", got)
	}
	// No host is known: any with a path of the wiki's may be it.
	for _, hosts := range [][]string{nil, {"", ":5080"}, {"\u00ad"}} {
		const text = "/page/a https://wiki.example/page/a https://o.example/a wiki.example/page/a"
		if got, want := AddressesOf(hosts).Hide(text), x+" "+x+" https://o.example/a wiki.example"+x; got != want {
			t.Errorf("without a host: %q, want %q", got, want)
		}
	}
}

// Many addresses without a blank between them are each read once, and so are
// numbers in many brackets: read to the end of all of them each, they would
// take minutes.
func TestWikiAddressesInOneRun(t *testing.T) {
	const n = 400_000 // quadratic: 200 s and more on an idle machine; as it is: 3 s, on a busy one under -race a minute
	numbers := strings.Repeat("[[1] ", n) + "]]"
	for text, want := range map[string]string{
		strings.Repeat("/page/a]", n): strings.Repeat(AnotherPage+"]", n),
		numbers:                       numbers,
	} {
		done := make(chan string, 1)
		go func() { done <- AddressesOf([]string{"wiki.example"}).Neutral(text) }()
		select {
		case got := <-done:
			if got != want {
				t.Errorf("%.80q", got)
			}
		case <-time.After(3 * time.Minute):
			t.Fatalf("still reading %.20q after 3 minutes", text)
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
		"[[a\nb]]": x, "[ [[a]] ]": "[ " + x + " ]", "[[1](u) [2](v)]": "[[1](u) [2](v)]", "[[a\n \nb]]": "[[a\n \nb]]", "[[1, 2], [3, 4]] [[1.5,\n(2)], [3]]": "[[1, 2], [3, 4]] [[1.5,\n(2)], [3]]", "[[2026]] [[1, 2]]": x + " " + x, "[[1, 2], [[2026]]]": "[[1, 2], " + x + "]", "[[1, a], [2]]": x,
		"[[a": "[[a", "a]]": "a]]", "[[": "[[",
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
		"http://10.0.0.2:5080/page/a?b": "/page/a?b", "http://[::1]/page/a": "/page/a", "https://box.local/page/a": "/page/a", "http://box/page/a": "/page/a", "http://box/a": "", "http://10.0.0.2/a/page/b": "",
		"https://o.example/page/a": "", "/page//a": "", "ftp://wiki.example/a": "", "https://a@wiki.example/page/a": "", "page/a": "",
	} {
		if got, ok := a.Path(target); ok != (want != "") || ok && got != want {
			t.Errorf("Path(%q) = %q, %v, want %q", target, got, ok, want)
		}
	}
}

// An international host, which a browser sends in punycode, is the wiki's as
// it is typed too, and one set as typed is it in punycode; what is no
// punycode, or can't be written in it, is a host like any other.
func TestWikiAddressesOfAnInternationalHost(t *testing.T) {
	a := AddressesOf([]string{"xn--mller-kva.example:5080", "xn--bcher-kva.xn--fiqs8s", "xn--zzzzzzzzzzzz9", "xn--", "xn---", "xn--muller-"})
	for text, found := range map[string]bool{
		"https://müller.example/page/acme":                                         true,
		"https://MÜLLER.example/page/acme":                                         true,
		"https://xn--mller-kva.example/page/acme":                                  true,
		"https://bücher.中国/page/acme":                                              true,
		"https://muller.example/page/acme":                                         false,
		"https://mu\u0308ller.example/page/acme":                                   true, // the ü as two characters
		"https://MU\u0308LLER.example/page/acme":                                   true,
		"https://müller。example/page/acme":                                         true,
		"https://xn--mller-kva．example/page/acme":                                  true,
		"https://müller｡example/page/acme":                                         true,
		"https://m%C3%BCller.example/page/acme":                                    true,
		"https://M%c3%9cLLER%2Eexample/page/acme":                                  true,
		"mu%CC%88ller%E3%80%82example/page/acme":                                   true,
		"https://t.example/?u=https%3A%2F%2Fm%25C3%25BCller.example%2Fpage%2Facme": true,
		"https://%78n--mller-kva.example/page/acme":                                true,
		"https://bu\u0308cher。中国/page/acme":                                        true,
		"https://mu\u0308ller。other/page/acme":                                     false, // another's
		"https://m%C3%BCller%2Eother/page/acme":                                    false,
		"https://m%C3%B6ller.example/page/acme":                                    false,
		"https://mym%C3%BCller.example/page/acme":                                  false,
		"https://m%C3ller.example/page/acme":                                       false, // no text
	} {
		if got := a.Find(text); (len(got) == 1) != found {
			t.Errorf("%s: %v, want found %v", text, got, found)
		}
	}
	for host, text := range map[string]string{
		"https://müller.example": "https://xn--mller-kva.example/page/acme",
		"MÜLLER.example:5080":    "https://xn--mller-kva.example/page/acme",
		"mu\u0308ller.example":   "https://xn--mller-kva.example/page/acme", // the ü as two characters
		"müller。example":         "https://xn--mller-kva.example/page/acme",
		"bücher.xn--fiqs8s":      "https://xn--bcher-kva.xn--fiqs8s/page/acme",
		"xn--bcher-kva.中国":       "https://bücher.中国/page/acme",
		"\xff.example":           "https://\xff.example/page/acme",
		"\xff.müller.example":    "https://\xff.xn--mller-kva.example/page/acme",
	} {
		if got := AddressesOf([]string{host}).Find(text); len(got) != 1 || got[0] != [2]int{0, len(text)} {
			t.Errorf("the host %q: %s is found at %v", host, text, got)
		}
	}
	if got := AddressesOf([]string{"österreich.example"}).Hide("https://neu%C3%B6sterreich.example/page/acme %C3%B6sterreich.example/page/acme"); got != "https://neu%C3%B6sterreich.example/page/acme "+AnotherPage {
		t.Errorf("a host that starts encoded, in another's and alone: %s", got)
	}
	label := strings.Repeat("ü", 57) // 63 letters in punycode, a name's longest part
	longest := strings.Repeat(label+".", 3) + strings.Repeat("ü", 55)
	for host, n := range map[string]int{longest: 2, longest + "ü": 0, strings.Repeat("a", 253): 1, strings.Repeat("a", 254): 0} { // as many as DNS allows, and one more
		if own := AddressesOf([]string{host}); len(own.hosts) != n {
			t.Errorf("a host of %d bytes, %d as sent, is known by %d names, want %d", len(host), len(sentHost(host)), len(own.hosts), n)
		}
	}
	for _, long := range []string{"xn--" + strings.Repeat("ba", 450000), strings.Repeat("xn--"+strings.Repeat("ba", 28)+".", 14500)} { // a caller's Host may be a megabyte
		if own := AddressesOf([]string{"wiki.example", long + ".internal"}); len(own.hosts) != 1 || !own.hosts["wiki.example"] {
			t.Errorf("a host longer than any name is taken for the wiki's: %d hosts", len(own.hosts))
		}
	}
	for code, want := range map[string]string{ // RFC 3492's samples, in small letters
		"egbpdaj6bu4bxfgehfvwxn": "ليهمابتكلموشعربي؟", "ihqwcrb4cv8a8dqg056pqjye": "他们为什么不说中文", "tda": "ü",
		"proprostnemluvesky-uyb24dma41a": "pročprostěnemluvíčesky", "4dbcagdahymbxekheh6e0a7fei0b": "למההםפשוטלאמדבריםעברית",
		"b1abfaaepdrnnbgefbadotcwatmq2g4l": "почемужеонинеговорятпорусски", "3b-ww4c5e180e575a65lsy2b": "3年b組金八先生",
		"-with-super-monkeys-pc58ag80a8qai00g7n9n": "安室奈美恵-with-super-monkeys", "de-jg4avhby1noc0d": "パフィーdeルンバ",
	} {
		if got, ok := fromPunycode(code); !ok || got != want {
			t.Errorf("%s is %q, %v, want %q", code, got, ok, want)
		}
		if got, ok := toPunycode(want); !ok || got != code {
			t.Errorf("%s is %q in punycode, %v, want %q", want, got, ok, code)
		}
	}
	for _, text := range []string{"", "muller", "-> $1.00 <-", "m\xffller"} { // needs none, or is no text
		if got, ok := toPunycode(text); ok {
			t.Errorf("%q is written %q", text, got)
		}
	}
	for _, code := range []string{"", "99", "a!", "99999999", "999999a"} { // cut off, no digit, a number and a character out of range
		if got, ok := fromPunycode(code); ok {
			t.Errorf("%q is taken for %q", code, got)
		}
	}
}
