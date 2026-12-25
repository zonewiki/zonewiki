package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/clientregex"
)

// grepTextsPages: Pages whose Texts hands out texts by slug, in the
// order given, then returns err; before each page it calls before. What
// GrepTexts' own tests read; the stores' are storagetest.RunGrep's.
type grepTextsPages struct {
	Pages
	slugs  []string
	texts  map[string]string
	err    error
	before func()
	asked  int
}

func (p *grepTextsPages) Texts(ctx context.Context, in Scope, see func(PageInfo, string) bool) error {
	p.asked++
	for _, slug := range p.slugs {
		if p.before != nil {
			p.before()
		}
		if !see(PageInfo{Slug: slug}, p.texts[slug]) {
			return nil
		}
	}
	return p.err
}

// grepTextsWiki: GrepTexts' pages, handed out in no order.
func grepTextsWiki() *grepTextsPages {
	return &grepTextsPages{
		slugs: []string{"b", "a-b", "a", "bin", "late", "blank", "empty"},
		texts: map[string]string{
			"a":     "hit one\nmiss\nHIT two\n",
			"a-b":   "miss\nhit\r\n",
			"b":     "hit \xff bad\nlast hit",
			"bin":   "hit\x00\n",
			"late":  strings.Repeat("x", 8000) + "\x00\nhit\n",
			"blank": "\n",
			"empty": "",
		},
	}
}

// GrepTexts: each matching line by slug (byte order), then line, numbered
// from 1, its text as it is but for bytes no UTF-8 made; a page with a
// NUL in its first 8000 bytes skipped as git's -I does, an empty one
// holding no line; ignore-case.
func TestGrepTextsHandsOutLinesBySlug(t *testing.T) {
	t.Parallel()
	p := grepTextsWiki()
	got, err := GrepTexts(context.Background(), p, GrepAsk{Pattern: "hit", In: Whole()})
	want := []GrepHit{{"a", 1, "hit one"}, {"a-b", 2, "hit\r"}, {"b", 1, "hit \uFFFD bad"}, {"b", 2, "last hit"}, {"late", 2, "hit"}}
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("hit: %+v, %v; want %+v", got, err, want)
	}
	got, err = GrepTexts(context.Background(), p, GrepAsk{Pattern: "^HIT", IgnoreCase: true, In: Whole()})
	want = []GrepHit{{"a", 1, "hit one"}, {"a", 3, "HIT two"}, {"a-b", 2, "hit\r"}, {"b", 1, "hit \uFFFD bad"}, {"late", 2, "hit"}}
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("^HIT ignoring case: %+v, %v; want %+v", got, err, want)
	}
	got, err = GrepTexts(context.Background(), p, GrepAsk{Pattern: "^$", In: Whole()})
	if want = []GrepHit{{"blank", 1, ""}}; err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("^$: %+v, %v; want %+v", got, err, want)
	}
}

