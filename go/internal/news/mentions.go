// Mentions on pages (Mentions on pages in docs/spec/navigation.md): @name
// in a page's text tells that user, once, when a commit adds the name: on
// Updates (updates.go), by mail for who turned it on (notify.go), and in
// the morning's mail (digest.go). Found where every commit of a page is
// made (GitCommit), so the editor's Done, a section's edit and an
// assistant's write are told alike; a file changed on disk, an import and
// a write of many pages at once tell nobody. A mention is kept with what
// its user watches (Watched.Mentions), theirs alone, until they open the
// page or mark everything read.

package news

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// mentionMostPages: a commit that changes more pages than this tells
// nobody: a folder moved, a tag renamed, a text replaced in many pages is
// not someone writing to someone.
const mentionMostPages = 20

// pageTextNow: the text of the page whose file is rel ("/" between) as the
// store reads it now (Pages.Read), ok false when it isn't there or
// couldn't be read (logged): what reads it then tells and shows nothing of
// the page, never more.
func (nw *News) pageTextNow(rel string) (string, bool) {
	text, err := nw.pageReadNow(rel)
	return text, err == nil
}

// pageReadNow: pageTextNow with its error: content.IsNoPage where rel is
// no page or isn't there, any other where it couldn't be read (logged).
func (nw *News) pageReadNow(rel string) (string, error) {
	slug, isPage := strings.CutSuffix(rel, ".md")
	if !isPage {
		return "", fmt.Errorf("%s is no page: %w", rel, fs.ErrNotExist)
	}
	text, err := nw.PageText(nil, slug)
	if err != nil && !content.IsNoPage(err) {
		oplog.Logf("news: %s couldn't be read: %v", slug, err)
	}
	return text, err
}

// mentionable: the pages among a commit's changed paths (in the wiki, "/"
// between) that can tell of a mention: markdown files outside Zonewiki's own
// folders, as slugs by their paths.
func mentionable(changed []string) map[string]string {
	out := map[string]string{}
	for _, rel := range changed {
		slug, isPage := strings.CutSuffix(rel, ".md")
		first, _, _ := strings.Cut(rel, "/")
		if !isPage || strings.HasPrefix(first, ".") || strings.HasPrefix(first, "_") {
			continue
		}
		out[rel] = slug
	}
	return out
}

// TellCommit: what a commit git made tells (start's committed, under
// CommitMu): with Tells, who its pages name anew, and its parent didn't,
// is told (mentionsBefore, tellMentions).
func (nw *News) TellCommit(c store.Commit) {
	nw.tellOwedMentions()
	if !c.Tells {
		return
	}
	if pages, before, tells := nw.mentionsBefore(c.User, c.Changed, c.Parent); tells {
		nw.tellMentions(c.User, c.Sha, pages, before)
	}
}

// mentionsBefore: who the pages a commit changed named before it (their
// text in its parent, the commit HEAD was before it; nobody when it had
// none), for what the commit adds: all of them together, so a page that
// only moved names nobody anew. nil when the commit can tell nobody
// (nobody's write, a visitor's, too many pages).
func (nw *News) mentionsBefore(by string, changed []string, parent string) (pages map[string]string, before []string, tells bool) {
	s := nw.Settings()
	if by == "" || by == store.Visitor {
		return nil, nil, false
	}
	pages = mentionable(changed)
	if len(pages) == 0 || len(pages) > mentionMostPages {
		return nil, nil, false
	}
	// Only where a page names someone now: most commits read nothing more.
	named := false
	for rel := range pages {
		if named = nw.mayName(rel); named {
			break
		}
	}
	if !named {
		return nil, nil, false
	}
	for rel := range pages {
		if parent == "" {
			break // the first commit: nothing before
		}
		// A read that fails, for whatever reason, counts as nothing before (as on main).
		if text, ok := nw.GitShow(parent, filepath.Join(nw.Cfg.Data, rel)); ok {
			for _, name := range content.MentionedNames(text, s.CanBeTold) {
				if !slices.Contains(before, name) {
					before = append(before, name)
				}
			}
		}
	}
	return pages, before, true
}

