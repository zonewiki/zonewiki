// A page's text as content's operations read it: through the wiki's store
// (Access.PageStore), "not there" kept apart from "failed": what both the
// pages' and the tasks' layers read a page by.

package content

import (
	"context"
	"errors"
	"path"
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
	text, err := cn.readPage(ctx, slug)
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return &text, nil
}
