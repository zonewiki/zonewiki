// The wiki's repositories set up at a start or a later scan to keep its
// history on (GitSetup, foundSetUp), and whether a store has one
// (NoRepository). None is made here.

package store

import (
	"context"
	"io/fs"
	"slices"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// GitSetup sets up each of the wiki's repositories (allRepos; one, its
// folder, for a wiki kept whole) to keep its history on (foundSetUp; one
// this start made isn't said to be found: tendSetUp), then says that the
// git-remote setting is ignored (sayRemoteIgnored), or that there is no
// git to keep a history with. It makes none: a space's
// is made by MakeSpaceRepo, and a store without its repository is refused
// (unopenableInPlace). The error, the first repository's: its .git is
// there but can't be read (history.HasGitDir), or it has none and its
// store can't be marked so; Zonewiki doesn't start then. All are looked
// at first, in their order, then tended side by side.
// Open to main for the export's tests alone, to storetest for a test's
// store with git.
//
//zone:door main storetest
func (st *Store) GitSetup() error {
	if !st.Cfg.Caps.History {
		oplog.Logf("git isn't installed (not on PATH): the wiki keeps no history, so no versions or undo")
		return nil
	}
	rs, err := st.allRepos()
	if err != nil {
		return err
	}
	var there []*repo
	for _, r := range rs {
		if has, err := history.HasGitDir(r.dir()); err != nil {
			return err
		} else if has {
			if !r.isSetUp(r.dir()) { // else made by this start, which said so
				r.sayFound()
			}
			there = append(there, r)
		} else if err := st.unopenableInPlace(r.key, r.dir()); err != nil {
			return err
		}
	}
	SideBySide(len(there), func(i int) error { there[i].tendSetUp(); return nil })
	st.sayRemoteIgnored()
	return nil
}

// foundSetUp: the repository found in its folder set up to keep the
// wiki's history on by a later scan, where a store became openable
// (scanStores): said in the log, then tended (tendSetUp), as GitSetup does.
func (r *repo) foundSetUp() {
	r.sayFound()
	r.tendSetUp()
}

// sayFound: said in the log that the repository was found in its folder.
func (r *repo) sayFound() {
	oplog.Logf("found a git repository in %s: the wiki's history goes on from it", r.dir())
}

// tendSetUp: the repository noted (noteSetUp), its stale locks
// removed, a damaged index built anew (MendIndex), and Zonewiki's
// committer's name and address each given where it has none
// (GiveCommitter; each commit names its author itself, commitAuthor). No
// hooks: git runs with none (RunGit). GitSetup tends several at once, so it
// touches this repository alone, and what it logs names it.
func (r *repo) tendSetUp() {
	r.noteSetUp()
	// A rescan removes a lock by the start's rule (older than a minute): no
	// git of Zonewiki's runs longer (GitTimeout), and it wrote nothing here yet.
	r.removeStaleLocks()
	if said := r.gitRepo().MendIndex(context.Background(), history.GitTimeout); said != "" {
		oplog.Logf("%s", said)
	}
	r.gitRepo().GiveCommitter()
}

// unopenableInPlace: the store key, whose folder dir has no repository,
// can't be opened from now on (lost), for the why the scan gave where it
// found it so, else as a scan would find it (noRepositoryHere), even
// where its .git went after the scan saw it, so its history isn't read as
// empty nor a write left uncommitted, by pages opened before either
// (servedWay). Files a stop left there are never committed, and so never
// served. The start goes on past it: nil. That why is the error in a
// table not read from the wiki's folders (repos.found; a test's,
// SplitStores), which marks no store so.
func (st *Store) unopenableInPlace(key storage.StoreKey, dir string) error {
	st.repos.Lock()
	marks, why := st.repos.found, st.repos.unopenable[key]
	st.repos.Unlock()
	if why == nil {
		why = st.lost(key, nil, noRepositoryHere(key, dir))
	}
	if marks {
		return nil
	}
	return why
}

// noteSetUp: the repository's folder has its repository now (GitSetup
// found it, or it was made: makeStore, newWikiMain, initMakeMain), which
// isSetUp reads.
func (r *repo) noteSetUp() {
	r.setUp.Lock()
	defer r.setUp.Unlock()
	r.setUp.dir = r.dir()
}

// isSetUp: the repository was set up in the folder data in this process
// (noteSetUp).
func (r *repo) isSetUp(data string) bool {
	r.setUp.Lock()
	defer r.setUp.Unlock()
	return r.setUp.dir != "" && r.setUp.dir == data
}

// NoRepository: the store key, one of the wiki's, has no repository
// (.git), and GitSetup set none up there in this process: a folder before
// its first start (a command) has no history to read. A repository gone
// from under the running server is no proof of none: false, and its history's reads fail (H2). A key not
// among the wiki's stores has none. An error where .git can't be looked
// at, where the table of stores refuses (tableErr), and for a store that
// can't be opened (noRepositoryIn). The one
// rule for a live repository: a store's history (its Log),
// the tasks' mark and zonewiki export ask it (repo.noRepositoryIn).
// Open to main, whose commands ask whether they may go on: no page.
//
//zone:door main
func (st *Store) NoRepository(key storage.StoreKey) (bool, error) {
	if err := st.tableErr(); err != nil {
		return false, err
	}
	keys, err := st.storeKeys()
	if err != nil {
		return false, err
	}
	if !slices.Contains(keys, key) {
		return true, nil
	}
	r := st.repoOf(key)
	return r.noRepositoryIn(r.dir())
}

// noRepositoryIn: NoRepository of the repository at the folder data,
// which a git store opened there asks for its Log
// (gitstore.Options.NoRepository, bound to it at open: the folder read
// then, not at each Log, which may run on another goroutine while a test
// points the wiki elsewhere). Set up is this repository's own: another's
// GitSetup is no answer for it. A store that can't be opened
// (unopenableErr) answers why: its folder without .git is no proof of no
// history.
func (r *repo) noRepositoryIn(data string) (bool, error) {
	if err := r.st.unopenableErr(r.key); err != nil {
		return false, err
	}
	if r.isSetUp(data) {
		return false, nil
	}
	there, err := history.HasGitDir(data)
	return !there && err == nil, err
}

// noRepositoryOf: noRepositoryIn bound to the folder data.
func (r *repo) noRepositoryOf(data string) func() (bool, error) {
	return func() (bool, error) { return r.noRepositoryIn(data) }
}

// removeStaleLocks: Repo.RemoveStaleLocks, a lock left young noted for
// ClearLeftLocks.
func (r *repo) removeStaleLocks() {
	r.gitRepo().RemoveStaleLocks(func(lock string, info fs.FileInfo) { r.st.leftLocks.leave(r.key, lock, info) })
}

// sayRemoteIgnored says in the log that git-remote (the settings file)
// is ignored, where it is set: at the git store's start (GitSetup) and
// when the setting changes. No repository of the wiki gets a remote from
// it: a space's is the host's to add, with git. Without git nothing is
// said, as there is no history to point.
func (st *Store) sayRemoteIgnored() {
	switch {
	case st.Current.Load().GitRemote == "":
	case openStore != nil:
		oplog.Logf("this wiki's store keeps no remote: git-remote is ignored")
	case st.Cfg.Caps.History:
		oplog.Logf("this wiki keeps a repository per space: git-remote is ignored")
	}
}
