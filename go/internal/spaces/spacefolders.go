// What a space's end does to its folder's pages (docs/spec/users.md, A
// space ended): moved into another place's folder (moveFolderInto) or
// deleted (deletePlaceFolder), with the pages' own steps (the pending
// pages kept, the folder's move, the watches); what no page shows is
// removed after them, and whether a folder may move or holds anything is
// asked, by placefolders.go. This file uses nothing groups.go declares
// (TestAPlacesFolderNeedsNoGroupsPage).

package spaces

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// moveFolderInto moves the pages of a place's folder from (paths, their
// files: FolderHolds) to folder, a folder of another place that isn't
// there yet, with the links on that place's pages re-pointed and the files
// they show, so who sees that place sees them; what else is left in from,
// but its uploads, is deleted with it: its caller has refused a folder
// holding anything the history doesn't keep as it is (endUnkeptRefused), so it
// stays in git. The links on the pages of every other
// place stay as they were: who reads there isn't told where the pages
// went, and nothing is written in a place the mover may not be in. Its
// uploads (_assets/) stay where they are, the originals of the copies the
// pages took along too, closed with the space (RemovePlaceFolder). Which
// place folder is in, and whether user may move the pages there, is the
// caller's to have asked. moved is the message of the commit that brings
// the pages in, which who is in the other place reads: it says nothing of
// the place they came from. Where folder lies in another store than from,
// that commit is the first part of a sequence (MoveFolderSaid), and out
// the message of its second, which takes the pages from from's store and
// names nothing of folder's. left is the message of the commit that
// touches from alone, doing a log line's. Returns why nothing moved (err),
// or that the pages moved but an old copy stayed in from (err too:
// copiesLeftRefusal, nothing after the move done, so the space isn't
// ended), or that it moved but not all of it is committed, or the rest
// of from is left there (uncommitted).
func (sps *Spaces) moveFolderInto(ph shared.PagesHeld, user access.Asker, from, folder string, paths []string, moved, out, left, doing string) (uncommitted, err error) {
	// The name judged without a file (PageNamed): what is in the folder
	// the store says (FolderUse), on every store.
	if !sps.PageNamed(folder + "/page") {
		return nil, sps.UnsafeRefusal(user, folder+"/page", folder, true)
	}
	// A look refused is no folder free: only "nothing there" is.
	if held, _, err := sps.FolderUse(folder); err != nil {
		oplog.Logf("%s: %v", doing, err)
		return nil, fmt.Errorf("%s can't be looked at, so nothing is moved there", folder)
	} else if held {
		return nil, refusal.RefuseAs(refusal.RefusedExists, msgShareFolderExists, folder)
	}
	if err := sps.FolderMoveRefused(user, from, folder); err != nil {
		return nil, err
	}
	// A loss of from's still to land at the next start (an end before,
	// stopped or kept): its old copies would move too, the pages twice.
	if kept := sps.copiesPending(from); kept != copiesGone {
		return nil, sps.copiesLeftRefusal(from, folder, kept, nil)
	}
	if len(paths) > 0 {
		keep := func() error {
			_, err := sps.KeepPendingPages(ph, paths, from+"/")
			return err
		}
		if _, _, err := sps.MoveFolderSaid(ph, user, from, folder, moved, out, keep); err != nil {
			if _, linksOnly := err.(*pages.LinksLeft); !linksOnly && !pagefiles.WrittenAnyway(err) {
				return nil, err // nothing moved
			}
			uncommitted = err
			oplog.Logf("%s: %s", doing, pages.ErrLogDetail(err))
		}
		sps.WatchesMoved(user, nil, from, folder, true) // the place moved whole: every watch in it, as its pages
		kept := copiesGone
		switch left, pending := pages.OldCopiesKept(uncommitted); {
		case left:
			kept = copiesLeft
		case pending:
			kept = copiesPending
		default: // the move's answer said none: its intent, where kept, says what the start does
			kept = sps.copiesPending(from)
		}
		if kept != copiesGone {
			return nil, sps.copiesLeftRefusal(from, folder, kept, uncommitted) // the space keeps the copy, open
		}
	}
	// What else is left is deleted with the folder, but for its task folder
	// and its uploads (RemovePlaceFolder): kept in git, as planSpaceEnd
	// refused it otherwise (endUnkeptRefused). All or none: where nothing of
	// it was deleted, the answer says the pages moved and the rest is left.
	if err := sps.RemovePlaceFolder(user, from, left, true); err != nil {
		if !pagefiles.WrittenAnyway(err) {
			err = pagefiles.WriteFailed(msgShareFolderLeft.With(from).String(), err)
		}
		uncommitted = pages.ErrOrElse(uncommitted, err)
	}
	return uncommitted, nil
}

