// Mentions on pages (Mentions on pages in docs/spec/navigation.md): @name
// in a page's text tells that user, once, when a commit adds the name: on
// Updates (updates.go), by mail for who turned it on (notify.go), and in
// the morning's mail (digest.go). Found where every commit of a page is
// made (GitCommit), so the editor's Done, a section's edit and an
// assistant's write are told alike; a file changed on disk, an import and
// a write of many pages at once tell nobody. A mention is kept with what
// its user watches (Watched.Mentions), theirs alone, until they open the
// page or mark everything read.

package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// mentionMostPages: a commit that changes more pages than this tells
// nobody: a folder moved, a tag renamed, a text replaced in many pages is
// not someone writing to someone.
const mentionMostPages = 20

// PageMention: a mention of a user on a page, in their watch file by the
// page's slug: when, by whom, and the commit that added the name.
type PageMention struct {
	At  int64  `json:"at"`
	By  string `json:"by"`
	Sha string `json:"sha,omitempty"`
	// Told: By told them of the page with Tell… (tell.go), not by naming
	// them in its text; Note: the line they wrote with it.
	Told bool   `json:"told,omitempty"`
	Note string `json:"note,omitempty"`
}

// namesIn: the users text names with @name, each once, in the text's
// order: those ok says yes to, not in code, not the @ of a mail address
// (tasklogic.MentionRE).
func namesIn(text string, ok func(name string) bool) []string {
	if !strings.Contains(text, "@") {
		return nil
	}
	masked, _ := mdtext.MaskCode(text)
	var out []string
	for _, m := range tasklogic.MentionRE.FindAllStringSubmatch(strings.ToLower(masked), -1) {
		if name := m[1]; !slices.Contains(out, name) && ok(name) {
			out = append(out, name)
		}
	}
	return out
}

