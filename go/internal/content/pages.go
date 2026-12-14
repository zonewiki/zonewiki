// The wiki's pages as files: slugs, listing (SafePath and the walk are
// pagepaths.go's), sharing mode, the link graph (link targets, backlinks,
// rewriting links on a rename), the task app's lists and home as pages
// declare them, url(), and what a request (Req) looks up once: its pages,
// tasks and lists, the counts kept for its user, whether it has Updates
// and an Inbox.

package content

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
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
	stamp      string // TaskFiles.Stamp of the user (tasksStamp)
	pinnedDone bool
	pinned     []tasksyntax.ListInfo // the pinned lists (PinnedLists), once
	Counts     *tasklogic.TaskCounts // the Tasks links' counts, once (the web's taskCountsOnce)
	WatchNews  *int                  // WatchCount, once
	files      []pagefiles.PageFile  // the store's listing of the pages, once (PageFiles)
	stats      []pagefiles.PageStat  // the same with their mtimes, once
	TasksTimes string                // TasksMtimes, once (tasksKeyFor)
	slugs      map[string]bool
	lists      map[string]tasksyntax.ListInfo
	open       []*access.Task // OpenTasks, once
	openRead   bool
	recent     []*access.Task // recentClosed, once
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

// RecentClosed: the closed tasks of this month and the last that have news
// for the request's user (RecentUpdates), read once a request.
func (rq *Req) RecentClosed(cn *Content) []*access.Task {
	if rq == nil {
		return nil
	}
	if !rq.recentRead {
		rq.recent, rq.recentRead = cn.RecentUpdates(rq.User), true
	}
	return rq.recent
}

// OpenTasks: the open tasks the request's user sees, read once per request
// (rq nil: read now, shared ones only): the Tasks links' counts, the task
// places and a page's linked tasks all go by them, and reading them is
// reading and parsing the task files whole.
func (rq *Req) OpenTasks(cn *Content) []*access.Task {
	if rq == nil {
		return cn.TaskFiles.Open(access.Asker{})
	}
	if !rq.openRead {
		rq.open, rq.openRead = cn.TaskFiles.Open(rq.User), true
	}
	return rq.open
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

// TaskLists: TaskLists for the user asking, once per request.
func (rq *Req) TaskLists(cn *Content) map[string]tasksyntax.ListInfo {
	if rq == nil {
		return cn.TaskLists(access.Asker{})
	}
	if rq.lists == nil {
		rq.lists = cn.TaskLists(rq.User)
	}
	return rq.lists
}

// Who: the user asking, "" for none (rq nil: Zonewiki itself, which has no
// private tasks of its own).
func (rq *Req) Who() access.Asker {
	if rq == nil {
		return access.Asker{}
	}
	return rq.User
}

// IsProtected: the home page, a user's private home and a group's home, never renamed or deleted.
func (cn *Content) IsProtected(slug string) bool {
	return slug == "index" || cn.IsPrivateHome(slug) || cn.IsGroupHome(slug)
}

// AllSlugs: every page's slug, sorted, whoever may see the page
// (SortedPages).
func (cn *Content) AllSlugs() []string {
	var out []string
	for _, p := range cn.SortedPages() {
		out = append(out, p.Slug)
	}
	return out
}

// SameNamePages: the pages rq's user sees (and sharing mode shows) whose
// last part is slug's, slug itself aside: what a link to the missing page
// slug may have meant ([[foo]] for journal/foo, [[old/foo]] for new/foo).
// Links are paths from the root and never resolve by a name alone, so this
// only helps to fix one (the editor's Did you mean). At most limit, by slug.
func (cn *Content) SameNamePages(rq *Req, slug string, limit int) []string {
	name := path.Base(slug)
	var out []string
	for _, p := range rq.PageFiles(cn) {
		if p.Slug != slug && path.Base(p.Slug) == name && !cn.HiddenPage(rq, p.Slug) {
			out = append(out, p.Slug)
		}
	}
	sort.Strings(out)
	return out[:min(limit, len(out))]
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

// ListQuicknote: every note, newest first (in sharing mode without
// those not for sharing): the top of the user's private folder
// (InQuicknote); none for who has none (Zonewiki itself, a visitor).
func (cn *Content) ListQuicknote(rq *Req) []pagefiles.Quicknote {
	own := cn.PrivateFolder(rq.User)
	if own == "" {
		return nil
	}
	// The store's pages at the folder's top (a link is none, as it is no
	// page); a listing that failed lists none, never others'.
	var slugs []string
	err := cn.PageStore().Names(context.Background(), storage.In(own), func(slug string) bool {
		slugs = append(slugs, slug)
		return true
	})
	if err != nil {
		oplog.Logf("notes of %s not listed: %v", own, err)
		if !storage.OnlySkipped(err) {
			return nil
		}
	}
	var notes []pagefiles.Quicknote
	for _, slug := range slugs {
		m := place.QuicknoteRE.FindStringSubmatch(slug)
		if m == nil || !cn.InQuicknote(rq.User, slug) || cn.HiddenPage(rq, slug) {
			continue
		}
		ts, err := time.ParseInLocation("2006-01-02_15-04-05", m[1], cn.Zone())
		if err != nil {
			continue
		}
		title, _ := cn.PageMeta("", slug)
		notes = append(notes, pagefiles.Quicknote{Slug: slug, Title: title, Date: ts.Format("2006-01-02 15:04"), ModTime: ts})
	}
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].ModTime.After(notes[j].ModTime) })
	return notes
}

