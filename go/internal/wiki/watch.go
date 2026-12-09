// Watching pages (Watching pages in docs/spec/navigation.md): a user
// watches a page or a folder, and is told when someone else changes it: a
// count on the menu's button, the changes in Changes (Watched), and in the
// morning's mail (digest.go). What a user watches is theirs, kept beside
// the wiki in Zonewiki's folder as their looks at tasks are (taskseen.go),
// not in the pages: a watch makes no commit and changes no page.

package wiki

import (
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
)

// Watched: what a user watches and what they have seen of it, their file
// .zone/watch/<user>.json. Watch: a page by its slug, a folder by its path
// with a "/" after it (every page in it, those made later too), each with
// when the watch began (unix seconds): what was there before is no news.
// Seen: of a watched page, the commit that was its last when the user last
// looked at it (or began to watch it).
type Watched struct {
	Watch map[string]int64  `json:"watch"`
	Seen  map[string]SeenAt `json:"seen,omitempty"`
	// Mail: the kinds of mail the user turned on (MailKinds in users.go),
	// on Settings, Notifications. Kept here, with what they watch: theirs
	// alone, no commit, and a viewer's as anyone's.
	Mail []string `json:"mail,omitempty"`
	// Mentions: the pages that name the user since they last opened them
	// (mentions.go), by slug.
	Mentions map[string]PageMention `json:"mentions,omitempty"`
	// Read: what the user marked read on Updates without opening it, for
	// Mark unread and Undo there (readBack).
	Read *readBack `json:"read,omitempty"`
	// Lists: the task lists the user follows (listfollow.go), by
	// ListFollowKey, each with the minute they began (as a history entry
	// has it, "2006-01-02T15:04"): what was
	// there before is no news. Unfollowed: the tasks in a list they follow
	// that they no longer follow, by id.
	Lists      map[string]string `json:"lists,omitempty"`
	Unfollowed []string          `json:"unfollowed,omitempty"`
	// Asks: who asked to join a space the user owns (spaceask.go), by
	// askKey: the message and what stops a second ask, kept for a day.
	Asks map[string]SpaceAsk `json:"asks,omitempty"`
	// Extra: keys this version doesn't know (a newer one wrote them), as
	// the file had them, written back as they were.
	Extra map[string]json.RawMessage `json:"-"`
}

// watchedKeys: Watched without its JSON methods, for them.
type watchedKeys Watched

// UnmarshalJSON reads a watch file, its keys Extra doesn't hold too.
func (w *Watched) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*watchedKeys)(w)); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	t := reflect.TypeFor[watchedKeys]()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		delete(all, name)
	}
	if len(all) > 0 {
		w.Extra = all
	}
	return nil
}

// MarshalJSON writes a watch file, Extra's keys among its own.
func (w Watched) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(watchedKeys(w))
	if err != nil || len(w.Extra) == 0 {
		return b, err
	}
	all := maps.Clone(w.Extra)
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, err
	}
	return json.Marshal(all)
}

// readBack: what Mark read on Updates took, so that it can be put back:
// the mentions as they were, and of a watched page what the user had seen
// of it before (the zero SeenAt for nothing). Kept for readBackKept after
// the last of them, At.
type readBack struct {
	At       int64                  `json:"at"`
	Mentions map[string]PageMention `json:"mentions,omitempty"`
	Seen     map[string]SeenAt      `json:"seen,omitempty"`
}

// readBackKept: how long what was marked read can be marked unread again.
const readBackKept = 24 * time.Hour

// keep: the readBack to note something in, made when there is none.
func (w *Watched) keep(wk *Wiki) *readBack {
	if w.Read == nil {
		w.Read = &readBack{}
	}
	if w.Read.Mentions == nil {
		w.Read.Mentions = map[string]PageMention{}
	}
	if w.Read.Seen == nil {
		w.Read.Seen = map[string]SeenAt{}
	}
	w.Read.At = wk.Now().Unix()
	return w.Read
}

// SeenAt: a commit a user has seen a page up to: its time (unix seconds)
// and which it was, since the history's times are whole seconds and a page
// can be changed twice in one.
type SeenAt struct {
	At  int64  `json:"at"`
	Sha string `json:"sha,omitempty"`
}

