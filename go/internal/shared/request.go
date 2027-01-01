// What a request (Req) is and what it looks up once of the store: who
// asks, its context and sharing mode, the wiki's pages as the store lists
// them. The task lookups that fill its other fields are taskrequest.go's.

package shared

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"slices"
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
// Open to the doors, which make it or are handed it.
//
//zone:door
type Req struct {
	User access.Asker // who is asking (userOf): its Name "" for no one (Zonewiki itself)
	// Ctx: the request's context, which the store's reads take (context):
	// they end when it does. nil for a Req made without a request.
	Ctx         context.Context
	Sharing     bool   // sharing mode: what shows other pages around the page is hidden, pages not for sharing left out
	Stamp       string // TaskFiles.Stamp of the user (tasksStampFor)
	PinnedDone  bool
	Pinned      []tasksyntax.ListInfo // the pinned lists (PinnedListsFor), once
	Counts      *tasklogic.TaskCounts // the Tasks links' counts, once (the web's taskCountsOnce)
	WatchNews   *int                  // WatchCount, once
	GuideNews   *int                  // GuideCount, once
	Files       []pagefiles.PageFile  // the store's listing of the pages, once (PageFiles)
	stats       []pagefiles.PageStat  // the same with their mtimes, once
	statsErr    error                 // why there are none though Files are, once (ListedStats)
	around      []pagefiles.PageFile  // PageFiles where that listing failed, once
	unlisted    []string              // the folders of the places the user sees that then couldn't be listed (PageFiles)
	shown       []pagefiles.PageStat  // ShownStats where it failed, once
	skipped     *storage.Skipped      // what the listing kept above went past, nil for nothing (LeftOut)
	apart       *apartList            // StatsApart where it failed, once
	TasksTimes  string                // TasksMtimes, once (tasksKeyFor)
	TasksUnread []access.Owner        // whose tasks couldn't all be read then
	// PagesUnread, TasksBroken, DocsUnread: what this request's search lacks
	// beside what refuses it. The pages that are there and couldn't be read,
	// by their slugs, and the owners of a task file that couldn't; and, asked
	// once the search is answered, the same of the docs it is over whose
	// texts, read after they were made (to index them, for a phrase, for a
	// result), couldn't be. Whoever asks, as the docs are everyone's: told to
	// User only by Search.LeftOut and Search.TasksLeftOut.
	PagesUnread []string
	TasksBroken []access.Owner
	DocsUnread  []func() (pages []string, tasks []access.Owner)
	slugs       map[string]bool
	Lists       map[string]tasksyntax.ListInfo
	Open        []*access.Task // OpenTasksFor, once
	OpenRead    bool
	Recent      []*access.Task // RecentClosedFor, once
	RecentRead  bool
	TasksPlace  string // the view /tasks shows (tasksPage): where its Tasks links go
	// Asked: what the views ask of the request (RequestFacts); nil for a
	// Req made without one (a tool's, a test's).
	Asked *pagefiles.RequestFacts
	// TasksPart: some of the tasks or lists User sees couldn't be read as
	// this request read them (OpenTasksFor, RecentClosedFor, TaskListsFor),
	// so Open, Recent or Lists may lack some. It may be told to User: unlike
	// TasksUnread, which names owners whoever asks, a place they don't see
	// never sets it.
	TasksPart bool
}

// PageFiles: every page, as the store lists the whole wiki (Pages.Names),
// once per request (rq nil: listed now): pageListing, where of a listing
// that failed as a whole every page is taken that could be listed
// (Access.ListedAround), for this alone: what reads it decides nothing
// shared, and Files stays empty for what does (pageListing, ListedStats).
func (rq *Req) PageFiles(sh *Shared) []pagefiles.PageFile {
	if rq != nil && rq.around != nil {
		return rq.around
	}
	files, err := rq.pageListing(sh)
	if err == nil {
		return files
	}
	around, unlisted := sh.ListedAround(rq.Who())
	files = append([]pagefiles.PageFile{}, around...)
	if rq != nil {
		rq.around, rq.unlisted = files, unlisted
	}
	return files
}

