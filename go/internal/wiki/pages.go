// The wiki's pages as files: slugs and paths, listing,
// sharing mode, the link graph (link targets, backlinks, rewriting links on
// a rename), the task app's lists and home as pages declare them, url(),
// and what a request (Req) looks up once: its pages, tasks and lists, the
// counts kept for its user, whether it has Updates and an Inbox.

package wiki

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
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
	User       Asker  // who is asking (userOf): its Name "" without users
	Sharing    bool   // sharing mode: what shows other pages around the page is hidden, pages not for sharing left out
	stamp      string // TaskFiles.Stamp of the user (tasksStamp)
	pinnedDone bool
	pinned     []ListInfo           // the pinned lists (PinnedLists), once
	Counts     *TaskCounts          // the Tasks links' counts, once (the web's taskCountsOnce)
	watchNews  *int                 // WatchCount, once
	files      []PageFile           // IterPages, once
	stats      []pagefiles.PageStat // the same with their mtimes, once
	tasksTimes string               // tasksMtimes, once (tasksKey)
	slugs      map[string]bool
	lists      map[string]ListInfo
	open       []*Task // OpenTasks, once
	openRead   bool
	recent     []*Task // recentClosed, once
	recentRead bool
	TasksPlace string // the view /tasks shows (tasksPage): where its Tasks links go
	// Asked: what the views ask of the request (RequestFacts); nil for a
	// Req made without one (a tool's, a test's).
	Asked *RequestFacts
}

// PageFiles: IterPages, once per request (rq nil: listed now).
func (rq *Req) PageFiles(wk *Wiki) []PageFile {
	if rq == nil {
		return wk.IterPages()
	}
	if rq.files == nil {
		rq.files = wk.IterPages()
		if rq.files == nil {
			rq.files = []PageFile{}
		}
	}
	return rq.files
}

// RecentClosed: the closed tasks of this month and the last that have news
// for the request's user (RecentUpdates), read once a request.
func (rq *Req) RecentClosed(wk *Wiki) []*Task {
	if rq == nil {
		return nil
	}
	if !rq.recentRead {
		rq.recent, rq.recentRead = wk.RecentUpdates(rq.User), true
	}
	return rq.recent
}

// OpenTasks: the open tasks the request's user sees, read once per request
// (rq nil: read now, shared ones only): the Tasks links' counts, the task
// places and a page's linked tasks all go by them, and reading them is
// reading and parsing the task files whole.
func (rq *Req) OpenTasks(wk *Wiki) []*Task {
	if rq == nil {
		return wk.TaskFiles.Open(Asker{})
	}
	if !rq.openRead {
		rq.open, rq.openRead = wk.TaskFiles.Open(rq.User), true
	}
	return rq.open
}

// PageStats: every page with its file's mtime, once per request (rq nil:
// now), so that a search's indexes look at each file once between them. A
// page whose file is gone meanwhile is left out.
func (rq *Req) PageStats(wk *Wiki) []pagefiles.PageStat {
	if rq != nil && rq.stats != nil {
		return rq.stats
	}
	files := rq.PageFiles(wk)
	out := make([]pagefiles.PageStat, 0, len(files))
	for _, p := range files {
		if st, err := os.Stat(p.Path); err == nil {
			out = append(out, pagefiles.PageStat{PageFile: p, Mtime: st.ModTime()})
		}
	}
	if rq != nil {
		rq.stats = out
	}
	return out
}

// SlugSet: every page's slug (SlugSet), once per request.
func (rq *Req) SlugSet(wk *Wiki) map[string]bool {
	if rq == nil {
		return wk.SlugSet()
	}
	if rq.slugs == nil {
		rq.slugs = map[string]bool{}
		for _, p := range rq.PageFiles(wk) {
			rq.slugs[p.Slug] = true
		}
	}
	return rq.slugs
}

// TaskLists: TaskLists for the user asking, once per request.
func (rq *Req) TaskLists(wk *Wiki) map[string]ListInfo {
	if rq == nil {
		return wk.TaskLists(Asker{})
	}
	if rq.lists == nil {
		rq.lists = wk.TaskLists(rq.User)
	}
	return rq.lists
}

// Who: the user asking, "" for none (rq nil: Zonewiki itself, which has no
// private tasks of its own).
func (rq *Req) Who() Asker {
	if rq == nil {
		return Asker{}
	}
	return rq.User
}

