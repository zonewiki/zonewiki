// Grep over the pages a user sees (GrepPages): the store's grep given only
// the folders and top pages user may read (seenScope): git's where git is
// installed, a store's own (the SQLite store's), else Go's regexp over
// the store's texts.

package content

import (
	"context"
	"errors"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// seenScope: what the grep reads for user: the folders of SeenFolders,
// each with all below it, and where the wiki's top is one, the pages
// there but those user doesn't see (UnseenAtTop: a page named spaces is
// no one's), left out. No folder: the zero Scope, which reads nothing. A
// listing that failed is the error, never fewer folders or fewer pages
// left out: the grep is refused.
func (cn *Content) seenScope(user access.Asker) (storage.Scope, error) {
	folders, err := cn.SeenFolders(user)
	if err != nil {
		return storage.Scope{}, err
	}
	var in storage.Scope
	top := false
	for _, f := range folders {
		if f == "" {
			top = true
		} else {
			in = in.And(storage.Under(f))
		}
	}
	if !top {
		return in, nil
	}
	unseen, err := cn.UnseenAtTop(user)
	if err != nil {
		return storage.Scope{}, err
	}
	return in.And(storage.In("").But(unseen...)), nil
}

// GrepPages: every line of every page user sees matching a regex, by
// slug, then line. Where git is installed the store's own grep (git grep
// --no-index: pages not yet committed count too, in its own process,
// which a timeout can kill), else Go's regexp (RE2) over the store's
// texts (storage.GrepTexts). A pattern refused (bad syntax) or that takes
// too long is a refusal, as is any failed read; a folder the store
// couldn't go into (storage.Skipped) only logged, the hits of the rest
// kept.
//
// The regex never reads a file user may not see: the store is given only
// the folders of SeenFolders and the pages at the top user sees
// (seenScope). Hits it doesn't return still tell: a pattern that gives up
// on a line holding a word (PCRE's match limit, or the timeout) is an
// error only where that word is, so a search over everything, its hits
// filtered after, read other users' pages a guess at a time.
func (cn *Content) GrepPages(user access.Asker, pattern string, ignoreCase bool) ([]storage.GrepHit, error) {
	slugs := cn.VisibleSlugs(user)
	in, err := cn.seenScope(user)
	if err != nil {
		oplog.Logf("the folders to grep couldn't be listed: %v", err)
		return nil, refusal.Refuse(msgGrepUnlisted)
	} else if in.Empty() { // no folder seen: nothing read, not even the pattern
		return nil, nil
	}
	found, err := cn.grepStore(storage.GrepAsk{Pattern: pattern, IgnoreCase: ignoreCase, In: in})
	var e *storage.GrepError
	switch {
	case errors.As(err, &e) && e.TimedOut:
		return nil, refusal.Refuse(msgGrepTookTooLong, int(storage.GrepTimeout.Seconds()))
	case errors.As(err, &e) && e.Pattern != "":
		// What is wrong with the pattern itself is the asker's to hear
		// ("-e option, '(': missing closing parenthesis"); anything else
		// (the regex giving up on a line) only that it failed.
		return nil, refusal.Refuse(msgGrepBadPattern, e.Pattern)
	case errors.As(err, &e):
		oplog.Logf("%v", err)
		return nil, refusal.Refuse(msgGrepTooHard)
	case storage.OnlySkipped(err):
		oplog.Logf("grep: %v", err)
	case err != nil:
		oplog.Logf("grep: %v", err)
		return nil, refusal.Refuse(msgGrepUnlisted)
	}
	var hits []storage.GrepHit
	for _, h := range found {
		if slugs[h.Slug] {
			hits = append(hits, h)
		}
	}
	return hits, nil
}

// GrepsWithGo: the wiki's grep matches a pattern as a Go regexp (RE2)
// over the pages' texts, not with git grep: where the wiki keeps no
// history (git not on PATH), and where the page store has no git grep
// of its own (a store other than git's: the SQLite store's grep is
// storage.GrepTexts). grepStore's gate, and what grep_wiki tells the
// assistant.
func (cn *Content) GrepsWithGo() bool {
	_, git := storage.GrepperOf(cn.PageStore())
	return !cn.Cfg.Caps.History || !git
}

// grepStore: the page store's grep of ask: git grep where the store is
// git's with its history (storage.Grepper); else the store's own grep
// where its side has one (the SQLite store's, which holds the scope to
// its name rules), else Go's regexp over its texts (storage.GrepTexts;
// a store that couldn't be opened fails its reads: an error, never no
// hits).
func (cn *Content) grepStore(ask storage.GrepAsk) ([]storage.GrepHit, error) {
	ps, ctx := cn.PageStore(), context.Background()
	if g, ok := storage.GrepperOf(ps); ok && !cn.GrepsWithGo() {
		return g.Grep(ctx, ask)
	}
	if g, ok := storage.GrepperOf(cn.Side()); ok {
		return g.Grep(ctx, ask)
	}
	return storage.GrepTexts(ctx, ps, ask)
}