// IsNoshare: a page the noshare setting names: in a noshare folder, or with a
// noshare tag in its frontmatter, read through the store and kept in
// NoshareCache by the stamp of the text read. A page whose file can't be
// read or stamped (any error but its not being there) is not known to be
// for sharing: true, and not kept, so the next ask reads again (one
// already cached as not noshare keeps that only while its stamp is the one
// the store gives now). A page with no file (a deleted one Changes names)
// has no tags: its folder alone says, as for a name the page rules refuse
// (SafePath's, which the store holds: not there to it). A name every store
// refuses whatever the rules say (storage.CleanRel: lost+found at the top,
// a .git folder), which SafePath may take, is a page the store won't read:
// true; so is a name the rules take whose file the store can't judge (a
// link on the way, which the store's Stat reads as no page: PageNamed).
func (cn *Content) IsNoshare(slug string) bool { return cn.noshareIn(cn.PageStore(), slug) }

// noshareIn: IsNoshare, the page's tags read from pages (the wiki's store;
// a test's whose reads fail). Outside a test pages must be cn.PageStore():
// what it reads fills NoshareCache, which every caller of IsNoshare is
// answered from.
func (cn *Content) noshareIn(pages storage.Pages, slug string) bool {
	s := cn.Settings()
	if cn.inNoshareFolder(slug) {
		return true
	}
	if len(s.NoshareTags) == 0 {
		return false
	}
	clean := path.Clean(slug)
	if !storage.CleanRel(clean) {
		return true
	}
	if !cn.PageNamed(slug) {
		// No page's name: no page. A name whose file the store can't
		// judge (a link on the way, a path it can't follow, a store not
		// opened): hidden (the store's Stat below takes a link on the way
		// for no page). A store that keeps no file for any page (SQLite)
		// is asked below.
		_, named := access.SafeSlug(slug)
		return named
	}
	ctx := context.Background()
	pi, err := pages.Stat(ctx, clean)
	if err != nil {
		return !errors.Is(err, storage.ErrNotExist)
	}
	cn.noshareMu.Lock()
	cached, ok := cn.NoshareCache[clean]
	cn.noshareMu.Unlock()
	if ok && cached.At == pi.At {
		return cached.Hidden
	}
	text, at, err := pages.Read(ctx, clean)
	if err != nil {
		return !errors.Is(err, storage.ErrNotExist)
	}
	hidden := false
	meta, _ := mdtext.ParseFrontmatter(text)
	for _, t := range meta.Tags {
		if s.NoshareTags[strings.ToLower(t)] {
			hidden = true
		}
	}
	// Kept only under the settings it was judged by: new ones are in place
	// before ForgetSettingsCaches clears (swapSettings, in the same step),
	// so an answer of the old ones never stays past the clear.
	cn.noshareMu.Lock()
	if cn.Settings() == s {
		cn.NoshareCache[clean] = pagefiles.NoshareEntry{At: at, Hidden: hidden}
	}
	cn.noshareMu.Unlock()
	return hidden
}