// mayName: whether the page whose file is rel may name someone now: an
// "@" in its text, or a text that couldn't be read (tellMentions keeps
// it for a later commit).
func (nw *News) mayName(rel string) bool {
	text, err := nw.pageReadNow(rel)
	if err != nil {
		return !content.IsNoPage(err)
	}
	return strings.Contains(text, "@")
}

// tellMentions notes, after by's commit sha of pages, who their text names
// that before didn't name (mentionsBefore), for each who reads the page:
// in their own file, and by mail for who turned that on. Not for naming
// oneself.
func (nw *News) tellMentions(by, sha string, pages map[string]string, before []string) {
	nw.tellMentionsTried(by, sha, pages, before, 0)
}

// tellMentionsTried: tellMentions, its pages' texts read tries times
// before (tellOwedMentions); a page whose text can't be read is owed
// (oweMention), not taken as gone.
func (nw *News) tellMentionsTried(by, sha string, pages map[string]string, before []string, tries int) {
	s := nw.Settings()
	for _, rel := range tasksyntax.SortedKeys(pages) {
		slug := pages[rel]
		text, err := nw.pageReadNow(rel)
		switch {
		case content.IsNoPage(err):
			continue // the page went with this commit
		case err != nil:
			nw.oweMention(owedMention{by: by, sha: sha, rel: rel, slug: slug, before: before, tries: tries})
			continue
		}
		for _, name := range content.MentionedNames(text, s.CanBeTold) {
			if name == by || slices.Contains(before, name) || !nw.CanSee(access.AsUser(name), slug) {
				continue
			}
			nw.ChangeWatches(name, func(w *content.Watched) bool {
				if w.Mentions == nil {
					w.Mentions = map[string]content.PageMention{}
				}
				w.Mentions[slug] = content.PageMention{At: nw.Now().Unix(), By: by, Sha: sha}
				return true
			})
			if nw.Mails(s, name, "mentioned") {
				nw.pageMentionMail(s, name, by, slug)
			}
		}
	}
}

// mentionTries: how many commits' tells read a page whose text couldn't
// be read (oweMention) before its mentions are given up (logged).
const mentionTries = 5

// owedMention: a page of by's commit sha whose text couldn't be read when
// the commit was told (tellMentions): its mentions are told at a later
// commit (tellOwedMentions), before as the commit had it.
type owedMention struct {
	by, sha, rel, slug string
	before             []string
	tries              int
}

// oweMention: m is told at the next commit's tell, unless it was tried
// mentionTries times (logged). Kept by the process alone: a restart
// meanwhile loses it.
func (nw *News) oweMention(m owedMention) {
	if m.tries++; m.tries >= mentionTries {
		oplog.Logf("news: the mentions on %s of commit %s are given up: its text couldn't be read %d times", m.slug, m.sha, m.tries)
		return
	}
	nw.mentionsOwed.Lock()
	defer nw.mentionsOwed.Unlock()
	nw.mentionsOwed.of = append(nw.mentionsOwed.of, m)
}

// tellOwedMentions: the owed mentions (oweMention) told now; one whose
// page still can't be read is owed again.
func (nw *News) tellOwedMentions() {
	nw.mentionsOwed.Lock()
	owed := nw.mentionsOwed.of
	nw.mentionsOwed.of = nil
	nw.mentionsOwed.Unlock()
	for _, m := range owed {
		nw.tellMentionsTried(m.by, m.sha, map[string]string{m.rel: m.slug}, m.before, m.tries)
	}
}

// pageMentionMail: the mail about a mention on a page, sent in the
// background (a write doesn't wait for a mail server); a failure is logged.
func (nw *News) pageMentionMail(s *people.Settings, name, by, slug string) {
	title := mdtext.SlugDisplayName(slug)
	var b strings.Builder
	b.WriteString(by + " mentioned you on " + store.AppName + ", on this page:\n\n  " + store.OneLine(title) + "\n")
	if s.BaseURL != "" {
		b.WriteString("  " + s.BaseURL + mentionHref(slug, name) + "\n")
	}
	b.WriteString(MailFooter(s, "when someone mentions you"))
	to, subject, body := s.Users[name].Email, by+" mentioned you: "+store.OneLine(title), b.String()
	go func() {
		if err := nw.SendMail(nw.Cfg.Mail, to, subject, body); err != nil {
			oplog.Logf("mail to %s about a mention on %s: %v", name, slug, err)
		}
	}()
}

