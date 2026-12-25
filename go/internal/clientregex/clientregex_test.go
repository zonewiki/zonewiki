package clientregex

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"testing"
)

// regexStopsAt: a context that has ended once it was asked left times.
type regexStopsAt struct {
	context.Context
	left, asked int
}

func (c *regexStopsAt) Err() error {
	if c.asked++; c.asked > c.left {
		return context.Canceled
	}
	return nil
}

func compiledRegex(t *testing.T, pattern string) *Regex {
	t.Helper()
	re, err := Compile(pattern, false)
	if err != nil {
		t.Fatalf("%.60q: %v", pattern, err)
	}
	return re
}

// The limits themselves pass, one more doesn't: in bytes, in characters
// repeated, in repeats within each other; what Go refuses keeps its words.
func TestCompileRegexLimits(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{
		strings.Repeat("a", maxBytes), "(?:abcdefghij){1000}", "(?:(?:abcdefghij){10}){100}", ".{0,1000}word.{0,1000}",
		strings.TrimSuffix(strings.Repeat("some-page-name-of-ours|", 400), "|"),
		strings.Repeat("vor-übung|", 300) + "[a-zà-ÿ]",
	} {
		for _, fold := range []bool{false, true} {
			if _, err := Compile(pattern, fold); err != nil {
				t.Errorf("%.60q (fold %v): %v", pattern, fold, err)
			}
		}
	}
	for _, pattern := range []string{
		strings.Repeat("a", maxBytes+1), "(" + strings.Repeat("a", maxBytes), "(?:abcdefghij){1000}k", "(?:(?:abcdefghijk){10}){100}",
		"(?:abcdefghijk){1000,}", "(?:a?b?c?d?e?f?){1000}", "x{1000}y{1000}z{1000}" + strings.Repeat("[ab]{1000}", 8),
		"[" + strings.Repeat("B-\U0001e942", maxWide+1) + "]", "[" + strings.Repeat(`B-\x{1e942}`, maxWide+1) + "]",
	} {
		if re, err := Compile(pattern, false); re != nil || !errors.Is(err, ErrTooLarge) {
			t.Errorf("%.60q: %v; want ErrTooLarge", pattern, err)
		}
	}
	var se *syntax.Error
	if _, err := Compile("a(", true); !errors.As(err, &se) || se.Expr != "a(" {
		t.Errorf("a bad pattern: %v; want Go's words for it as it was given", err)
	}
	if _, err := Compile(strings.Repeat("(", 998)+strings.Repeat(")", 998), false); err != nil && !errors.Is(err, ErrTooLarge) {
		t.Errorf("nested as deep as Go allows: %v", err)
	}
}

// A text has no limit of its own: a long paragraph is found, one with
// characters a regex would read as operators too.
func TestLiteralRegexHasNoLimit(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("Is it [a-é]* (or) not? ", 2000)
	for _, fold := range []bool{false, true} {
		re, err := Literal(text, fold)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		err = re.Each(t.Context(), "x "+text+text, func(m []int) error { n++; return nil })
		if err != nil || n != 2 {
			t.Errorf("fold %v: %d found, %v; want 2", fold, n, err)
		}
	}
}

// sizeOf against what Go compiles: never far below it.
func TestRegexSizeIsTheCompiledSize(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{"abc", "(a|bc)*d+", "(?:a{3}b?){20}", "x{2,50}", "x{7,}", `\bfoo\b|^$`, "[a-z]{0,9}", "()", "(?i)straße"} {
		tree, err := syntax.Parse(pattern, syntax.Perl)
		if err != nil {
			t.Fatal(err)
		}
		size := sizeOf(tree)
		prog, err := syntax.Compile(tree.Simplify())
		if err != nil {
			t.Fatal(err)
		}
		if n := len(prog.Inst) - 2; n > size+2 { // but its fail and match
			t.Errorf("%q: size %d, compiled %d", pattern, size, n)
		}
	}
}