// pageListing: PageFiles, or the error of a listing that failed as a whole
// (the request's context ended, the wiki's folder can't be read), which a
// caller filling something shared across requests keeps nothing of. An
// entry the store couldn't read is skipped (storage.Skipped) and logged.
// Only a whole listing is kept for the request.
func (rq *Req) pageListing(sh *Shared) ([]pagefiles.PageFile, error) {
	if rq != nil && rq.Files != nil {
		return rq.Files, nil
	}
	sh.PageWalks.Add(1)
	out := []pagefiles.PageFile{}
	if err := rq.listed(sh, sh.PageStore().Names(rq.Context(), storage.Whole(), func(slug string) bool {
		out = append(out, sh.PageFile(slug))
		return true
	})); err != nil {
		return nil, err
	}
	if rq != nil {
		rq.Files = out
	}
	return out, nil
}

// Listed: a listing's error as its caller takes it: nil where the store
// only skipped entries it couldn't read (each logged once, logSkipped, as a list shown leaves
// them out), the error otherwise (logged, but for the request's end).
func (sh *Shared) Listed(err error) error {
	if err == nil {
		return nil
	}
	if sk, ok := storage.SkippedOf(err); ok {
		sh.logSkipped(sk.Entries...)
		return nil
	}
	if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		oplog.Logf("the pages couldn't be listed: %v", err)
	}
	return err
}

// listed: Listed of a listing the request keeps, with what it went past
// (LeftOut).
func (rq *Req) listed(sh *Shared, err error) error {
	skipped, _ := storage.SkippedOf(err)
	if err = sh.Listed(err); err == nil && rq != nil {
		rq.skipped = skipped
	}
	return err
}

// LeftOut: the pages the request's listing (ShownStats, StatsApart) went past because
// their files couldn't be read, by their slugs, and the folders it couldn't
// go into, whoever sees them: the asker is told of none they don't see. An
// entry that is no file (a socket by a page's name) is no page left out.
func (rq *Req) LeftOut() (pages, folders []string) {
	if rq == nil || rq.skipped == nil {
		return nil, nil
	}
	return rq.skipped.Unread, rq.skipped.Folders
}

// PageFile: the page slug, a name the store listed, with its file in the
// wiki's folder.
func (sh *Shared) PageFile(slug string) pagefiles.PageFile {
	return pagefiles.PageFile{Path: filepath.Join(sh.Cfg.Data, filepath.FromSlash(slug)+".md"), Slug: slug}
}

// pageStat: the page whose facts the store gave as pi, as a listing keeps it.
func (sh *Shared) pageStat(pi storage.PageInfo) pagefiles.PageStat {
	return pagefiles.PageStat{PageFile: sh.PageFile(pi.Slug), Mtime: pi.Modified, Created: pi.Created, At: pi.At}
}

// Context: the request's Context (Ctx), which every read of the store
// takes; the background's where there is no request or it has none.
func (rq *Req) Context() context.Context {
	if rq == nil || rq.Ctx == nil {
		return context.Background()
	}
	return rq.Ctx
}

// ListedStats: every page with its file's mtime and stamp, once per request, so
// that a search's indexes look at each file once between them: the
// store's listing with each page's facts (Pages.List), or, where the
// request listed its pages already, each of them looked at (Pages.Stat),
// one gone meanwhile left out; where one couldn't be looked at, the
// store's listing instead, asked once, which tells an entry it skips from a
// space that can't be read. The error of a listing that failed as
// a whole (pageListing), which a cache shared across requests takes
// nothing of.
func (rq *Req) ListedStats(sh *Shared) ([]pagefiles.PageStat, error) {
	if rq != nil && rq.stats != nil {
		return rq.stats, nil
	}
	if rq != nil && rq.statsErr != nil {
		return nil, rq.statsErr
	}
	ctx, looked := rq.Context(), rq != nil && rq.Files != nil
	var out []pagefiles.PageStat
	if looked {
		out = rq.filesStats(sh)
	}
	if out == nil {
		sh.PageWalks.Add(1)
		out = []pagefiles.PageStat{}
		if err := rq.listed(sh, sh.PageStore().List(ctx, storage.Whole(), func(pi storage.PageInfo) bool {
			if len(out) == cap(out) {
				out = slices.Grow(out, len(out)+64) // doubled: append's quarter copies a large wiki's listing many times
			}
			out = append(out, sh.pageStat(pi))
			return true
		})); err != nil {
			if looked {
				rq.statsErr = err // not every page looked at again before the next listing
			}
			return nil, err
		}
	}
	if rq != nil {
		rq.stats = out
		if rq.Files == nil {
			rq.Files = make([]pagefiles.PageFile, 0, len(out))
			for _, p := range out {
				rq.Files = append(rq.Files, p.PageFile)
			}
		}
	}
	return out, nil
}

