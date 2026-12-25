package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/clientregex"
	"zonewiki/internal/jsonobj"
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
