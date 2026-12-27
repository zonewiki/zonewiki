// A store whose folder or repository went while Zonewiki runs, or was gone
// at the start: found so before a call reads it as empty (goneErr), kept as
// one that can't be opened (lost), and opened again once its own repository
// is back in place (repoBack, backErr).

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// servedWay: nil where the store key may answer a call now: it isn't closed
// (closedErr), it can be
// opened (unopenableErr: listed, its folder without a repository), or its
// repository is back (repoBack), the way to it may be taken (storeWay) and
// its repository didn't go since (goneErr); asked before every call, so a
// store found without its repository answers no more, though it was opened
// before.
func (st *Store) servedWay(key router.Key) error {
	st.StoreAsks.Add(1)
	if why := st.closedErr(key); why != nil {
		return why
	}
	if why := st.unopenableErr(key); why != nil {
		if why = st.repoBack(key, why); why != nil {
			return why
		}
	}
	if err := st.storeWay(key); err != nil {
		return err
	}
	return st.repoOf(key).goneErr()
}

// goneErr: why the store can't answer though its repository was set up in
// this process (setUp): it has no .git now, as where the volume mounted
// there went. It would read as a space without a page or a task, whose
// names and task ids are free, or a write would go into the mount point.
// The key can't be opened from then on (lost), so that nothing but its own
// repository opens it again (repoBack). nil with a .git there, which is
// all a healthy store is asked, for the store "" and where no git keeps a
// history, whose folder nothing tells from one never written in.
func (r *repo) goneErr() error {
	if r.key == "" || !r.isSetUp(r.dir()) {
		return nil
	}
	if there, err := history.HasGitDir(r.dir()); there || err != nil {
		return nil // one that can't be looked at: the call's own reads say it
	}
	return r.st.lost(r.key, nil, noRepositoryHere(r.key, r.dir()))
}

// noRepositoryHere: why the store key can't be opened, whose folder dir has
// no .git: it is empty or not there (goneRepoErr), it holds other files
// (noRepositoryErr), or it can't be looked at.
func noRepositoryHere(key storage.StoreKey, dir string) error {
	switch es, err := os.ReadDir(dir); {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("the store %q can't be looked at: %v", key, err)
	case len(es) > 0:
		return noRepositoryErr(key, dir)
	}
	return goneRepoErr(key, dir)
}

// noRepositoryFound: noRepositoryHere as a scan says it, which read made, the
// list of the repositories Zonewiki made: a folder that can be looked at,
// of a key that never had one by a list that can be believed (neverOurs),
// is somebody else's (madeByHandErr, marked router.ErrNotOurs), so the
// stores together are asked without it (listedStores). Never main's.
func (at scanStart) noRepositoryFound(made map[string]RepoMade, key storage.StoreKey, dir string) error {
	if _, err := os.ReadDir(dir); err == nil && key != mainStore {
		if why := at.neverOurs(made, key, madeByHandErr(key, dir)); errors.Is(why, router.ErrNotOurs) {
			return why
		}
	}
	return noRepositoryHere(key, dir)
}

// lost: the store key, one of the table's, can't be opened from now on, for
// why, which is returned; said in the log where it wasn't the why before.
// was: why it couldn't be when the caller looked (nil: it could): what was
// put since stays, and is returned: a scan's why, or nil where the store
// was opened again. A table not read from the wiki's folders (a test's) stays as it is: no
// repository there is on the list repoBack asks.
func (st *Store) lost(key storage.StoreKey, was, why error) error {
	now, put := st.putLost(key, was, why)
	if put {
		oplog.Logf("%v", now)
	}
	return now
}

// putLost: lost's change of the table, and why the store can't be opened
// now; false where it changed nothing.
func (st *Store) putLost(key storage.StoreKey, was, why error) (error, bool) {
	st.repos.Lock()
	defer st.repos.Unlock()
	now := st.repos.unopenable[key]
	switch {
	case !st.repos.found || !slices.Contains(st.repos.keys, key) || now != nil && now.Error() == why.Error():
		return why, false
	case now != was:
		return now, false
	}
	st.setUnopenableLocked(key, why)
	st.repos.gen++ // a scan begun before puts no table read with the key openable back (scanPut)
	return why, true
}

// backAgain: how long a store whose .git backErr refused answers with that
// why before a call looks again: each look runs git, and every listing of
// the wiki asks each store.
const backAgain = time.Second

