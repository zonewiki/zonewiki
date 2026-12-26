// The end of a start's check of the histories (mendHistories): the texts
// the saved note names whose commit a power cut took, committed
// (CommitSaved), then the mark that the check was done.

package store

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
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
}

// CommitSaved commits what a power cut left without its commit, in each
// store this start checked and found whole or made so (commitSaved), then
// writes the mark that they were checked. A store where that fails stays
// out of the mark, so the next start does all of it again, as it does after
// a kill anywhere before the mark; and so does one made or listed since the
// check, in which nothing is committed, and each an open sequence still
// holds (heldByOpen). For a start, once the changes an
// earlier run left open are finished, before anything else of it commits;
// its caller holds the page writes' and the task files' lock. The stores are
// read side by side (readSaved), and committed one after another.
func (st *Store) CommitSaved() {
	m := st.mend
	if m == nil {
		return
	}
	var held map[storage.StoreKey]bool
	var unread error
	if len(m.due) > 0 {
		held, unread = st.heldByOpen()
	}
	reads := make([]savedRead, len(m.due))
	errs := SideBySide(len(m.due), func(i int) (err error) {
		switch r := m.due[i]; {
		case unread != nil:
			return unread
		case held[r.key]:
			return errors.New("a change across spaces that reaches into it is still open")
		default:
			reads[i], err = r.readSaved()
			return err
		}
	})
	var failed []storage.StoreKey
	for i, r := range m.due {
		err := errs[i]
		if err == nil {
			err = r.commitSaved(reads[i])
		}
		if err != nil {
			oplog.Logf("git: what was saved in %s before a power cut may not all be committed (%v): the next start looks again", r.dir(), err)
			failed = append(failed, r.key)
		}
	}
	st.markChecked(m, failed)
}

// heldByOpen: the stores of each sequence still open that a later start may
// finish: it tells a first part a cut left half placed by the store's note
// and HEAD as they are now (cutTook), and the sequence's files may be half
// of a change. An error where one can't be read: never "none open".
func (st *Store) heldByOpen() (map[storage.StoreKey]bool, error) {
	open, err := st.OpenSequences()
	if err != nil {
		return nil, err
	}
	held := map[storage.StoreKey]bool{}
	for _, o := range open {
		if o.Unreadable {
			return nil, fmt.Errorf("the open sequence %s can't be read", o.ID)
		}
		if !slices.ContainsFunc(o.Parts, func(p OpenPart) bool { return !p.Placed() && !p.Left() && !p.Kept }) {
			continue
		}
		for _, p := range o.Parts {
			held[storage.StoreKey(p.Store)] = true
		}
	}
	return held, nil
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

// savedRead: a store's saved note and what of it isn't committed.
type savedRead struct {
	lines []gitstore.SavedLine
	left  lostFiles // savedLeft's
}

// readSaved: the store's note and savedLeft's files; nothing is written, so
// stores are read side by side.
func (r *repo) readSaved() (read savedRead, err error) {
	if read.lines, err = gitstore.SavedLines(r.dir()); err != nil || len(read.lines) == 0 {
		return read, err
	}
	read.left, err = r.savedLeft(read.lines)
	return read, err
}

// commitSaved: the store's files savedLeft gives committed in one commit of
// Zonewiki's own, told to nobody; then all of its .git on disk, and only
// then its saved note removed. The .git is synced where nothing was
// committed too: a run stopped here may have made the commit. The note
// stays, with an error, while a file is held back, or is still not as
// committed after that. Where read has files to commit they are asked for
// again: other stores' commits went before, and a person may have changed
// one by hand meanwhile.
func (r *repo) commitSaved(read savedRead) (err error) {
	lines, left := read.lines, read.left
	if len(lines) == 0 {
		return nil
	}
	if len(left.paths) > 0 {
		if left, err = r.savedLeft(lines); err != nil {
			return err
		}
	}
	if len(left.paths) > 0 {
		if _, err := r.st.Land(Landing{Message: commitwords.SavedRepaired.Say(), Quiet: true, Also: left.paths}); err != nil {
			return err
		}
		again, err := r.savedLeft(lines)
		if err != nil {
			return err
		}
		if len(again.paths) > 0 {
			return fmt.Errorf("files that aren't committed though git said so: %q", again.paths)
		}
		oplog.Logf("git: committed what was saved in %s and lost its commit in a power cut (files: %d)", r.dir(), len(left.paths))
	}
	if len(left.untold) > 0 {
		return fmt.Errorf("files that can't be read, looked at or listed: %q", left.untold)
	}
	if err := r.gitRepo().SyncWhole(); err != nil {
		return err
	}
	return gitstore.DropSaved(r.dir())
}

// lostFiles: a store's files whose commit a power cut took.
type lostFiles struct {
	paths  []string // to commit
	untold []string // rels of the store that can't be read or looked at, or that git may not have listed
}

// savedLeft: the store's files that lie as a line of its saved note says
// whose commit isn't in the history (gitstore.LieAsSaved), and aren't as
// committed. A draft, a file changed by hand or saved over is not as noted,
// and stays as it is. Git is asked for the lines' commits only where there
// is such a file.
func (r *repo) savedLeft(lines []gitstore.SavedLine) (lostFiles, error) {
	pages, err := r.st.openPagesNow()
	if err != nil {
		return lostFiles{}, err
	}
	h, err := pages.HistoryOf(r.key)
	if err != nil {
		return lostFiles{}, err
	}
	listed, err := h.Unversioned(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil {
		return lostFiles{}, err
	}
	left := r.asSaved(lines, listed)
	if len(left.paths)+len(left.untold) == 0 {
		return left, nil
	}
	if err := gitstore.LookForMade(r, lines); err != nil {
		return lostFiles{}, err
	}
	return r.asSaved(lines, listed), nil
}

// asSaved: savedLeft's files by lines as they are marked, listed being what
// git says isn't committed.
func (r *repo) asSaved(lines []gitstore.SavedLine, listed []storage.Unversioned) lostFiles {
	lie, untold := gitstore.LieAsSaved(r.dir(), lines)
	left := lostFiles{untold: untold}
	named := map[string]bool{}
	for _, u := range listed {
		inner, _ := router.RelsOf(r.key).Inner(u.Rel)
		named[inner] = true
		gone, noted := lie[inner]
		at := filepath.Join(r.dir(), filepath.FromSlash(inner))
		switch {
		case !noted || gone != (u.How == storage.Removed): // the other: git sees none behind a link on the way
		case !gone && !canOpen(at):
			left.untold = append(left.untold, inner)
		default:
			left.paths = append(left.paths, at)
		}
	}
	for rel, gone := range lie {
		if !gone && !named[rel] && !foldersListed(r.dir(), rel) {
			left.untold = append(left.untold, rel)
		}
	}
	slices.Sort(left.untold)
	return left
}

// foldersListed: whether git lists what is in each folder from rel's up to
// root: it passes over one that can't be read, and names one that is a
// repository of its own only as a whole, if at all.
func foldersListed(root, rel string) bool {
	for dir := path.Dir(rel); ; dir = path.Dir(dir) {
		if !canOpen(filepath.Join(root, filepath.FromSlash(dir))) {
			return false
		}
		if dir == "." || dir == "/" {
			return true
		}
		if own, err := history.HasGitDir(filepath.Join(root, filepath.FromSlash(dir))); own || err != nil {
			return false
		}
	}
}

// canOpen: whether the file or folder at path can be opened to be read.
func canOpen(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}
