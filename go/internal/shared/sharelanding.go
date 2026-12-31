// The share links beside a landing (LandFiles): those to what it takes away
// or moves are lifted before anything of it is written and placed once it
// is done (access's LiftShares and PlaceShares), so that a stop at any point
// leaves a link that opens nothing, never one that opens another page. Here
// is where each goes: a renamed page's or folder's to the new name; one whose
// page or folder is gone, whose folder is left without a page, or whose
// landing went wrong in part, ends.

package shared

import (
	"context"
	"errors"
	"maps"
	"slices"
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
// of a folder (FileWrites.Folder) theirs, or whose folder writes may leave
// without a page (foldersLeft), lifted (LiftShares). An error is
// the landing's refusal, nothing written; why is logged alone, as it may name
// the server's path. A folder's link goes along only where its own new folder
// holds no page yet: into one that does, strangers would read those too.
func (sh *Shared) liftShares(writes []storage.Write, folder [2]string) (sharesLifted, error) {
	if place.InUserFolder(folder[0]) {
		folder = [2]string{} // no link leads into a user's own folders, whose tops, which move whole, LiftShares takes for no folder
	}
	goes, puts := pagesGoing(writes)
	left, err := sh.foldersLeft(goes, puts, folder[0])
	var links []access.ShareLink
	if err == nil {
		links, err = sh.LiftShares(slices.Collect(maps.Keys(goes)), folder[0], slices.Collect(maps.Keys(left)))
	}
	if err != nil {
		oplog.Logf("a deletion or move is refused, the share links can't be changed (where .zone/share-links is damaged, taking it away ends every link and mends that): %v", err)
		return sharesLifted{}, refusal.Refuse(msgSharesNotChanged)
	}
	lifted := sharesLifted{links: links, names: map[string]string{}}
	for _, l := range links {
		to, went := goes[l.Target]
		filled, emptied := left[l.Target]
		switch {
		case l.Folder && emptied:
			if filled {
				lifted.names[l.ID] = l.Target
			}
		case l.Folder:
			if to = folder[1] + strings.TrimPrefix(l.Target, folder[0]); sh.holdsNoPage(to) {
				lifted.names[l.ID] = to
			}
		case went:
			lifted.names[l.ID] = to
		case !within(l.Target, folder[0]):
			lifted.names[l.ID] = l.Target // the page x stays, lifted as x.md (kept as x.md.md) goes
		}
	}
	return lifted, nil
}

// pagesGoing: the pages writes take away or move, each to its new name ("":
// none, or no page's), and those they put.
func pagesGoing(writes []storage.Write) (goes map[string]string, puts []string) {
	goes = map[string]string{}
	for _, w := range writes {
		to, isPage := strings.CutSuffix(w.Rel, ".md")
		if !isPage || w.Removes() {
			to = ""
		} else if !w.MayFail {
			puts = append(puts, to)
		}
		from := w.From
		if w.Removes() {
			from = w.Rel
		}
		if slug, ok := strings.CutSuffix(from, ".md"); ok {
			goes[slug] = to
		}
	}
	return goes, puts
}

// foldersLeft: the shared folders above a page of goes in which no page is
// known to stay but those of puts, each to whether one of puts is there, by
// which its link is given back once they are in place; without one the link
// ends, or a page put there later would be open by it. One that can't be
// listed whole is left without. Not those that move themselves (moved and
// below it). Cost: the file's links read, and for each such shared folder its
// pages' names; a folder in which others stay is left out, its link not
// written.
func (sh *Shared) foldersLeft(goes map[string]string, puts []string, moved string) (map[string]bool, error) {
	if len(goes) == 0 {
		return nil, nil
	}
	links, err := sh.Shares()
	if err != nil {
		return nil, err
	}
	left, asked := map[string]bool{}, map[string]bool{}
	for _, l := range links {
		below := func(slug string) bool { return within(slug, l.Target) }
		if !l.Folder || asked[l.Target] || l.Target == moved || within(l.Target, moved) || !slices.ContainsFunc(slices.Collect(maps.Keys(goes)), below) {
			continue
		}
		asked[l.Target] = true
		stays := false
		err := sh.PageStore().Names(context.Background(), storage.Under(l.Target), func(slug string) bool {
			if _, went := goes[slug]; !went {
				stays = true
			}
			return true
		})
		switch {
		case err != nil:
			oplog.Logf("the share links to the folder %s/ end as a page of it goes, as its pages can't all be listed: %v", l.Target, err)
			left[l.Target] = false
		case !stays:
			left[l.Target] = slices.ContainsFunc(puts, below)
		}
	}
	return left, nil
}

// within: name is below folder ("": in none).
func within(name, folder string) bool {
	return folder != "" && strings.HasPrefix(name, folder+"/")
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