// pageTextNow: the text of the wiki's file rel ("/" between) as it is on
// disk, ok false when it isn't there.
func (wk *Wiki) pageTextNow(rel string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
	return string(b), err == nil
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

// mentionsBefore: who the pages a commit changed named before it (their
// text in its parent, the commit HEAD was before it; nobody when it had
// none), for what the commit adds: all of them together, so a page that
// only moved names nobody anew. nil when the commit can tell nobody (no
// users, nobody's write, too many pages).
func (wk *Wiki) mentionsBefore(by string, changed []string, parent string) (pages map[string]string, before []string, tells bool) {
	s := wk.Settings()
	if s.Users == nil || by == "" || by == store.Visitor {
		return nil, nil, false
	}
	pages = mentionable(changed)
	if len(pages) == 0 || len(pages) > mentionMostPages {
		return nil, nil, false
	}
	// Only where a page names someone now: most commits read nothing more.
	named := false
	for rel := range pages {
		if text, ok := wk.pageTextNow(rel); ok && strings.Contains(text, "@") {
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
		// A read that fails, for whatever reason, counts as nothing before (as on main).
		if r := wk.RunGit("--literal-pathspecs", "show", parent+":"+rel); r.Code == 0 {
			for _, name := range namesIn(r.Stdout, s.CanBeTold) {
				if !slices.Contains(before, name) {
					before = append(before, name)
				}
			}
		}
	}
	return pages, before, true
}

// tellMentions notes, after by's commit sha of pages, who their text names
// that before didn't name (mentionsBefore), for each who reads the page:
// in their own file, and by mail for who turned that on. Not for naming
// oneself.
func (wk *Wiki) tellMentions(by, sha string, pages map[string]string, before []string) {
	s := wk.Settings()
	for _, rel := range tasksyntax.SortedKeys(pages) {
		slug := pages[rel]
		text, ok := wk.pageTextNow(rel)
		if !ok {
			continue // the page went with this commit
		}
		for _, name := range namesIn(text, s.CanBeTold) {
			if name == by || slices.Contains(before, name) || !wk.CanSee(access.AsUser(name), slug) {
				continue
			}
			wk.changeWatches(name, func(w *Watched) bool {
				if w.Mentions == nil {
					w.Mentions = map[string]PageMention{}
				}
				w.Mentions[slug] = PageMention{At: wk.Now().Unix(), By: by, Sha: sha}
				return true
			})
			if wk.mails(s, name, "mentioned") {
				wk.pageMentionMail(s, name, by, slug)
			}
		}
	}
}

// pageMentionMail: the mail about a mention on a page, sent in the
// background (a write doesn't wait for a mail server); a failure is logged.
func (wk *Wiki) pageMentionMail(s *Settings, name, by, slug string) {
	title := mdtext.SlugDisplayName(slug)
	var b strings.Builder
	b.WriteString(by + " mentioned you on " + store.AppName + ", on this page:\n\n  " + store.OneLine(title) + "\n")
	if s.BaseURL != "" {
		b.WriteString("  " + s.BaseURL + mentionHref(slug, name) + "\n")
	}
	b.WriteString(mailFooter(s, "when someone mentions you"))
	to, subject, body := s.Users[name].Email, by+" mentioned you: "+store.OneLine(title), b.String()
	go func() {
		if err := wk.SendMail(wk.Cfg.Mail, to, subject, body); err != nil {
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
	wk   *Wiki // the wiki it is of, whose clock says how long ago (Ago)
}

// Ago: when it was written, as a row says it ("2 hours ago").
func (m ShownMention) Ago() string { return m.wk.RelativeTime(m.At) }

// MentionsShown: user's mentions as Updates lists them: each with the
// page's title and folder, and the passage that names them.
func (wk *Wiki) MentionsShown(user access.Asker) []ShownMention {
	out := wk.MentionsFor(user)
	for i := range out {
		m := &out[i]
		m.Title, m.Folder = wk.shownTitle(m.Slug)
		m.At = m.At.In(wk.Zone())
		if m.Told {
			m.Said = m.Note
		} else if text, ok := wk.pageTextNow(m.Slug + ".md"); ok {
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
func (wk *Wiki) MentionsFor(user access.Asker) []ShownMention {
	if user.Name == "" || user.Name == store.Visitor || wk.Current.Load().Users == nil {
		return nil
	}
	var out []ShownMention
	for slug, m := range wk.WatchesOf(user.Name).Mentions {
		if !wk.CanSee(user, slug) || !pagefiles.Exists(filepath.Join(wk.Cfg.Data, filepath.FromSlash(slug+".md"))) {
			continue
		}
		href := mentionHref(slug, user.Name)
		if m.Told { // the page, not a place in it
			href = mdtext.PathURL("page", slug)
		}
		out = append(out, ShownMention{wk: wk, Slug: slug, Title: mdtext.SlugDisplayName(slug), By: m.By,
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
func (wk *Wiki) readMention(user, slug string) {
	if _, has := wk.WatchesOf(user).Mentions[slug]; !has {
		return
	}
	wk.changeWatches(user, func(w *Watched) bool {
		if _, has := w.Mentions[slug]; !has {
			return false
		}
		delete(w.Mentions, slug)
		return true
	})
}

// MarkMentionsRead: user's mentions on the pages slugs are read, all of
// theirs with none named, without the pages opened (Mark read and Mark all
// read on Updates). They are kept (readBack), for UnreadMentions.
func (wk *Wiki) MarkMentionsRead(user string, slugs ...string) {
	if len(wk.WatchesOf(user).Mentions) == 0 {
		return
	}
	wk.changeWatches(user, func(w *Watched) bool {
		if len(slugs) == 0 {
			slugs = tasksyntax.SortedKeys(w.Mentions)
		}
		changed := false
		for _, slug := range slugs {
			if m, has := w.Mentions[slug]; has {
				w.keep(wk).Mentions[slug] = m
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
func (wk *Wiki) UnreadMentions(user string, slugs ...string) {
	wk.changeWatches(user, func(w *Watched) bool {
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
					w.Mentions = map[string]PageMention{}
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
// mentions go (mentionsOf). nil, so every name stays text, without users
// and for a visitor: who isn't signed in isn't shown who the users are.
func (wk *Wiki) MentionChips(rq *Req, slug string) func(name string) (chip, me bool) {
	s := wk.Settings()
	if rq == nil || s.Users == nil || rq.Who().Name == "" || rq.Who().Name == store.Visitor {
		return nil
	}
	told := wk.MentionableOn(rq.Who(), slug, true)
	return func(name string) (bool, bool) {
		return slices.Contains(told, name), name == rq.Who().Name
	}
}

// MentionableOn: the users a text on the page slug can name, so that they
// are told, as user may know them: who sees the page and can be told, on
// no page ("") who a task can be given to. Nobody for a page user doesn't
// see. With self, user's own name too (it is shown as a chip; naming
// oneself tells nobody).
func (wk *Wiki) MentionableOn(user access.Asker, slug string, self bool) []string {
	s := wk.Settings()
	if s.Users == nil || user.Name == "" || user.Name == store.Visitor {
		return nil
	}
	var names []string
	switch {
	case slug == "":
		names = s.AssignableUsers()
	case !wk.CanSee(user, slug):
		return nil
	default:
		names = slices.DeleteFunc(wk.PlaceSeers(wk.PlaceOf(slug)), func(name string) bool { return !s.CanBeTold(name) })
	}
	if !self {
		names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return name == user.Name })
	}
	return names
}
