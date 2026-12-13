// The links that follow a page that moves (Who commits the links in
// docs/spec/editor.md): the markdown links of a text found and replaced,
// every link to a renamed page or one a note was appended to re-pointed
// on pages and in tasks wherever its readers see where it went
// (RewritePageLinks, linksInto), a moved page's own links re-based
// (RebaseLinks), the files written apart by place and committed
// (repointedApart, commitRepointed), and what kept a link from following
// (LinksLeft, Partly). What moves the pages is in pages.go and pageops*.go.

package content

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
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

// MdLinkMisses: the markdown links in content (code aside) that lead to no
// page: each link as written → the slug it resolves to. External links,
// anchors, folders (a trailing /), files (another extension) and Zonewiki's own
// _folders and views are not checked.
func MdLinkMisses(content, slug string, slugs map[string]bool) map[string]string {
	text, _ := mdtext.MaskCode(content)
	misses := map[string]string{}
	for _, m := range mdLinks(text) {
		href := m.href
		var target string
		switch {
		case strings.HasPrefix(href, "/page/"):
			target = href[len("/page/"):]
		case pagefiles.HasAnyPrefix(href, "http://", "https://", "//", "/", "#") || strings.Contains(href, ":") || strings.HasSuffix(href, "/"):
			continue
		case strings.HasSuffix(href, ".md"):
			target = pagefiles.ResolveMdLink(href, slug)
		case strings.Contains(href[strings.LastIndex(href, "/")+1:], "."):
			continue
		default:
			target = pagefiles.ResolveBareLink(href, slug)
		}
		if target != "" && strings.HasPrefix(strings.Split(target, "/")[0], "_") {
			continue // Zonewiki's own folders and views
		}
		if target != "" && !slugs[target] {
			misses[text[m.start:m.end]] = target
		}
	}
	return misses
}

// slashDir is posixpath.dirname ("a" → "").
func slashDir(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return strings.TrimRight(p[:i], "/")
	}
	return ""
}

// RewritePageLinks points every link to oldSlug in text at newSlug. With a
// section (a heading's text), links without an #anchor of their own point
// at that heading of newSlug (a note appended to a page is that
// section now). Wikilinks and markdown links (relative, .md, /page/) keep
// their style, anchor and title; relative hrefs are recomputed from
// source's folder. Code is left alone. A wikilink that names its page
// keeps its words where not every reader of source sees newSlug
// (keepWords).
func (cn *Content) RewritePageLinks(text, oldSlug, newSlug, source, section string) string {
	return cn.rewriteLinksSeenBy(cn.Settings(), text, oldSlug, newSlug, source, section, cn.PlaceOf(source))
}

// rewriteLinksSeenBy: RewritePageLinks for a text that those who see
// readers' place read, which needn't be source's: a task's (TaskReaders);
// who sees which place asked under s (a move's: its mover's, SettingsUnder).
func (cn *Content) rewriteLinksSeenBy(s *people.Settings, text, oldSlug, newSlug, source, section string, readers place.Place) string {
	text, stash := mdtext.MaskCode(text)
	text = mdtext.WikilinkRE.ReplaceAllStringFunc(text, func(m string) string {
		l := mdtext.ParseWikilink(m)
		if page := strings.TrimSpace(l.Page); page == "" || page != oldSlug && mdtext.ToSlug(l.Page) != oldSlug {
			return m
		}
		top := mdtext.TopLink(l.Page)
		l.Page = newSlug
		if !l.HasSection && section != "" {
			l.Section, l.HasSection = section, true
		}
		if l = cn.keepWords(s, l, m, readers); top {
			l.Page = "/" + l.Page // still from the top (mdtext.TopLink)
		}
		return l.String()
	})
	sourceDir := slashDir(source)
	anchor := ""
	if section != "" {
		anchor = "#" + render.SectionAnchor(section)
	}
	text = replaceMdLinks(text, func(m mdLinkMatch) string {
		rest := m.rest
		if !strings.HasPrefix(rest, "#") {
			rest = anchor + rest
		}
		if strings.HasPrefix(m.href, "/page/") {
			if m.href[len("/page/"):] == oldSlug {
				return m.prefix + "/page/" + newSlug + rest
			}
			return text[m.start:m.end]
		}
		target, isMd := pagefiles.LinkTarget(m.href, source)
		if target != oldSlug || target == "" {
			return text[m.start:m.end]
		}
		return m.prefix + pagefiles.RelHref(newSlug, sourceDir, isMd) + rest
	})
	return mdtext.UnmaskCode(text, stash)
}