// ForgetSettingsCaches: what content keeps of the settings forgotten, for
// new ones (the store's hook SettingsSwapped, through the start's
// settingsSwapped, in the step that swaps them in): the noshare tags of
// every page, under noshareMu.
func (cn *Content) ForgetSettingsCaches() {
	cn.noshareMu.Lock()
	clear(cn.NoshareCache)
	cn.noshareMu.Unlock()
}

// HiddenPage: a page to leave out of this response: one the user doesn't
// find (CanFind: a page of a space they aren't in, the wiki's guide to who
// isn't in the main space), or sharing mode is on and the page is not for
// sharing. A page they open by its name asks CanSee and sharing mode
// alone (refusePage), as the wiki's guide is every user's to read.
func (cn *Content) HiddenPage(rq *Req, slug string) bool {
	return rq != nil && (!cn.CanFind(rq.User, slug) || rq.Sharing && cn.IsNoshare(slug))
}

// inNoshareFolder: slug is in a folder not for sharing (IsNoshare, its
// folders alone), both folded as PlaceOf folds a folder's name
// (place.FoldName): spaces/~/ſam/x is sam's, so noshare's spaces/~/sam/
// hides it. Or lowered as the folders are (strings.ToLower), so the dotted
// capital I, which only ToLower makes an i, hides a page as it always did.
func (cn *Content) inNoshareFolder(slug string) bool {
	in := func(s, f string) bool { return strings.HasPrefix(s, f) || s == f[:len(f)-1] }
	low, fold := strings.ToLower(slug), place.FoldName(slug)
	for _, f := range cn.Settings().NoshareFolder {
		if in(low, f) || in(fold, place.FoldName(f)) {
			return true
		}
	}
	return false
}

// SeesPast: rq's user may read the past of the page slug, for the doors
// that read nothing else (its versions, a version, a diff; Deleted Pages):
// they see the page now (CanSee) and this response shows it (HiddenPage).
// Its past asks no more: for a page's name HistoryPlaceOf is PlaceOf's or
// narrower, and CanSeeInHistory asks no more than CanSee (a task's file,
// whose past is read apart, is never a page).
func (cn *Content) SeesPast(rq *Req, slug string) bool {
	return cn.CanSee(rq.User, slug) && !cn.HiddenPage(rq, slug)
}

// PageTaskRefs: the ids of the tasks a page refers to with [[task:…]],
// those user sees.
func (cn *Content) PageTaskRefs(user access.Asker, content string) map[string]bool {
	masked, _ := mdtext.MaskCode(content)
	var refs []string
	for _, m := range tasksyntax.TaskRefRE.FindAllStringSubmatch(masked, -1) {
		refs = append(refs, strings.ToLower(m[1]))
	}
	out := map[string]bool{}
	for _, t := range cn.ResolveTaskRefs(user, refs) {
		if t != nil {
			out[t.ID] = true
		}
	}
	return out
}

// PageMetaEntryOf: the meta entry (title, link targets, embeds, task refs)
// of the page slug, its stamp asked of the store (Stat), then as metaAt
// gives it. A page that isn't there, or whose
// stamp can't be read, has the slug's display name as its title and
// nothing else, and its cache entry goes: a cached entry is never served
// without a stamp it holds for.
func (cn *Content) PageMetaEntryOf(slug string) pagefiles.PageMetaEntry {
	pi, err := cn.PageStore().Stat(context.Background(), slug)
	if err != nil {
		cn.metaMu.Lock()
		delete(cn.MetaCache, slug)
		cn.metaMu.Unlock()
		return noPageMeta(slug)
	}
	return cn.metaAt(context.Background(), slug, pi.At)
}

