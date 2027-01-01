// The wiki's pages as files: slugs, listing (SafePath and the walk are
// pagepaths.go's), sharing mode, the link graph (link targets, backlinks,
// rewriting links on a rename), the task app's lists and home as pages
// declare them, url(); the request's listing is request.go's, its task
// lookups taskrequest.go's.

package pages

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// IsProtected: the home page (main/index), a user's private home and a
// group's home, never renamed or deleted.
func (pg *Pages) IsProtected(slug string) bool {
	return slug == place.Everyone().Home() || pg.IsPrivateHome(slug) || pg.IsGroupHome(slug)
}

// AllSlugs: the slug of every page the request lists (ShownStats), sorted,
// whoever may see the page; the error where a place its user sees can't be
// listed.
func (pg *Pages) AllSlugs(rq *shared.Req) ([]string, error) {
	stats, _, err := rq.ShownStats(pg.Shared)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(stats))
	for _, p := range stats {
		out = append(out, p.Slug)
	}
	slices.Sort(out)
	return out, nil
}

// SameNamePages: the pages rq's user sees (and sharing mode shows) whose
// last part is slug's, slug itself aside: what a link to the missing page
// slug may have meant ([[foo]] for journal/foo, [[old/foo]] for new/foo).
// Links are paths from the root and never resolve by a name alone, so this
// only helps to fix one (the editor's Did you mean). At most limit, by slug.
func (pg *Pages) SameNamePages(rq *shared.Req, slug string, limit int) []string {
	name := path.Base(slug)
	var out []string
	for _, p := range rq.PageFiles(pg.Shared) {
		if p.Slug != slug && path.Base(p.Slug) == name && !pg.HiddenPage(rq, p.Slug) {
			out = append(out, p.Slug)
		}
	}
	sort.Strings(out)
	return out[:min(limit, len(out))]
}

// ListQuicknote: every note, newest first (in sharing mode without
// those not for sharing): the top of the user's private folder
// (InQuicknote); none for who has none (Zonewiki itself, a visitor).
func (pg *Pages) ListQuicknote(rq *shared.Req) []pagefiles.Quicknote {
	own := pg.PrivateFolder(rq.User)
	if own == "" {
		return nil
	}
	// The store's pages at the folder's top (a link is none, as it is no
	// page); a listing that failed lists none, never others'.
	var slugs []string
	err := pg.PageStore().Names(context.Background(), storage.In(own), func(slug string) bool {
		slugs = append(slugs, slug)
		return true
	})
	if err != nil {
		oplog.Logf("notes of %s not listed: %v", own, err)
		if !storage.OnlySkipped(err) {
			return nil
		}
	}
	var notes []pagefiles.Quicknote
	for _, slug := range slugs {
		m := place.QuicknoteRE().FindStringSubmatch(slug)
		if m == nil || !pg.InQuicknote(rq.User, slug) || pg.HiddenPage(rq, slug) {
			continue
		}
		ts, err := time.ParseInLocation("2006-01-02_15-04-05", m[1], pg.Zone())
		if err != nil {
			continue
		}
		title, _ := pg.PageMeta("", slug)
		notes = append(notes, pagefiles.Quicknote{Slug: slug, Title: title, Date: ts.Format("2006-01-02 15:04"), ModTime: ts})
	}
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].ModTime.After(notes[j].ModTime) })
	return notes
}

// IsNoshare: a page the noshare setting names (for a test: a door asks it
// with who sees the page, ShownTo): in a noshare folder, or with a
// noshare tag in its frontmatter, read through the store and kept in
// NoshareCache by the stamp of the text read. A page whose file can't be
// read or stamped (any error but its not being there) is not known to be
// for sharing: true, and not kept, so the next ask reads again (one
// already cached as not noshare keeps that only while its stamp is the one
// the store gives now). A page with no file (a deleted one Changes names)
// has no tags: its folder alone says. A name the page rules refuse is that
// of a file (an upload, one put there by hand), judged by the text of the
// .md file there (fileNoshare). A name every store
// refuses whatever the rules say (storage.CleanRel: lost+found at the top,
// a .git folder), which SafePath may take, is a page the store won't read:
// true; so is a name the rules take whose file the store can't judge (a
// link on the way, which the store's Stat reads as no page: PageNamed).
func (pg *Pages) IsNoshare(slug string) bool {
	return pg.noshareIn(pg.Settings(), pg.PageStore(), slug)
}

