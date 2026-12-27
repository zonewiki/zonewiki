// Version history in git: setting the wiki's repository up, .zone/ kept
// out of git (ExcludeState), commits, diffs (a page's log
// across renames is changes.go's), the git side (gitSide).

package store

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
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

// spacesReposError: why no repository is made at the wiki's root (the
// repository "") where its folder keeps stores of their own
// (storeRepoIn: ~/, or a space's folder with its .git): a wiki kept in a
// repository per space whose format file says otherwise (taken back to
// 3 by hand) would get one over its spaces', which would take their
// files in. An error too where the folder can't be looked at; nil for
// any other repository, kept in its store's folder.
func (r *repo) spacesReposError() error {
	if r.key != "" {
		return nil
	}
	data := r.dir()
	at, err := storeRepoIn(data, "")
	switch {
	case err != nil:
		return fmt.Errorf("%s in %s can't be looked at (%v), so whether the wiki keeps a repository per space can't "+
			"be told, and no repository is made at its root: make it readable", at, data, err)
	case at != "":
		return fmt.Errorf("%s in %s is a store of a wiki kept in a repository per space, though %s doesn't say %d: no "+
			"repository is made at the root over the spaces' own. If the wiki was changed to that format, write %d into %s; else "+
			"move %s out of the wiki's folder", at, data, FormatFileName, ReposFormat, ReposFormat, FormatFileName, at)
	}
	return nil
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

// WikiFolderError: why Zonewiki doesn't use the wiki's folder (OuterRepo,
// or a .git that is no repository), nil if it does: the first of its
// repositories' folders (allRepos) it doesn't use, past the stores that
// can't be opened (unopenableErr), in which nothing is made. The start asks it
// first, before anything is written there, so a folder refused is left as
// it was.
func (st *Store) WikiFolderError() error {
	if !st.Cfg.Caps.History {
		return nil
	}
	return st.firstRepoError((*repo).folderError)
}

// ReposOwnerError: OwnerError of the repositories WikiFolderError asks,
// each by the check it makes, once the wiki's stores are read: for a
// command that runs git in them (zonewiki export).
//
//zone:door main
func (st *Store) ReposOwnerError() error { return st.firstRepoError((*repo).ownerError) }

// firstRepoError: ask's first error of the wiki's repositories, in their
// order (allRepos), past the stores that can't be opened (unopenableErr).
// They are asked side by side.
func (st *Store) firstRepoError(ask func(*repo) error) error {
	rs, err := st.allRepos()
	if err != nil {
		return err
	}
	return cmp.Or(SideBySide(len(rs), func(i int) error {
		if st.unopenableErr(rs[i].key) != nil {
			return nil // P7 a: that store fails, the start goes on; GitSetup leaves it so
		}
		return ask(rs[i])
	})...)
}

// newFolderError: why a new wiki (no format file) isn't begun in the
// wiki's folder, asked before anything is written there: it is another
// user's, or lies in another repository (folderError of the folder
// itself, whose main/ isn't there yet). Not asked on a store that keeps
// the wiki whole (openStore), which makes no repository.
func (st *Store) newFolderError() error {
	if openStore != nil {
		return nil
	}
	if n, err := st.ReadWikiFormat(); n != 0 || err != nil {
		return err
	}
	return st.repoOf("").folderError()
}

// folderError: WikiFolderError of the repository's folder.
func (r *repo) folderError() error {
	if !r.st.Cfg.Caps.History {
		return nil
	}
	if err := r.ownerError(); err != nil {
		return err
	}
	if there, err := history.HasGitDir(r.dir()); err != nil {
		return err // one git would pass over
	} else if !there {
		if err := r.spacesReposError(); err != nil {
			return err
		}
		return r.gitRepo().OuterRepo()
	}
	// The wiki's repository already, wherever it lies, if git takes it for one.
	return r.gitRepo().Usable()
}

// OwnerError: an error when the wiki's folder, its .git, or the
// repository a .git file names (gitdir:, as git reads it) belongs to
// another user than the one Zonewiki runs as; nil too where none is there
// yet. git refuses such a repository (safe.directory: its config could run
// another user's commands), but every git of the wiki names its repository
// (gitrepo.Repo), which skips that check; so the start (WikiFolderError),
// an export (ReposOwnerError) and an import make it first, before any git
// runs. Under sudo Zonewiki runs as root, and git's allowance for it
// (SUDO_UID) isn't made: files root wrote there would lock the owner out.
// One whose owner can't be asked is refused too. This one asks the wiki's
// folder itself, for a folder that is no wiki yet.
//
//zone:door main
func (st *Store) OwnerError() error { return st.repoOf("").ownerError() }

// ownerError: OwnerError of the repository's folder.
func (r *repo) ownerError() error { return spacerepo.FolderOwnerError(r.dir()) }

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

// gitSide: the store's git side, with the optional pieces storage asks
// of a store by type (Upkeep's): reached through Side, asked of it as of
// any store, never by a type assertion.
type gitSide struct{ st *Store }

// CommitAuthor: who a commit is by, as the history shows it: a user's
// name, or whoever committed by hand; "" for Zonewiki's own (and for
// "Zone", its name before 2026-11-23, in an older wiki's history).
func (st *Store) CommitAuthor(name string) string {
	if name == AppName || name == "Zone" {
		return ""
	}
	return name
}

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

// packSoon counts a commit in the repository and starts its pack when it
// is time.
func (r *repo) packSoon() {
	r.packing.Lock()
	defer r.packing.Unlock()
	if r.packing.Commits++; r.packing.Commits < history.PackEvery || r.packing.Running {
		return
	}
	r.packing.Commits, r.packing.Running = 0, true
	go r.packNow(0)
}

// claimPack: the repository's pack marked running, false where one
// already runs (claimed by another).
func (r *repo) claimPack() bool {
	r.packing.Lock()
	defer r.packing.Unlock()
	if r.packing.Running {
		return false
	}
	r.packing.Running = true
	return true
}

// PackAtStart, in the background: first the start's prune of every
// repository in one pass (pruneAtStart), then in each repository the
// loose objects an earlier run left packed when they are many, or the
// packs are (packNow): a few loose objects are no reason to pack at every start. A repository whose
// pack already runs is left to it, and not pruned (no prune beside a
// pack or a join): the pass is then not whole, and writes no mark.
func (st *Store) PackAtStart() {
	if !st.Cfg.Caps.History {
		return
	}
	var claimed []*repo
	all, _ := st.allRepos() // none where the table refuses: nothing packed then
	for _, r := range all {
		if r.claimPack() {
			claimed = append(claimed, r)
		}
	}
	if len(claimed) == 0 {
		return
	}
	go func() {
		st.pruneAtStart(claimed, len(claimed) == len(all))
		for _, r := range claimed {
			r.packNow(history.PackLoose)
		}
	}()
}

// looseObjects: how many loose objects the repository has (git
// count-objects: "12 objects, 48 kilobytes"); 0 when git doesn't say.
func (r *repo) looseObjects() int {
	n, _ := strconv.Atoi(strings.Fields(r.RunGit("count-objects").Stdout + " 0")[0])
	return n
}

// PackingNow: a pack or a join runs in the wiki's repository ""
// (Packing, made or not) or any other the store made (repos.by), whether
// or not the table lists it now: one the table refuses, or a scan
// dropped, may still pack, and Settle waits for it.
func (st *Store) PackingNow() bool {
	st.repos.Lock()
	ps := []*packing{&st.Packing}
	for _, r := range st.repos.by {
		ps = append(ps, r.packing)
	}
	st.repos.Unlock()
	for _, p := range ps {
		p.Lock()
		running := p.Running
		p.Unlock()
		if running {
			return true
		}
	}
	return false
}

// packNow packs the repository (packSoon; PackAtStart: only with atLeast
// loose objects or packs to join, which a prune that fails at each start
// leaves, after the start's prune), and marks its pack done. The
// pack is made beside whatever commits; the loose objects it made
// superfluous are removed while no commit runs (CommitMu, the wiki's
// one: a commit in any repository waits): removing them takes their
// folders along, and a git add that is writing into one just then fails.
// The pack's name is synced before (Repo.SyncPacks), else nothing is removed,
// nor beside another git's packing (Repo.Prune): a later pack removes them.
// When the packs have become many or heavy (Repo.TimeToJoin) they are
// made one, JoinPacks. A store that can't be opened is passed over.
func (r *repo) packNow(atLeast int) {
	defer func() {
		r.packing.Lock()
		r.packing.Running = false
		r.packing.Unlock()
	}()
	if r.st.unopenableErr(r.key) != nil {
		return // nothing to pack: its why is in the log already
	}
	repo := r.gitRepo()
	if atLeast > 0 && r.looseObjects() < atLeast && !repo.TimeToJoin() {
		if !repo.HasGraph() { // a wiki from before Zonewiki wrote it
			history.WriteGraph(repo.Repo)
		}
		return
	}
	res := repo.Pack(context.Background(), history.PackTimeout)
	if res.Code == 0 {
		res = repo.SyncPacks()
	}
	if res.Code == 0 {
		r.st.CommitMu.Lock()
		res = repo.Prune(context.Background(), history.GitTimeout)
		r.st.CommitMu.Unlock()
		if repo.TimeToJoin() { // a prune refused too: only a join takes in a pack a killed git left
			res = r.st.JoinPacks(repo)
		}
	}
	if res.Code != 0 {
		oplog.Logf("git: packing failed (the repository stays as it is, only larger): %s", strings.TrimSpace(res.Stderr+" "+res.Stdout))
	}
	history.WriteGraph(repo.Repo)
}

// prunedFileName: the start's prune's mark in .zone (pruneAtStart): when
// it last took away what nothing reaches, in unix seconds. One for the
// wiki, whatever its repositories.
const prunedFileName = "pruned"

// pruneAtStart takes away the objects of each repository of repos that
// nothing has reached for gitrepo.PruneAfter (Repo.PruneUnreachable), in
// one pass at most once in that time: when its mark (prunedFileName) is
// older, or absent, unreadable or in the future. First in PackAtStart's
// background, so no Pack or Join runs beside it in a repository of repos
// (their packs are claimed), and each repository under CommitMu, taken
// and freed per repository: a save, and the requests queued behind its
// page lock or TaskFiles, waits (seconds; minutes in a repository of GBs
// of uploads; history.PruneTimeout at most), reads go on. Only where
// this Zonewiki holds the wiki folder's lock (TakeFolderLock): needed,
// though no proof that no other runs (a network file system may lock
// only locally). The mark is written once, after the pass, and only
// where whole says repos are all the wiki's and each was pruned: a
// repository with no .git, or one that can't be looked at, a failed
// step, or a commit-graph not written anew, leaves the mark as it was (the
// next start prunes all again: a prune is idempotent) and stops no other
// repository's; a stop
// mid-pass leaves it so too. The repository stays whole at every step
// (git writes a new pack whole, and where the wiki syncs its name is on
// disk, before an old one is removed: a power cut loses none either).
func (st *Store) pruneAtStart(repos []*repo, whole bool) {
	if st.folderLock == nil {
		oplog.Logf("git: what no commit reaches isn't pruned: this Zonewiki doesn't hold the wiki folder's lock")
		return
	}
	mark := filepath.Join(st.Cfg.Data, people.StateDirName, prunedFileName)
	now := st.Now()
	if !pruneDue(mark, now) {
		return
	}
	for _, r := range repos {
		if !r.prune(now) {
			whole = false
		}
	}
	if !whole {
		return
	}
	if err := atomicfile.Write(mark, strconv.FormatInt(now.Unix(), 10)+"\n"); err != nil {
		oplog.Logf("git: the prune's mark can't be written (%v): the next start prunes again", err)
	}
}

// prune: pruneAtStart's prune of the one repository, under CommitMu;
// true where it was pruned and its commit-graph written anew, or has no
// .git (nothing to prune: a store that can't be opened); false where its
// .git can't be looked at, or a step failed (logged).
func (r *repo) prune(now time.Time) bool {
	if has, err := history.HasGitDir(r.dir()); err != nil || !has {
		return err == nil
	}
	r.st.CommitMu.Lock()
	defer r.st.CommitMu.Unlock()
	p, res := r.gitRepo().PruneUnreachable(context.Background(), history.PruneTimeout, now)
	if res.Code != 0 {
		oplog.Logf("git: what no commit reaches isn't pruned, or only in part (the next start tries again): %s",
			strings.TrimSpace(res.Stderr+" "+res.Stdout))
		return false
	}
	oplog.Logf("git: pruned %d objects that nothing reached for two weeks; %d left", p.Objects-p.Left, p.Left)
	if p.Graph.Code != 0 { // removed (Repo.PruneUnreachable): one left may name a pruned commit
		oplog.Logf("git: rewriting the commit-graph after the prune failed (the next start prunes again, and a pack writes it): %s",
			strings.TrimSpace(p.Graph.Stderr))
		return false
	}
	return true
}

// pruneDue: the start's prune is due by its mark at path (pruneAtStart):
// one that can't be read or parsed, or names a time after now, is no
// reason to wait.
func pruneDue(path string, now time.Time) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	last := time.Unix(sec, 0)
	return err != nil || last.After(now) || now.Sub(last) >= gitrepo.PruneAfter
}