// metaAt: the meta entry of the page slug, which the store stamped at
// (just now: its listing or Stat), from MetaCache while the entry is of
// that stamp, else read and kept with the stamp of the text read. A page
// that can't be read has its display name alone, kept nowhere.
func (cn *Content) metaAt(ctx context.Context, slug string, at storage.Stamp) pagefiles.PageMetaEntry {
	cn.metaMu.Lock()
	cached, ok := cn.MetaCache[slug]
	cn.metaMu.Unlock()
	if ok && cached.At == at {
		return cached
	}
	text, read, err := cn.PageStore().Read(ctx, slug)
	if err != nil {
		return noPageMeta(slug)
	}
	entry := pageMetaOf(slug, read, text)
	cn.metaMu.Lock()
	cn.MetaCache[slug] = entry
	cn.metaMu.Unlock()
	return entry
}

// noPageMeta: the meta entry of a page that can't be read: its slug's
// display name as its title.
func noPageMeta(slug string) pagefiles.PageMetaEntry {
	return pagefiles.PageMetaEntry{Title: mdtext.SlugDisplayName(slug), Targets: map[string]bool{}}
}

// pageMetaOf: the meta entry of the page slug whose text, stamped at, is
// text.
func pageMetaOf(slug string, at storage.Stamp, text string) pagefiles.PageMetaEntry {
	text = strings.ToValidUTF8(text, "�")
	// A clone: the title is a piece of the text, and would keep all of it in memory.
	return pagefiles.PageMetaEntry{At: at, Title: strings.Clone(mdtext.PageTitle(text, slug)),
		Targets: pagefiles.PageLinkTargets(text, slug), Embeds: pagefiles.PageTasksEmbeds(text),
		TaskRefs: tasksyntax.TaskRefRE.MatchString(text)}
}

// fillPageMeta: MetaCache filled for every page by one read of them all
// (the store's Texts), where it holds none yet (the first look at every
// page after a start), for a caller about to ask every page's entry: one
// walk in place of a stat and a read per page. Nothing is kept of a
// listing that failed as a whole (listed); an entry already there (asked
// meanwhile) is kept. The filled map becomes the cache (not copied: two
// maps of every page would be live at once), and the first fill that
// read pages starts freeOS, so its garbage doesn't set the heap the idle
// process keeps.
func (cn *Content) fillPageMeta(ctx context.Context) {
	cn.metaMu.Lock()
	empty := len(cn.MetaCache) == 0
	cn.metaMu.Unlock()
	if !empty {
		return
	}
	got := map[string]pagefiles.PageMetaEntry{}
	if cn.listed(cn.PageStore().Texts(ctx, storage.Whole(), func(pi storage.PageInfo, text string) bool {
		got[pi.Slug] = pageMetaOf(pi.Slug, pi.At, text)
		return true
	})) != nil {
		return
	}
	cn.metaMu.Lock()
	for slug, e := range cn.MetaCache {
		got[slug] = e
	}
	cn.MetaCache = got
	free := !cn.metaFreed && len(got) > 0
	cn.metaFreed = cn.metaFreed || free
	cn.metaMu.Unlock()
	if free { // not under metaMu: a GC never holds the cache's lock
		cn.freeOS()
	}
}

// prunePageMeta drops the cache's entries of pages that aren't among pages
// (every page, as just listed): without it each deleted or renamed page
// would stay for as long as Zonewiki runs. At most once a minute: it goes
// through every page.
func (cn *Content) prunePageMeta(pages []pagefiles.PageFile) {
	cn.metaMu.Lock()
	defer cn.metaMu.Unlock()
	if since := cn.Now().Sub(cn.metaPruned); since >= 0 && since < time.Minute { // not if the clock went back
		return
	}
	cn.metaPruned = cn.Now()
	there := make(map[string]bool, len(pages))
	for _, p := range pages {
		there[p.Slug] = true
	}
	for slug := range cn.MetaCache {
		if !there[slug] {
			delete(cn.MetaCache, slug)
		}
	}
}

// PageMeta: a page's title and outgoing link targets, cached by mtime.
func (cn *Content) PageMeta(p, slug string) (string, map[string]bool) {
	e := cn.PageMetaEntryOf(slug)
	return e.Title, e.Targets
}