// after: a commit made at that time is after the one seen, and not it.
func (s SeenAt) after(at int64, sha string) bool {
	return at >= s.At && (s.Sha == "" && at > s.At || s.Sha != "" && sha != s.Sha)
}

func (wk *Wiki) watchDir() string { return wk.StatePath("watch") }

// watchPath: user's file, "" for a name that is no file's.
func (wk *Wiki) watchPath(user string) string {
	if user == "" || user != filepath.Base(user) || strings.HasPrefix(user, ".") {
		return ""
	}
	return filepath.Join(wk.watchDir(), user+".json")
}

// loadWatches reads every user's file, once for a wiki's folder
// (watchStore locked). A file that can't be read is no watches until it
// can (changeWatches reads it again), and is never written over
// (watchStore.unread).
func (wk *Wiki) loadWatches() {
	dir := wk.watchDir()
	if wk.watchStore.by != nil && wk.watchStore.dir == dir {
		return
	}
	wk.watchStore.dir, wk.watchStore.by, wk.watchStore.follows = dir, map[string]*Watched{}, nil
	wk.watchStore.unread = map[string]time.Time{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		user, isJSON := strings.CutSuffix(e.Name(), ".json")
		if e.IsDir() || !isJSON {
			continue
		}
		if w, err := readWatched(filepath.Join(dir, e.Name())); err != nil {
			wk.watchUnread(user, err)
		} else if !w.Empty() {
			wk.watchStore.by[user] = w
		}
	}
}

// readWatched: the watch file at path; an error for one that isn't there
// (os.ErrNotExist) or can't be read. An empty one (0 bytes) is no watches
// and no error, so the next change writes it again: a write a crash of the
// host cut off (atomicfile.Write doesn't sync), with nothing in it to keep.
func readWatched(path string) (*Watched, error) {
	raw, err := os.ReadFile(path)
	w := &Watched{}
	if err == nil && len(raw) > 0 {
		err = json.Unmarshal(raw, w)
	}
	return w, err
}

// watchUnread: user's file was there and couldn't be read (err), which no
// write goes over; logged once while it stays so (watchStore locked).
func (wk *Wiki) watchUnread(user string, err error) {
	if _, was := wk.watchStore.unread[user]; !was {
		oplog.Logf("watching: what %s watches can't be read, and isn't written over until it can: %v", user, err)
	}
	wk.watchStore.unread[user] = wk.Now()
}

// rereadWatched: user's file at path read again, one that wasn't loaded
// or didn't read (watchStore locked): taken if it reads, none if it isn't
// there; ok false while it can't be read.
func (wk *Wiki) rereadWatched(user, path string) (w *Watched, ok bool) {
	w, err := readWatched(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		wk.watchUnread(user, err)
		return nil, false
	}
	delete(wk.watchStore.unread, user)
	if !w.Empty() {
		wk.watchStore.by[user] = w
	}
	wk.watchStore.follows = nil
	return w, true
}

// Empty: the file holds nothing: no watch, no mail turned on, no mention.
func (w Watched) Empty() bool {
	return len(w.Watch) == 0 && len(w.Mail) == 0 && len(w.Mentions) == 0 && w.Read == nil && len(w.Lists) == 0 && len(w.Unfollowed) == 0 &&
		len(w.Asks) == 0 && len(w.Extra) == 0
}

