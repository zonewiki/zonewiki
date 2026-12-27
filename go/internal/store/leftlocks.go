// The locks a start left in a repository because they were young
// (removeStaleLocks), looked at once more while Zonewiki runs.

package store

import (
	"io/fs"
	"path/filepath"
	"sync"
	"time"
	"zonewiki/internal/oplog"
	"zonewiki/internal/spacerepo"
	"zonewiki/internal/storage"
)

// leftLocks: the locks left, by path; its own lock, held below CommitMu and
// above the repositories' table.
type leftLocks struct {
	sync.Mutex
	by map[string]leftLock
}

// leftLock: one left in the store key, as it was when it was seen (whose
// monotonic clock tells its minute: its own date may be wrong).
type leftLock struct {
	key  storage.StoreKey
	as   storage.Stamp
	seen time.Time
}

// leave: the young lock at path, as info says, looked at again later.
func (l *leftLocks) leave(key storage.StoreKey, path string, info fs.FileInfo) {
	l.Lock()
	defer l.Unlock()
	if l.by == nil {
		l.by = map[string]leftLock{}
	}
	l.by[path] = leftLock{key: key, as: storage.FileStamp(info), seen: time.Now()}
}

// due: whether one was left over a minute before now.
func (l *leftLocks) due(now time.Time) bool {
	l.Lock()
	defer l.Unlock()
	for _, left := range l.by {
		if now.Sub(left.seen) > time.Minute {
			return true
		}
	}
	return false
}

// ClearLeftLocks looks once more at each lock a start left over a minute
// before now, under the commit lock, and removes it where it is still the
// same file, unchanged: a stopped git's. Another one is a living git's, and
// stays, as does one that can't be looked at. One in a store that can't be
// opened, whose .git may not be its own, waits until it can. Once the
// config's is gone, by this or by itself, the repository is given the
// committer the start couldn't write beside it (GiveCommitter). True where
// one was removed, or the committer seen to: what waited for it can be
// committed.
func (st *Store) ClearLeftLocks(now time.Time) (cleared bool) {
	if !st.leftLocks.due(now) {
		return false // the commit lock isn't waited for
	}
	st.CommitMu.Lock()
	defer st.CommitMu.Unlock()
	st.leftLocks.Lock()
	defer st.leftLocks.Unlock()
	for path, left := range st.leftLocks.by {
		if now.Sub(left.seen) <= time.Minute {
			continue
		}
		info := spacerepo.LookAtLock(path)
		if info != nil && st.unopenableErr(left.key) != nil {
			continue
		}
		delete(st.leftLocks.by, path)
		gone := info == nil
		switch {
		case gone:
		case storage.FileStamp(info) != left.as:
			oplog.Logf("left %s: it isn't the lock found before, so a git is at work in the wiki's folder", path)
		default:
			gone = spacerepo.RemoveLock(path, "unchanged for a minute")
			cleared = cleared || gone
		}
		if r := st.repoOf(left.key).gitRepo(); gone && path == filepath.Join(r.GitDir(), spacerepo.ConfigLock) && st.unopenableErr(left.key) == nil {
			r.GiveCommitter()
			cleared = true
		}
	}
	return cleared
}