// ListPages: the pages with an embed of the list the request's user names
// ref that the request may show, A–Z by title (the Backlinks of
// /tasks?list=).
func (rq *Req) ListPages(cn *Content, ref string) []pagefiles.PageRef {
	lists := rq.TaskLists(cn)
	list, ok := tasksyntax.ResolveList(ref, lists)
	var out []pagefiles.PageRef
	for _, p := range rq.metaPages(cn) {
		if !ok || cn.HiddenPage(rq, p.Slug) {
			continue
		}
		e := cn.metaAt(rq.context(), p.Slug, p.At)
		for _, l := range pagefiles.EmbedsLists(e.Embeds) {
			if shown, ok := cn.ListOnPage(l.Name, p.Slug, lists); ok && shown.Ref == list.Ref {
				out = append(out, pagefiles.PageRef{Slug: p.Slug, Title: e.Title})
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

// PinnedLists: the user's pinned lists (PinnedLists), once per request.
func (rq *Req) PinnedLists(cn *Content) []tasksyntax.ListInfo {
	if rq == nil {
		return cn.PinnedLists(access.Asker{}, cn.TaskLists(access.Asker{}))
	}
	if !rq.pinnedDone {
		rq.pinned, rq.pinnedDone = cn.PinnedLists(rq.User, rq.TaskLists(cn)), true
	}
	return rq.pinned
}

// KeptCounts: the counts of the place key for the request's user, counted
// by count when what was kept is no longer true.
func (rq *Req) KeptCounts(cn *Content, key string, count func() tasklogic.TaskCounts) tasklogic.TaskCounts {
	user := rq.Who()
	// The stamp before the count: a write between the two gives counts kept
	// under a stamp that is no longer the files', which are then counted anew.
	stamp, day, set := rq.tasksStamp(cn)+store.Itoa(int(cn.seenVersion(user.Name))), tasksyntax.IsoDay(cn.Today()), cn.Settings()
	cn.CountsKept.Lock()
	kept := cn.CountsKept.Of[user.Name]
	if kept == nil || kept.Stamp != stamp || kept.Day != day || kept.Set != set {
		kept = &tasklogic.UserCounts{Stamp: stamp, Day: day, Set: set, Counts: map[string]tasklogic.TaskCounts{}}
		cn.CountsKept.Of[user.Name] = kept
	}
	c, ok := kept.Counts[key]
	cn.CountsKept.Unlock()
	if ok {
		return c
	}
	c = count()
	cn.CountsKept.Lock()
	kept.Counts[key] = c
	cn.CountsKept.Unlock()
	return c
}

// tasksStamp: TaskFiles.Stamp of the request's user, looked up once a
// request.
func (rq *Req) tasksStamp(cn *Content) string {
	if rq == nil {
		return cn.TaskFiles.Stamp(access.Asker{})
	}
	if rq.stamp == "" {
		rq.stamp = cn.TaskFiles.Stamp(rq.User) + "."
	}
	return rq.stamp
}

// HasUpdates: the request's user has Updates to show (hasUpdates): not in
// sharing mode, where what others wrote to them isn't shown.
func (rq *Req) HasUpdates(cn *Content) bool {
	return cn.hasUpdates(rq.Who()) && !(rq != nil && rq.Sharing)
}

// ListHidden: in sharing mode a list that is not for sharing shows nowhere
// in the switcher.
func (rq *Req) ListHidden(l tasksyntax.ListInfo) bool { return rq != nil && rq.Sharing && l.NoShare }

// HasInbox: the user has an Inbox to show: who may write tasks (a viewer
// makes none), and not in sharing mode, where what is private isn't shown;
// a visitor none, an asker of no name the shared one.
func (rq *Req) HasInbox(cn *Content) bool {
	user := rq.Who()
	if user.Name == store.Visitor {
		return false
	}
	if cn.InboxOwner(user).Shared() {
		return true
	}
	return cn.MayWriteTasksAt(user, cn.OwnerPlace(cn.InboxOwner(user))) == nil && !(rq != nil && rq.Sharing)
}

// PlaceHref: where a view of the list switcher is, if the user sees it now
// ("" if not: a list deleted or no longer theirs to see, one left out in
// sharing mode, the Inbox where they have none).
func (rq *Req) PlaceHref(cn *Content, place string) string {
	switch place {
	case "mine":
		return tasklogic.MineHref
	case "all":
		return "/tasks"
	case tasksyntax.InboxRef:
		if rq.HasInbox(cn) {
			return tasksyntax.ListHref(tasksyntax.InboxRef)
		}
		return ""
	}
	if ref, ok := strings.CutPrefix(place, "list:"); ok {
		if l, ok := tasksyntax.ResolveList(ref, rq.TaskLists(cn)); ok && l.Ref == ref && !rq.ListHidden(l) {
			return tasksyntax.ListHref(l.Ref)
		}
	}
	return ""
}

// SignedIn: the request rq was made from comes with a session that holds,
// asked now (isSignedIn); false for a Req made without a request.
func (rq *Req) SignedIn() bool {
	if rq.Asked == nil {
		return false
	}
	return rq.Asked.SignedIn()
}

// metaPages: every page the request lists, each with its stamp
// (ListedStats: none where that failed as a whole, as PageFiles), for a
// caller about to ask their meta entries by those stamps (metaAt), so no
// page is asked again for its own; the cache filled first where it is
// empty (fillPageMeta).
func (rq *Req) metaPages(cn *Content) []pagefiles.PageStat {
	stats, err := rq.ListedStats(cn)
	if err != nil {
		return nil
	}
	cn.fillPageMeta(rq.context())
	return stats
}

// AllBacklinkCounts: how many pages link to each slug, of those the
// request may see (rq nil: all).
func (cn *Content) AllBacklinkCounts(rq *Req) map[string]int {
	counts := map[string]int{}
	for _, p := range rq.metaPages(cn) {
		if cn.HiddenPage(rq, p.Slug) {
			continue
		}
		for t := range cn.metaAt(rq.context(), p.Slug, p.At).Targets {
			if t != p.Slug {
				counts[t]++
			}
		}
	}
	return counts
}

// FindBacklinks: the pages with a link to slug, A–Z by title.
func (cn *Content) FindBacklinks(slug string) []pagefiles.PageRef {
	pages := cn.IterPages()
	var out []pagefiles.PageRef
	cn.fillPageMeta(context.Background())
	for _, p := range pages {
		if p.Slug == slug {
			continue
		}
		title, targets := cn.PageMeta(p.Path, p.Slug)
		if targets[slug] {
			out = append(out, pagefiles.PageRef{Slug: p.Slug, Title: title})
		}
	}
	cn.prunePageMeta(pages)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

// Backlinks: FindBacklinks among the pages the request lists, each
// page's entry by the stamp of that listing (metaPages, metaAt): no page
// asked again for its own. The error of a listing that failed as a whole
// (ListedStats), never "no page links here".
func (rq *Req) Backlinks(cn *Content, slug string) ([]pagefiles.PageRef, error) {
	stats, err := rq.ListedStats(cn)
	if err != nil {
		return nil, err
	}
	cn.fillPageMeta(rq.context())
	var out []pagefiles.PageRef
	listed := make([]pagefiles.PageFile, 0, len(stats))
	for _, p := range stats {
		listed = append(listed, p.PageFile)
		if p.Slug == slug {
			continue
		}
		if e := cn.metaAt(rq.context(), p.Slug, p.At); e.Targets[slug] {
			out = append(out, pagefiles.PageRef{Slug: p.Slug, Title: e.Title})
		}
	}
	cn.prunePageMeta(listed)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out, nil
}

// NoOnesFolder: what is said of slug, a page or a folder no one may write
// whoever asks, by its name alone (KeptNowhere): the name of spaces/
// itself, where nothing is kept. It tells nothing of whether
// anything lies there. ok false for any other slug, which is a user's or a
// group's folder to the refusal.
func (cn *Content) NoOnesFolder(slug string) (why said, ok bool) {
	if !cn.KeptNowhere(slug) {
		return why, false
	}
	return msgFolderSpacesItself.With(place.SpacesFolder()), true
}

// NotYoursFolder: what is said of a folder a page can't go to because its
// place isn't the user's: another user's folder, or a group's they aren't in
// (which says nothing of whether there is such a group); or what is no one's
// by its name alone, whoever asks (NoOnesFolder).
func (cn *Content) NotYoursFolder(slug string) said {
	if why, ok := cn.NoOnesFolder(slug); ok {
		return why
	}
	if place.InSpaceFolder(strings.ToLower(path.Clean(slug))) {
		return msgFolderGroupNotYours.With()
	}
	return msgFolderUserNotYours.With()
}

// listsKept: the text of a page that moves from slug to newSlug (or of a
// note appended to the page newSlug), so that it shows the lists it
// showed: where the space whose lists a plain name means changes
// (ListsHome), an embed's plain name ([[tasks: list=todo]]) that named a
// list of the space it leaves becomes that list's address as the space it
// enters writes it (ListRefOn: main/todo, dev/todo), where every reader of
// newSlug sees that space (Within). Elsewhere it stays plain: an address
// would name a space to readers outside it, or (private/) a list of each
// reader's own. A name that named no list, an address with its space
// (read alike in every space) and a link's (read where there is no page)
// stay, and so does code (tasksyntax.RewriteListRefs).
func (cn *Content) listsKept(text, slug, newSlug string) string {
	from, to := cn.ListsHome(slug), cn.ListsHome(newSlug)
	if from == to || !cn.Within(cn.PlaceOf(newSlug), cn.OwnerPlace(from)) {
		return text
	}
	reg := cn.TaskFiles.ReadLists(from)
	return tasksyntax.RewriteListRefs(text, from, func(ref string, _ access.Owner, link bool) string {
		a := tasksyntax.ParseListAddress(ref)
		if link || a.Space != "" || reg.Find(a.Name) == nil {
			return ref
		}
		return tasksyntax.ListRefOn(from, a.Name, to)
	})
}

// FolderChoices: pageFolders where the user may put a page (CanWrite: not
// a space they read alone), with the user's own places first and named:
// their private folder and the folders of their groups, then what is in
// them, then the wiki's folders, each A–Z. What is typed and saved is the
// path all the same.
func (cn *Content) FolderChoices(rq *Req) []pagefiles.FolderChoice {
	var own, wiki []pagefiles.FolderChoice
	for _, f := range cn.pageFolders(rq) {
		p := cn.PlaceOf(f + "/x")
		switch {
		case !cn.CanWrite(rq.Who(), f+"/x"):
		case f == p.Folder() && (cn.Own(p, rq.Who()) || p.ForMembers()):
			own = append(own, pagefiles.FolderChoice{Path: f, Label: cn.FolderLabel(p, f)})
		case p.Shared():
			wiki = append(wiki, pagefiles.FolderChoice{Path: f})
		case p.Folder() == "":
			// spaces/ itself: what is put there no one sees.
		default:
			own = append(own, pagefiles.FolderChoice{Path: f})
		}
	}
	return append(own, wiki...)
}

// pageFolders: the folders that hold pages, A–Z, for filing a note
// (hidden pages don't name theirs in sharing mode).
func (cn *Content) pageFolders(rq *Req) []string {
	set := map[string]bool{}
	for _, p := range cn.IterPages() {
		if cn.HiddenPage(rq, p.Slug) {
			continue
		}
		parts := strings.Split(p.Slug, "/")
		parts = parts[:len(parts)-1]
		for i := 1; i <= len(parts); i++ {
			set[strings.Join(parts[:i], "/")] = true
		}
	}
	// The folders of the user's groups are there before a page is.
	if rq != nil && !rq.Sharing {
		for _, p := range cn.SpacePlaces(rq.User) {
			set[p.Folder()] = true
		}
	}
	// spaces/ itself is no place for a page: what is put there no one sees.
	delete(set, place.SpacesFolder())
	return tasksyntax.SortedKeys(set)
}

// PageFromInput: the slug a page field names: a slug, /page/<slug> (an
// #anchor dropped) or the page's name.
func (cn *Content) PageFromInput(raw string) string {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "/page/")
	raw, _, _ = strings.Cut(raw, "#")
	raw = strings.Trim(raw, "/")
	if raw != "" && cn.PageNamed(raw) {
		there, err := cn.pageThere(context.Background(), raw)
		if err != nil {
			oplog.Logf("a page field's %q couldn't be looked up: %v", raw, err)
		}
		if there {
			return raw
		}
	}
	return mdtext.ToSlug(raw)
}

// FmtDate: the day of t in the wiki's timezone (Zone), as YYYY-MM-DD.
func (cn *Content) FmtDate(t time.Time) string { return t.In(cn.Zone()).Format("2006-01-02") }
