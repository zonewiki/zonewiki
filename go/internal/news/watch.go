// Watching pages (Watching pages in docs/spec/navigation.md): a user
// watches a page or a folder, and is told when someone else changes it: a
// count on the menu's button, the changes in Changes (Watched), and in the
// morning's mail (digest.go). What a user watches is theirs, kept beside
// the wiki in Zonewiki's folder as their looks at tasks are (taskseen.go),
// not in the pages: a watch makes no commit and changes no page.

package news

import (
	"cmp"
	"errors"
	"maps"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
)

// keep: the MarkReadUndo to note something in, made when there is none.
func keep(w *shared.Watched, nw *News) *shared.MarkReadUndo {
	if w.Read == nil {
		w.Read = &shared.MarkReadUndo{}
	}
	if w.Read.Mentions == nil {
		w.Read.Mentions = map[string]shared.PageMention{}
	}
	if w.Read.Seen == nil {
		w.Read.Seen = map[string]shared.SeenAt{}
	}
	w.Read.At = nw.Now().Unix()
	return w.Read
}

// hasNews: the page slug, whose last commit is c, has news for user: they
// watch it, see it, and someone else changed it since the watch began and
// since they last looked.
func hasNews(w shared.Watched, nw *News, user access.Asker, slug string, c history.LastCommit) bool {
	return w.Newer(user, slug, c.At, c.Sha, nw.CommitAuthor(c.Author), c.Email, history.CommitMark{Assistant: c.Assistant, With: c.With}) && nw.CanSee(user, slug)
}

// commitChangedBy: who made the commit c, as its reader name is told: the author,
// "your assistant" or "bob's assistant" for what an assistant wrote, with
// the connection it came through, and its co-writers ("bob and carol",
// history.WrittenBy), all but the reader themselves; "" where Zonewiki
// names no one else.
func (nw *News) commitChangedBy(c history.LastCommit, name string) string {
	by := nw.CommitAuthor(c.Author)
	if m := (history.CommitMark{Assistant: c.Assistant}); m.ByAssistant() {
		if by == "" {
			by = "an assistant"
		} else if history.WrittenFor(name, by, c.Email) {
			by = "your assistant"
		} else {
			by += "'s assistant"
		}
		if m.Via() != "" {
			by += " (" + m.Via() + ")"
		}
	} else if history.WrittenFor(name, by, c.Email) {
		by = "" // the reader's own part is no news to them
	}
	var others []string
	for _, w := range c.With {
		if w != name {
			others = append(others, w)
		}
	}
	return history.WrittenBy(by, c.Author, others)
}

// ShownWatched: a watched page with news, as Updates shows it: the page
// (its title, and Folder, the folder it is in with a "/" after it), who
// changed it since the user last looked (By: "bob", "bob and carol") and
// when the last time, how often (Changes), and what that did: the diff of
// all of it, or of the last change where one alone is known. Sha: the last
// change itself. A guide has the same in its space's row (GuideShown).
// Open to the doors as a type they show.
//
//zone:door
type ShownWatched struct {
	Slug, Title, Folder, By, Href, DiffHref, Sha string
	Changes                                      int
	At                                           time.Time
	nw                                           *News // the wiki it is of, whose clock says how long ago (Ago)
}

// Ago: when it changed, as a row says it ("2 hours ago").
func (s ShownWatched) Ago() string { return s.nw.RelativeTime(s.At) }

// watchedShownMost: how many watched pages with news Updates lists (the
// rest is a number and the link to Changes); watchedLogMost: how far back
// a page's history is read for what happened since the user looked.
const (
	watchedShownMost = 30
	watchedLogMost   = 50
)

// shownChange: the page slug as a row, by its last change c, named as user
// is told who made it.
func (nw *News) shownChange(user access.Asker, slug string, c history.LastCommit) ShownWatched {
	return ShownWatched{nw: nw, Slug: slug, By: nw.commitChangedBy(c, user.Name), Changes: 1, Href: mdtext.PathURL("page", slug), Sha: c.Sha,
		DiffHref: mdtext.PathURL("diff", slug) + "/" + history.ShortID(c.Sha), At: time.Unix(c.At, 0).In(nw.Zone())}
}

// sinceLooked: the row tells all that changed since user, who watches w,
// last looked (changesSince), where that is more than its last change.
func (s *ShownWatched) sinceLooked(nw *News, w shared.Watched, user access.Asker) {
	if n, by, base := changesSince(w, nw, user, s.Slug); n > 1 {
		s.Changes, s.By = n, by
		if base != "" {
			s.DiffHref += "?since=" + history.ShortID(base)
		}
	}
}

