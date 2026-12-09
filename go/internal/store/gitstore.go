// Version history in git: setting the wiki's repository up, .zone/ kept
// out of git (ExcludeState, UntrackState), commits, diffs (a page's log
// across renames is changes.go's, grep over pages textgit.go's).

package store

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
)

// GitResult: how a git call ended (gitrepo.Result; Code 124: timed out).
type GitResult = gitrepo.Result

// WikiRepo: the wiki as a git repository.
func (st *Store) WikiRepo() gitrepo.Repo { return gitrepo.Repo{Dir: st.Cfg.Data, Env: st.ZoneEnv()} }

// ZoneEnv: with the wiki's timezone set, git writes a commit's time and
// reads "local" as that zone's (history's times, --date=format-local).
func (st *Store) ZoneEnv() []string {
	if s := st.Settings(); s != nil && s.Zone != nil {
		return []string{"TZ=" + s.Timezone}
	}
	return nil
}

// RunGit runs git in the wiki. A git that can't start or times out counts
// as failed, like a git that exits non-zero.
func (st *Store) RunGit(args ...string) GitResult { return st.RunGitFor(history.GitTimeout, args...) }

// RunGitFor: RunGit with its own time limit in place of GitTimeout.
func (st *Store) RunGitFor(timeout time.Duration, args ...string) GitResult {
	return st.RunGitIn(timeout, "", args...)
}

// RunGitIn: RunGitFor with input on git's standard input ("": none).
func (st *Store) RunGitIn(timeout time.Duration, input string, args ...string) GitResult {
	return st.RunGitEnv(timeout, input, nil, args...)
}

