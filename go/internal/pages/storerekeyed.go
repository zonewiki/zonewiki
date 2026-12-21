// The links of a store whose key changed (Share… and Make private rename
// a space's folder with its .git: design rps-6e B, steps 4 and 5): its
// own pages' addresses of itself, and the links elsewhere, each computed
// from the rename pair alone, so a second run finds nothing to change.

package pages

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasksyntax"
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
// matched, with a fragment or query of its own ("/page/old#top"), as the
// same address in new, the fragment or query kept; ok false for any
// other. No page answers the first (a store's folder is none), but a
// reader follows it as the space's: it names old as much as a page's
// address does.
func rekeyedFolderHref(href, old, new string) (string, bool) {
	path, tail := cutHrefTail(href)
	if rest, ok := cutFoldedPrefix(path, "/page/"+old); ok && (rest == "" || rest == "/") {
		return "/page/" + new + rest + tail, true
	}
	if rest, ok := cutFoldedPrefix(path, "/folder/"+old); ok && (rest == "" || strings.HasPrefix(rest, "/")) {
		return "/folder/" + new + rest + tail, true
	}
	return "", false
}

// rekeyedUploadHref: href, the address of an upload of the place old
// keeps its uploads at (/uploads/<old>/<file>, Place.UploadsSpace, in any
// case of old), as the same file's at new, a fragment or query kept; ok
// false for any other, and where either place has no such address.
func rekeyedUploadHref(href string, old, new place.Place) (string, bool) {
	from, ok1 := old.UploadsSpace()
	to, ok2 := new.UploadsSpace()
	path, tail := cutHrefTail(href)
	file, ok := cutFoldedPrefix(path, place.UploadsPrefix+from+"/")
	if !ok1 || !ok2 || !ok || file == "" || strings.Contains(file, "/") {
		return "", false
	}
	return place.UploadsPrefix + to + "/" + file + tail, true
}

// cutHrefTail: href parted before its query or fragment ("?", "#").
func cutHrefTail(href string) (path, tail string) {
	if i := strings.IndexAny(href, "?#"); i >= 0 {
		return href[:i], href[i:]
	}
	return href, ""
}

// cutFoldedPrefix: strings.CutPrefix, the prefix matched in any case.
func cutFoldedPrefix(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return "", false
	}
	return s[len(prefix):], true
}

// listRefs: how a list's address in a text read in a space as own reads
// it (whose private/ it is) is rewritten by r: one that names a list of
// From names the list of the same name of To, as the space it is read in
// writes it (ListRefOn; a text of From's own is read in To now); any
// other stays.
func (r StoreRename) listRefs(own access.Owner) func(ref string, home access.Owner) string {
	return func(ref string, home access.Owner) string {
		owner, name, ok := tasksyntax.AddressedList(ref, home, own)
		if !ok || owner != r.From {
			return ref
		}
		if home == r.From {
			home = r.To
		}
		return tasksyntax.ListRefOn(r.To, name, home)
	}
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
// (rekeyedUploadHref) and a list's address that names one of From's
// (listRefs: an embed's, a /tasks?list= link's). A link f can't write the
// new rel for stays as written, so does code. Every destination the render
// reads is walked (WalkFormatLinks), as rebaseLinks walks them under
// SpaceStores, the only layout whose stores are spaces.
func (pg *Pages) rekeyLinks(s *people.Settings, text string, f place.From, readers place.Place, owner access.Owner, r StoreRename) string {
	old, new := r.Old, r.New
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
		if out, ok := rekeyedUploadHref(href, pg.OwnerPlace(r.From), pg.OwnerPlace(r.To)); ok {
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
	own := r.textOwner(owner)
	return tasksyntax.RenameListInText(WalkFormatLinks(text, link, href, func(string) {}), own, r.listRefs(own))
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

// rekeyedPlace: the place whose store's folder is key (a page's rel in it
// read, as access's storePlace reads one).
func (pg *Pages) rekeyedPlace(key string) place.Place { return pg.PlaceOf(key + "/x") }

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
	files, at, errs := pg.rekeyedWrites(user, r, func(slug string) bool { return strings.HasPrefix(slug, r.New+"/") })
	return files, at, errors.Join(errs...)
}

// LandSpaceOwn: step 4 of a space's store renamed from old to new by
// user, its one commit in new in the words message: its pages' own
// addresses re-pointed (ownAddressWrites); its home (new's index) given
// the text home says where it says one (home is told the home's text,
// "" with false where there is none; a home that can't be read is said
// in the log and left); and tasks' task writes, planned under the task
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
	lands = pg.spaceOwnHome(place.IndexOf(r.New), lands, home)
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
// lands holds one.
func (pg *Pages) spaceOwnHome(slug string, lands []shared.FileLand, home func(string, bool) (string, bool)) []shared.FileLand {
	text, at, err := pg.PageStore().Read(context.Background(), slug)
	if err != nil && !errors.Is(err, storage.ErrNotExist) {
		oplog.Logf("the home %s was left as it was: it couldn't be read: %v", slug, err)
		return lands
	}
	n, ok := home(text, err == nil)
	if !ok {
		return lands
	}
	p := filepath.Join(pg.Cfg.Data, filepath.FromSlash(slug)+".md")
	for i, l := range lands {
		if l.Path == p {
			lands[i].Text = &n
			return lands
		}
	}
	return append(lands, shared.FileLand{Path: p, Text: &n, At: at, MayFail: true})
}

// rekeyedWrites: the pages whose slugs take says yes to, each read and
// its links to old pointed at new where that changes it
// (rekeyedPageText), with the stamps read and what couldn't be read.
func (pg *Pages) rekeyedWrites(user access.Asker, r StoreRename, take func(slug string) bool) ([]pagefiles.FileWrite, map[string]storage.Stamp, []error) {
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
		if n := pg.rekeyedPageText(user, content, p.Slug, r); n != content {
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
// (ownAddressWrites), never written here. One landing of Zonewiki's a
// place (landTheirs), in words that name nothing (MovedLinksPointed:
// new lies in another store than any file it writes). Elsewhere the
// links keep the old address (docs/spec/spaces.md, What a move does to
// links). written: the files placed; left: whether anything wasn't
// re-pointed, in a place user sees or not (a file unread or unlisted, a
// landing refused or not committed), so the operation's intent may be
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
	files, at, errs := pg.rekeyedWrites(user, r, func(slug string) bool {
		return !strings.HasPrefix(slug, r.New+"/") && into(pg.PlaceOf(slug)) && !pg.GuideRefused(user, slug)
	})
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