// mentionHref: the page slug, at the place that names name: the browser
// scrolls to the text and marks it (a text fragment; one that doesn't know
// them opens the page).
func mentionHref(slug, name string) string {
	return mdtext.PathURL("page", slug) + "#:~:text=%40" + name
}

// ShownMention: a mention as Updates and the morning's mail show it.
type ShownMention struct {
	Slug, Title, By, Href string
	At                    time.Time
	// On Updates (MentionsShown): the page's title in the place of its
	// name, the folder it is in, and what the text says where it names the
	// user (for a page they were told of, the line the teller wrote).
	Folder, Said string
	// Told: the teller wants them to see the page (Tell…, tell.go); Note:
	// the line they wrote with it.
	Told bool
	Note string
	nw   *News // the wiki it is of, whose clock says how long ago (Ago)
}

// Ago: when it was written, as a row says it ("2 hours ago").
func (m ShownMention) Ago() string { return m.nw.RelativeTime(m.At) }

// MentionsShown: user's mentions as Updates lists them: each with the
// page's title and folder, and the passage that names them.
func (nw *News) MentionsShown(user access.Asker) []ShownMention {
	out := nw.MentionsFor(user)
	for i := range out {
		m := &out[i]
		m.Title, m.Folder = nw.shownTitle(m.Slug)
		m.At = m.At.In(nw.Zone())
		if m.Told {
			m.Said = m.Note
		} else if text, ok := nw.pageTextNow(m.Slug + ".md"); ok {
			m.Said = mentionSaid(text, user.Name)
		}
	}
	return out
}

// mentionSaidMost: how long the passage of a mention is, in characters.
const mentionSaidMost = 240

// mentionSaid: what text says where it names name with @name: that line
// as plain text (no list mark, no heading's #, links as their text), cut
// to mentionSaidMost around the name. "" when it names them nowhere.
func mentionSaid(text, name string) string {
	masked, stash := mdtext.MaskCode(text)
	for _, line := range strings.Split(masked, "\n") {
		named := false
		for _, m := range tasklogic.MentionRE.FindAllStringSubmatch(strings.ToLower(line), -1) {
			named = named || m[1] == name
		}
		if !named {
			continue
		}
		said := mdtext.PlainHeading(strings.TrimLeft(mdtext.UnmaskCode(line, stash), "#>-*+ \t"))
		runes := []rune(strings.Join(strings.Fields(said), " "))
		if len(runes) <= mentionSaidMost {
			return string(runes)
		}
		// Around the name: it is what the reader looks for.
		at := max(0, strings.Index(strings.ToLower(string(runes)), "@"+name))
		from := max(0, len([]rune(string(runes)[:at]))-mentionSaidMost/2)
		to := min(len(runes), from+mentionSaidMost)
		out := strings.TrimSpace(string(runes[from:to]))
		if from > 0 {
			out = "…" + out
		}
		if to < len(runes) {
			out += "…"
		}
		return out
	}
	return ""
}

// MentionsFor: the mentions of user on pages they haven't opened since,
// the latest first: of pages that are there and that they see (a page
// moved or narrowed since tells nothing).
func (nw *News) MentionsFor(user access.Asker) []ShownMention {
	if user.Name == "" || user.Name == store.Visitor {
		return nil
	}
	var out []ShownMention
	for slug, m := range nw.WatchesOf(user.Name).Mentions {
		if !nw.CanSee(user, slug) {
			continue
		}
		// One that can't be looked at is left out, as one gone is (logged).
		if there, err := nw.PageThere(nil, slug); !there {
			if err != nil {
				oplog.Logf("news: whether %s is there couldn't be told: %v", slug, err)
			}
			continue
		}
		href := mentionHref(slug, user.Name)
		if m.Told { // the page, not a place in it
			href = mdtext.PathURL("page", slug)
		}
		out = append(out, ShownMention{nw: nw, Slug: slug, Title: mdtext.SlugDisplayName(slug), By: m.By,
			Href: href, At: time.Unix(m.At, 0), Told: m.Told, Note: m.Note})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].Slug < out[j].Slug
	})
	return out
}

