// The pages as the doors (web, mcp) and news read them through the store:
// a page's text and facts, each with "not there" kept apart from "failed",
// which a door answers as an error and never as no page (storage plan B4.4a).

package pages

import (
	"errors"
	"path"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// IsNoPage: err says the page isn't there (storage.ErrNotExist: no file,
// a name no page may have, one reached through a link), not that it
// couldn't be read.
// Open to the doors as a pure function of an error.
//
//zone:door
func IsNoPage(err error) bool { return errors.Is(err, storage.ErrNotExist) }

// PageText: the text of the page slug for rq (nil: now), read through the
// store (ReadPage): IsNoPage where it isn't there, any other error where
// it couldn't be read.
func (pg *Pages) PageText(rq *shared.Req, slug string) (string, error) {
	return pg.ReadPage(rq.Context(), slug)
}

// pageFacts: the page slug's facts (Pages.Stat: its times and size) for rq
// (nil: now), IsNoPage where it isn't there.
func (pg *Pages) pageFacts(rq *shared.Req, slug string) (storage.PageInfo, error) {
	return pg.PageStore().Stat(rq.Context(), path.Clean(slug))
}

// PageThere: whether the page slug is there for rq (nil: now); an error
// where that couldn't be told, which is neither answer.
func (pg *Pages) PageThere(rq *shared.Req, slug string) (bool, error) {
	_, err := pg.pageFacts(rq, slug)
	switch {
	case err == nil:
		return true, nil
	case IsNoPage(err):
		return false, nil
	}
	return false, err
}
