// Version history in git: setting the wiki's repository up, .zone/ kept
// out of git (ExcludeState), commits, diffs (a page's log
// across renames is changes.go's), the git side (gitSide).

package store

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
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
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// GitResult: how a git call ended (gitrepo.Result; Code 124: timed out).
// Open to the doors as a type they are handed or fill.
//
//zone:door
type GitResult = gitrepo.Result

// gitRepo: the repository as git runs in it, at its folder.
// Git syncs its packs where ZONE_SYNC is on (gitrepo.Repo.Sync).
func (r *repo) gitRepo() gitrepo.Repo {
	return gitrepo.Repo{Dir: r.dir(), Env: r.st.ZoneEnv(), Sync: r.st.Cfg.Sync}
}

// ZoneEnv: with the wiki's timezone set, git writes a commit's time and
// reads "local" as that zone's (history's times, --date=format-local).
func (st *Store) ZoneEnv() []string {
	if s := st.Settings(); s != nil && s.Zone != nil {
		return []string{"TZ=" + s.Timezone}
	}
	return nil
}

// RunGit runs git in the repository. A git that can't start or times
// out counts as failed, like a git that exits non-zero.
func (r *repo) RunGit(args ...string) GitResult { return r.RunGitFor(history.GitTimeout, args...) }

// RunGitFor: RunGit with its own time limit in place of GitTimeout.
func (r *repo) RunGitFor(timeout time.Duration, args ...string) GitResult {
	return r.RunGitIn(timeout, "", args...)
}

// RunGitIn: RunGitFor with input on git's standard input ("": none).
func (r *repo) RunGitIn(timeout time.Duration, input string, args ...string) GitResult {
	return r.RunGitEnv(timeout, input, nil, args...)
}

// RunGitEnv: RunGitIn with more of git's environment (GIT_INDEX_FILE=…).
// Not under a request's context: a write goes through to its commit
// whether or not the client waits for the answer.
func (r *repo) RunGitEnv(timeout time.Duration, input string, env []string, args ...string) GitResult {
	return r.gitRepo().Run(context.Background(), gitrepo.Call{Timeout: timeout, Input: input, Env: env}, args...)
}

// A list of paths that grows with the wiki (a commit of an import or of
// the upgrade's move: 44,728 paths at 500 spaces) doesn't fit on a command
// line (ARG_MAX: 2 MiB with the usual stack), and git refused to start
// ("argument list too long"). So such a list goes on git's standard input
// where the command takes it (RunGitPaths), or in shares that fit
// (RunGitShares).

// RunGitPaths: RunGit with paths as the pathspec (add, commit, reset, rm,
// checkout, restore): a short list as arguments after "--", a long one
// read from git's standard input (history.GitPathsCall). No paths: git isn't run,
// for none would mean every file.
func (r *repo) RunGitPaths(paths []string, args ...string) GitResult {
	if len(paths) == 0 {
		return GitResult{}
	}
	argv, input := history.GitPathsCall(paths, args...)
	return r.RunGitIn(history.GitTimeout, input, argv...)
}

