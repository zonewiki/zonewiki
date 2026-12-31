// Git as it runs in one of the wiki's repositories: the repository at its
// folder (gitRepo), git's calls in it (RunGit...), a path as git names it
// (WikiRel), the git side (gitSide), and a commit as the hook Committed
// hears of it. The repositories' setting up is gitsetup.go's, their packs
// are packs.go's.

package store

import (
	"path/filepath"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/spacerepo"
	"zonewiki/internal/storage"
)

// GitResult: how a git call ended (gitrepo.Result; Code 124: timed out).
// Open to the doors as a type they are handed or fill.
//
//zone:door
type GitResult = gitrepo.Result

// gitRepo: the repository as git runs in it, at its folder.
// Git syncs its packs where ZONE_SYNC is on (gitrepo.Repo.Sync).
func (r *repo) gitRepo() spacerepo.Repo {
	return spacerepo.Repo{Repo: gitrepo.Repo{Dir: r.dir(), Env: r.st.ZoneEnv(), Sync: r.st.Cfg.Sync}}
}

// ZoneEnv: with the wiki's timezone set, git writes a commit's time and
// reads "local" as that zone's (history's times, --date=format-local).
func (st *Store) ZoneEnv() []string {
	if s := st.Settings(); s != nil && s.Zone != nil {
		return []string{"TZ=" + s.Timezone}
	}
	return nil
}

// RunGit, RunGitEnv, RunGitPaths and RunGitShares: spacerepo.Repo's, in the
// repository as it is at the call (gitRepo): what the git store's Land asks
// of the repository it lands in (gitstore.Options.Git).
func (r *repo) RunGit(args ...string) GitResult { return r.gitRepo().RunGit(args...) }

// RunGitEnv: Repo.RunGitEnv.
func (r *repo) RunGitEnv(timeout time.Duration, input string, env []string, args ...string) GitResult {
	return r.gitRepo().RunGitEnv(timeout, input, env, args...)
}

// RunGitPaths: Repo.RunGitPaths.
func (r *repo) RunGitPaths(paths []string, args ...string) GitResult {
	return r.gitRepo().RunGitPaths(paths, args...)
}

// RunGitShares: Repo.RunGitShares.
func (r *repo) RunGitShares(paths []string, args ...string) GitResult {
	return r.gitRepo().RunGitShares(paths, args...)
}

// WikiRel: a file's path relative to the wiki, with "/" (as git names it).
// Open to web as a path's form, nothing read.
//
//zone:door web
func (st *Store) WikiRel(path string) (string, bool) {
	rel, err := filepath.Rel(st.Cfg.Data, path)
	return filepath.ToSlash(rel), err == nil
}

// gitSide: the store's git side, with the optional pieces storage asks
// of a store by type (Upkeep's): reached through Side, asked of it as of
// any store, never by a type assertion.
type gitSide struct{ st *Store }

// Commit: a commit git made, as the hook Committed hears of it: by User
// (as asked: Visitor for a public wiki's visitor), its Sha as git named
// it in the store, the repository, it was made in (Sha.Store; "" the one
// of a wiki kept whole), its ID "" when its answer didn't say; its
// Changed paths, the wiki's rels; and Tells: who its pages name anew is
// told; with Tells, Parent: HEAD before it in the same store, its ID ""
// when there was none (the first commit).
// Open to the test helpers alone: a commit seen (Committed).
//
//zone:door storetest accesstest
type Commit struct {
	User        string
	Sha, Parent storage.VersionAt
	Changed     []string
	Tells       bool
}