// RunGitEnv: RunGitIn with more of git's environment (GIT_INDEX_FILE=…).
// Not under a request's context: a write goes through to its commit
// whether or not the client waits for the answer.
func (st *Store) RunGitEnv(timeout time.Duration, input string, env []string, args ...string) GitResult {
	return st.WikiRepo().Run(context.Background(), gitrepo.Call{Timeout: timeout, Input: input, Env: env}, args...)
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
func (st *Store) RunGitPaths(paths []string, args ...string) GitResult {
	if len(paths) == 0 {
		return GitResult{}
	}
	argv, input := history.GitPathsCall(paths, args...)
	return st.RunGitIn(history.GitTimeout, input, argv...)
}

// RunGitShares: RunGit with args, "--" and the paths, as often as it
// takes for the paths to fit (for a command that reads them from nowhere
// else: status, diff, ls-files, ls-tree, log); the outputs one after the
// other, and the first failure, which ends it. No paths: git is run with
// none, as before.
func (st *Store) RunGitShares(paths []string, args ...string) GitResult {
	args = append(args[:len(args):len(args)], "--")
	var out GitResult
	for {
		n, size := 0, 0
		for ; n < len(paths) && (n == 0 || size+len(paths[n]) <= history.PathShare); n++ {
			size += len(paths[n]) + 9 // and its end and its pointer
		}
		r := st.RunGit(append(args, paths[:n]...)...)
		out.Stdout, out.Stderr, out.Code = out.Stdout+r.Stdout, out.Stderr+r.Stderr, r.Code
		if r.Code != 0 || n == len(paths) {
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

// GitSetup makes the wiki a repository (its files as the first commit), or
// gives an existing one a committer, and points origin at the git-remote setting.
// It says in the log which it did: made the repository, found one, or
// found no git to keep a history with. The error: the folder is inside
// another repository that doesn't ignore it (outerRepo), or its .git is
// there but can't be read (history.HasGitDir), so Zonewiki doesn't start.
func (st *Store) GitSetup() error {
	if !st.Cfg.GitEnabled {
		oplog.Logf("git isn't installed (not on PATH): the wiki keeps no history, so no versions or undo")
		return nil
	}
	there, err := history.HasGitDir(st.Cfg.Data)
	if err != nil {
		return err
	}
	if !there {
		if err := st.WikiFolderError(); err != nil {
			return err
		}
		if r := st.RunGit("init"); r.Code != 0 {
			oplog.Logf("git init failed, so there is no history: %s", strings.TrimSpace(r.Stderr))
			return nil
		}
		st.SetCommitter()
		// Before the first add: .zone/ holds the session key.
		history.ExcludeState(st.Cfg.Data)
		gitignore := filepath.Join(st.Cfg.Data, ".gitignore")
		if _, err := os.Stat(gitignore); err != nil {
			if err := os.WriteFile(gitignore, nil, 0o666); err != nil {
				oplog.Logf("could not create %s: %v", gitignore, err)
			}
		}
		made := true
		for _, args := range [][]string{{"add", "."}, {"commit", "--allow-empty", "-m", commitwords.InitialImport.Say()}} {
			if r := st.RunGit(args...); r.Code != 0 {
				oplog.Logf("git %s failed: %s", args[0], strings.TrimSpace(r.Stderr))
				made = false
			}
		}
		if made {
			oplog.Logf("made %s a git repository: the wiki's history starts here, with its files as they are", st.Cfg.Data)
		}
	} else {
		oplog.Logf("found a git repository in %s: the wiki's history goes on from it", st.Cfg.Data)
		st.removeStaleIndexLock()
		if strings.TrimSpace(st.RunGit("config", "user.name").Stdout) == "" {
			st.SetCommitter()
		}
	}
	st.setGitRemote()
	return nil
}

// removeStaleIndexLock removes the .git/index.lock a git stopped while it
// wrote the index left (Zonewiki, its container or machine ended), which
// fails every commit after it ("index.lock: File exists"), if it is older
// than a minute; a younger one may be a person's git, and is left. GitSetup
// asks it before the start's first git write.
func (st *Store) removeStaleIndexLock() {
	lock := filepath.Join(st.Cfg.Data, ".git", "index.lock")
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
// or a .git that is no repository), nil if it does. The start asks it
// first, before anything is written there, so a folder refused is left as
// it was; GitSetup asks it again before it makes the repository.
func (st *Store) WikiFolderError() error {
	if !st.Cfg.GitEnabled {
		return nil
	}
	if there, err := history.HasGitDir(st.Cfg.Data); err != nil {
		return err // one git would pass over
	} else if !there {
		return st.outerRepo()
	}
	// The wiki's repository already, wherever it lies, if git takes it for
	// one: an empty .git (an unmounted mount point) or a half-written one
	// it doesn't, and GitSetup's git calls, which don't name the
	// repository, would find one above the folder and write in it. Named
	// (--git-dir), git reads it whoever owns it, as usersInHistory does.
	data, err := filepath.Abs(st.Cfg.Data)
	if err != nil {
		return err
	}
	git := filepath.Join(data, ".git")
	r := st.RunGit("-c", "safe.directory="+data, "--git-dir="+git, "rev-parse", "--git-dir", "--is-bare-repository")
	if r.Code != 0 {
		return fmt.Errorf("the wiki's %s is there but git takes it for no repository (%s): restore the repository, "+
			"or remove it to start a new history", git, strings.TrimSpace(r.Stderr))
	}
	// A bare repository (git clone --mirror into .git) has no working tree
	// for the wiki's files: every add and commit would fail.
	if strings.HasSuffix(strings.TrimSpace(r.Stdout), "\ntrue") {
		return fmt.Errorf("the wiki's %s is a bare repository (core.bare is true), which has no working tree for the wiki's files: "+
			"clone it without --mirror or --bare, then start Zonewiki again", git)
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
// repository already is the wiki's, wherever it lies (GitSetup).
func (st *Store) outerRepo() error {
	r := st.RunGit("rev-parse", "--show-toplevel")
	top := strings.TrimSpace(r.Stdout)
	if r.Code != 0 || top == "" {
		return nil // in no repository, or in one git won't read (another owner's): as before
	}
	if real, err := filepath.EvalSymlinks(top); err == nil {
		top = real
	}
	rel, err := filepath.Rel(top, st.Cfg.Data)
	if err != nil || rel == "." {
		return nil
	}
	// check-ignore takes no literal pathspecs (Zonewiki's default for git), so
	// the folder's name is one with its glob characters escaped.
	spec := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(filepath.ToSlash(rel)) + "/"
	ignored := gitrepo.Repo{Dir: top}.Run(context.Background(),
		gitrepo.Call{Timeout: history.GitTimeout, Env: []string{"GIT_LITERAL_PATHSPECS=0"}}, "check-ignore", "-q", "--", spec)
	if ignored.Code == 0 {
		return nil
	}
	return fmt.Errorf("%s is inside the git repository %s, which doesn't ignore it. "+
		"Zonewiki keeps the wiki's history in a repository of its own, which would hide the wiki's files from that one. "+
		"Use a folder outside it, or add the folder to that repository's .gitignore (%s/), then start Zonewiki again.",
		st.Cfg.Data, top, filepath.ToSlash(rel))
}

// setGitRemote points origin at git-remote (the settings file): at start, and when the setting changes.
func (st *Store) setGitRemote() {
	remote := st.Current.Load().GitRemote
	if remote == "" || !st.Cfg.GitEnabled {
		return
	}
	args := []string{"remote", "add", "origin", remote}
	if st.RunGit("remote", "get-url", "origin").Code == 0 {
		args[1] = "set-url"
	}
	if r := st.RunGit(args...); r.Code != 0 {
		oplog.Logf("could not point origin at git-remote: %s", strings.TrimSpace(r.Stderr))
	}
}

// SetCommitter: Zonewiki commits as "Zonewiki <zonewiki@localhost>".
func (st *Store) SetCommitter() {
	for _, kv := range [][2]string{{"user.email", "zonewiki@localhost"}, {"user.name", "Zonewiki"}} {
		if r := st.RunGit("config", kv[0], kv[1]); r.Code != 0 {
			oplog.Logf("git config %s failed: %s", kv[0], strings.TrimSpace(r.Stderr))
		}
	}
}

// CommitAuthor: who a commit is by, as the history shows it, with users: a
// user's name, or whoever committed by hand; "" for Zonewiki's own (and
// for "Zone", its name before 2026-11-23, in an older wiki's history), and
// without users, so a wiki without them shows no names.
func (st *Store) CommitAuthor(name string) string {
	if st.Settings().Users == nil || name == AppName || name == "Zone" {
		return ""
	}
	return name
}

// GitCommit stages paths (in the wiki) and commits them, and only them,
// together, by user (the author; "": Zonewiki itself, or a wiki without users).
// The committer is always Zonewiki. One at a time (CommitMu): another's add
// between this add and its commit would go into this commit, in this
// user's name. Only these paths go in (git commit -- paths): whatever else
// is staged (a git add by hand on the host) stays staged, out of this
// commit. A path that is neither on disk nor in git (the old name of a
// page never committed) has nothing to commit; nothing to commit at all
// (the files are as committed) is no error. A failure (a stale
// index.lock, a hook that refuses) is logged and returned: the files stay
// as written, in the Uncommitted list, and their drafts keep their
// authors, so a later commit still names them.
func (st *Store) GitCommit(user, message string, paths ...string) error {
	_, err := st.commitPaths(user, message, true, paths...)
	return err
}

// GitCommitSha: GitCommit, and the commit it made, as git named it when it
// made it ("" for none): not HEAD as it is by the time it is asked, which
// another's commit may have moved on.
func (st *Store) GitCommitSha(user, message string, paths ...string) (string, error) {
	return st.commitPaths(user, message, true, paths...)
}

// GitCommitQuiet: GitCommit for a write that tells nobody of the names its
// pages hold (mentions.go): an import brings text written elsewhere.
func (st *Store) GitCommitQuiet(user, message string, paths ...string) error {
	_, err := st.commitPaths(user, message, false, paths...)
	return err
}

// commitPaths: GitCommit, and the commit it made (GitCommitSha); tells:
// who the commit's pages name anew is told (Committed). A commit that
// fails leaves what it was to commit user's drafts (keepDrafts).
func (st *Store) commitPaths(user, message string, tells bool, paths ...string) (sha string, err error) {
	if !st.Cfg.GitEnabled {
		// No history: a write still counts as one (usage.go), by its paths.
		var rels []string
		for _, p := range paths {
			if rel, ok := st.WikiRel(p); ok {
				rels = append(rels, rel)
			}
		}
		st.usageCommit(message, rels)
		return "", nil
	}
	defer st.keepDrafts(user, paths, &err)
	st.CommitMu.Lock()
	defer st.CommitMu.Unlock()
	rels, candidates, err := st.commitCandidates(message, paths)
	if err != nil {
		return "", err
	}
	if len(candidates) == 0 {
		st.ForgetDrafts(rels...)
		return "", nil
	}
	changed, err := st.stageCandidates(message, candidates)
	if err != nil {
		return "", err
	}
	if len(changed) == 0 {
		st.ForgetDrafts(rels...)
		return "", nil
	}
	return st.commitChanged(user, message, tells, rels, changed)
}

// commitCandidates: the paths relative to the wiki (rels), and those of
// them a commit may take (candidates): those on disk, and those gone that
// git has (a deletion), less what .gitignore leaves out. An error, logged,
// for a path outside the wiki, before git is asked anything, or when git
// check-ignore fails. Called with CommitMu held.
func (st *Store) commitCandidates(message string, paths []string) (rels, candidates []string, err error) {
	var missing []string
	for _, p := range paths {
		rel, ok := st.WikiRel(p)
		if !ok || rel == ".." || strings.HasPrefix(rel, "../") {
			err := fmt.Errorf("commit %q: %s is outside the wiki", message, p)
			oplog.Logf("%v", err)
			return nil, nil, err
		}
		rels = append(rels, rel)
		if pagefiles.Exists(p) {
			candidates = append(candidates, rel)
		} else {
			missing = append(missing, rel)
		}
	}
	if len(missing) > 0 {
		// A deletion: only of what git has (a file, or a folder's files).
		r := st.RunGitShares(missing, "--literal-pathspecs", "ls-files", "-z")
		tracked := map[string]bool{} // its files and their folders
		for _, f := range strings.Split(r.Stdout, "\x00") {
			for ; f != "" && f != "." && !tracked[f]; f = path.Dir(f) {
				tracked[f] = true
			}
		}
		for _, rel := range missing {
			if tracked[rel] {
				candidates = append(candidates, rel)
			}
		}
	}
	if len(candidates) > 0 {
		// What .gitignore leaves out (and git doesn't track) stays out: git
		// add would refuse it (exit 1, 0 when some are).
		// check-ignore takes names, not pathspecs, and refuses the literal
		// kind (package gitrepo's environment).
		r := st.RunGitEnv(history.GitTimeout, strings.Join(candidates, "\x00")+"\x00", []string{"GIT_LITERAL_PATHSPECS=0"},
			"check-ignore", "-z", "--stdin")
		if r.Code > 1 {
			return nil, nil, history.CommitFailed(message, "check-ignore", r)
		}
		ignored := map[string]bool{}
		for _, f := range strings.Split(r.Stdout, "\x00") {
			ignored[f] = true
		}
		candidates = slices.DeleteFunc(candidates, func(rel string) bool { return ignored[rel] })
	}
	return rels, candidates, nil
}

// stageCandidates stages the candidates (git add) and says which of them
// changed: the commit's paths, none when the files are as committed. An
// error, logged, when git add or diff fails. Called with CommitMu held:
// another's add between this one and its commit would go into that commit.
func (st *Store) stageCandidates(message string, candidates []string) ([]string, error) {
	if r := st.RunGitPaths(candidates, "--literal-pathspecs", "add", "-A"); r.Code != 0 {
		return nil, history.CommitFailed(message, "add", r)
	}
	// What of them changed: the commit's paths.
	r := st.RunGitShares(candidates, "--literal-pathspecs", "diff", "--cached", "--no-renames", "--name-only", "-z")
	if r.Code != 0 {
		return nil, history.CommitFailed(message, "diff", r)
	}
	var changed []string
	for _, f := range strings.Split(r.Stdout, "\x00") {
		if f != "" {
			changed = append(changed, f)
		}
	}
	return changed, nil
}

// Commit: a commit git made, as the hook Committed hears of it: by User
// (as asked: Visitor for a public wiki's visitor), its Sha as git named
// it ("" when its answer didn't say), its Changed paths, and Tells: who its
// pages name anew is told; with Tells, Parent: HEAD before it, "" when
// there was none (the first commit).
type Commit struct {
	User, Sha, Parent string
	Changed           []string
	Tells             bool
}

// commitChanged commits the staged paths changed, by user, and after the
// commit forgets the drafts of rels, counts the commit (usageCommit,
// packSoon) and hands it to the hook Committed (with tells, and HEAD
// before it as its parent); the commit, as git commit says it made it (an
// abbreviation of its sha). An error, logged, when git commit fails: then
// nothing after it is done. A tells whose HEAD git can't say tells nobody.
// Called with CommitMu held: HEAD before the commit is its parent.
func (st *Store) commitChanged(user, message string, tells bool, rels, changed []string) (string, error) {
	parent := ""
	if tells {
		// Exit 1 and not a word: no HEAD yet, nothing before (a git that
		// didn't start says exit 1 too, with why in stderr).
		r := st.RunGit("rev-parse", "--verify", "-q", "HEAD")
		parent = strings.TrimSpace(r.Stdout)
		if r.Code != 0 && (r.Code != 1 || parent != "" || strings.TrimSpace(r.Stderr) != "") {
			oplog.Logf("commit %q tells nobody: git rev-parse HEAD failed: %s", message, strings.TrimSpace(r.Stderr))
			tells, parent = false, ""
		}
	}
	asked := user
	args := []string{"--literal-pathspecs", "commit", "-m", message}
	if user == Visitor {
		user = people.VisitorAuthor // a public wiki's visitor has no name
	}
	if user != "" {
		args = append(args, "--author", user+" <"+user+"@zone>")
	}
	r := st.RunGitPaths(changed, args...)
	if r.Code != 0 {
		return "", history.CommitFailed(message, "commit", r)
	}
	st.ForgetDrafts(rels...) // committed: no one's draft now
	st.usageCommit(message, changed)
	st.packSoon()
	// The commit it made ("[main 3b1b793] Update task").
	sha := ""
	if m := history.CommittedRE.FindStringSubmatch(r.Stdout); m != nil {
		sha = m[1]
	}
	st.Committed(Commit{User: asked, Sha: sha, Parent: parent, Changed: changed, Tells: tells})
	return sha, nil
}

// packSoon counts a commit and starts a pack when it is time.
func (st *Store) packSoon() {
	st.Packing.Lock()
	defer st.Packing.Unlock()
	if st.Packing.Commits++; st.Packing.Commits < history.PackEvery || st.Packing.Running {
		return
	}
	st.Packing.Commits, st.Packing.Running = 0, true
	go st.PackNow(0)
}

// PackAtStart packs what an earlier run left loose, in the background, when
// it is much: a few loose objects are no reason to pack at every start.
func (st *Store) PackAtStart() {
	if !st.Cfg.GitEnabled {
		return
	}
	st.Packing.Lock()
	defer st.Packing.Unlock()
	if !st.Packing.Running {
		st.Packing.Running = true
		go st.PackNow(history.PackLoose)
	}
}

// LooseObjects: how many loose objects the wiki's repository has (git
// count-objects: "12 objects, 48 kilobytes"); 0 when git doesn't say.
func (st *Store) LooseObjects() int {
	n, _ := strconv.Atoi(strings.Fields(st.RunGit("count-objects").Stdout + " 0")[0])
	return n
}

// PackingNow: a pack or a join runs.
func (st *Store) PackingNow() bool {
	st.Packing.Lock()
	defer st.Packing.Unlock()
	return st.Packing.Running
}

// PackNow packs the wiki's repository (packSoon; PackAtStart: only with
// atLeast loose objects). The pack is made beside whatever commits; the
// loose objects it made superfluous are removed while no commit runs
// (CommitMu): removing them takes their folders along, and a git add that
// is writing into one just then fails. When the packs have become many or
// heavy (Repo.TimeToJoin) they are made one, JoinPacks.
func (st *Store) PackNow(atLeast int) {
	defer func() {
		st.Packing.Lock()
		st.Packing.Running = false
		st.Packing.Unlock()
	}()
	repo := st.WikiRepo()
	if atLeast > 0 && st.LooseObjects() < atLeast {
		if !repo.HasGraph() { // a wiki from before Zonewiki wrote it
			history.WriteGraph(repo)
		}
		return
	}
	r := repo.Pack(context.Background(), history.PackTimeout)
	if r.Code == 0 {
		st.CommitMu.Lock()
		r = repo.Prune(context.Background(), history.GitTimeout)
		st.CommitMu.Unlock()
	}
	if r.Code == 0 && repo.TimeToJoin() {
		r = st.JoinPacks(repo)
	}
	if r.Code != 0 {
		oplog.Logf("git: packing failed (the repository stays as it is, only larger): %s", strings.TrimSpace(r.Stderr+" "+r.Stdout))
	}
	history.WriteGraph(repo)
}

// JoinPacks makes the repository's packs one. The pack is written beside
// whatever commits (Repo.Join: it reads the whole history, minutes in a
// repository of some hundred thousand commits), and no commit waits for
// it; only the packs it stands for, and what is loose and packed now, are
// removed while no commit runs, which reads no object: under CommitMu all
// of it, every save of the wiki would wait for the join, as long as the
// history makes it.
func (st *Store) JoinPacks(repo gitrepo.Repo) gitrepo.Result {
	old, r := repo.Join(context.Background(), history.JoinTimeout)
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
	if !st.Cfg.GitEnabled || !pagefiles.IsDir(filepath.Join(st.Cfg.Data, ".git")) {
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
	for _, args := range [][]string{{"read-tree", "HEAD"}, {"rm", "--cached", "-r", "-q", "--", dir}, {"commit", "-q", "-m", history.UntrackMessage}} {
		if r := st.RunGitEnv(history.GitTimeout, "", env, args...); r.Code != 0 {
			return history.GitError(args[0], r)
		}
	}
	return nil
}

// usersInHistory: a user who made a commit in the wiki's history (Zonewiki
// commits as "name <name@zone>" for a user: GitCommit), "" if none did.
// A wiki with such commits whose settings set no login lost its users (a
// clone of its git remote, which holds no settings file): MissingUsers. A
// history git can't read is an error, not one without users: else a lost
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
// error too.
func (st *Store) usersInHistory() (string, error) {
	if there, err := history.HasGitDir(st.Cfg.Data); err != nil {
		return "", fmt.Errorf("can't tell whether the wiki's history had users (its settings file %s sets no login): %v",
			people.ConfigName(), err)
	} else if !there {
		return "", nil
	}
	if !st.Cfg.GitEnabled {
		return "", fmt.Errorf("this wiki has a git history but its settings file %s sets no login, and git isn't installed (not on PATH) "+
			"to see whether the history had users. Install git, or restore %s from a backup. "+
			"To run this wiki without a login on purpose: zonewiki config set no-login yes (no-login = yes in %s).",
			people.ConfigName(), people.ConfigName(), people.ConfigName())
	}
	data, err := filepath.Abs(st.Cfg.Data)
	if err != nil {
		return "", err
	}
	// --git-dir: a .git git doesn't take for a repository (an empty mount
	// point) is an error, not a reason to read the history of one above.
	// What the repository says can't hide a user's commit: no mailmap (a
	// .mailmap, mailmap.file or mailmap.blob, applied before --author
	// matches), no replace refs (a copy without users in a commit's place),
	// and no conversion (git's --encoding=none) before --author matches its
	// ASCII: not into the output encoding the config names, nor from the
	// one a commit's header names (git commit writes i18n.commitEncoding
	// there, the bytes unconverted), each of which could be UTF-16.
	git := []string{"-c", "safe.directory=" + data, "-c", "log.mailmap=false", "-c", "i18n.logOutputEncoding=",
		"--no-replace-objects", "--git-dir=" + filepath.Join(data, ".git")}
	r := st.RunGit(append(git, "log", "-1", "--all", "--author=@zone>", "--format=%an")...)
	if r.Code != 0 {
		return "", fmt.Errorf("git can't read the wiki's history, to see whether it had users (its settings file "+
			"%s sets no login): %s", people.ConfigName(), strings.TrimSpace(r.Stderr))
	}
	if user := history.Author(r.Stdout); user != "" {
		return user, nil
	}
	return st.userInObjects(git)
}

// userInObjects: a user who made a commit no branch or other ref reaches,
// "" if none did: the commits among all the repository's objects (packed
// ones too), searched as the history read searches. Refs lost (a botched
// copy, a corrupted repository) or only partly (a tag or a stash left)
// can't hide a user's commit so; a repository without users whose commits
// no ref reaches (undo's leftovers, a detached HEAD whose branch was
// deleted) starts. No commit at all (a first start whose "Initial import"
// failed) needs no search. A failure of either git call is an error, and
// so is anything the listing says on stderr: it passes over what it can't
// read (a pack whose index is empty or corrupt, a damaged object) with a
// word there and success. Only a partial clone's warning of its promisor
// remote, which every listing of one gives, is no error.
func (st *Store) userInObjects(git []string) (string, error) {
	if err := st.lostPackIndex(git); err != nil {
		return "", err
	}
	r := st.RunGitEnv(history.GitTimeout, "", []string{"LC_ALL=C"}, // git's own words, not a translation
		append(git, "cat-file", "--batch-all-objects", "--unordered", "--batch-check=%(objecttype) %(objectname)")...)
	if strings.TrimSpace(strings.ReplaceAll(r.Stderr, history.PromisorWarning, "")) != "" {
		r.Code = max(r.Code, 1)
	}
	var ids strings.Builder
	for line := range strings.Lines(r.Stdout) {
		if id, ok := strings.CutPrefix(line, "commit "); ok {
			ids.WriteString(id)
		}
	}
	if r.Code == 0 && ids.Len() > 0 {
		r = st.RunGitEnv(history.GitTimeout, ids.String(), nil, append(git, "log", "--no-walk=unsorted", "--stdin", "-1", "--author=@zone>", "--format=%an")...)
	}
	if r.Code != 0 {
		return "", fmt.Errorf("git can't read the wiki's history, to see whether it had users (its settings file "+
			"%s sets no login): %s", people.ConfigName(), strings.TrimSpace(r.Stderr))
	}
	if ids.Len() == 0 {
		return "", nil
	}
	return history.Author(r.Stdout), nil
}

// lostPackIndex: an error when a pack of the repository has lost its index
// (a .pack without its .idx), whose objects git passes over, so a user's
// commit there would go unseen; or when the packs' folder can't be read.
// What else lies there (an interrupted gc's tmp_pack_*, a stray file),
// which git calls garbage too, is no error.
func (st *Store) lostPackIndex(git []string) error {
	r := st.RunGit(append(git, "rev-parse", "--git-path", "objects/pack")...)
	dir := strings.TrimSpace(r.Stdout)
	if r.Code != 0 || dir == "" {
		return fmt.Errorf("git can't find the wiki's objects, to see whether its history had users (its settings file "+
			"%s sets no login): %s", people.ConfigName(), strings.TrimSpace(r.Stderr))
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(st.Cfg.Data, dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("can't tell whether the wiki's history had users (its settings file %s sets no login): %v", people.ConfigName(), err)
	}
	for _, e := range entries {
		if base, ok := strings.CutSuffix(e.Name(), ".pack"); ok && !pagefiles.Exists(filepath.Join(dir, base+".idx")) {
			return fmt.Errorf("the wiki's git repository has a pack without its index (%s), which git can't read, "+
				"and its settings file %s sets no login, so its history can't say whether it had users. "+
				"Restore the repository or %s from a backup. "+
				"To run this wiki without a login on purpose: zonewiki config set no-login yes (no-login = yes in %s).",
				filepath.Join(dir, e.Name()), people.ConfigName(), people.ConfigName(), people.ConfigName())
		}
	}
	return nil
}

// MissingUsers: why Zonewiki won't start, if the settings it took set no
// login (no users, no password: their file gone, emptied, of comments or
// of other keys only) and its wiki had users, or its history can't say:
// else it would run without a login. Only no-login = yes says no login on
// purpose, as an emptied file can't; settings with a login ask no git.
func (st *Store) MissingUsers() error {
	if s := st.Settings(); s.AuthOn() || s.NoLogin {
		return nil
	}
	user, err := st.usersInHistory()
	if err != nil {
		return err
	}
	if user != "" {
		return fmt.Errorf("this wiki had users (%s made changes in its history), but its settings file %s, "+
			"which holds them, sets no users and no password: it isn't there or holds none (Zonewiki doesn't keep it in git, "+
			"so a clone of the git remote has none). "+
			"Restore %s from a backup, or add the users again (zonewiki user add NAME). "+
			"To run this wiki without a login on purpose: zonewiki config set no-login yes (no-login = yes in %s).",
			user, people.ConfigName(), people.ConfigName(), people.ConfigName())
	}
	return nil
}

// LogError: git's answer r to a log of the wiki's history (what: which,
// for Zonewiki's log) as an error: nil where git gave it, and where it
// failed for there being no history to give, a repository without a commit
// yet (rev-list finds none) or without a repository at all.
func (st *Store) LogError(r GitResult, what string) error {
	if r.Code == 0 || !pagefiles.Exists(filepath.Join(st.Cfg.Data, ".git")) {
		return nil
	}
	if any := st.RunGit("rev-list", "-n1", "--all"); any.Code == 0 && strings.TrimSpace(any.Stdout) == "" {
		return nil
	}
	return fmt.Errorf("git couldn't give the %s (exit %d): %s", what, r.Code, strings.TrimSpace(r.Stderr))
}

// RenamedTo: which file commit sha renamed to make rel (git's rename
// detection, as --follow uses it, on that one commit; "": none), and the
// lines the rename added and deleted; an error where git couldn't say.
func (st *Store) RenamedTo(sha, rel string) (added, deleted int, old string, err error) {
	r := st.ownDiff("", "diff-tree", "--no-textconv", "--no-ext-diff", "-M", "-r", "--numstat", "-z", sha)
	if r.Code != 0 {
		return 0, 0, "", fmt.Errorf("git couldn't tell what commit %s renamed (exit %d): %s", sha, r.Code, strings.TrimSpace(r.Stderr))
	}
	// -z: "added\tdeleted\tpath\0", a rename "added\tdeleted\t\0old\0new\0".
	fields := strings.Split(r.Stdout, "\x00")
	for i := 0; i < len(fields); i++ {
		cols := strings.SplitN(fields[i], "\t", 3)
		if len(cols) != 3 || cols[2] != "" || i+2 >= len(fields) {
			continue
		}
		src, dst := fields[i+1], fields[i+2]
		i += 2
		if dst == rel {
			added, _ = strconv.Atoi(cols[0])
			deleted, _ = strconv.Atoi(cols[1])
			return added, deleted, src, nil
		}
	}
	return 0, 0, "", nil
}

// GitLogAll: the wiki's commits, newest first, at most limit; since a day
// (YYYY-MM-DD, from its start; "" for all), of these paths (pathspecs: a
// file, or a folder with a "/" after it; none for all). The paths choose
// the commits and which of their files are listed; git is asked for all of
// each commit's files all the same (--full-diff), and those the paths
// leave out are kept as outside: a commit's message may name any of its
// files, so what is hidden in it must not depend on the paths. Of
// each commit only the files see takes (given the commit and the path;
// nil: all), and a commit with none
// of them is left out (but Zonewiki's own that took .zone/ out of git:
// history.OwnStateCommit), as is one keep refuses (nil: none; it is given the
// commit with the files see took); git is asked for more until limit are found, twice
// as many each time (each call walks the history from the start again, so
// a fixed batch would cost quadratic time on a long history where see
// and keep take few commits). A log git couldn't give is an error
// (LogError).
func (st *Store) GitLogAll(since string, paths []string, limit int, see func(sha, path string) bool, keep func(LogEntry) bool) ([]LogEntry, error) {
	if !st.Cfg.GitEnabled {
		return nil, nil
	}
	batch := limit
	if see != nil || keep != nil {
		batch = max(2*limit, 50)
	}
	asked := history.PathsOf(paths)
	var entries []LogEntry
	for skip := 0; len(entries) < limit; skip, batch = skip+batch, 2*batch {
		r := st.RunGit(history.LogAllArgs(since, paths, batch, skip)...)
		if err := st.LogError(r, "wiki's log"); err != nil {
			return nil, err
		}
		records := history.LogRecords(r.Stdout)
		for _, record := range records {
			parts := strings.SplitN(record.Head, "\x1f", 10)
			if len(parts) != 10 {
				continue
			}
			e := LogEntry{Sha: parts[0], Time: parts[1], Rel: parts[2], Author: st.CommitAuthor(parts[3]), Msg: parts[9],
				CommitMark: history.CommitMarkOf(parts[5], parts[6]), TaskMark: history.TaskMarkOf(parts[7], parts[8])}
			e.At, _ = strconv.ParseInt(parts[4], 10, 64)
			for i := 0; i+1 < len(record.Fields); i += 2 {
				kind, n := record.Fields[i], record.Fields[i+1]
				switch {
				case n == "" || kind == "":
				case !asked.Takes(n):
					e.Outside = append(e.Outside, FileChange{Path: n, Kind: kind[0]})
				case see == nil || see(e.Sha, n):
					e.Files = append(e.Files, n)
					e.Kinds += kind[:1]
				default:
					e.AddHidden(FileChange{Path: n, Kind: kind[0]})
				}
			}
			if see != nil && history.OwnStateCommit(e) {
				e.Author, e.CommitMark = "", CommitMark{} // Zonewiki's, in its words alone
			}
			if (see == nil || len(e.Files) > 0 || history.OwnStateCommit(e)) && (keep == nil || keep(e)) {
				entries = append(entries, e)
			}
		}
		if len(records) < batch {
			break
		}
	}
	return entries[:min(limit, len(entries))], nil
}

// CommitOf: the commit a version names (a sha or its start), whole, and
// what it says it did (CommitWhat: its first line, an assistant's without
// its mark); false for none.
func (st *Store) CommitOf(version string) (sha, what string, ok bool) {
	if !history.ShaRE.MatchString(version) {
		return "", "", false
	}
	r := st.RunGit("log", "-n", "1", "--format=%H\x1f"+history.MarkFormat+"\x1f%s", version+"^{commit}", "--")
	parts := strings.SplitN(strings.TrimRight(r.Stdout, "\n"), "\x1f", 4)
	if r.Code != 0 || len(parts) != 4 || !history.ShaRE.MatchString(parts[0]) {
		return "", "", false
	}
	return parts[0], history.CommitWhat(parts[3], history.CommitMarkOf(parts[1], parts[2])), true
}

// CommitChanges: every file the commit changed, with how (a rename is a
// deletion and an addition; a merge changed none).
func (st *Store) CommitChanges(sha string) []FileChange {
	r := st.RunGit("diff-tree", "--root", "--no-commit-id", "-r", "--name-status", "--no-renames", "-z", sha)
	if r.Code != 0 {
		return nil
	}
	var out []FileChange
	parts := strings.Split(r.Stdout, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		if parts[i] != "" && parts[i+1] != "" {
			out = append(out, FileChange{Path: parts[i+1], Kind: parts[i][0]})
		}
	}
	return out
}

// CommitsChanges: the files each of the commits shas changed, by sha, from
// one git (diff-tree --stdin; -z: a commit's sha, then each file's letter
// and name): of a merge those it changed against each of its parents
// (-m), each file once. A commit git didn't answer for (a failed call, an
// empty commit) has none: its files aren't known, and whoever asks what
// it says is told in Zonewiki's words (PastSeer.split).
func (st *Store) CommitsChanges(shas []string) map[string][]FileChange {
	out := map[string][]FileChange{}
	if len(shas) == 0 {
		return out
	}
	r := st.RunGitIn(history.GitTimeout, strings.Join(shas, "\n")+"\n", "diff-tree", "--stdin", "--root", "-m", "-r", "--name-status", "--no-renames", "-z")
	if r.Code != 0 {
		return out
	}
	parts := strings.Split(r.Stdout, "\x00")
	sha := ""
	listed := map[string]map[string]bool{} // by sha, its files listed
	for i := 0; i < len(parts); i++ {
		switch p := strings.TrimSpace(parts[i]); {
		case p == "":
		case history.ShaRE.MatchString(p) && len(p) >= 40:
			sha = p
			if listed[sha] == nil {
				listed[sha] = map[string]bool{}
			}
		case i+1 < len(parts) && sha != "":
			if path := parts[i+1]; !listed[sha][path] {
				listed[sha][path] = true
				out[sha] = append(out[sha], FileChange{Path: path, Kind: p[0]})
			}
			i++
		}
	}
	return out
}

// lastCommitsOf: the n latest commits that changed the file (relative to
// the wiki), newest first; not across renames.
func (st *Store) lastCommitsOf(rel string, n int) []string {
	return strings.Fields(st.RunGit("log", "-n", strconv.Itoa(n), "--format=%H", "--", rel).Stdout)
}

// HistorySince: for every file, the commits from oldest (it included) to
// HEAD that changed it, newest first. A file's lastCommitsOf(rel, n) is
// its first n here as long as every commit asked about is in the range;
// ok false when the range holds a merge, which a log limited to a path
// simplifies and a plain one doesn't: then ask file by file (of).
func (st *Store) HistorySince(oldest string) (history.FileHistory, bool) {
	args := []string{"log", "-z", "--name-only", "--no-renames", "--format=%x1e%H %P", "HEAD"}
	if parent := st.RunGit("rev-parse", "--verify", "-q", oldest+"^"); parent.Code == 0 {
		args = append(args, "--not", strings.TrimSpace(parent.Stdout))
	}
	r := st.RunGit(args...)
	if r.Code != 0 {
		return nil, false
	}
	h := history.FileHistory{}
	for _, record := range history.LogRecords(r.Stdout) {
		head := strings.Fields(record.Head)
		if len(head) == 0 {
			continue
		}
		if len(head) > 2 {
			return nil, false // a merge
		}
		for _, name := range record.Fields {
			if name != "" {
				h[name] = append(h[name], head[0])
			}
		}
	}
	return h, true
}

// HistoryOf: the last n commits that changed rel, as lastCommitsOf gives
// them, from h; a nil history asks git.
func (st *Store) HistoryOf(h history.FileHistory, rel string, n int) []string {
	if h == nil {
		return st.lastCommitsOf(rel, n)
	}
	last := h[rel]
	return last[:min(n, len(last))]
}

// OldestCommit: of commits on HEAD's line, the one furthest from HEAD.
func (st *Store) OldestCommit(shas []string) string {
	oldest, far := "", -1
	for _, sha := range shas {
		if n, err := strconv.Atoi(strings.TrimSpace(st.RunGit("rev-list", "--count", sha+"..HEAD").Stdout)); err == nil && n > far {
			oldest, far = sha, n
		}
	}
	return oldest
}

// UncommittedSet: the files (relative to the wiki) git status calls
// changed, in one call, as IsUncommitted asks for one file.
func (st *Store) UncommittedSet() map[string]bool {
	set := map[string]bool{}
	for _, f := range st.GitUncommittedFiles() {
		set[f.Filepath] = true
	}
	return set
}

// LatestCommits: the wiki's n latest commits, as history.RecentCommits.
func (st *Store) LatestCommits(n int) history.RecentCommits {
	out := history.RecentCommits{Files: map[string][]string{}, Tasks: map[string]history.TaskMark{}}
	r := st.RunGit("log", "-z", "-n", strconv.Itoa(n), "--name-only", "--no-renames", "--format=%x1e%H\x1f"+history.TasksFormat)
	for _, record := range history.LogRecords(r.Stdout) {
		sha, rest, _ := strings.Cut(record.Head, "\x1f")
		ids, more, _ := strings.Cut(rest, "\x1f")
		out.Tasks[sha] = history.TaskMarkOf(ids, more)
		for _, name := range record.Fields {
			if name != "" {
				out.Files[name] = append(out.Files[name], sha)
			}
		}
	}
	return out
}

// LatestShas: the wiki's n latest commits, as LatestCommits finds them
// (the same git log), by sha.
func (st *Store) LatestShas(n int) map[string]bool {
	out := map[string]bool{}
	for _, sha := range strings.Fields(st.RunGit("log", "-n", strconv.Itoa(n), "--format=%H").Stdout) {
		out[sha] = true
	}
	return out
}

// NewestFirst: where each of the wiki's n latest commits stands among
// them, newest first, children before their parents (--topo-order: commits
// of one second are in their order too).
func (st *Store) NewestFirst(n int) map[string]int {
	at := map[string]int{}
	for i, sha := range strings.Fields(st.RunGit("rev-list", "--topo-order", "-n", strconv.Itoa(n), "HEAD", "--").Stdout) {
		at[sha] = i
	}
	return at
}

// IsUncommitted: the file differs from its last commit (or was never
// committed): edits auto-saved by the editor, or made on disk.
func (st *Store) IsUncommitted(path string) bool {
	if !st.Cfg.GitEnabled {
		return false
	}
	rel, ok := st.WikiRel(path)
	if !ok {
		return false
	}
	r := st.RunGit("status", "--porcelain", "--", rel)
	return r.Code == 0 && strings.TrimSpace(r.Stdout) != ""
}

// GitShow: a file as a commit has it (ok false when it hasn't).
func (st *Store) GitShow(sha, path string) (string, bool) {
	rel, ok := st.WikiRel(path)
	if !ok {
		return "", false
	}
	r := st.RunGit("show", sha+":"+rel)
	return r.Stdout, r.Code == 0
}

// GitBlob: the file rel (relative to the wiki) as a commit has it, byte
// for byte (ok false when it hasn't): an upload put back as it was. Not
// GitShow, which reads text and makes its line ends "\n", which would
// change a picture's bytes.
func (st *Store) GitBlob(sha, rel string) ([]byte, bool) {
	var buf bytes.Buffer
	failed := false
	r := st.WikiRepo().Stream(context.Background(), gitrepo.Call{Timeout: history.GitTimeout}, func(out io.Reader) bool {
		_, err := io.Copy(&buf, out)
		failed = err != nil
		return false
	}, "cat-file", "blob", sha+":"+rel)
	return buf.Bytes(), r.Code == 0 && !failed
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

// GitUncommittedFiles: -z, so paths come unquoted (a name with a space or
// an umlaut). Only under the given paths (relative to the wiki), if any.
func (st *Store) GitUncommittedFiles(under ...string) []UncommittedFile {
	files, _ := st.GitUncommitted(under...)
	return files
}

// GitUncommitted: GitUncommittedFiles, and an error where git couldn't
// say which they are.
func (st *Store) GitUncommitted(under ...string) ([]UncommittedFile, error) {
	if !st.Cfg.GitEnabled {
		return nil, nil
	}
	r := st.uncommittedSaid(under)
	if r.Code != 0 {
		return nil, fmt.Errorf("git couldn't say which files aren't committed (exit %d): %s", r.Code, strings.TrimSpace(r.Stderr))
	}
	return st.UncommittedOf(r.Stdout), nil
}

// AllCommitted: whether every file under the paths (relative to the wiki;
// none: the wiki's) is as committed: none differs, none is new, as git
// status says it (a repository inside one too, which GitUncommitted leaves
// out); ok false where git couldn't say.
func (st *Store) AllCommitted(under ...string) (all, ok bool) {
	if !st.Cfg.GitEnabled {
		return false, false
	}
	r := st.uncommittedSaid(under)
	return strings.TrimSpace(r.Stdout) == "", r.Code == 0
}

// uncommittedSaid: what git status --porcelain -z says of the files under
// the paths, asked in shares that fit a command line (RunGitShares).
func (st *Store) uncommittedSaid(under []string) GitResult {
	return st.RunGitShares(under, "status", "--porcelain", "-z", "--untracked-files=all")
}

// UncommittedOf: the files of what git status --porcelain -z said, as
// GitUncommittedFiles gives them.
func (st *Store) UncommittedOf(said string) []UncommittedFile {
	fields := strings.Split(said, "\x00")
	var files []UncommittedFile
	for i := 0; i < len(fields); i++ {
		entry := fields[i]
		if len(entry) < 3 {
			continue
		}
		status, fp := entry[:2], entry[3:]
		if status[0] == 'R' || status[0] == 'C' {
			i++ // a rename's or copy's old path
		}
		if strings.TrimSpace(status) == "" || fp == "" || strings.HasSuffix(fp, "/") {
			continue
		}
		f := UncommittedFile{Filepath: fp, Title: fp}
		if fi, err := os.Stat(filepath.Join(st.Cfg.Data, fp)); err == nil {
			f.Mtime, f.Rel = fi.ModTime().Format("2006-01-02"), st.RelativeTime(fi.ModTime())
		}
		files = append(files, f)
	}
	return files
}

// gitDiff: what a commit changed in a file; also: its name before the
// commit, when the commit renamed it, so the rename is seen as one.
func (st *Store) gitDiff(sha string, paths ...string) (string, bool) {
	args := []string{"show", "--no-textconv", "--no-ext-diff", "--format=", "--patch", "-M", sha, "--"}
	seen := map[string]bool{}
	for _, p := range paths {
		rel, ok := st.WikiRel(p)
		if !ok {
			return "", false
		}
		if !seen[rel] {
			seen[rel] = true
			args = append(args, rel)
		}
	}
	r := st.ownDiff("", args...)
	return strings.TrimSpace(r.Stdout), r.Code == 0
}

// GitDiffRange: what changed in a page from the commit from to the commit
// to, as one patch: its file then (fromPath) against its file now
// (toPath), which a rename in between makes two names.
func (st *Store) GitDiffRange(from, to, fromPath, toPath string) (string, bool) {
	a, ok := st.WikiRel(fromPath)
	b, ok2 := st.WikiRel(toPath)
	if !ok || !ok2 {
		return "", false
	}
	args := []string{"diff", "--no-textconv", "--no-ext-diff", "-M", from, to, "--", a}
	if b != a {
		args = append(args, b)
	}
	r := st.ownDiff("", args...)
	return strings.TrimSpace(r.Stdout), r.Code == 0
}
