// The wiki's pages as files: slugs, listing (SafePath and the walk are
// pagepaths.go's), sharing mode, the link graph (link targets, backlinks,
// rewriting links on a rename), the task app's lists and home as pages
// declare them, url(); the request's listing is request.go's, its task
// lookups taskrequest.go's.

package content

import (
	"context"
	"errors"
	"path"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasksyntax"
)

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

// metaPages: every page the request lists, each with its stamp
// (ListedStats: none where that failed as a whole, as PageFiles), for a
// caller about to ask their meta entries by those stamps (metaAt), so no
// page is asked again for its own; the cache filled first where it is
// empty (fillPageMeta).
func (cn *Content) metaPages(rq *Req) []pagefiles.PageStat {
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
	for _, p := range cn.metaPages(rq) {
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
func (cn *Content) Backlinks(rq *Req, slug string) ([]pagefiles.PageRef, error) {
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
