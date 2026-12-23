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

// The table in memory after a space is deleted for good answers as the
// file does: nothing leads into the space, no shorter rule answers for
// it, and a space whose name only begins alike keeps its rule.
func TestRedirectsBlockedAsTheFileIs(t *testing.T) {
	table := RedirectsLine("", "main") + RedirectsLine("spaces/dev", "dev") + RedirectsLine("spaces/dev/sub", "dev/sub") + RedirectsLine("spaces/devs", "devs")
	r, err := ParseRedirects([]byte(table))
	if err != nil {
		t.Fatal(err)
	}
	blocked, changed, err := BlockRedirects([]byte(table), "dev")
	if err != nil || !changed {
		t.Fatalf("BlockRedirects: changed %v, %v", changed, err)
	}
	file, err := ParseRedirects(blocked)
	if err != nil {
		t.Fatal(err)
	}
	memory := r.Blocked("dev")
	for in, want := range map[string]string{
		"spaces/dev/a.md":     "",
		"spaces/dev/sub/a.md": "",
		"spaces/devs/a.md":    "devs/a.md",
		"a.md":                "main/a.md",
	} {
		for name, table := range map[string]Redirects{"file": file, "memory": memory} {
			if got, ok := table.To(in); got != want || ok != (want != "") {
				t.Errorf("%s: To(%q) = %q, %v, want %q", name, in, got, ok, want)
			}
		}
	}
	if to, ok := r.To("spaces/dev/a.md"); !ok || to != "dev/a.md" {
		t.Errorf("the table it was made from changed: %q, %v", to, ok)
	}
}
