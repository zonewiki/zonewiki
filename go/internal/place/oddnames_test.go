package place

import (
	"slices"
	"strings"
	"testing"
)

// After a page of another place nothing more of its line lands, whatever
// its name holds: a word or a sign a message goes on with, a bracket, a
// quote, a space in a URL, a no-break space or a line separator. What
// stands before the name stays, and every place named is told for the
// log, one after the first on the line too.
func TestOddNameHidesToTheLinesEnd(t *testing.T) {
	for _, name := range []string{
		"Plan (wombat)", "Layoffs to wombat", "Plan and wombat", "Plan, wombat", "Plan. wombat", "(wombat) plan",
		"A&B wombat", "Plan \"wombat\"", "Plan\u00a0(wombat)", "Plan\u2028wombat", "Plan\r(wombat)", "Plan%20(wombat)",
	} {
		for text, want := range map[string]string{
			"Append to main/plans: Taken from dev/" + name + " (MCP)": "Append to main/plans: Taken from a group's page",
			"Edit main/a\n\nSource: dev/" + name:                      "Edit main/a\n\nSource: a group's page",
		} {
			got, hidden := SpaceStores.HideOtherStores(text, "main", []string{"main/plans.md", "main/a.md"}, hideOtherStoresNames)
			if got != want || !slices.Equal(hidden, []string{"dev"}) {
				t.Errorf("%q: %q, %q, want %q", text, got, hidden, want)
			}
			if again, _ := SpaceStores.HideOtherStores(got, "main", nil, hideOtherStoresNames); again != got {
				t.Errorf("%q landing again: %q", got, again)
			}
		}
	}
	for _, c := range []struct {
		text, want string
		hidden     []string
	}{
		{"see https://h/dev/Plan (wombat)", "see https://a group's page", []string{"dev"}},
		{"see h.example/dev/Plan (wombat)", "see h.a group's page", []string{"dev"}},
		{"ask ~/bob (wombat)", "ask a private page", []string{"~/bob"}},
		{"from dev/Plan (wombat), ~/alice/journal/x", "from a group's page", []string{"dev", "~/alice/journal"}},
		{"Undo “Edit main/a: from dev/Plan (wombat)”", "Undo “Edit main/a: from a group's page", []string{"dev"}},
		{"[Plan (wombat)](dev/plan) now", "[Plan (wombat)](a group's page", []string{"dev"}},
	} {
		got, hidden := SpaceStores.HideOtherStores(c.text, "main", []string{"main/a.md"}, hideOtherStoresNames)
		if got != c.want || !slices.Equal(hidden, c.hidden) {
			t.Errorf("%q: %q, %q, want %q, %q", c.text, got, hidden, c.want, c.hidden)
		}
	}
}

