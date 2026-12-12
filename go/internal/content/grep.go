// Grep over the pages a user sees (GrepPages): git grep given only the
// folders and top pages user may read, or a plain match without git.

package content

import (
	"context"
	"errors"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// seenScope: what git grep is told to read for user (GrepPages, the
// store's GrepText): the folders of SeenFolders and, where the wiki's top
// is one, the pages there user doesn't see (UnseenAtTop: a
// page named spaces is no one's), left out. A listing that failed is the
// error, never fewer folders or fewer pages left out: the grep is refused.
func (cn *Content) seenScope(user access.Asker) (folders, leftOutAtTop []string, err error) {
	if folders, err = cn.SeenFolders(user); err != nil || !slices.Contains(folders, "") {
		return folders, nil, err
	}
	leftOutAtTop, err = cn.UnseenAtTop(user)
	return folders, leftOutAtTop, err
}

// GrepPages: every line of every page user sees matching a regex, in file
// order. git matches (git grep --no-index, so pages not yet committed count
// too) in its own process, which a timeout can kill. Without git, the
// pattern is matched as plain text. A pattern git refuses (bad syntax)
// or that takes too long is a refusal.
//
// The regex never reads a file user may not see: git is given only the
// folders of SeenFolders and the pages at the top user sees (seenScope).
// Hits it doesn't return still tell: a pattern that gives up on a line
// holding a word (PCRE's match limit, or the timeout) is an error only
// where that word is, so a search over everything, its hits filtered
// after, read other users' pages a guess at a time.
func (cn *Content) GrepPages(user access.Asker, pattern string, ignoreCase bool) ([]history.GrepHit, error) {
	slugs := cn.VisibleSlugs(user)
	if !cn.Cfg.GitEnabled {
		return cn.plainGrep(slugs, pattern, ignoreCase), nil
	}
	folders, leftOut, err := cn.seenScope(user)
	if err != nil {
		oplog.Logf("the folders to grep couldn't be listed: %v", err)
		return nil, refusal.Refuse(msgGrepUnlisted)
	}
	found, err := cn.GrepText(pattern, ignoreCase, folders, leftOut)
	var e *store.GrepError
	switch {
	case errors.As(err, &e) && e.TimedOut:
		return nil, refusal.Refuse(msgGrepTookTooLong, int(history.GrepTimeout.Seconds()))
	case errors.As(err, &e) && e.Pattern != "":
		// What is wrong with the pattern itself is the asker's to hear
		// ("-e option, '(': missing closing parenthesis"); anything else
		// (the regex giving up on a line) only that it failed.
		return nil, refusal.Refuse(msgGrepBadPattern, e.Pattern)
	case err != nil:
		oplog.Logf("%v", err)
		return nil, refusal.Refuse(msgGrepTooHard)
	}
	var hits []history.GrepHit
	for _, h := range found {
		if slugs[h.Slug] { // pages only: not _assets/, _tasks/, …
			hits = append(hits, h)
		}
	}
	return hits, nil
}

// plainGrep: GrepPages without git: the lines of the pages of slugs
// holding pattern as plain text.
func (cn *Content) plainGrep(slugs map[string]bool, pattern string, ignoreCase bool) []history.GrepHit {
	var hits []history.GrepHit
	needle := pattern
	if ignoreCase {
		needle = strings.ToLower(pattern)
	}
	for _, p := range cn.SortedPages() {
		if !slugs[p.Slug] {
			continue
		}
		text, err := cn.readPage(context.Background(), p.Slug)
		if err != nil {
			if !errors.Is(err, storage.ErrNotExist) { // gone meanwhile: no hit
				oplog.Logf("grep: %s couldn't be read: %v", p.Slug, err)
			}
			continue
		}
		for n, line := range mdtext.SplitLines(strings.ToValidUTF8(text, "\uFFFD")) {
			line = mdtext.LineBody(line)
			hay := line
			if ignoreCase {
				hay = strings.ToLower(line)
			}
			if strings.Contains(hay, needle) {
				hits = append(hits, history.GrepHit{Slug: p.Slug, Number: n + 1, Line: line})
			}
		}
	}
	return hits
}
