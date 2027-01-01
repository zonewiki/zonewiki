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
	"time"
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
// its last commit: someone else's that isn't the one they last saw
// (Unseen), and any where they never looked. unread: the lines for what isn't known of them
// (guidesUnread); what was known before is told still meanwhile; news nil
// while no last commit is known. None, and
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
		return !w.Unseen(user, slug, c.Sha, nw.CommitAuthor(c.Author), c.Email, history.CommitMark{Assistant: c.Assistant, With: c.With})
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
// (ReadGuides). The first guidesListedMost are told in full (Listed); of the
// rest (Left) only that they are there.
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

// guidesListedMost: how many of a row's guides Updates lists and says more of
// than their last change, as each costs a look at its page and its history.
const guidesListedMost = 30

// Listed: the guides Updates lists in the row, the latest changes.
func (g GuideRow) Listed() []ShownWatched { return g.Pages[:min(len(g.Pages), guidesListedMost)] }

// Left: the row's guides past those, which Updates counts alone: without
// their titles, and with their last change alone. Mark read takes them too.
func (g GuideRow) Left() []ShownWatched { return g.Pages[len(g.Listed()):] }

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
		p := nw.PlaceOf(slug)
		in[p] = append(in[p], nw.shownChange(user, slug, c))
	}
	for p, pages := range in {
		row := GuideRow{Pages: pages}
		if !p.WikiGuide() {
			if row.Space, row.Title = p.LimitName(), nw.SpaceTitleTo(p, user); row.Title == "" {
				continue // taken off the space since guideNews
			}
		}
		slices.SortFunc(row.Pages, latestFirst)
		past := nw.FindsPast(p, user)
		for i := range row.Pages {
			s, listed := &row.Pages[i], i < guidesListedMost
			if listed {
				s.Title, s.Folder = nw.shownTitle(s.Slug)
			}
			if !past {
				s.By, s.DiffHref, s.Changes = "", "", 0
			} else if listed && w.Seen[s.Slug] != (shared.SeenAt{}) {
				s.sinceLooked(nw, w, user)
			}
		}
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
// kept for UnreadWatched. A change that isn't the page's reads nothing, nor
// does any of a guide whose last change they saw; else the row's is what they
// saw, so that a row shown long ago leaves more news, never less. Sent twice,
// the first counts. An error, and nothing read, where the
// guide's history can't be read, or as ReadWatched's.
func (nw *News) ReadGuides(rq *shared.Req, shown map[string]string) error {
	news, unread := nw.guideNews(rq.Who(), rq)
	if news == nil && len(unread) > 0 && len(shown) > 0 {
		return changesNotKnown()
	}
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
		maps.DeleteFunc(read, func(slug string, at shared.SeenAt) bool {
			return w.Seen[slug].Sha == news[slug].Sha || w.Seen[slug].Sha == at.Sha
		})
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

// WikiGuideNow: the wiki's guide as Connect an assistant names it: Href, its
// page; At: when it last changed, the zero time where that isn't known (no
// git, nothing committed, a history that can't be read); By: who changed it,
// "" for who doesn't read its past.
// Open to the doors as a type they show.
//
//zone:door
type WikiGuideNow struct {
	Href, By string
	At       time.Time
}

// WikiGuideFor: the wiki's guide for the request's user, nil where there is
// none, for who doesn't see it, and in sharing mode. Where whether there is
// one can't be told it is named: its page says what is wrong.
func (nw *News) WikiGuideFor(rq *shared.Req) *WikiGuideNow {
	user, slug := rq.Who(), access.WikiGuideSlug()
	if rq.Sharing || !nw.CanSee(user, slug) {
		return nil
	}
	if there, err := nw.PageThere(rq, slug); err == nil && !there {
		return nil
	}
	g := &WikiGuideNow{Href: mdtext.PathURL("page", slug)}
	if !nw.Cfg.Caps.History || !nw.LastCommitsNow(rq) ||
		slices.ContainsFunc(nw.LastCommitsUnread(), func(folder string) bool { return shared.InFolder(slug, folder) }) {
		return g
	}
	c, ok := nw.GuideCommits(func(s string) bool { return s == slug })[slug]
	if !ok {
		return g
	}
	g.At = time.Unix(c.At, 0).In(nw.Zone())
	if nw.FindsPast(nw.PlaceOf(slug), user) {
		g.By = nw.commitChangedBy(c, "") // the reader too, by their name
	}
	return g
}

// WikiGuideMayBe: the wiki's guide is there as the last commits in memory
// say, or whether it is isn't known (a history that can't be read): for the
// user menu, drawn on every page, so no store is asked for it. A guide put
// there or taken away by hand counts once that is committed. Without git the
// store is asked for that one page; where it can't say, the guide may be.
func (nw *News) WikiGuideMayBe(rq *shared.Req) bool {
	slug := access.WikiGuideSlug()
	if !nw.Cfg.Caps.History {
		there, err := nw.PageThere(rq, slug)
		return there || err != nil
	}
	there := func() bool {
		return len(nw.GuideCommits(func(s string) bool { return s == slug })) > 0
	}
	// The bell brought the last commits up to date for this page already.
	return there() || !nw.LastCommitsNow(rq) || there() ||
		slices.ContainsFunc(nw.LastCommitsUnread(), func(folder string) bool { return shared.InFolder(slug, folder) })
}

// guidePart writes the mail's part of the guides: the lines of what couldn't
// be read, and a row a space with its guides that changed, those from before
// the last mail too, by name: a morning a guide alone changed sent none.
// link writes a link to a path of Zonewiki.
func (d digest) guidePart(b *strings.Builder, link func(path string)) {
	if len(d.Guides) == 0 && len(d.guidesUnread) == 0 {
		return
	}
	b.WriteString("\nGUIDES FOR YOU AND YOUR ASSISTANTS\n")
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
