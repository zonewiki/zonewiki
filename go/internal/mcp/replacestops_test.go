package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/clientregex"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// replaceStopsArgs: a replacement written at once, of find.
func replaceStopsArgs(find string, regex bool) jsonobj.Obj {
	args := storeReadsArgs("find", find, "replace", "new")
	args["regex"], args["dry_run"] = json.RawMessage(strconv.FormatBool(regex)), json.RawMessage("false")
	return args
}

// replaceStopsText: the text of the page slug.
func replaceStopsText(t *testing.T, wk *wiki.Wiki, slug string) string {
	t.Helper()
	text, _, err := wk.Access.PageStore().Read(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// replaceStopsContext: a context that has ended once it was asked left
// times.
type replaceStopsContext struct {
	context.Context
	left int
}

func (c *replaceStopsContext) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

// A regex past the limits, though short in characters, is the tool's
// error, nothing written; a text as long is replaced. Not parallel: it sets
// clientregex.Timeout, as a loaded machine took over 10 s for the long text.
func TestReplaceInPagesRefusesTooLargeARegex(t *testing.T) {
	wikitest.Set(t, &clientregex.Timeout, 5*time.Minute)
	long := strings.Repeat("x.", 10_000)
	wk := wikitest.New(t, map[string]string{"main/a": "old\n", "main/b": long + "\n"})
	_, err := replaceNow(toolsFor(wk), replaceStopsArgs("old|(?:abcdefghijk){1000}", true), "", asker.Asker{})
	if te := (*toolError)(nil); !errors.As(err, &te) || !strings.HasPrefix(err.Error(), "find can't be searched for, so nothing was done: the pattern is too large") {
		t.Errorf("%v; want a tool error", err)
	}
	if got := replaceStopsText(t, wk, "main/a"); got != "old\n" {
		t.Errorf("the page is now %q", got)
	}
	if _, err := replaceNow(toolsFor(wk), replaceStopsArgs(long, false), "", asker.Asker{}); err != nil {
		t.Errorf("a long text: %v", err)
	}
	if got := replaceStopsText(t, wk, "main/b"); got != "new\n" {
		t.Errorf("a long text's page is now %.60q", got)
	}
}

// A search stopped, by the request's end or by its time limit, writes
// nothing, the pages it had done included, and says so. Not parallel: it
// sets clientregex.Timeout.
func TestReplaceInPagesStoppedWritesNothing(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/a": "old\n", "main/b": strings.Repeat("old\n", 100)})
	run := func(name string, tl *Tools) {
		t.Helper()
		out, err := replaceNow(tl, replaceStopsArgs("old", false), "", asker.Asker{})
		if te := (*toolError)(nil); out != "" || !errors.As(err, &te) || !strings.HasPrefix(err.Error(), "Nothing was replaced: ") {
			t.Errorf("%s: %q, %v; want a tool error", name, out, err)
		}
		if a, b := replaceStopsText(t, wk, "main/a"), replaceStopsText(t, wk, "main/b"); a != "old\n" || strings.Contains(b, "new") {
			t.Errorf("%s: written all the same: %q, %q", name, a, b)
		}
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	tl := toolsFor(wk)
	tl.Ctx = ended
	run("the request ended", tl)
	wikitest.Set(t, &clientregex.Timeout, time.Nanosecond)
	run("past the time limit", toolsFor(wk))
}

// A text put in place of the matches past what a page may hold, in one page
// or over several, is refused before it is made, and so is a page made too
// long; as much as a page holds is written, as is a page too long made
// shorter. Not parallel: a loaded machine may take long.
func TestReplaceInPagesRefusesTooLongAText(t *testing.T) {
	wikitest.Set(t, &clientregex.Timeout, 5*time.Minute)
	const quarter = pagefiles.TextMax / 4
	long, line := strings.Repeat("x", quarter), "ab\n"
	over := strings.Repeat("y", pagefiles.TextMax) + "\ncut here\n"
	for name, c := range map[string]struct {
		pages         map[string]string
		find, replace string
		regex         bool
		refused       string
	}{
		"in one page":          {map[string]string{"main/a": strings.Repeat(line, 5)}, "ab", long, false, "comes to more than 16 MB"},
		"over the pages":       {map[string]string{"main/a": strings.Repeat(line, 3), "main/b": strings.Repeat(line, 2)}, "ab", long, false, "comes to more than 16 MB"},
		"by a group":           {map[string]string{"main/a": long + "\n"}, "(x+)", `\1\1\g<0>\1$1`, true, "comes to more than 16 MB"},
		"beside what is there": {map[string]string{"main/a": over}, "here", "here now", false, "main/a would be longer than a page may be (16 MB)"},
		"all a page holds":     {map[string]string{"main/a": strings.Repeat("ab", 4)}, "(a)(c)?b", strings.Repeat("$", quarter-2) + `\1\1\2`, true, ""},
		"made shorter":         {map[string]string{"main/a": over}, "cut here", "cut", false, ""},
	} {
		wk := wikitest.New(t, c.pages)
		args := replaceStopsArgs(c.find, c.regex)
		args["replace"], _ = json.Marshal(c.replace)
		_, err := replaceNow(toolsFor(wk), args, "", asker.Asker{})
		if te := (*toolError)(nil); c.refused == "" && err != nil || c.refused != "" && (!errors.As(err, &te) || !strings.Contains(err.Error(), "Nothing was replaced: ") || !strings.Contains(err.Error(), c.refused)) {
			t.Errorf("%s: %.200v; want refused with %q", name, err, c.refused)
		}
		if now := replaceStopsText(t, wk, "main/a"); (now == c.pages["main/a"]) != (c.refused != "") {
			t.Errorf("%s: the page is now %d bytes, was %d", name, len(now), len(c.pages["main/a"]))
		}
	}
}

// While a user's searches hold all the slots they may, one more of theirs
// waits, the page lock free meanwhile, and is refused in the end, or stops
// as its caller goes away; another user's search runs, and each gives its
// slot back. Not parallel: it sets clientregex.Timeout.
func TestSearchesWaitForASlot(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/a": "old\n"})
	wikitest.Set(t, &clientregex.Timeout, time.Hour)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	dry := replaceStopsArgs("old", false)
	dry["dry_run"] = json.RawMessage("true")
	calls := map[string]func(tl *Tools, who asker.Asker) (string, error){
		"searched": func(tl *Tools, who asker.Asker) (string, error) {
			return tl.grepWiki(storeReadsArgs("pattern", "old"), "", who)
		},
		"replaced": func(tl *Tools, who asker.Asker) (string, error) { return replaceNow(tl, dry, "", who) },
	}
	takeAll := func(user string) (held []func()) { // every slot user may have now
		clientregex.Timeout = time.Millisecond
		defer func() { clientregex.Timeout = time.Hour }()
		for {
			free, err := wk.RegexSlot(t.Context(), user)
			if err != nil {
				return held
			}
			held = append(held, free)
		}
	}
	for not, call := range calls {
		held := takeAll("alice")
		if text, err := call(toolsFor(wk), bob); err != nil || !strings.Contains(text, "main/a") {
			t.Errorf("not %s: another user's search: %q, %v", not, text, err)
		}
		refused := func(tl *Tools) {
			t.Helper()
			if text, err := call(tl, alice); text != "" || err == nil || !strings.HasPrefix(err.Error(), "Nothing was "+not+": too many searches are running") {
				t.Errorf("not %s, no slot free: %q, %v", not, text, err)
			}
		}
		tl := toolsFor(wk)
		ctx, away := context.WithCancel(t.Context())
		tl.Ctx = ctx
		time.AfterFunc(20*time.Millisecond, func() { wk.Shared.WithPagesLocked(func(shared.PagesHeld) { away() }) })
		refused(tl)
		clientregex.Timeout = time.Millisecond
		refused(toolsFor(wk))
		clientregex.Timeout = time.Hour
		for _, free := range held {
			free()
		}
		if text, err := call(toolsFor(wk), alice); err != nil || !strings.Contains(text, "main/a") {
			t.Errorf("not %s, the slot free again: %q, %v", not, text, err)
		}
		for _, user := range []string{"alice", "bob"} {
			again := takeAll(user)
			if len(again) != len(held) {
				t.Errorf("not %s: %s has %d slots after the searches, want %d", not, user, len(again), len(held))
			}
			for _, free := range again {
				free()
			}
		}
	}
}

// Stopped in the second page, the first done: neither is written. Its one
// line takes a pass for each match, far past the limit. Not parallel: it
// sets clientregex.Timeout.
func TestReplaceInPagesStoppedInALaterPage(t *testing.T) {
	long := strings.Repeat("a", 200_000) + "\n"
	wk := wikitest.New(t, map[string]string{"main/a": "old\n", "main/b": long})
	wikitest.Set(t, &clientregex.Timeout, 300*time.Millisecond)
	out, err := replaceNow(toolsFor(wk), replaceStopsArgs("old|a*b|a", true), "", asker.Asker{})
	if te := (*toolError)(nil); out != "" || !errors.As(err, &te) || !strings.HasPrefix(err.Error(), "Nothing was replaced: ") {
		t.Errorf("%q, %v; want a tool error", out, err)
	}
	if a, b := replaceStopsText(t, wk, "main/a"), replaceStopsText(t, wk, "main/b"); a != "old\n" || b != long {
		t.Errorf("written all the same: %q, %.60q", a, b)
	}
}

// The context is asked within a page, at each line and match: a page half
// done has no text.
func TestReplaceLinesStopsWithinAPage(t *testing.T) {
	t.Parallel()
	re, err := clientregex.Compile("old", false)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	text, changed, err := replaceLines(&replaceStopsContext{Context: t.Context(), left: 7}, strings.Repeat("old old\n", 1000), re,
		func(string, []int) (string, error) { n++; return "new", nil }, false)
	if text != "" || changed != nil || !errors.Is(err, context.Canceled) || n > 7 {
		t.Errorf("%q, %d lines, %v after %d matches; want the context's end alone", text, len(changed), err, n)
	}
}