// copiesKept: what a space's end by a move left of from's pages at
// their old names: nothing (copiesGone), a copy for good (copiesLeft:
// changed meanwhile, or a write beside the new failed), copies the next
// start takes away (copiesPending), or what can't be told
// (copiesUnknown), never read as nothing.
type copiesKept int

const (
	copiesGone copiesKept = iota
	copiesLeft
	copiesPending
	copiesUnknown
)

// copiesPending: whether from's store has a part of an open sequence
// still to land at the next start (store's SequencePending):
// copiesPending, copiesUnknown where that can't be read, else
// copiesGone.
func (sps *Spaces) copiesPending(from string) copiesKept {
	key, _, _ := place.StoreOf(sps.Layout(), from+"/page")
	switch pending, err := sps.SequencePending(storage.StoreKey(key)); {
	case err != nil:
		oplog.Logf("ending the space %s: %v", from, err)
		return copiesUnknown
	case pending:
		return copiesPending
	}
	return copiesGone
}

// copiesLeftRefusal: the answer to an end whose move across stores kept
// old copies in from (kept, as copiesKept says, never copiesGone), or
// that found copies the next start takes away before it moved: the
// copies named as the folder lists them now (from itself where it lists
// none), nothing after the move done, so the space holds them, open,
// until it is ended again: once they are checked (copiesLeft), after the
// next start (else). uncommitted: what the move answered too; where a
// commit of it failed (storage.ErrNotCommitted) the answer says the pages in folder
// aren't committed. Who ends a space by moving its pages is in it, so
// sees the names.
func (sps *Spaces) copiesLeftRefusal(from, folder string, kept copiesKept, uncommitted error) error {
	paths, _, _ := sps.FolderHolds(from)
	var names []string
	for _, p := range paths {
		if rel, ok := sps.WikiRel(p); ok {
			names = append(names, strings.TrimSuffix(filepath.ToSlash(rel), ".md"))
		}
	}
	if len(names) == 0 {
		names = []string{from}
	}
	note := ""
	if errors.Is(uncommitted, storage.ErrNotCommitted) {
		note = msgSpaceEndCopyNotCommitted.With(folder).String()
	}
	switch kept {
	case copiesLeft:
		return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceEndCopyLeft, strings.Join(names, ", "), note)
	case copiesPending:
		return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceEndCopyPending, strings.Join(names, ", "), note)
	}
	return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceEndCopyUnknown, strings.Join(names, ", "), note)
}

// deletePlaceFolder deletes the pages of a place's folder (paths:
// FolderHolds) and what else is in it but its task folder, and but its
// uploads where keepUploads (End's: they come back with Restore, for the
// pages restored from its Deleted Pages too), in one commit with the
// message given; what it deletes stays in git where its caller asked
// (endUnkeptRefused; Make private's end deletes its uploads unasked). Returns why nothing was
// deleted (err), or that it was but isn't committed (uncommitted).
func (sps *Spaces) deletePlaceFolder(ph shared.PagesHeld, user access.Asker, folder string, paths []string, message string, keepUploads bool) (uncommitted, err error) {
	if _, err := sps.KeepPendingPages(ph, paths, folder+"/"); err != nil {
		return nil, err
	}
	if err := sps.RemovePlaceFolder(user, folder, message, keepUploads); err != nil {
		if !pagefiles.WrittenAnyway(err) {
			return nil, err
		}
		uncommitted = err
	}
	return uncommitted, nil
}

// spaceSaid: the space name as a commit of its end says it: as its
// store's key is spelled where the wiki keeps a store a space
// (place.SpaceStores: a private space's "~alice/journal" is
// "~/alice/journal", which the store-words rule reads as its own store,
// where "alice/journal" would be another's), else as named.
func (sps *Spaces) spaceSaid(name string) string {
	if l := sps.Layout(); l == place.SpaceStores {
		if key, ok := l.AddressedFolder(name); ok {
			return key
		}
	}
	return name
}