// Match and Each find what Go's regexp finds, read through a stopReader
// too: the anchors and word bounds at a later match, empty matches,
// groups without a part, bytes that are no UTF-8, a \Q left open.
func TestRegexMatchesAsGo(t *testing.T) {
	t.Parallel()
	patterns := []string{
		"a", "a*", "a*?", "a+b|a", "", "^", "$", "^a", "a$", "^$", `\A`, `\z`, `\b`, `\B`, `\bb`, `\Ba`, `\b\w+\b`, "(?m)^a", "(?m)^", "(?m)$", "(a)|(b)",
		"(a)?(b)?", "(?:(a)|b)*", "(?P<n>é+)", ".", "(?s).", ".*", ".*?b", "b*$", "[^a]", `\s*`, `\Qa`, `\Qa.`, `(?i)B|\Qa`, "(?i)É", "x|^", "a|b|", `\x{FFFD}`, "(|a)*", "(|a)+",
	}
	texts := []string{
		"", "a", "aa", "ab", "ba", "aab baa", "abab", "éaéb", "É é", " a  b ", "a\nb\na", "\n", "\xffa\xff\xffb", "\xc3", "a\xc3", "\xc3\xa9\xa9", "日本 a日", "a.a.", "bbbaaabbb", "x\r",
	}
	for _, pattern := range patterns {
		re := compiledRegex(t, pattern)
		for _, text := range texts {
			std := regexp.MustCompile(pattern)
			want := fmt.Sprint(std.FindAllStringSubmatchIndex(text, -1))
			for name, each := range map[string]func(context.Context, string, func([]int) error) error{"Each": re.Each, "watched": re.eachWatched} {
				var got [][]int
				if err := each(t.Context(), text, func(m []int) error { got = append(got, m); return nil }); err != nil || fmt.Sprint(got) != want {
					t.Errorf("%s, %q in %q: %v, %v; want %s", name, pattern, text, got, err, want)
				}
			}
			if got, err := re.Match(t.Context(), text); err != nil || got != std.MatchString(text) {
				t.Errorf("Match %q in %q: %v, %v", pattern, text, got, err)
			}
		}
	}
}

// Within one line, too long for a match that can't be stopped, the context
// is asked while it is matched: once ended, nothing more is read and what
// matched so far isn't an answer.
func TestRegexStopsWithinALine(t *testing.T) {
	t.Parallel()
	re := compiledRegex(t, "[ab]{0,1000}c")
	line := strings.Repeat("a", 2*unwatched/re.size)
	ctx := &regexStopsAt{Context: t.Context(), left: 500}
	if matched, err := re.Match(ctx, line); matched || !errors.Is(err, context.Canceled) {
		t.Errorf("Match: %v, %v; want the context's end", matched, err)
	}
	if ctx.asked > 510 {
		t.Errorf("Match asked %d times: it read on past the context's end", ctx.asked)
	}
	ctx = &regexStopsAt{Context: t.Context(), left: 5000}
	n := 0
	re = compiledRegex(t, "[ab]{0,1000}c|a")
	if err := re.eachWatched(ctx, line, func([]int) error { n++; return nil }); !errors.Is(err, context.Canceled) || n > 5 {
		t.Errorf("eachWatched: %v after %d matches; want the context's end", err, n)
	}
}

// Each, on a line short enough to match at once: do isn't called past the
// context's end, and its own error ends it.
func TestRegexEachStops(t *testing.T) {
	t.Parallel()
	re := compiledRegex(t, "a")
	n := 0
	count := func([]int) error { n++; return nil }
	if err := re.Each(&regexStopsAt{Context: t.Context(), left: 3}, "aaaaaa", count); !errors.Is(err, context.Canceled) || n != 2 {
		t.Errorf("%v after %d matches; want the context's end after 2", err, n)
	}
	enough := errors.New("enough")
	for name, each := range map[string]func(context.Context, string, func([]int) error) error{"Each": re.Each, "watched": re.eachWatched} {
		n = 0
		if err := each(t.Context(), "aaa", func([]int) error { n++; return enough }); err != enough || n != 1 {
			t.Errorf("%s: %v after %d matches; want its caller's error after 1", name, err, n)
		}
	}
}

// Each leaves the way that can't be stopped where finding all takes a pass
// for each match, though one pass is short.
func TestRegexEachWatchesManyMatches(t *testing.T) {
	t.Parallel()
	re := compiledRegex(t, "a*b|a")
	line := strings.Repeat("a", 5000)
	ctx := &regexStopsAt{Context: t.Context(), left: 20_000}
	n := 0
	if err := re.Each(ctx, line, func([]int) error { n++; return nil }); !errors.Is(err, context.Canceled) || n > 10 {
		t.Errorf("%v after %d matches; want the context's end within a few", err, n)
	}
}
