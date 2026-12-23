// Version history in git: setting the wiki's repository up, .zone/ kept
// out of git (ExcludeState, UntrackState), commits, diffs (a page's log
// across renames is changes.go's), the git side (gitSide).

package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// GitResult: how a git call ended (gitrepo.Result; Code 124: timed out).
type GitResult = gitrepo.Result

// WikiRepo: the wiki as a git repository (the repository "").
func (st *Store) WikiRepo() gitrepo.Repo { return st.repoOf("").gitRepo() }

// gitRepo: the repository as git runs in it, at its folder.
// It syncs what git writes where ZONE_SYNC is on (gitrepo.Repo.Sync).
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

// RunGit runs git in the wiki (the repository ""). A git that can't
// start or times out counts as failed, like a git that exits non-zero.
func (st *Store) RunGit(args ...string) GitResult { return st.repoOf("").RunGit(args...) }

// RunGitFor: RunGit with its own time limit in place of GitTimeout.
func (st *Store) RunGitFor(timeout time.Duration, args ...string) GitResult {
	return st.repoOf("").RunGitFor(timeout, args...)
}

// RunGitIn: RunGitFor with input on git's standard input ("": none).
func (st *Store) RunGitIn(timeout time.Duration, input string, args ...string) GitResult {
	return st.repoOf("").RunGitIn(timeout, input, args...)
}

// RunGitEnv: RunGitIn with more of git's environment (GIT_INDEX_FILE=…).
func (st *Store) RunGitEnv(timeout time.Duration, input string, env []string, args ...string) GitResult {
	return st.repoOf("").RunGitEnv(timeout, input, env, args...)
}

// RunGitPaths: the repository ""'s (repo.RunGitPaths).
func (st *Store) RunGitPaths(paths []string, args ...string) GitResult {
	return st.repoOf("").RunGitPaths(paths, args...)
}

