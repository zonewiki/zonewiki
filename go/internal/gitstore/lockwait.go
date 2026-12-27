// A commit beside another git: a person's `git commit` in the same space
// holds the repository's index.lock for a moment, and a commit of Zonewiki's
// fails meanwhile. It is tried again while that lock is young.

package gitstore

import (
	"cmp"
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
// git that holds the lock may have put files back already. So is one where a
// file can't be looked at then (storage.ErrUnseen).
func commitWaiting(o *Options, rules storage.NameRules, root string, l storage.Landing, rels []string, still func() error) (d storage.Landed, err error) {
	defer func() { err = failedStill(err, still) }()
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

// failedStill: err, a commit's failure (nil: none), with still's error first
// where the files don't lie, or can't be looked at; one err says already isn't
// said twice, and one taken back in part is not in place anyway.
func failedStill(err error, still func() error) error {
	if err == nil || errors.Is(err, storage.ErrPutBack) || errors.Is(err, storage.ErrTakeBack) {
		return err
	}
	back := still()
	if back == nil || errors.Is(err, storage.ErrUnseen) && !errors.Is(back, storage.ErrPutBack) {
		return err
	}
	return fmt.Errorf("%w; %w", back, err)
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
// A storage.ErrUnseen where none does, but one can't be looked at, now or, of
// l.Also, before.
// It looks once git add has read the files, so a change between the two, or
// after the look, isn't seen. A stat a file each time, none read. The error names
// those that differ or can't be told, and why one can't be looked at.
func stillLies(root string, l storage.Landing, disturbed func() (changed []string, unseen []unseenFile)) func() error {
	lay := make(map[string]alsoLies, len(l.Also))
	for _, rel := range l.Also {
		lay[rel] = lookAlso(root, rel)
	}
	return func() error {
		var changed []string
		var unseen []unseenFile
		if disturbed != nil {
			changed, unseen = disturbed()
		}
		for rel, was := range lay {
			switch now := lookAlso(root, rel); {
			case was.unseen != nil || now.unseen != nil:
				unseen = append(unseen, unseenFile{rel, cmp.Or(now.unseen, was.unseen)})
			case was.folder || now != was:
				changed = append(changed, rel)
			}
		}
		if len(changed)+len(unseen) == 0 {
			return nil
		}
		names, whys := changed, []string(nil)
		for _, u := range unseen {
			names, whys = append(names, u.rel), append(whys, fmt.Sprintf("%s: %v", u.rel, u.why))
		}
		slices.Sort(names)
		slices.Sort(whys)
		why := strings.Join(slices.Compact(whys), "; ")
		if len(changed) == 0 {
			return fmt.Errorf("commit %q: %w: %s", l.Message, storage.ErrUnseen, why)
		}
		if why != "" {
			why = "; not to be looked at: " + why
		}
		return fmt.Errorf("commit %q: %w, or that can't be told: %s%s", l.Message, storage.ErrPutBack, strings.Join(slices.Compact(names), ", "), why)
	}
}

// alsoLies: how a file of a Landing's Also lies (stillLies): its stamp, none
// where nothing is there; folder: one that is no repository of its own, of
// which it can't be told; unseen: why it can't be looked at, nil where it can.
type alsoLies struct {
	at     storage.Stamp
	folder bool
	unseen error
}

// lookAlso: how rel under root lies now.
func lookAlso(root, rel string) alsoLies {
	path := filepath.Join(root, filepath.FromSlash(rel))
	st, err := os.Lstat(path)
	switch {
	case notThere(err):
		return alsoLies{}
	case err != nil:
		return alsoLies{unseen: err}
	}
	lies := alsoLies{at: storage.FileStamp(st)}
	if st.IsDir() {
		if _, err = os.Lstat(filepath.Join(path, ".git")); notThere(err) {
			lies.folder = true
		} else {
			lies.unseen = err
		}
	}
	return lies
}
