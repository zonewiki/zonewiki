// Watching pages (Watching pages in docs/spec/navigation.md): a user
// watches a page or a folder, and is told when someone else changes it: a
// count on the menu's button, the changes in Changes (Watched), and in the
// morning's mail (digest.go). What a user watches is theirs, kept beside
// the wiki in Zonewiki's folder as their looks at tasks are (taskseen.go),
// not in the pages: a watch makes no commit and changes no page.

package wiki

import (
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
)

// keep: the MarkReadUndo to note something in, made when there is none.
func keep(w *content.Watched, wk *Wiki) *content.MarkReadUndo {
	if w.Read == nil {
		w.Read = &content.MarkReadUndo{}
	}
	if w.Read.Mentions == nil {
		w.Read.Mentions = map[string]content.PageMention{}
	}
	if w.Read.Seen == nil {
		w.Read.Seen = map[string]content.SeenAt{}
	}
	w.Read.At = wk.Now().Unix()
	return w.Read
}

// hasNews: the page slug, whose last commit is c, has news for user: they
// watch it, see it, and someone else changed it since the watch began and
// since they last looked.
func hasNews(w content.Watched, wk *Wiki, user access.Asker, slug string, c history.LastCommit) bool {
	return w.Newer(user, slug, c.At, c.Sha, wk.CommitAuthor(c.Author), c.Email, c.Assistant) && wk.CanSee(user, slug)
}

// commitChangedBy: who made the commit c, as its reader name is told: the author,
// "your assistant" or "bob's assistant" for what an assistant wrote, with
// the connection it came through; "" where Zonewiki names no author.
func (wk *Wiki) commitChangedBy(c history.LastCommit, name string) string {
	by := wk.CommitAuthor(c.Author)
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
	}
	return by
}

// ShownWatched: a watched page with news, as Updates shows it: the page
// (its title, and Folder, the folder it is in with a "/" after it), who
// changed it since the user last looked (By: "bob", "bob and carol") and
// when the last time, how often (Changes), and what that did: the diff of
// all of it, or of the last change where one alone is known.
type ShownWatched struct {
	Slug, Title, Folder, By, Href, DiffHref string
	Changes                                 int
	At                                      time.Time
	wk                                      *Wiki // the wiki it is of, whose clock says how long ago (Ago)
}

// Ago: when it changed, as a row says it ("2 hours ago").
func (s ShownWatched) Ago() string { return s.wk.RelativeTime(s.At) }

// watchedShownMost: how many watched pages with news Updates lists (the
// rest is a number and the link to Changes); watchedLogMost: how far back
// a page's history is read for what happened since the user looked.
const (
	watchedShownMost = 30
	watchedLogMost   = 50
)

// WatchedShown: the watched pages with news for the request's user, the
// latest change first: at most watchedShownMost, and how many more.
func (wk *Wiki) WatchedShown(rq *content.Req) (out []ShownWatched, more int) {
	user := rq.Who()
	w := wk.WatchesOf(user.Name)
	for slug, c := range wk.WatchNews(rq) {
		out = append(out, ShownWatched{wk: wk, Slug: slug, By: wk.commitChangedBy(c, user.Name), Changes: 1, Href: mdtext.PathURL("page", slug),
			DiffHref: mdtext.PathURL("diff", slug) + "/" + mdtext.RunePrefix(c.Sha, 7), At: time.Unix(c.At, 0).In(wk.Zone())})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].Slug < out[j].Slug
	})
	if len(out) > watchedShownMost {
		out, more = out[:watchedShownMost], len(out)-watchedShownMost
	}
	for i := range out {
		s := &out[i]
		s.Title, s.Folder = wk.shownTitle(s.Slug)
		n, by, base := changesSince(w, wk, user, s.Slug)
		if n > 1 {
			s.Changes, s.By = n, by
			if base != "" {
				s.DiffHref += "?since=" + mdtext.RunePrefix(base, 7)
			}
		}
	}
	return out, more
}

// shownTitle: a page as a row of Updates names it: its title (its
// heading, else its name) and the folder it is in ("minutes/"; "" at the
// wiki's root), which tells two pages of one name apart.
func (wk *Wiki) shownTitle(slug string) (title, folder string) {
	title = mdtext.SlugDisplayName(slug)
	if text, ok := wk.pageTextNow(slug + ".md"); ok {
		title = mdtext.PageTitle(text, slug)
	}
	if i := strings.LastIndex(slug, "/"); i >= 0 {
		folder = slug[:i+1]
	}
	return title, folder
}

