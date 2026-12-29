// A page's text as content's operations read it: through the wiki's store
// (Access.PageStore), "not there" kept apart from "failed": what both the
// pages' and the tasks' layers read a page by.

package shared

import (
	"context"
	"errors"
	"path"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// ReadPage: the text of the page slug (cleaned, as SafePath cleans it),
// read through the store (Pages.Read): storage.ErrNotExist (errors.Is)
// where it isn't there, a name no page may have, or one reached through a
// link; any other error where the store couldn't say.
func (sh *Shared) ReadPage(ctx context.Context, slug string) (string, error) {
	text, _, err := sh.PageStore().Read(ctx, path.Clean(slug))
	return text, err
}

// CurrentPageAt: ReadPage as pagedisk.CurrentText answers (nil and no
// error where the page isn't there), and the stamp of the read (the zero
// Stamp there): what a write made from it rests on.
func (sh *Shared) CurrentPageAt(ctx context.Context, slug string) (*string, storage.Stamp, error) {
	text, at, err := sh.PageStore().Read(ctx, path.Clean(slug))
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return nil, storage.Stamp{}, nil
	case err != nil:
		return nil, storage.Stamp{}, err
	}
	return &text, at, nil
}

// PageInStore: whether the page slug is there (cleaned, as ReadPage cleans
// it), asked of the store (storage.Exists): false with no error where it
// isn't, a name no page may have, or one reached through a link; an error
// where the store couldn't say (a stat refused, a page's name on a
// folder), which no caller takes for "not there".
func (sh *Shared) PageInStore(ctx context.Context, slug string) (bool, error) {
	return storage.Exists(ctx, sh.PageStore(), path.Clean(slug))
}

// maxSkipsLogged: how many skipped entries the log names in a run.
const maxSkipsLogged = 1000

// logSkipped names in the log, in one line, the entries a listing of the
// pages skipped (storage.Skipped's, each its path and why) that it hasn't
// named yet: one that lasts (a socket by a page's name) is named once,
// not on every request that lists the pages; after maxSkipsLogged, none
// more.
func (sh *Shared) logSkipped(entries ...string) {
	sl := &sh.skipsLogged
	sl.Lock()
	if sl.seen == nil {
		sl.seen = map[string]bool{}
	}
	var news []string
	for _, e := range entries {
		if !sl.seen[e] && len(sl.seen) < maxSkipsLogged {
			sl.seen[e] = true
			news = append(news, e)
		}
	}
	sl.Unlock()
	if len(news) > 0 {
		oplog.Logf("the pages were listed without some they couldn't read: %v", news)
	}
}

// SaidUnread names the page slug, listed and not read (err), in the log, as
// logSkipped does: once, however many requests meet it.
func (sh *Shared) SaidUnread(slug string, err error) { sh.logSkipped(slug + ": " + err.Error()) }

// StatsAround: Access.ListedStatsAround, its listings' errors logged as every
// list shown has them (Listed): a page that can't be looked at once, not at
// each call.
func (sh *Shared) StatsAround(user access.Asker) (pages []pagefiles.PageStat, unlisted []string) {
	return sh.Access.ListedStatsAround(user, func(err error) { _ = sh.Listed(err) })
}
