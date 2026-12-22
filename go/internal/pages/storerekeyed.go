// The links of a store whose key changed (Share… and Make private rename
// a space's folder with its .git: design rps-6e B, steps 4 and 5): its
// own pages' addresses of itself, and the links elsewhere, each computed
// from the rename pair alone, so a second run finds nothing to change.

package pages

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/embeds"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// StoreRename: a space's store renamed by Share… or Make private: its
// key before and after (Old, New: the folder of its pages), and whose its
// tasks and lists are before and after (From, To: a made space's, a
// private space's).
type StoreRename struct {
	Old, New string
	From, To access.Owner
}

// rekeyedSlug: slug, a rel of the store old, as the same rel of the store
// new; ok false for a rel of no page of old (old itself, another store's).
func rekeyedSlug(slug, old, new string) (string, bool) {
	rest, ok := strings.CutPrefix(slug, old+"/")
	if !ok || rest == "" {
		return "", false
	}
	return new + "/" + rest, true
}

// rekeyedFolderHref: href, an address of the store old's folder itself
// ("/page/old", "/page/old/") or of a folder listing in it
// ("/folder/old", "/folder/old/…"), in any case as a folder's name is
// matched, as the same address in new (its fragment or query kept by
// WalkFormatLinks, which hands href without them); ok false for any
// other. No page answers the first (a store's folder is none), but a
// reader follows it as the space's: it names old as much as a page's
// address does.
func rekeyedFolderHref(href, old, new string) (string, bool) {
	if rest, ok := cutFoldedPrefix(href, "/page/"+old); ok && (rest == "" || rest == "/") {
		return "/page/" + new + rest, true
	}
	if rest, ok := cutFoldedPrefix(href, "/folder/"+old); ok && (rest == "" || strings.HasPrefix(rest, "/")) {
		return "/folder/" + new + rest, true
	}
	return "", false
}

// rekeyedUploadHref: href, the address of an upload of the place old in
// any form the wiki serves one under and with its own address before it
// or not (ParseUploadRef; host: the wiki's own), as the same file's at
// new in the same form (/uploads/<old>/<file>, <old> in any case, the
// older /spaces/<old>/_assets/<file>). By the names alone: old is no
// place any more. ok false for any other, and where either place has no
// such address.
func rekeyedUploadHref(href, host string, old, new place.Place) (string, bool) {
	from, ok := old.UploadsSpace()
	u, isUpload := ParseUploadRef(href, host)
	if !ok || !isUpload || !strings.EqualFold(place.UploadSpaceName(u.Folder), from) {
		return "", false
	}
	out := pagefiles.UploadURL(new, u.File)
	if u.Addr {
		out = pagefiles.UploadAddressURL(new, u.File)
	}
	return u.Site + out, out != ""
}

// cutFoldedPrefix: strings.CutPrefix, the prefix matched in any case.
func cutFoldedPrefix(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return "", false
	}
	return s[len(prefix):], true
}

// textOwner: whose lists a text of owner's place names as written: a
// text of new's own was written in old (From's), any other where it is.
func (r StoreRename) textOwner(owner access.Owner) access.Owner {
	if owner == r.To {
		return r.From
	}
	return owner
}