// noshareIn: IsNoshare under s, the settings in effect when it was asked:
// its folders and its tags are both of that one set, or a page hidden by a
// folder before a swap and by a tag after it would be shown in between.
// The page's tags are read from pages (the wiki's store; a test's whose
// reads fail). Outside a test pages must be cn.PageStore():
// what it reads fills NoshareCache, which every caller of IsNoshare is
// answered from.
func (pg *Pages) noshareIn(s *people.Settings, pages storage.Pages, slug string) bool {
	noshare, _ := pg.noshareTold(s, pages, slug)
	return noshare
}

// noshareTold: noshareIn, and where a page is taken as not for sharing only
// because it couldn't be read, why (unread).
func (pg *Pages) noshareTold(s *people.Settings, pages storage.Pages, slug string) (noshare bool, unread error) {
	if pg.inNoshareFolder(s, slug) {
		return true, nil
	}
	tags := s.NoshareTags
	if len(tags) == 0 {
		return false, nil
	}
	clean := path.Clean(slug)
	if !storage.CleanRel(clean) {
		return true, nil
	}
	if !pg.PageNamed(slug) {
		// No page's name: a file's. A name whose file the store can't
		// judge (a link on the way, a path it can't follow, a store not
		// opened): hidden (the store's Stat below takes a link on the way
		// for no page). A store that keeps no file for any page (SQLite)
		// is asked below.
		if _, named := pg.SafeSlug(slug); !named {
			return pg.fileNoshare(tags, clean+".md"), nil
		}
		return true, unjudged(pages, clean)
	}
	ctx := context.Background()
	pi, err := pages.Stat(ctx, clean)
	if err != nil {
		return noshareUnread(err)
	}
	var cached pagefiles.NoshareEntry
	ok := false
	pg.noshareMu.Lock()
	if pg.noshareKeptFor(s) {
		cached, ok = pg.NoshareCache[clean]
	}
	pg.noshareMu.Unlock()
	if ok && cached.At == pi.At {
		return cached.Hidden, nil
	}
	text, at, err := pages.Read(ctx, clean)
	if err != nil {
		return noshareUnread(err)
	}
	hidden := noshareTagged(tags, text)
	// Asked again: the settings may have been swapped while the page was read.
	pg.noshareMu.Lock()
	if pg.noshareKeptFor(s) {
		pg.NoshareCache[clean] = pagefiles.NoshareEntry{At: at, Hidden: hidden}
	}
	pg.noshareMu.Unlock()
	return hidden, nil
}

// noshareUnread: noshareTold of a page whose read failed with err: one that
// isn't there has no tags, any other isn't known to be for sharing.
func noshareUnread(err error) (noshare bool, unread error) {
	if errors.Is(err, storage.ErrNotExist) {
		return false, nil
	}
	return true, err
}

// unjudged: why the store couldn't say of slug, which PageNamed refused,
// whether it is a page's name; nil where it is known to be none (a link or
// a file on the way). One it can look at now it couldn't a moment ago.
func unjudged(pages storage.Pages, slug string) error {
	_, err := pages.Stat(context.Background(), slug)
	if errors.Is(err, storage.ErrNotExist) || storage.NoPageFile(err) {
		return nil
	}
	return cmp.Or(err, errUnjudged)
}

// errUnjudged: unjudged's, of a store that answers again.
var errUnjudged = errors.New("whether it is a page couldn't be told")

// noshareTagged: text's frontmatter has one of tags, however it is written
// (people.NoshareTag, which the setting is read with too), or a tag with one of
// them as a word (tagWords): what isn't read as a list ("#x #noshare",
// "[noshare" never closed, "noshare # why") is one tag to the app, but its
// writer meant the word. "noshare policy" hides too, the safe side; a tag of
// the setting with a blank in it is only found whole. Read as strangersFrontmatter.
func noshareTagged(tags map[string]bool, text string) bool {
	meta, _ := strangersFrontmatter(text)
	named := func(t string) bool { return tags[people.NoshareTag(t)] }
	return slices.ContainsFunc(meta.Tags, func(t string) bool {
		return named(t) || slices.ContainsFunc(tagWords(t), named)
	})
}