// readMention: user opened the page slug: its mention of them is read.
func (nw *News) readMention(user, slug string) {
	if _, has := nw.WatchesOf(user).Mentions[slug]; !has {
		return
	}
	nw.ChangeWatches(user, func(w *content.Watched) bool {
		if _, has := w.Mentions[slug]; !has {
			return false
		}
		delete(w.Mentions, slug)
		return true
	})
}

// MarkMentionsRead: user's mentions on the pages slugs are read, all of
// theirs with none named, without the pages opened (Mark read and Mark all
// read on Updates). They are kept (MarkReadUndo), for UnreadMentions.
func (nw *News) MarkMentionsRead(user string, slugs ...string) {
	if len(nw.WatchesOf(user).Mentions) == 0 {
		return
	}
	nw.ChangeWatches(user, func(w *content.Watched) bool {
		if len(slugs) == 0 {
			slugs = tasksyntax.SortedKeys(w.Mentions)
		}
		changed := false
		for _, slug := range slugs {
			if m, has := w.Mentions[slug]; has {
				keep(w, nw).Mentions[slug] = m
				delete(w.Mentions, slug)
				changed = true
			}
		}
		return changed
	})
}

// UnreadMentions: the mentions on the pages slugs that user marked read
// without opening the pages are unread again; not one whose page has
// named them anew since.
func (nw *News) UnreadMentions(user string, slugs ...string) {
	nw.ChangeWatches(user, func(w *content.Watched) bool {
		if w.Read == nil {
			return false
		}
		changed := false
		for _, slug := range slugs {
			m, ok := w.Read.Mentions[slug]
			if !ok {
				continue
			}
			if _, anew := w.Mentions[slug]; !anew {
				if w.Mentions == nil {
					w.Mentions = map[string]content.PageMention{}
				}
				w.Mentions[slug] = m
			}
			delete(w.Read.Mentions, slug)
			changed = true
		}
		return changed
	})
}

// MentionChips: whether @name is shown as a chip to the request's reader,
// on the page slug: the name of a user who is told by it (CanBeTold, and
// sees the page), and whether it is the reader's own. On no page ("": a
// task's text) the name of a user a task can be given to, as a task's
// mentions go (mentionsOf). nil, so every name stays text, for an asker
// of no name and for a visitor: who isn't signed in isn't shown who the
// users are.
func (nw *News) MentionChips(rq *content.Req, slug string) func(name string) (chip, me bool) {
	if rq == nil || rq.Who().Name == "" || rq.Who().Name == store.Visitor {
		return nil
	}
	told := nw.MentionableOn(rq.Who(), slug, true)
	return func(name string) (bool, bool) {
		return slices.Contains(told, name), name == rq.Who().Name
	}
}

// MentionableOn: the users a text on the page slug can name, so that they
// are told, as user may know them: who sees the page and can be told, on
// no page ("") who a task can be given to. Nobody for a page user doesn't
// see. With self, user's own name too (it is shown as a chip; naming
// oneself tells nobody).
func (nw *News) MentionableOn(user access.Asker, slug string, self bool) []string {
	s := nw.Settings()
	if user.Name == "" || user.Name == store.Visitor {
		return nil
	}
	var names []string
	switch {
	case slug == "":
		names = s.AssignableUsers()
	case !nw.CanSee(user, slug):
		return nil
	default:
		names = slices.DeleteFunc(nw.PlaceSeers(nw.PlaceOf(slug)), func(name string) bool { return !s.CanBeTold(name) })
	}
	if !self {
		names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return name == user.Name })
	}
	return names
}