// IsProtected: the home page, a user's private home and a group's home, never renamed or deleted.
func (wk *Wiki) IsProtected(slug string) bool {
	return slug == "index" || wk.isPrivateHome(slug) || wk.isGroupHome(slug)
}

// SafePath is the page's file when it is inside the wiki and not in a
// folder IterPages skips (_assets, _tasks, .leaf, .git …: no pages there,
// so no route reads or writes a .md file there); "" otherwise.
//
// It is the file the slug names and no other, so that what a route opens
// is what PlaceOf judged (the slug, cleaned): nothing on the way to it is
// a symlink (a link would take a shared page's name to another user's
// page, or out of the wiki: a link is no page, as IterPages skips it), and
// the file system reads the name as it is written: no '\', which Windows
// takes for a folder's end, no name ending in '.' or ' ', which it drops,
// no ':' and none of its devices' names (pagefiles.PagePart), and no short 8.3 name or other case that it would find
// another folder by (the path resolved is the path asked for).
//
// Nor for a "~" anywhere but first in a user's folder in spaces/
// (UserMarkPlaced), where mdtext.ToSlug keeps it and nowhere else, and for
// a name with a control character or a backslash
// (mdtext.BadNameRune) or a double quote at its start: a line break in a
// name started a commit message's next line, where git reads trailers
// ("Assistant: Claude"), and git quotes such a name where it lists files
// (cleanPath hides it).
func (wk *Wiki) SafePath(slug string) string {
	if strings.HasPrefix(slug, "/") || strings.HasPrefix(slug, `"`) || strings.ContainsFunc(slug, mdtext.BadNameRune) {
		return ""
	}
	clean := path.Clean(slug)
	if !place.UserMarkPlaced(clean) {
		return ""
	}
	parts := strings.Split(clean, "/")
	for i, part := range parts {
		if part == ".." || !pagefiles.PagePart(part) || i < len(parts)-1 && (strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".")) {
			return ""
		}
	}
	target := filepath.Join(wk.wikiRoot(), filepath.FromSlash(clean+".md"))
	if pagefiles.ResolvePath(target) != target {
		return ""
	}
	// A link that leads nowhere resolves to itself: a write would go through it.
	if st, err := os.Lstat(target); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		return ""
	}
	return target
}

// wikiRoot: the wiki's folder, its symlinks followed (cfg.Data is so from
// the start, but a test may set another), which SafePath finds pages in;
// kept in wikiRoots.
func (wk *Wiki) wikiRoot() string {
	wk.wikiRoots.Lock()
	defer wk.wikiRoots.Unlock()
	if wk.wikiRoots.data != wk.Cfg.Data || wk.wikiRoots.root == "" {
		wk.wikiRoots.data, wk.wikiRoots.root = wk.Cfg.Data, pagefiles.ResolvePath(wk.Cfg.Data)
	}
	return wk.wikiRoots.root
}

// IterPages lists every page, skipping _* folders (assets, the tasks) and
// hidden ones (.zone, .git), which it doesn't walk into, and what SafePath
// opens no page by: a symlink (to a file or a folder; whoever reads the
// list reads its files), a name the file system wouldn't read as written,
// a "~" anywhere but first in a user's folder (UserMarkPlaced).
func (wk *Wiki) IterPages() []PageFile {
	wk.PageWalks.Add(1)
	var out []PageFile
	wk.walkPages("", func(p PageFile) bool { out = append(out, p); return true }, nil)
	return out
}

// walkPages: IterPages' walk, each page handed to page, which answers
// false to end it; and, when marked isn't nil, what it skips for a "~"
// alone (UserMarkPlaced) handed to marked, by its path as on disk: a
// page's file, or a folder's (with "/") that holds a page, nothing in it
// besides (StrayMarks). A folder under ("" none) keeps it to the pages in
// that folder and below, going into no other, the folders it is in judged
// as on the whole walk.
func (wk *Wiki) walkPages(under string, page func(PageFile) bool, marked func(rel string)) {
	root := wk.Cfg.Data
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			return pagefiles.WalkPagesFolder(p, rel, d.Name(), under, marked)
		}
		return pagefiles.WalkPagesFile(p, rel, d.Name(), under, page, marked)
	})
}