// strangersFrontmatter: mdtext.ParseFrontmatter for what strangers may read,
// where one after a byte order mark or empty lines counts too, lines of
// characters nobody sees as well: a file made elsewhere may start with them,
// and is all text to its members, but its writer meant the tags. Without one
// the text is as it was.
func strangersFrontmatter(text string) (mdtext.Frontmatter, string) {
	from := strings.TrimLeftFunc(text, func(r rune) bool { // unseen as people.NoshareTag has it
		return unicode.IsSpace(r) || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
	})
	meta, body := mdtext.ParseFrontmatter(from)
	if len(body) == len(from) {
		return meta, text
	}
	return meta, body
}

// HidesItself: a page whose text is text is hidden from strangers by a
// noshare tag of its own, as IsNoshare reads one that is there. For the words
// beside a Restore, of a version's text its asker already has: it lets
// nobody read anything.
func (pg *Pages) HidesItself(text string) bool {
	return noshareTagged(pg.Settings().NoshareTags, pagefiles.Newlines(text))
}

// tagWords: the words of a page's tag, split at blanks, at the signs a list is
// written with and at any script's brackets and quotes (a phone writes curly
// ones); "noshare-policy" is one word.
func tagWords(tag string) []string {
	return strings.FieldsFunc(tag, func(r rune) bool {
		return strings.ContainsRune(`,;"'`, r) || unicode.IsSpace(r) || unicode.In(r, unicode.Ps, unicode.Pe, unicode.Pi, unicode.Pf)
	})
}

// fileNoshare: noshareIn by its tags, for the .md file at rel, whose name is no
// page's: an upload, or one put there by hand. Read each time, none kept.
// One that is there and can't be read is not known to be for sharing:
// true, as for a page. So is one at a name the store's File rule refuses
// (main/a:b.md): the store reads none of those and says "not there", so
// whether it is there is asked apart (FolderLies, which counts what it
// can't tell as there); an upload's name the rule takes.
func (pg *Pages) fileNoshare(tags map[string]bool, rel string) bool {
	f, err := pg.FileStore().Open(context.Background(), rel)
	if errors.Is(err, storage.ErrNotExist) {
		_, _, upload := pg.UploadOf(rel)
		return !upload && pg.FolderLies(rel)
	}
	if err != nil {
		return true
	}
	defer func() { _ = f.Close() }()
	text, err := io.ReadAll(f)
	return err != nil || noshareTagged(tags, pagefiles.Newlines(string(text)))
}

// noshareKeptFor: whether NoshareCache may be read and written for a
// question under s, asked with noshareMu held at each use: only while s is
// in effect, and what other settings judged goes first. So settings
// swapped at any moment leave no answer of the old ones to the new, and a
// question still running under the old ones takes none of the new.
func (pg *Pages) noshareKeptFor(s *people.Settings) bool {
	if pg.Settings() != s {
		return false
	}
	if pg.noshareUnder != s {
		clear(pg.NoshareCache)
		pg.noshareUnder = s
	}
	return true
}

// ShownTo: whether a door shows user the page slug: seen, what sees says
// (the door's question of who reads it: CanSee, CanFind, the past's), and
// hidden, a page they see that sharing mode hides (noshareIn). One question
// of one set of settings, else a page hidden before a swap by who is in its
// space and after it by noshare would be shown in between: sees reads the
// settings at several places (whose place the page is, who is in it), so
// both are asked again where the settings were swapped meanwhile
// (UnderOneSet). Every door that asks both asks here
// (TestNoshareIsAskedWithWhoSees). Not for an asker put under a set of
// their own (user.Under): that set never changes, so nothing is asked
// again, while the page's place is still read of the settings in effect.
func (pg *Pages) ShownTo(user access.Asker, sharing bool, slug string, sees func() bool) (seen, hidden bool) {
	seen, hidden, _ = pg.shownTold(user, sharing, slug, sees)
	return seen, hidden
}

// shownTold: ShownTo, and where the page is hidden only because it couldn't
// be read, why (unread, noshareTold's).
func (pg *Pages) shownTold(user access.Asker, sharing bool, slug string, sees func() bool) (seen, hidden bool, unread error) {
	pg.UnderOneSet(user, func(s *people.Settings) {
		seen, hidden, unread = sees(), false, nil
		if seen && sharing {
			hidden, unread = pg.noshareTold(s, pg.PageStore(), slug)
		}
	})
	return seen, hidden, unread
}

