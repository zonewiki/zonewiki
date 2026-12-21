// The links that follow a page that moves (Who commits the links in
// docs/spec/editor.md): the markdown links of a text found and replaced,
// every link to a renamed page or one a note was appended to re-pointed
// on pages and in tasks wherever its readers see where it went
// (RewritePageLinks, LinksInto), a moved page's own links re-based
// (RebaseLinks), the files written apart by place and committed
// (RepointedApart in placelanding.go, landTheirs in movelanding.go), and
// what kept a link from following (LinksLeft, Partly). What moves the
// pages is in pages.go and pageops*.go, what lands them placelanding.go.

package pages

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/storage"
)

// mdLinkRewriteRE: a markdown link, the prefix, the href up to any #anchor,
// ?query or title, and the rest inside the parentheses. Not an image's:
// RE2 has no lookbehind (?<!!): mdLinks checks for the "!".
var mdLinkRewriteRE = regexp.MustCompile(`^(\[[^\]]*\]\()(` + pagefiles.NotSpace + `+)([^)]*\))`)

// mdLinkMatch is a markdown link found by mdLinks: its byte range and groups.
type mdLinkMatch struct {
	start, end         int
	prefix, href, rest string
}

// mdLinks finds the markdown links (not images) in text: from each "["
// not after "!", leftmost
// first, going on after a match's end.
func mdLinks(text string) []mdLinkMatch {
	var out []mdLinkMatch
	for i := 0; i < len(text); {
		j := strings.IndexByte(text[i:], '[')
		if j < 0 {
			break
		}
		i += j
		if i > 0 && text[i-1] == '!' {
			i++
			continue
		}
		m := mdLinkRewriteRE.FindStringSubmatchIndex(text[i:])
		if m == nil {
			i++
			continue
		}
		out = append(out, mdLinkMatch{i, i + m[1], text[i+m[2] : i+m[3]], text[i+m[4] : i+m[5]], text[i+m[6] : i+m[7]]})
		i += m[1]
	}
	return out
}

// replaceMdLinks rewrites each markdown link with fn (its text as written
// when fn returns it unchanged).
func replaceMdLinks(text string, fn func(m mdLinkMatch) string) string {
	var b strings.Builder
	last := 0
	for _, m := range mdLinks(text) {
		b.WriteString(text[last:m.start])
		b.WriteString(fn(m))
		last = m.end
	}
	b.WriteString(text[last:])
	return b.String()
}

// MdLinkMisses: the markdown links in content (code aside), a text read
// from f, that lead to no page: each link as written → the rel it
// resolves to (place.ResolveHref), "" where f refuses an href that names
// a page ("../x" above its space's top), reported by its text with
// nothing asked. A rel is asked of sees first, and one it refuses is left
// out whether or not a page is there; isPage is asked only of a rel sees.
// External links, anchors, folders (a trailing /), files (another
// extension), hrefs that name nothing ("/page/", ".md") and Zonewiki's own
// _folders and views (the first name inside the space) are not checked.
func MdLinkMisses(content string, f place.From, sees, isPage func(rel string) bool) map[string]string {
	text, _ := mdtext.MaskCode(content)
	misses := map[string]string{}
	for _, m := range mdLinks(text) {
		href := m.href
		if !PageHref(href) {
			continue
		}
		target, _, ok := place.ResolveHref(f, href)
		inner, _ := place.InnerRel(f, target)
		switch {
		case !ok:
			misses[text[m.start:m.end]] = ""
		case strings.HasPrefix(inner, "_"):
			// Zonewiki's own folders and views
		case sees(target) && !isPage(target):
			misses[text[m.start:m.end]] = target
		}
	}
	return misses
}

// PageHref: a markdown link's href (up to any #anchor, ?query or
// title) may name a page, as MdLinkMisses checks one: "/page/<rel>" or a
// relative path to a page's file ("x.md") or its name ("x"). Not an
// external link, an anchor, another path from the top, a folder (a
// trailing /), a file of another extension, an href that names nothing
// ("/page/", ".md") nor "/page/_…" (Zonewiki's own views).
func PageHref(href string) bool {
	switch {
	case href == "/page/" || strings.HasPrefix(href, "/page/_"):
		return false
	case strings.HasPrefix(href, "/page/"):
		return true
	case pagefiles.HasAnyPrefix(href, "http://", "https://", "//", "/", "#") || strings.Contains(href, ":") || strings.HasSuffix(href, "/"):
		return false
	case strings.HasSuffix(href, ".md"):
		return !namesNothing(strings.TrimSuffix(href, ".md"))
	}
	return !strings.Contains(href[strings.LastIndex(href, "/")+1:], ".") // and "." or ".." last: a bare href names something
}

