// What a request (Req) is and what it looks up once of the store: who
// asks, its context and sharing mode, the wiki's pages as the store lists
// them. The task lookups that fill its other fields are taskrequest.go's.

package content

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// Req is what a response depends on besides the wiki: who asks, the
// sharing mode, what the views ask of the request (asked), and what is
// looked up once per request: the wiki's pages (one walk of its folders,
// however many parts of a page view list them), the task lists and the
// pinned lists they declare. A request that writes pages and then lists
// them would see the list from before: none does. The web makes it from
// the request (Server.newReq); it holds nothing of HTTP.
type Req struct {
	User access.Asker // who is asking (userOf): its Name "" for no one (Zonewiki itself)
	// Ctx: the request's context, which the store's reads take (context):
	// they end when it does. nil for a Req made without a request.
	Ctx        context.Context
	Sharing    bool   // sharing mode: what shows other pages around the page is hidden, pages not for sharing left out
	Stamp      string // TaskFiles.Stamp of the user (tasksStampFor)
	pinnedDone bool
	Pinned     []tasksyntax.ListInfo // the pinned lists (PinnedListsFor), once
	Counts     *tasklogic.TaskCounts // the Tasks links' counts, once (the web's taskCountsOnce)
	WatchNews  *int                  // WatchCount, once
	files      []pagefiles.PageFile  // the store's listing of the pages, once (PageFiles)
	stats      []pagefiles.PageStat  // the same with their mtimes, once
	TasksTimes string                // TasksMtimes, once (tasksKeyFor)
	slugs      map[string]bool
	Lists      map[string]tasksyntax.ListInfo
	Open       []*access.Task // OpenTasksFor, once
	openRead   bool
	Recent     []*access.Task // RecentClosedFor, once
	recentRead bool
	TasksPlace string // the view /tasks shows (tasksPage): where its Tasks links go
	// Asked: what the views ask of the request (RequestFacts); nil for a
	// Req made without one (a tool's, a test's).
	Asked *pagefiles.RequestFacts
}

// PageFiles: every page, as the store lists the whole wiki (Pages.Names),
// once per request (rq nil: listed now): listedPages, where a listing that
// failed as a whole is none (what reads it decides nothing shared).
func (rq *Req) PageFiles(cn *Content) []pagefiles.PageFile {
	files, err := rq.listedPages(cn)
	if err != nil {
		return []pagefiles.PageFile{}
	}
	return files
}

// listedPages: PageFiles, or the error of a listing that failed as a whole
// (the request's context ended, the wiki's folder can't be read), which a
// caller filling something shared across requests keeps nothing of. An
// entry the store couldn't read is skipped (storage.Skipped) and logged.
// Only a whole listing is kept for the request.
func (rq *Req) listedPages(cn *Content) ([]pagefiles.PageFile, error) {
	if rq != nil && rq.files != nil {
		return rq.files, nil
	}
	cn.PageWalks.Add(1)
	out := []pagefiles.PageFile{}
	if err := cn.listed(cn.PageStore().Names(rq.context(), storage.Whole(), func(slug string) bool {
		out = append(out, cn.pageFile(slug))
		return true
	})); err != nil {
		return nil, err
	}
	if rq != nil {
		rq.files = out
	}
	return out, nil
}

// listed: a listing's error as its caller takes it: nil where the store
// only skipped entries it couldn't read (each logged once, logSkipped, as a list shown leaves
// them out), the error otherwise (logged, but for the request's end).
func (cn *Content) listed(err error) error {
	switch {
	case err == nil:
		return nil
	case storage.OnlySkipped(err):
		var sk *storage.Skipped
		errors.As(err, &sk)
		cn.logSkipped(sk.Entries...)
		return nil
	case !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded):
		oplog.Logf("the pages couldn't be listed: %v", err)
	}
	return err
}

// pageFile: the page slug, a name the store listed, with its file in the
// wiki's folder.
func (cn *Content) pageFile(slug string) pagefiles.PageFile {
	return pagefiles.PageFile{Path: filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug)+".md"), Slug: slug}
}