// ShownFileTo: ShownTo for the file at rel, its path in the wiki: a .md one
// by its slug, a page or not (noshareIn); any other by its path alone, as
// it has no tags (quince.pdf isn't hidden by those of quince.pdf.md), but
// one whose ending has capitals (quince.MD), no page's file, by its own
// text too (fileNoshare).
func (pg *Pages) ShownFileTo(user access.Asker, sharing bool, rel string, sees func() bool) (seen, hidden bool) {
	if slug, isMd := strings.CutSuffix(rel, ".md"); isMd {
		return pg.ShownTo(user, sharing, slug, sees)
	}
	pg.UnderOneSet(user, func(s *people.Settings) {
		seen = sees()
		tags := s.NoshareTags
		hidden = seen && sharing && (pg.inNoshareFolder(s, rel) || len(tags) > 0 &&
			(!storage.CleanRel(path.Clean(rel)) || strings.EqualFold(path.Ext(rel), ".md") && pg.fileNoshare(tags, rel)))
	})
	return seen, hidden
}

// HiddenPage: a page to leave out of this response: one the user doesn't
// find (CanFind: a page of a space they aren't in, the wiki's guide to who
// isn't in the main space), or sharing mode is on and the page is not for
// sharing. A page they open by its name asks CanSee and sharing mode
// alone (refusePage), as the wiki's guide is every user's to read.
func (pg *Pages) HiddenPage(rq *shared.Req, slug string) bool {
	hidden, _ := pg.hiddenTold(rq, slug)
	return hidden
}

// hiddenTold: HiddenPage, and where sharing mode hides a page the user finds
// only because it couldn't be read, why (unread): it may well be for
// sharing.
func (pg *Pages) hiddenTold(rq *shared.Req, slug string) (hidden bool, unread error) {
	if rq == nil {
		return false, nil
	}
	found, hidden, unread := pg.shownTold(rq.User, rq.Sharing, slug, func() bool { return pg.CanFind(rq.User, slug) })
	return !found || hidden, unread
}

// PastHiddenTold: hiddenTold for the doors to a page's past and to what
// isn't committed of it, asked of who reads that (FindsPast): an admin
// outside the main space reads the wiki's guide's, and finds the guide in
// no list.
func (pg *Pages) PastHiddenTold(rq *shared.Req, slug string) (hidden bool, unread error) {
	found, hidden, unread := pg.shownTold(rq.User, rq.Sharing, slug, func() bool { return pg.FindsPast(pg.PlaceOf(slug), rq.User) })
	return !found || hidden, unread
}

// inNoshareFolder: slug is in a folder s says is not for sharing
// (IsNoshare, its folders alone), both folded as PlaceOf folds a folder's name
// (place.FoldName), so noshare's ~/sam/ hides ~/ſam/home/x too. Or lowered as the folders are (strings.ToLower), so the dotted
// capital I, which only ToLower makes an i, hides a page as it always did.
func (pg *Pages) inNoshareFolder(s *people.Settings, slug string) bool {
	in := func(name, f string) bool { return strings.HasPrefix(name, f) || name == f[:len(f)-1] }
	low, fold := strings.ToLower(slug), place.FoldName(slug)
	for _, f := range s.NoshareFolder {
		if in(low, f) || in(fold, place.FoldName(f)) {
			return true
		}
	}
	return false
}

// SeesPast: rq's user may read the past of the page slug, for the doors
// that read nothing else (its versions, a version, a diff; Deleted Pages):
// they see the page now and read the past of its place (FindsPast), and
// this response shows it (PastHiddenTold).
// Its past asks no more: for a page's name HistoryPlaceOf is PlaceOf's or
// narrower, and CanSeeInHistory asks no more than CanSee (a task's file,
// whose past is read apart, is never a page). What is no one's now has no
// reader of its past either.
func (pg *Pages) SeesPast(rq *shared.Req, slug string) bool {
	hidden, _ := pg.PastHiddenTold(rq, slug)
	return !hidden
}

