// Grep over the pages a user sees (GrepPages): the store's grep given only
// the folders and top pages user may read (access.SeenScope): git's where
// git is installed, a store's own (the SQLite store's), else Go's regexp over
// the store's texts.

package pages

import (
	"context"
	"errors"
	"zonewiki/internal/access"
	"zonewiki/internal/clientregex"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// GrepPages: every line of every page user sees matching a regex, by
// slug, then line. Where git is installed the store's own grep (git grep
// --no-index: pages not yet committed count too, in its own process,
// which a timeout can kill), else Go's regexp (RE2) over the store's
// texts (storage.GrepTexts). A pattern refused (bad syntax) or that takes
// too long, or past ctx's end, is a refusal, as is any failed read, a folder the store
// couldn't go into among them: the hits of the rest would read as all. An
// entry that is no page (storage.OnlyPagesSkipped: a pipe named as one)
// is only logged, as a tag's rename passes over it (SeenPagesStrict). A
// page there that couldn't be read is logged and said: the hits of the
// others come with ErrGrepPartUnread, the one error that has hits.
//
// The regex never reads a file user may not see: the store is given only
// the folders of SeenFolders (access.SeenScope). Hits it doesn't return still tell: a pattern that gives up
// on a line holding a word (PCRE's match limit, or the timeout) is an
// error only where that word is, so a search over everything, its hits
// filtered after, read other users' pages a guess at a time.
//
// A hit is kept where the store lists its page in that scope and user
// finds it (CanFind), asked once the store has answered. The listing is
// the scope's alone, never the wiki's: what can't be read in a place user
// doesn't see takes none of their hits away. Its error is a refusal.
func (pg *Pages) GrepPages(ctx context.Context, user access.Asker, pattern string, ignoreCase bool) ([]storage.GrepHit, error) {
	in, err := pg.SeenScope(user)
	if err != nil {
		oplog.Logf("the folders to grep couldn't be listed: %v", err)
		return nil, refusal.Refuse(msgGrepUnlisted)
	} else if in.Empty() { // no folder seen: nothing read, not even the pattern
		return nil, nil
	}
	listed := map[string]bool{}
	err = pg.PageStore().Names(ctx, in, func(slug string) bool { listed[slug] = true; return true })
	if err != nil {
		oplog.Logf("the pages to grep couldn't all be listed: %v", err)
		if !storage.OnlyPagesSkipped(err) {
			return nil, refusal.Refuse(msgGrepUnlisted)
		}
	}
	found, err := pg.grepStore(ctx, storage.GrepAsk{Pattern: pattern, IgnoreCase: ignoreCase, In: in})
	unread := grepAnswer(err)
	if unread != nil && !errors.Is(unread, ErrGrepPartUnread) {
		return nil, unread
	}
	var hits []storage.GrepHit
	for _, h := range found {
		if listed[h.Slug] && pg.CanFind(user, h.Slug) {
			hits = append(hits, h)
		}
	}
	return hits, unread
}

// grepAnswer: what GrepPages answers with where the store's grep ended in
// err: ErrGrepPartUnread, which leaves its hits; a refusal, with none; nil
// where all was read.
func grepAnswer(err error) error {
	var e *storage.GrepError
	switch {
	case errors.As(err, &e) && e.TimedOut:
		return refusal.Refuse(msgGrepTookTooLong, int(clientregex.Timeout.Seconds()))
	case errors.As(err, &e) && e.Pattern != "":
		// What is wrong with the pattern itself is the asker's to hear
		// ("-e option, '(': missing closing parenthesis"); anything else
		// (the regex giving up on a line) only that it failed.
		return refusal.Refuse(msgGrepBadPattern, e.Pattern)
	case errors.As(err, &e):
		oplog.Logf("%v", err)
		return refusal.Refuse(msgGrepTooHard)
	case storage.OnlyPagesSkipped(err):
		oplog.Logf("grep: %v", err)
		if storage.UnreadPages(err) {
			return ErrGrepPartUnread
		}
	case err != nil:
		oplog.Logf("grep: %v", err)
		return refusal.Refuse(msgGrepUnlisted)
	}
	return nil
}

// ErrGrepPartUnread: GrepPages' hits aren't all: a page the asker sees
// couldn't be read (the log names it).
// Open to the doors: the tool adds it to the hits.
//
//zone:door
var ErrGrepPartUnread = errors.New("a part of the wiki couldn't be read")

// GrepsWithGo: the wiki's grep matches a pattern as a Go regexp (RE2)
// over the pages' texts, not with git grep: where the wiki keeps no
// history (git not on PATH), and where the page store has no git grep
// of its own (a store other than git's: the SQLite store's grep is
// storage.GrepTexts). grepStore's gate, and what grep_wiki tells the
// assistant.
func (pg *Pages) GrepsWithGo() bool {
	_, git := storage.GrepperOf(pg.PageStore())
	return !pg.Cfg.Caps.History || !git
}

// grepStore: the page store's grep of ask: git grep where the store is
// git's with its history (storage.Grepper); else the store's own grep
// where its side has one (the SQLite store's, which holds the scope to
// its name rules), else Go's regexp over its texts (storage.GrepTexts;
// a store that couldn't be opened fails its reads: an error, never no
// hits).
func (pg *Pages) grepStore(ctx context.Context, ask storage.GrepAsk) ([]storage.GrepHit, error) {
	ps := pg.PageStore()
	if g, ok := storage.GrepperOf(ps); ok && !pg.GrepsWithGo() {
		return g.Grep(ctx, ask)
	}
	if g, ok := storage.GrepperOf(pg.Side()); ok {
		return g.Grep(ctx, ask)
	}
	return storage.GrepTexts(ctx, ps, ask)
}
