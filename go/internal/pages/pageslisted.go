// The pages as the doors (web, mcp) and news read them through the store:
// a page's text and facts, and the request's listing, each with "not
// there" kept apart from "failed", which a door answers as an error and
// never as no page (storage plan B4.4a).

package pages

import (
	"errors"
	"path"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// IsNoPage: err says the page isn't there (storage.ErrNotExist: no file,
// a name no page may have, one reached through a link), not that it
// couldn't be read.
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

// PageListed: a page as the store listed it, its file and its facts.
type PageListed struct {
	pagefiles.PageFile
	Info storage.PageInfo
}

// ListedFacts: every page with its facts (Pages.List: the times the page
// menu shows and sorts by), for rq (nil: now); an entry the store couldn't
// read is left out and logged (Listed). The request keeps the pages as its
// listing (PageFiles), where it has none yet, so what else it shows lists
// the same. Where the listing failed as a whole, the pages of the places
// rq's user sees (Req.ListSeen), kept nowhere; the error where one of
// those can't be listed.
func (pg *Pages) ListedFacts(rq *shared.Req) ([]PageListed, error) {
	pg.PageWalks.Add(1)
	out := []PageListed{}
	take := func(pi storage.PageInfo) bool {
		out = append(out, PageListed{pg.PageFile(pi.Slug), pi})
		return true
	}
	if pg.Listed(pg.PageStore().List(rq.Context(), storage.Whole(), take)) != nil {
		out = []PageListed{}
		if err := rq.ListSeen(pg.Shared, take); err != nil {
			return nil, err
		}
		return out, nil
	}
	if rq != nil && rq.Files == nil {
		rq.Files = make([]pagefiles.PageFile, 0, len(out))
		for _, p := range out {
			rq.Files = append(rq.Files, p.PageFile)
		}
	}
	return out, nil
}