// PageMetaEntryOf: the meta entry (title, link targets, embeds' refs, ForReaders)
// of the page slug, its stamp asked of the store (Stat), then as MetaAt
// gives it. A page that isn't there, or whose
// stamp can't be read, has the slug's display name as its title and
// nothing else, and its cache entry goes: a cached entry is never served
// without a stamp it holds for.
func (pg *Pages) PageMetaEntryOf(slug string) pagefiles.PageMetaEntry {
	pi, err := pg.PageStore().Stat(context.Background(), slug)
	if err != nil {
		pg.MetaMu.Lock()
		delete(pg.MetaCache, slug)
		pg.MetaMu.Unlock()
		return noPageMeta(slug)
	}
	return pg.MetaAt(context.Background(), slug, pi.At)
}

// MetaAt: the meta entry of the page slug, which the store stamped at
// (just now: its listing or Stat), from MetaCache while the entry is of
// that stamp, else read and
// kept with the stamp of the text read. A page that can't be read has
// its display name alone, kept nowhere.
func (pg *Pages) MetaAt(ctx context.Context, slug string, at storage.Stamp) pagefiles.PageMetaEntry {
	e, _ := pg.metaRead(ctx, slug, at)
	return e
}

// metaRead: MetaAt, with the error of a page that couldn't be read.
func (pg *Pages) metaRead(ctx context.Context, slug string, at storage.Stamp) (pagefiles.PageMetaEntry, error) {
	pg.MetaMu.Lock()
	cached, ok := pg.MetaCache[slug]
	pg.MetaMu.Unlock()
	if ok && cached.At == at {
		return cached, nil
	}
	text, read, err := pg.PageStore().Read(ctx, slug)
	if err != nil {
		return noPageMeta(slug), err
	}
	entry := pg.PageMetaOf(slug, read, text)
	pg.MetaMu.Lock()
	pg.MetaCache[slug] = entry
	pg.MetaMu.Unlock()
	return entry, nil
}

// noPageMeta: the meta entry of a page that can't be read: its slug's
// display name as its title.
func noPageMeta(slug string) pagefiles.PageMetaEntry {
	return pagefiles.PageMetaEntry{Title: mdtext.SlugDisplayName(slug), Targets: map[string]bool{}}
}

// PageMetaOf: the meta entry of the page slug whose text, stamped at, is
// text: its embeds read through the kinds (Kinds), what they point to
// with code masked, whether one depends on the reader on the text as it is.
func (pg *Pages) PageMetaOf(slug string, at storage.Stamp, text string) pagefiles.PageMetaEntry {
	text = strings.ToValidUTF8(text, "�")
	// A clone: the title is a piece of the text, and would keep all of it in memory.
	f, _ := place.FromPage(slug)
	return pagefiles.PageMetaEntry{At: at, Title: strings.Clone(mdtext.PageTitle(text, slug)),
		Targets: pagefiles.PageLinkTargets(text, f, pg.Kinds), Refs: pg.Kinds.Refs(text),
		ForReaders: pg.Kinds.ForReaders(text)}
}

// LinksFrom: the From the page slug's links resolve from: the one source of it
// for pages, web and mcp. The zero From, which resolves none, where the
// slug is no one's.
func (pg *Pages) LinksFrom(slug string) place.From {
	f, _ := place.FromPage(slug)
	return f
}

// fillPageMeta: MetaCache filled for every page by one read of them all
// (the store's Texts), where it holds none yet (the first look at every
// page after a start), for a caller about to ask every page's entry: one
// walk in place of a stat and a read per page. Nothing is kept of a
// listing that failed as a whole (listed); an entry already there (asked
// meanwhile) is kept. The filled map becomes the cache (not copied: two
// maps of every page would be live at once), and the first fill that
// read pages starts FreeOS, so its garbage doesn't set the heap the idle
// process keeps.
func (pg *Pages) fillPageMeta(ctx context.Context) {
	pg.MetaMu.Lock()
	empty := len(pg.MetaCache) == 0
	pg.MetaMu.Unlock()
	if !empty {
		return
	}
	got := map[string]pagefiles.PageMetaEntry{}
	if pg.Listed(pg.PageStore().Texts(ctx, storage.Whole(), func(pi storage.PageInfo, text string) bool {
		got[pi.Slug] = pg.PageMetaOf(pi.Slug, pi.At, text)
		return true
	})) != nil {
		return
	}
	pg.MetaMu.Lock()
	for slug, e := range pg.MetaCache {
		got[slug] = e
	}
	pg.MetaCache = got
	free := !pg.metaFreed && len(got) > 0
	pg.metaFreed = pg.metaFreed || free
	pg.MetaMu.Unlock()
	if free { // not under MetaMu: a GC never holds the cache's lock
		pg.freeOS()
	}
}

