// The packs of the wiki's repositories: when a repository is packed
// (packSoon, PackAtStart), the start's prune of what nothing reaches
// (pruneAtStart), and a pack's lost index made anew (mendPackIndex). The
// work in one repository is spacerepo's.

package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/spacerepo"
	"zonewiki/internal/storage"
)

// packSoon counts a commit in the repository and starts its pack when it
// is time.
func (r *repo) packSoon() {
	if r.packing.Due() {
		go r.packNow(0)
	}
}

// PackAtStart, in the background: first the start's prune of every
// repository in one pass (pruneAtStart), then in each repository the
// loose objects an earlier run left packed when they are many, or the
// packs are (packNow): a few loose objects are no reason to pack at every start. A repository whose
// pack already runs is left to it, and not pruned (no prune beside a
// pack or a join): the pass is then not whole, and writes no mark.
func (st *Store) PackAtStart() {
	if !st.Cfg.Caps.History {
		return
	}
	var claimed []*repo
	all, _ := st.allRepos() // none where the table refuses: nothing packed then
	for _, r := range all {
		if r.packing.Claim() {
			claimed = append(claimed, r)
		}
	}
	if len(claimed) == 0 {
		return
	}
	go func() {
		st.pruneAtStart(claimed, len(claimed) == len(all))
		for _, r := range claimed {
			r.packNow(history.PackLoose)
		}
	}()
}

// PackingNow: a pack or a join runs in the wiki's repository ""
// (Packing, made or not) or any other the store made (repos.by), whether
// or not the table lists it now: one the table refuses, or a scan
// dropped, may still pack, and Settle waits for it.
func (st *Store) PackingNow() bool {
	st.repos.Lock()
	ps := []*spacerepo.Packing{&st.Packing}
	for _, r := range st.repos.by {
		ps = append(ps, r.packing)
	}
	st.repos.Unlock()
	for _, p := range ps {
		if p.Runs() {
			return true
		}
	}
	return false
}

// packNow packs the repository (packSoon; PackAtStart: only with atLeast
// loose objects or packs to join, after the start's prune), and marks its
// pack done: Repo.PackNow, which takes CommitMu. A store that can't be
// opened is passed over.
func (r *repo) packNow(atLeast int) {
	defer r.packing.Done()
	if r.st.unopenableErr(r.key) != nil {
		return // nothing to pack: its why is in the log already
	}
	r.gitRepo().PackNow(atLeast, &r.st.CommitMu)
}

// prunedFileName: the start's prune's mark in .zone (pruneAtStart): when
// it last took away what nothing reaches, in unix seconds. One for the
// wiki, whatever its repositories.
const prunedFileName = "pruned"

// pruneAtStart takes away the objects of each repository of repos that
// nothing has reached for gitrepo.PruneAfter (Repo.PruneUnreachable), in
// one pass at most once in that time: when its mark (prunedFileName) is
// older, or absent, unreadable or in the future. First in PackAtStart's
// background, so no Pack or Join runs beside it in a repository of repos
// (their packs are claimed), and each repository under CommitMu, taken
// and freed per repository: a save, and the requests queued behind its
// page lock or TaskFiles, waits (seconds; minutes in a repository of GBs
// of uploads; history.PruneTimeout at most), reads go on. Only where
// this Zonewiki holds the wiki folder's lock (TakeFolderLock): needed,
// though no proof that no other runs (a network file system may lock
// only locally). Not a repository where another on the wiki's list has
// objects its git doesn't know of (losesBy): that one stays as it is and holds
// up no mark; where what each reads can't be told, none is pruned. The mark
// is written once, after the pass, and only
// where whole says repos are all the wiki's and each was pruned: a
// repository with no .git, or one that can't be looked at, a failed
// step, or a commit-graph not written anew, leaves the mark as it was (the
// next start prunes all again: a prune is idempotent) and stops no other
// repository's; a stop
// mid-pass leaves it so too. The repository stays whole at every step
// (git writes a new pack whole, and where the wiki syncs its name is on
// disk, before an old one is removed: a power cut loses none either).
func (st *Store) pruneAtStart(repos []*repo, whole bool) {
	if st.folderLock == nil {
		oplog.Logf("git: what no commit reaches isn't pruned: this Zonewiki doesn't hold the wiki folder's lock")
		return
	}
	mark := filepath.Join(st.Cfg.Data, people.StateDirName, prunedFileName)
	now := st.Now()
	if !pruneDue(mark, now) {
		return
	}
	reads, err := st.listedReads()
	if err != nil {
		oplog.Logf("git: what no commit reaches isn't pruned (the next start tries again): %v", err)
		return
	}
	for _, r := range repos {
		if other, err := losesBy(reads, r); err != nil {
			oplog.Logf("git: what no commit reaches isn't pruned in %s (the next start tries again): whether another space's history is there can't be told: %v", r.dir(), err)
			whole = false
			continue
		} else if other != "" {
			oplog.Logf("git: what no commit reaches isn't pruned in %s: the space %q has its history, or part of it, there and could lose it", r.dir(), other)
			continue
		}
		if !r.gitRepo().PruneNow(now, &st.CommitMu) {
			whole = false
		}
	}
	if !whole {
		return
	}
	if err := atomicfile.Write(mark, strconv.FormatInt(now.Unix(), 10)+"\n"); err != nil {
		oplog.Logf("git: the prune's mark can't be written (%v): the next start prunes again", err)
	}
}

// listedReads: where each repository on the wiki's list reads its history from
// (history.ReadsOf), by key, looked at once for a whole pass. An error, which
// names the space, where that can't be told of one.
func (st *Store) listedReads() (map[string]history.Reads, error) {
	list, err := readReposList(st.Cfg.Data)
	if err != nil {
		return nil, err
	}
	reads := make(map[string]history.Reads, len(list))
	for key := range list {
		if reads[key], err = history.ReadsOf(keyDir(st.Cfg.Data, storage.StoreKey(key))); err != nil {
			return nil, fmt.Errorf("where the history of the space %q is can't be told: %w", key, err)
		}
	}
	return reads, nil
}

// losesBy: another repository of reads (listedReads) that a prune of r could
// take objects from (history.Reads.LosesBy), "" where none is.
func losesBy(reads map[string]history.Reads, r *repo) (string, error) {
	for key, other := range reads {
		if key == string(r.key) {
			continue
		}
		if loses, err := other.LosesBy(r.dir()); loses || err != nil {
			return key, err
		}
	}
	return "", nil
}

// pruneDue: the start's prune is due by its mark at path (pruneAtStart):
// one that can't be read or parsed, or names a time after now, is no
// reason to wait.
func pruneDue(path string, now time.Time) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	last := time.Unix(sec, 0)
	return err != nil || last.After(now) || now.Sub(last) >= gitrepo.PruneAfter
}

// mendPackIndex: a pack of each of the wiki's repositories that lost its
// index indexed again (spacerepo's MendPackIndex), asked by every start (StartKind)
// before anything else writes there; nothing for one without git or a
// .git (the start's other checks say why one can't be read).
func (st *Store) mendPackIndex() error {
	rs, err := st.allRepos()
	if err != nil {
		return err
	}
	for _, r := range rs {
		if there, err := history.HasGitDir(r.dir()); !st.Cfg.Caps.History || !there || err != nil {
			continue
		}
		if err := r.gitRepo().MendPackIndex(); err != nil {
			return err
		}
	}
	return nil
}