// referenceWrites: what a note's append writes of the pages whose links to
// oldSlug follow it (to a section of newSlug: RewritePageLinks): each such
// page with its links re-pointed, from the text over gives it where it
// gives one (the page appended to; nil: the note, gone), for WriteFiles;
// and the pages that couldn't be read. Only the pages of the places into
// says yes to are rewritten (linksInto), and of those no guide user
// doesn't write (GuideRefused): its link stays. The tasks' links follow
// by taskReferences.
func (cn *Content) referenceWrites(user access.Asker, into func(place.Place) bool, oldSlug, newSlug, section string, over map[string]*string) ([]pagefiles.FileWrite, []error) {
	var files []pagefiles.FileWrite
	pages, errs := cn.relinkPages()
	for _, p := range pages {
		given, ok := over[p.Path]
		if !into(cn.PlaceOf(p.Slug)) || !ok && cn.GuideRefused(user, p.Slug) {
			continue
		}
		content := access.Deref(given)
		if ok && given == nil {
			continue
		}
		if !ok {
			var err error
			if content, err = cn.readPage(context.Background(), p.Slug); err != nil {
				errs = append(errs, &pagefiles.FileErr{Path: p.Path, Err: err})
				continue
			}
		}
		if n := cn.RewritePageLinks(content, oldSlug, newSlug, p.Slug, section); n != content {
			files = append(files, pagefiles.FileWrite{Path: p.Path, Text: &n, MayFail: true})
		}
	}
	return files, errs
}