func (w Watched) clone() Watched {
	out := Watched{Watch: make(map[string]int64, len(w.Watch)), Seen: make(map[string]SeenAt, len(w.Seen)), Mail: slices.Clone(w.Mail),
		Mentions: maps.Clone(w.Mentions), Asks: maps.Clone(w.Asks), Lists: maps.Clone(w.Lists), Unfollowed: slices.Clone(w.Unfollowed),
		Extra: maps.Clone(w.Extra)}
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

// WatchesOf: what user watches (a copy); nothing for one who watches
// nothing, or whose file can't be read (read again here at most once a
// minute, so one repaired is shown without a write).
func (wk *Wiki) WatchesOf(user string) Watched {
	wk.watchStore.Lock()
	defer wk.watchStore.Unlock()
	wk.loadWatches()
	if at, unread := wk.watchStore.unread[user]; unread && wk.Now().Sub(at) >= time.Minute {
		wk.rereadWatched(user, wk.watchPath(user))
	}
	if w := wk.watchStore.by[user]; w != nil {
		return w.clone()
	}
	return Watched{}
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
// whether it changed anything. A file that was there and couldn't be read
// is left as it is, and nothing is changed (logged once, watchUnread):
// ok false.
func (wk *Wiki) changeWatches(user string, change func(w *Watched) bool) (ok bool) {
	path := wk.watchPath(user)
	if path == "" {
		return false
	}
	wk.watchStore.Lock()
	defer wk.watchStore.Unlock()
	wk.loadWatches()
	w := wk.watchStore.by[user]
	if _, unread := wk.watchStore.unread[user]; w == nil || unread {
		// None loaded: read the file now, so that one repaired since, or
		// kept from the load by a passing error, is taken, not written over.
		if w, ok = wk.rereadWatched(user, path); !ok {
			return false
		}
	}
	if w.Watch == nil { // a file with a mail turned on or a mention alone
		w.Watch = map[string]int64{}
	}
	if w.Seen == nil {
		w.Seen = map[string]SeenAt{}
	}
	if !change(w) {
		return true
	}
	// What was marked read long ago, or is all put back, is kept no longer.
	if r := w.Read; r != nil && (len(r.Mentions)+len(r.Seen) == 0 || wk.Now().Unix()-r.At > int64(readBackKept/time.Second)) {
		w.Read = nil
	}
	maps.DeleteFunc(w.Asks, func(_ string, a SpaceAsk) bool { return !a.fresh(wk) })
	for slug := range w.Seen { // a look at what is no longer watched says nothing
		if _, ok := w.Covers(slug); !ok {
			delete(w.Seen, slug)
		}
	}
	wk.watchStore.follows = nil
	var err error
	if w.Empty() {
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
		oplog.Logf("watching: what %s watches could not be written: %v", user, err)
	}
	return true
}

// FolderKey: a folder as a watch names it.
func FolderKey(folder string) string { return folder + "/" }

// Covers: the page slug is watched, by itself or by a folder it is in,
// and since when (the earliest of them).
func (w Watched) Covers(slug string) (since int64, ok bool) {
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

// FolderOf: the watched folder the page slug is in (the nearest), "" for
// none.
func (w Watched) FolderOf(slug string) string {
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
func (w Watched) folders() bool {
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
func (w Watched) pathspecs(under string) []string {
	var paths []string
	for key := range w.Watch {
		folder, isFolder := strings.CutSuffix(key, "/")
		switch {
		case isFolder && under != "" && InFolder(under, folder):
			paths = append(paths, under+"/")
		case isFolder && InFolder(folder, under):
			paths = append(paths, key)
		case !isFolder && (under == "" || strings.HasPrefix(key, under+"/")):
			paths = append(paths, key+".md")
		}
	}
	sort.Strings(paths)
	return slices.Compact(paths)
}

// MayWatch: user is someone who can watch: a user of a wiki with users.
// Without them there is nobody else whose change would be news; a public
// wiki's visitor is no one. A viewer watches as anyone: it changes nothing
// of the wiki.
func (wk *Wiki) MayWatch(user access.Asker) bool {
	return wk.Settings().Users != nil && user.Name != "" && user.Name != store.Visitor
}

// ownChange: a commit by this author, through this assistant ("" for
// none), is user's own doing, which is no news to them. What their
// assistant wrote is news: they see what it did (First-class for people
// and for their assistants in AGENTS.md).
func ownChange(user access.Asker, author, assistant string) bool {
	return assistant == "" && author != "" && author == user.Name
}

// news: the page slug, whose last commit is c, has news for user: they
// watch it, see it, and someone else changed it since the watch began and
// since they last looked.
func (w Watched) news(wk *Wiki, user access.Asker, slug string, c history.LastCommit) bool {
	return w.newer(user, slug, c.At, c.Sha, wk.CommitAuthor(c.Author), c.Assistant) && wk.CanSee(user, slug)
}

// newer: the commit sha, made at that time by author (through assistant)
// on the page slug, is one user hasn't seen: not their own, made since the
// watch began (in its second counts: a change is rather told twice than
// not) and after the commit they last saw.
func (w Watched) newer(user access.Asker, slug string, at int64, sha, author, assistant string) bool {
	since, ok := w.Covers(slug)
	return ok && at >= since && w.Seen[slug].after(at, sha) && !ownChange(user, author, assistant)
}

// commitChangedBy: who made the commit c, as its reader name is told: the author,
// "your assistant" or "bob's assistant" for what an assistant wrote, with
// the connection it came through; "" where Zonewiki names no author.
func (wk *Wiki) commitChangedBy(c history.LastCommit, name string) string {
	by := wk.CommitAuthor(c.Author)
	if m := (CommitMark{Assistant: c.Assistant}); m.ByAssistant() {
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
func (wk *Wiki) WatchedShown(rq *Req) (out []ShownWatched, more int) {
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
		n, by, base := w.changesSince(wk, user, s.Slug)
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
func (w Watched) changesSince(wk *Wiki, user access.Asker, slug string) (n int, by, base string) {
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
		if ownChange(user, e.Author, e.Assistant) {
			continue
		}
		n++
		if name := wk.commitChangedBy(history.LastCommit{Author: e.Author, Assistant: e.Assistant}, user.Name); name != "" && !slices.Contains(names, name) {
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
// (lastCommitsNow).
func (wk *Wiki) WatchNews(rq *Req) map[string]history.LastCommit {
	if rq.Sharing {
		return nil
	}
	return wk.WatchNewsFor(rq.Who(), rq)
}

// WatchNewsFor: the watched pages with news for user (rq: the request
// that asks, nil for none: a tool, the morning's mail).
func (wk *Wiki) WatchNewsFor(user access.Asker, rq *Req) map[string]history.LastCommit {
	if !wk.MayWatch(user) {
		return nil
	}
	w := wk.WatchesOf(user.Name)
	if len(w.Watch) == 0 || !wk.Cfg.GitEnabled || !wk.lastCommitsNow(rq) {
		return nil
	}
	return w.newsIn(wk, user)
}

// FreshFor: a function saying whether a commit of Changes is news to user:
// it changed a watched page that has news for them, after what they saw of
// it. nil for who has no news.
func (wk *Wiki) FreshFor(user access.Asker, news map[string]history.LastCommit) func(LogEntry) bool {
	if len(news) == 0 {
		return nil
	}
	w := wk.WatchesOf(user.Name)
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
// they are known (LastCommits).
func (w Watched) newsIn(wk *Wiki, user access.Asker) map[string]history.LastCommit {
	out := map[string]history.LastCommit{}
	wk.LastCommits.RLock()
	defer wk.LastCommits.RUnlock()
	if w.folders() {
		for name, c := range wk.LastCommits.Pages {
			if slug, isPage := strings.CutSuffix(name, ".md"); isPage && w.news(wk, user, slug, c) {
				out[slug] = c
			}
		}
		return out
	}
	for slug := range w.Watch {
		if c, ok := wk.LastCommits.Pages[slug+".md"]; ok && w.news(wk, user, slug, c) {
			out[slug] = c
		}
	}
	return out
}

// WatchCount: how many watched pages have news for the request's user,
// once a request.
func (rq *Req) WatchCount(wk *Wiki) int {
	if rq.watchNews == nil {
		n := len(wk.WatchNews(rq))
		rq.watchNews = &n
	}
	return *rq.watchNews
}

// SetWatch: user watches the page or folder key from now on, or no longer
// (on false). A page is seen as it is when its watch begins.
func (wk *Wiki) SetWatch(user access.Asker, key string, on bool) {
	var last history.LastCommit
	if on && wk.Cfg.GitEnabled && !strings.HasSuffix(key, "/") && wk.lastCommitsNow(nil) {
		wk.LastCommits.RLock()
		last = wk.LastCommits.Pages[key+".md"]
		wk.LastCommits.RUnlock()
	}
	wk.changeWatches(user.Name, func(w *Watched) bool {
		_, has := w.Watch[key]
		switch {
		case on && !has:
			w.Watch[key] = wk.Now().Unix()
			if _, covered := w.Seen[key]; !covered && last.Sha != "" {
				w.Seen[key] = SeenAt{last.At, last.Sha}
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
func (wk *Wiki) LookedAt(rq *Req, slug string) {
	wk.readMention(rq.Who().Name, slug) // and what named them there
	c, ok := wk.WatchNews(rq)[slug]
	if !ok {
		return
	}
	rq.watchNews = nil
	wk.changeWatches(rq.Who().Name, func(w *Watched) bool {
		w.Seen[slug] = SeenAt{c.At, c.Sha}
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
// read on Updates). What they had seen of each before is kept (readBack),
// for UnreadWatched.
func (wk *Wiki) ReadWatched(rq *Req, slugs ...string) {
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
	rq.watchNews = nil
	wk.changeWatches(rq.Who().Name, func(w *Watched) bool {
		back := w.keep(wk)
		for slug, c := range news {
			back.Seen[slug] = w.Seen[slug]
			w.Seen[slug] = SeenAt{c.At, c.Sha}
		}
		return true
	})
}

// UnreadWatched: the watched pages slugs that the request's user marked
// read without opening them have their news again: what they had seen of
// each before is put back.
func (wk *Wiki) UnreadWatched(rq *Req, slugs ...string) {
	rq.watchNews = nil
	wk.changeWatches(rq.Who().Name, func(w *Watched) bool {
		if w.Read == nil {
			return false
		}
		changed := false
		for _, slug := range slugs {
			was, ok := w.Read.Seen[slug]
			if !ok {
				continue
			}
			if was == (SeenAt{}) {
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

// WatchesMoved: pages moved by mover (slug → new slug), and with folder
// their folder to newFolder: every user's watches of them, and the
// mentions unread on them, follow, as the links do. With a folder, what follows is what moved: the watch of each
// page, of the folder itself and of every folder inside it that held a
// page that moved. A watch of a folder in it that held none stays where it
// is (nothing of it moved, and under its new name it could be a watch of a
// place the mover has nothing in: x/ops/, x/ moved to spaces), and so does
// a page's that is no more (deleted: it is restored where it was). Nor
// does a folder's watch follow from or to a name the mover couldn't have
// named to watch (watchesFolder): an assistant's connection given less
// carries none to a folder it doesn't reach, nor away from one (spaces/
// itself, moved with its one group's pages). all: the folder is a place's
// own and moved whole (a group renamed, or ended with its pages moved to
// the wiki): every watch in it follows. A user's key follows only where
// they see the new name; where they don't, it is dropped, with what they
// saw of the page and their unread mentions on it (a page moved into a
// space they aren't in: under the old name it would lead nowhere, or to a
// page made there later, and under the new it would name a space they
// aren't in).
func (wk *Wiki) WatchesMoved(mover access.Asker, moves map[string]string, folder, newFolder string, all bool) {
	to := wk.watchMoveTo(mover, moves, folder, newFolder, all)
	// A key follows only where its user sees the new name (signed in:
	// signedIn), else it is dropped: it would name a page of a space they
	// aren't in.
	// spaces/ itself is no one's place and tells no one anything (what a
	// watch of it lists is what its user sees below it): a watch of it
	// follows for everyone.
	// One snapshot of the settings for the whole move, with the member
	// lists read under it, so a reload meanwhile can't mix old lists with
	// new facts about the users.
	s := wk.Settings()
	lists := map[Place]watchPlaceList{} // each place's member list, read once a move
	for _, user := range wk.watchers() {
		wk.changeWatches(user, moveWatchKeys(wk.watcherMoveTo(s, user, lists, to)))
	}
}

// heldFolders: the folders' keys with a page that moved (moves) in them,
// and the folder's own.
func heldFolders(moves map[string]string, folder string) map[string]bool {
	held := map[string]bool{}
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
	return held
}

// watchMoveTo: where WatchesMoved moves a watch's key, for every user, and
// whether it moves at all.
func (wk *Wiki) watchMoveTo(mover access.Asker, moves map[string]string, folder, newFolder string, all bool) func(key string) (string, bool) {
	held := heldFolders(moves, folder)
	return func(key string) (string, bool) {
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
}

// watchPlaceList: a place's member list as WatchesMoved read it, and
// whether it could.
type watchPlaceList struct {
	list memberList
	ok   bool
}

// watcherMoveTo: to, for the watcher user under the settings s: a key whose
// new name they wouldn't see signed in moves to "" (dropped). lists: the
// places' member lists read so far in the move.
func (wk *Wiki) watcherMoveTo(s *Settings, user string, lists map[Place]watchPlaceList, to func(string) (string, bool)) func(key string) (string, bool) {
	back := wk.signedIn(s, user) // asked as if signed in: once a watcher
	sees := map[Place]bool{}     // and once a place
	return func(key string) (string, bool) {
		n, ok := to(key)
		if !ok {
			return "", false
		}
		if access.SpacesFolderKey(n) {
			return n, true
		}
		probe := n
		if strings.HasSuffix(n, "/") {
			probe = n + "page"
		}
		p := wk.PlaceOf(probe)
		seen, done := sees[p]
		if !done {
			l, read := lists[p]
			if !read {
				l.list, l.ok = s.MembersIn(p)
				lists[p] = l
			}
			seen = back != nil && l.ok && l.list.UserIn(back, user)
			sees[p] = seen
		}
		if !seen {
			return "", true // dropped (moveKeys)
		}
		return n, true
	}
}

// moveWatchKeys: the change of a user's watches that moves every key of
// theirs by to; whether one changed.
func moveWatchKeys(to func(string) (string, bool)) func(w *Watched) bool {
	return func(w *Watched) bool {
		changed := false
		changed = moveKeys(w.Watch, to)
		changed = moveKeys(w.Mentions, to) || changed
		if w.Read != nil {
			changed = moveKeys(w.Read.Mentions, to) || changed
			changed = moveKeys(w.Read.Seen, to) || changed
		}
		return moveKeys(w.Seen, to) || changed
	}
}

// signedIn: the settings s as they would be once the user of that name
// can sign in again: s itself for an account that can, else a copy in
// which theirs is disabled or waits for approval no more, their other
// facts (their groups, their role) as they are; nil for a name that is no
// account. Who a member list takes in under them (UserIn, as a place's
// people are: PlaceSeers) is whom a watch follows to the place
// (WatchesMoved): so no more than they see once back, and nothing to who
// isn't on a space's list (an admin too), and a watch doesn't stay on a
// page that is gone, which a page made under that name later would take
// up.
func (wk *Wiki) signedIn(s *Settings, name string) *Settings {
	u := s.Users[name]
	switch {
	case u == nil:
		return nil
	case !u.Disabled && !u.Pending: // as the settings file has it, pending is disabled too
		return s
	}
	wk.signedInCopies.Add(1)
	them := *u
	them.Disabled, them.Pending = false, false
	back := s.WithUsers(maps.Clone(s.Users))
	back.Users[name] = &them
	return back
}

// moveKeys: the entries of m under the keys to names, under their new
// ones, and those it names "" for taken out; whether there were any.
func moveKeys[V any](m map[string]V, to func(string) (string, bool)) bool {
	moved := map[string]V{}
	changed := false
	for key, v := range m {
		if n, ok := to(key); ok {
			if n != "" {
				moved[n] = v
			}
			delete(m, key)
			changed = true
		}
	}
	for key, v := range moved {
		m[key] = v
	}
	return changed
}

// WatchKey: the watch a request names: its page (a page the user sees,
// which is there) or its folder (one they may name: watchesFolder). ""
// for neither.
func (wk *Wiki) WatchKey(user access.Asker, page, folder string) string {
	if page = strings.TrimSuffix(strings.TrimSpace(page), ".md"); page != "" {
		if path := wk.SafePath(page); path != "" && wk.CanSee(user, page) && pagefiles.Exists(path) {
			return page
		}
		return ""
	}
	if folder = pagefiles.CleanFolder(folder); wk.watchesFolder(user, folder) {
		return FolderKey(folder)
	}
	return ""
}

// watchesFolder: user may name the folder to watch, or to watch no longer:
// a path pages can be in; whether there are any, and whose, the answer
// doesn't say.
//
// A connection that was given less than its user sees (Narrowed: not their
// private place, or only some spaces, whichever those are) names only a
// folder it reaches: what a user watches is theirs, one file for all their
// connections and their browser, so a watch of a place it wasn't given, set
// or taken away, would be a change to what it wasn't let into. Every folder
// it doesn't reach is none, whether its user is in that group or not and
// whether there is such a group or user: the answer tells it nothing of
// its user's other places. That there is a limit is all that is read here;
// which places it reaches is CanSee's (member). Not compared with the
// spaces its user is in today: a connection given exactly those would be
// told, by a folder taken or refused, whether they are in another.
func (wk *Wiki) watchesFolder(user access.Asker, folder string) bool {
	return folder != "" && wk.SafePath(folder+"/page") != "" && (!user.Narrowed() || wk.CanSee(user, folder+"/page"))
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
