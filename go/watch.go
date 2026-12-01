// Watching pages (Watching pages in docs/spec/navigation.md): a user
// watches a page or a folder, and is told when someone else changes it: a
// count on the menu's button, the changes in Changes (Watched), and in the
// morning's mail (digest.go). What a user watches is theirs, kept beside
// the wiki in Zonewiki's folder as their looks at tasks are (taskseen.go),
// not in the pages: a watch makes no commit and changes no page.
package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
)

// watched: what a user watches and what they have seen of it, their file
// .zone/watch/<user>.json. Watch: a page by its slug, a folder by its path
// with a "/" after it (every page in it, those made later too), each with
// when the watch began (unix seconds): what was there before is no news.
// Seen: of a watched page, the commit that was its last when the user last
// looked at it (or began to watch it).
type watched struct {
	Watch map[string]int64  `json:"watch"`
	Seen  map[string]seenAt `json:"seen,omitempty"`
	// Mail: the kinds of mail the user turned on (mailKinds in notify.go),
	// on Settings, Notifications. Kept here, with what they watch: theirs
	// alone, no commit, and a viewer's as anyone's.
	Mail []string `json:"mail,omitempty"`
	// Mentions: the pages that name the user since they last opened them
	// (mentions.go), by slug.
	Mentions map[string]pageMention `json:"mentions,omitempty"`
	// Read: what the user marked read on Updates without opening it, for
	// Mark unread and Undo there (readBack).
	Read *readBack `json:"read,omitempty"`
	// Lists: the task lists the user follows (listfollow.go), by
	// listFollowKey, each with the minute they began (as a history entry
	// has it, "2006-01-02T15:04"): what was
	// there before is no news. Unfollowed: the tasks in a list they follow
	// that they no longer follow, by id.
	Lists      map[string]string `json:"lists,omitempty"`
	Unfollowed []string          `json:"unfollowed,omitempty"`
}

// readBack: what Mark read on Updates took, so that it can be put back:
// the mentions as they were, and of a watched page what the user had seen
// of it before (the zero seenAt for nothing). Kept for readBackKept after
// the last of them, At.
type readBack struct {
	At       int64                  `json:"at"`
	Mentions map[string]pageMention `json:"mentions,omitempty"`
	Seen     map[string]seenAt      `json:"seen,omitempty"`
}

// readBackKept: how long what was marked read can be marked unread again.
const readBackKept = 24 * time.Hour

// keep: the readBack to note something in, made when there is none.
func (w *watched) keep(wk *Wiki) *readBack {
	if w.Read == nil {
		w.Read = &readBack{}
	}
	if w.Read.Mentions == nil {
		w.Read.Mentions = map[string]pageMention{}
	}
	if w.Read.Seen == nil {
		w.Read.Seen = map[string]seenAt{}
	}
	w.Read.At = wk.now().Unix()
	return w.Read
}

// seenAt: a commit a user has seen a page up to: its time (unix seconds)
// and which it was, since the history's times are whole seconds and a page
// can be changed twice in one.
type seenAt struct {
	At  int64  `json:"at"`
	Sha string `json:"sha,omitempty"`
}

// after: a commit made at that time is after the one seen, and not it.
func (s seenAt) after(at int64, sha string) bool {
	return at >= s.At && (s.Sha == "" && at > s.At || s.Sha != "" && sha != s.Sha)
}

func (wk *Wiki) watchDir() string { return wk.statePath("watch") }

// watchPath: user's file, "" for a name that is no file's.
func (wk *Wiki) watchPath(user string) string {
	if user == "" || user != filepath.Base(user) || strings.HasPrefix(user, ".") {
		return ""
	}
	return filepath.Join(wk.watchDir(), user+".json")
}

// loadWatches reads every user's file, once for a wiki's folder
// (watchStore locked). A file that can't be read is no watches.
func (wk *Wiki) loadWatches() {
	dir := wk.watchDir()
	if wk.watchStore.by != nil && wk.watchStore.dir == dir {
		return
	}
	wk.watchStore.dir, wk.watchStore.by, wk.watchStore.follows = dir, map[string]*watched{}, nil
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		user, isJSON := strings.CutSuffix(e.Name(), ".json")
		if e.IsDir() || !isJSON {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		w := &watched{}
		if json.Unmarshal(raw, w) == nil && !w.empty() {
			wk.watchStore.by[user] = w
		}
	}
}