// RunGitShares: the repository ""'s (repo.RunGitShares).
func (st *Store) RunGitShares(paths []string, args ...string) GitResult {
	return st.repoOf("").RunGitShares(paths, args...)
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
func (st *Store) WikiRel(path string) (string, bool) {
	rel, err := filepath.Rel(st.Cfg.Data, path)
	return filepath.ToSlash(rel), err == nil
}

// GitSetup makes each of the wiki's repositories (allRepos; one, its
// folder, for a wiki kept whole) a repository (its files as the first
// commit), or gives an existing one a committer, then points origin at
// the git-remote setting; a store the scan found makes none
// (unopenableInPlace). It says in the log which it did: made the
// repository, found one, or found no git to keep a history with. The
// error, the first repository's: its folder is inside another repository
// that doesn't ignore it (outerRepo), or its .git is there but can't be
// read (history.HasGitDir), so Zonewiki doesn't start.
func (st *Store) GitSetup() error {
	if !st.Cfg.Caps.History {
		oplog.Logf("git isn't installed (not on PATH): the wiki keeps no history, so no versions or undo")
		return nil
	}
	rs, err := st.allRepos()
	if err != nil {
		return err
	}
	kept := true
	for _, r := range rs {
		ok, err := r.gitSetup()
		if err != nil {
			return err
		}
		kept = kept && ok
	}
	if kept { // a failed git init: no repository to point
		st.pointRemote()
	}
	return nil
}

// gitSetup: GitSetup of the one repository: made at its folder (its
// files as the first commit), or found there, its stale index lock
// removed and a committer given where it has none; false where its git
// init failed or the new repository's attributes couldn't be written (both
// logged), so it keeps no history, or where it is none and
// none is made in place (unopenableInPlace): left as it is, a store
// that can't be opened.
func (r *repo) gitSetup() (bool, error) {
	dir := r.dir()
	there, err := history.HasGitDir(dir)
	if err != nil {
		return false, err
	}
	if there {
		r.foundSetUp()
		return true, nil
	}
	if why := r.st.unopenableInPlace(r.key, dir); why != nil {
		return false, nil
	}
	if err := r.folderError(); err != nil {
		return false, err
	}
	if made, err := r.initHere(dir); !made || err != nil {
		return false, err
	}
	r.noteSetUp()
	r.setCommitter()
	if r.key == "" { // before the first add: .zone/ holds the session key
		history.ExcludeState(dir)
	}
	gitignore := filepath.Join(dir, place.StoreIgnoreFile) // the store keeps it: place.StoreKeeps
	if _, err := os.Stat(gitignore); err != nil {
		if err := os.WriteFile(gitignore, nil, 0o666); err != nil {
			oplog.Logf("could not create %s: %v", gitignore, err)
		}
	}
	made := true
	for _, args := range [][]string{{"add", "."}, {"commit", "--allow-empty", "--author", commitAuthor(""), "-m", commitwords.InitialImport.Say()}} {
		if res := r.RunGit(args...); res.Code != 0 {
			oplog.Logf("git %s failed: %s", args[0], strings.TrimSpace(res.Stderr))
			made = false
		}
	}
	if made {
		oplog.Logf("made %s a git repository: the wiki's history starts here, with its files as they are", dir)
	}
	return true, nil
}

// initHere: the repository made in dir (git init), its files kept as they
// are stored; false where either failed (logged; gitSetup), and no .git of
// its making is left. A repository git init found there, made by another
// since gitSetup looked, is never taken away: an error, which stops the start.
func (r *repo) initHere(dir string) (bool, error) {
	res := r.RunGitEnv(history.GitTimeout, "", []string{"LC_ALL=C"}, "init") // its words are read below
	if res.Code != 0 {
		oplog.Logf("git init failed, so there is no history: %s", strings.TrimSpace(res.Stderr))
		return false, nil
	}
	if err := history.KeepFilesAsStored(dir, r.st.Cfg.Sync); err != nil {
		if !strings.HasPrefix(res.Stdout, "Initialized empty") { // git's own words: LC_ALL=C
			return false, fmt.Errorf("the repository in %s, made as Zonewiki started, couldn't be set up: %w", dir, err)
		}
		return false, dropNewRepository(dir, err)
	}
	return true, nil
}

// dropNewRepository: the .git this start just made in dir, with nothing in
// it yet, taken away, since its attributes couldn't be written (why): the
// next start begins again, where it would have gone on from a repository
// that stores files as a .gitattributes says. An error, which stops the
// start, where it can't be.
func dropNewRepository(dir string, why error) error {
	oplog.Logf("the attributes of the new repository in %s couldn't be written, so there is no history: %v", dir, why)
	git := filepath.Join(dir, ".git")
	if err := os.RemoveAll(git); err != nil {
		return fmt.Errorf("the new repository %s couldn't be set up (%v) nor taken away: remove it, then start again: %w", git, why, err)
	}
	return nil
}

// foundSetUp: the repository found in its folder set up to keep the
// wiki's history on (GitSetup at the start, a later scan where a store
// became openable: scanStores): said in the log, noted (noteSetUp), its
// stale index lock removed, and Zonewiki's committer given where it has
// none (a name the host's config gives counts as one: the committer's
// then; each commit names its author itself, commitAuthor). No hooks: git runs with
// none (RunGit).
func (r *repo) foundSetUp() {
	oplog.Logf("found a git repository in %s: the wiki's history goes on from it", r.dir())
	r.noteSetUp()
	// A rescan removes a lock by the start's rule (older than a minute): no
	// git of Zonewiki's runs longer (GitTimeout), and it wrote nothing here yet.
	r.removeStaleIndexLock()
	if strings.TrimSpace(r.RunGit("config", "user.name").Stdout) == "" {
		r.setCommitter()
	}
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
			"repository is made at the root over the spaces' own. If the wiki was formatted, write %d into %s; else "+
			"move %s out of the wiki's folder", at, data, FormatFileName, ReposFormat, ReposFormat, FormatFileName, at)
	}
	return nil
}

