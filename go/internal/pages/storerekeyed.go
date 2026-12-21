// The links of a store whose key changed (Share… and Make private rename
// a space's folder with its .git: design rps-6e B, steps 4 and 5): its
// own pages' addresses of itself, and the links elsewhere, each computed
// from the rename pair alone, so a second run finds nothing to change.

package pages

import (
	"context"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// rekeyedSlug: slug, a rel of the store old, as the same rel of the store
// new; ok false for a rel of no page of old (old itself, another store's).
func rekeyedSlug(slug, old, new string) (string, bool) {
	rest, ok := strings.CutPrefix(slug, old+"/")
	if !ok || rest == "" {
		return "", false
	}
	return new + "/" + rest, true
}

// rekeyLinks: text, whose links resolve from f and whose readers are
// those of readers' place, with every link that names a rel of the store
// old (a wikilink by any rel it may name, place.LinkCandidates, no page
// asked; a markdown link by place.ResolveHref) pointed at the same rel of
// new, in its own form (place.LinkFor, place.HrefFor), its anchor, words
// and title kept; an unlabelled wikilink keeps its words where not every
// reader sees new (keepWords, asked under s). A link f can't write the new
// rel for stays as written, so does code. Every destination the render
// reads is walked (WalkFormatLinks), as rebaseLinks walks them under
// SpaceStores, the only layout whose stores are spaces.
func (pg *Pages) rekeyLinks(s *people.Settings, text string, f place.From, readers place.Place, old, new string) string {
	link := func(m string) string {
		l := mdtext.ParseWikilink(m)
		page := strings.TrimSpace(l.Page)
		for _, c := range place.LinkCandidates(f, page) {
			n, ok := rekeyedSlug(c, old, new)
			if !ok {
				continue
			}
			written := place.LinkFor(f, page, n)
			if written == "" {
				return m
			}
			l.Page = n
			l = pg.keepWords(s, l, m, readers)
			l.Page = written
			return l.String()
		}
		return m
	}
	href := func(href string) (string, bool) {
		target, form, ok := place.ResolveHref(f, href)
		if !ok {
			return "", false
		}
		n, ok := rekeyedSlug(target, old, new)
		if !ok {
			return "", false
		}
		out := place.HrefFor(f, n, form)
		return out, out != ""
	}
	return WalkFormatLinks(text, link, href, func(string) {})
}

// rekeyedPageText: the page slug's text with its links to the store old
// pointed at new (rekeyLinks, from where the page is now, its readers
// its place's, asked under user's settings).
func (pg *Pages) rekeyedPageText(user access.Asker, text, slug, old, new string) string {
	return pg.rekeyLinks(pg.SettingsUnder(user), text, pg.LinksFrom(slug), pg.PlaceOf(slug), old, new)
}

// RekeyedTaskText: a task's text of owner's files with its links to the
// store old pointed at new (rekeyLinks, from the owner's space, its
// readers TaskReaders), asked under user's settings.
func (pg *Pages) RekeyedTaskText(user access.Asker, owner access.Owner, text, old, new string) string {
	return pg.rekeyLinks(pg.SettingsUnder(user), text, pg.taskLinksFrom(owner), pg.TaskReaders(owner), old, new)
}

// rekeyedPlace: the place whose store's folder is key (a page's rel in it
// read, as access's storePlace reads one).
func (pg *Pages) rekeyedPlace(key string) place.Place { return pg.PlaceOf(key + "/x") }

// OwnAddressWrites: step 4's pages of a store renamed from old to new: each
// page of new whose text names its own store by its old key (an
// absolute address of itself, "/old/…", "/page/old/…"), with those links
// pointed at new (rekeyedPageText); the stamp each was read at, by path,
// which its write expects; and the pages that couldn't be read or listed,
// which keep their links. For the operation's one commit in new, beside
// the home text and the tasks (whose texts RekeyedTaskText gives).
func (pg *Pages) OwnAddressWrites(user access.Asker, old, new string) ([]pagefiles.FileWrite, map[string]storage.Stamp, []error) {
	return pg.rekeyedWrites(user, old, new, func(slug string) bool { return strings.HasPrefix(slug, new+"/") })
}

// rekeyedWrites: the pages whose slugs take says yes to, each read and
// its links to old pointed at new where that changes it
// (rekeyedPageText), with the stamps read and what couldn't be read.
func (pg *Pages) rekeyedWrites(user access.Asker, old, new string, take func(slug string) bool) ([]pagefiles.FileWrite, map[string]storage.Stamp, []error) {
	var files []pagefiles.FileWrite
	at := map[string]storage.Stamp{}
	pages, errs := pg.relinkPages()
	for _, p := range pages {
		if !take(p.Slug) {
			continue
		}
		content, stamp, err := pg.PageStore().Read(context.Background(), p.Slug)
		if err != nil {
			errs = append(errs, &pagefiles.FileErr{Path: p.Path, Err: err})
			continue
		}
		if n := pg.rekeyedPageText(user, content, p.Slug, old, new); n != content {
			at[p.Path] = stamp
			files = append(files, pagefiles.FileWrite{Path: p.Path, Text: &n, MayFail: true})
		}
	}
	return files, at, errs
}

// RepointRekeyed: step 5 of a store renamed from old to new by user: the
// links to old in the pages and task files of every other place whose
// readers all see new (FollowsInto, as a move's links follow: the user's
// own private spaces, and a made space's members' where new is one they
// are all in), pointed at new, a guide user doesn't write keeping its
// own (GuideRefused); new's own pages and tasks are step 4's
// (OwnAddressWrites), never written here. One landing of Zonewiki's a
// place (landTheirs), in words that name nothing (MovedLinksPointed:
// new lies in another store than any file it writes). Elsewhere the
// links keep the old address (docs/spec/spaces.md, What a move does to
// links). written: the files placed; err: landTheirs' and linkErrors'
// LinksLeft of what user sees, nil for none. Under the page lock.
func (pg *Pages) RepointRekeyed(ph shared.PagesHeld, user access.Asker, old, new string) (written []string, err error) {
	if err := pg.CheckHeld(ph, "RepointRekeyed"); err != nil {
		return nil, err
	}
	own := pg.rekeyedPlace(new)
	into := pg.FollowsInto(user, []place.Place{own})
	files, at, errs := pg.rekeyedWrites(user, old, new, func(slug string) bool {
		return !strings.HasPrefix(slug, new+"/") && into(pg.PlaceOf(slug)) && !pg.GuideRefused(user, slug)
	})
	rewrite := func(owner access.Owner, text string) string {
		if readers := pg.TaskReaders(owner); readers == own || !into(readers) {
			return text
		}
		return pg.RekeyedTaskText(user, owner, text, old, new)
	}
	written, theirErr := pg.landTheirs(ph, user, theirLinks{pages: files, at: at, rewrite: rewrite,
		mine: func(access.Owner) bool { return false }}, new+"/")
	return written, moreLinksLeft(pg.linkErrors(user, errs), theirErr)
}