// namesNothing: a relative path with no name in it, only "", "." and
// ".." (MdLinkMisses: "../.md"): it leads to no page in either layout.
func namesNothing(p string) bool {
	for name := range strings.SplitSeq(p, "/") {
		if name != "" && name != "." && name != ".." {
			return false
		}
	}
	return true
}

// RewritePageLinks points every link to oldSlug in text at newSlug. With a
// section (a heading's text), links without an #anchor of their own point
// at that heading of newSlug (a note appended to a page is that
// section now). Wikilinks and markdown links (relative, .md, /page/) keep
// their style, anchor and title; links resolve from source and are
// written from it (LinksFrom: place.ResolveLink's candidates,
// place.ResolveHref; place.LinkFor, place.HrefFor). Code is left alone.
// A wikilink that names its page keeps its words where not every reader
// of source sees newSlug (keepWords).
func (pg *Pages) RewritePageLinks(text, oldSlug, newSlug, source, section string) string {
	return pg.rewriteLinksSeenBy(pg.Settings(), text, oldSlug, newSlug, pg.LinksFrom(source), section, pg.PlaceOf(source), false)
}

// rewriteLinksSeenBy: RewritePageLinks for a text whose links resolve
// from f and that those who see readers' place read, which needn't be a
// page's: a task's (TaskReaders, taskLinksFrom); who sees which place
// asked under s (a move's: its mover's, SettingsUnder). A wikilink is
// re-pointed where any rel it may name (place.LinkCandidates, no page
// asked) is oldSlug; a link f can't write newSlug for stays as written,
// and so does every link from the zero From and an embed, which names no
// page (Kinds.IsEmbed; inTask: the text is a task's).
func (pg *Pages) rewriteLinksSeenBy(s *people.Settings, text, oldSlug, newSlug string, f place.From, section string, readers place.Place, inTask bool) string {
	text, stash := mdtext.MaskCode(text)
	text = mdtext.WikilinkRE.ReplaceAllStringFunc(text, func(m string) string {
		l := mdtext.ParseWikilink(m)
		page := strings.TrimSpace(l.Page)
		if pg.Kinds.IsEmbed(m, inTask) || !slices.Contains(place.LinkCandidates(f, page), oldSlug) {
			return m
		}
		link := place.LinkFor(f, page, newSlug) // "/"-led where page was (mdtext.TopLink)
		if link == "" {
			return m
		}
		l.Page = newSlug
		if !l.HasSection && section != "" {
			l.Section, l.HasSection = section, true
		}
		l = pg.keepWords(s, l, m, readers) // judged by the rel, then written
		l.Page = link
		return l.String()
	})
	anchor := ""
	if section != "" {
		anchor = "#" + render.SectionAnchor(section)
	}
	text = replaceMdLinks(text, func(m mdLinkMatch) string {
		rest := m.rest
		if !strings.HasPrefix(rest, "#") {
			rest = anchor + rest
		}
		target, form, ok := place.ResolveHref(f, m.href)
		if !ok || target != oldSlug {
			return text[m.start:m.end]
		}
		href := place.HrefFor(f, newSlug, form)
		if href == "" {
			return text[m.start:m.end]
		}
		return m.prefix + href + rest
	})
	return mdtext.UnmaskCode(text, stash)
}

// taskLinksFrom: the From a task's text of owner's files resolves its
// links from: its owner's space (place.OwnerSpace), under the wiki's
// layout as it is now; under OneStore the wiki's top, as before. The
// zero From, which re-points none, for an owner of no space.
func (pg *Pages) taskLinksFrom(owner access.Owner) place.From {
	key, _ := place.OwnerSpace(owner)
	return place.FromSpace(pg.Store.Layout(), key)
}

// referenceWrites: what a note's append writes of the pages whose links to
// oldSlug follow it (to a section of newSlug: RewritePageLinks): each such
// page with its links re-pointed, from the text over gives it where it
// gives one (the page appended to; nil: the note, gone), for the append's
// landings; the stamp each page read was read at (at, by path), which
// its write expects; and the pages that couldn't be read. Only the pages of the places into
// says yes to are rewritten (LinksInto), and of those no guide user
// doesn't write (GuideRefused): its link stays. The tasks' links follow
// by taskReferences.
func (pg *Pages) referenceWrites(user access.Asker, into func(place.Place) bool, oldSlug, newSlug, section string, over map[string]*string) ([]pagefiles.FileWrite, map[string]storage.Stamp, []error) {
	var files []pagefiles.FileWrite
	at := map[string]storage.Stamp{}
	pages, errs := pg.relinkPages()
	for _, p := range pages {
		given, ok := over[p.Path]
		if !into(pg.PlaceOf(p.Slug)) || !ok && pg.GuideRefused(user, p.Slug) {
			continue
		}
		content := access.Deref(given)
		if ok && given == nil {
			continue
		}
		if !ok {
			var err error
			if content, at[p.Path], err = pg.PageStore().Read(context.Background(), p.Slug); err != nil {
				errs = append(errs, &pagefiles.FileErr{Path: p.Path, Err: err})
				continue
			}
		}
		if n := pg.RewritePageLinks(content, oldSlug, newSlug, p.Slug, section); n != content {
			files = append(files, pagefiles.FileWrite{Path: p.Path, Text: &n, MayFail: true})
		}
	}
	return files, at, errs
}