// empty: the file holds nothing: no watch, no mail turned on, no mention.
func (w watched) empty() bool {
	return len(w.Watch) == 0 && len(w.Mail) == 0 && len(w.Mentions) == 0 && w.Read == nil && len(w.Lists) == 0 && len(w.Unfollowed) == 0
}

func (w watched) clone() watched {
	out := watched{Watch: make(map[string]int64, len(w.Watch)), Seen: make(map[string]seenAt, len(w.Seen)), Mail: slices.Clone(w.Mail),
		Mentions: maps.Clone(w.Mentions), Lists: maps.Clone(w.Lists), Unfollowed: slices.Clone(w.Unfollowed)}
	for k, v := range w.Watch {
		out.Watch[k] = v
	}
	for k, v := range w.Seen {
		out.Seen[k] = v
	}
	if w.Read != nil {
		out.Read = &readBack{At: w.Read.At, Mentions: maps.Clone(w.Read.Mentions), Seen: maps.Clone(w.Read.Seen)}
	}
	return out
}

// watchesOf: what user watches (a copy); nothing for one who watches
// nothing.
func (wk *Wiki) watchesOf(user string) watched {
	wk.watchStore.Lock()
	defer wk.watchStore.Unlock()
	wk.loadWatches()
	if w := wk.watchStore.by[user]; w != nil {
		return w.clone()
	}
	return watched{}
}

