package place

import "testing"

func TestRedirectsParse(t *testing.T) {
	r, err := ParseRedirects([]byte(RedirectsLine("", "main") + RedirectsLine("spaces", "") + RedirectsLine("spaces/dev", "devs")))
	if err != nil {
		t.Fatal(err)
	}
	if to, ok := r.To("spaces/dev/a.md"); !ok || to != "devs/a.md" {
		t.Errorf("To = %q, %v", to, ok)
	}
	if _, err := ParseRedirects(nil); err != nil {
		t.Errorf("empty file: %v", err)
	}
	for _, bad := range []string{"spaces/dev", "a\tb\tc\n", "\tmain\n\n", "/a\tb\n", "a\t/b\n", "a/\tb\n", "a//b\tc\n", "..\tb\n", "a\tb\na\tc\n", "A\tb\na\tc\n", "a\tb\r\n"} {
		if _, err := ParseRedirects([]byte(bad)); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestRedirectsLongestFirst(t *testing.T) {
	// the rules in an order that would fail a first-match reader
	r, err := ParseRedirects([]byte(RedirectsLine("", "main") + RedirectsLine("spaces", "") + RedirectsLine("spaces/~/alice", "~/alice/home") + RedirectsLine("spaces/~/alice/journal", "~/alice/journal")))
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"a.md":                        "main/a.md",
		"spaces/~/alice/x.md":         "~/alice/home/x.md",
		"Spaces/~/Alice/Journal/x.md": "~/alice/journal/x.md",
		"spaces/~/ghost/x.md":         "",
		"spaces/~/alice":              "",
		"spaces/dev":                  "",
		"spaces":                      "",
		"../x":                        "",
	} {
		got, ok := r.To(in)
		if got != want || ok != (want != "") {
			t.Errorf("To(%q) = %q, %v, want %q", in, got, ok, want)
		}
	}
}

func TestRedirectsSpacesBlock(t *testing.T) {
	r, err := ParseRedirects([]byte(RedirectsLine("", "main") + RedirectsSpacesBlock()))
	if err != nil {
		t.Fatal(err)
	}
	if to, ok := r.To("spaces/gone/x.md"); ok {
		t.Errorf("spaces/gone/x.md went to %q", to)
	}
	if to, ok := r.To("a.md"); !ok || to != "main/a.md" {
		t.Errorf("To(a.md) = %q, %v", to, ok)
	}
}

func TestRedirectsNoRuleMatches(t *testing.T) {
	r, err := ParseRedirects([]byte(RedirectsLine("spaces/dev", "devs")))
	if err != nil {
		t.Fatal(err)
	}
	if to, ok := r.To("other/a.md"); ok {
		t.Errorf("other/a.md went to %q", to)
	}
	if _, ok := (Redirects{}).To("a.md"); ok {
		t.Error("the zero table redirected")
	}
}
