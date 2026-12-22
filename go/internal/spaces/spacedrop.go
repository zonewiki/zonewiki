// What a space leaves outside its own folder, dropped as it is deleted for
// good (Other places in A space deleted for good, docs/spec/spaces.md).

package spaces

import (
	"errors"
	"fmt"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// DropSpacePlaces: what every other place keeps of the space key taken out,
// in all users' files: the step between the stages SpaceStageGone and
// SpaceStageClean of its deletion. search is the search's own part
// (Search.DropSpace), which is above the spaces and so handed in.
//
// It judges by the key alone: the space's file, folder and store are gone
// by then, and its owner may be no user any more. It may run again, and
// finds nothing the second time. A place that fails stops none of the
// others: every error comes back, joined, and with one the intent stays. A
// file that can't be read is such an error, never read as holding nothing,
// and never written over. No error and no line of the log names a page of
// the space.
//
// Locks: the caller holds the page lock (ph), under which a draft, a move
// of pages and the redirect table are written, and none of those after it
// (page, ReloadMu, task files, settings, CommitMu): the tasks there are
// asked for, and a look at the wiki may read the settings again. Taken
// here, one after the other and none within another but the last changes'
// two (ForgetSpaceKept): the watches', the pages' caches', the moves', the task mark's, the search's (its indexes',
// the semantic sync's, the query log's) and the grants' with its file lock.
func (sps *Spaces) DropSpacePlaces(ph shared.PagesHeld, key storage.StoreKey, search func(key storage.StoreKey) error) error {
	if err := sps.CheckHeld(ph, "DropSpacePlaces"); err != nil {
		return err
	}
	if key == place.MainSpaceName || !place.IsStoreKey(string(key)) {
		return fmt.Errorf("what other places keep of %q isn't dropped: that is no space that can be deleted", key)
	}
	sps.ForgetSpaceKept(key)
	left, archives := sps.DropSpaceArchives(key)
	if len(left) > 0 {
		oplog.Logf("the space %s is deleted for good, but these folders in .zone/archive/adopted stay, as they may be another space's: %s. Delete them by hand if they were its own", key, strings.Join(left, ", "))
	}
	return errors.Join(
		sps.DropSpaceWatches(key),
		sps.DropSpaceDrafts(ph, key),
		sps.DropArchiveDocs(key),
		search(key),
		sps.DropSpaceMoves(key),
		sps.BlockSpaceRedirects(key),
		sps.DropTasksMark(key),
		archives,
		sps.dropSpaceGrants(key),
	)
}

// dropSpaceGrants: a made space's name taken out of what the assistants'
// connections are limited to, as its Close did: one of that space alone
// reaches none then, never every one. No limit names a private space.
func (sps *Spaces) dropSpaceGrants(key storage.StoreKey) error {
	if strings.Contains(string(key), "/") {
		return nil
	}
	if err := sps.RegroupGrants([]string{string(key)}, ""); err != nil {
		return fmt.Errorf("the assistants' connections (grants) can't be read or written: %w", err)
	}
	return nil
}