// pagesToRewrite: the pages a change rewrites wherever they are, for
// whoever makes it (links re-pointed for a rename, a folder's move or a
// note appended; a tag or a list renamed in embeds): IterPages, but for
// what lies in private/ or groups/ from before spaces/ (inFormerFolders),
// which no one sees: written and committed, it would be read in the
// history by its former place's people. The move into spaces/ itself
// (upgrade_spaces.go) reads IterPages.
func (wk *Wiki) pagesToRewrite() []PageFile {
	return slices.DeleteFunc(wk.IterPages(), func(p PageFile) bool { return wk.inFormerFolders(p.Slug) })
}

// SortedPages: every page of the wiki (IterPages), by slug, whoever may see
// it: what shows them to someone asks first (CanSee).
func (wk *Wiki) SortedPages() []PageFile { return pagefiles.SortPages(wk.IterPages()) }

// AllSlugs: every page's slug, sorted, whoever may see the page
// (SortedPages).
func (wk *Wiki) AllSlugs() []string {
	var out []string
	for _, p := range wk.SortedPages() {
		out = append(out, p.Slug)
	}
	return out
}

// SameNamePages: the pages rq's user sees (and sharing mode shows) whose
// last part is slug's, slug itself aside: what a link to the missing page
// slug may have meant ([[foo]] for journal/foo, [[old/foo]] for new/foo).
// Links are paths from the root and never resolve by a name alone, so this
// only helps to fix one (the editor's Did you mean). At most limit, by slug.
func (wk *Wiki) SameNamePages(rq *Req, slug string, limit int) []string {
	name := path.Base(slug)
	var out []string
	for _, p := range rq.PageFiles(wk) {
		if p.Slug != slug && path.Base(p.Slug) == name && !wk.HiddenPage(rq, p.Slug) {
			out = append(out, p.Slug)
		}
	}
	sort.Strings(out)
	return out[:min(limit, len(out))]
}

// SlugSet: every page's slug as a set, whoever may see the page: for whether
// a page is there, not for what to show.
func (wk *Wiki) SlugSet() map[string]bool {
	out := map[string]bool{}
	for _, p := range wk.IterPages() {
		out[p.Slug] = true
	}
	return out
}

// ListQuicknote: every note, newest first (in sharing mode without
// those not for sharing): the wiki's top level, or with users only the top
// of the user's private folder (InQuicknote).
func (wk *Wiki) ListQuicknote(rq *Req) []Quicknote {
	folders := []string{""}
	if own := wk.PrivateFolder(rq.User); own != "" {
		folders = []string{own}
	}
	var notes []Quicknote
	for _, folder := range folders {
		prefix := ""
		if folder != "" {
			prefix = folder + "/"
		}
		entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder)))
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".md") || e.Type()&fs.ModeSymlink != 0 {
				continue // a link is no note, as it is no page (SafePath)
			}
			slug := prefix + strings.TrimSuffix(name, ".md")
			m := place.QuicknoteRE.FindStringSubmatch(slug)
			if m == nil || !wk.InQuicknote(rq.User, slug) || wk.HiddenPage(rq, slug) {
				continue
			}
			ts, err := time.ParseInLocation("2006-01-02_15-04-05", m[1], wk.Zone())
			if err != nil {
				continue
			}
			title, _ := wk.PageMeta(filepath.Join(wk.Cfg.Data, filepath.FromSlash(slug)+".md"), slug)
			notes = append(notes, Quicknote{Slug: slug, Title: title, Date: ts.Format("2006-01-02 15:04"), ModTime: ts})
		}
	}
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].ModTime.After(notes[j].ModTime) })
	return notes
}

// IsNoshare: a page the noshare setting names: in a noshare folder, or with a
// noshare tag in its frontmatter.
func (wk *Wiki) IsNoshare(slug string) bool {
	s := wk.Settings()
	if wk.inNoshareFolder(slug) {
		return true
	}
	if len(s.NoshareTags) == 0 {
		return false
	}
	p := wk.SafePath(slug)
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	if err != nil {
		return false
	}
	wk.noshareMu.Lock()
	cached, ok := wk.noshareCache[slug]
	wk.noshareMu.Unlock()
	if ok && cached.Mtime.Equal(st.ModTime()) {
		return cached.Hidden
	}
	hidden := false
	if text, err := pagefiles.ReadText(p); err == nil {
		meta, _ := mdtext.ParseFrontmatter(text)
		for _, t := range meta.Tags {
			if s.NoshareTags[strings.ToLower(t)] {
				hidden = true
			}
		}
	}
	wk.noshareMu.Lock()
	wk.noshareCache[slug] = pagefiles.NoshareEntry{Mtime: st.ModTime(), Hidden: hidden}
	wk.noshareMu.Unlock()
	return hidden
}