// RunGitShares: RunGit with args, "--" and the paths, as often as it
// takes for the paths to fit (for a command that reads them from nowhere
// else: status, diff, ls-files, ls-tree, log); the outputs one after the
// other, and the first failure, which ends it. No paths: git is run with
// none, as before.
func (r *repo) RunGitShares(paths []string, args ...string) GitResult {
	args = append(args[:len(args):len(args)], "--")
	var out GitResult
	for {
		n, size := 0, 0
		for ; n < len(paths) && (n == 0 || size+len(paths[n]) <= history.PathShare); n++ {
			size += len(paths[n]) + 9 // and its end and its pointer
		}
		res := r.RunGit(append(args, paths[:n]...)...)
		out.Stdout, out.Stderr, out.Code = out.Stdout+res.Stdout, out.Stderr+res.Stderr, res.Code
		if res.Code != 0 || n == len(paths) {
			return out
		}
		paths = paths[n:]
	}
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
// (giveCommitter; each commit names its author itself, commitAuthor). No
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
	r.giveCommitter()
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

// gitDir: the repository's .git, in its folder.
func (r *repo) gitDir() string { return filepath.Join(r.dir(), ".git") }

// configLock: git's lock in .git as it writes the repository's config.
const configLock = "config.lock"

// removeStaleLocks removes the locks a git stopped while it wrote the
// index, HEAD, the branch, packed-refs, the config or, in git reflog
// expire, a log of the two left (Zonewiki, its container or machine ended),
// which fail the commits after it ("index.lock: File exists"), the giving of
// a committer (giveCommitter) or the mending of the logs, where older than a
// minute; a younger one may be a person's git, and is left for
// ClearLeftLocks. GitSetup asks it of each repository before the start's
// first git write there, and the check of its history before that.
func (r *repo) removeStaleLocks() {
	dir := r.gitDir()
	locks := []string{"index.lock", "HEAD.lock", "packed-refs.lock", "logs/HEAD.lock", configLock}
	if ref, _ := gitrepo.HeadID(dir); ref != "" && filepath.IsLocal(ref) {
		locks = append(locks, ref+".lock", "logs/"+ref+".lock")
	}
	for _, name := range locks {
		r.removeStaleLock(filepath.Join(dir, name))
	}
}

// removeStaleLock: removeStaleLocks of the one at lock.
func (r *repo) removeStaleLock(lock string) {
	info := lookAtLock(lock)
	if info == nil {
		return
	}
	age := time.Since(info.ModTime()).Round(time.Second)
	if age > time.Minute {
		removeLock(lock, age.String()+" old")
		return
	}
	r.st.leftLocks.leave(r.key, lock, info)
	oplog.Logf("left %s, %v old: a git may be running in the wiki's folder, and git fails beside it; Zonewiki, while it runs, removes it once it has lain unchanged for a minute", lock, age)
}

// WikiFolderError: why Zonewiki doesn't use the wiki's folder (outerRepo,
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
		return r.outerRepo()
	}
	// The wiki's repository already, wherever it lies, if git takes it for
	// one: an empty .git (an unmounted mount point) or a half-written one
	// it doesn't, and GitSetup's git calls, which don't name the
	// repository, would find one above the folder and write in it. Named
	// (--git-dir), git reads it whoever owns it, as usersInHistory does.
	data, err := filepath.Abs(r.dir())
	if err != nil {
		return err
	}
	git := filepath.Join(data, ".git")
	// Asked alone (Find: no GIT_WORK_TREE beside it, which would make any
	// repository one with a working tree), as --git-dir names it: git looks
	// for no other.
	res := gitrepo.Repo{Dir: data, Find: true}.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout},
		"-c", "safe.directory="+data, "--git-dir="+git, "rev-parse", "--git-dir", "--is-bare-repository")
	if res.Code != 0 {
		return fmt.Errorf("the wiki's %s is there but git takes it for no repository (%s): restore the repository", git, strings.TrimSpace(res.Stderr))
	}
	// A bare repository (git clone --mirror into .git) has no working tree
	// for the wiki's files: every add and commit would fail.
	if strings.HasSuffix(strings.TrimSpace(res.Stdout), "\ntrue") {
		return fmt.Errorf("the wiki's %s is a bare repository (core.bare is true), which has no working tree for the wiki's files: "+
			"clone it without --mirror or --bare, then start Zonewiki again", git)
	}
	return nil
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
func (r *repo) ownerError() error { return folderOwnerError(r.dir()) }

// folderOwnerError: OwnerError of the folder data: the folder, its .git,
// and the repository a .git file names.
func folderOwnerError(data string) error {
	git := filepath.Join(data, ".git")
	for _, path := range []string{data, git} {
		if err := pathOwnerError(path); err != nil {
			return err
		}
	}
	if fi, err := os.Stat(git); err != nil || !fi.Mode().IsRegular() {
		return nil // a folder, or none: one that can't be looked at was refused above
	}
	b, err := os.ReadFile(git)
	if err != nil {
		return ownerUntold(git, err)
	}
	dir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
	if !ok {
		return nil
	}
	if dir = strings.TrimSpace(dir); !filepath.IsAbs(dir) {
		dir = filepath.Join(data, dir)
	}
	return pathOwnerError(dir)
}