// latestFirst: the order of Updates' rows of pages.
func latestFirst(a, b ShownWatched) int {
	return cmp.Or(b.At.Compare(a.At), strings.Compare(a.Slug, b.Slug))
}

// WatchedShown: the watched pages with news for the request's user, the
// latest change first: at most watchedShownMost, and how many more. Not a
// guide (GuideTold: GuideShown).
func (nw *News) WatchedShown(rq *shared.Req) (out []ShownWatched, more int) {
	user := rq.Who()
	w := nw.WatchesOf(user.Name)
	for slug, c := range nw.WatchNews(rq) {
		if !nw.GuideTold(slug) {
			out = append(out, nw.shownChange(user, slug, c))
		}
	}
	slices.SortFunc(out, latestFirst)
	if len(out) > watchedShownMost {
		out, more = out[:watchedShownMost], len(out)-watchedShownMost
	}
	for i := range out {
		s := &out[i]
		s.Title, s.Folder = nw.shownTitle(s.Slug)
		s.sinceLooked(nw, w, user)
	}
	return out, more
}

// shownTitle: a page as a row of Updates names it: its title (its
// heading, else its name) and the folder it is in ("minutes/"; "" at the
// wiki's root), which tells two pages of one name apart.
func (nw *News) shownTitle(slug string) (title, folder string) {
	title = mdtext.SlugDisplayName(slug)
	if text, ok := nw.pageTextNow(slug + ".md"); ok {
		title = mdtext.PageTitle(text, slug)
	}
	if i := strings.LastIndex(slug, "/"); i >= 0 {
		folder = slug[:i+1]
	}
	return title, folder
}

