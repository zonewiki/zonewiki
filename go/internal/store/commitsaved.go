// The end of a start's check of the histories (mendHistories): the texts
// the saved note names that no commit has, as a power cut took theirs,
// committed (CommitSaved), then the mark that the check was done.

package store

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/oplog"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// startMend: what the check of the histories leaves for the rest of the
// start.
type startMend struct {
	mark booted                      // as it is to be written
	was  map[storage.StoreKey]string // what the one on disk names; nil: none of this boot and folder
	due  []*repo                     // the stores this start checked that are whole now
	back map[storage.StoreKey]bool   // those it took back to an older commit
}

// CommitSaved commits what a power cut left without its commit, in each
// store this start checked and found whole or made so (commitSaved), then
// writes the mark that they were checked. A store where that fails stays
// out of the mark, so the next start does all of it again, as it does after
// a kill anywhere before the mark; and so does one made or listed since the
// check, in which nothing is committed. For a start, once the changes an
// earlier run left open are finished, before anything else of it commits;
// its caller holds the page writes' and the task files' lock.
func (st *Store) CommitSaved() {
	m := st.mend
	if m == nil {
		return
	}
	var open map[string]bool
	var unread error
	if len(m.due) > 0 {
		open, unread = st.OpenSequenceRels()
	}
	var failed []storage.StoreKey
	for _, r := range m.due {
		err := unread
		if err == nil {
			err = r.commitSaved(open)
		}
		if err != nil {
			oplog.Logf("git: what was saved in %s before a power cut may not all be committed (%v): the next start looks again", r.dir(), err)
			failed = append(failed, r.key)
		}
	}
	st.markChecked(m, failed)
}

// markChecked: m's mark written where it changed, without failed and the
// stores listed no more (a private space's name doesn't stay in it). Under
// scanMu: a store that comes back leaves the mark too (checkAtNextStart).
func (st *Store) markChecked(m *startMend, failed []storage.StoreKey) {
	st.scanMu.Lock()
	defer st.scanMu.Unlock()
	st.mend = nil
	keys, err := st.storeKeys()
	if err != nil {
		oplog.Logf("git: the histories aren't marked as checked, the next start checks them again: %v", err)
		return
	}
	named := map[storage.StoreKey]string{}
	for _, key := range keys {
		if id, whole := m.mark.Whole[key]; whole {
			named[key] = id
		}
	}
	for _, key := range failed {
		delete(named, key)
	}
	m.mark.Whole = named
	if m.mark.Boot == "" || m.was != nil && maps.Equal(m.was, named) {
		return
	}
	if err := st.writeBooted(m.mark); err != nil {
		oplog.Logf("git: the mark that the histories were checked can't be written (%v): the next start checks them again", err)
	}
}

// commitSaved: the store's files savedLeft gives committed in one commit of
// Zonewiki's own, told to nobody; then all of its .git on disk, and only
// then its saved note removed. The .git is synced where nothing was
// committed too: a run stopped here may have made the commit. The note
// stays while a change across stores that is still open keeps a file back.
func (r *repo) commitSaved(open map[string]bool) error {
	lines, err := gitstore.SavedLines(r.dir())
	if err != nil || len(lines) == 0 {
		return err
	}
	paths, kept, err := r.savedLeft(lines, open)
	if err != nil {
		return err
	}
	if len(paths) > 0 {
		if _, err := r.st.Land(Landing{Message: commitwords.SavedRepaired.Say(), Quiet: true, Also: paths}); err != nil {
			return err
		}
		oplog.Logf("git: committed what was saved in %s and lost its commit in a power cut (files: %d)", r.dir(), len(paths))
	}
	if kept > 0 {
		return fmt.Errorf("a change across spaces that is still open keeps files back: %d", kept)
	}
	if err := r.gitRepo().SyncWhole(); err != nil {
		return err
	}
	return gitstore.DropSaved(r.dir())
}

// savedLeft: the paths of the store's files that lie as a line of its saved
// note says (gitstore.LieAsSaved) and aren't as committed; kept: how many
// more there are that are in open. A draft, a file changed by hand or saved
// over is not as noted, and stays as it is.
func (r *repo) savedLeft(lines []gitstore.SavedLine, open map[string]bool) (paths []string, kept int, err error) {
	lie, err := gitstore.LieAsSaved(r.dir(), lines)
	if err != nil {
		return nil, 0, err
	}
	pages, err := r.st.openPagesNow()
	if err != nil {
		return nil, 0, err
	}
	h, err := pages.HistoryOf(r.key)
	if err != nil {
		return nil, 0, err
	}
	left, err := h.Unversioned(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil {
		return nil, 0, err
	}
	for _, u := range left {
		inner, _ := router.RelsOf(r.key).Inner(u.Rel)
		gone, noted := lie[inner]
		switch {
		case !noted || gone != (u.How == storage.Removed): // the other: git sees none behind a link on the way
		case open[u.Rel]:
			kept++
		default:
			paths = append(paths, filepath.Join(r.dir(), filepath.FromSlash(inner)))
		}
	}
	return paths, kept, nil
}