// pathOwnerError: folderOwnerError of path alone; nil where it isn't there.
func pathOwnerError(path string) error {
	switch uid, err := fileOwner(path); {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return ownerUntold(path, err)
	case uid != os.Geteuid():
		return fmt.Errorf("%s belongs to another user (uid %d) than the one Zonewiki runs as (uid %d), "+
			"and git keeps no history in a folder of another user's: run Zonewiki as that user, "+
			"or give the folder to this one (chown -R), then start Zonewiki again "+
			"(under sudo it runs as root, uid 0, even on your own folder: run it without sudo)", path, uid, os.Geteuid())
	}
	return nil
}

// ownerUntold: the refusal where err keeps path, or what it names, from
// being asked whose it is.
func ownerUntold(path string, err error) error {
	return fmt.Errorf("whose the repository at %s is can't be told (%w), and Zonewiki runs no git in another user's: "+
		"make it readable for the user Zonewiki runs as, or restore the repository, then start Zonewiki again", path, err)
}

// outerRepo: an error when the wiki's folder, not a repository yet, lies
// inside another one's working tree, which doesn't ignore it. A repository
// of the wiki's own there would hide its pages from the outer one (git
// takes a folder with a .git for another project: its add records a
// pointer, not the files), and it is most often a mistake: a ZONE_DATA
// that names a folder of a checkout. Where the outer repository ignores
// the folder (a home folder kept in git for its dotfiles, ignoring the
// rest), the wiki's own repository is what was meant. A folder that is a
// repository already is the wiki's, wherever it lies (GitSetup). Asked
// of each repository's folder before git init makes one there.
func (r *repo) outerRepo() error {
	data := r.dir()
	// The two calls look for a repository (Find), the one around the folder:
	// every other git of the store's names the wiki's own.
	res := gitrepo.Repo{Dir: data, Find: true}.Run(context.Background(),
		gitrepo.Call{Timeout: history.GitTimeout}, "rev-parse", "--show-toplevel")
	top := strings.TrimSpace(res.Stdout)
	if res.Code != 0 || top == "" {
		return nil // in no repository, or in one git won't read (another owner's): as before
	}
	if real, err := filepath.EvalSymlinks(top); err == nil {
		top = real
	}
	rel, err := filepath.Rel(top, data)
	if err != nil || rel == "." {
		return nil
	}
	// check-ignore takes no literal pathspecs (Zonewiki's default for git), so
	// the folder's name is one with its glob characters escaped.
	spec := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(filepath.ToSlash(rel)) + "/"
	ignored := gitrepo.Repo{Dir: top, Find: true}.Run(context.Background(),
		gitrepo.Call{Timeout: history.GitTimeout, Env: []string{"GIT_LITERAL_PATHSPECS=0"}}, "check-ignore", "-q", "--", spec)
	if ignored.Code == 0 {
		return nil
	}
	return fmt.Errorf("%s is inside the git repository %s, which doesn't ignore it. "+
		"Zonewiki keeps the wiki's history in a repository of its own, which would hide the wiki's files from that one. "+
		"Use a folder outside it, or add the folder to that repository's .gitignore (%s/), then start Zonewiki again.",
		data, top, filepath.ToSlash(rel))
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

// gitSide: the store's git side, with the optional pieces storage asks
// of a store by type (Upkeep's): reached through Side, asked of it as of
// any store, never by a type assertion.
type gitSide struct{ st *Store }

// ownCommitter: git's settings for a commit by Zonewiki.
var ownCommitter = [][2]string{{"user.email", history.OwnEmail}, {"user.name", AppName}}

// giveCommitter: ownCommitter's name and address, each only where git has
// none, in the repository's config or the host's: exit 1 and no word, or
// an empty value (git refuses to commit with an empty name). On any other
// failure (one that couldn't start says why; found, and none named) nothing
// is set, so a person's own is never written over.
func (r *repo) giveCommitter() {
	res := r.RunGit("config", "-z", "--get-regexp", `^user\.(email|name)$`)
	none := res.Code == 1 && res.Stderr == ""
	if !none && (res.Code != 0 || res.Stdout == "") {
		oplog.Logf("git config user.email and user.name can't be read in %s, and are left as they are: %s", r.dir(), strings.TrimSpace(res.Stderr))
		return
	}
	has := map[string]string{}
	for entry := range strings.SplitSeq(res.Stdout, "\x00") {
		key, value, _ := strings.Cut(entry, "\n") // no line end: a key without a value
		has[key] = value                          // the last one wins, as for git
	}
	for _, kv := range ownCommitter {
		if strings.TrimSpace(has[kv[0]]) == "" {
			r.configure(kv[0], kv[1])
		}
	}
}

// configure: key set to value in the repository's own config, a failure
// said in the log.
func (r *repo) configure(key, value string) {
	if res := r.RunGit("config", key, value); res.Code != 0 {
		oplog.Logf("git config %s failed in %s: %s", key, r.dir(), strings.TrimSpace(res.Stderr))
	}
}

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
			history.WriteGraph(repo)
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
	history.WriteGraph(repo)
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
func (st *Store) JoinPacks(repo gitrepo.Repo) gitrepo.Result {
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

// usersInHistory: a user who made a commit in the wiki's history (Zonewiki
// commits as "name <name@zone>" for a user: commitAuthor; from 2026-10-27 to
// 10-31 it wrote name@leaf, which counts too), "" if none did.
// A wiki with such commits had users, so it isn't named as a new one
// (HadUsersBefore). A
// history git can't read is an error, not one with no user's commit: else a lost
// object opened the wiki. Every branch is read (--all): a repository with
// no commit yet has none and git says so with success, so any failure,
// one of a git that can't start too, is an error. Where the branches show
// no user, commits no ref reaches are searched too (userInObjects). The
// reads name the
// repository (--git-dir), which git then reads whoever owns it: a data
// folder another user owns (root in a container on the host user's
// folder) started before, without a history, and is answered as any
// other; safe.directory is kept for a git that asks the owner there too.
// Only a .git that isn't there is
// no history: a .git file (a worktree, --separate-git-dir) is read as git
// reads it, and a .git that can't be looked at or names nothing
// (history.HasGitDir), or a history with no git on the PATH to read it, is an
// error too. On the store openStore names, its own history is read
// (storeUsersInHistory), never .git. A wiki kept in several repositories
// has each read in turn (repo.usersInHistory) until one names a user; one
// that can't be read is an error, never "no users" (R5).
func (st *Store) usersInHistory() (string, error) {
	if openStore != nil {
		return st.storeUsersInHistory()
	}
	rs, err := st.allRepos()
	if err != nil {
		return "", err
	}
	for _, r := range rs {
		if user, err := r.usersInHistory(); err != nil || user != "" {
			return user, err
		}
	}
	return "", nil
}

// usersInHistory: a user who made a commit in the repository's history,
// as the store's usersInHistory reads each of the wiki's.
func (r *repo) usersInHistory() (string, error) {
	if there, err := history.HasGitDir(r.dir()); err != nil {
		return "", fmt.Errorf("the wiki's history can't be read, to see whether it had users: %v", err)
	} else if !there {
		return "", nil
	}
	if !r.st.Cfg.Caps.History {
		return "", errors.New("this wiki has a git history (.git), and git isn't installed (not on PATH) to read it, " +
			"to see whether it had users: install git")
	}
	git, err := r.historyGit()
	if err != nil {
		return "", err
	}
	// A pack without its index first: git passes over its objects, in the
	// branches' history too. Refused here, never indexed (lostPackIndex):
	// a naming may run beside a running Zonewiki's bulk add.
	if err := r.lostPackIndex(git, false); err != nil {
		return "", err
	}
	got := r.RunGit(append(git, "log", "-1", "--all", "--author=@zone>", "--author=@leaf>", "--format=%an")...)
	if got.Code != 0 {
		return "", fmt.Errorf("git can't read the wiki's history, to see whether it had users: %s", strings.TrimSpace(got.Stderr))
	}
	if user := history.Author(got.Stdout); user != "" {
		return user, nil
	}
	return r.userInObjects(git)
}

// mendPackIndex: a pack of each of the wiki's repositories that lost its
// index indexed again (lostPackIndex), asked by every start (StartKind)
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
		git, err := r.historyGit()
		if err != nil {
			return err
		}
		if err := r.lostPackIndex(git, true); err != nil {
			return err
		}
	}
	return nil
}

