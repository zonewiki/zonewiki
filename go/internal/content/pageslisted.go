// The pages as the doors (web, mcp) and news read them through the store:
// a page's text and facts, and the request's listing, each with "not
// there" kept apart from "failed", which a door answers as an error and
// never as no page (storage plan B4.4a).

package content

import (
	"errors"
	"path"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// IsNoPage: err says the page isn't there (storage.ErrNotExist: no file,
// a name no page may have, one reached through a link), not that it
// couldn't be read.
func IsNoPage(err error) bool { return errors.Is(err, storage.ErrNotExist) }

// PageText: the text of the page slug for rq (nil: now), read through the
// store (readPage): IsNoPage where it isn't there, any other error where
// it couldn't be read.
func (cn *Content) PageText(rq *Req, slug string) (string, error) {
	return cn.readPage(rq.context(), slug)
}

// pageFacts: the page slug's facts (Pages.Stat: its times and size) for rq
// (nil: now), IsNoPage where it isn't there.
func (cn *Content) pageFacts(rq *Req, slug string) (storage.PageInfo, error) {
	return cn.PageStore().Stat(rq.context(), path.Clean(slug))
}

// PageThere: whether the page slug is there for rq (nil: now); an error
// where that couldn't be told, which is neither answer.
func (cn *Content) PageThere(rq *Req, slug string) (bool, error) {
	_, err := cn.pageFacts(rq, slug)
	switch {
	case err == nil:
		return true, nil
	case IsNoPage(err):
		return false, nil
	}
	return false, err
}

// ListedPages: PageFiles, with the error of a listing that failed as a
// whole (listedPages), which a door answers as an error, never as a wiki
// without pages. An entry the store couldn't read is left out and logged.
func (rq *Req) ListedPages(cn *Content) ([]pagefiles.PageFile, error) {
	return rq.listedPages(cn)
}

// PageListed: a page as the store listed it, its file and its facts.
type PageListed struct {
	pagefiles.PageFile
	Info storage.PageInfo
}

// ListedFacts: every page with its facts (Pages.List: the times the page
// menu shows and sorts by), for rq (nil: now), or the error of a listing
// that failed as a whole; an entry the store couldn't read is left out
// and logged (listed). The request keeps the pages as its listing
// (PageFiles), where it has none yet, so what else it shows lists the same.
func (rq *Req) ListedFacts(cn *Content) ([]PageListed, error) {
	cn.PageWalks.Add(1)
	out := []PageListed{}
	if err := cn.listed(cn.PageStore().List(rq.context(), storage.Whole(), func(pi storage.PageInfo) bool {
		out = append(out, PageListed{cn.pageFile(pi.Slug), pi})
		return true
	})); err != nil {
		return nil, err
	}
	if rq != nil && rq.files == nil {
		rq.files = make([]pagefiles.PageFile, 0, len(out))
		for _, p := range out {
			rq.files = append(rq.files, p.PageFile)
		}
	}
	return out, nil
}
