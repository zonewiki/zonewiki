// The share links beside a landing (LandFiles): those to what it takes away
// or moves are lifted before anything of it is written and placed once it
// is done (access's LiftShares and PlaceShares), so that a stop at any point
// leaves a link that opens nothing, never one that opens another page. Here
// is where each goes: a renamed page's or folder's to the new name; one whose
// page or folder is gone, or whose landing went wrong in part, ends.

package shared

import (
	"context"
	"errors"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// sharesLifted: the share links a landing lifted, and the name each gets
// where the landing is made, by its ID; one without a name ends.
type sharesLifted struct {
	links []access.ShareLink
	names map[string]string
}

// liftShares: the share links that writes take their page from, or the move
// of a folder (FileWrites.Folder) theirs, lifted (LiftShares). An error is
// the landing's refusal, nothing written; why is logged alone, as it may name
// the server's path. A folder's link goes along only where its own new folder
// holds no page yet: into one that does, strangers would read those too.
func (sh *Shared) liftShares(writes []storage.Write, folder [2]string) (sharesLifted, error) {
	goes, pages := map[string]string{}, []string(nil) // each page that goes, and its new name ("": none)
	for _, w := range writes {
		from, to := w.From, w.Rel
		if from == "" {
			if !w.Removes() {
				continue
			}
			from, to = w.Rel, ""
		}
		if slug, ok := strings.CutSuffix(from, ".md"); ok {
			pages = append(pages, slug)
			if goes[slug], ok = strings.CutSuffix(to, ".md"); !ok {
				goes[slug] = ""
			}
		}
	}
	if place.InUserFolder(folder[0]) {
		folder = [2]string{} // no link leads into a user's own folders, whose tops, which move whole, LiftShares takes for no folder
	}
	links, err := sh.LiftShares(pages, folder[0])
	if err != nil {
		oplog.Logf("a deletion or move is refused, the share links can't be changed (where .zone/share-links is damaged, taking it away ends every link and mends that): %v", err)
		return sharesLifted{}, refusal.Refuse(msgSharesNotChanged)
	}
	lifted := sharesLifted{links: links, names: map[string]string{}}
	for _, l := range links {
		to, went := goes[l.Target]
		switch {
		case l.Folder:
			if to = folder[1] + strings.TrimPrefix(l.Target, folder[0]); sh.holdsNoPage(to) {
				lifted.names[l.ID] = to
			}
		case went:
			lifted.names[l.ID] = to
		case folder[0] == "" || !strings.HasPrefix(l.Target, folder[0]+"/"):
			lifted.names[l.ID] = l.Target // the page x stays, lifted as x.md (kept as x.md.md) goes
		}
	}
	return lifted, nil
}

// holdsNoPage: the folder holds no page, nor does one below it; false where
// that can't be told, or an entry couldn't be read.
func (sh *Shared) holdsNoPage(folder string) bool {
	held := false
	err := sh.PageStore().Names(context.Background(), storage.Under(folder), func(string) bool {
		held = true
		return false
	})
	if err != nil {
		oplog.Logf("the share links to a folder moved to %s/ end, as its pages can't all be listed: %v", folder, err)
	}
	return err == nil && !held
}

// placeShares: the links of lifted placed, their landing done, which
// answered d and err (the store's own): under their new names where it is
// made, their old ones where nothing of it was written; anything between
// (not committed, in part, stopped between two stores, its files put back by
// another git: storage.ErrPutBack) ends them. One that
// can't be placed stays moving, which opens nothing: logged, the landing's
// answer as it is.
func (sh *Shared) placeShares(lifted sharesLifted, d storage.Landed, err error) {
	if len(lifted.links) == 0 {
		return
	}
	names := lifted.names
	if err != nil {
		names = map[string]string{}
		if len(d.Written) == 0 && !errors.Is(err, storage.ErrNotCommitted) && !errors.Is(err, storage.ErrPutBack) {
			for _, l := range lifted.links {
				names[l.ID] = l.Target
			}
		} else {
			oplog.Logf("%d share links end: what they show was being deleted or moved, and that went wrong in part", len(lifted.links))
		}
	}
	if err := sh.PlaceShares(lifted.links, names); err != nil {
		oplog.Logf("%d share links open nothing any more, as they can't be placed after a deletion or move: %v", len(lifted.links), err)
	}
}
