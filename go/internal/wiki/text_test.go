package wiki_test

import (
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/render"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// [[Page#Section]] links to the page: a backlink, renamed with it.
func TestSectionLinks(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	if got := pagefiles.PageLinkTargets("[[Garden#Beds]] [[#Here]]", "x"); !reflect.DeepEqual(got, map[string]bool{"garden": true}) {
		t.Errorf("targets %v", got)
	}
	if got := wk.RewritePageLinks("[[garden#Beds|b]] [[Garden#Paths]] [[#garden]]", "garden", "yard", "", ""); got != "[[yard#Beds|b]] [[yard#Paths]] [[#garden]]" {
		t.Errorf("rename %q", got)
	}
	if got := mdtext.PlainTaskTitle("Weed [[Garden#Beds]] and [[Yard|the yard]]"); got != "Weed Garden › Beds and the yard" {
		t.Errorf("title %q", got)
	}
}

// Text like the masking tokens survives masking and renames as written.
func TestMaskLookalikes(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	text := "`a` 0 ``b`1`` 9\n```\n0\n```\n"
	if got := mdtext.UnmaskCode(mdtext.MaskCode(text)); got != text {
		t.Errorf("round trip %q", got)
	}
	if got := wk.RewritePageLinks("`code` 0 [[old]]\n", "old", "new", "", ""); got != "`code` 0 [[new]]\n" {
		t.Errorf("rename %q", got)
	}
}

func TestToggleCheckboxCases(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	toggle := func(content string, idx int) string {
		return render.ToggleNthCheckbox(content, idx, true, wk.Now(), oplog.Logf)
	}
	// Ticking stamps the day, unticking takes it off; the created date stays.
	wikitest.ExpectIn(t, toggle("- [ ] task\n", 0), "<!--d:")
	if got := toggle("- [x] task <!--d:2026-01-10T09:00:00-->\n", 0); strings.Contains(got, "<!--d:") || !strings.Contains(got, "[ ]") {
		t.Errorf("untick %q", got)
	}
	wikitest.ExpectIn(t, toggle("- [ ] task <!--t:2026-01-01T08:00:00-->\n", 0), "<!--t:2026-01-01T08:00:00 d:")
	if got := toggle("- [x] task <!--t:2026-01-01T08:00:00 d:2026-01-10T09:00:00-->\n", 0); !strings.Contains(got, "<!--t:2026-01-01T08:00:00-->") || strings.Contains(got, " d:") {
		t.Errorf("untick keeps created %q", got)
	}
	wikitest.ExpectIn(t, toggle("- [X] task\n", 0), "[ ]")
	if toggle("- [ ] only one\n", 5) != "- [ ] only one\n" {
		t.Error("out of range should change nothing")
	}

	// Only task items count: not code, prose, a second bracket, frontmatter.
	cases := []struct {
		content string
		idx     int
		want    []string // in the result
	}{
		{"- [ ] task1\n- [ ] task2\n- [x] task3\n", 0, []string{"- [x] task1"}},
		{"- [ ] task1\n- [ ] task2\n- [x] task3\n", 2, []string{"- [ ] task3"}},
		{"- [ ] real task 1\n```\n[x] this is code, not a checkbox\n```\n- [ ] real task 2\n", 1,
			[]string{"- [x] real task 2", "[x] this is code"}},
		{"- [ ] real task\n~~~python\nstatus = '[x] done'\n~~~\n- [ ] another task\n", 1,
			[]string{"- [x] another task", "'[x] done'"}},
		{"- [ ] first\n```\n[x] fake1\n[ ] fake2\n```\n- [x] second\n```\n[ ] fake3\n```\n- [ ] third\n", 1, []string{"- [ ] second"}},
		{"- [ ] first\n```\n[x] fake1\n[ ] fake2\n```\n- [x] second\n```\n[ ] fake3\n```\n- [ ] third\n", 2, []string{"- [x] third"}},
		{"intro\n\n- [ ] task\n\n```\n[x] code\n```\n\noutro\n", 0, []string{"intro\n", "outro\n", "```\n[x] code\n```\n"}},
		{"Press [x] to close.\n\n- [ ] task\n", 0, []string{"Press [x] to close.\n", "- [x] task"}},
		{"- [ ] a [x] b\n- [ ] c\n", 1, []string{"- [ ] a [x] b\n", "- [x] c"}},
		{"- see [ ] here\n- [ ] real\n", 0, []string{"- [x] real"}},
		{"---\ntags: [a, b]\ntldr: [x] marks\n---\n# T\n\n- [ ] one\n", 0, []string{"- [x] one"}},
	}
	for _, c := range cases {
		wikitest.ExpectIn(t, toggle(c.content, c.idx), c.want...)
	}
	for _, content := range []string{"- [ ] task A\n```\n- [ ] fake checkbox\n```\n",
		"- [ ] first\n```\n[x] fake1\n[ ] fake2\n```\n- [x] second\n```\n[ ] fake3\n```\n- [ ] third\n"} {
		if n := strings.Count(content, "- ["); toggle(content, n) != content {
			t.Errorf("index past the last task item changed %q", content)
		}
	}
	for _, line := range []string{"* [ ] star", "+ [ ] plus", "1. [ ] num", "2) [ ] paren", "  - [ ] nested", "> - [ ] quoted"} {
		wikitest.ExpectIn(t, toggle(line+"\n", 0), "[x]")
	}
}