// unopenableInPlace: why GitSetup makes no repository in the store
// key's folder dir, which has none; nil where it makes one (git init,
// its files as the first commit): in a wiki kept whole, and in a test's
// split wiki (SplitStores, or its table set by hand), whose stores'
// folders the test made. Never in a store of a folder taken in a store
// per space (TakeFolder's SpaceStores, repos.found; F3): there the key
// can't be opened from now on (lost), for the why the scan gave where it
// found it so, else as a scan would find it (noRepositoryHere),
// even where its .git went after the scan saw it, so its history isn't
// read as empty nor a write left uncommitted, by pages opened before
// either (servedWay). Files a stop left there are never committed, and so
// never served.
func (st *Store) unopenableInPlace(key storage.StoreKey, dir string) error {
	st.repos.Lock()
	made, why := st.repos.layout != place.SpaceStores || !st.repos.found, st.repos.unopenable[key]
	st.repos.Unlock()
	if made || why != nil {
		return why
	}
	return st.lost(key, noRepositoryHere(key, dir))
}

// noteSetUp: the repository's folder has its repository now (GitSetup
// found or made it), which isSetUp reads.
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
// its first start (a command), or one whose git init failed, has no
// history to read. A repository gone from under the running server is no
// proof of none: false, and its history's reads fail (H2). A key not
// among the wiki's stores has none. An error where .git can't be looked
// at, where the table of stores refuses (tableErr), and for a store that
// can't be opened (noRepositoryIn). The one
// rule for a live repository: a store's history (its Log),
// the tasks' mark and zonewiki export ask it (repo.noRepositoryIn).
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

// removeStaleIndexLock removes the .git/index.lock a git stopped while it
// wrote the index left (Zonewiki, its container or machine ended), which
// fails every commit after it ("index.lock: File exists"), if it is older
// than a minute; a younger one may be a person's git, and is left. GitSetup
// asks it of each repository before the start's first git write there.
func (r *repo) removeStaleIndexLock() {
	lock := filepath.Join(r.dir(), ".git", "index.lock")
	info, err := os.Stat(lock)
	if err != nil {
		return
	}
	age := time.Since(info.ModTime()).Round(time.Second)
	if age <= time.Minute {
		oplog.Logf("left %s, %v old: a git may be running in the wiki's folder; if none is, remove it, or commits fail", lock, age)
	} else if err := os.Remove(lock); err != nil {
		oplog.Logf("could not remove %s, %v old, which a stopped git left (%v): commits fail until it is removed", lock, age, err)
	} else {
		oplog.Logf("removed %s, %v old, which a stopped git left", lock, age)
	}
}

