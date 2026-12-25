// A commit beside another git: a person's `git commit` in the same space
// holds the repository's index.lock for a moment, and a commit of Zonewiki's
// fails meanwhile. It is tried again while that lock is young.

package gitstore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

const (
	lockBound = time.Second            // a commit's waits together, and the age from which a lock is not waited for
	lockPause = 100 * time.Millisecond // between two tries
)

// lockMetError: a git that failed as another held the index's lock.
type lockMetError struct{ error }

func (e lockMetError) Unwrap() error { return e.error }

// metLock: r is git's end where it can't take the index's lock: 128, as it
// dies, and the lock's path, the same in every language. A hook that
// refuses, or that met a lock itself, ends git commit with 1: it has run,
// and isn't to run again.
func metLock(r gitrepo.Result) bool {
	return r.Code == 128 && strings.Contains(r.Stderr, ".git/index.lock")
}

// commitWaiting: commitRels, run again as a whole while it meets a young
// index.lock (the commit that held it may have taken rels in: nothing is
// left to commit then), for lockBound in all; one that waited is a line in
// the log: the space and how long, no page's name. Each try, the first too,
// commits only what still lies as l left it (still: stillLies). A lock
// gone when looked at gets one more try at once; one of lockBound's age, one
// from the future (a wrong clock), one that can't be looked at and any
// other error fail at once. A commit that failed is still's error too where
// the files no longer lie as l left them (storage.ErrPutBack): what was put
// back between the look and git commit leaves it nothing to commit, and a
// git that holds the lock may have put files back already.
func commitWaiting(o *Options, rules storage.NameRules, root string, l storage.Landing, rels []string, still func() error) (d storage.Landed, err error) {
	defer func() {
		if err != nil && !errors.Is(err, storage.ErrPutBack) {
			if back := still(); back != nil {
				err = fmt.Errorf("%w; %w", back, err)
			}
		}
	}()
	d, err = commitRels(o, rules, root, l, rels, still)
	if _, met := err.(lockMetError); !met {
		return d, err
	}
	now, pause := o.now, o.pause
	if now == nil {
		now, pause = time.Now, time.Sleep
	}
	began := now()
	waited, gone := false, false
	for met := true; met; _, met = err.(lockMetError) {
		st, unseen := os.Lstat(filepath.Join(root, ".git", "index.lock"))
		if unseen != nil {
			if gone || !notThere(unseen) {
				break
			}
			gone = true
		} else {
			age, rest := now().Sub(st.ModTime()), lockBound-now().Sub(began)
			if age < 0 || age >= lockBound || rest <= 0 {
				break
			}
			pause(min(lockPause, rest))
			waited, gone = true, false
		}
		d, err = commitAgain(o, rules, root, l, rels, still)
	}
	if waited {
		end := "then committed"
		if err != nil {
			end = "not committed"
		}
		oplog.Logf("a commit waited %v for another git at work in the space %q, %s", now().Sub(began).Round(time.Millisecond), o.Space, end)
	}
	return d, err
}

// commitAgain: commitRels after another git's lock: with nothing left to
// commit, that git's commit took rels in, and is synced next (syncNext).
func commitAgain(o *Options, rules storage.NameRules, root string, l storage.Landing, rels []string, still func() error) (storage.Landed, error) {
	d, err := commitRels(o, rules, root, l, rels, still)
	if err == nil && len(d.Changed) == 0 {
		o.syncNext()
	}
	return d, err
}

// stillLies: a look, for each try of the commit, whether l's files lie as it
// left them: what l placed or took away (disturbed; nil: l placed nothing)
// and what lay there already (l.Also, looked at now). Another git may
// have put old files back (reset --hard, stash), or a hand have edited one:
// neither is l's change. A storage.ErrPutBack where one differs or can't be told, as a
// folder can't, but for one that is a repository of its own (.git), of which
// git commits the name of its commit alone; a file made anew with the same text differs too.
// It looks once git add has read the files, so a change between the two, or
// after the look, isn't seen. A stat a file each time, none read. The error names
// those that differ or can't be told.
func stillLies(root string, l storage.Landing, disturbed func() []string) func() error {
	look := func(rel string) (at storage.Stamp, told bool) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		st, err := os.Lstat(path)
		if err != nil {
			return at, notThere(err)
		}
		if st.IsDir() {
			_, err = os.Lstat(filepath.Join(path, ".git"))
		}
		return storage.FileStamp(st), err == nil
	}
	lay := make(map[string]storage.Stamp, len(l.Also))
	untold := map[string]bool{}
	for _, rel := range l.Also {
		at, told := look(rel)
		lay[rel], untold[rel] = at, !told
	}
	return func() error {
		var differ []string
		if disturbed != nil {
			differ = disturbed()
		}
		for rel, was := range lay {
			at, told := look(rel)
			if untold[rel] || !told || at != was {
				differ = append(differ, rel)
			}
		}
		if len(differ) > 0 {
			slices.Sort(differ)
			return fmt.Errorf("commit %q: %w, or that can't be told: %s", l.Message, storage.ErrPutBack, strings.Join(slices.Compact(differ), ", "))
		}
		return nil
	}
}
