// A content write's way into the wiki once its files are on disk (Land):
// its folders synced, its paths committed, the commit's hook told, with a
// test's stop between the steps (Steps).

package store

import (
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
)

// Landing: what a content write hands over once its files are on disk.
type Landing struct {
	User    string   // whom the commit names ("": Zonewiki itself, or a wiki without users)
	Message string   // the commit's message, said with commitwords' words
	Paths   []string // every path the write touched: written, both ends of a move, removed
	Quiet   bool     // tells nobody of the names its pages hold (an import brings text written elsewhere)
}

// Step: a named point of a write, where a test (Steps) may stop it.
type Step string

const (
	StepWrite  Step = "write"  // before each file is put in place
	StepSync   Step = "sync"   // files written, folders not yet synced
	StepCommit Step = "commit" // synced, git not yet asked
	StepTell   Step = "tell"   // committed, the hook not yet run
)

// Land makes the write at l.Paths durable and committed, and tells who is
// to be told. Its folders are synced (atomicfile.SyncDirs, where
// ZONE_SYNC is on: Config.Sync) before git is asked, also in a wiki
// without git, where the write then counts as one (usage.go) and nothing
// is committed. Then the paths, and only they,
// are staged and committed together as l.User's, the committer always
// Zonewiki, one commit at a time (CommitMu): another's add between this
// add and its commit would go into this commit, in this user's name.
// Whatever else is staged (a git add by hand on the host) stays staged,
// out of this commit. A path neither on disk nor in git (the old name of a
// page never committed) has nothing to commit; nothing to commit at all is
// no error. Under the same CommitMu the commit's hook runs (Committed),
// which tells who the commit's pages name anew unless l is Quiet.
//
// sha is the commit as git named it, "" when no commit was made or git
// didn't name it; only err says whether Land failed. A failure (a sync
// the disk refused, a stale index.lock, a hook that refuses) is logged
// and returned: the files stay as written, in the Uncommitted list, and
// stay l.User's drafts (keepDrafts), so a later commit still names them.
//
// A test's stop (Steps) at sync or commit is such a failure; at tell git
// has committed: the drafts are forgotten and the commit counted, only
// the hook is skipped, the stop logged and nil returned.
func (st *Store) Land(l Landing) (sha string, err error) {
	defer st.keepDrafts(l.User, l.Paths, &err)
	if err = st.landStep(StepSync, l); err != nil {
		return "", err
	}
	if st.Cfg.Sync {
		if err = atomicfile.SyncDirs(st.Cfg.Data, l.Paths...); err != nil {
			oplog.Logf("commit %q: the folders not synced: %v", l.Message, err)
			return "", err
		}
	}
	if !st.Cfg.GitEnabled {
		// No history: a write still counts as one (usage.go), by its paths.
		var rels []string
		for _, p := range l.Paths {
			if rel, ok := st.WikiRel(p); ok {
				rels = append(rels, rel)
			}
		}
		st.usageCommit(l.Message, rels)
		return "", nil
	}
	if err = st.landStep(StepCommit, l); err != nil {
		return "", err
	}
	st.CommitMu.Lock()
	defer st.CommitMu.Unlock()
	rels, candidates, err := st.commitCandidates(l.Message, l.Paths)
	if err != nil {
		return "", err
	}
	if len(candidates) == 0 {
		st.ForgetDrafts(rels...)
		return "", nil
	}
	changed, err := st.stageCandidates(l.Message, candidates)
	if err != nil {
		return "", err
	}
	if len(changed) == 0 {
		st.ForgetDrafts(rels...)
		return "", nil
	}
	return st.commitChanged(l, rels, changed)
}

// landStep: what the fault point of a build for the fault matrix
// (atomicfile.Fault), then the test's stop (Steps), says of l at step; nil
// without either.
func (st *Store) landStep(step Step, l Landing) error {
	if err := atomicfile.Fault(string(step), l.Message); err != nil {
		return err
	}
	if st.Steps == nil {
		return nil
	}
	return st.Steps(step, l)
}