// context: the request's context (Ctx), which every read of the store
// takes; the background's where there is no request or it has none.
func (rq *Req) context() context.Context {
	if rq == nil || rq.Ctx == nil {
		return context.Background()
	}
	return rq.Ctx
}

// ListedStats: every page with its file's mtime and stamp, once per request, so
// that a search's indexes look at each file once between them: the
// store's listing with each page's facts (Pages.List), or, where the
// request listed its pages already, each of them looked at (Pages.Stat),
// one gone meanwhile left out, one that couldn't be looked at skipped and
// logged (as the listing skips it). The error of a listing that failed as
// a whole (listedPages), which a cache shared across requests takes
// nothing of.
func (rq *Req) ListedStats(cn *Content) ([]pagefiles.PageStat, error) {
	if rq != nil && rq.stats != nil {
		return rq.stats, nil
	}
	ctx, out := rq.context(), []pagefiles.PageStat{}
	if rq != nil && rq.files != nil {
		for _, p := range rq.files {
			pi, err := cn.PageStore().Stat(ctx, p.Slug)
			switch {
			case errors.Is(err, storage.ErrNotExist):
				continue
			case err != nil && ctx.Err() != nil:
				return nil, ctx.Err()
			case err != nil:
				cn.logSkipped(fmt.Sprintf("%s: %v", p.Slug, err))
				continue
			}
			out = append(out, pagefiles.PageStat{PageFile: p, Mtime: pi.Modified, At: pi.At})
		}
	} else {
		cn.PageWalks.Add(1)
		if err := cn.listed(cn.PageStore().List(ctx, storage.Whole(), func(pi storage.PageInfo) bool {
			out = append(out, pagefiles.PageStat{PageFile: cn.pageFile(pi.Slug), Mtime: pi.Modified, At: pi.At})
			return true
		})); err != nil {
			return nil, err
		}
	}
	if rq != nil {
		rq.stats = out
		if rq.files == nil {
			rq.files = make([]pagefiles.PageFile, 0, len(out))
			for _, p := range out {
				rq.files = append(rq.files, p.PageFile)
			}
		}
	}
	return out, nil
}

// SlugSet: every page's slug (SlugSet), once per request.
func (rq *Req) SlugSet(cn *Content) map[string]bool {
	if rq == nil {
		return cn.SlugSet()
	}
	if rq.slugs == nil {
		rq.slugs = map[string]bool{}
		for _, p := range rq.PageFiles(cn) {
			rq.slugs[p.Slug] = true
		}
	}
	return rq.slugs
}

// Who: the user asking, "" for none (rq nil: Zonewiki itself, which has no
// private tasks of its own).
func (rq *Req) Who() access.Asker {
	if rq == nil {
		return access.Asker{}
	}
	return rq.User
}

// SlugSet: every page's slug as a set, whoever may see the page: for whether
// a page is there, not for what to show.
func (cn *Content) SlugSet() map[string]bool {
	out := map[string]bool{}
	for _, p := range cn.IterPages() {
		out[p.Slug] = true
	}
	return out
}

// ListHidden: in sharing mode a list that is not for sharing shows nowhere
// in the switcher.
func (rq *Req) ListHidden(l tasksyntax.ListInfo) bool { return rq != nil && rq.Sharing && l.NoShare }

// SignedIn: the request rq was made from comes with a session that holds,
// asked now (isSignedIn); false for a Req made without a request.
func (rq *Req) SignedIn() bool {
	if rq.Asked == nil {
		return false
	}
	return rq.Asked.SignedIn()
}

// ListedPages: PageFiles, with the error of a listing that failed as a
// whole (listedPages), which a door answers as an error, never as a wiki
// without pages. An entry the store couldn't read is left out and logged.
func (rq *Req) ListedPages(cn *Content) ([]pagefiles.PageFile, error) {
	return rq.listedPages(cn)
}