// JoinPacks makes the repository's packs one. The pack is written beside
// whatever commits (Repo.Join: it reads the whole history, minutes in a
// repository of some hundred thousand commits), and no commit waits for
// it; only the packs it stands for, and what is loose and packed now, are
// removed while no commit runs, which reads no object: under CommitMu all
// of it, every save of the wiki would wait for the join, as long as the
// history makes it. The joined pack's name is synced first (Repo.SyncPacks).
// Beside another git's gc nothing is joined, or nothing removed (Repo.Drop).
func (st *Store) JoinPacks(repo spacerepo.Repo) gitrepo.Result {
	joined, r := repo.Join(context.Background(), history.JoinTimeout, &st.CommitMu)
	if r.Code != 0 || len(joined.Old) == 0 {
		return r
	}
	if r := repo.SyncPacks(); r.Code != 0 {
		return r
	}
	st.CommitMu.Lock()
	defer st.CommitMu.Unlock()
	if r := repo.Drop(joined); r.Code != 0 {
		return r
	}
	return repo.Prune(context.Background(), history.GitTimeout)
}

// usersInHistory: a user who made a commit in the wiki's history, "" if
// none did (spacerepo's UserInHistory). A wiki with such commits had
// users, so it isn't named as a new one (HadUsersBefore). On the store
// openStore names, its own history is read (storeUsersInHistory), never
// .git. A wiki kept in several repositories has each read in turn until
// one names a user; one that can't be read is an error, never "no users"
// (R5).
func (st *Store) usersInHistory() (string, error) {
	if openStore != nil {
		return st.storeUsersInHistory()
	}
	rs, err := st.allRepos()
	if err != nil {
		return "", err
	}
	for _, r := range rs {
		if user, err := r.gitRepo().UserInHistory(st.Cfg.Caps.History); err != nil || user != "" {
			return user, err
		}
	}
	return "", nil
}