// The zero Scope: no hit, no error, the pattern not even compiled and
// Texts not asked; a refused scope (Under(""), a deep part with rels left
// out) ErrBadScope before the pattern is looked at.
func TestGrepTextsReadsNothingOfTheZeroScope(t *testing.T) {
	t.Parallel()
	p := grepTextsWiki()
	for name, in := range map[string]Scope{"zero": {}, "Under()": Under(), "In()": In(), "zero.But": Scope{}.But("a")} {
		if got, err := GrepTexts(context.Background(), p, GrepAsk{Pattern: "(", In: in}); got != nil || err != nil {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for name, in := range map[string]Scope{
		`Under("")`:            under(false, []string{""}),
		`Under("a").But(a/b)`:  Under("a").But("a/b"),
		`Whole().But(a)`:       Whole().But("a"),
		`In("").And(Under("")`: In("").And(under(false, []string{""})),
	} {
		if got, err := GrepTexts(context.Background(), p, GrepAsk{Pattern: "(", In: in}); got != nil || !errors.Is(err, ErrBadScope) {
			t.Errorf("%s: %+v, %v; want ErrBadScope", name, got, err)
		}
	}
	if p.asked != 0 {
		t.Errorf("Texts asked %d times", p.asked)
	}
	if got, err := GrepTexts(context.Background(), p, GrepAsk{Pattern: "hit", In: In("").But("a")}); err != nil || len(got) == 0 {
		t.Errorf("a But on an In part: %+v, %v", got, err)
	}
}

// A pattern Go's regexp refuses is a GrepError with its words, nothing
// read; look-around and backreferences are refused so.
func TestGrepTextsRefusesABadPattern(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{"(", "a(?=b)", `(a)\1`} {
		for _, fold := range []bool{false, true} {
			p := grepTextsWiki()
			got, err := GrepTexts(context.Background(), p, GrepAsk{Pattern: pattern, IgnoreCase: fold, In: Whole()})
			var ge *GrepError
			if got != nil || !errors.As(err, &ge) || ge.Pattern == "" || ge.TimedOut || p.asked != 0 {
				t.Errorf("%q (fold %v): %+v, %v, Texts asked %d", pattern, fold, got, err, p.asked)
			}
		}
	}
}

// Texts' failure: its error and no hit, never the hits before it as all
// there are; a Skipped keeps them with it (shown, and logged above).
func TestGrepTextsDropsHitsOfAFailedListing(t *testing.T) {
	t.Parallel()
	p := grepTextsWiki()
	p.err = errors.New("the disk failed")
	if got, err := GrepTexts(context.Background(), p, GrepAsk{Pattern: "hit", In: Whole()}); got != nil || !errors.Is(err, p.err) {
		t.Errorf("a failed Texts: %+v, %v", got, err)
	}
	skipped := &Skipped{Entries: []string{"x: unreadable"}}
	p.err = skipped
	if got, err := GrepTexts(context.Background(), p, GrepAsk{Pattern: "hit", In: Whole()}); len(got) != 5 || !errors.Is(err, skipped) {
		t.Errorf("a Skipped: %+v, %v", got, err)
	}
}

// A context that ends, before or during the reading, by its deadline
// (clientregex.Timeout's or the caller's) or cancelled: TimedOut and no hit,
// though Texts returned nil.
func TestGrepTextsTimesOutWithNoHits(t *testing.T) {
	t.Parallel()
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	past, cancelPast := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelPast()
	for name, ctx := range map[string]context.Context{"cancelled": ended, "past its deadline": past} {
		got, err := GrepTexts(ctx, grepTextsWiki(), GrepAsk{Pattern: "hit", In: Whole()})
		if ge := (*GrepError)(nil); got != nil || !errors.As(err, &ge) || !ge.TimedOut {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	during, cancelDuring := context.WithCancel(context.Background())
	defer cancelDuring()
	p, n := grepTextsWiki(), 0
	p.before = func() {
		if n++; n == 3 {
			cancelDuring()
		}
	}
	got, err := GrepTexts(during, p, GrepAsk{Pattern: "hit", In: Whole()})
	if ge := (*GrepError)(nil); got != nil || !errors.As(err, &ge) || !ge.TimedOut {
		t.Errorf("cancelled while reading: %+v, %v", got, err)
	}
}

// GrepTexts reads under clientregex.Timeout, whatever the caller's context: its
// end is TimedOut. Not parallel: it sets clientregex.Timeout.
func TestGrepTextsReadsUnderGrepTimeout(t *testing.T) {
	was := clientregex.Timeout
	clientregex.Timeout = time.Millisecond
	t.Cleanup(func() { clientregex.Timeout = was })
	p := grepTextsWiki()
	p.before = func() { time.Sleep(5 * time.Millisecond) }
	got, err := GrepTexts(context.Background(), p, GrepAsk{Pattern: "hit", In: Whole()})
	if ge := (*GrepError)(nil); got != nil || !errors.As(err, &ge) || !ge.TimedOut {
		t.Errorf("%+v, %v", got, err)
	}
}

// A GrepError says which: the time run out, or the grep's words.
func TestGrepErrorSaysWhy(t *testing.T) {
	t.Parallel()
	if got := (&GrepError{TimedOut: true}).Error(); got != "grep took too long" {
		t.Errorf("timed out: %q", got)
	}
	if got := (&GrepError{Pattern: "missing )", Detail: "missing )"}).Error(); got != "grep failed: missing )" {
		t.Errorf("a pattern: %q", got)
	}
}

// GrepTexts keeps only the hits of pages its scope covers, whatever a
// store's Texts hands out: a page outside it, or one it leaves out, is
// never another's line shown.
func TestGrepTextsKeepsOnlyTheScopesHits(t *testing.T) {
	t.Parallel()
	got, err := GrepTexts(context.Background(), grepTextsWiki(), GrepAsk{Pattern: "hit", In: In("").But("a", "late")})
	want := []GrepHit{{"a-b", 2, "hit\r"}, {"b", 1, "hit � bad"}, {"b", 2, "last hit"}}
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%+v, %v; want %+v", got, err, want)
	}
	if got, err := GrepTexts(context.Background(), grepTextsWiki(), GrepAsk{Pattern: "hit", In: In("x")}); got != nil || err != nil {
		t.Errorf("a scope holding none of the pages: %+v, %v", got, err)
	}
}

// grepStopsAt: a context that has ended once it was asked left times.
type grepStopsAt struct {
	context.Context
	left int
}

func (c *grepStopsAt) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

// grepLines asks at each line, so one large page doesn't outlast the
// context; a pattern past the limits is a GrepError in Zonewiki's words,
// nothing read.
func TestGrepTextsStopsWithinAPage(t *testing.T) {
	t.Parallel()
	re, err := clientregex.Compile("x", false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &grepStopsAt{Context: t.Context(), left: 3}
	if hits := grepLines(ctx, nil, re, "big", strings.Repeat("x\n", 1000)); len(hits) != 3 || ctx.left != -1 {
		t.Errorf("%d hits, %d asked past the end; want 3 and 1", len(hits), -ctx.left)
	}
	p := grepTextsWiki()
	got, err := GrepTexts(t.Context(), p, GrepAsk{Pattern: "(?:abcdefghijk){1000}", In: Whole()})
	var ge *GrepError
	if got != nil || !errors.As(err, &ge) || ge.Pattern != clientregex.ErrTooLarge.Error() || p.asked != 0 {
		t.Errorf("too large a pattern: %+v, %v, Texts asked %d", got, err, p.asked)
	}
}
