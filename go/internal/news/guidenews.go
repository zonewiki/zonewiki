// The news of the guides (Updates in docs/spec/navigation.md): a guide
// steers the assistants of everyone who reads it, so each of them is told
// when someone else changed one, whether they watch it or not, and nobody
// can turn that off: every user of the wiki's guide, who is in a space of
// its guides, the main space's folders' among them (GuideTold: never a
// user's own). Kept a page, told a row a space. The rule is the watched
// pages' (watch.go) without the watch, by the same look (Watched.Seen): one
// look reads both. Who doesn't read a guide's past (FindsPast) is told that
// it changed and when, never who changed it, how often, or what. A guide
// that is gone is not told.

package news

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// The lines where whether a guide changed isn't known, on Updates and in
// the morning's mail: of any guide, of the wiki's, of a space's (with its
// title, to who is in it).
const (
	guidesUnreadSaid      = "Whether a guide changed couldn't be read just now."
	guideUnreadSaid       = "Whether the wiki's guide changed couldn't be read just now."
	spaceGuidesUnreadSaid = "Whether a guide of %s changed couldn't be read just now."
)

// guidesOf: the guides user is told of, by slug, each with its last commit:
// those told without a watch (GuideTold) that they see now, so who joined a
// space has its guides and who left it none. The one place that says which:
// what is new of them, who is named, the rows, the lines, the mail and Mark
// read go over its pages. It is asked with every page every user opens, so
// it reads nothing: the names are in memory with the last commits
// (GuideCommits), and who sees a place is asked once a place.
func (nw *News) guidesOf(user access.Asker) map[string]history.LastCommit {
	sees := map[place.Place]bool{}
	return nw.GuideCommits(func(slug string) bool {
		if !nw.GuideTold(slug) {
			return false
		}
		p := nw.PlaceOf(slug)
		in, asked := sees[p]
		if !asked {
			in = nw.Sees(p, user)
			sees[p] = in
		}
		return in
	})
}

// guideNews: the guides with news for user (guidesOf), by slug, each with
// its last commit: someone else's, after the one they last saw, and any
// where they never looked. unread: the lines for what isn't known of them
// (guidesUnread); what was known before is told still meanwhile. None, and
// nothing unread, in sharing mode, for who is no user, and without git.
// rq: nil for the morning's mail.
func (nw *News) guideNews(user access.Asker, rq *shared.Req) (news map[string]history.LastCommit, unread []string) {
	if !nw.MayWatch(user) || rq != nil && rq.Sharing || !nw.Cfg.Caps.History {
		return nil, nil
	}
	if !nw.LastCommitsNow(rq) {
		return nil, nw.guidesUnread(user, []string{""})
	}
	folders := nw.LastCommitsUnread() // before the last commits, as newsIn
	w := nw.WatchesOf(user.Name)
	news = nw.guidesOf(user)
	maps.DeleteFunc(news, func(slug string, c history.LastCommit) bool {
		return !w.Unseen(user, slug, c.At, c.Sha, nw.CommitAuthor(c.Author), c.Email, history.CommitMark{Assistant: c.Assistant, With: c.With})
	})
	nw.dropGone(news, folders)
	return news, nw.guidesUnread(user, folders)
}

// guidesUnread: the lines for user of the guides whose last commits may be
// missing or old, as the folders couldn't be read ("" the whole wiki: one
// line for all): the wiki's guide first, then a line a space they see, by
// its title. Of any other space, and of a user's own, whose guides are no
// news, nothing.
func (nw *News) guidesUnread(user access.Asker, folders []string) (said []string) {
	guide := access.WikiGuideSlug()
	sees := nw.CanSee(user, guide)
	wikis := false
	for _, folder := range folders {
		if folder == "" {
			if sees {
				return []string{guidesUnreadSaid}
			}
			return nil
		}
		wikis = wikis || sees && shared.InFolder(guide, folder)
		if p := nw.PlaceIn(folder); !p.Personal() {
			if title := nw.SpaceTitleTo(p, user); title != "" {
				said = append(said, fmt.Sprintf(spaceGuidesUnreadSaid, store.OneLine(title)))
			}
		}
	}
	slices.Sort(said)
	said = slices.Compact(said)
	if wikis {
		said = slices.Insert(said, 0, guideUnreadSaid)
	}
	return said
}

// GuideRow: the guides of one space that have news, a row on Updates and in
// the morning's mail. Space: the space's name ("main" the main space's, for
// the guides of its folders), "" for the wiki's guide, a row of its own;
// Title: the space's, "" for the wiki's guide. Pages: each guide with its
// own news, the latest change first, never none; Mark read takes them all
// (ReadGuides).
// Open to the doors as a type they show.
//
//zone:door
type GuideRow struct {
	Space, Title string
	Pages        []ShownWatched
}

// Said: what the row says of them all: "The wiki's guide changed",
// "Recipes: 3 guides changed".
func (g GuideRow) Said() string {
	if g.Space == "" {
		return "The wiki's guide changed"
	}
	return fmt.Sprintf("%s: %d %s changed", store.OneLine(g.Title), len(g.Pages), history.Plural(len(g.Pages), "guide"))
}

