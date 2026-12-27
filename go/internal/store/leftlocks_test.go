package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
)

// leftLockAt: an empty lock name in main/'s .git, age old (below zero: from
// the future).
func leftLockAt(t *testing.T, st *Store, name string, age time.Duration) string {
	t.Helper()
	lock := filepath.Join(st.Cfg.Data, "main", ".git", name)
	at := time.Now().Add(-age)
	if err := errors.Join(os.WriteFile(lock, nil, 0o666), os.Chtimes(lock, at, at)); err != nil {
		t.Fatal(err)
	}
	return lock
}

// leftLockCommit: a commit of main/p.md.
func leftLockCommit(t *testing.T, st *Store) error {
	t.Helper()
	writePage(t, st, "main/p.md")
	_, err := st.Land(Landing{Message: "Add p.md", Paths: []string{filepath.Join(st.Cfg.Data, "main", "p.md")}})
	return err
}

// A server killed inside a git and started again within the minute leaves
// that git's lock, whatever its date says: it is removed once it has lain
// unchanged for a minute of the running server's, and commits go through.
func TestALockLeftAtTheStartGoesAfterItsMinute(t *testing.T) {
	t.Parallel()
	for name, age := range map[string]time.Duration{"young": 5 * time.Second, "from the future": -time.Hour} {
		st := gitStoreRepo(t)
		lock := leftLockAt(t, st, "index.lock", age)
		if err := st.GitSetup(); err != nil { // the next start
			t.Fatal(err)
		}
		if st.ClearLeftLocks(time.Now().Add(50 * time.Second)) {
			t.Errorf("%s: removed within its minute", name)
		}
		if err := leftLockCommit(t, st); err == nil {
			t.Errorf("%s: a commit beside the lock went through", name)
		}
		if !st.ClearLeftLocks(time.Now().Add(2 * time.Minute)) {
			t.Errorf("%s: not removed after its minute", name)
		}
		if _, err := os.Lstat(lock); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the lock after the look: %v", name, err)
		}
		if err := leftLockCommit(t, st); err != nil {
			t.Errorf("%s: a commit after the look: %v", name, err)
		}
		if len(st.leftLocks.by) != 0 {
			t.Errorf("%s: still looked for: %v", name, st.leftLocks.by)
		}
	}
}

// A lock that isn't the one the start left is a living git's: it stays,
// and isn't looked at again. So does one of a store that can't be opened,
// which is looked at once it can.
func TestALeftLockThatChangedStays(t *testing.T) {
	t.Parallel()
	later := time.Now().Add(2 * time.Minute)
	for name, change := range map[string]func(lock string) error{
		"another file": func(lock string) error {
			// Beside the first, so that it isn't given its inode.
			return errors.Join(os.WriteFile(lock+"2", nil, 0o666), os.Rename(lock+"2", lock))
		},
		"written to": func(lock string) error { return os.WriteFile(lock, []byte("DIRC"), 0o666) },
	} {
		st := gitStoreRepo(t)
		lock := leftLockAt(t, st, "index.lock", 5*time.Second)
		if err := errors.Join(st.GitSetup(), change(lock)); err != nil {
			t.Fatal(err)
		}
		if st.ClearLeftLocks(later) || st.ClearLeftLocks(later.Add(time.Hour)) {
			t.Errorf("%s: a lock said removed", name)
		}
		if _, err := os.Lstat(lock); err != nil {
			t.Errorf("%s: %v; want it left", name, err)
		}
	}

	st := gitStoreRepo(t)
	lock := leftLockAt(t, st, "index.lock", 5*time.Second)
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	unopenable := func(why error) {
		st.repos.Lock()
		defer st.repos.Unlock()
		st.setUnopenableLocked("main", why)
	}
	unopenable(errors.New("not its own"))
	if _, err := os.Lstat(lock); st.ClearLeftLocks(later) || err != nil {
		t.Errorf("a lock in a store that can't be opened: removed, or %v", err)
	}
	unopenable(nil)
	if !st.ClearLeftLocks(later) {
		t.Error("the store opened again: its lock not removed")
	}
}

