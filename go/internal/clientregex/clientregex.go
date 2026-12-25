// Package clientregex: a client's pattern as a Go regexp whose work has an
// end: its size is limited, and matching it stops with a context. Every
// pattern a client sends that Go's regexp matches goes through Compile, a
// text to find as it stands through Literal.
package clientregex

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"regexp/syntax"
	"strings"
	"time"
	"unicode/utf8"
)

// Timeout: how long a search for a client's pattern may read, whoever
// matches it (git grep too): far less than other reads, so that a pattern
// that backtracks badly, or a wiki too large, ends in an answer instead of
// a minute of work.
var Timeout = 10 * time.Second

// The largest pattern Compile takes: its bytes, and the instructions
// it compiles to, about one a character or operator, a repeat's body once
// for each time. Matching takes text times instructions, and x{1000} is
// 1000 of them, so a short pattern can be a program of millions. An honest
// one, a list of hundreds of words, stays below both. maxWide: its ranges
// that end past ASCII, as in [a-ÿ]: with (?i) Go looks up each character of
// one as it parses, up to 125,000, and nothing stops it there.
const (
	maxBytes = 10_000
	maxSize  = 10_000
	maxWide  = 100
)

// unwatched: the most steps a match may take without looking at the
// context, well under a second's work. Go's regexp is faster on a string
// but can't be stopped there, so only what may take longer is read
// through a stopReader.
const unwatched = 10_000_000

// wideRange: a range's end past ASCII, as a character or as \x{…}.
var wideRange = regexp.MustCompile(`-(?:[^\x00-\x7F]|\\x)`)

// ErrTooLarge: a pattern past maxBytes, maxSize or maxWide.
var ErrTooLarge = fmt.Errorf("the pattern is too large: at most %d bytes, %d characters and operators with its repeats written out, and %d ranges like a-ÿ",
	maxBytes, maxSize, maxWide)

// Regex: a pattern Compile took.
type Regex struct {
	re *regexp.Regexp
	// next: re's leftmost match past a text's first rune, as its group 1.
	// A reader is matched from its start alone, so the matches after the
	// first are found from the rune before, which ^ and \b look at.
	next *regexp.Regexp
	size int // re's instructions, about
}

// Compile: pattern as a Regex. A *syntax.Error where Go refuses it,
// ErrTooLarge past the limits: the length and the ranges are looked at
// before the pattern is parsed, the size before its repeats are written out.
func Compile(pattern string, ignoreCase bool) (*Regex, error) {
	if len(pattern) > maxBytes {
		return nil, ErrTooLarge
	}
	// A range stands in a class: a list of names with hyphens has none.
	if _, classes, _ := strings.Cut(pattern, "["); len(wideRange.FindAllStringIndex(classes, maxWide+1)) > maxWide {
		return nil, ErrTooLarge
	}
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, err
	}
	size := sizeOf(tree)
	if size > maxSize {
		return nil, ErrTooLarge
	}
	return compile(pattern, ignoreCase, size)
}

// Literal: text as a Regex that matches it as it stands. Without a limit:
// the text is no longer than what the client sent, and matching stops as
// any Regex's.
func Literal(text string, ignoreCase bool) (*Regex, error) {
	return compile(regexp.QuoteMeta(text), ignoreCase, max(len(text), 1))
}