// HiddenPage: a page to leave out of this response: one the user doesn't
// find (CanFind: a page of a space they aren't in, the wiki's guide to who
// isn't in the main space), or sharing mode is on and the page is not for
// sharing. A page they open by its name asks CanSee and sharing mode
// alone (refusePage), as the wiki's guide is every user's to read.
func (wk *Wiki) HiddenPage(rq *Req, slug string) bool {
	return rq != nil && (!wk.CanFind(rq.User, slug) || rq.Sharing && wk.IsNoshare(slug))
}

// inNoshareFolder: slug is in a folder not for sharing (IsNoshare, its
// folders alone).
func (wk *Wiki) inNoshareFolder(slug string) bool {
	low := strings.ToLower(slug)
	for _, f := range wk.Settings().NoshareFolder {
		if strings.HasPrefix(low, f) || low == f[:len(f)-1] {
			return true
		}
	}
	return false
}

// pastNoshare: in sharing mode, the past of slug, a page nobody sees now
// (deleted, or in private/ or groups/ from before spaces/), is left out:
// its folder is not for sharing, by its name or by the name it became in
// spaces/ (FormerPathNow), or the page lying now where it became is not
// (IsNoshare of that page: its own tags). Nothing of a file lying at slug
// itself is read.
func (wk *Wiki) pastNoshare(slug string) bool {
	if wk.inNoshareFolder(slug) {
		return true
	}
	now, ok := place.FormerPathNow(slug)
	return ok && wk.IsNoshare(now)
}

// SeesPast: how rq's user reads the past of the page slug, for the doors
// that read nothing else (its versions, a version, a diff; Deleted Pages):
// shown, as a page they see now (HiddenPage), or only in its past (past),
// where the history keeps it in a place of theirs but they don't see what
// lies there now (CanSeeInHistory: what git holds in private/ and groups/
// from before spaces/). A page seen only in its past is read as one that
// isn't there: nothing of a file at its path is read for it, its tags
// neither (in sharing mode only its folder hides it, as a deleted page's,
// and what it became: pastNoshare).
func (wk *Wiki) SeesPast(rq *Req, slug string) (shown, past bool) {
	if wk.CanSee(rq.User, slug) {
		return !wk.HiddenPage(rq, slug), false
	}
	if !wk.CanSeeInHistory(rq.User, slug) || rq.Sharing && wk.pastNoshare(slug) {
		return false, false
	}
	return true, true
}

// PageTaskRefs: the ids of the tasks a page refers to with [[task:…]],
// those user sees.
func (wk *Wiki) PageTaskRefs(user Asker, content string) map[string]bool {
	masked, _ := mdtext.MaskCode(content)
	var refs []string
	for _, m := range tasksyntax.TaskRefRE.FindAllStringSubmatch(masked, -1) {
		refs = append(refs, strings.ToLower(m[1]))
	}
	out := map[string]bool{}
	for _, t := range wk.ResolveTaskRefs(user, refs) {
		if t != nil {
			out[t.ID] = true
		}
	}
	return out
}

func (wk *Wiki) pageMetaEntryOf(p, slug string) pagefiles.PageMetaEntry {
	st, err := os.Stat(p)
	if err != nil {
		wk.metaMu.Lock()
		delete(wk.metaCache, slug)
		wk.metaMu.Unlock()
		return pagefiles.PageMetaEntry{Title: mdtext.SlugDisplayName(slug), Targets: map[string]bool{}}
	}
	wk.metaMu.Lock()
	cached, ok := wk.metaCache[slug]
	wk.metaMu.Unlock()
	if ok && cached.Mtime.Equal(st.ModTime()) {
		return cached
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return pagefiles.PageMetaEntry{Title: mdtext.SlugDisplayName(slug), Targets: map[string]bool{}}
	}
	content := pagefiles.Newlines(strings.ToValidUTF8(string(b), "�"))
	// A clone: the title is a piece of content, and would keep the whole file in memory.
	entry := pagefiles.PageMetaEntry{Mtime: st.ModTime(), Title: strings.Clone(mdtext.PageTitle(content, slug)),
		Targets: pagefiles.PageLinkTargets(content, slug), Embeds: pagefiles.PageTasksEmbeds(content),
		TaskRefs: tasksyntax.TaskRefRE.MatchString(content)}
	wk.metaMu.Lock()
	wk.metaCache[slug] = entry
	wk.metaMu.Unlock()
	return entry
}

