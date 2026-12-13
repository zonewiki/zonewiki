// Grep: the lines of a scope's pages that match a pattern (Grepper), the
// one search that reads every text; GrepTexts is it over any store's
// Texts, with Go's regexp. What may come back but hits: a pattern refused,
// the time run out (GrepError), a scope refused, a failed read: each an
// error with no hits, never "nothing matched".

package storage

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// GrepAsk: what a grep looks for: the pattern (a regex in the store's own
// dialect: see Grepper), whether case counts, and the pages it reads.
type GrepAsk struct {
	Pattern    string
	IgnoreCase bool
	In         Scope
}

// GrepHit: a line of a page that matched: the page's slug, the line's
// number from 1, its text without its line end.
type GrepHit struct {
	Slug   string
	Number int
	Line   string
}

// GrepError: why a grep has no answer: its time limit (TimedOut), what is
// wrong with the pattern in the dialect's words (Pattern, "" for anything
// else), the grep's own words (Detail).
type GrepError struct {
	TimedOut        bool
	Pattern, Detail string
}

// Error: the time limit, or what failed.
func (e *GrepError) Error() string {
	if e.TimedOut {
		return "grep took too long"
	}
	return "grep failed: " + e.Detail
}

// Grepper: a store that greps its pages itself (git grep). Each store has
// its own dialect; what all share is the part extended regexes, PCRE and
// Go's RE2 agree on (literals, ".", "[...]", "[^...]", "*", "+", "?",
// "{m,n}", "|", "( )", "^" and "$" per line, ASCII case ignored), which
// storagetest.RunGrep holds each store to.
type Grepper interface {
	// Grep: the lines of the pages in ask.In matching ask.Pattern, by slug
	// (byte order), then line; a page with a NUL in its first 8000 bytes
	// is skipped as binary. The zero Scope: nil, nil, nothing read and
	// the pattern not looked at. A scope Valid refuses for PagesOnly, or
	// one with rels left out of a deep part (ScopeFolder.Deep: no caller
	// needs one), is ErrBadScope; a pattern refused or the time run out
	// a *GrepError; any error comes with no hits, but a Skipped
	// (OnlySkipped), which comes with the hits of what could be read.
	Grep(ctx context.Context, ask GrepAsk) ([]GrepHit, error)
}

// GrepTimeout: how long a grep may read (GrepTexts, a store's Grep): far
// less than other reads, so that a pattern that backtracks badly, or a
// wiki too large, ends in an answer instead of a minute of work.
var GrepTimeout = 10 * time.Second

// GrepTexts: Grepper's Grep over p's Texts, with Go's regexp (RE2: no
// look-around, no backreferences, no time lost on a line), under
// GrepTimeout, a hit kept only where ask.In covers its page: for a store
// with no grep of its own, and for the git store where git can't be run.
// A scope the name rules refuse is Texts' to refuse, after the pattern
// is: a store that has the rules checks it first (Grepper's order).
func GrepTexts(ctx context.Context, p Pages, ask GrepAsk) ([]GrepHit, error) {
	if ask.In.Empty() {
		return nil, nil
	}
	if err := grepScopeOK(ask.In); err != nil {
		return nil, err
	}
	re, err := regexp.Compile(ask.Pattern)
	if err == nil && ask.IgnoreCase {
		re, err = regexp.Compile("(?i)" + ask.Pattern)
	}
	if err != nil {
		words := strings.TrimPrefix(err.Error(), "error parsing regexp: ")
		return nil, &GrepError{Pattern: words, Detail: words}
	}
	ctx, cancel := context.WithTimeout(ctx, GrepTimeout)
	defer cancel()
	var hits []GrepHit
	err = p.Texts(ctx, ask.In, func(pi PageInfo, text string) bool {
		if ctx.Err() != nil {
			return false
		}
		if ask.In.Covers(pi.Slug) { // whatever a store hands out
			hits = grepLines(hits, re, pi.Slug, text)
		}
		return true
	})
	if ctx.Err() != nil { // a store may stop at an ended context and say nothing
		return nil, &GrepError{TimedOut: true}
	}
	if err != nil && !OnlySkipped(err) {
		return nil, err
	}
	slices.SortFunc(hits, func(a, b GrepHit) int {
		return cmp.Or(strings.Compare(a.Slug, b.Slug), cmp.Compare(a.Number, b.Number))
	})
	return hits, err
}

// grepScopeOK: nil where a grep may read in: ErrBadScope for a refused
// scope (Under("")), and for one with rels left out of a deep part, which
// git's excludes would take from every part (an unseen top page "spaces"
// would hide all of spaces/).
func grepScopeOK(in Scope) error {
	if in.bad != "" {
		return fmt.Errorf("%w: %s", ErrBadScope, in.bad)
	}
	for _, f := range in.Folders() {
		if f.Deep && len(f.But) > 0 {
			return fmt.Errorf("%w: a grep leaves nothing out of a folder with all below it (%q of %q)", ErrBadScope, f.But, f.Folder)
		}
	}
	return nil
}

// grepLines: hits with the lines of the page slug's text that re
// matches; none for a binary text (a NUL in its first 8000 bytes, as
// git's -I). The text's line ends are "\n" (Pages), a "\r" is the line's.
func grepLines(hits []GrepHit, re *regexp.Regexp, slug, text string) []GrepHit {
	if strings.IndexByte(text[:min(len(text), 8000)], 0) >= 0 {
		return hits
	}
	if text == "" {
		return hits
	}
	text = strings.TrimSuffix(strings.ToValidUTF8(text, "\uFFFD"), "\n")
	for n, line := range strings.Split(text, "\n") {
		if re.MatchString(line) {
			hits = append(hits, GrepHit{Slug: slug, Number: n + 1, Line: line})
		}
	}
	return hits
}