// relinkPages: every page, for a re-pointing of the links in them (the
// store's listing of the whole wiki), and an error where the listing
// skipped an entry or failed (errPagesUnlisted): links there may be left,
// which the caller tells (linkErrors) without naming the entry, which may
// be in a place user doesn't see; the log names it.
func (cn *Content) relinkPages() ([]pagefiles.PageFile, []error) {
	cn.PageWalks.Add(1)
	var out []pagefiles.PageFile
	err := cn.PageStore().Names(context.Background(), storage.Whole(), func(slug string) bool {
		out = append(out, cn.pageFile(slug))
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
// referenceWrites the pages'; linksInto), for RenamePageRefs.
func (cn *Content) taskReferences(into func(place.Place) bool, oldSlug, newSlug, section string) func(owner access.Owner, text string) string {
	return func(owner access.Owner, text string) string {
		readers := cn.TaskReaders(owner)
		if !into(readers) {
			return text
		}
		return cn.rewriteLinksSeenBy(cn.Settings(), text, oldSlug, newSlug, "", section, readers)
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
// Zonewiki's name, not theirs (commitRepointed); but a narrowed
// connection's (ReachesLess) goes only into the places it sees: it
// writes nowhere its user didn't give it. A guide the mover doesn't
// write keeps its link (GuideRefused, asked by the callers).
// Nothing is written where no one reads (ReadByNoOne). Elsewhere the links keep the old address
// (docs/spec/spaces.md, What a move does to links). Each place is asked
// once per move.
func (cn *Content) linksInto(mover access.Asker, moves map[string]string) func(place.Place) bool {
	var to []place.Place
	for _, n := range moves {
		if p := cn.PlaceOf(n); !slices.Contains(to, p) {
			to = append(to, p)
		}
	}
	return cn.followsInto(mover, to)
}

// followsInto: linksInto's rule for what is now in the places to (where
// moved pages are, where a renamed or moved list is): whether the text of
// a place names it there, written by mover's move or rename.
func (cn *Content) followsInto(mover access.Asker, to []place.Place) func(place.Place) bool {
	narrowed, s := cn.ReachesLess(mover), cn.SettingsUnder(mover)
	seen := map[place.Place]bool{}
	return func(q place.Place) bool {
		in, ok := seen[q]
		if !ok {
			in = mover.Name != "" && cn.Own(q, mover) ||
				(!narrowed || cn.Sees(q, mover)) && !s.ReadByNoOne(q) &&
					!slices.ContainsFunc(to, func(p place.Place) bool { return !s.WithinIn(q, p) })
			seen[q] = in
		}
		return in
	}
}

// keepWords: l, a wikilink m re-pointed, with the words m showed as its
// label when it has none and not everyone who sees readers' place (where
// the link is written) sees its new page: to them a link to a page they
// don't see is plain text (wikilinker), which would otherwise be its new
// path, a page's name in a place they don't see (a page moved into a
// group's folder, or renamed there). Asked under s (rewriteLinksSeenBy).
func (cn *Content) keepWords(s *people.Settings, l mdtext.Wikilink, m string, readers place.Place) mdtext.Wikilink {
	if l.HasLabel || s.WithinIn(readers, cn.PlaceOf(l.Page)) {
		return l
	}
	_, _, words := mdtext.SplitWikilink(m[2 : len(m)-2])
	l.Label, l.HasLabel = words, true
	return l
}

// TaskReaders: the place of those who see the tasks of owner's files: a
// user's private ones, a group's, or the shared ones (everyone's)
// (OwnerPlace).
func (cn *Content) TaskReaders(owner access.Owner) place.Place { return cn.OwnerPlace(owner) }

// repointedApart: of the files a move or an append wrote (absolute
// paths), those of user's own commit (mine): the files of own (the
// pages it moves or appends to, the note it takes away), and the
// re-pointed pages and task files that lie where the pages are now (a
// place of to) and that user writes (a page CanWrite, a task file
// MayWriteTasksAt of its owner's place, which they see); and the others,
// by the place whose readers see them (a page's, a task file's owner's),
// in the order written, for Zonewiki's commits (commitRepointed): the
// mover's own personal space and the other spaces they write too. So the
// mover's commit holds what the move itself is (what it takes away where
// the pages were, what it puts where they are) and of the links only
// those beside the pages, which every reader of the new place sees:
// what one reader of a commit is told never hangs on which pages of
// another place linked.
func (cn *Content) repointedApart(user access.Asker, to []place.Place, own, files []string) (mine []string, theirs []placeFiles) {
	for _, f := range files {
		rel, ok := cn.WikiRel(f)
		if !ok || slices.Contains(own, f) {
			mine = append(mine, f)
			continue
		}
		p, isTasks := cn.placeOfFile(rel)
		writes := isTasks && cn.CanSeePath(user, rel) && cn.MayWriteTasksAt(user, p) == nil ||
			!isTasks && cn.CanWrite(user, strings.TrimSuffix(rel, ".md"))
		if writes && slices.Contains(to, p) {
			mine = append(mine, f)
			continue
		}
		i := slices.IndexFunc(theirs, func(t placeFiles) bool { return t.place == p })
		if i < 0 {
			theirs, i = append(theirs, placeFiles{place: p}), len(theirs)
		}
		theirs[i].files = append(theirs[i].files, f)
	}
	return mine, theirs
}

// placeOfFile: the place whose readers see the file rel (its path from
// the wiki's folder, as git names it) that a move or an append re-points
// links on, or a list's op writes: a task file's or a registry's owner's
// (isTasks), a page's.
func (cn *Content) placeOfFile(rel string) (p place.Place, isTasks bool) {
	if owner, ok := cn.TaskFiles.FileOwner(rel); ok {
		return cn.OwnerPlace(owner), true
	}
	if owner, ok := cn.TaskFiles.ListsOwner(rel); ok {
		return cn.OwnerPlace(owner), true
	}
	return cn.PlaceOf(strings.TrimSuffix(rel, ".md")), false
}

// placesOf: the places of the slugs, each once (repointedApart's to).
func (cn *Content) placesOf(slugs ...string) []place.Place {
	var out []place.Place
	for _, s := range slugs {
		if p := cn.PlaceOf(s); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// placeFiles: files of one place (repointedApart).
type placeFiles struct {
	place place.Place
	files []string
}

// commitRepointed commits the files of theirs (repointedApart) as
// Zonewiki's, once the mover's own commit is made (never when it
// failed), one commit per place ("Re-point links to <to>", which names
// only where the pages went, a place every reader of those files sees:
// linksInto), so that every commit's files are seen alike by each
// reader: an undo of a commit, Changes in sharing mode, answer alike
// whether a page of another place linked or not, and no reader learns
// from one of Zonewiki's that another place's pages linked too. One that
// fails leaves its links on disk, uncommitted: said in the log, and to
// user only where they see the place (linksUncommitted); where they
// don't, their being told would be the bit the commits are apart for.
func (cn *Content) commitRepointed(user access.Asker, to string, theirs []placeFiles) error {
	if err := cn.commitApart(user, commitwords.LinksRepointed.Say(to), theirs); err != nil {
		return &LinksLeft{err: err, uncommitted: true}
	}
	return nil
}

// commitApart commits the files of theirs (repointedApart) as Zonewiki's,
// with message, which names nothing a reader of one of those places may
// not see, one commit per place, once the actor's own commit is made: so
// no commit holds files of a place only some of its readers see. One
// that fails leaves its files on disk, uncommitted, as they are read; a
// registry pending whose landing is refused is dropped at Unlock, and
// said as a change not made (a WriteError not written: beside the
// actor's, "in part"). Said in the log, and returned (nil: none) only
// where user sees its place.
func (cn *Content) commitApart(user access.Asker, message string, theirs []placeFiles) error {
	var told []error
	for _, t := range theirs {
		var err error
		if cn.TaskFiles.Pending(t.files...) { // a list op's registries, pending till they land
			if err = cn.TaskFiles.CommitFilesLocked(access.Asker{}, message, true, t.files...); err != nil && !errors.Is(err, storage.ErrNotCommitted) {
				err = pagefiles.WriteFailed(msgListsNotSaved.With().String(), err) // refused: dropped at Unlock
			}
		} else {
			_, err = cn.Land(store.Landing{User: "", Message: message, Paths: t.files, Quiet: true})
		}
		if err == nil {
			continue
		}
		oplog.Logf("%s: %v", message, err)
		if cn.Sees(t.place, user) {
			told = append(told, err)
		}
	}
	return errors.Join(told...)
}

// moreLinksLeft: linkErr (linkErrors, or nil) with more too (the links
// commitRepointed couldn't commit), as one LinksLeft.
func moreLinksLeft(linkErr, more error) error {
	m := (*LinksLeft)(nil)
	if !errors.As(more, &m) {
		return linkErr
	}
	l := (*LinksLeft)(nil)
	if !errors.As(linkErr, &l) {
		return m
	}
	return &LinksLeft{err: errors.Join(l.err, m.err), left: l.left, uncommitted: true}
}

// linkErrors: what failed while links were re-pointed (nil: nothing), as
// LinksLeft: the move itself is done and committed, the links that were
// re-pointed with it or in Zonewiki's commits, the others still point at
// the old name. Each failure is logged; user is told only of those on a
// file of a place they see (pagefiles.FileErr), as of Zonewiki's commits that
// fail (commitRepointed): of one where they don't, their being told would
// say that a page or a task there linked.
func (cn *Content) linkErrors(user access.Asker, errs []error) error {
	var told []error
	for _, err := range leafErrors(errs) {
		oplog.Logf("re-pointing links: %v", err)
		var f *pagefiles.FileErr
		if errors.As(err, &f) {
			if rel, ok := cn.WikiRel(f.Path); ok {
				if p, _ := cn.placeOfFile(rel); !cn.Sees(p, user) {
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
// reader sees: linkErrors). Not a failure: the routes go on as after a
// move (it is logged), the MCP tools say so (partly). What it says names
// no file: which it is, and why, is for Zonewiki's log alone (ErrLogDetail). As an error it says only that
// links were left (left), or that links re-pointed in a place its reader
// sees aren't committed yet (uncommitted: commitRepointed), or both.
type LinksLeft struct {
	err               error
	left, uncommitted bool
}

func (e *LinksLeft) Error() string {
	const left, uncommitted = "not every link to it could be re-pointed (check_links finds them)",
		"links to it are re-pointed on pages you see but not committed yet (Uncommitted lists them)"
	switch {
	case e.left && e.uncommitted:
		return left + "; " + uncommitted
	case e.uncommitted:
		return uncommitted
	}
	return left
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
// is logged where it is found: linkErrors, commitRepointed); the error it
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
// Every relative link still reaches the same page or file from where the
// page is now, but one of a moved page to a page or file of a space not
// everyone who sees where it is now sees (its old space's; the main
// space's path names none), which keeps the words
// it had and leads to no page there, so its text names no space its
// readers may not see; wikilinks name pages, so only their targets change.
func (cn *Content) RebaseLinks(text, source, newSource string, moves map[string]string) string {
	return cn.rebaseLinks(cn.Settings(), text, source, newSource, moves)
}

// rebaseLinks: RebaseLinks, who sees which place asked under s (a move's:
// its mover's, SettingsUnder).
func (cn *Content) rebaseLinks(s *people.Settings, text, source, newSource string, moves map[string]string) string {
	text, stash := mdtext.MaskCode(text)
	text = mdtext.WikilinkRE.ReplaceAllStringFunc(text, func(m string) string {
		l := mdtext.ParseWikilink(m)
		key := strings.TrimSpace(l.Page)
		old := key
		if _, ok := moves[key]; !ok {
			old = mdtext.ToSlug(key)
		}
		if _, ok := moves[old]; key == "" || !ok {
			return m
		}
		l.Page = moves[old]
		return cn.keepWords(s, l, m, cn.PlaceOf(newSource)).String()
	})
	sourceDir := slashDir(newSource)
	text = replaceMdLinks(text, func(m mdLinkMatch) string {
		if strings.HasPrefix(m.href, "/page/") {
			if n, ok := moves[m.href[len("/page/"):]]; ok {
				return m.prefix + "/page/" + n + m.rest
			}
			return text[m.start:m.end]
		}
		target, isMd := pagefiles.LinkTarget(m.href, source)
		if target == "" {
			return text[m.start:m.end]
		}
		newTarget := target
		if n, ok := moves[target]; ok {
			newTarget = n
		}
		if newSource == source && newTarget == target {
			return text[m.start:m.end]
		}
		if readers, to := cn.PlaceOf(newSource), cn.PlaceOf(newTarget); cn.HistoryPlaceOf(source+".md") != cn.HistoryPlaceOf(newSource+".md") &&
			!to.Shared() && !to.WikiGuide() && !s.WithinIn(readers, to) {
			// Moved to another place (not the upgrade's move to spaces/,
			// which keeps a page in its place), re-based it would name a
			// space not all its new readers see (../ops/sib): it keeps its
			// words, a link to no page there. A main-space page's path
			// (or the guide's) names no space: re-based, it leads there
			// for who sees it, as a wikilink does.
			return text[m.start:m.end]
		}
		return m.prefix + pagefiles.RelHref(newTarget, sourceDir, isMd) + m.rest
	})
	return mdtext.UnmaskCode(text, stash)
}