// changesSince: what happened on the watched page slug (of a guide,
// watched or not, whenever a watch of it began) since user last
// looked, from its history (the latest watchedLogMost commits): how many
// changes others made, who ("bob", "bob and carol", "bob, carol and 2
// others"), and base, the commit before all of them (what the user saw:
// the diff from there is what changed since), "" when the history doesn't
// reach it or the page is as new as the news. A history git couldn't give
// tells none of it: the page's row says its last change, as it is known.
func changesSince(w shared.Watched, nw *News, user access.Asker, slug string) (n int, by, base string) {
	path := nw.PagePathKey(slug) // the page's file, or its name's path on a store that keeps none
	if path == "" {
		return 0, "", ""
	}
	seen := w.Seen[slug]
	since, _ := w.Covers(slug)
	since = max(since, seen.At)
	if nw.GuideTold(slug) {
		since = 0 // to the commit seen, whatever the times (Unseen)
	}
	var names []string
	log, err := nw.GitLog(path, watchedLogMost)
	if err != nil {
		oplog.Logf("what changed on %s since its watcher looked: %v", slug, err)
	}
	for _, e := range log {
		if !nw.CanSeeInHistory(user, e.Path) {
			break
		}
		// The commit seen, or one from before it or the watch (Newer's times).
		if (seen.Sha != "" && string(e.Sha.ID) == seen.Sha) || e.At < since {
			base = string(e.Sha.ID)
			break
		}
		if shared.OwnChange(user, e.Author, e.Email, e.CommitMark) {
			continue
		}
		n++
		if name := nw.commitChangedBy(history.LastCommit{Author: e.Author, Email: e.Email, Assistant: e.Assistant, With: e.With}, user.Name); name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return n, joinNames(names), base
}

// joinNames: "bob", "bob and carol", "bob, carol and dan", "bob, carol and
// 2 others".
func joinNames(names []string) string {
	switch n := len(names); {
	case n == 0:
		return ""
	case n == 1:
		return names[0]
	case n <= 3:
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	default:
		return names[0] + ", " + names[1] + " and " + strconv.Itoa(n-2) + " others"
	}
}

// WatchNews: the watched pages with news for the request's user, by slug,
// A–Z, each with its last commit; none in sharing mode (as Updates), for
// who watches nothing, or while who changed the pages last isn't known
// (LastCommitsNow).
func (nw *News) WatchNews(rq *shared.Req) map[string]history.LastCommit {
	if rq.Sharing {
		return nil
	}
	return nw.WatchNewsFor(rq.Who(), rq)
}

// WatchNewsFor: the watched pages with news for user (rq: the request
// that asks, nil for none: a tool, the morning's mail).
func (nw *News) WatchNewsFor(user access.Asker, rq *shared.Req) map[string]history.LastCommit {
	if !nw.MayWatch(user) {
		return nil
	}
	w := nw.WatchesOf(user.Name)
	if len(w.Watch) == 0 || !nw.Cfg.Caps.History || !nw.LastCommitsNow(rq) {
		return nil
	}
	return newsIn(w, nw, user)
}

// FreshFor: a function saying whether a commit of Changes is news to user:
// it changed a watched page that has news for them, after what they saw of
// it. nil for who has no news.
func (nw *News) FreshFor(user access.Asker, news map[string]history.LastCommit) func(history.LogEntry) bool {
	if len(news) == 0 {
		return nil
	}
	w := nw.WatchesOf(user.Name)
	return func(e history.LogEntry) bool {
		for _, f := range e.Files {
			slug, isPage := strings.CutSuffix(f, ".md")
			if _, has := news[slug]; isPage && has && w.Newer(user, slug, e.At, string(e.Sha.ID), e.Author, e.Email, e.CommitMark) {
				return true
			}
		}
		return false
	}
}

// newsIn: the pages with news for user among the pages' last commits as
// they are known (LastCommits); of a place that couldn't be read, whose
// last commits may be old ones, none of a page that the store says is no
// longer there (one it can't say it of stays).
func newsIn(w shared.Watched, nw *News, user access.Asker) map[string]history.LastCommit {
	// Before the last commits: a look that ends in between has them new,
	// not the old ones with nothing unread any more.
	unread := nw.LastCommitsUnread()
	out := newsKnown(w, nw, user)
	nw.dropGone(out, unread)
	return out
}

// dropGone takes out of news the pages in the folders unread
// (LastCommitsUnread), whose last commits may be old ones, that the store
// says are no longer there; one it can't say it of stays. Of a page
// elsewhere no store is asked.
func (nw *News) dropGone(news map[string]history.LastCommit, unread []string) {
	maps.DeleteFunc(news, func(slug string, _ history.LastCommit) bool {
		if !slices.ContainsFunc(unread, func(place string) bool { return shared.InFolder(slug, place) }) {
			return false
		}
		there, err := nw.PageThere(nil, slug)
		return err == nil && !there
	})
}

// newsKnown: newsIn by the last commits alone, no store asked.
func newsKnown(w shared.Watched, nw *News, user access.Asker) map[string]history.LastCommit {
	out := map[string]history.LastCommit{}
	nw.LastCommits.RLock()
	defer nw.LastCommits.RUnlock()
	if w.Folders() {
		for name, c := range nw.LastCommits.Pages {
			if slug, isPage := strings.CutSuffix(name, ".md"); isPage && hasNews(w, nw, user, slug, c) {
				out[slug] = c
			}
		}
		return out
	}
	for slug := range w.Watch {
		if c, ok := nw.LastCommits.Pages[slug+".md"]; ok && hasNews(w, nw, user, slug, c) {
			out[slug] = c
		}
	}
	return out
}

// WatchCount: how many watched pages have news for the request's user,
// once a request: no guide (GuideCount).
func (nw *News) WatchCount(rq *shared.Req) int {
	if rq.WatchNews == nil {
		n := 0
		for slug := range nw.WatchNews(rq) {
			if !nw.GuideTold(slug) {
				n++
			}
		}
		rq.WatchNews = &n
	}
	return *rq.WatchNews
}

// watchUnreadSaid: the line for WatchUnread, on Updates and in the
// morning's mail: it names no space.
const watchUnreadSaid = "Some pages you watch couldn't be read just now. What changed on them shows once they can be."

// WatchUnread: the line for user where what changed on something they watch
// and see couldn't be read (LastCommitsUnread), so its news may be missing;
// "" where all could. It counts as nothing new, nothing of it is marked
// seen, and the news come once it can be read. Asked after the news
// themselves, which look again (WatchNewsFor); the mail and Updates ask
// before too, for a look that ends in between. Nothing of a watch of a
// guide itself, which has a line of its own (guidesUnread).
func (nw *News) WatchUnread(user access.Asker) string {
	if !nw.MayWatch(user) || !nw.Cfg.Caps.History {
		return ""
	}
	unread := nw.LastCommitsUnread()
	if len(unread) == 0 {
		return ""
	}
	for key := range nw.WatchesOf(user.Name).Watch {
		guide := !strings.HasSuffix(key, "/") && nw.GuideTold(key) // a folder may have a guide's name
		if !guide && slices.ContainsFunc(unread, func(place string) bool { return watchLacks(nw, user, key, place) }) {
			return watchUnreadSaid
		}
	}
	return ""
}

// watchLacks: the watch key covers pages in the folder unread that user
// sees: it lies in it, or is a folder above it, which tells only who sees
// unread itself (its PlaceIn, never a page made up in it).
func watchLacks(nw *News, user access.Asker, key, unread string) bool {
	folder, isFolder := strings.CutSuffix(key, "/")
	switch {
	case !isFolder:
		return shared.InFolder(key, unread) && nw.CanSee(user, key)
	case shared.InFolder(folder, unread):
		return nw.SeesIn(user, folder)
	}
	return unread != "" && shared.InFolder(unread, folder) && nw.Sees(nw.PlaceIn(unread), user)
}

// SetWatch: user watches the page or folder key from now on, or no longer
// (on false). A page is seen as it is when its watch begins, but a
// guide, whose news stays unread (guideNews). An error
// where it couldn't be kept (KeepWatches).
func (nw *News) SetWatch(user access.Asker, key string, on bool) error {
	var last history.LastCommit
	if on && nw.Cfg.Caps.History && !strings.HasSuffix(key, "/") && nw.LastCommitsNow(nil) {
		nw.LastCommits.RLock()
		last = nw.LastCommits.Pages[key+".md"]
		nw.LastCommits.RUnlock()
	}
	return nw.KeepWatches(user.Name, func(w *shared.Watched) bool {
		_, has := w.Watch[key]
		switch {
		case on && !has:
			w.Watch[key] = nw.Now().Unix()
			if _, covered := w.Seen[key]; !covered && last.Sha != "" && !nw.GuideTold(key) {
				w.Seen[key] = shared.SeenAt{At: last.At, Sha: last.Sha}
			}
		case !on && has:
			delete(w.Watch, key)
		default:
			return false
		}
		return true
	})
}

// LookedAt: the request's user looked at the page slug (its view, or the
// diff of its last change): its news is read. Nothing is written for a
// page without news for them. Of a guide, watched or not.
func (nw *News) LookedAt(rq *shared.Req, slug string) {
	nw.readMention(rq.Who().Name, slug) // and what named them there
	var news map[string]history.LastCommit
	if nw.GuideTold(slug) {
		news, _ = nw.guideNews(rq.Who(), rq)
	} else {
		news = nw.WatchNews(rq)
	}
	c, ok := news[slug]
	if !ok {
		return
	}
	rq.WatchNews, rq.GuideNews = nil, nil
	nw.ChangeWatches(rq.Who().Name, func(w *shared.Watched) bool {
		w.Seen[slug] = shared.SeenAt{At: c.At, Sha: c.Sha}
		return true
	})
}

// LastCommitIs: the page slug's last commit is sha (a diff of it is a look
// at the page as it is).
func (nw *News) LastCommitIs(slug, sha string) bool {
	nw.LastCommits.RLock()
	defer nw.LastCommits.RUnlock()
	c, ok := nw.LastCommits.Pages[slug+".md"]
	return ok && c.Sha != "" && strings.HasPrefix(c.Sha, sha) && len(sha) >= 7
}

// ReadWatched: the news of the watched pages slugs is read by the
// request's user (Mark read and Mark all read on Updates), of all of them
// with none named (POST /watch/read), but no guide,
// watched or not: ReadGuides reads those, by what was shown. What they had seen of each before is kept (MarkReadUndo),
// for UnreadWatched; sent twice, the first counts. An error where it couldn't be written (KeepWatches),
// where their watch file, so what is news to them, can't be read, or while
// who changed the pages last isn't known.
func (nw *News) ReadWatched(rq *shared.Req, slugs ...string) error {
	if nw.Cfg.Caps.History && !nw.LastCommitsNow(rq) {
		return changesNotKnown()
	}
	news := nw.WatchNews(rq)
	if len(slugs) > 0 {
		only := map[string]history.LastCommit{}
		for _, slug := range slugs {
			if c, ok := news[slug]; ok {
				only[slug] = c
			}
		}
		news = only
	}
	maps.DeleteFunc(news, func(slug string, _ history.LastCommit) bool { return nw.GuideTold(slug) })
	rq.WatchNews, rq.GuideNews = nil, nil
	return nw.KeepWatches(rq.Who().Name, func(w *shared.Watched) bool {
		maps.DeleteFunc(news, func(slug string, c history.LastCommit) bool { return w.Seen[slug].Sha == c.Sha })
		if len(news) == 0 {
			return false
		}
		back := keep(w, nw)
		for slug, c := range news {
			back.Seen[slug] = w.Seen[slug]
			w.Seen[slug] = shared.SeenAt{At: c.At, Sha: c.Sha}
		}
		return true
	})
}

// changesNotKnown: why nothing is marked read while the pages' last commits
// aren't known (LastCommitsNow): what is news isn't either.
func changesNotKnown() error {
	return pagefiles.NothingWritten("what changed isn't known yet", errors.New("try again in a moment"))
}

// UnreadWatched: the watched pages slugs, or guides, that the request's user marked
// read without opening them have their news again: what they had seen of
// each before is put back. An error as ReadWatched's.
func (nw *News) UnreadWatched(rq *shared.Req, slugs ...string) error {
	rq.WatchNews, rq.GuideNews = nil, nil
	return nw.KeepWatches(rq.Who().Name, func(w *shared.Watched) bool {
		if w.Read == nil {
			return false
		}
		changed := false
		for _, slug := range slugs {
			was, ok := w.Read.Seen[slug]
			if !ok {
				continue
			}
			if was == (shared.SeenAt{}) {
				delete(w.Seen, slug)
			} else {
				w.Seen[slug] = was
			}
			delete(w.Read.Seen, slug)
			changed = true
		}
		return changed
	})
}

// WatchKey: the watch a request names: its page (a page the user sees,
// NameFor's NameKept, which is there) or its folder (one they may name:
// WatchesFolder). "" for neither; the store isn't asked of a page in a
// place the user doesn't see.
func (nw *News) WatchKey(user access.Asker, page, folder string) string {
	if page = strings.TrimSuffix(strings.TrimSpace(page), ".md"); page != "" {
		if nw.NameFor(user, page) != access.NameKept {
			return ""
		}
		// One that can't be looked at is no page to watch (logged).
		there, err := nw.PageThere(nil, page)
		if err != nil {
			oplog.Logf("news: whether %s is there couldn't be told: %v", page, err)
		}
		if there {
			return page
		}
		return ""
	}
	if folder = pagefiles.CleanFolder(folder); nw.WatchesFolder(user, folder) {
		return shared.FolderKey(folder)
	}
	return ""
}

// UnwatchKey: the watch a request to watch no longer names: a key
// already in the user's own watch file, spelled as WatchKey spells it,
// whether or not they may name it today (taking it away only shrinks what
// they get, and the key is theirs: it tells nothing of a place); else
// WatchKey's. So a watch kept from before, of a folder no one's or a place
// they no longer see, can still be taken away. A connection given less
// than its user sees (Narrowed) is held to WatchKey: whether its user
// watches a place it wasn't given isn't its to learn.
func (nw *News) UnwatchKey(user access.Asker, page, folder string) string {
	if !user.Narrowed() {
		key := strings.TrimSuffix(strings.TrimSpace(page), ".md")
		if f := pagefiles.CleanFolder(folder); key == "" && f != "" {
			key = shared.FolderKey(f)
		}
		if _, held := nw.WatchesOf(user.Name).Watch[key]; key != "" && held {
			return key
		}
	}
	return nw.WatchKey(user, page, folder)
}

// WatchedHref: Changes with only what the user watches.
// Open to the doors as an address they link to.
//
//zone:door
const WatchedHref = "/changes?watched=1"

// WatchedItem: something the user watches, as Changes lists it: Key the
// watch, Label what it is called, Href where it is.
// Open to the doors as a type they show.
//
//zone:door
type WatchedItem struct {
	Key, Label, Href string
	Folder           bool
}

// WatchedItems: what user watches, A–Z, of what they see: a page they see,
// a folder they see pages in or below (SeesIn: spaces/ itself too,
// for who has a place there).
func (nw *News) WatchedItems(user access.Asker) []WatchedItem {
	var items []WatchedItem
	for key := range nw.WatchesOf(user.Name).Watch {
		if folder, isFolder := strings.CutSuffix(key, "/"); isFolder {
			if nw.SeesIn(user, folder) {
				items = append(items, WatchedItem{Key: folder, Label: key, Href: "/changes?under=" + url.QueryEscape(folder), Folder: true})
			}
		} else if nw.CanSee(user, key) {
			items = append(items, WatchedItem{Key: key, Label: key, Href: mdtext.PathURL("page", key)})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Label < items[j].Label })
	return items
}