// historyGit: git's arguments for a read of the repository's own history
// (usersInHistory, mendPackIndex).
func (r *repo) historyGit() ([]string, error) { return historyGitAt(r.dir()) }

// historyGitAt: historyGit of the repository at dir (ZoneAuthorsIn's
// too).
func historyGitAt(dir string) ([]string, error) {
	data, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	// --git-dir: a .git git doesn't take for a repository (an empty mount
	// point) is an error, not a reason to read the history of one above.
	// What the repository says can't hide a user's commit: no mailmap (a
	// .mailmap, mailmap.file or mailmap.blob, applied before --author
	// matches), no replace refs (a copy with no user's commit in a commit's place),
	// and no conversion (git's --encoding=none) before --author matches its
	// ASCII: not into the output encoding the config names, nor from the
	// one a commit's header names (git commit writes i18n.commitEncoding
	// there, the bytes unconverted), each of which could be UTF-16.
	git := []string{"-c", "safe.directory=" + data, "-c", "log.mailmap=false", "-c", "i18n.logOutputEncoding=",
		"--no-replace-objects", "--git-dir=" + filepath.Join(data, ".git")}
	return git, nil
}

// userInObjects: a user who made a commit no branch or other ref reaches,
// "" if none did: the commits among all the repository's objects (packed
// ones too), searched as the history read searches. Refs lost (a botched
// copy, a corrupted repository) or only partly (a tag or a stash left)
// can't hide a user's commit so; a repository with no user's commit among
// those no ref reaches (undo's leftovers, a detached HEAD whose branch was
// deleted) starts. No commit at all (one whose first commit
// failed) needs no search. A failure of either git call is an error, and
// so is anything the listing says on stderr: it passes over what it can't
// read (a pack whose index is empty or corrupt, a damaged object) with a
// word there and success. Only a partial clone's warning of its promisor
// remote, which every listing of one gives, is no error.
func (r *repo) userInObjects(git []string) (string, error) {
	got := r.RunGitEnv(history.GitTimeout, "", []string{"LC_ALL=C"}, // git's own words, not a translation
		append(git, "cat-file", "--batch-all-objects", "--unordered", "--batch-check=%(objecttype) %(objectname)")...)
	if strings.TrimSpace(strings.ReplaceAll(got.Stderr, history.PromisorWarning, "")) != "" {
		got.Code = max(got.Code, 1)
	}
	var ids strings.Builder
	for line := range strings.Lines(got.Stdout) {
		if id, ok := strings.CutPrefix(line, "commit "); ok {
			ids.WriteString(id)
		}
	}
	if got.Code == 0 && ids.Len() > 0 {
		got = r.RunGitEnv(history.GitTimeout, ids.String(), nil, append(git, "log", "--no-walk=unsorted", "--stdin", "-1", "--author=@zone>", "--author=@leaf>", "--format=%an")...)
	}
	if got.Code != 0 {
		return "", fmt.Errorf("git can't read the wiki's history, to see whether it had users: %s", strings.TrimSpace(got.Stderr))
	}
	if ids.Len() == 0 {
		return "", nil
	}
	return history.Author(got.Stdout), nil
}