// relinkPages: every page, for a re-pointing of the links in them (the
// store's listing of the whole wiki), and an error where the listing
// skipped an entry or failed (errPagesUnlisted): links there may be left,
// which the caller tells (linkErrors) without naming the entry, which may
// be in a place user doesn't see; the log names it.
func (pg *Pages) relinkPages() ([]pagefiles.PageFile, []error) {
	pg.PageWalks.Add(1)
	var out []pagefiles.PageFile
	err := pg.PageStore().Names(context.Background(), storage.Whole(), func(slug string) bool {
		out = append(out, pg.PageFile(slug))
		return true
	})
	if err != nil {
		oplog.Logf("re-pointing links: %v", err)
		return out, []error{errPagesUnlisted}
	}
	return out, nil
}

// errPagesUnlisted: a re-pointing whose listing of the pages skipped an
// entry or failed: links there may be left (relinkPages).
var errPagesUnlisted = errors.New("not every page could be listed")

// taskReferences: how the links to oldSlug are rewritten in the tasks of
// the places into says yes to (to a section of newSlug, as
// ReferenceWrites the pages'; LinksInto), for a page's move (taskRewrite).
func (pg *Pages) taskReferences(into func(place.Place) bool, oldSlug, newSlug, section string) func(owner access.Owner, text string) string {
	return func(owner access.Owner, text string) string {
		readers := pg.TaskReaders(owner)
		if !into(readers) {
			return text
		}
		return pg.rewriteLinksSeenBy(pg.Settings(), text, oldSlug, newSlug, pg.taskLinksFrom(owner), section, readers, true)
	}
}

// linksInto: whether the links to moved pages (old → new slug) follow
// on the pages and in the tasks of a place: every reader of the place
// sees where the pages are now (Within each place they enter: one, for
// every move Zonewiki makes), so a link written there tells no reader of
// a place they don't see. A rename inside the main space follows in every
// user's personal space and in each space whose members all see the main
// space; a move into a space in it and in the personal spaces of who is
// in it, not in the space the page left. The mover's own personal space,
// which only they read, follows too. The rewrite is Zonewiki's, wherever
// a link follows: what the mover doesn't write is committed in
// Zonewiki's name, not theirs (landTheirs); but a narrowed
// connection's (ReachesLess) goes only into the places it sees: it
// writes nowhere its user didn't give it. A guide the mover doesn't
// write keeps its link (GuideRefused, asked by the callers).
// Nothing is written where no one reads (ReadByNoOne). Elsewhere the links keep the old address
// (docs/spec/spaces.md, What a move does to links). Each place is asked
// once per move.
func (pg *Pages) linksInto(mover access.Asker, moves map[string]string) func(place.Place) bool {
	var to []place.Place
	for _, n := range moves {
		if p := pg.PlaceOf(n); !slices.Contains(to, p) {
			to = append(to, p)
		}
	}
	return pg.FollowsInto(mover, to)
}

// keepWords: l, a wikilink m re-pointed, with the words m showed as its
// label when it has none and not everyone who sees readers' place (where
// the link is written) sees its new page: to them a link to a page they
// don't see is plain text (wikilinker), which would otherwise be its new
// path, a page's name in a place they don't see (a page moved into a
// group's folder, or renamed there). Asked under s (rewriteLinksSeenBy).
func (pg *Pages) keepWords(s *people.Settings, l mdtext.Wikilink, m string, readers place.Place) mdtext.Wikilink {
	if l.HasLabel || s.WithinIn(readers, pg.PlaceOf(l.Page)) {
		return l
	}
	_, _, words := mdtext.SplitWikilink(m[2 : len(m)-2])
	l.Label, l.HasLabel = words, true
	return l
}

// TaskReaders: the place of those who see the tasks of owner's files: a
// user's private ones, a group's, or the shared ones (everyone's)
// (OwnerPlace).
func (pg *Pages) TaskReaders(owner access.Owner) place.Place { return pg.OwnerPlace(owner) }