// GuideCount: how many spaces have guides with news for the request's user,
// the wiki's guide as one, once a request: GuideShown's rows, for the bell.
func (nw *News) GuideCount(rq *shared.Req) int {
	if rq.GuideNews == nil {
		news, _ := nw.guideNews(rq.Who(), rq)
		places := map[place.Place]bool{}
		for slug := range news {
			places[nw.PlaceOf(slug)] = true
		}
		n := len(places)
		rq.GuideNews = &n
	}
	return *rq.GuideNews
}

// GuideShown: the guides with news for the request's user, as Updates shows
// them, a row a space, the latest change first: of each guide what changed
// since they last looked, the last change alone where they never did. Who
// doesn't read a guide's past gets By "", DiffHref "" and Changes 0 of it.
// unread: the lines of what isn't known (guidesUnread), none where all is.
func (nw *News) GuideShown(rq *shared.Req) (rows []GuideRow, unread []string) {
	user := rq.Who()
	news, unread := nw.guideNews(user, rq)
	w := nw.WatchesOf(user.Name)
	in := map[place.Place][]ShownWatched{}
	for slug, c := range news {
		s := nw.shownChange(user, slug, c)
		s.Title, s.Folder = nw.shownTitle(slug)
		p := nw.PlaceOf(slug)
		if !nw.FindsPast(p, user) {
			s.By, s.DiffHref, s.Changes = "", "", 0
		} else if w.Seen[slug] != (shared.SeenAt{}) {
			s.sinceLooked(nw, w, user)
		}
		in[p] = append(in[p], s)
	}
	for p, pages := range in {
		row := GuideRow{Pages: pages}
		if !p.WikiGuide() {
			if row.Space, row.Title = p.LimitName(), nw.SpaceTitleTo(p, user); row.Title == "" {
				continue // taken off the space since guideNews
			}
		}
		slices.SortFunc(row.Pages, latestFirst)
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b GuideRow) int {
		return cmp.Or(latestFirst(a.Pages[0], b.Pages[0]), strings.Compare(a.Space, b.Space))
	})
	return rows, unread
}

// ReadGuides: the news of the guides shown is read by the request's user up
// to the change each was shown with (Mark read on a space's row of
// Updates): slug → its Sha. One made since that row was shown stays news. What they had seen before is
// kept for UnreadWatched. A change that isn't the page's, or is from before
// what they saw, reads nothing. An error, and nothing read, where the
// guide's history can't be read, or as ReadWatched's.
func (nw *News) ReadGuides(rq *shared.Req, shown map[string]string) error {
	news, _ := nw.guideNews(rq.Who(), rq)
	read := map[string]shared.SeenAt{}
	for slug, sha := range shown {
		c, ok := news[slug]
		if !ok {
			continue
		}
		at, err := nw.guideChange(slug, sha, c)
		if err != nil {
			return err
		}
		if at.Sha != "" {
			read[slug] = at
		}
	}
	rq.WatchNews, rq.GuideNews = nil, nil
	return nw.KeepWatches(rq.Who().Name, func(w *shared.Watched) bool {
		maps.DeleteFunc(read, func(slug string, at shared.SeenAt) bool { return at.At < w.Seen[slug].At })
		if len(read) == 0 {
			return false
		}
		back := keep(w, nw)
		for slug, at := range read {
			back.Seen[slug] = w.Seen[slug]
			w.Seen[slug] = at
		}
		return true
	})
}

// guideChange: the change sha of the guide slug, whose last one is c,
// as a look at it is kept; the zero SeenAt where none of its latest
// watchedLogMost is it.
func (nw *News) guideChange(slug, sha string, c history.LastCommit) (shared.SeenAt, error) {
	if sha == c.Sha {
		return shared.SeenAt{At: c.At, Sha: c.Sha}, nil
	}
	key := nw.PagePathKey(slug)
	if key == "" {
		return shared.SeenAt{}, fmt.Errorf("the file of %s couldn't be looked at", slug)
	}
	log, err := nw.GitLog(key, watchedLogMost)
	if err != nil {
		return shared.SeenAt{}, fmt.Errorf("the history of %s couldn't be read: %w", slug, err)
	}
	for _, e := range log {
		if string(e.Sha.ID) == sha {
			return shared.SeenAt{At: e.At, Sha: sha}, nil
		}
	}
	return shared.SeenAt{}, nil
}

// guidePart writes the mail's part of the guides: the lines of what couldn't
// be read, and a row a space with its guides that changed, those from before
// the last mail too, by name: a morning a guide alone changed sent none.
// link writes a link to a path of Zonewiki.
func (d digest) guidePart(b *strings.Builder, link func(path string)) {
	if len(d.Guides) == 0 && len(d.guidesUnread) == 0 {
		return
	}
	b.WriteString("\nGUIDES YOUR ASSISTANTS FOLLOW\n")
	for _, line := range d.guidesUnread {
		b.WriteString("\n  " + line + "\n")
	}
	for _, row := range d.Guides {
		b.WriteString("\n  " + row.Said() + "\n")
		for i, g := range row.Pages {
			if i == digestMost {
				fmt.Fprintf(b, "  and %d more\n", len(row.Pages)-i)
				break
			}
			b.WriteString("  " + g.Slug + ", ")
			if g.By != "" {
				b.WriteString("by " + g.By + " ")
			}
			b.WriteString("on " + g.At.Format("Jan 2, 15:04"))
			if !g.At.After(d.since) {
				b.WriteString(", not looked at yet")
			}
			b.WriteString("\n")
			link(mdtext.PathURL("page", g.Slug))
		}
	}
}