// lostPackIndex: a pack of the repository that has lost its index (a .pack
// without its .idx, whose objects git passes over, so a user's commit there
// would go unseen): a bulk add or a repack cut off between the pack's
// rename and its index's leaves one, whole (git synced it before the
// rename), and one is there for a moment while either runs. With mend (a
// start, before anything else writes: mendPackIndex) it is indexed again
// (indexPack), said in the log, and one that can't be (cut short or
// damaged: objects lost; a full disk) is an error. Without mend (a naming,
// which may run beside a running Zonewiki) it is an error, nothing written.
// Only a repack's pack before its rename (.tmp-*) that is itself cut short
// (packCut) is passed over in both: nothing can be had from it, and the
// repack took nothing away before the rename. A whole one may hold what a
// power cut took of the loose copies: passed over, the repair of the
// history would give commits up that it has. An error too
// when the packs' folder can't be read. What else lies there (an
// interrupted gc's tmp_pack_*, a stray file), which git calls garbage too,
// is no error.
func (r *repo) lostPackIndex(git []string, mend bool) error {
	got := r.RunGit(append(git, "rev-parse", "--git-path", "objects/pack")...)
	dir := strings.TrimSpace(got.Stdout)
	if got.Code != 0 || dir == "" {
		return fmt.Errorf("git can't find the wiki's objects, to see whether its history had users: %s", strings.TrimSpace(got.Stderr))
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(r.dir(), dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("the wiki's history can't be read, to see whether it had users: %v", err)
	}
	for _, e := range entries {
		base, ok := strings.CutSuffix(e.Name(), ".pack")
		if !ok || pagedisk.Exists(filepath.Join(dir, base+".idx")) {
			continue
		}
		if err := r.lonePack(git, dir, base, mend); err != nil {
			return err
		}
	}
	return nil
}

// lonePack: lostPackIndex of one pack without its index, base.pack in the
// packs' folder dir.
func (r *repo) lonePack(git []string, dir, base string, mend bool) error {
	pack := filepath.Join(dir, base+".pack")
	cut, err := r.packCut(git, pack)
	switch {
	case err != nil:
		return fmt.Errorf("the wiki's git repository has a pack without its index (%s), and whether it is whole can't be told (%v): "+
			"mend that and start again", pack, err)
	case cut && strings.HasPrefix(base, ".tmp-"):
		if mend {
			oplog.Logf("the wiki's git repository has a pack (%s) that is cut short: a repack stopped before it took "+
				"anything away left it, so the start goes on without it", pack)
		}
		return nil
	case !mend:
		return fmt.Errorf("the wiki's git repository has a pack without its index (%s), which git can't read, "+
			"so its history can't say whether it had users: try again (a bulk add may be writing it), "+
			"start Zonewiki, whose start indexes it again, or restore the repository from a backup", pack)
	case cut:
		return fmt.Errorf("the wiki's git repository has a pack without its index (%s), which is cut short or damaged: "+
			"its objects are lost; restore the repository from a backup", pack)
	}
	oplog.Logf("the wiki's git repository has a pack without its index (%s), as a bulk add or a repack cut off leaves one: git indexes it again", pack)
	if err := r.indexPack(git, dir, base); err != nil {
		return fmt.Errorf("the wiki's git repository has a pack without its index (%s), which is whole, but git couldn't index it again (%v): "+
			"mend that and start again", pack, err)
	}
	return nil
}

// indexPack: the index of the pack base.pack in the packs' folder dir,
// made from the pack alone: beside the repository's objects git compares
// each with its loose copy, and stops at one a power cut left empty, which
// the pack makes up for. So git is told its objects are in dir, where it
// finds none. The index gets its name once it is whole, as one cut short
// under it would be taken for the pack's; until then it has one without
// .idx, which neither git nor the repair of a history (MendHistory) reads
// as an index, and which is written over by the next start or goes with
// git's own temp files.
func (r *repo) indexPack(git []string, dir, base string) error {
	temp := filepath.Join(dir, "tmp_idx_zonewiki")
	got := r.RunGitEnv(history.PackTimeout, "", []string{"GIT_OBJECT_DIRECTORY=" + dir},
		append(git, "index-pack", "--no-rev-index", "-o", temp, filepath.Join(dir, base+".pack"))...)
	if got.Code != 0 {
		return errors.New(cmp.Or(strings.TrimSpace(got.Stderr), fmt.Sprintf("git ended with code %d", got.Code)))
	}
	return os.Rename(temp, filepath.Join(dir, base+".idx"))
}

// packCut: whether the pack's own bytes prove it cut short or damaged: it
// doesn't end in the checksum of what is before it, SHA-1's or SHA-256's as
// the repository's object format says, or is too short to have one. An
// error where that can't be told.
func (r *repo) packCut(git []string, pack string) (bool, error) {
	format := r.RunGit(append(git, "rev-parse", "--show-object-format")...)
	sum, ok := map[string]hash.Hash{"sha1": sha1.New(), "sha256": sha256.New()}[strings.TrimSpace(format.Stdout)]
	if format.Code != 0 || !ok {
		return false, fmt.Errorf("git doesn't say which checksum its packs have: %s", strings.TrimSpace(format.Stdout+format.Stderr))
	}
	f, err := os.Open(pack)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }() // read only
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false, errors.Join(err, fmt.Errorf("%s is no file", pack))
	}
	if info.Size() < int64(sum.Size()) {
		return true, nil
	}
	end := make([]byte, sum.Size())
	if _, err := io.CopyN(sum, f, info.Size()-int64(len(end))); err != nil {
		return false, err
	}
	if _, err := io.ReadFull(f, end); err != nil {
		return false, err
	}
	return !bytes.Equal(end, sum.Sum(nil)), nil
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