// prunePageMeta drops the cache's entries of pages that aren't among pages
// (every page, as just listed): without it each deleted or renamed page
// would stay for as long as Zonewiki runs. At most once a minute: it goes
// through every page.
func (pg *Pages) prunePageMeta(pages []pagefiles.PageFile) {
	pg.MetaMu.Lock()
	defer pg.MetaMu.Unlock()
	if since := pg.Now().Sub(pg.metaPruned); since >= 0 && since < time.Minute { // not if the clock went back
		return
	}
	pg.metaPruned = pg.Now()
	there := make(map[string]bool, len(pages))
	for _, p := range pages {
		there[p.Slug] = true
	}
	for slug := range pg.MetaCache {
		if !there[slug] {
			delete(pg.MetaCache, slug)
		}
	}
}

// PageMeta: a page's title and outgoing link targets, cached by mtime.
func (pg *Pages) PageMeta(p, slug string) (string, map[string]bool) {
	e := pg.PageMetaEntryOf(slug)
	return e.Title, e.Targets
}

// ListedTitle: the title of p, a page of rq's listing (Req.ShownStats) its
// caller found not hidden from rq's user (HiddenPage, CanFind), by the
// stamp of that listing, so that its space isn't asked again for each page.
// Accepted: to a user added to the space after the listing, a page saved in
// between shows the title it had when listed, one from before they were in,
// in this one answer; the next one lists anew. In sharing mode it is the
// title of now, as HiddenPage judges a noshare tag by the text of now: a
// save that took the tag and a telling title away would else show that title.
func (pg *Pages) ListedTitle(rq *shared.Req, p pagefiles.PageStat) string {
	if rq.Sharing {
		return pg.PageMetaEntryOf(p.Slug).Title
	}
	return pg.MetaAt(rq.Context(), p.Slug, p.At).Title
}

// AllBacklinkCounts: how many pages link to each slug, of those the
// request may see (rq nil: all). Accepted: a page whose noshare tag and
// links one save took away after the listing counts in sharing mode by the
// links it had when listed, a number that names no page. unread where a page
// they may see couldn't be read, or listed (leftOut): its links aren't
// counted, so a page may have more, and one with none may have some.
func (pg *Pages) AllBacklinkCounts(rq *shared.Req) (counts map[string]int, unread error) {
	counts = map[string]int{}
	stats, _, err := rq.ShownStats(pg.Shared)
	if err != nil {
		return counts, err
	}
	pg.fillPageMeta(rq.Context())
	for _, p := range stats {
		if pg.HiddenPage(rq, p.Slug) {
			continue
		}
		e, _, err := pg.metaSaid(rq, p)
		if err != nil {
			unread = fmt.Errorf("the links of %s: %w", p.Slug, err)
			continue
		}
		for t := range e.Targets {
			if t != p.Slug {
				counts[t]++
			}
		}
	}
	return counts, cmp.Or(unread, pg.leftOut(rq, ""))
}

// metaSaid: the meta entry of p, a page of rq's listing, by the stamp of
// that listing, ok where it was read. The error, which the log is told once,
// where it couldn't be; none of a page gone meanwhile.
func (pg *Pages) metaSaid(rq *shared.Req, p pagefiles.PageStat) (e pagefiles.PageMetaEntry, ok bool, err error) {
	e, err = pg.metaRead(rq.Context(), p.Slug, p.At)
	if err == nil || IsNoPage(err) {
		return e, err == nil, nil
	}
	if p.At != (storage.Stamp{}) && rq.Context().Err() == nil { // one without a stamp its listing logged
		pg.SaidUnread(p.Slug, err)
	}
	return e, false, err
}

// FindBacklinks: those of listed with a link to slug that rq shows
// (pagesWith). listed is the door's own listing, and what couldn't
// be listed the door's to say (Backlinks refuses, the tools' linkStats names
// it): of a page that isn't in listed this says nothing. The error where a
// page rq shows couldn't be read, not one gone meanwhile: it may link to
// slug, and those found of the others come with it.
func (pg *Pages) FindBacklinks(rq *shared.Req, slug string, listed []pagefiles.PageStat) (out []pagefiles.PageRef, unread error) {
	return pg.pagesWith(rq, slug, listed, linksTo(slug))
}