// A hidden name ends with its line: the next trailer lands whole; a
// folded trailer's next line, which starts with a space or a tab, is the
// name's, and so is every line of the message's first paragraph (its
// subject, which git reads as one line).
func TestOddNameEndsWithItsLine(t *testing.T) {
	co := "\nCo-authored-by: Carl <carl@example.com>"
	for text, want := range map[string]string{
		"Edit main/a\n\nSource: dev/Big plan" + co:                         "Edit main/a\n\nSource: a group's page" + co,
		"Edit main/a\n\nSource: dev/Big plan (x)" + co:                     "Edit main/a\n\nSource: a group's page" + co,
		"Edit main/a\n\nSource: dev/Layoffs of\n wombat" + co:              "Edit main/a\n\nSource: a group's page" + co,
		"Edit main/a\n\nSource: dev/Layoffs (of)\n\twombat\n x" + co:       "Edit main/a\n\nSource: a group's page" + co,
		"Edit main/a from dev/Plan (a)\nwombat\n\nWhy: main/b" + co:        "Edit main/a from a group's page\n\nWhy: main/b" + co,
		"\n \nEdit main/a from dev/Plan\nto wombat\n \t\nWhy: main/b" + co: "\n \nEdit main/a from a group's page\n \t\nWhy: main/b" + co,
		"Edit main/a from dev/Plan (a)\n":                                  "Edit main/a from a group's page\n",
	} {
		if got, _ := SpaceStores.HideOtherStores(text, "main", []string{"main/a.md"}, hideOtherStoresNames); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// A path that names a file of the commit itself, or a folder of one, is
// the landing store's own, though its folder is called as a space is:
// the words after it stay. The same words without that file in the
// commit (without) keep nothing.
func TestOddNameOwnFilesKeepTheirWords(t *testing.T) {
	for _, c := range []struct{ key, text, file, want, without string }{
		{"main", "Update main/dev/plan: fixed the date", "main/dev/plan.md", "Update a private page: fixed the date", "Update a private page"},
		{"main", "Update main/web-dev/x: fixed", "main/web-dev/x.md", "Update a private page: fixed", "Update a private page"},
		{"main", "Upload main/dev/a b.png (new)", "main/dev/a b.png", "Upload a private page (new)", "Upload a private page"},
		{"main", "Move main/how to dev/ to main/x/ (3 files)", "main/how to dev/y.md", "Move a private page to main/x/ (3 files)", "Move main/how to a group's page"},
		{"main", "Move main/dev/sub/ to main/x/ (3 files)", "main/dev/sub/y.md", "Move a private page to main/x/ (3 files)", "Move a private page"},
		{"~/alice/journal", "Update ~/alice/journal/dev/plan: fixed", "~/alice/journal/dev/plan.md", "Update a private page: fixed", "Update a private page"},
	} {
		if got, _ := SpaceStores.HideOtherStores(c.text, c.key, []string{c.file}, hideOtherStoresNames); got != c.want {
			t.Errorf("%q, writing %s: %q, want %q", c.text, c.file, got, c.want)
		}
		if got, _ := SpaceStores.HideOtherStores(c.text, c.key, []string{c.key + "/other.md"}, hideOtherStoresNames); got != c.without {
			t.Errorf("%q, writing another file: %q, want %q", c.text, got, c.without)
		}
	}
}

// No spelling but the file's whole name earns that: not a path that
// climbs or runs on over dashes, dots, a "~" or a backslash, nor one the
// file's name is only a part of.
func TestOddNameNoOtherSpellingKeepsWords(t *testing.T) {
	files := []string{"main/a.md", "main/plans.md", "main/x.md", "main/dev/Plan.md"}
	for _, path := range []string{
		"main/a/../../../dev/Plan", "main/../dev/Plan", "main/plans--dev/Plan", "main/plans...dev/Plan", "main/plans.dev/Plan",
		"main/x~/bob/home/Plan", `main/x\dev/Plan`, "main//dev/Plan", "h.example/dev/Plan", "~main/dev/Plan", "%7Emain/dev/Plan",
		`main/dev/Plan\x`, "main/dev/Plan%20x", "main/dev/Plan~x", "main/dev/Plan-x", "main/dev/Planet", "main/dev/Plan/x",
		"main/dev/Plan(x)", "main/dev/Plan&x", "main/dev/Plan:x", "main/dev/Plan\u00a0x", "main/dev/(x)", "main/dev/“x”", "main/dev/&x",
		"https://h/main/dev/Plan", "https://h/?p=main/dev/Plan",
	} {
		text := "Update main/a: see " + path + " (wombat)"
		if got, hidden := SpaceStores.HideOtherStores(text, "main", files, hideOtherStoresNames); strings.Contains(got, "wombat") || len(hidden) == 0 {
			t.Errorf("%q: %q, hidden %q", text, got, hidden)
		}
	}
	text := "Update main/dev/Plan: from dev/Plan (wombat)"
	if got, _ := SpaceStores.HideOtherStores(text, "main", files, hideOtherStoresNames); got != "Update a private page: from a group's page" {
		t.Errorf("%q: %q", text, got)
	}
}