// changesSince: what happened on the watched page slug since user last
// looked, from its history (the latest watchedLogMost commits): how many
// changes others made, who ("bob", "bob and carol", "bob, carol and 2
// others"), and base, the commit before all of them (what the user saw:
// the diff from there is what changed since), "" when the history doesn't
// reach it or the page is as new as the news. A history git couldn't give
// tells none of it: the page's row says its last change, as it is known.
func changesSince(w content.Watched, wk *Wiki, user access.Asker, slug string) (n int, by, base string) {
	path := wk.SafePath(slug)
	if path == "" {
		return 0, "", ""
	}
	since, _ := w.Covers(slug)
	seen := w.Seen[slug]
	var names []string
	log, err := wk.GitLog(path, watchedLogMost)
	if err != nil {
		oplog.Logf("what changed on %s since its watcher looked: %v", slug, err)
	}
	for _, e := range log {
		if !wk.CanSeeInHistoryAt(user, e.Path, e.Sha) {
			break
		}
		// The commit seen, or one from before the watch (a log's time is
		// to the minute: a change within the watch's minute is told).
		at, err := time.ParseInLocation("2006-01-02 15:04", e.Time, wk.Zone())
		if (seen.Sha != "" && e.Sha == seen.Sha) || (err == nil && at.Unix()+59 < max(since, seen.At)) {
			base = e.Sha
			break
		}
		if content.OwnChange(user, e.Author, e.Email, e.Assistant) {
			continue
		}
		n++
		if name := wk.commitChangedBy(history.LastCommit{Author: e.Author, Email: e.Email, Assistant: e.Assistant}, user.Name); name != "" && !slices.Contains(names, name) {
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
func (wk *Wiki) WatchNews(rq *content.Req) map[string]history.LastCommit {
	if rq.Sharing {
		return nil
	}
	return wk.WatchNewsFor(rq.Who(), rq)
}

// WatchNewsFor: the watched pages with news for user (rq: the request
// that asks, nil for none: a tool, the morning's mail).
func (wk *Wiki) WatchNewsFor(user access.Asker, rq *content.Req) map[string]history.LastCommit {
	if !wk.MayWatch(user) {
		return nil
	}
	w := wk.WatchesOf(user.Name)
	if len(w.Watch) == 0 || !wk.Cfg.GitEnabled || !wk.LastCommitsNow(rq) {
		return nil
	}
	return newsIn(w, wk, user)
}

// FreshFor: a function saying whether a commit of Changes is news to user:
// it changed a watched page that has news for them, after what they saw of
// it. nil for who has no news.
func (wk *Wiki) FreshFor(user access.Asker, news map[string]history.LastCommit) func(history.LogEntry) bool {
	if len(news) == 0 {
		return nil
	}
	w := wk.WatchesOf(user.Name)
	return func(e history.LogEntry) bool {
		for _, f := range e.Files {
			slug, isPage := strings.CutSuffix(f, ".md")
			if _, has := news[slug]; isPage && has && w.Newer(user, slug, e.At, e.Sha, e.Author, e.Email, e.Assistant) {
				return true
			}
		}
		return false
	}
}

// newsIn: the pages with news for user among the pages' last commits as
// they are known (LastCommits).
func newsIn(w content.Watched, wk *Wiki, user access.Asker) map[string]history.LastCommit {
	out := map[string]history.LastCommit{}
	wk.LastCommits.RLock()
	defer wk.LastCommits.RUnlock()
	if w.Folders() {
		for name, c := range wk.LastCommits.Pages {
			if slug, isPage := strings.CutSuffix(name, ".md"); isPage && hasNews(w, wk, user, slug, c) {
				out[slug] = c
			}
		}
		return out
	}
	for slug := range w.Watch {
		if c, ok := wk.LastCommits.Pages[slug+".md"]; ok && hasNews(w, wk, user, slug, c) {
			out[slug] = c
		}
	}
	return out
}

// WatchCount: how many watched pages have news for the request's user,
// once a request.
func WatchCount(rq *content.Req, wk *Wiki) int {
	if rq.WatchNews == nil {
		n := len(wk.WatchNews(rq))
		rq.WatchNews = &n
	}
	return *rq.WatchNews
}

// SetWatch: user watches the page or folder key from now on, or no longer
// (on false). A page is seen as it is when its watch begins.
func (wk *Wiki) SetWatch(user access.Asker, key string, on bool) {
	var last history.LastCommit
	if on && wk.Cfg.GitEnabled && !strings.HasSuffix(key, "/") && wk.LastCommitsNow(nil) {
		wk.LastCommits.RLock()
		last = wk.LastCommits.Pages[key+".md"]
		wk.LastCommits.RUnlock()
	}
	wk.ChangeWatches(user.Name, func(w *content.Watched) bool {
		_, has := w.Watch[key]
		switch {
		case on && !has:
			w.Watch[key] = wk.Now().Unix()
			if _, covered := w.Seen[key]; !covered && last.Sha != "" {
				w.Seen[key] = content.SeenAt{At: last.At, Sha: last.Sha}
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
// page without news for them.
func (wk *Wiki) LookedAt(rq *content.Req, slug string) {
	wk.readMention(rq.Who().Name, slug) // and what named them there
	c, ok := wk.WatchNews(rq)[slug]
	if !ok {
		return
	}
	rq.WatchNews = nil
	wk.ChangeWatches(rq.Who().Name, func(w *content.Watched) bool {
		w.Seen[slug] = content.SeenAt{At: c.At, Sha: c.Sha}
		return true
	})
}

// LastCommitIs: the page slug's last commit is sha (a diff of it is a look
// at the page as it is).
func (wk *Wiki) LastCommitIs(slug, sha string) bool {
	wk.LastCommits.RLock()
	defer wk.LastCommits.RUnlock()
	c, ok := wk.LastCommits.Pages[slug+".md"]
	return ok && c.Sha != "" && strings.HasPrefix(c.Sha, sha) && len(sha) >= 7
}

// ReadWatched: the news of the watched pages slugs is read by the
// request's user, of all of them with none named (Mark read and Mark all
// read on Updates). What they had seen of each before is kept (MarkReadUndo),
// for UnreadWatched.
func (wk *Wiki) ReadWatched(rq *content.Req, slugs ...string) {
	news := wk.WatchNews(rq)
	if len(slugs) > 0 {
		only := map[string]history.LastCommit{}
		for _, slug := range slugs {
			if c, ok := news[slug]; ok {
				only[slug] = c
			}
		}
		news = only
	}
	if len(news) == 0 {
		return
	}
	rq.WatchNews = nil
	wk.ChangeWatches(rq.Who().Name, func(w *content.Watched) bool {
		back := keep(w, wk)
		for slug, c := range news {
			back.Seen[slug] = w.Seen[slug]
			w.Seen[slug] = content.SeenAt{At: c.At, Sha: c.Sha}
		}
		return true
	})
}

// UnreadWatched: the watched pages slugs that the request's user marked
// read without opening them have their news again: what they had seen of
// each before is put back.
func (wk *Wiki) UnreadWatched(rq *content.Req, slugs ...string) {
	rq.WatchNews = nil
	wk.ChangeWatches(rq.Who().Name, func(w *content.Watched) bool {
		if w.Read == nil {
			return false
		}
		changed := false
		for _, slug := range slugs {
			was, ok := w.Read.Seen[slug]
			if !ok {
				continue
			}
			if was == (content.SeenAt{}) {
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
// which is there) or its folder (one they may name: WatchesFolder). ""
// for neither.
func (wk *Wiki) WatchKey(user access.Asker, page, folder string) string {
	if page = strings.TrimSuffix(strings.TrimSpace(page), ".md"); page != "" {
		if path := wk.SafePath(page); path != "" && wk.CanSee(user, page) && pagefiles.Exists(path) {
			return page
		}
		return ""
	}
	if folder = pagefiles.CleanFolder(folder); wk.WatchesFolder(user, folder) {
		return content.FolderKey(folder)
	}
	return ""
}

// WatchedHref: Changes with only what the user watches.
const WatchedHref = "/changes?watched=1"

// WatchedItem: something the user watches, as Changes lists it: Key the
// watch, Label what it is called, Href where it is.
type WatchedItem struct {
	Key, Label, Href string
	Folder           bool
}

// WatchedItems: what user watches, A–Z, of what they see: a page they see,
// a folder they see pages in or below (SeesIn: spaces/ itself too,
// for who has a place there).
func (wk *Wiki) WatchedItems(user access.Asker) []WatchedItem {
	var items []WatchedItem
	for key := range wk.WatchesOf(user.Name).Watch {
		if folder, isFolder := strings.CutSuffix(key, "/"); isFolder {
			if wk.SeesIn(user, folder) {
				items = append(items, WatchedItem{Key: folder, Label: key, Href: "/changes?under=" + url.QueryEscape(folder), Folder: true})
			}
		} else if wk.CanSee(user, key) {
			items = append(items, WatchedItem{Key: key, Label: key, Href: mdtext.PathURL("page", key)})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Label < items[j].Label })
	return items
}