// linksTo: whether a page of that meta entry links to slug.
func linksTo(slug string) func(string, pagefiles.PageMetaEntry) bool {
	return func(_ string, e pagefiles.PageMetaEntry) bool { return e.Targets[slug] }
}

// pagesWith: those of listed but the page but whose meta entry has says yes
// to and that rq shows (HiddenPage; rq nil: all), A–Z by title, each page's
// entry by the stamp of that listing (MetaAt): no page asked again for its
// own. Who sees them is asked once all are read, so that a space its user
// was taken out of meanwhile shows none. unread: FindBacklinks'.
func (pg *Pages) pagesWith(rq *shared.Req, but string, listed []pagefiles.PageStat, has func(slug string, e pagefiles.PageMetaEntry) bool) (out []pagefiles.PageRef, unread error) {
	pg.fillPageMeta(rq.Context())
	failed := map[string]error{}
	for _, p := range listed {
		if p.Slug == but {
			continue
		}
		if e, ok, err := pg.metaSaid(rq, p); err != nil {
			failed[p.Slug] = err
		} else if ok && has(p.Slug, e) {
			out = append(out, pagefiles.PageRef{Slug: p.Slug, Title: e.Title})
		}
	}
	for s, err := range failed {
		if !pg.HiddenPage(rq, s) {
			unread = fmt.Errorf("the links of %s: %w", s, err)
		}
	}
	out = slices.DeleteFunc(out, func(b pagefiles.PageRef) bool { return pg.HiddenPage(rq, b.Slug) })
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out, unread
}

// Backlinks: FindBacklinks among the pages the request lists (ShownWith).
func (pg *Pages) Backlinks(rq *shared.Req, slug string) (out []pagefiles.PageRef, unread, err error) {
	return pg.ShownWith(rq, slug, linksTo(slug))
}

// ShownWith: the pages the request lists, but the page but, that has says
// yes to (pagesWith). err of a listing that failed for what the request's
// user sees (ShownStats), or of a request that ended, never "there are
// none"; unread where a page they find couldn't be read, or a folder of
// theirs not listed: out may lack some then.
func (pg *Pages) ShownWith(rq *shared.Req, but string, has func(slug string, e pagefiles.PageMetaEntry) bool) (out []pagefiles.PageRef, unread, err error) {
	stats, whole, err := rq.ShownStats(pg.Shared)
	if err != nil {
		return nil, nil, err
	}
	out, unread = pg.pagesWith(rq, but, stats, has)
	if err := rq.Context().Err(); err != nil {
		return nil, nil, err
	}
	if whole {
		listed := make([]pagefiles.PageFile, 0, len(stats))
		for _, p := range stats {
			listed = append(listed, p.PageFile)
		}
		pg.prunePageMeta(listed)
	}
	return out, cmp.Or(unread, pg.leftOut(rq, but)), nil
}

// errLeftOut: why a list of pages may lack some: the listing it goes by
// went past them; which ones is logged where it was made.
var errLeftOut = errors.New("the pages' listing went past some it couldn't read")

// leftOut: errLeftOut where the request's listing went past a page rq shows,
// other than but, or a folder whose pages it would show (Req.LeftOut).
func (pg *Pages) leftOut(rq *shared.Req, but string) error {
	slugs, folders := rq.LeftOut()
	if slices.ContainsFunc(slugs, func(s string) bool { return s != but && !pg.HiddenPage(rq, s) }) ||
		slices.ContainsFunc(folders, func(f string) bool { return !pg.HiddenPage(rq, f+"/x") }) {
		return errLeftOut
	}
	return nil
}

// NoOnesFolder: what is said of slug, a page or a folder no one may write
// whoever asks, by its name alone (KeptNowhere): a path of no
// space's store. It tells nothing of whether anything lies there. ok
// false for any other slug, which is a user's or a group's folder to the
// refusal.
func (pg *Pages) NoOnesFolder(slug string) (why said, ok bool) {
	if !pg.KeptNowhere(slug) {
		return why, false
	}
	return msgFolderOfNoSpace.With(), true
}