// repoBack: nil where the store key, which can't be opened for why, is
// opened again: its own repository is in its folder (backErr), on the way
// storeWay allows; else why it still can't be. Only a store with a .git is
// looked at by git, one call at a time (scanMu; the calls that waited find
// it opened, or refused just now) and once in backAgain. The key alone is
// opened, no scan made: another folder that can't be listed is no matter.
// Without git nothing tells its own repository: the next scan opens it.
func (st *Store) repoBack(key storage.StoreKey, why error) error {
	if !st.Cfg.Caps.History || st.storeWay(key) != nil {
		return why
	}
	r := st.repoOf(key)
	if there, err := history.HasGitDir(r.dir()); err == nil && !there {
		r.refused.Store(nil)
		if errors.Is(why, router.ErrNotOurs) {
			return why // never one of ours: the next scan looks again
		}
		return st.lost(key, why, noRepositoryHere(key, r.dir()))
	}
	if r.refusedJustNow() {
		return why
	}
	st.scanMu.Lock()
	defer st.scanMu.Unlock()
	if why = st.unopenableErr(key); why == nil || r.refusedJustNow() { // a scan's since, it may be
		return why
	}
	if err := r.backErr(); err != nil {
		now := time.Now()
		r.refused.Store(&now)
		return st.lost(key, why, r.stillNotOurs(why, err))
	}
	st.checkAtNextStart(key)
	r.foundSetUp()
	st.repos.Lock()
	defer st.repos.Unlock()
	st.setUnopenableLocked(key, nil)
	st.repos.gen++
	return nil
}

// stillNotOurs: err, backErr's of the store, which couldn't be opened for
// was: marked router.ErrNotOurs where was is and the list of the
// repositories, which can be believed, still doesn't name the store, as the
// next scan says it (neverOurs): a git init in a folder made by hand.
func (r *repo) stillNotOurs(was, err error) error {
	if !errors.Is(was, router.ErrNotOurs) {
		return err
	}
	made, unread := readReposList(r.st.Cfg.Data)
	if unread != nil {
		return err
	}
	return scanStart{data: r.st.Cfg.Data}.neverOurs(made, r.key, err)
}

// refusedJustNow: backErr refused what lies there less than backAgain ago.
func (r *repo) refusedJustNow() bool {
	at := r.refused.Load()
	return at != nil && time.Since(*at) < backAgain
}

// backErr: why the .git in the folder of the store, which couldn't be
// opened until now, doesn't open it while Zonewiki runs: it isn't on the
// list of the repositories Zonewiki made, or not the store's own (notOwn).
// A start asks less (WikiFolderError).
func (r *repo) backErr() error {
	sha, listed, err := r.st.RepoFirstCommit(r.key)
	switch {
	case err != nil:
		return err
	case !listed:
		return foreignRepoErr(string(r.key), r.dir())
	}
	if why := r.notOwn(sha); why != "" {
		return fmt.Errorf("the store %q stays closed: the repository in its folder %s %s. Restore the space beside the wiki "+
			"and rename its folder into place; if its history was rewritten on purpose, start Zonewiki again to take it", r.key, r.dir(), why)
	}
	return nil
}

// notOwn: why what lies in the store's folder isn't its own repository, or
// can't be told to be, as words that follow the folder's name; "" where it
// is: a folder there (no link and no file naming another), which git takes
// for a repository (folderError), with a commit at HEAD, and holding sha,
// the first commit the list names ("": none, an import's). Read as the
// store's, an empty .git or another's would say that the space has no
// pages. A copy of the repository that is there while its pages are still
// being copied can't be told.
func (r *repo) notOwn(sha string) string {
	if at, err := history.GitElsewhere(r.dir()); err != nil {
		return fmt.Sprintf("can't be told (%v)", err)
	} else if at != "" {
		return fmt.Sprintf("lies elsewhere (a link or a file names %s)", at)
	}
	if err := r.folderError(); err != nil {
		return fmt.Sprintf("is none Zonewiki can use (%v)", err)
	}
	if !r.holds("HEAD") {
		return "has no commit at HEAD that can be read"
	}
	if sha != "" && !r.holds(sha) {
		return fmt.Sprintf("lacks the space's first commit %s (%s/%s), so it is another repository", sha, people.StateDirName, ReposListName)
	}
	return ""
}

// holds: the store's repository holds commit; false where git can't say.
func (r *repo) holds(commit string) bool {
	return r.RunGit("rev-parse", "--verify", "--quiet", "--end-of-options", commit+"^{commit}").Code == 0
}

// stillLost: in read, a scan's from at, each key that couldn't be opened
// before and has a .git now that isn't its own repository (backErr) is
// still one that can't be opened, said in the log where that why is new. A
// start's scan, with no table before, asks nothing.
func (st *Store) stillLost(at scanStart, read *scanRead) {
	if !at.history {
		return
	}
	for _, key := range read.keys {
		was := at.unopenable[key]
		if was == nil || read.unopenable[key] != nil {
			continue
		}
		if why := st.repoOf(key).backErr(); why != nil {
			read.unopenable[key] = why
			if was.Error() != why.Error() {
				oplog.Logf("%v", why)
			}
		}
	}
}