// mendPackIndex: a pack of each of the wiki's repositories that lost its
// index indexed again (spacerepo's MendPackIndex), asked by every start (StartKind)
// before anything else writes there; nothing for one without git or a
// .git (the start's other checks say why one can't be read).
func (st *Store) mendPackIndex() error {
	rs, err := st.allRepos()
	if err != nil {
		return err
	}
	for _, r := range rs {
		if there, err := history.HasGitDir(r.dir()); !st.Cfg.Caps.History || !there || err != nil {
			continue
		}
		if err := r.gitRepo().MendPackIndex(); err != nil {
			return err
		}
	}
	return nil
}

// RelativeTime: "2 days ago".
// Open as the clock, no page.
//
//zone:door web
func (st *Store) RelativeTime(t time.Time) string {
	seconds := int(st.Now().Sub(t).Seconds())
	unit := func(n int, name string) string {
		if n != 1 {
			name += "s"
		}
		return strconv.Itoa(n) + " " + name + " ago"
	}
	switch {
	case seconds < 60:
		return "just now"
	case seconds < 3600:
		return unit(seconds/60, "minute")
	case seconds < 86400:
		return unit(seconds/3600, "hour")
	case seconds < 2592000:
		return unit(seconds/86400, "day")
	case seconds < 31536000:
		return unit(seconds/2592000, "month")
	}
	return unit(seconds/31536000, "year")
}

// UncommittedFileOf: the uncommitted file rel (relative to the wiki) as
// the History page lists it: its name as its title, its last change's
// day (in the wiki's zone) and how long ago where it can be stat'ed.
func (st *Store) UncommittedFileOf(rel string) UncommittedFile {
	f := UncommittedFile{Filepath: rel, Title: rel}
	if fi, err := os.Stat(filepath.Join(st.Cfg.Data, rel)); err == nil {
		f.Mtime, f.Rel = fi.ModTime().In(st.Zone()).Format("2006-01-02"), st.RelativeTime(fi.ModTime())
	}
	return f
}
