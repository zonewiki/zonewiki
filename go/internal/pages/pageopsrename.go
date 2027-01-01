// Page operations, renames: a page, a folder of pages (a tag's is
// tagrename.go). The door every write goes through is placelanding.go.

package pages

import (
	"context"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// CheckRename: why user can't rename slug to newSlug, if not; else the
// files of both. The MCP tool asks it before it asks for the guides. yes:
// the digest of the question of a move to another space the door put and
// was told yes to, "" for none (checkReaders).
func (pg *Pages) CheckRename(user access.Asker, slug, newSlug, yes string) (path, newPath string, err error) {
	slug, newSlug = entryName(slug), entryName(newSlug)
	if path, err = pg.WritablePage(user, slug); err != nil {
		return "", "", err
	}
	switch {
	case pg.IsProtected(slug):
		err = refusal.RefuseAs(refusal.RefusedProtected, msgPageHomeNotRenamed, slug)
	case newSlug == slug:
		err = refusal.RefuseAs(refusal.RefusedUnchanged, msgPageAlreadyCalled, slug)
	default:
		err = pg.CheckTarget(user, slug, newSlug, yes)
	}
	// The store is asked of the new name only once the gate let it pass
	// (CheckTarget's nameRefusal; design 6e-probe).
	if err == nil {
		newPath = pg.PagePathKey(newSlug)
	}
	return path, newPath, err
}

// CheckTarget: why the page slug, which user may write (the door asked),
// can't move to newSlug, a new name for it, if not: a folder Zonewiki
// skips, a place user doesn't write in (another user's personal space, a
// made space they aren't in, which says nothing of whether there is such a
// space, a guide's name not theirs to write), a page there already, or a
// move to another space the door hasn't asked about yet (checkReaders: an
// AskError then).
func (pg *Pages) CheckTarget(user access.Asker, slug, newSlug, yes string) error {
	notYours := refusal.Refuse(msgPageFolderNotYours, newSlug, pg.NotYoursFolder(newSlug))
	if err := pg.nameRefusal(user, pg.NameFor(user, newSlug), newSlug, newSlug, false, notYours); err != nil {
		return err
	}
	switch {
	case pg.ReadOnly(user, newSlug):
		return refusal.RefuseSaid(refusal.RefusedReadOnly, pg.ReadOnlyWhy(user, newSlug))
	case !pg.CanWrite(user, newSlug):
		return notYours
	}
	if err := pg.pageTaken(newSlug); err != nil {
		return err
	}
	if err := pg.uploadsRefused(map[string]string{slug: newSlug}); err != nil {
		return err
	}
	if err := pg.historyAcrossRefused(slug, newSlug); err != nil {
		return err
	}
	return pg.checkReaders(user, map[string]string{slug: newSlug}, [2]string{}, yes)
}

// historyAcrossRefused: the refusal of a move of old (a page's slug, a
// folder's) to new where they lie in different stores and one of them
// keeps no history (store.SequenceHistoryRefused): asked with the
// move's other checks, before its question, so the dialog says it; a
// refusal too where either is in no store (store.MsgSequenceNoStore, on
// SQLite as on git, before anything is committed); nil within one
// store. On SQLite every space is in the one store, so a move between
// spaces passes and lands as one commit (movedAcross: the store takes
// the spaces' names out of its words, and the doors hide what a reader
// may not see).
func (pg *Pages) historyAcrossRefused(old, new string) error {
	a := pg.movedAcross(false, old, new)
	if !a.oldOK || !a.newOK {
		oplog.Logf("a move refused: %q or %q is in none of the wiki's stores", old, new)
		return refusal.Refuse(store.MsgSequenceNoStore)
	}
	if a.oldKey == a.newKey {
		return nil
	}
	if err := pg.SequenceHistoryRefused(a.oldKey); err != nil {
		return err
	}
	return pg.SequenceHistoryRefused(a.newKey)
}

// RenamePageOp renames the page, links to it following (MovePage); what
// it held uncommitted is committed first, once the rename may be made, so
// the rename's commit only moves it and a refused one commits nothing. changed: the files whose links were re-pointed, of those user
// sees (the links on everyone's pages follow, but what user is told of
// counts nothing they may not see).
func (pg *Pages) RenamePageOp(ph shared.PagesHeld, user access.Asker, slug, newSlug string, suffix commitwords.Subject, yes string) (changed []string, kept bool, err error) {
	if err := pg.CheckHeld(ph, "RenamePageOp"); err != nil {
		return nil, false, err
	}
	slug, newSlug = entryName(slug), entryName(newSlug)
	path, newPath, err := pg.CheckRename(user, slug, newSlug, yes)
	if err != nil {
		return nil, false, err
	}
	keep := func() (err error) {
		kept, err = pg.KeepPending(ph, path, slug)
		return err
	}
	across := pg.movedAcross(false, slug, newSlug)
	changed, err = pg.MovePage(ph, user, path, newPath, slug, newSlug, commitwords.PageRenamed.Say(slug, newSlug)+suffix, keep, across, yes)
	return pg.SeenFiles(user, changed), kept, err
}

// CheckFolderMove: why user can't move folder to newFolder, if not; else
// the files of the pages in it that go (movingPages). A space's own folder
// or one above it isn't moved, but for user's own private space's
// (SpaceTop): Move folder… doesn't offer it, and rename_page is refused it
// here. No folder to go to is refused as wanting one. Then
// checkFolderPages.
func (pg *Pages) CheckFolderMove(user access.Asker, folder, newFolder, yes string) ([]string, error) {
	folder, newFolder = entryName(folder), entryName(newFolder)
	if pg.SpaceTop(user, folder) {
		return nil, refusal.Refuse(msgFolderSpaceTop, folder)
	}
	if newFolder == "" {
		return nil, refusal.Refuse(msgFolderNoName)
	}
	return pg.checkFolderPages(user, folder, newFolder, yes)
}

// checkFolderPages: CheckFolderMove without its look at a space's folder:
// why not, if not; else the files of the pages. Each page is asked where
// it is and where it lands (CanWrite of both; one of a place they see but don't write, a space
// they read alone, refused as that place says: ReadOnlyWhy); a move to
// another space is asked once for them all (checkReaders, yes as for
// CheckRename). The pages are listed whole or not moved: a listing that
// skipped an entry it couldn't read refuses the move (the page would be
// left behind), and so does a target the store couldn't say is free.
//
//zone:complex 21
func (pg *Pages) checkFolderPages(user access.Asker, folder, newFolder, yes string) ([]string, error) {
	folder, newFolder = entryName(folder), entryName(newFolder)
	switch {
	case newFolder == folder:
		return nil, refusal.RefuseAs(refusal.RefusedUnchanged, msgFolderAlreadyCalled, folder)
	case strings.HasPrefix(newFolder, folder+"/"):
		return nil, refusal.Refuse(msgFolderIntoItself, folder)
	}
	// The target through the gate: a name refused, or one the store gives
	// no file, is said so; a folder of a place user doesn't see isn't
	// refused here (it may hold places they write in), but
	// each page's target is, by folderMoveTarget, which asks CanWrite
	// before the store.
	if err := pg.nameRefusal(user, pg.FolderNameFor(user, newFolder), newFolder+"/page", newFolder, true, nil); err != nil {
		return nil, err
	}
	if err := pg.folderSourceRefusal(user, folder); err != nil {
		return nil, err
	}
	pages, listErr := pg.movingPages(context.Background(), user, folder)
	if listErr != nil && !storage.OnlySkipped(listErr) {
		return nil, listErr
	}
	var paths, taken []string
	moved, hidden := map[string]string{}, false
	for _, p := range pages {
		// A page user doesn't see is no page to them: a folder of a space
		// they aren't in is refused as one that isn't there.
		if !pg.CanSee(user, p.Slug) {
			hidden = true
			continue
		}
		n := newFolder + p.Slug[len(folder):]
		there, err := pg.folderMoveTarget(user, folder, p.Slug, n)
		if err != nil {
			return nil, err
		}
		if there {
			taken = append(taken, n)
		}
		paths = append(paths, p.Path)
		moved[p.Slug] = n
	}
	switch {
	case len(paths) == 0:
		return nil, refusal.RefuseAs(refusal.RefusedNotFound, msgNoFolder, folder)
	case hidden:
		// spaces/ itself, say: it holds the spaces of others too.
		return nil, refusal.Refuse(msgFolderMoveNotYours, folder)
	case listErr != nil:
		return nil, pg.folderUnread(folder, listErr)
	}
	if len(taken) > 0 {
		return nil, refusal.RefuseAs(refusal.RefusedExists, msgFolderMovePagesExist, strings.Join(taken, ", "))
	}
	if err := pg.uploadsRefused(moved); err != nil {
		return nil, err
	}
	if err := pg.historyAcrossRefused(folder, newFolder); err != nil {
		return nil, err
	}
	if err := pg.checkReaders(user, moved, [2]string{folder, newFolder}, yes); err != nil {
		if pe, ok := refusal.RefusalOf(err); ok {
			return nil, refusal.Refuse(msgFolderNothingMoved, pe)
		}
		return nil, err
	}
	return paths, nil
}

// folderSourceRefusal: the source of a folder's move through the name gate,
// as its target (check F1): a folder of a place user doesn't see isn't
// listed, so the store's answer can't tell them whether it is there; to
// them it is none, as a name with a line break. One they see that the store
// refuses, or couldn't be asked of, is told so.
func (pg *Pages) folderSourceRefusal(user access.Asker, folder string) error {
	switch pg.FolderNameFor(user, folder) {
	case access.NameKept:
		return nil
	case access.NameUnkept:
		return pg.UnsafeRefusal(user, folder+"/page", folder, true)
	case access.NameUnjudged:
		return pg.NameUnread(user, folder+"/page", folder)
	}
	return refusal.RefuseAs(refusal.RefusedNotFound, msgNoFolder, folder) // NameRefused, NameUnseen and any other: none to them (fail closed)
}

// folderMoveTarget: whether a page is at n already, where the page slug
// of folder, which user sees, moves to; refused where user may not change
// either (one they see and may not change says why: a space they read
// alone; anywhere else the refusal names no place), where n can't be a
// page, or where the store couldn't say whether one is there. A shared guide
// an assistant takes along is guideCarried's.
func (pg *Pages) folderMoveTarget(user access.Asker, folder, slug, n string) (bool, error) {
	if carried, err := pg.guideCarried(user, folder, slug, n); carried || err != nil {
		return false, err
	}
	for _, s := range []string{slug, n} {
		if pg.ReadOnly(user, s) && pg.PageNamed(s) {
			return false, refusal.RefuseSaid(refusal.RefusedReadOnly, pg.ReadOnlyWhy(user, s))
		} else if !pg.CanWrite(user, s) {
			return false, pg.unreadOr(user, s, refusal.Refuse(msgFolderMoveNotYours, folder))
		}
	}
	if !pg.PageNamed(n) {
		return false, pg.unreadOr(user, n, refusal.Refuse(msgFolderMoveCantBePage, n))
	}
	return pg.PageInStore(context.Background(), n)
}

// guideCarried: whether user's assistant takes the guide slug along to n as
// it moves folder (CarriesGuide), which it does only to a folder where nothing
// is yet, so that the guide covers the pages it came with and no others; any
// other move of a shared guide, or of a guide that would be one at n, that
// its user makes in the browser is refused with that. false, and no error,
// for any other page or asker: whether they may change both is asked as of
// any page.
func (pg *Pages) guideCarried(user access.Asker, folder, slug, n string) (bool, error) {
	refused := refusal.RefuseAs(refusal.RefusedReadOnly, msgFolderGuideByToken, folder, slug)
	if !pg.CarriesGuide(user, slug, n) {
		if pg.MayProposeGuide(user, slug) || pg.MayProposeGuide(user, n) && pg.CanSee(user, slug) {
			return false, refused
		}
		return false, nil
	}
	to, there := strings.TrimSuffix(n, slug[len(folder):]), false
	err := pg.FileStore().Entries(context.Background(), storage.Under(to), func(storage.Entry) bool {
		there = true
		return false
	})
	switch {
	case there:
		return false, refused
	case err != nil:
		return false, pg.folderUnread(to, err)
	}
	return true, nil
}

// carriedGuide: the moving page slug is a shared guide that user's assistant
// takes along (guideCarried let it), whose text it doesn't change.
func (pg *Pages) carriedGuide(user access.Asker, slug string) bool {
	return user.ByToken && pg.SharedGuide(slug)
}

// folderUnread: the refusal of a folder's move whose listing skipped what
// it couldn't read (err, logged: it names the entries, which the refusal
// doesn't), so that no page of the folder is left behind.
func (pg *Pages) folderUnread(folder string, err error) error {
	oplog.Logf("the move of %s/ is refused: %v", folder, err)
	return refusal.Refuse(msgFolderMoveUnread, folder)
}

// MoveFolderOp moves every page in the folder, links following, in one
// commit (MoveFolder); what they held uncommitted is committed first, once
// the move may be made.
// Returns the (slug, new slug) moves, the files whose links changed of
// those user sees (as RenamePageOp), and how many pages had text kept.
func (pg *Pages) MoveFolderOp(ph shared.PagesHeld, user access.Asker, folder, newFolder string, suffix commitwords.Subject, yes string) (moves [][2]string, changed []string, kept int, err error) {
	if err := pg.CheckHeld(ph, "MoveFolderOp"); err != nil {
		return nil, nil, 0, err
	}
	folder, newFolder = entryName(folder), entryName(newFolder)
	paths, err := pg.CheckFolderMove(user, folder, newFolder, yes)
	if err != nil {
		return nil, nil, 0, err
	}
	keep := func() (err error) {
		kept, err = pg.KeepPendingPages(ph, paths, folder+"/")
		return err
	}
	across := pg.movedAcross(true, folder, newFolder)
	moves, changed, err = pg.moveFolder(ph, user, folder, newFolder, commitwords.FolderMoved.Say(folder, newFolder)+suffix, yes, keep, across)
	return moves, pg.SeenFiles(user, changed), kept, err
}