// filesStats: each page the request listed already (Files) with its facts
// now (Pages.Stat), those gone meanwhile left out; nil where one couldn't
// be looked at.
func (rq *Req) filesStats(sh *Shared) []pagefiles.PageStat {
	out := make([]pagefiles.PageStat, 0, len(rq.Files))
	for _, p := range rq.Files {
		pi, err := sh.PageStore().Stat(rq.Context(), p.Slug)
		if errors.Is(err, storage.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil
		}
		out = append(out, sh.pageStat(pi))
	}
	return out
}

// ShownStats: ListedStats for what is shown to rq's user alone, never for
// a cache other requests share: where that listing failed as a whole, the
// pages of the places they see (listSeen), so that one they don't see that
// can't be read stops nothing; whole false then, no page of any other
// place among them. The error where a place they see can't be listed.
func (rq *Req) ShownStats(sh *Shared) (stats []pagefiles.PageStat, whole bool, err error) {
	if rq != nil && rq.shown != nil {
		return rq.shown, false, nil
	}
	if stats, err = rq.ListedStats(sh); err == nil {
		return stats, true, nil
	}
	out := []pagefiles.PageStat{}
	if err := rq.listSeen(sh, func(pi storage.PageInfo) bool {
		out = append(out, sh.pageStat(pi))
		return true
	}); err != nil {
		return nil, false, err
	}
	if rq != nil {
		rq.shown = out
	}
	return out, false, nil
}

// apartList: a listing part by part (StatsApart), kept for the request.
type apartList struct {
	stats    []pagefiles.PageStat
	unlisted access.Unlisted
}

// StatsApart: ListedStats for what every asker shares (an index, a count,
// the page's last commits), so that one space that can't be listed stops
// nobody outside it: where the listing of the whole failed, the pages of
// each part of the wiki that could be listed by itself (Access.ByParts),
// the parts A–Z, and what is left out (unlisted: ask it of a page that
// isn't among them, and of the asker). A part that failed hands over
// nothing, the pages it gave before it failed neither. The error where the
// parts can't be told or the request ended: nothing is known then. Never
// for what writes or judges names, which goes on refusing by the whole's
// error (pageListing, Access.SeenPagesStrict). Once per request, unlisted
// too: it speaks of the moment of the listing, not of a part that failed or
// answers since. A space whose store the table lacks (never written in, or
// just ended) is in no part: Has can't tell its pages, Failed says no.
func (rq *Req) StatsApart(sh *Shared) (stats []pagefiles.PageStat, unlisted access.Unlisted, err error) {
	if rq != nil && rq.apart != nil {
		return rq.apart.stats, rq.apart.unlisted, nil
	}
	if stats, err = rq.ListedStats(sh); err == nil {
		return stats, access.Unlisted{}, nil
	}
	return rq.listApart(sh)
}

// PagesApart: StatsApart's pages without their stamps, which a healthy
// wiki's listing doesn't look up for them (pageListing).
func (rq *Req) PagesApart(sh *Shared) ([]pagefiles.PageFile, access.Unlisted, error) {
	if rq == nil || rq.apart == nil {
		if files, err := rq.pageListing(sh); err == nil {
			return files, access.Unlisted{}, nil
		}
	}
	stats, unlisted, err := rq.listApart(sh)
	if err != nil {
		return nil, unlisted, err
	}
	files := make([]pagefiles.PageFile, len(stats))
	for i, p := range stats {
		files[i] = p.PageFile
	}
	return files, unlisted, nil
}