// NotYoursFolder: what is said of a folder a page can't go to because its
// place isn't the user's: one sentence whoever's it is, and whether or not
// there is such a place (msgFolderNotYours); or what is no one's by its
// name alone, whoever asks (NoOnesFolder).
func (pg *Pages) NotYoursFolder(slug string) said {
	if why, ok := pg.NoOnesFolder(slug); ok {
		return why
	}
	return msgFolderNotYours.With()
}

// FolderChoices: PageFolders where the user may put a page (MayMakePageIn: not
// a space they read alone), with the user's own places first and named:
// their private folder and the folders of their groups, then what is in
// them, then the wiki's folders, each A–Z. What is typed and saved is the
// path all the same.
func (pg *Pages) FolderChoices(rq *shared.Req) []pagefiles.FolderChoice {
	var own, wiki []pagefiles.FolderChoice
	for _, f := range pg.pageFolders(rq) {
		p := pg.PlaceIn(f)
		_, kept := p.Folder()
		switch {
		case !pg.MayMakePageIn(rq.Who(), f):
		case f == p.LinkedFolder() && (pg.Own(p, rq.Who()) || p.ForMembers()):
			own = append(own, pagefiles.FolderChoice{Path: f, Label: access.SignedText(p, pg.FolderLabel(p, f, rq.Who()))})
		case p.Shared():
			wiki = append(wiki, pagefiles.FolderChoice{Path: f})
		case !kept, p.WikiGuide():
			// no one's: what is put there no one sees;
			// the wiki's guide's, which an admin writes, offered to none.
		default:
			own = append(own, pagefiles.FolderChoice{Path: f})
		}
	}
	return append(own, wiki...)
}

// pageFolders: the folders that hold pages, A–Z, for filing a note
// (hidden pages don't name theirs in sharing mode).
func (pg *Pages) pageFolders(rq *shared.Req) []string {
	set := map[string]bool{}
	for _, p := range pg.PagesAround(rq.Who()) {
		if pg.HiddenPage(rq, p.Slug) {
			continue
		}
		parts := strings.Split(p.Slug, "/")
		parts = parts[:len(parts)-1]
		for i := 1; i <= len(parts); i++ {
			set[strings.Join(parts[:i], "/")] = true
		}
	}
	// The folders of the user's groups are there before a page is.
	if rq != nil && !rq.Sharing {
		for _, p := range pg.SpacePlaces(rq.User) {
			set[p.LinkedFolder()] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// NameUnusable: the refusal of a typed page's or folder's name that the
// place.Slug slugs to nothing (a climb, a "~" that is no private
// space's, "!!!"), quoting it, spaces trimmed: said where the doors that
// slug a typed name would otherwise fall back to another name or say
// nothing. One led by "~" that is in no user's space
// (~alice/x) is told where a user's pages are.
// Open to the doors as a pure function of a typed name.
//
//zone:door
func NameUnusable(typed string) error {
	typed = strings.TrimSpace(typed)
	if _, _, kept := place.StoreOf(strings.TrimRight(typed, "/") + "/."); !kept && strings.HasPrefix(typed, place.UserMark) {
		return refusal.Refuse(msgNameUnusableUsers, typed)
	}
	return refusal.Refuse(msgNameUnusable, typed)
}

// PageFromInput: the slug a page field names for user: a slug,
// /page/<slug> (an #anchor dropped) or the page's name. The store is
// asked whether the text as typed is a page only where user sees its
// place (NameFor); elsewhere it is the name as the layout spells it, the
// same whether the place is made, listed or absent.
func (pg *Pages) PageFromInput(user access.Asker, raw string) string {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "/page/")
	raw, _, _ = strings.Cut(raw, "#")
	raw = strings.Trim(raw, "/")
	if raw != "" && pg.NameFor(user, raw) == access.NameKept {
		there, err := pg.PageInStore(context.Background(), raw)
		if err != nil {
			oplog.Logf("a page field's %q couldn't be looked up: %v", raw, err)
		}
		if there {
			return raw
		}
	}
	return place.Slug(raw)
}

// FmtDate: the day of t in the wiki's timezone (Zone), as YYYY-MM-DD.
func (pg *Pages) FmtDate(t time.Time) string { return t.In(pg.Zone()).Format("2006-01-02") }