// prunePageMeta drops the cache's entries of pages that aren't among pages
// (every page, as just listed): without it each deleted or renamed page
// would stay for as long as Zonewiki runs. At most once a minute: it goes
// through every page.
func (wk *Wiki) prunePageMeta(pages []PageFile) {
	wk.metaMu.Lock()
	defer wk.metaMu.Unlock()
	if since := wk.Now().Sub(wk.metaPruned); since >= 0 && since < time.Minute { // not if the clock went back
		return
	}
	wk.metaPruned = wk.Now()
	there := make(map[string]bool, len(pages))
	for _, p := range pages {
		there[p.Slug] = true
	}
	for slug := range wk.metaCache {
		if !there[slug] {
			delete(wk.metaCache, slug)
		}
	}
}

// PageMeta: a page's title and outgoing link targets, cached by mtime.
func (wk *Wiki) PageMeta(p, slug string) (string, map[string]bool) {
	e := wk.pageMetaEntryOf(p, slug)
	return e.Title, e.Targets
}

// ListPages: the pages with an embed of the list the request's user names
// ref that the request may show, A–Z by title (the Backlinks of
// /tasks?list=).
func (rq *Req) ListPages(wk *Wiki, ref string) []PageRef {
	lists := rq.TaskLists(wk)
	list, ok := tasksyntax.ResolveList(ref, lists)
	var out []PageRef
	for _, p := range rq.PageFiles(wk) {
		if !ok || wk.HiddenPage(rq, p.Slug) {
			continue
		}
		e := wk.pageMetaEntryOf(p.Path, p.Slug)
		for _, l := range pagefiles.EmbedsLists(e.Embeds) {
			if shown, ok := wk.ListOnPage(l.Name, p.Slug, lists); ok && shown.Ref == list.Ref {
				out = append(out, PageRef{Slug: p.Slug, Title: e.Title})
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

// PinnedLists: the user's pinned lists (PinnedLists), once per request.
func (rq *Req) PinnedLists(wk *Wiki) []ListInfo {
	if rq == nil {
		return wk.PinnedLists(Asker{}, wk.TaskLists(Asker{}))
	}
	if !rq.pinnedDone {
		rq.pinned, rq.pinnedDone = wk.PinnedLists(rq.User, rq.TaskLists(wk)), true
	}
	return rq.pinned
}

// KeptCounts: the counts of the place key for the request's user, counted
// by count when what was kept is no longer true.
func (rq *Req) KeptCounts(wk *Wiki, key string, count func() TaskCounts) TaskCounts {
	user := rq.Who()
	// The stamp before the count: a write between the two gives counts kept
	// under a stamp that is no longer the files', which are then counted anew.
	stamp, day, set := rq.tasksStamp(wk)+store.Itoa(int(wk.seenVersion(user.Name))), tasksyntax.IsoDay(wk.Today()), wk.Settings()
	wk.countsKept.Lock()
	kept := wk.countsKept.of[user.Name]
	if kept == nil || kept.Stamp != stamp || kept.Day != day || kept.Set != set {
		kept = &tasklogic.UserCounts{Stamp: stamp, Day: day, Set: set, Counts: map[string]TaskCounts{}}
		wk.countsKept.of[user.Name] = kept
	}
	c, ok := kept.Counts[key]
	wk.countsKept.Unlock()
	if ok {
		return c
	}
	c = count()
	wk.countsKept.Lock()
	kept.Counts[key] = c
	wk.countsKept.Unlock()
	return c
}

// tasksStamp: TaskFiles.Stamp of the request's user, looked up once a
// request.
func (rq *Req) tasksStamp(wk *Wiki) string {
	if rq == nil {
		return wk.TaskFiles.Stamp(Asker{})
	}
	if rq.stamp == "" {
		rq.stamp = wk.TaskFiles.Stamp(rq.User) + "."
	}
	return rq.stamp
}

// HasUpdates: the request's user has Updates to show (hasUpdates): not in
// sharing mode, where what others wrote to them isn't shown.
func (rq *Req) HasUpdates(wk *Wiki) bool {
	return wk.hasUpdates(rq.Who()) && !(rq != nil && rq.Sharing)
}

// ListHidden: in sharing mode a list that is not for sharing shows nowhere
// in the switcher.
func (rq *Req) ListHidden(l ListInfo) bool { return rq != nil && rq.Sharing && l.NoShare }

// HasInbox: the user has an Inbox to show: anyone without users; with users
// who may write tasks (a viewer makes none), and not in sharing mode, where
// what is private isn't shown.
func (rq *Req) HasInbox(wk *Wiki) bool {
	user := rq.Who()
	if user.Name == store.Visitor {
		return false
	}
	if wk.InboxOwner(user).Shared() {
		return true
	}
	return wk.MayWriteTasksAt(user, wk.OwnerPlace(wk.InboxOwner(user))) == nil && !(rq != nil && rq.Sharing)
}

// PlaceHref: where a view of the list switcher is, if the user sees it now
// ("" if not: a list deleted or no longer theirs to see, one left out in
// sharing mode, the Inbox where they have none).
func (rq *Req) PlaceHref(wk *Wiki, place string) string {
	switch place {
	case "mine":
		return tasklogic.MineHref
	case "all":
		return "/tasks"
	case tasksyntax.InboxRef:
		if rq.HasInbox(wk) {
			return tasksyntax.ListHref(tasksyntax.InboxRef)
		}
		return ""
	}
	if ref, ok := strings.CutPrefix(place, "list:"); ok {
		if l, ok := tasksyntax.ResolveList(ref, rq.TaskLists(wk)); ok && l.Ref == ref && !rq.ListHidden(l) {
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

// AllBacklinkCounts: how many pages link to each slug, of those the
// request may see (rq nil: all).
func (wk *Wiki) AllBacklinkCounts(rq *Req) map[string]int {
	counts := map[string]int{}
	for _, p := range rq.PageFiles(wk) {
		if wk.HiddenPage(rq, p.Slug) {
			continue
		}
		_, targets := wk.PageMeta(p.Path, p.Slug)
		for t := range targets {
			if t != p.Slug {
				counts[t]++
			}
		}
	}
	return counts
}

// FindBacklinks: the pages with a link to slug, A–Z by title.
func (wk *Wiki) FindBacklinks(slug string) []PageRef { return wk.FindBacklinksIn(wk.IterPages(), slug) }

// FindBacklinksIn: FindBacklinks among pages.
func (wk *Wiki) FindBacklinksIn(pages []PageFile, slug string) []PageRef {
	var out []PageRef
	for _, p := range pages {
		if p.Slug == slug {
			continue
		}
		title, targets := wk.PageMeta(p.Path, p.Slug)
		if targets[slug] {
			out = append(out, PageRef{Slug: p.Slug, Title: title})
		}
	}
	wk.prunePageMeta(pages)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

// NoOnesFolder: what is said of slug, a page or a folder no one may write
// whoever asks, by its name alone (keptNowhere): the name of spaces/
// itself, or private/ or groups/ at the top, where with users nothing is
// kept. It tells nothing of whether anything lies there. ok false for any
// other slug, which is a user's or a group's folder to the refusal.
func (wk *Wiki) NoOnesFolder(slug string) (why said, ok bool) {
	folder, spaces, ok := wk.keptNowhere(slug)
	switch {
	case !ok:
		return why, false
	case spaces:
		return msgFolderSpacesItself.With(folder), true
	}
	return msgFolderClosed.With(folder), true
}

// NotYoursFolder: what is said of a folder a page can't go to because its
// place isn't the user's: another user's folder, or a group's they aren't in
// (which says nothing of whether there is such a group); or what is no one's
// by its name alone, whoever asks (NoOnesFolder).
func (wk *Wiki) NotYoursFolder(slug string) said {
	if why, ok := wk.NoOnesFolder(slug); ok {
		return why
	}
	if place.InSpaceFolder(strings.ToLower(path.Clean(slug))) && wk.Settings().Users != nil {
		return msgFolderGroupNotYours.With()
	}
	return msgFolderUserNotYours.With()
}

// moveWithLinks moves the files of pairs (from, to), the pages of moves
// (old → new slug; paths: new slug → its file), points the links to them
// at the new slugs (pages and tasks) and re-bases the moved pages' own
// links, every page it writes asked at once (writeFiles), and takes along
// copies of the uploads the moved pages show (planUploads, shareUploads:
// written first, each moved page's links at its copies; taken: the copies,
// for the move's commit): err, a refusal (the uploads that can't go along
// among them) or a move or a copy that failed, moves and writes nothing,
// the copies made taken away again. Only
// the pages and tasks of the places whose readers all see where the
// moved pages are now are rewritten, and the mover's own personal space (linksInto): who
// reads anywhere else learns nothing of where they went. Others' drafts
// are committed first only in the files it writes, the moved pages and
// those whose links it re-points (othersFirst, writtenBy): a draft
// elsewhere in such a place isn't the move's to commit. A guide the mover
// doesn't write keeps its links (guideRefused). changed: the files whose
// links changed, which the caller commits apart, those the mover writes
// in their commit and the rest in Zonewiki's (repointedApart,
// commitRepointed); linkErr: what failed of those (linkErrors), as a file
// that can't be read or written doesn't stop the others. first is done
// once the write may be made, before anything moves (fileWrites.first).
func (wk *Wiki) moveWithLinks(user Asker, pairs [][2]string, moves, paths map[string]string, first func() error) (changed, taken []string, linkErr, err error) {
	plan, err := wk.planUploads(moves)
	if err != nil {
		return nil, nil, nil, err // the uploads the pages show can't go along: nothing is written
	}
	into := wk.linksInto(user, moves)
	var written []string
	for _, pr := range pairs {
		written = append(written, pr[0])
	}
	// Each page's links re-based from where it moves to, read before
	// anything moves, at the path it will be at.
	var files []pagefiles.FileWrite
	var errs []error
	for _, p := range wk.pagesToRewrite() {
		f, ok, err := wk.movedText(user, p, moves, paths, into, plan)
		switch {
		case err != nil:
			errs = append(errs, err)
		case ok:
			files = append(files, f)
			if f.Path == p.Path {
				written = append(written, f.Path)
			}
		}
	}
	rewrite := func(owner Owner, text string) string {
		readers := wk.TaskReaders(owner)
		if !into(readers) {
			return text
		}
		for _, o := range tasksyntax.SortedKeys(moves) {
			text = wk.rewriteLinksSeenBy(wk.settingsOf(user), text, o, moves[o], "", "", readers)
		}
		return text
	}
	written = append(written, wk.taskFilesRewritten(rewrite)...)
	first = wk.othersFirst(user, first, wk.writtenBy(written))
	// The moved pages that must be written come first: one that fails then
	// stops the rest before any other page is written (writeFiles).
	slices.SortStableFunc(files, func(a, b pagefiles.FileWrite) int { return pagefiles.CmpBool(!a.MayFail, !b.MayFail) })
	// No upload is written from here till the copies are in place (the
	// uploads' lock, after the task files' one, before CommitMu), so none
	// takes a copy's name meanwhile: one that came since the plan refuses
	// the move (shareUploads).
	wk.uploadMu.Lock()
	staged, err := shareUploads(plan)
	if err != nil {
		wk.uploadMu.Unlock()
		return nil, nil, nil, err
	}
	changed, failed, err := wk.writeFiles(user, fileWrites{moves: pairs, files: files, first: first, whole: true})
	if err != nil {
		staged.drop() // nothing moved: what was made for the copies goes too
		wk.uploadMu.Unlock()
		return nil, nil, nil, pagefiles.MovedPageFailed(err, files, paths)
	}
	taken = staged.place()
	wk.uploadMu.Unlock()
	tasks, err := wk.RenamePageRefs(rewrite)
	for _, t := range tasks {
		if !slices.Contains(changed, t) {
			changed = append(changed, t)
		}
	}
	return changed, taken, wk.linkErrors(user, append(errs, failed, err)), nil
}

// movedText: what a move (moveWithLinks) writes of the page p: its links
// to the pages moved re-based, where every reader of where it is now sees
// where they went (into; a guide the mover doesn't write keeps its own),
// and for a page that moves, its lists kept (listsKept) and its links to
// the uploads it takes along pointing at their copies (plan, takenText): a
// write that must not fail then, or the page would show lists or files of
// the space it left. ok false: it stays as it is.
func (wk *Wiki) movedText(user Asker, p PageFile, moves, paths map[string]string, into func(Place) bool, plan uploadPlan) (pagefiles.FileWrite, bool, error) {
	newSlug, path := p.Slug, p.Path
	n, moving := moves[p.Slug]
	if moving {
		newSlug, path = n, paths[n]
	}
	rebase := into(wk.PlaceOf(newSlug)) && (moving || !wk.guideRefused(user, p.Slug))
	if !rebase && !moving {
		return pagefiles.FileWrite{}, false, nil
	}
	content, err := pagefiles.ReadText(p.Path)
	if err != nil {
		return pagefiles.FileWrite{}, false, &pagefiles.FileErr{Path: p.Path, Err: err}
	}
	text := content
	if rebase {
		text = wk.rebaseLinks(wk.settingsOf(user), content, p.Slug, newSlug, moves)
	}
	f := pagefiles.FileWrite{Path: path, MayFail: true}
	if moving {
		if t := takenText(plan, p.Slug, wk.PlaceOf(newSlug), wk.listsKept(text, p.Slug, newSlug)); t != text {
			text, f.MayFail = t, false
		}
	}
	f.Text = &text
	return f, text != content, nil
}

// listsKept: the text of a page that moves from slug to newSlug (or of a
// note appended to the page newSlug), so that it shows the lists it
// showed: where the space whose lists a plain name means changes
// (listsHome), an embed's plain name ([[tasks: list=todo]]) that named a
// list of the space it leaves becomes that list's address as the space it
// enters writes it (ListRefOn: main/todo, dev/todo), where every reader of
// newSlug sees that space (Within). Elsewhere it stays plain: an address
// would name a space to readers outside it, or (private/) a list of each
// reader's own. A name that named no list, an address with its space
// (read alike in every space) and a link's (read where there is no page)
// stay, and so does code (tasksyntax.RewriteListRefs).
func (wk *Wiki) listsKept(text, slug, newSlug string) string {
	from, to := wk.listsHome(slug), wk.listsHome(newSlug)
	if from == to || !wk.Within(wk.PlaceOf(newSlug), wk.OwnerPlace(from)) {
		return text
	}
	reg := wk.TaskFiles.ReadLists(from)
	return tasksyntax.RewriteListRefs(text, from, func(ref string, _ Owner, link bool) string {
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
func (wk *Wiki) FolderChoices(rq *Req) []FolderChoice {
	var own, wiki []FolderChoice
	for _, f := range wk.pageFolders(rq) {
		p := wk.PlaceOf(f + "/x")
		switch {
		case !wk.CanWrite(rq.Who(), f+"/x"):
		case f == p.Folder() && (wk.Own(p, rq.Who()) || p.ForMembers()):
			own = append(own, FolderChoice{Path: f, Label: wk.folderLabel(p, f)})
		case p.Shared():
			wiki = append(wiki, FolderChoice{Path: f})
		case p.Folder() == "":
			// spaces/ itself, or private/ or groups/: what is put there no one sees.
		default:
			own = append(own, FolderChoice{Path: f})
		}
	}
	return append(own, wiki...)
}

// pageFolders: the folders that hold pages, A–Z, for filing a note
// (hidden pages don't name theirs in sharing mode).
func (wk *Wiki) pageFolders(rq *Req) []string {
	set := map[string]bool{}
	for _, p := range wk.IterPages() {
		if wk.HiddenPage(rq, p.Slug) {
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
		for _, p := range wk.SpacePlaces(rq.User) {
			set[p.Folder()] = true
		}
	}
	// spaces/ itself is no place for a page: what is put there no one sees.
	if wk.Settings().Users != nil {
		delete(set, place.SpacesFolder())
	}
	return tasksyntax.SortedKeys(set)
}

// PageFromInput: the slug a page field names: a slug, /page/<slug> (an
// #anchor dropped) or the page's name.
func (wk *Wiki) PageFromInput(raw string) string {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "/page/")
	raw, _, _ = strings.Cut(raw, "#")
	raw = strings.Trim(raw, "/")
	if raw != "" {
		if p := wk.SafePath(raw); p != "" && pagefiles.Exists(p) {
			return raw
		}
	}
	return mdtext.ToSlug(raw)
}

// FmtDate: the day of t in the wiki's timezone (Zone), as YYYY-MM-DD.
func (wk *Wiki) FmtDate(t time.Time) string { return t.In(wk.Zone()).Format("2006-01-02") }