// rekeyLinks: text, whose links resolve from f, whose readers are those
// of readers' place and whose lists are read as owner's (textOwner), with
// every link that names a rel of the store
// old (a wikilink by any rel it may name, place.LinkCandidates, no page
// asked; a markdown link by place.ResolveHref) pointed at the same rel of
// new, in its own form (place.LinkFor, place.HrefFor), its anchor, words
// and title kept; an unlabelled wikilink keeps its words where not every
// reader sees new (keepWords, asked under s). A link to old's folder
// itself ([[/old]], rekeyedFolderHref's) is pointed at new's the same way,
// "/"-led as it was written; so is an upload's absolute address
// (rekeyedUploadHref), and a list's address that names one of From's (an
// embed's, a /tasks?list= link's) by the kinds (Kinds.Rewrite, a move
// whose Space is r's: the tasks' kind renames it). A link f can't write the
// new rel for stays as written, so does code. Every destination the render
// reads is walked (WalkFormatLinks), as rebaseLinks walks them under
// SpaceStores, the only layout whose stores are spaces.
func (pg *Pages) rekeyLinks(s *people.Settings, text string, f place.From, readers place.Place, owner access.Owner, r StoreRename) string {
	old, new, host := r.Old, r.New, pg.ownHost()
	link := func(m string) string {
		l := mdtext.ParseWikilink(m)
		page := strings.TrimSpace(l.Page)
		if folder, slash := strings.CutSuffix(page, "/"); strings.EqualFold(folder, "/"+old) {
			l.Page = place.IndexOf(new) // a page of new's place, which keepWords asks for
			l = pg.keepWords(s, l, m, readers)
			l.Page = "/" + new
			if slash {
				l.Page += "/"
			}
			return l.String()
		}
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
		if out, ok := rekeyedFolderHref(href, old, new); ok {
			return out, true
		}
		if out, ok := rekeyedUploadHref(href, host, pg.OwnerPlace(r.From), pg.OwnerPlace(r.To)); ok {
			return out, true
		}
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
	lists := embeds.SpaceRename{From: r.From.String(), To: r.To.String(), Home: r.textOwner(owner).String()}
	return pg.Kinds.Rewrite(WalkFormatLinks(text, link, href, func(string) {}), embeds.Move{Space: &lists})
}

// rekeyedPageText: the page slug's text with its links to the store
// r.Old pointed at r.New (rekeyLinks, from where the page is now, its
// readers its place's, its lists read as its space's, asked under user's
// settings).
func (pg *Pages) rekeyedPageText(user access.Asker, text, slug string, r StoreRename) string {
	return pg.rekeyLinks(pg.SettingsUnder(user), text, pg.LinksFrom(slug), pg.PlaceOf(slug), pg.ListsOwnerAt(slug), r)
}

// RekeyedTaskText: a task's text of owner's files with its links to the
// store r.Old pointed at r.New (rekeyLinks, from the owner's space, its
// readers TaskReaders), asked under user's settings.
func (pg *Pages) RekeyedTaskText(user access.Asker, owner access.Owner, text string, r StoreRename) string {
	return pg.rekeyLinks(pg.SettingsUnder(user), text, pg.taskLinksFrom(owner), pg.TaskReaders(owner), owner, r)
}

// rekeyedPlace: the place whose store's folder is key.
func (pg *Pages) rekeyedPlace(key string) place.Place { return pg.PlaceIn(key) }

// ownAddressWrites: step 4's pages of a store renamed from old to new: each
// page of new whose text names its own store by its old key (an
// absolute address of itself, "/old/…", "/page/old/…"), with those links
// pointed at new (rekeyedPageText); the stamp each was read at, by path,
// which its write expects; and err, the pages that couldn't be read or
// listed, which keep their links (nil for none). For the operation's one
// commit in new, beside the home text and the tasks (whose texts
// RekeyedTaskText gives). Each write may fail (MayFail: a hand edit after
// the read refuses it), so step 4 is done, and its stage may advance,
// only where err is nil and every write landed; else a rerun reads the
// pages again. Under the page lock, so the read and the landing are one
// view.
func (pg *Pages) ownAddressWrites(ph shared.PagesHeld, user access.Asker, r StoreRename) ([]pagefiles.FileWrite, map[string]storage.Stamp, error) {
	if err := pg.CheckHeld(ph, "LandSpaceOwn"); err != nil {
		return nil, nil, err
	}
	pages, err := pg.folderPages(context.Background(), r.New) // no other space is listed
	if err != nil {
		oplog.Logf("re-pointing %s's own links: %v", r.New, err)
		err = errPagesUnlisted
	}
	files, at, errs := pg.rekeyedWrites(user, r, pages)
	return files, at, errors.Join(append(errs, err)...)
}

// LandSpaceOwn: step 4 of a space's store renamed from old to new by
// user, its one commit in new in the words message: its pages' own
// addresses re-pointed (ownAddressWrites); its home (new's index) given
// the text home says where it says one (home is told the home's text,
// "" with false where there is none; a home that can't be read is an
// error, step 4 not done); and tasks' task writes, planned under the task
// files' lock and settled by the landing. Done only where every page
// was read and every file landed: else the error, read again by the
// next run, whose reads find what landed already (a run after it landed
// writes nothing). Under the page lock.
func (pg *Pages) LandSpaceOwn(ph shared.PagesHeld, user access.Asker, r StoreRename, message string, home func(text string, there bool) (string, bool), tasks func() (taskfiles.TaskLanding, error)) error {
	if err := pg.CheckHeld(ph, "LandSpaceOwn"); err != nil {
		return err
	}
	files, at, err := pg.ownAddressWrites(ph, user, r)
	if err != nil {
		return err
	}
	var lands []shared.FileLand
	for _, w := range files {
		lands = append(lands, shared.FileLand{Path: w.Path, Text: w.Text, At: at[w.Path], MayFail: w.MayFail})
	}
	if lands, err = pg.spaceOwnHome(place.IndexOf(r.New), lands, home); err != nil {
		return err
	}
	pg.TaskFiles.Lock()
	defer pg.TaskFiles.Unlock()
	tl, err := tasks()
	if err != nil {
		return err
	}
	if len(lands) == 0 && len(tl.Writes) == 0 {
		return nil
	}
	_, landed, err := pg.LandFiles(ph, user, lands, shared.FileWrites{Asked: true, Tasks: tl}, store.Landing{User: user.Name, Message: message, AsksNoRoom: true})
	if tl.Settle != nil {
		tl.Settle(landed.D, cmp.Or(landed.Err, err))
	}
	return errors.Join(err, landed.Failed)
}

// spaceOwnHome: lands with the home at slug given the text home says
// (LandSpaceOwn), taking the place of its own addresses' write where
// lands holds one; an error where the home can't be read (step 4 not
// done, its stage kept, read again by the next run).
func (pg *Pages) spaceOwnHome(slug string, lands []shared.FileLand, home func(string, bool) (string, bool)) ([]shared.FileLand, error) {
	text, at, err := pg.PageStore().Read(context.Background(), slug)
	if err != nil && !errors.Is(err, storage.ErrNotExist) {
		return lands, fmt.Errorf("the home %s couldn't be read: the space's own commit waits for it: %w", slug, err)
	}
	n, ok := home(text, err == nil)
	if !ok {
		return lands, nil
	}
	p := filepath.Join(pg.Cfg.Data, filepath.FromSlash(slug)+".md")
	for i, l := range lands {
		if l.Path == p {
			lands[i].Text = &n
			return lands, nil
		}
	}
	return append(lands, shared.FileLand{Path: p, Text: &n, At: at, MayFail: true}), nil
}

// rekeyedWrites: pages, each read and its links to old pointed at new where that changes it
// (rekeyedPageText), with the stamps read and what couldn't be read.
func (pg *Pages) rekeyedWrites(user access.Asker, r StoreRename, pages []pagefiles.PageFile) (files []pagefiles.FileWrite, _ map[string]storage.Stamp, errs []error) {
	at := map[string]storage.Stamp{}
	for _, p := range pages {
		content, stamp, err := pg.PageStore().Read(context.Background(), p.Slug)
		if err != nil {
			errs = append(errs, &pagefiles.FileErr{Path: p.Path, Err: err})
			continue
		}
		if n := pg.rekeyedPageText(user, content, p.Slug, r); n != content {
			at[p.Path] = stamp
			files = append(files, pagefiles.FileWrite{Path: p.Path, Text: &n, MayFail: true})
		}
	}
	return files, at, errs
}

// errGuideUnread: why a page keeps its links to a store renamed for now
// (RepointRekeyed).
var errGuideUnread = errors.New("its links wait for a guide that can't be read")

// RepointRekeyed: step 5 of a store renamed from old to new by user: the
// links to old in the pages and task files of every other place whose
// readers all see new (FollowsInto, as a move's links follow: the user's
// own private spaces, and a made space's members' where new is one they
// are all in), pointed at new, a guide user doesn't write keeping its
// own (GuideRefused); new's own pages and tasks are step 4's
// (ownAddressWrites), never written here. One landing of Zonewiki's a
// place (landTheirs), in words that name nothing (MovedLinksPointed:
// new lies in another store than any file it writes). Elsewhere the
// links keep the old address (docs/spec/spaces.md, What a move does to
// links). written: the files placed; left: whether anything wasn't
// re-pointed, in a place user sees or not (a file unread or unlisted, a
// guide unread that may pull a page in, a landing refused or not committed), so the operation's intent may be
// removed only where left is false, and stays for a rerun where it is
// true or err is not nil (the task files of places whose links stay
// aren't read, so one unreadable there leaves nothing); err: landTheirs' and linkErrors' LinksLeft of
// what user sees, nil for none (what they are told, never whether step 5
// is done). Under the page lock.
func (pg *Pages) RepointRekeyed(ph shared.PagesHeld, user access.Asker, r StoreRename) (written []string, left bool, err error) {
	if err := pg.CheckHeld(ph, "RepointRekeyed"); err != nil {
		return nil, true, err
	}
	own := pg.rekeyedPlace(r.New)
	into := pg.FollowsInto(user, []place.Place{own})
	pages, errs := pg.relinkPages(into, nil)
	pages = slices.DeleteFunc(pages, func(p pagefiles.PageFile) bool {
		if strings.HasPrefix(p.Slug, r.New+"/") || !into(pg.PlaceOf(p.Slug)) {
			return true
		}
		refused := pg.GuideRefused(user, p.Slug)
		if refused && !pg.GuidePage(p.Slug) { // no guide's, but one that may pull it in can't be read now: not done
			errs = append(errs, &pagefiles.FileErr{Path: p.Path, Err: errGuideUnread})
		}
		return refused
	})
	files, at, unread := pg.rekeyedWrites(user, r, pages)
	errs = append(errs, unread...)
	// The task files of new's own place (step 4's) and of places whose
	// links stay are left out, never read: one that can't be read there
	// would set left for a file step 5 never writes, and keep the
	// operation's intent open at every start.
	kept := func(owner access.Owner) bool {
		readers := pg.TaskReaders(owner)
		return readers == own || !into(readers)
	}
	rewrite := func(owner access.Owner, text string) string {
		return pg.RekeyedTaskText(user, owner, text, r)
	}
	written, theirLeft, theirErr := pg.landTheirs(ph, user, theirLinks{pages: files, at: at, rewrite: rewrite, mine: kept}, r.New+"/")
	return written, theirLeft || len(leafErrors(errs)) > 0, moreLinksLeft(pg.linkErrors(user, errs), theirErr)
}