// listApart: StatsApart once the listing of the whole failed.
func (rq *Req) listApart(sh *Shared) ([]pagefiles.PageStat, access.Unlisted, error) {
	if rq != nil && rq.apart != nil {
		return rq.apart.stats, rq.apart.unlisted, nil
	}
	ctx := rq.Context()
	if err := ctx.Err(); err != nil {
		return nil, access.Unlisted{}, err
	}
	type partStats struct {
		part  string
		stats []pagefiles.PageStat
	}
	var parts []partStats
	skipped := &storage.Skipped{}
	unlisted, err := sh.ByParts(ctx, func(in storage.Scope, part string) error {
		sh.PageWalks.Add(1)
		of := partStats{part: part}
		err := sh.PageStore().List(ctx, in, func(pi storage.PageInfo) bool {
			of.stats = append(of.stats, sh.pageStat(pi))
			return true
		})
		if sk, ok := storage.SkippedOf(err); ok {
			sh.logSkipped(sk.Entries...)
			skipped.Unread, skipped.Folders = append(skipped.Unread, sk.Unread...), append(skipped.Folders, sk.Folders...)
			err = nil
		}
		parts = append(parts, of)
		return err
	})
	if err != nil {
		return nil, access.Unlisted{}, err
	}
	out := []pagefiles.PageStat{}
	for _, of := range parts {
		if !unlisted.Failed(of.part) {
			out = append(out, of.stats...)
		}
	}
	if rq != nil {
		rq.apart, rq.skipped = &apartList{out, unlisted}, skipped
	}
	return out, unlisted, nil
}

// listSeen: the pages of the places rq's user sees (Access.SeenScope)
// handed to see, each with its facts (Pages.List): what is shown to them
// where the whole wiki's listing failed. Its error (Listed) is of a place
// they see, or of the table of the stores.
func (rq *Req) listSeen(sh *Shared, see func(storage.PageInfo) bool) error {
	in, err := sh.SeenScope(rq.Who())
	if err != nil {
		return sh.Listed(err)
	}
	sh.PageWalks.Add(1)
	return rq.listed(sh, sh.PageStore().List(rq.Context(), in, see))
}

// SlugSet: every page's slug (PageFiles) as a set, whoever may see the
// page, once per request: for whether a page is there, not for what to show.
func (rq *Req) SlugSet(sh *Shared) map[string]bool {
	if rq == nil {
		rq = &Req{}
	}
	if rq.slugs == nil {
		rq.slugs = map[string]bool{}
		for _, p := range rq.PageFiles(sh) {
			rq.slugs[p.Slug] = true
		}
	}
	return rq.slugs
}

// MayBeThere: whether a link to slug may lead to a page: one of SlugSet's,
// or, in a place the asker sees whose own listing failed (unlisted), one
// that the store has or couldn't say it hasn't. Only for how a link is
// drawn: a page is not called missing for a listing that failed. Elsewhere
// the store is asked nothing: a name it can't look up (too long, a loop on
// the way) would else be drawn otherwise while some space is broken, and
// tell who doesn't see that space of it.
func (rq *Req) MayBeThere(sh *Shared, slug string) bool {
	if rq.SlugSet(sh)[slug] {
		return true
	}
	if !slices.ContainsFunc(rq.unlisted, func(folder string) bool { return InFolder(slug, folder) }) || !sh.CanSee(rq.User, slug) {
		return false
	}
	_, err := sh.PageStore().Stat(rq.Context(), path.Clean(slug))
	return !errors.Is(err, storage.ErrNotExist)
}

// Who: the user asking, "" for none (rq nil: Zonewiki itself, which has no
// private tasks of its own).
func (rq *Req) Who() access.Asker {
	if rq == nil {
		return access.Asker{}
	}
	return rq.User
}

// SignedIn: the request rq was made from comes with a session that holds,
// asked now (isSignedIn); false for a Req made without a request.
func (rq *Req) SignedIn() bool {
	if rq.Asked == nil {
		return false
	}
	return rq.Asked.SignedIn()
}
