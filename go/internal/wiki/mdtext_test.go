package wiki

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/render"
)

// testWiki gives the test a wiki of its own: a fresh folder with these pages
// (slug → text; pages under secret/ are not for sharing), and a new Wiki
// with its config pointed at it and its settings, which it returns
// (NewWikiIn; wikitest.New makes package main's tests theirs the same way).
// When the test ends, what that wiki still had running has ended (Settle).
func testWiki(t testing.TB, pages map[string]string) *Wiki {
	t.Helper()
	wk, err := NewWikiIn(t.TempDir(), pages, "noshare = #noshare, secret/\n")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wk.Settle)
	return wk
}

// The Nth checkbox is the Nth task line, frontmatter and code aside.
// A checkbox line's key stays when it is ticked and unticked (stamps and
// all), and differs from another line's.
func TestTaskLineKeys(t *testing.T) {
	wk := NewWiki()
	text := "---\n- [ ] not one\n---\n- [ ] a\n```\n- [ ] code\n```\n> - [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n- [ ] c\n"
	keys := render.TaskLineKeys(text, Logf)
	if len(keys) != 3 || keys[0] == keys[1] || keys[1] == keys[2] || len(keys[0]) != 8 {
		t.Fatalf("%v", keys)
	}
	for i := range keys {
		ticked := render.TaskLineKeys(render.ToggleNthCheckbox(text, i, true, wk.Now(), Logf), Logf)
		if !slices.Equal(ticked, keys) {
			t.Errorf("toggling %d: %v, was %v", i, ticked, keys)
		}
	}
}

func TestToggleNthCheckbox(t *testing.T) {
	wk := NewWiki()
	text := "---\n- [ ] not one\n---\n- [ ] a\n```\n- [ ] code\n```\n> - [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n- [ ]\n"
	got := render.ToggleNthCheckbox(text, 1, true, wk.Now(), Logf)
	if !strings.Contains(got, "> - [ ] b <!--t:2026-01-01T10:00:00-->\n") {
		t.Errorf("untick: %q", got)
	}
	got = render.ToggleNthCheckbox(text, 0, true, wk.Now(), Logf)
	if !strings.Contains(got, "- [x] a <!--d:") || render.ToggleNthCheckbox(text, 2, true, wk.Now(), Logf) != text {
		t.Errorf("tick: %q", got)
	}
}
