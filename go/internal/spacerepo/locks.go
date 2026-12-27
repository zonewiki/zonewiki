// The locks a stopped git left in a repository, removed once they are old
// (RemoveStaleLocks).

package spacerepo

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"zonewiki/internal/gitrepo"
	"zonewiki/internal/oplog"
)

// GitDir: the repository's .git, in its folder.
func (r Repo) GitDir() string { return filepath.Join(r.Dir, ".git") }

// ConfigLock: git's lock in .git as it writes the repository's config.
const ConfigLock = "config.lock"

// RemoveStaleLocks removes the locks a git stopped while it wrote the
// index, HEAD, the branch, packed-refs, the config or, in git reflog
// expire, a log of the two left (Zonewiki, its container or machine ended),
// which fail the commits after it ("index.lock: File exists"), the giving of
// a committer (GiveCommitter) or the mending of the logs, where older than a
// minute; a younger one may be a person's git, and is left, and handed to
// leave, for the store to look at again (ClearLeftLocks). GitSetup asks it
// of each repository before the start's first git write there, and the check
// of its history before that.
func (r Repo) RemoveStaleLocks(leave func(lock string, info fs.FileInfo)) {
	dir := r.GitDir()
	locks := []string{"index.lock", "HEAD.lock", "packed-refs.lock", "logs/HEAD.lock", ConfigLock}
	if ref, _ := gitrepo.HeadID(dir); ref != "" && filepath.IsLocal(ref) {
		locks = append(locks, ref+".lock", "logs/"+ref+".lock")
	}
	for _, name := range locks {
		removeStaleLock(filepath.Join(dir, name), leave)
	}
}

// removeStaleLock: RemoveStaleLocks of the one at lock.
func removeStaleLock(lock string, leave func(lock string, info fs.FileInfo)) {
	info := LookAtLock(lock)
	if info == nil {
		return
	}
	age := time.Since(info.ModTime()).Round(time.Second)
	if age > time.Minute {
		RemoveLock(lock, age.String()+" old")
		return
	}
	leave(lock, info)
	oplog.Logf("left %s, %v old: a git may be running in the wiki's folder, and git fails beside it; Zonewiki, while it runs, removes it once it has lain unchanged for a minute", lock, age)
}

// LookAtLock: the lock's facts; nil where there is none, or where it can't
// be looked at, which the log says: it is left then.
func LookAtLock(lock string) fs.FileInfo {
	info, err := os.Lstat(lock)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			oplog.Logf("%s can't be looked at, and is left (%v): if a stopped git left it, git fails beside it until it is removed", lock, err)
		}
		return nil
	}
	return info
}

// RemoveLock: the lock a stopped git left, which is so old, removed; false,
// said in the log, where it can't be.
func RemoveLock(lock, old string) bool {
	if err := os.Remove(lock); err != nil {
		oplog.Logf("could not remove %s, %s, which a stopped git left (%v): git fails beside it until it is removed", lock, old, err)
		return false
	}
	oplog.Logf("removed %s, %s, which a stopped git left", lock, old)
	return true
}