// A killed git config's lock keeps the start from giving the repository its
// committer, without which no commit goes through: an old one goes first,
// and after a young one it is given in the same run, once the lock went,
// removed or by itself. A living git's stays, and nothing is written beside
// it, nor in a store that can't be opened.
func TestACommitterKeptOutByALockIsGivenOnceItWent(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		age   time.Duration
		then  func(st *Store, lock string) error
		given bool
	}{
		"old":            {time.Hour, nil, true},
		"young":          {5 * time.Second, nil, true},
		"gone by itself": {5 * time.Second, func(_ *Store, lock string) error { return os.Remove(lock) }, true},
		"a living git's": {5 * time.Second, func(_ *Store, lock string) error { return os.WriteFile(lock, []byte("[core]"), 0o666) }, false},
		"gone from a store that can't be opened": {5 * time.Second, func(st *Store, lock string) error {
			st.repos.Lock()
			defer st.repos.Unlock()
			st.setUnopenableLocked("main", errors.New("not its own"))
			return os.Remove(lock)
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := gitStoreRepo(t)
			for _, key := range []string{"user.email", "user.name"} {
				if r := gitStoreMain(st).RunGit("config", "--unset-all", key); r.Code != 0 {
					t.Fatalf("%+v", r)
				}
			}
			lock := leftLockAt(t, st, "config.lock", c.age)
			if err := st.GitSetup(); err != nil {
				t.Fatal(err)
			}
			config := filepath.Join(filepath.Dir(lock), "config")
			given := func() bool {
				text := plaintest.FileText(t, config)
				return strings.Contains(text, "name = "+AppName) && strings.Contains(text, "email = "+history.OwnEmail)
			}
			if young := c.age < time.Minute; given() == young {
				t.Errorf("after the start the committer is given: %v", young)
			}
			if c.then != nil {
				if err := c.then(st, lock); err != nil {
					t.Fatal(err)
				}
			}
			st.ClearLeftLocks(time.Now().Add(2 * time.Minute))
			if given() != c.given {
				t.Errorf("after the look the committer is given: %v", !c.given)
			}
			if _, err := os.Lstat(lock); (err == nil) != (name == "a living git's") {
				t.Errorf("the lock after the look: %v", err)
			}
			if c.given {
				if err := leftLockCommit(t, st); err != nil {
					t.Errorf("a commit after the look: %v", err)
				}
			}
		})
	}
}

// A lock gone by itself is no matter; one that can't be looked at, at the
// start or after its minute, is left, with a line in the log. Not in
// parallel: it reads the log.
func TestALeftLockThatCantBeLookedAtIsSaid(t *testing.T) {
	st := gitStoreRepo(t)
	gone := leftLockAt(t, st, "index.lock", 0)
	leftLockAt(t, st, "logs/HEAD.lock", 0)
	if err := errors.Join(st.GitSetup(), os.Remove(gone)); err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(st.Cfg.Data, "main", ".git", "logs")
	if err := errors.Join(os.Rename(logs, logs+"-away"), os.Symlink("logs", logs)); err != nil { // a loop
		t.Fatal(err)
	}
	const said = "logs/HEAD.lock can't be looked at"
	look := plaintest.StderrOf(t, func() {
		if st.ClearLeftLocks(time.Now().Add(2 * time.Minute)) {
			t.Error("a lock said removed")
		}
	})
	if strings.Count(look, said) != 1 || strings.Contains(look, "index.lock") {
		t.Errorf("the look says %q; want one line of logs/HEAD.lock", look)
	}
	start := plaintest.StderrOf(t, func() { st.repoOf("main").removeStaleLocks() })
	if !strings.Contains(start, said) || len(st.leftLocks.by) != 0 {
		t.Errorf("the start says %q, and looks again for %v", start, st.leftLocks.by)
	}
}

// A lock that can't be removed after its minute is left and said once, not
// at every look. Not in parallel: it reads the log.
func TestALeftLockThatCantBeRemovedIsSaidOnce(t *testing.T) {
	st := gitStoreRepo(t)
	lock := filepath.Join(st.Cfg.Data, "main", ".git", "index.lock")
	if err := errors.Join(os.MkdirAll(filepath.Join(lock, "full"), 0o777), st.GitSetup()); err != nil { // a folder with something in it
		t.Fatal(err)
	}
	later := time.Now().Add(2 * time.Minute)
	said := plaintest.StderrOf(t, func() {
		if st.ClearLeftLocks(later) || st.ClearLeftLocks(later.Add(time.Minute)) {
			t.Error("a lock said removed")
		}
	})
	if strings.Count(said, "could not remove") != 1 {
		t.Errorf("two looks say %q; want one line that it could not be removed", said)
	}
}

// The look and the removal wait for a commit under way, whose git may take
// the lock's name; a look with nothing due waits for none.
func TestALeftLockGoesUnderTheCommitLock(t *testing.T) {
	t.Parallel()
	st := gitStoreRepo(t)
	leftLockAt(t, st, "index.lock", 5*time.Second)
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	st.CommitMu.Lock()
	if st.ClearLeftLocks(time.Now()) { // hangs where it waits
		t.Error("removed within its minute")
	}
	cleared := make(chan bool, 1)
	go func() { cleared <- st.ClearLeftLocks(time.Now().Add(2 * time.Minute)) }()
	select {
	case <-cleared:
		t.Error("the look didn't wait for the commit under way")
		st.CommitMu.Unlock()
	case <-time.After(100 * time.Millisecond):
		st.CommitMu.Unlock()
		if !<-cleared {
			t.Error("not removed after the commit")
		}
	}
}