// WikiFolderError: why Zonewiki doesn't use the wiki's folder (outerRepo,
// or a .git that is no repository), nil if it does: the first of its
// repositories' folders (allRepos) it doesn't use, past the stores that
// can't be opened (unopenableErr), in which nothing is made. The start asks it
// first, before anything is written there, so a folder refused is left as
// it was; GitSetup asks it again of a repository before it makes it.
func (st *Store) WikiFolderError() error {
	if !st.Cfg.Caps.History {
		return nil
	}
	rs, err := st.allRepos()
	if err != nil {
		return err
	}
	for _, r := range rs {
		if st.unopenableErr(r.key) != nil {
			continue // P7 a: that store fails, the start goes on; GitSetup makes no repository there
		}
		if err := r.folderError(); err != nil {
			return err
		}
	}
	return nil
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
		return fmt.Errorf("the wiki's %s is there but git takes it for no repository (%s): restore the repository, "+
			"or remove it to start a new history", git, strings.TrimSpace(res.Stderr))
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
// (gitrepo.Repo), which skips that check; so the start (WikiFolderError)
// and every command that runs git on the wiki's folder (export, import)
// make it first, before any git runs. Under sudo Zonewiki runs as root,
// and git's allowance for it (SUDO_UID) isn't made: files root wrote there
// would lock the owner out. A file that can't be read is left to the
// checks after it. The repository ""'s folder; the start asks each
// repository's (folderError).
func (st *Store) OwnerError() error { return st.repoOf("").ownerError() }

// ownerError: OwnerError of the repository's folder.
func (r *repo) ownerError() error { return FolderOwnerError(r.dir()) }

// FolderOwnerError: OwnerError of the folder data, no Store asked: the
// folder, its .git, and the repository a .git file names. The format
// (go/format.go) asks it of a stopped wiki's folder; a path that can't be
// read is left, as for the start, to the checks after it, which the
// format makes fail closed.
func FolderOwnerError(data string) error {
	git := filepath.Join(data, ".git")
	paths := []string{data, git}
	if b, err := os.ReadFile(git); err == nil { // a .git file, not a folder
		if dir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:"); ok {
			if dir = strings.TrimSpace(dir); !filepath.IsAbs(dir) {
				dir = filepath.Join(data, dir)
			}
			paths = append(paths, dir)
		}
	}
	for _, path := range paths {
		if uid, ok := fileOwner(path); ok && uid != os.Geteuid() {
			return fmt.Errorf("%s belongs to another user (uid %d) than the one Zonewiki runs as (uid %d), "+
				"and git keeps no history in a folder of another user's: run Zonewiki as that user, "+
				"or give the folder to this one (chown -R), then start Zonewiki again "+
				"(under sudo it runs as root, uid 0, even on your own folder: run it without sudo)", path, uid, os.Geteuid())
		}
	}
	return nil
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

// pointRemote points the history at git-remote (the settings file), with
// git, through the git side's storage.Remote: at start, and when the
// setting changes. A failure is logged; the wiki goes on. A store that
// keeps no remote (Caps.Remote, openStore's) says once at each that the
// setting is ignored, and starts.
func (st *Store) pointRemote() {
	remote := st.Current.Load().GitRemote
	if remote == "" {
		return
	}
	r, ok := storage.RemoteOf(st.Side())
	if !ok || !st.Cfg.Caps.Remote {
		if !st.Cfg.Caps.Remote && openStore != nil {
			oplog.Logf("this wiki's store keeps no remote: git-remote is ignored")
		}
		return
	}
	if err := r.Point(context.Background(), remote); err != nil {
		oplog.Logf("could not point origin at git-remote: %v", err)
	}
}

// gitSide: the store's git side, with the optional pieces storage asks
// of a store by type (Point, Upkeep's): reached through Side, asked of it
// as of any store, never by a type assertion.
type gitSide struct{ st *Store }

// Point: storage.Remote's, the git side's: origin points at url (added,
// or its url set); git's words where it couldn't. The repository ""'s
// alone: a wiki kept in a repository per space points none, said in the
// log.
func (g gitSide) Point(_ context.Context, url string) error {
	if rs, err := g.st.allRepos(); err != nil {
		return err
	} else if len(rs) != 1 || rs[0].key != "" {
		oplog.Logf("this wiki keeps a repository per space: git-remote is ignored")
		return nil
	}
	args := []string{"remote", "add", "origin", url}
	if g.st.RunGit("remote", "get-url", "origin").Code == 0 {
		args[1] = "set-url"
	}
	if r := g.st.RunGit(args...); r.Code != 0 {
		return errors.New(strings.TrimSpace(r.Stderr))
	}
	return nil
}

// SetCommitter: Zonewiki commits as "Zonewiki <zonewiki@localhost>", in
// each of the wiki's repositories (allRepos).
func (st *Store) SetCommitter() {
	rs, _ := st.allRepos() // none where the table refuses: nothing written then
	for _, r := range rs {
		r.setCommitter()
	}
}

// setCommitter: SetCommitter of the one repository.
func (r *repo) setCommitter() {
	for _, kv := range [][2]string{{"user.email", history.OwnEmail}, {"user.name", AppName}} {
		if res := r.RunGit("config", kv[0], kv[1]); res.Code != 0 {
			oplog.Logf("git config %s failed: %s", kv[0], strings.TrimSpace(res.Stderr))
		}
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

// GitCommit: Land of paths (in the wiki) by user (the author; "":
// Zonewiki itself), the sha left out.
func (st *Store) GitCommit(user, message string, paths ...string) error {
	_, err := st.Land(Landing{User: user, Message: message, Paths: paths})
	return err
}

// Commit: a commit git made, as the hook Committed hears of it: by User
// (as asked: Visitor for a public wiki's visitor), its Sha as git named
// it in the store, the repository, it was made in (Sha.Store; "" the one
// of a wiki kept whole), its ID "" when its answer didn't say; its
// Changed paths, the wiki's rels; and Tells: who its pages name anew is
// told; with Tells, Parent: HEAD before it in the same store, its ID ""
// when there was none (the first commit).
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
// loose objects an earlier run left packed when they are many: a few
// loose objects are no reason to pack at every start. A repository whose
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

// LooseObjects: how many loose objects the wiki's repository ("") has.
func (st *Store) LooseObjects() int { return st.repoOf("").looseObjects() }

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

// PackNow: packNow of the wiki's repository (""), whose pack the caller
// marked running.
func (st *Store) PackNow(atLeast int) { st.repoOf("").packNow(atLeast) }

// packNow packs the repository (packSoon; PackAtStart: only with atLeast
// loose objects, after the start's prune), and marks its pack done. The
// pack is made beside whatever commits; the loose objects it made
// superfluous are removed while no commit runs (CommitMu, the wiki's
// one: a commit in any repository waits): removing them takes their
// folders along, and a git add that is writing into one just then fails.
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
	if atLeast > 0 && r.looseObjects() < atLeast {
		if !repo.HasGraph() { // a wiki from before Zonewiki wrote it
			history.WriteGraph(repo)
		}
		return
	}
	res := repo.Pack(context.Background(), history.PackTimeout)
	if res.Code == 0 {
		r.st.CommitMu.Lock()
		res = repo.Prune(context.Background(), history.GitTimeout)
		r.st.CommitMu.Unlock()
	}
	if res.Code == 0 && repo.TimeToJoin() {
		res = r.st.JoinPacks(repo)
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
// step, or a commit-graph not written anew, ends the pass (the
// repositories after it are pruned at the next start, with the rest
// again: a prune is idempotent) and leaves the mark as it was; a stop
// mid-pass leaves it so too. The repository stays whole at every step
// (git writes a new pack whole before it removes an old one).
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
			return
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
// .git (nothing to prune: its git init failed); false where its .git
// can't be looked at, or a step failed (logged).
func (r *repo) prune(now time.Time) bool {
	if has, err := history.HasGitDir(r.dir()); err != nil || !has {
		return err == nil
	}
	r.st.CommitMu.Lock()
	defer r.st.CommitMu.Unlock()
	p, res := r.gitRepo().PruneUnreachable(context.Background(), history.PruneTimeout, now)
	if res.Code != 0 {
		oplog.Logf("git: what no commit reaches isn't pruned (nothing was removed; the next start tries again): %s",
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
// history makes it.
func (st *Store) JoinPacks(repo gitrepo.Repo) gitrepo.Result {
	old, r := repo.Join(context.Background(), history.JoinTimeout, &st.CommitMu)
	if r.Code != 0 || len(old) == 0 {
		return r
	}
	st.CommitMu.Lock()
	defer st.CommitMu.Unlock()
	repo.Drop(old)
	return repo.Prune(context.Background(), history.GitTimeout)
}

// UntrackState: what git tracks in .zone/ despite the exclude (a wiki
// begun on an early build, or a git add -f by hand) is untracked, the files
// left on disk as they are, and taken out of the last commit in a commit
// of its own by Zonewiki (commitUntrack); the log says how many earlier
// commits hold them. A commit git refuses (a hook) leaves it all as it
// was, said in the log, and the next start tries again. An ordinary start
// asks git one ls-files.
func (st *Store) UntrackState() {
	if !st.Cfg.Caps.History || !pagefiles.IsDir(filepath.Join(st.Cfg.Data, ".git")) {
		return
	}
	dir := people.StateDirName + "/"
	tracked := st.RunGit("ls-files", "-z", "--", dir)
	if tracked.Code != 0 || tracked.Stdout == "" {
		return
	}
	files := strings.Count(tracked.Stdout, "\x00")
	st.CommitMu.Lock()
	defer st.CommitMu.Unlock()
	earlier := "0"
	if st.RunGit("rev-parse", "-q", "--verify", "HEAD").Code == 0 { // else an unborn HEAD: only staged
		earlier = strings.TrimSpace(st.RunGit("rev-list", "--count", "HEAD", "--", dir).Stdout)
		if err := st.commitUntrack(dir); err != nil {
			oplog.Logf("git keeps %d of Zonewiki's own files in %s and won't take them out (%v): "+
				"they stay in git, and the next start tries again", files, dir, err)
			return
		}
	}
	if r := st.RunGit("rm", "--cached", "-r", "-q", "-f", "--ignore-unmatch", "--", dir); r.Code != 0 {
		oplog.Logf("git keeps %d of Zonewiki's own files in %s, and git rm --cached failed: %s", files, dir, strings.TrimSpace(r.Stderr))
		return
	}
	oplog.Logf("git kept %d of Zonewiki's own files in %s (the settings file holds password hashes): they are out of git now (%q) and stay on disk as they were; "+
		"%s earlier commits still hold them: to take them out of the history too, rewrite it (git filter-repo --invert-paths --path %s)",
		files, dir, history.UntrackMessage, earlier, dir)
}

// commitUntrack: the last commit's files in dir taken out, in a commit by
// Zonewiki made from an index of its own (GIT_INDEX_FILE), so nothing else
// staged goes in; none when the last commit holds none. Called with
// CommitMu held.
func (st *Store) commitUntrack(dir string) error {
	r := st.RunGit("ls-tree", "-r", "-z", "--name-only", "HEAD", "--", dir)
	if r.Code != 0 || r.Stdout == "" {
		return history.GitError("ls-tree", r) // nil: none to take out
	}
	// A start killed while git wrote it (a long hook) left the index and its
	// lock, which no other git command reads: neither stops this one.
	index := filepath.Join(st.Cfg.Data, ".git", "zonewiki-untrack-index")
	_ = os.Remove(index + ".lock")
	defer os.Remove(index)
	env := []string{"GIT_INDEX_FILE=" + index}
	for _, args := range [][]string{{"read-tree", "HEAD"}, {"rm", "--cached", "-r", "-q", "--", dir}, {"commit", "-q", "--author", commitAuthor(""), "-m", history.UntrackMessage}} {
		if r := st.RunGitEnv(history.GitTimeout, "", env, args...); r.Code != 0 {
			return history.GitError(args[0], r)
		}
	}
	return nil
}

// usersInHistory: a user who made a commit in the wiki's history (Zonewiki
// commits as "name <name@zone>" for a user: GitCommit; from 2026-10-27 to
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
// deleted) starts. No commit at all (a first start whose "Initial import"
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
// start, before anything else writes: mendPackIndex) git indexes it again
// (index-pack), said in the log, and one git can't index (cut short or
// damaged: objects lost) is an error. Without mend (a naming, which may run
// beside a running Zonewiki) it is an error, nothing written. An error too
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
		if !ok || pagefiles.Exists(filepath.Join(dir, base+".idx")) {
			continue
		}
		pack := filepath.Join(dir, e.Name())
		if !mend {
			return fmt.Errorf("the wiki's git repository has a pack without its index (%s), which git can't read, "+
				"so its history can't say whether it had users: try again (a bulk add may be writing it), "+
				"start Zonewiki, whose start indexes it again, or restore the repository from a backup", pack)
		}
		oplog.Logf("the wiki's git repository has a pack without its index (%s), as a bulk add or a repack cut off leaves one: git indexes it again", pack)
		if idx := r.RunGitEnv(history.GitTimeout, "", nil, append(git, "index-pack", pack)...); idx.Code != 0 {
			return fmt.Errorf("the wiki's git repository has a pack without its index (%s), which git can't index again (%s): "+
				"its objects are lost; restore the repository from a backup", pack, strings.TrimSpace(idx.Stderr))
		}
	}
	return nil
}

// RelativeTime: "2 days ago".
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
// day and how long ago where it can be stat'ed.
func (st *Store) UncommittedFileOf(rel string) UncommittedFile {
	f := UncommittedFile{Filepath: rel, Title: rel}
	if fi, err := os.Stat(filepath.Join(st.Cfg.Data, rel)); err == nil {
		f.Mtime, f.Rel = fi.ModTime().Format("2006-01-02"), st.RelativeTime(fi.ModTime())
	}
	return f
}