// compile: pattern, of about size instructions, as a Regex.
func compile(pattern string, ignoreCase bool, size int) (*Regex, error) {
	if ignoreCase {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	const rest = `^(?s:.)(?s:.*?)(`
	next, err := regexp.Compile(rest + pattern + `)`)
	if err != nil { // a \Q left open took the bracket for its text
		next, err = regexp.Compile(rest + pattern + `\E)`)
	}
	if err != nil { // nested as deep as Go allows, before the group around it
		return nil, ErrTooLarge
	}
	return &Regex{re: re, next: next, size: size}, nil
}

// sizeOf: about how many instructions re compiles to, counted without
// compiling it (as regexp/syntax counts for its own, far higher limit).
// Go refuses repeats that come to more than 1000 times, nested ones
// together, so it can't overflow.
func sizeOf(re *syntax.Regexp) int {
	size := 0
	for _, sub := range re.Sub {
		size += sizeOf(sub)
	}
	switch re.Op {
	case syntax.OpLiteral:
		size = len(re.Rune)
	case syntax.OpAlternate:
		size += len(re.Sub) - 1
	case syntax.OpCapture, syntax.OpStar, syntax.OpPlus, syntax.OpQuest:
		size += 2
	case syntax.OpRepeat:
		times := re.Max
		if times < 0 { // no end
			times = re.Min + 1
		}
		size = times*size + times - re.Min
	}
	return max(size, 1)
}

// Std: the regexp itself, for its groups and Expand; matching with it
// can't be stopped.
func (r *Regex) Std() *regexp.Regexp { return r.re }

// Match: whether r matches in s, or ctx's error once it has ended.
func (r *Regex) Match(ctx context.Context, s string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if len(s) <= unwatched/r.size {
		return r.re.MatchString(s), nil
	}
	in := &stopReader{ctx: ctx, in: strings.NewReader(s)}
	matched := r.re.MatchReader(in)
	return matched && in.err == nil, in.err
}

// Each calls do with each match of r in s, as FindAllStringSubmatchIndex
// gives them, until do fails or ctx ends: that error, some matches not
// given.
func (r *Regex) Each(ctx context.Context, s string, do func(m []int) error) error {
	// Most lines have none, which costs one pass; to find all may take a
	// pass for each.
	if matched, err := r.Match(ctx, s); err != nil || !matched {
		return err
	}
	if passes := len(s) + 1; passes > unwatched/r.size/(r.re.NumSubexp()+1)/passes {
		return r.eachWatched(ctx, s, do)
	}
	for _, m := range r.re.FindAllStringSubmatchIndex(s, -1) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := do(m); err != nil {
			return err
		}
	}
	return nil
}

// eachWatched: Each, looking at ctx at every rune read. The steps from a
// match to the next are FindAllStringSubmatchIndex's: an empty match right
// after a match is none, and the search goes on a rune further.
func (r *Regex) eachWatched(ctx context.Context, s string, do func(m []int) error) error {
	for pos, prevEnd := 0, -1; pos <= len(s); {
		m, err := r.from(ctx, s, pos)
		if err != nil || m == nil {
			return err
		}
		start, end := m[0], m[1]
		if end > pos {
			pos = end
		} else {
			_, width := utf8.DecodeRuneInString(s[pos:])
			pos += max(width, 1)
		}
		if start != end || start != prevEnd {
			if err := do(m); err != nil {
				return err
			}
		}
		prevEnd = end
	}
	return nil
}

// from: r's leftmost match in s at pos or later, nil for none.
func (r *Regex) from(ctx context.Context, s string, pos int) ([]int, error) {
	re, base, skip := r.re, 0, 0
	if pos > 0 {
		_, width := utf8.DecodeLastRuneInString(s[:pos])
		re, base, skip = r.next, pos-width, 2
	}
	in := &stopReader{ctx: ctx, in: strings.NewReader(s[base:])}
	m := re.FindReaderSubmatchIndex(in)
	if in.err != nil || m == nil {
		return nil, in.err
	}
	m = m[skip:]
	for i := range m {
		if m[i] >= 0 {
			m[i] += base
		}
	}
	return m, nil
}

// stopReader: in, ending early once ctx has ended, err then ctx's error:
// what matched up to there says nothing.
type stopReader struct {
	ctx context.Context
	in  io.RuneReader
	err error
}

func (r *stopReader) ReadRune() (rune, int, error) {
	if r.err = r.ctx.Err(); r.err != nil {
		return 0, 0, r.err
	}
	return r.in.ReadRune()
}
