package wiki_test

import (
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// settledWiki: a wiki with settings, as Zonewiki runs on: without them every
// page is no one's, the main space's links among them, and none is renamed.
func settledWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk, err := wiki.NewWikiIn(t.TempDir(), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wk.Settle)
	if err := wk.Store.StartFolder(wk.Store.Settings()); err != nil {
		t.Fatal(err)
	}
	return wk
}

// [[Page#Section]] links to the page: a backlink, renamed with it.
func TestSectionLinks(t *testing.T) {
	t.Parallel()
	wk := settledWiki(t)
	if got := pagefiles.PageLinkTargets("[[Garden#Beds]] [[#Here]]", place.FromSpace(place.MainSpaceName), nil); !reflect.DeepEqual(got, map[string]bool{"main/Garden": true, "main/garden": true}) {
		t.Errorf("targets %v", got)
	}
	if got := wk.Pages.RewritePageLinks("[[garden#Beds|b]] [[Garden#Paths]] [[#garden]]", "main/garden", "main/yard", "main/x", ""); got != "[[yard#Beds|b]] [[yard#Paths]] [[#garden]]" {
		t.Errorf("rename %q", got)
	}
	if got := mdtext.PlainTaskTitle("Weed [[Garden#Beds]] and [[Yard|the yard]]"); got != "Weed Garden › Beds and the yard" {
		t.Errorf("title %q", got)
	}
}

// Text like the masking tokens survives a rename as written (the masking
// round trip: mdtext's TestMaskLookalikes).
func TestMaskLookalikes(t *testing.T) {
	t.Parallel()
	wk := settledWiki(t)
	if got := wk.Pages.RewritePageLinks("`code` 0 [[old]]\n", "main/old", "main/new", "main/x", ""); got != "`code` 0 [[new]]\n" {
		t.Errorf("rename %q", got)
	}
}

func TestToggleCheckboxCases(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	toggle := func(content string, idx int) string { // the box the other way
		for _, on := range []bool{true, false} {
			if got := render.ToggleNthCheckbox(content, idx, on, true, wk.Store.Now(), "", oplog.Logf); got != content {
				return got
			}
		}
		return content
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
