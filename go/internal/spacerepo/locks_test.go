package spacerepo

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/plaintest"
)

// staleLockNames: every lock RemoveStaleLocks looks at, in a repository on
// the branch main.
var staleLockNames = []string{"index.lock", "HEAD.lock", "packed-refs.lock", "logs/HEAD.lock", ConfigLock,
	"refs/heads/main.lock", "logs/refs/heads/main.lock"}

// staleLockRepo: a repository on main with each of staleLockNames, age old
// (below zero: from the future).
func staleLockRepo(t *testing.T, age time.Duration) Repo {
	t.Helper()
	r := repoOfFiles(t)
	if res := r.RunGit("branch", "-M", "main"); res.Code != 0 {
		t.Fatal(res.Stderr)
	}
	at := time.Now().Add(-age)
	for _, name := range staleLockNames {
		lock := filepath.Join(r.GitDir(), name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(lock), 0o777), os.WriteFile(lock, nil, 0o666), os.Chtimes(lock, at, at)); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// A lock older than a minute goes, whichever git's write it was; a younger
// one, or one from the future, may be a running git's: it stays, and leave
// gets it with its facts as it was seen.
func TestRemoveStaleLocksByAge(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		age  time.Duration
		stay bool
	}{
		"old":             {2 * time.Minute, false},
		"young":           {30 * time.Second, true},
		"from the future": {-time.Hour, true},
	} {
		r := staleLockRepo(t, c.age)
		left := map[string]fs.FileInfo{}
		r.RemoveStaleLocks(func(lock string, info fs.FileInfo) { left[lock] = info })
		for _, rel := range staleLockNames {
			lock := filepath.Join(r.GitDir(), rel)
			info, err := os.Lstat(lock)
			if there := err == nil; there != c.stay {
				t.Errorf("%s: %s is there: %v, want %v (%v)", name, rel, there, c.stay, err)
			}
			if told := left[lock]; (told != nil) != c.stay || c.stay && (!os.SameFile(told, info) || !told.ModTime().Equal(info.ModTime())) {
				t.Errorf("%s: leave was handed %v for %s, want its facts: %v", name, told, rel, c.stay)
			}
		}
		if want := len(staleLockNames); c.stay && len(left) != want || !c.stay && len(left) != 0 {
			t.Errorf("%s: %d locks left: %v", name, len(left), left)
		}
	}
}

// A lock that can't be looked at is left, said in the log, and isn't handed
// on; one that can't be removed is no removal. Not in parallel: it reads the
// log.
func TestRemoveStaleLocksSaysWhatItCant(t *testing.T) {
	r := repoOfFiles(t)
	logs, index := filepath.Join(r.GitDir(), "logs"), filepath.Join(r.GitDir(), "index.lock")
	old := time.Now().Add(-time.Hour)
	if err := errors.Join(os.RemoveAll(logs), os.Symlink("logs", logs), // a loop
		os.MkdirAll(filepath.Join(index, "full"), 0o777), os.Chtimes(index, old, old)); err != nil { // a folder with something in it
		t.Fatal(err)
	}
	said := plaintest.StderrOf(t, func() {
		r.RemoveStaleLocks(func(lock string, _ fs.FileInfo) { t.Errorf("%s handed to leave", lock) })
	})
	if !strings.Contains(said, "logs/HEAD.lock can't be looked at, and is left") || !strings.Contains(said, "could not remove "+index) ||
		strings.Contains(said, "removed "+index) || strings.Contains(said, "packed-refs.lock") {
		t.Errorf("the log says %q", said)
	}
	said = plaintest.StderrOf(t, func() {
		if RemoveLock(index, "old") {
			t.Error("a lock that is still there said removed")
		}
	})
	if strings.Count(said, "\n") != 1 {
		t.Errorf("the log says %q, want one line", said)
	}
}

// A HEAD that names a branch outside .git has no lock removed there, and a
// lock that is a link is looked at itself, not what it points to.
func TestRemoveStaleLocksStaysInGitDir(t *testing.T) {
	t.Parallel()
	r := repoOfFiles(t)
	outside, link := filepath.Join(r.Dir, "x.lock"), filepath.Join(r.GitDir(), "index.lock")
	old := time.Now().Add(-time.Hour)
	if err := errors.Join(os.WriteFile(filepath.Join(r.GitDir(), "HEAD"), []byte("ref: refs/../../x\n"), 0o666),
		os.WriteFile(outside, nil, 0o666), os.Chtimes(outside, old, old), os.Symlink("nowhere", link)); err != nil {
		t.Fatal(err)
	}
	var left []string
	r.RemoveStaleLocks(func(lock string, _ fs.FileInfo) { left = append(left, lock) })
	if _, err := os.Lstat(outside); err != nil {
		t.Errorf("a lock outside .git is gone: %v", err)
	}
	if len(left) != 1 || left[0] != link {
		t.Errorf("handed to leave: %v, want the young link %s", left, link)
	}
}