// watchers: the users who watch something, A–Z.
func (wk *Wiki) watchers() []string {
	wk.watchStore.Lock()
	defer wk.watchStore.Unlock()
	wk.loadWatches()
	names := make([]string, 0, len(wk.watchStore.by))
	for name := range wk.watchStore.by {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// changeWatches changes user's watches under the store's lock and writes
// their file (none for one who watches nothing any more, has no mail
// turned on and no mention unread). change says
// whether it changed anything.
func (wk *Wiki) changeWatches(user string, change func(w *watched) bool) {
	path := wk.watchPath(user)
	if path == "" {
		return
	}
	wk.watchStore.Lock()
	defer wk.watchStore.Unlock()
	wk.loadWatches()
	w := wk.watchStore.by[user]
	if w == nil {
		w = &watched{Watch: map[string]int64{}}
	}
	if w.Watch == nil { // a file with a mail turned on or a mention alone
		w.Watch = map[string]int64{}
	}
	if w.Seen == nil {
		w.Seen = map[string]seenAt{}
	}
	if !change(w) {
		return
	}
	// What was marked read long ago, or is all put back, is kept no longer.
	if r := w.Read; r != nil && (len(r.Mentions)+len(r.Seen) == 0 || wk.now().Unix()-r.At > int64(readBackKept/time.Second)) {
		w.Read = nil
	}
	for slug := range w.Seen { // a look at what is no longer watched says nothing
		if _, ok := w.covers(slug); !ok {
			delete(w.Seen, slug)
		}
	}
	wk.watchStore.follows = nil
	var err error
	if w.empty() {
		delete(wk.watchStore.by, user)
		if err = os.Remove(path); os.IsNotExist(err) {
			err = nil
		}
	} else {
		wk.watchStore.by[user] = w
		var text []byte
		if text, err = json.MarshalIndent(w, "", "  "); err == nil {
			err = atomicfile.WriteOwnerOnly(path, string(text)+"\n")
		}
	}
	if err != nil {
		logf("watching: what %s watches could not be written: %v", user, err)
	}
}

// folderKey: a folder as a watch names it.
func folderKey(folder string) string { return folder + "/" }

// covers: the page slug is watched, by itself or by a folder it is in,
// and since when (the earliest of them).
func (w watched) covers(slug string) (since int64, ok bool) {
	take := func(at int64) {
		if !ok || at < since {
			since, ok = at, true
		}
	}
	if at, found := w.Watch[slug]; found {
		take(at)
	}
	for i := 0; i < len(slug); i++ {
		if slug[i] == '/' {
			if at, found := w.Watch[slug[:i+1]]; found {
				take(at)
			}
		}
	}
	return since, ok
}

// folderOf: the watched folder the page slug is in (the nearest), "" for
// none.
func (w watched) folderOf(slug string) string {
	for i := len(slug) - 1; i > 0; i-- {
		if slug[i] == '/' {
			if _, ok := w.Watch[slug[:i+1]]; ok {
				return slug[:i]
			}
		}
	}
	return ""
}

// folders: w watches a folder (then every page is asked, not only those
// named).
func (w watched) folders() bool {
	for key := range w.Watch {
		if strings.HasSuffix(key, "/") {
			return true
		}
	}
	return false
}

// pathspecs: what w watches as git names it (a page's file, a folder with
// its "/"), A–Z; with under only what is in that folder, and of a watched
// folder around it the folder under.
func (w watched) pathspecs(under string) []string {
	var paths []string
	for key := range w.Watch {
		folder, isFolder := strings.CutSuffix(key, "/")
		switch {
		case isFolder && under != "" && inFolder(under, folder):
			paths = append(paths, under+"/")
		case isFolder && inFolder(folder, under):
			paths = append(paths, key)
		case !isFolder && (under == "" || strings.HasPrefix(key, under+"/")):
			paths = append(paths, key+".md")
		}
	}
	sort.Strings(paths)
	return slices.Compact(paths)
}

// mayWatch: user is someone who can watch: a user of a wiki with users.
// Without them there is nobody else whose change would be news; a public
// wiki's visitor is no one. A viewer watches as anyone: it changes nothing
// of the wiki.
func (wk *Wiki) mayWatch(user asker) bool {
	return wk.settings().Users != nil && user.Name != "" && user.Name != visitor
}

// ownChange: a commit by this author, through this assistant ("" for
// none), is user's own doing, which is no news to them. What their
// assistant wrote is news: they see what it did (First-class for people
// and for their assistants in AGENTS.md).
func ownChange(user asker, author, assistant string) bool {
	return assistant == "" && author != "" && author == user.Name
}

// news: the page slug, whose last commit is c, has news for user: they
// watch it, see it, and someone else changed it since the watch began and
// since they last looked.
func (w watched) news(wk *Wiki, user asker, slug string, c lastCommit) bool {
	return w.newer(user, slug, c.at, c.sha, wk.commitAuthor(c.author), c.assistant) && wk.canSee(user, slug)
}

// newer: the commit sha, made at that time by author (through assistant)
// on the page slug, is one user hasn't seen: not their own, made since the
// watch began (in its second counts: a change is rather told twice than
// not) and after the commit they last saw.
func (w watched) newer(user asker, slug string, at int64, sha, author, assistant string) bool {
	since, ok := w.covers(slug)
	return ok && at >= since && w.Seen[slug].after(at, sha) && !ownChange(user, author, assistant)
}

// changedBy: who made the commit, as its reader name is told: the author,
// "your assistant" or "bob's assistant" for what an assistant wrote, with
// the connection it came through; "" where Zonewiki names no author.
func (c lastCommit) changedBy(wk *Wiki, name string) string {
	by := wk.commitAuthor(c.author)
	if m := (commitMark{Assistant: c.assistant}); m.ByAssistant() {
		if by == "" {
			by = "an assistant"
		} else if by == name {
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

// shownWatched: a watched page with news, as Updates shows it: the page
// (its title, and Folder, the folder it is in with a "/" after it), who
// changed it since the user last looked (By: "bob", "bob and carol") and
// when the last time, how often (Changes), and what that did: the diff of
// all of it, or of the last change where one alone is known.
type shownWatched struct {
	Slug, Title, Folder, By, Href, DiffHref string
	Changes                                 int
	At                                      time.Time
	wk                                      *Wiki // the wiki it is of, whose clock says how long ago (Ago)
}

// Ago: when it changed, as a row says it ("2 hours ago").
func (s shownWatched) Ago() string { return s.wk.relativeTime(s.At) }

// watchedShownMost: how many watched pages with news Updates lists (the
// rest is a number and the link to Changes); watchedLogMost: how far back
// a page's history is read for what happened since the user looked.
const (
	watchedShownMost = 30
	watchedLogMost   = 50
)

// watchedShown: the watched pages with news for the request's user, the
// latest change first: at most watchedShownMost, and how many more.
func (wk *Wiki) watchedShown(rq *Req) (out []shownWatched, more int) {
	user := rq.who()
	w := wk.watchesOf(user.Name)
	for slug, c := range wk.watchNews(rq) {
		out = append(out, shownWatched{wk: wk, Slug: slug, By: c.changedBy(wk, user.Name), Changes: 1, Href: pathURL("page", slug),
			DiffHref: pathURL("diff", slug) + "/" + runePrefix(c.sha, 7), At: time.Unix(c.at, 0).In(wk.zone())})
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
		n, by, base := w.changesSince(wk, user, s.Slug)
		if n > 1 {
			s.Changes, s.By = n, by
			if base != "" {
				s.DiffHref += "?since=" + runePrefix(base, 7)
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
// reach it or the page is as new as the news.
func (w watched) changesSince(wk *Wiki, user asker, slug string) (n int, by, base string) {
	path := wk.safePath(slug)
	if path == "" {
		return 0, "", ""
	}
	since, _ := w.covers(slug)
	seen := w.Seen[slug]
	var names []string
	for _, e := range wk.gitLog(path, watchedLogMost) {
		if !wk.canSeePath(user, e.Path) {
			break
		}
		// The commit seen, or one from before the watch (a log's time is
		// to the minute: a change within the watch's minute is told).
		at, err := time.ParseInLocation("2006-01-02 15:04", e.Time, wk.zone())
		if (seen.Sha != "" && e.Sha == seen.Sha) || (err == nil && at.Unix()+59 < max(since, seen.At)) {
			base = e.Sha
			break
		}
		if ownChange(user, e.Author, e.Assistant) {
			continue
		}
		n++
		if name := (lastCommit{author: e.Author, assistant: e.Assistant}).changedBy(wk, user.Name); name != "" && !slices.Contains(names, name) {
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

// watchNews: the watched pages with news for the request's user, by slug,
// A–Z, each with its last commit; none in sharing mode (as Updates), for
// who watches nothing, or while who changed the pages last isn't known
// (lastCommitsNow).
func (wk *Wiki) watchNews(rq *Req) map[string]lastCommit {
	if rq.sharing {
		return nil
	}
	return wk.watchNewsFor(rq.who(), rq)
}

// watchNewsFor: the watched pages with news for user (rq: the request
// that asks, nil for none: a tool, the morning's mail).
func (wk *Wiki) watchNewsFor(user asker, rq *Req) map[string]lastCommit {
	if !wk.mayWatch(user) {
		return nil
	}
	w := wk.watchesOf(user.Name)
	if len(w.Watch) == 0 || !wk.cfg.GitEnabled || !wk.lastCommitsNow(rq) {
		return nil
	}
	return w.newsIn(wk, user)
}

// freshFor: a function saying whether a commit of Changes is news to user:
// it changed a watched page that has news for them, after what they saw of
// it. nil for who has no news.
func (wk *Wiki) freshFor(user asker, news map[string]lastCommit) func(LogEntry) bool {
	if len(news) == 0 {
		return nil
	}
	w := wk.watchesOf(user.Name)
	return func(e LogEntry) bool {
		for _, f := range e.Files {
			slug, isPage := strings.CutSuffix(f, ".md")
			if _, has := news[slug]; isPage && has && w.newer(user, slug, e.At, e.Sha, e.Author, e.Assistant) {
				return true
			}
		}
		return false
	}
}

// newsIn: the pages with news for user among the pages' last commits as
// they are known (lastCommits).
func (w watched) newsIn(wk *Wiki, user asker) map[string]lastCommit {
	out := map[string]lastCommit{}
	wk.lastCommits.RLock()
	defer wk.lastCommits.RUnlock()
	if w.folders() {
		for name, c := range wk.lastCommits.pages {
			if slug, isPage := strings.CutSuffix(name, ".md"); isPage && w.news(wk, user, slug, c) {
				out[slug] = c
			}
		}
		return out
	}
	for slug := range w.Watch {
		if c, ok := wk.lastCommits.pages[slug+".md"]; ok && w.news(wk, user, slug, c) {
			out[slug] = c
		}
	}
	return out
}

// watchCount: how many watched pages have news for the request's user,
// once a request.
func (rq *Req) watchCount(wk *Wiki) int {
	if rq.watchNews == nil {
		n := len(wk.watchNews(rq))
		rq.watchNews = &n
	}
	return *rq.watchNews
}

// setWatch: user watches the page or folder key from now on, or no longer
// (on false). A page is seen as it is when its watch begins.
func (wk *Wiki) setWatch(user asker, key string, on bool) {
	var last lastCommit
	if on && wk.cfg.GitEnabled && !strings.HasSuffix(key, "/") && wk.lastCommitsNow(nil) {
		wk.lastCommits.RLock()
		last = wk.lastCommits.pages[key+".md"]
		wk.lastCommits.RUnlock()
	}
	wk.changeWatches(user.Name, func(w *watched) bool {
		_, has := w.Watch[key]
		switch {
		case on && !has:
			w.Watch[key] = wk.now().Unix()
			if _, covered := w.Seen[key]; !covered && last.sha != "" {
				w.Seen[key] = seenAt{last.at, last.sha}
			}
		case !on && has:
			delete(w.Watch, key)
		default:
			return false
		}
		return true
	})
}

// lookedAt: the request's user looked at the page slug (its view, or the
// diff of its last change): its news is read. Nothing is written for a
// page without news for them.
func (wk *Wiki) lookedAt(rq *Req, slug string) {
	wk.readMention(rq.who().Name, slug) // and what named them there
	c, ok := wk.watchNews(rq)[slug]
	if !ok {
		return
	}
	rq.watchNews = nil
	wk.changeWatches(rq.who().Name, func(w *watched) bool {
		w.Seen[slug] = seenAt{c.at, c.sha}
		return true
	})
}

// lastCommitIs: the page slug's last commit is sha (a diff of it is a look
// at the page as it is).
func (wk *Wiki) lastCommitIs(slug, sha string) bool {
	wk.lastCommits.RLock()
	defer wk.lastCommits.RUnlock()
	c, ok := wk.lastCommits.pages[slug+".md"]
	return ok && c.sha != "" && strings.HasPrefix(c.sha, sha) && len(sha) >= 7
}

// readWatched: the news of the watched pages slugs is read by the
// request's user, of all of them with none named (Mark read and Mark all
// read on Updates). What they had seen of each before is kept (readBack),
// for unreadWatched.
func (wk *Wiki) readWatched(rq *Req, slugs ...string) {
	news := wk.watchNews(rq)
	if len(slugs) > 0 {
		only := map[string]lastCommit{}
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
	rq.watchNews = nil
	wk.changeWatches(rq.who().Name, func(w *watched) bool {
		back := w.keep(wk)
		for slug, c := range news {
			back.Seen[slug] = w.Seen[slug]
			w.Seen[slug] = seenAt{c.at, c.sha}
		}
		return true
	})
}

// unreadWatched: the watched pages slugs that the request's user marked
// read without opening them have their news again: what they had seen of
// each before is put back.
func (wk *Wiki) unreadWatched(rq *Req, slugs ...string) {
	rq.watchNews = nil
	wk.changeWatches(rq.who().Name, func(w *watched) bool {
		if w.Read == nil {
			return false
		}
		changed := false
		for _, slug := range slugs {
			was, ok := w.Read.Seen[slug]
			if !ok {
				continue
			}
			if was == (seenAt{}) {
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

// watchesMoved: pages moved by mover (slug → new slug), and with folder
// their folder to newFolder: every user's watches of them follow, as the
// links do. With a folder, what follows is what moved: the watch of each
// page, of the folder itself and of every folder inside it that held a
// page that moved. A watch of a folder in it that held none stays where it
// is (nothing of it moved, and under its new name it could be a watch of a
// place the mover has nothing in: x/ops/, x/ moved to groups), and so does
// a page's that is no more (deleted: it is restored where it was). Nor
// does a folder's watch follow from or to a name the mover couldn't have
// named to watch (watchesFolder): an assistant's connection given less
// carries none to a folder it doesn't reach, nor away from one (groups/
// itself, moved with its one group's pages). all: the folder is a place's
// own and moved whole (a group renamed, or ended with its pages moved to
// the wiki): every watch in it follows.
func (wk *Wiki) watchesMoved(mover asker, moves map[string]string, folder, newFolder string, all bool) {
	held := map[string]bool{} // the folders' keys with a page that moved in them, and the folder's own
	if folder != "" {
		held[folder+"/"] = true
	}
	for slug := range moves {
		for i := range slug {
			if slug[i] == '/' {
				held[slug[:i+1]] = true
			}
		}
	}
	to := func(key string) (string, bool) {
		if n, ok := moves[key]; ok {
			return n, true
		}
		if folder == "" || !strings.HasPrefix(key, folder+"/") {
			return "", false
		}
		n := newFolder + key[len(folder):]
		if !all && (!held[key] || !wk.watchesFolder(mover, strings.TrimSuffix(key, "/")) || !wk.watchesFolder(mover, strings.TrimSuffix(n, "/"))) {
			return "", false
		}
		return n, true
	}
	for _, user := range wk.watchers() {
		wk.changeWatches(user, func(w *watched) bool {
			changed := false
			changed = moveKeys(w.Watch, to)
			if w.Read != nil {
				changed = moveKeys(w.Read.Mentions, to) || changed
				changed = moveKeys(w.Read.Seen, to) || changed
			}
			return moveKeys(w.Seen, to) || changed
		})
	}
}

// moveKeys: the entries of m under the keys to names, under their new
// ones; whether there were any.
func moveKeys[V any](m map[string]V, to func(string) (string, bool)) bool {
	moved := map[string]V{}
	for key, v := range m {
		if n, ok := to(key); ok {
			moved[n] = v
			delete(m, key)
		}
	}
	for key, v := range moved {
		m[key] = v
	}
	return len(moved) > 0
}

// watchKey: the watch a request names: its page (a page the user sees,
// which is there) or its folder (one they may name: watchesFolder). ""
// for neither.
func (wk *Wiki) watchKey(user asker, page, folder string) string {
	if page = strings.TrimSuffix(strings.TrimSpace(page), ".md"); page != "" {
		if path := wk.safePath(page); path != "" && wk.canSee(user, page) && exists(path) {
			return page
		}
		return ""
	}
	if folder = cleanFolder(folder); wk.watchesFolder(user, folder) {
		return folderKey(folder)
	}
	return ""
}

// watchesFolder: user may name the folder to watch, or to watch no longer:
// a path pages can be in; whether there are any, and whose, the answer
// doesn't say.
//
// A connection that was given less than its user sees (Narrowed: not their
// private place, or only some groups, whichever those are) names only a
// folder it reaches: what a user watches is theirs, one file for all their
// connections and their browser, so a watch of a place it wasn't given, set
// or taken away, would be a change to what it wasn't let into. Every folder
// it doesn't reach is none, whether its user is in that group or not and
// whether there is such a group or user: the answer tells it nothing of
// its user's other places. That there is a limit is all that is read here;
// which places it reaches is canSee's (place.member). Not compared with the
// groups its user is in today: a connection given exactly those would be
// told, by a folder taken or refused, whether they are in another.
func (wk *Wiki) watchesFolder(user asker, folder string) bool {
	return folder != "" && wk.safePath(folder+"/page") != "" && (!user.Narrowed() || wk.canSee(user, folder+"/page"))
}

// watchRoute: POST /watch: the page (page) or folder (folder) is watched
// by who asks, or with on=0 no longer; back to where it was asked (back).
func (wk *Wiki) watchRoute(w http.ResponseWriter, r *http.Request) {
	user := userOf(r)
	if !wk.mayWatch(user) {
		http.NotFound(w, r)
		return
	}
	key := wk.watchKey(user, r.PostFormValue("page"), r.PostFormValue("folder"))
	if key == "" {
		http.NotFound(w, r)
		return
	}
	wk.setWatch(user, key, r.PostFormValue("on") != "0")
	http.Redirect(w, r, watchBack(r, key), http.StatusSeeOther)
}

// watchBack: where a watch's form goes back to: the address it names, in
// Zonewiki; else the page, or the watched changes.
func watchBack(r *http.Request, key string) string {
	if back := r.PostFormValue("back"); isLocalPath(back) {
		return back
	}
	if key != "" && !strings.HasSuffix(key, "/") {
		return pathURL("page", key)
	}
	return watchedHref
}

// watchedHref: Changes with only what the user watches.
const watchedHref = "/changes?watched=1"

// watchReadRoute: POST /watch/read: every watched page's news is read.
func (wk *Wiki) watchReadRoute(w http.ResponseWriter, r *http.Request) {
	rq := newReq(r)
	if !wk.mayWatch(rq.user) {
		http.NotFound(w, r)
		return
	}
	wk.readWatched(rq)
	http.Redirect(w, r, watchBack(r, ""), http.StatusSeeOther)
}

// watchedItem: something the user watches, as Changes lists it: Key the
// watch, Label what it is called, Href where it is.
type watchedItem struct {
	Key, Label, Href string
	Folder           bool
}

// watchedItems: what user watches, A–Z, of what they see: a page they see,
// a folder they see pages in or below (seesIn: private/ and groups/ too,
// for who has a place there).
func (wk *Wiki) watchedItems(user asker) []watchedItem {
	var items []watchedItem
	for key := range wk.watchesOf(user.Name).Watch {
		if folder, isFolder := strings.CutSuffix(key, "/"); isFolder {
			if wk.seesIn(user, folder) {
				items = append(items, watchedItem{Key: folder, Label: key, Href: "/changes?under=" + url.QueryEscape(folder), Folder: true})
			}
		} else if wk.canSee(user, key) {
			items = append(items, watchedItem{Key: key, Label: key, Href: pathURL("page", key)})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Label < items[j].Label })
	return items
}

// followListTool: watch_page with '#name': the user follows the task list
// (followListOp), or no longer.
func (wk *Wiki) followListTool(user asker, ref string, on bool) (string, error) {
	l, err := wk.followListOp(user, cleanList(ref), on)
	if err != nil {
		return "", toolErr(err.Error() + ". search_tasks lists the lists by their names.")
	}
	if !on {
		return "The user no longer follows the task list #" + l.Name + ".", nil
	}
	return "The user follows the task list #" + l.Name + " now: what someone else does on any task in it, and a task someone adds to it, is news to them (search_tasks with updated).", nil
}

// noWatchMsg: what a tool answers where nobody can watch.
const noWatchMsg = "This wiki has no users, so there is nobody else whose change would be news: nothing is watched here."

// watchPageTool: the MCP tool watch_page: the user watches a page, or a
// folder (with a slash after it), or with watch false no longer. A tool
// that writes, though nothing of the wiki: a connection that only reads
// doesn't change what its user watches either.
func (wk *Wiki) watchPageTool(args jsonObj, base string, user asker) (string, error) {
	if !wk.mayWatch(user) {
		return "", toolErr(noWatchMsg)
	}
	raw, err := strArg(args, "slug", true)
	if err != nil {
		return "", err
	}
	on := true
	if !args.Null("watch") {
		if on, err = boolArg(args, "watch"); err != nil {
			return "", err
		}
	}
	raw = strings.TrimSpace(raw)
	if list, isList := strings.CutPrefix(raw, "#"); isList {
		return wk.followListTool(user, list, on)
	}
	key := ""
	if strings.HasSuffix(raw, "/") {
		key = wk.watchKey(user, "", raw)
	} else if slug := wk.mcpPageSlug(raw, user); slug != "" {
		key = wk.watchKey(user, slug, "")
	}
	if key == "" {
		return "", toolErr("No page " + strconv.Quote(raw) + ". Use list_pages to find its slug; a folder takes a slash after it ('projects/').")
	}
	wk.setWatch(user, key, on)
	what := "the page " + key
	if strings.HasSuffix(key, "/") {
		what = "the folder " + key + " (every page in it, those made later too)"
	}
	if !on {
		return "The user no longer watches " + what + ".", nil
	}
	return "The user watches " + what + " now: a change someone else makes there is news to them, in " + base + watchedHref +
		" and in history with watched.", nil
}
