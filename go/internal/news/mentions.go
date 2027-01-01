// Mentions on pages (Mentions on pages in docs/spec/navigation.md): @name
// in a page's text tells that user, once, when a commit adds the name: on
// Updates (updates.go), by mail for who turned it on (notify.go), and in
// the morning's mail (digest.go). Found where every commit of a page is
// made (Land), so the editor's Done, a section's edit and an
// assistant's write are told alike; a file changed on disk, an import and
// a write of many pages at once tell nobody. A mention is kept with what
// its user watches (Watched.Mentions), theirs alone, until they open the
// page or mark everything read.

package news

import (
	"slices"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasks"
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
	slug, isPage := strings.CutSuffix(rel, ".md")
	if !isPage {
		return "", false
	}
	text, err := nw.PageText(nil, slug)
	if err != nil && !pages.IsNoPage(err) {
		oplog.Logf("news: %s couldn't be read: %v", slug, err)
	}
	return text, err == nil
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

// tellCommit: what a commit git made tells (start's committed, under
// CommitMu): with Tells, who its pages name anew, and its parent didn't,
// is told (mentionsBefore, tellMentions).
func (nw *News) tellCommit(c store.Commit) {
	if !c.Tells {
		return
	}
	if pages, before, tells := nw.mentionsBefore(c.User, c.Changed, string(c.Parent.ID)); tells {
		nw.tellMentions(c.User, string(c.Sha.ID), pages, before) // a page's mark: the bare id
	}
}

// mentionsBefore: who the pages a commit changed named before it (their
// text in its parent, the commit HEAD was before it; nobody when it had
// none), for what the commit adds: all of them together, so a page that
// only moved names nobody anew. nil when the commit can tell nobody
// (nobody's write, a visitor's, too many pages, or a page whose text
// before couldn't be read: the history failing, not "none there").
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
		if text, ok := nw.pageTextNow(rel); ok && strings.Contains(text, "@") {
			named = true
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
		text, err := nw.TextBefore(parent, rel)
		if err != nil {
			// Not known who it named: telling them again would mail a
			// mention twice. before is one pool over the commit's pages
			// (a moved page is both its names, and the commit doesn't say
			// which two), so the whole commit tells nothing.
			oplog.Logf("news: who %s named before %s couldn't be read, so the commit tells no mention: %v", rel, parent, err)
			return nil, nil, false
		}
		for _, name := range tasks.MentionedNames(text, s.CanBeTold) {
			if !slices.Contains(before, name) {
				before = append(before, name)
			}
		}
	}
	return pages, before, len(pages) > 0
}

// tellMentions notes, after by's commit sha of pages, who their text names
// that before didn't name (mentionsBefore), for each who reads the page:
// in their own file, and by mail for who turned that on. Not for naming
// oneself.
func (nw *News) tellMentions(by, sha string, pages map[string]string, before []string) {
	s := nw.Settings()
	for _, rel := range tasksyntax.SortedKeys(pages) {
		slug := pages[rel]
		text, ok := nw.pageTextNow(rel)
		if !ok {
			continue // the page went with this commit
		}
		for _, name := range tasks.MentionedNames(text, s.CanBeTold) {
			if name == by || slices.Contains(before, name) || !nw.CanSee(access.AsUser(name), slug) {
				continue
			}
			nw.ChangeWatches(name, func(w *shared.Watched) bool {
				if w.Mentions == nil {
					w.Mentions = map[string]shared.PageMention{}
				}
				w.Mentions[slug] = shared.PageMention{At: nw.Now().Unix(), By: by, Sha: sha}
				return true
			})
			if nw.Mails(s, name, "mentioned") {
				nw.pageMentionMail(s, name, nw.mentionBy(access.AsUser(name), slug, by), slug)
			}
		}
	}
}

// mentionBy: by, who wrote a mention on the page slug, as user, whom it
// names, is told it: "" where they don't read the page's past (FindsPast:
// the wiki's guide, to who is outside the main space), which says who
// changed it.
func (nw *News) mentionBy(user access.Asker, slug, by string) string {
	if !nw.FindsPast(nw.PlaceOf(slug), user) {
		return ""
	}
	return by
}

// mentionedYou: what a mention written by by says; "" names no one.
func mentionedYou(by string) string {
	if by == "" {
		return "You were mentioned"
	}
	return by + " mentioned you"
}

// pageMentionMail: the mail about a mention on a page, by by (mentionBy),
// sent in the background (a write doesn't wait for a mail server); a failure is logged.
func (nw *News) pageMentionMail(s *people.Settings, name, by, slug string) {
	title := mdtext.SlugDisplayName(slug)
	var b strings.Builder
	b.WriteString(mentionedYou(by) + " on " + store.AppName + ", on this page:\n\n  " + store.OneLine(title) + "\n")
	if s.BaseURL != "" {
		b.WriteString("  " + s.BaseURL + mentionHref(slug, name) + "\n")
	}
	b.WriteString(MailFooter(s, "when someone mentions you"))
	to, subject, body := s.Users[name].Email, mentionedYou(by)+": "+store.OneLine(title), b.String()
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
// By: who wrote it, "" to who doesn't read the page's past (mentionBy).
// Open to the doors as a type they show.
//
//zone:door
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
		} else {
			m.By = nw.mentionBy(user, slug, m.By) // who told them meant to be known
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
	nw.ChangeWatches(user, func(w *shared.Watched) bool {
		if _, has := w.Mentions[slug]; !has {
			return false
		}
		delete(w.Mentions, slug)
		return true
	})
}

// MarkMentionsRead: user's mentions on the pages slugs are read, without
// the pages opened (Mark read and Mark all read on Updates). They are kept (MarkReadUndo), for UnreadMentions. An
// error where that couldn't be written (KeepWatches).
func (nw *News) MarkMentionsRead(user string, slugs ...string) error {
	return nw.KeepWatches(user, func(w *shared.Watched) bool {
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
// named them anew since. An error as MarkMentionsRead's.
func (nw *News) UnreadMentions(user string, slugs ...string) error {
	return nw.KeepWatches(user, func(w *shared.Watched) bool {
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
					w.Mentions = map[string]shared.PageMention{}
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
func (nw *News) MentionChips(rq *shared.Req, slug string) func(name string) (chip, me bool) {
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
// oneself tells nobody). Nobody for who can't sign in (any more:
// AccountGone). Who sees the page and its people are of one set of
// settings, that user is asked under (SettingsUnder).
func (nw *News) MentionableOn(user access.Asker, slug string, self bool) []string {
	s, p := nw.SettingsUnder(user), nw.PlaceOf(slug)
	user.Under = s
	if user.Name == "" || user.Name == store.Visitor || access.AccountGone(s, user.Name) {
		return nil
	}
	var names []string
	switch {
	case slug == "":
		names = s.AssignableUsers()
	case !nw.Sees(p, user):
		return nil
	default:
		names = nw.SeersAmong(s, p, slices.DeleteFunc(tasksyntax.SortedKeys(s.Users), func(name string) bool { return !s.CanBeTold(name) }))
	}
	if !self {
		names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return name == user.Name })
	}
	return names
}
