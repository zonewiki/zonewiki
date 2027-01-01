// The news of the wiki's guide (Updates in docs/spec/navigation.md): its
// pages steer every user's assistant, so each user is told when someone
// else changed one, whether they watch it or not, and nobody can turn that
// off. The rule is the watched pages' (watch.go) without the watch, by the
// same look (Watched.Seen): one look reads both. Who doesn't read the
// guide's past (FindsPast) is told that it changed and when, never who
// changed it, how often, or what. A guide that is gone is not told.

package news

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared"
)

// guideUnreadSaid: the line where whether the guide changed isn't known, on
// Updates and in the morning's mail.
const guideUnreadSaid = "Whether the wiki's guide changed couldn't be read just now."

// guidesOf: the guides user is told of, by slug, each with its last commit,
// as the last commits are known (rq: the request that asks, nil for none).
// The one place that says which: what is new of them, who is named, the
// rows, the line, the mail and Mark read go over its pages. Every page is
// looked at by its name, as a guide's may be in any case. unread: some may
// be missing or old, as the last commits aren't known yet (LastCommitsNow)
// or those of a place with such a guide couldn't be read; said to who sees
// that guide alone.
func (nw *News) guidesOf(user access.Asker, rq *shared.Req) (pages map[string]history.LastCommit, unread bool) {
	guide := access.WikiGuideSlug()
	sees := nw.CanSee(user, guide)
	if !nw.LastCommitsNow(rq) {
		return nil, sees
	}
	// Before the last commits, as newsIn.
	unread = sees && slices.ContainsFunc(nw.LastCommitsUnread(), func(place string) bool { return shared.InFolder(guide, place) })
	pages = map[string]history.LastCommit{}
	nw.LastCommits.RLock()
	defer nw.LastCommits.RUnlock()
	for name, c := range nw.LastCommits.Pages {
		if slug, isPage := strings.CutSuffix(name, ".md"); isPage && nw.GuideTold(slug) && nw.CanSee(user, slug) {
			pages[slug] = c
		}
	}
	return pages, unread
}

// guideNews: the guides with news for user (guidesOf), by slug, each with
// its last commit: someone else's, after the one they last saw, and any
// where they never looked; what was known before is told still while
// unread. None, and nothing unread, in sharing mode, for who is no user,
// and without git. rq: nil for the morning's mail.
func (nw *News) guideNews(user access.Asker, rq *shared.Req) (news map[string]history.LastCommit, unread bool) {
	if !nw.MayWatch(user) || rq != nil && rq.Sharing || !nw.Cfg.Caps.History {
		return nil, false
	}
	w := nw.WatchesOf(user.Name)
	news, unread = nw.guidesOf(user, rq)
	maps.DeleteFunc(news, func(slug string, c history.LastCommit) bool {
		if !w.Unseen(user, slug, c.At, c.Sha, nw.CommitAuthor(c.Author), c.Email, history.CommitMark{Assistant: c.Assistant, With: c.With}) {
			return true
		}
		there, err := nw.PageThere(nil, slug)
		return err == nil && !there // one the store can't say it of stays
	})
	return news, unread
}

// GuideCount: how many pages of the wiki's guide have news for the
// request's user, once a request: GuideShown's rows.
func (nw *News) GuideCount(rq *shared.Req) int {
	if rq.GuideNews == nil {
		news, _ := nw.guideNews(rq.Who(), rq)
		n := len(news)
		rq.GuideNews = &n
	}
	return *rq.GuideNews
}

// GuideShown: the pages of the wiki's guide with news for the request's
// user, as Updates shows them, the latest change first: what changed since
// they last looked, the last change alone where they never did. Who doesn't
// read the guide's past gets By "", DiffHref "" and Changes 0. unread: the
// line that whether it changed isn't known, "" where it is.
func (nw *News) GuideShown(rq *shared.Req) (rows []ShownWatched, unread string) {
	user := rq.Who()
	news, lacks := nw.guideNews(user, rq)
	if lacks {
		unread = guideUnreadSaid
	}
	w := nw.WatchesOf(user.Name)
	for slug, c := range news {
		s := nw.shownChange(user, slug, c)
		s.Title, s.Folder = nw.shownTitle(slug)
		if !nw.FindsPast(nw.PlaceOf(slug), user) {
			s.By, s.DiffHref, s.Changes = "", "", 0
		} else if w.Seen[slug] != (shared.SeenAt{}) {
			s.sinceLooked(nw, w, user)
		}
		rows = append(rows, s)
	}
	slices.SortFunc(rows, latestFirst)
	return rows, unread
}

// ReadGuides: the news of the wiki's guide is read by the request's user
// up to the changes shown (Mark read on Updates): slug → its row's Sha. One
// made since that row was shown stays news. What they had seen before is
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

// guideChange: the change sha of the guide's page slug, whose last one is c,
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

// digestGuide: a page of the wiki's guide in the mail: who changed it last
// ("" for who may not know it, or where no one is named) and when; Older:
// before the last mail.
type digestGuide struct {
	Slug, By string
	At       time.Time
	Older    bool
}

// addGuide puts the guide's news for user into d. One from before the last
// mail too, by name: a morning the guide alone changed sent none.
func (nw *News) addGuide(d *digest, user access.Asker) {
	rows, unread := nw.GuideShown(&shared.Req{User: user})
	d.guideUnread = unread
	for _, s := range rows {
		d.Guide = append(d.Guide, digestGuide{s.Slug, s.By, s.At, !s.At.After(d.since)})
	}
}

// guidePart writes the mail's part of the wiki's guide: the line that it
// couldn't be read, and its pages that changed. link writes a link to a
// path of Zonewiki.
func (d digest) guidePart(b *strings.Builder, link func(path string)) {
	if len(d.Guide) == 0 && d.guideUnread == "" {
		return
	}
	b.WriteString("\nTHE WIKI'S GUIDE, WHICH YOUR ASSISTANTS FOLLOW\n")
	if d.guideUnread != "" {
		b.WriteString("\n  " + d.guideUnread + "\n")
	}
	for _, g := range d.Guide {
		b.WriteString("\n  " + g.Slug + ", changed ")
		if g.By != "" {
			b.WriteString("by " + g.By + " ")
		}
		b.WriteString("on " + g.At.Format("Jan 2, 15:04"))
		if g.Older {
			b.WriteString(", not looked at yet")
		}
		b.WriteString("\n")
		link(mdtext.PathURL("page", g.Slug))
	}
}