// placesOf: the places of the slugs, each once (RepointedApart's to).
func (pg *Pages) placesOf(slugs ...string) []place.Place {
	var out []place.Place
	for _, s := range slugs {
		if p := pg.PlaceOf(s); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// moreLinksLeft: the LinksLeft among left (linkErrors', landTheirs':
// the places whose landing failed, oldCopiesKept's; nil for none) as one
// that says them all; nil where none is one.
func moreLinksLeft(left ...error) error {
	var m *LinksLeft
	for _, err := range left {
		l := (*LinksLeft)(nil)
		switch {
		case !errors.As(err, &l):
		case m == nil:
			m = l
		default:
			m = &LinksLeft{err: errors.Join(m.err, l.err), left: m.left || l.left, uncommitted: m.uncommitted || l.uncommitted,
				oldLeft: m.oldLeft || l.oldLeft, oldNotWhole: m.oldNotWhole || l.oldNotWhole, oldPending: m.oldPending || l.oldPending, oldUnknown: m.oldUnknown || l.oldUnknown, oldAt: cmp.Or(m.oldAt, l.oldAt)}
		}
	}
	if m == nil {
		return nil
	}
	return m
}

// linkErrors: what failed while links were re-pointed (nil: nothing), as
// LinksLeft: the move itself is done and committed, the links that were
// re-pointed with it or in Zonewiki's commits, the others still point at
// the old name. Each failure is logged; user is told only of those on a
// file of a place they see (pagefiles.FileErr), as of Zonewiki's commits that
// fail (landTheirs): of one where they don't, their being told would
// say that a page or a task there linked.
func (pg *Pages) linkErrors(user access.Asker, errs []error) error {
	var told []error
	for _, err := range leafErrors(errs) {
		oplog.Logf("re-pointing links: %v", err)
		var f *pagefiles.FileErr
		if errors.As(err, &f) {
			if rel, ok := pg.WikiRel(f.Path); ok {
				if p, _ := pg.PlaceOfFile(rel); !pg.Sees(p, user) {
					continue
				}
			}
		}
		told = append(told, err)
	}
	if len(told) == 0 {
		return nil
	}
	return &LinksLeft{err: errors.Join(told...), left: true}
}

// leafErrors: errs with each errors.Join taken apart, nils left out.
func leafErrors(errs []error) []error {
	var out []error
	for _, err := range errs {
		if j, ok := err.(interface{ Unwrap() []error }); ok {
			out = append(out, leafErrors(j.Unwrap())...)
		} else if err != nil {
			out = append(out, err)
		}
	}
	return out
}

// LinksLeft: a move is done, but not every link to it could be re-pointed
// (a page or a task file that can't be read or written, in a place its
// reader sees: linkErrors), or, of a move across stores, an old copy is
// still at its old name (oldCopiesKept). Not a failure: the routes go on
// as after a move (it is logged), the MCP tools say so (partly). What it
// says names no file: which it is, and why, is for Zonewiki's log alone
// (ErrLogDetail); only an old copy's place, the move's own old name the
// mover gave (oldAt), is said. As an error it says only that links were left (left),
// that links re-pointed in a place its reader sees aren't committed yet
// (uncommitted: landTheirs), that an old copy was kept, as it changed
// meanwhile or a write beside the new failed (oldLeft: the page twice
// until the mover removes the old copy; oldNotWhole for the latter, the
// old copy then maybe the only one of a file), that an old copy is taken away
// at the next start (oldPending), that whether it is taken away can't
// be told (oldUnknown: the move's intent unreadable), or several of
// these.
type LinksLeft struct {
	err                             error
	left, uncommitted               bool
	oldLeft, oldPending, oldUnknown bool
	oldNotWhole                     bool
	oldAt                           string
}

func (e *LinksLeft) Error() string {
	var said []string
	for _, w := range []struct {
		on   bool
		said string
	}{
		{e.left, "not every link to it could be re-pointed (check_links finds them)"},
		{e.uncommitted, "links to it are re-pointed on pages you see but not committed yet (Uncommitted lists them)"},
		{e.oldLeft, fmt.Sprintf("its old copy is still at “%s”, as it changed meanwhile or a write beside it failed: check it, and remove it there", e.oldAt)},
		{e.oldPending, fmt.Sprintf("its old copy at “%s” is taken away at Zonewiki's next start", e.oldAt)},
		{e.oldUnknown, fmt.Sprintf("whether its old copy at “%s” is taken away can't be told: check it after Zonewiki's next start", e.oldAt)},
	} {
		if w.on {
			said = append(said, w.said)
		}
	}
	if len(said) == 0 {
		return "not every link to it could be re-pointed (check_links finds them)"
	}
	return strings.Join(said, "; ")
}

// OldCopy: the old name of the copy err's move across stores kept
// (LinksLeft's oldAt), and whether the next start takes it away
// (oldPending) or it stays for the mover to remove (oldLeft); "" where
// err kept none. The web doors say it in fixed words (oldCopyNote).
func OldCopy(err error) (at string, pending bool) {
	if l := (*LinksLeft)(nil); errors.As(err, &l) && (l.oldLeft || l.oldPending) {
		return l.oldAt, l.oldPending && !l.oldLeft
	}
	return "", false
}

// OldCopiesKept: whether the move err answered, across stores, kept an
// old copy at its old name for good (left: it changed meanwhile, or a
// write beside the new failed, notWhole: the latter, so the old copy may
// be the only one of a file), until the next start (pending), or
// kept as far as can be told (unknown), with links left or with its own
// commit failed (madeKeepingOld) alike: what goes on to remove the old
// place (a space's end) stops there.
func OldCopiesKept(err error) (left, notWhole, pending, unknown bool) {
	var l *LinksLeft
	if m := (*madeKeptOld)(nil); errors.As(err, &m) {
		l = m.old
	} else if !errors.As(err, &l) {
		return false, false, false, false
	}
	return l.oldLeft, l.oldNotWhole, l.oldPending, l.oldUnknown
}

// madeKeptOld: a move made but not committed (made: WrittenAnyway) that
// kept an old copy too (old: oldCopiesKept). To every door it is made,
// as made says and unwraps; only OldCopiesKept finds old, so no door
// takes it for links left alone (Partly).
type madeKeptOld struct {
	made error
	old  *LinksLeft
}

// Error: what made says, the move made and not committed.
func (e *madeKeptOld) Error() string { return e.made.Error() }

// Unwrap: made, for pagefiles.WrittenAnyway and errors.Is.
func (e *madeKeptOld) Unwrap() error { return e.made }

// madeKeepingOld: made, a move made but not committed, carrying old,
// the old copies it kept (oldCopiesKept; nil: none, made as it is).
func madeKeepingOld(made, old error) error {
	var l *LinksLeft
	if !errors.As(old, &l) {
		return made
	}
	return &madeKeptOld{made: made, old: l}
}

// Unwrap: what kept a link from being re-pointed, for errors.As and the log
// (ErrLogDetail).
func (e *LinksLeft) Unwrap() error { return e.err }

// ErrLogDetail: err as the log says it: links left with what failed and
// where, anything else as it says itself.
func ErrLogDetail(err error) string {
	if l := (*LinksLeft)(nil); errors.As(err, &l) {
		return l.Error() + ": " + l.err.Error()
	}
	return err.Error()
}

// Partly: err without the links a move left (said in note; each failure
// is logged where it is found: linkErrors, landTheirs); the error it
// is otherwise.
func Partly(err error) (note string, _ error) {
	var l *LinksLeft
	if errors.As(err, &l) {
		return "\nNote: " + l.Error() + ".", nil
	}
	return "", err
}

// RebaseLinks re-points the links in text, written by page source, for a
// page now at newSource and for pages that moved (moves: old → new slug).
// Links resolve from source and are written from newSource (LinksFrom:
// place.ResolveHref, place.LinkCandidates; place.HrefFor, place.LinkFor).
// Every link still reaches the same page or file from where the page is
// now where every reader of where it is now sees the target's place
// (seenFrom); wikilinks name pages from their space's top, so only their
// targets change, and under SpaceStores a bare one of a page moved to
// another space names its old space ("/dev/x"). Where they don't all see
// it, a page that crosses writes no space's name (under SpaceStores; under
// OneStore a wikilink keeps its words, keepWords, as before): a wikilink becomes its
// words (plainLabel), a relative href leads to no page there (refusedAt),
// both listed in plain, as written, in the order of the text, which the
// move's question names and its yes is to (moveAsk, MoveWithLinks); a
// page that stays keeps such a link as written. Relative links to uploads
// stay as written: a moved page's are re-pointed by TakenText in the same
// pass (uploadHrefLeft).
func (pg *Pages) RebaseLinks(text, source, newSource string, moves map[string]string) (string, []string) {
	return pg.rebaseLinks(pg.Settings(), text, source, newSource, moves)
}

// rebaseLinks: RebaseLinks, who sees which place asked under s (a move's:
// its mover's, SettingsUnder). Under SpaceStores every destination the
// render reads is walked (WalkFormatLinks: one in angle brackets, a
// reference definition's, a raw-HTML link's; an escaped wikilink, words
// there, left), so none keeps a relative href that names another page
// from the new folder; under OneStore only inline links, as before
// (WalkLinks).
func (pg *Pages) rebaseLinks(s *people.Settings, text, source, newSource string, moves map[string]string) (string, []string) {
	from, to := pg.LinksFrom(source), pg.LinksFrom(newSource)
	readers := pg.PlaceOf(newSource)
	var plain []string
	// link: the wikilink m rebased, and whether written as its label.
	link := func(m string) (string, bool) {
		l := mdtext.ParseWikilink(m)
		page := strings.TrimSpace(l.Page)
		if mdtext.TaskEmbed(page) { // the kinds' rewrite (movedText, noteLinksFiled's caller) keeps its lists
			return m, false
		}
		rel, ok := rebasedRel(from, to, page, moves)
		if !ok {
			return m, false
		}
		written := page
		if to.Layout() == place.OneStore {
			written = strings.TrimPrefix(page, "/") // written bare, as before: from the top either way there
		}
		link := place.LinkFor(to, written, rel)
		switch {
		case link == "":
			return m, false
		case to.Layout() != place.SpaceStores: // as before: its words kept where not all see it
			l.Page = rel
			l = pg.keepWords(s, l, m, readers)
		case !seenFrom(s, readers, pg.PlaceOf(rel)) && source == newSource:
			return m, false // a page that stays: its old name kept
		case !seenFrom(s, readers, pg.PlaceOf(rel)):
			plain = append(plain, m)
			_, _, words := mdtext.SplitWikilink(m[2 : len(m)-2])
			return plainLabel(words), true
		}
		l.Page = link
		return l.String(), false
	}
	href := func(href string) (string, bool) {
		out, ok, unseen := pg.rebasedHref(s, from, to, source, newSource, href, moves)
		if unseen {
			plain = append(plain, href)
		}
		return out, ok
	}
	if pg.Layout() != place.SpaceStores {
		return WalkLinks(text, func(m string) string { out, _ := link(m); return out }, href), plain
	}
	// An HTML attribute's href AttrHref can't write stays as written: a
	// page's path with "../" or "/page/" before it always can be. An
	// embed written as its label loses its "!" (its label, as any link's).
	embedded := func(m string, embed bool) (string, bool) {
		out, asLabel := link(m)
		if embed && !asLabel {
			return "!" + out, false
		}
		return out, asLabel
	}
	return walkFormatLinks(text, embedded, href, func(string) {}), plain
}

// seenFrom: whether every reader of readers (where a link is written)
// sees there (its target's place), asked under s: the same place, or one
// whose list takes in all of readers' (WithinIn). Not where it can't be
// known or nobody reads there: no settings, an ended space or one whose
// file can't be read (TasksClosed), a place without a list.
func seenFrom(s *people.Settings, readers, there place.Place) bool {
	if there == readers {
		return true
	}
	if s == nil || s.TasksClosed(there) || s.TasksClosed(readers) {
		return false
	}
	return s.WithinIn(readers, there)
}

// plainLabelMarks: the ASCII punctuation that may open or close what the
// render reads, "(" too (a markdown link's destination where a "[..]"
// is just before); the rest (,;?'"/%) opens nothing in a label's words.
const plainLabelMarks = "\\!#$&()*+-.:<=>@[]^_`{|}~"

// plainLabel: a wikilink's words written as the page's text, so they show
// as its characters wherever the link was (render.renderLabel showed its
// HTML as text): each mark of plainLabelMarks backslash-escaped, the
// backslash too, which CommonMark renders as the mark itself. So nothing
// in them opens a block where the link started a line (a fence, a list
// item, a rule, a heading, a quote, a definition), raw HTML or an entity,
// a span that reaches past them (code, emphasis, math, a table's bar), or
// a link (a URL, a mail address, a mention). The label's own inline
// markdown shows as written, not as formatting.
func plainLabel(words string) string {
	var b strings.Builder
	for _, r := range words {
		if strings.ContainsRune(plainLabelMarks, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// WalkLinks: text with its links outside code re-pointed, the walk of
// rebaseLinks with how a link is read and written left to its funcs (the
// format step's, design-6c, read under one layout and write under
// another): each wikilink, as written, is replaced by what link returns
// for it (the wikilink itself to leave it); each markdown link's href (not
// an image's; up to any #anchor, ?query or title) by what href returns
// where ok, the link's words and the rest kept.
func WalkLinks(text string, link func(wikilink string) string, href func(href string) (string, bool)) string {
	text, stash := mdtext.MaskCode(text)
	text = mdtext.WikilinkRE.ReplaceAllStringFunc(text, link)
	text = replaceMdLinks(text, func(m mdLinkMatch) string {
		if h, ok := href(m.href); ok {
			return m.prefix + h + m.rest
		}
		return text[m.start:m.end]
	})
	return mdtext.UnmaskCode(text, stash)
}

// WalkFormatLinks: text with its links outside code re-pointed, the
// format step's walk (design-6c): each wikilink, as written, replaced by
// what link returns for it, but one escaped by an odd run of backslashes
// before it (\[[x]], which the render shows as words) left as written
// and not handed; and every destination the render may take for a link
// (linkRefs' walk for the format: a markdown link's or image's, in "<…>"
// or not, a reference definition's, where it opens one, a raw-HTML link
// attribute's, an autolink's and a bare URL's) replaced, up to
// any ?query or #fragment, by what href returns where ok, the rest kept;
// in raw HTML percent-encoded where the attribute's syntax needs it
// (render.EncodeAttrSyntax) and escaped for it (AttrHref), left as written and
// handed to unwritten, as href had it, where it can't be. A move's walk
// is WalkLinks, as before.
func WalkFormatLinks(text string, link func(wikilink string) string, href func(href string) (string, bool), unwritten func(href string)) string {
	return walkFormatLinks(text, func(m string, embed bool) (string, bool) {
		if embed {
			return "!" + link(m), false
		}
		return link(m), false
	}, href, unwritten)
}

// walkFormatLinks: WalkFormatLinks, its link told whether an embed's "!"
// (one not itself escaped) is just before the wikilink; what it returns
// replaces that "!" too, and whether that is words (plainLabel), which
// then form no link with the brackets before them (unopened).
func walkFormatLinks(text string, link func(wikilink string, embed bool) (string, bool), href func(href string) (string, bool), unwritten func(href string)) string {
	text, stash := mdtext.MaskCode(text)
	var b strings.Builder
	last := 0
	for _, ix := range mdtext.WikilinkRE.FindAllStringIndex(text, -1) {
		if escapedAt(text, ix[0]) {
			b.WriteString(text[last:ix[1]])
			last = ix[1]
			continue
		}
		start := ix[0]
		embed := start > last && text[start-1] == '!' && !escapedAt(text, start-1)
		if embed {
			start--
		}
		b.WriteString(text[last:start])
		out, words := link(text[ix[0]:ix[1]], embed)
		if words {
			unopened(&b)
		}
		b.WriteString(out)
		last = ix[1]
	}
	b.WriteString(text[last:])
	text = b.String()
	b.Reset()
	last = 0
	for _, ref := range linkRefs(text, func(string) bool { return false }, true) {
		if ref.start < last {
			continue
		}
		dest := ref.link
		rest := ""
		if i := strings.IndexAny(dest, "?#"); i >= 0 {
			dest, rest = dest[:i], dest[i:]
		}
		if dest == "" {
			continue // an anchor or a query alone: this page's
		}
		out, ok := href(dest)
		if !ok {
			continue
		}
		if ref.html {
			if out, ok = AttrHref(render.EncodeAttrSyntax(out+rest), ref.srcset); !ok {
				unwritten(dest)
				continue
			}
			rest = ""
		}
		b.WriteString(text[last:ref.start])
		b.WriteString(out + rest)
		last = ref.end
	}
	b.WriteString(text[last:])
	return mdtext.UnmaskCode(b.String(), stash)
}

// unopened: b, the text before a link's words written plain, with the
// last bracket in it backslash-escaped where it is a "[" not escaped
// already, which shows the same. So no "[" before the words and "]"
// after them make a link of them: a wikilink or an embed ("[[" before,
// "]]" after), a reference link ("[see][" before), or a shortcut one.
func unopened(b *strings.Builder) {
	s := b.String()
	i := strings.LastIndexAny(s, "[]")
	if i < 0 || s[i] != '[' || escapedAt(s, i) {
		return
	}
	b.Reset()
	b.WriteString(s[:i])
	b.WriteByte('\\')
	b.WriteString(s[i:])
}

// LinksFromTop: how many of text's links name their target from the top
// ("/"-led), which under one store per space names a space first: a
// wikilink whose page part, trimmed, starts with "/", and a destination
// the render may take (a markdown link's or image's, a raw HTML link's)
// that starts with one "/" ("//" is another host's). Each is found where
// WalkFormatLinks finds a link, code and escaped wikilinks skipped, and
// nothing is rewritten. zonewiki space adopt counts them (design-8
// section 5): a folder's "/notes/a" meant its own top.
func LinksFromTop(text string) int {
	n := 0
	WalkFormatLinks(text, func(m string) string {
		if strings.HasPrefix(strings.TrimSpace(mdtext.ParseWikilink(m).Page), "/") {
			n++
		}
		return m
	}, func(href string) (string, bool) {
		if strings.HasPrefix(href, "/") && !strings.HasPrefix(href, "//") {
			n++
		}
		return "", false
	}, func(string) {})
	return n
}

// keptRefused: href, a relative href refused in source's text (from:
// under SpaceStores it climbs above its space's top), written for
// newSource (to) so that it is refused there too: one "../" more per
// folder newSource is deeper, so it climbs out by as much and names no
// page the writer didn't (design-6b, 6b3a2 round 1). False where it
// stays as written: from the top, not refused from source, refused from
// newSource as it is (never under OneStore, where ResolveHref clamps).
func keptRefused(from, to place.From, source, newSource, href string) (string, bool) {
	if strings.HasPrefix(href, "/") || !place.RefusesHref(from, href) || place.RefusesHref(to, href) {
		return "", false
	}
	old, okOld := place.InnerRel(from, source)
	inner, okNew := place.InnerRel(to, newSource)
	extra := strings.Count(inner, "/") - strings.Count(old, "/")
	if !okOld || !okNew || extra <= 0 {
		return "", false
	}
	out := strings.Repeat("../", extra) + href
	return out, place.RefusesHref(to, out)
}

// refusedAt: href, a relative href kept for a page moved to newSource
// (to) where its target's space isn't seen by all who read it, written
// with the fewest "../" before it that make it climb above to's space's
// top, so that it names no page there as it named none to them before
// (design-6b, 6b5 L1; keptRefused's way). False where it stays as
// written: refused there already, or never refused (OneStore clamps).
func refusedAt(to place.From, newSource, href string) (string, bool) {
	inner, ok := place.InnerRel(to, newSource)
	if !ok || place.RefusesHref(to, href) {
		return "", false
	}
	for out, n := href, strings.Count(inner, "/")+1; n > 0; n-- {
		if out = "../" + out; place.RefusesHref(to, out) {
			return out, true
		}
	}
	return "", false
}

// noteLinksFiled: section, the note's text as a section of the page
// target, with its links pointed where it is filed: under OneStore each
// bare wikilink to a page not there pointed into target's space, as
// before (pointIntoSpace); under SpaceStores, where a bare link is its
// space's, rebased from the note's space to target's (rebaseLinks: no
// page moves; who sees which place asked under user's settings).
func (pg *Pages) noteLinksFiled(user access.Asker, note, target, section string) (string, []string) {
	if pg.Store.Layout() != place.SpaceStores {
		section, _ = pg.pointIntoSpace(target, section)
		return section, nil
	}
	return pg.rebaseLinks(pg.SettingsUnder(user), section, note, target, nil)
}

// rebasedRel: the rel a wikilink's page part (trimmed), written in a text
// whose links resolved from from, is to name from to: the new slug where
// a rel it may name moved (place.LinkCandidates: the written name first,
// as before), else, where to would read it as another, its first
// candidate from from (the written name where it is clean, else its
// slug), which a "/"-led link names from anywhere as the bare one did
// from from; no store is asked whether a page is there, so the written
// form tells no reader of to what from's space holds. False where it
// names the same from to (always under OneStore, where every link is
// from the top) or nothing.
func rebasedRel(from, to place.From, page string, moves map[string]string) (string, bool) {
	cands := place.LinkCandidates(from, page)
	for _, c := range cands {
		if n, ok := moves[c]; ok {
			return n, true
		}
	}
	if cands == nil || slices.Equal(cands, place.LinkCandidates(to, page)) {
		return "", false
	}
	return cands[0], true
}

// rebasedHref: a markdown link's href, written in source's text (whose
// links resolve from from), re-pointed for newSource (to) and the moves
// in its form (place.HrefFor: under SpaceStores "/page/rel" into another
// space), one refused from source kept refused (keptRefused); false where
// it stays as written: no page's (ResolveHref), an
// upload's (uploadHrefLeft), one that names the same, or one that would
// name a place not all newSource's readers see (seenFrom, asked under s;
// under SpaceStores the main space's and the guide's as any), which is written refused
// instead where as written it names a page from newSource (refusedAt):
// unseen then, which the move's question lists.
func (pg *Pages) rebasedHref(s *people.Settings, from, to place.From, source, newSource, href string, moves map[string]string) (out string, ok, unseen bool) {
	target, form, ok := place.ResolveHref(from, href)
	if !ok {
		out, ok = keptRefused(from, to, source, newSource, href)
		return out, ok, false
	}
	newTarget, moved := moves[target]
	if form == place.Abs { // names its page from anywhere: only a move changes it
		if !moved {
			return "", false, false
		}
		out := place.HrefFor(to, newTarget, place.Abs)
		return out, out != "", false
	}
	if uploadHrefLeft(pg.Layout(), pg.PlaceOf(source), source, href, target) {
		return "", false, false // an upload's: TakenText's, in the move's same pass
	}
	if !moved {
		newTarget = target
	}
	if newSource == source && !moved {
		return "", false, false
	}
	readers, there := pg.PlaceOf(newSource), pg.PlaceOf(newTarget)
	seen := seenFrom(s, readers, there)
	if to.Layout() != place.SpaceStores { // as before: a main page's path, or the guide's, names no space there
		seen = there.Shared() || there.WikiGuide() || s.WithinIn(readers, there)
	}
	if pg.HistoryPlaceOf(source+".md") != pg.HistoryPlaceOf(newSource+".md") && !seen {
		// Moved to another place (not the upgrade's move to spaces/,
		// which keeps a page in its place), re-based it would name a
		// place not all its new readers see (../ops/sib, a main page's
		// path where the main space isn't everyone's): it keeps its
		// words, a link to no page there. Where as written it would
		// name a page from the new folder (../plan.md, moved no
		// higher), it is written refused there (refusedAt).
		out, ok = refusedAt(to, newSource, href)
		return out, ok, true
	}
	out = place.HrefFor(to, newTarget, form)
	return out, out != "", false
}
