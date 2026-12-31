package mdtext

import "testing"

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
		{"https://t.example/?u=https%3A%2F%2Fwiki.example%2Fpage%2Facme", "https://t.example/?u=https%3A" + x},
		{"https://t.example/?u=https://wiki.example/page/acme", "https://t.example/?u=" + x},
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
		{"a homepage/x, ../page/x", ""},
	} {
		want := c[1]
		if want == "" {
			want = c[0]
		}
		if got := a.Hide(c[0]); got != want {
			t.Errorf("Hide(%q) = %q, want %q", c[0], got, want)
		}
	}
	if got := AddressesOf(nil).Hide("/page/a https://wiki.example/page/a"); got != x+" https://wiki.example/page/a" {
		t.Errorf("without a host: %q", got)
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
