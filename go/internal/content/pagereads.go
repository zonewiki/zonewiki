// A page's text as content's operations read it: through the wiki's store
// (Access.PageStore), "not there" kept apart from "failed": what both the
// pages' and the tasks' layers read a page by.

package content

import (
	"context"
	"errors"
	"path"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// readPage: the text of the page slug (cleaned, as SafePath cleans it),
// read through the store (Pages.Read): storage.ErrNotExist (errors.Is)
// where it isn't there, a name no page may have, or one reached through a
// link; any other error where the store couldn't say.
func (cn *Content) readPage(ctx context.Context, slug string) (string, error) {
	text, _, err := cn.PageStore().Read(ctx, path.Clean(slug))
	return text, err
}

// currentPage: readPage as pagefiles.CurrentText answers: nil and no error
// where the page isn't there.
func (cn *Content) currentPage(ctx context.Context, slug string) (*string, error) {
	text, _, err := cn.currentPageAt(ctx, slug)
	return text, err
}

// currentPageAt: currentPage and the stamp of the read (the zero Stamp
// where the page isn't there): what a write made from it rests on.
func (cn *Content) currentPageAt(ctx context.Context, slug string) (*string, storage.Stamp, error) {
	text, at, err := cn.PageStore().Read(ctx, path.Clean(slug))
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return nil, storage.Stamp{}, nil
	case err != nil:
		return nil, storage.Stamp{}, err
	}
	return &text, at, nil
}

// pageThere: whether the page slug is there (cleaned, as readPage cleans
// it), asked of the store (storage.Exists): false with no error where it
// isn't, a name no page may have, or one reached through a link; an error
// where the store couldn't say (a stat refused, a page's name on a
// folder), which no caller takes for "not there".
func (cn *Content) pageThere(ctx context.Context, slug string) (bool, error) {
	return storage.Exists(ctx, cn.PageStore(), path.Clean(slug))
}

// maxSkipsLogged: how many skipped entries the log names in a run.
const maxSkipsLogged = 1000

// logSkipped names in the log, in one line, the entries a listing of the
// pages skipped (storage.Skipped's, each its path and why) that it hasn't
// named yet: one that lasts (a socket by a page's name) is named once,
// not on every request that lists the pages; after maxSkipsLogged, none
// more.
func (cn *Content) logSkipped(entries ...string) {
	sl := &cn.skipsLogged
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
