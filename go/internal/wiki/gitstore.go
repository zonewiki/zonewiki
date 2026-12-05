// Version history in git: setting the wiki's repository
// up, commits.

package wiki

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/mdtext"
)

// A git that hangs (a stale lock, a slow disk) must not hold its request
// forever: after this long it counts as failed, which every caller handles.
const GitTimeout = 60 * time.Second

// GitResult: how a git call ended (gitrepo.Result; Code 124: timed out).
type GitResult = gitrepo.Result

// WikiRepo: the wiki as a git repository.
func (wk *Wiki) WikiRepo() gitrepo.Repo { return gitrepo.Repo{Dir: wk.Cfg.Data, Env: wk.zoneEnv()} }

// zoneEnv: with the wiki's timezone set, git writes a commit's time and
// reads "local" as that zone's (history's times, --date=format-local).
func (wk *Wiki) zoneEnv() []string {
	if s := wk.Settings(); s != nil && s.Zone != nil {
		return []string{"TZ=" + s.Timezone}
	}
	return nil
}

// RunGit runs git in the wiki. A git that can't start or times out counts
// as failed, like a git that exits non-zero.
func (wk *Wiki) RunGit(args ...string) GitResult { return wk.RunGitFor(GitTimeout, args...) }

// RunGitFor: RunGit with its own time limit in place of GitTimeout.
func (wk *Wiki) RunGitFor(timeout time.Duration, args ...string) GitResult {
	return wk.RunGitIn(timeout, "", args...)
}

// RunGitIn: RunGitFor with input on git's standard input ("": none).
func (wk *Wiki) RunGitIn(timeout time.Duration, input string, args ...string) GitResult {
	return wk.RunGitEnv(timeout, input, nil, args...)
}

// RunGitEnv: RunGitIn with more of git's environment (GIT_INDEX_FILE=…).
// Not under a request's context: a write goes through to its commit
// whether or not the client waits for the answer.
func (wk *Wiki) RunGitEnv(timeout time.Duration, input string, env []string, args ...string) GitResult {
	return wk.WikiRepo().Run(context.Background(), gitrepo.Call{Timeout: timeout, Input: input, Env: env}, args...)
}

// A list of paths that grows with the wiki (a commit of an import or of
// the upgrade's move: 44,728 paths at 500 spaces) doesn't fit on a command
// line (ARG_MAX: 2 MiB with the usual stack), and git refused to start
// ("argument list too long"). So such a list goes on git's standard input
// where the command takes it (runGitPaths), or in shares that fit
// (runGitShares).

// runGitPaths: RunGit with paths as the pathspec, read from git's standard
// input (--pathspec-from-file: add, commit, reset, rm, checkout, restore).
// No paths: git isn't run, for none would mean every file.
func (wk *Wiki) runGitPaths(paths []string, args ...string) GitResult {
	if len(paths) == 0 {
		return GitResult{}
	}
	return wk.RunGitIn(GitTimeout, strings.Join(paths, "\x00")+"\x00", append(args, "--pathspec-from-file=-", "--pathspec-file-nul")...)
}

// pathShare: the bytes of paths a share of runGitShares holds at most, a
// tenth of the smallest ARG_MAX of a usual stack, leaving room for the
// environment.
const pathShare = 200 << 10

// runGitShares: RunGit with args, "--" and the paths, as often as it
// takes for the paths to fit (for a command that reads them from nowhere
// else: status, diff, ls-files, ls-tree, log); the outputs one after the
// other, and the first failure, which ends it. No paths: git is run with
// none, as before.
func (wk *Wiki) runGitShares(paths []string, args ...string) GitResult {
	args = append(args[:len(args):len(args)], "--")
	var out GitResult
	for {
		n, size := 0, 0
		for ; n < len(paths) && (n == 0 || size+len(paths[n]) <= pathShare); n++ {
			size += len(paths[n]) + 9 // and its end and its pointer
		}
		r := wk.RunGit(append(args, paths[:n]...)...)
		out.Stdout, out.Stderr, out.Code = out.Stdout+r.Stdout, out.Stderr+r.Stderr, r.Code
		if r.Code != 0 || n == len(paths) {
			return out
		}
		paths = paths[n:]
	}
}

// WikiRel: a file's path relative to the wiki, with "/" (as git names it).
func (wk *Wiki) WikiRel(path string) (string, bool) {
	rel, err := filepath.Rel(wk.Cfg.Data, path)
	return filepath.ToSlash(rel), err == nil
}

// GitSetup makes the wiki a repository (its files as the first commit), or
// gives an existing one a committer, and points origin at the git-remote setting.
// It says in the log which it did: made the repository, found one, or
// found no git to keep a history with. The error: the folder is inside
// another repository that doesn't ignore it (outerRepo), or its .git is
// there but can't be read (hasGitDir), so Zonewiki doesn't start.
func (wk *Wiki) GitSetup() error {
	if !wk.Cfg.GitEnabled {
		Logf("git isn't installed (not on PATH): the wiki keeps no history, so no versions or undo")
		return nil
	}
	there, err := hasGitDir(wk.Cfg.Data)
	if err != nil {
		return err
	}
	if !there {
		if err := wk.wikiFolderError(); err != nil {
			return err
		}
		if r := wk.RunGit("init"); r.Code != 0 {
			Logf("git init failed, so there is no history: %s", strings.TrimSpace(r.Stderr))
			return nil
		}
		wk.SetCommitter()
		// Before the first add: .zone/ holds the session key.
		ExcludeState(wk.Cfg.Data)
		gitignore := filepath.Join(wk.Cfg.Data, ".gitignore")
		if _, err := os.Stat(gitignore); err != nil {
			if err := os.WriteFile(gitignore, nil, 0o666); err != nil {
				Logf("could not create %s: %v", gitignore, err)
			}
		}
		made := true
		for _, args := range [][]string{{"add", "."}, {"commit", "--allow-empty", "-m", "Initial import"}} {
			if r := wk.RunGit(args...); r.Code != 0 {
				Logf("git %s failed: %s", args[0], strings.TrimSpace(r.Stderr))
				made = false
			}
		}
		if made {
			Logf("made %s a git repository: the wiki's history starts here, with its files as they are", wk.Cfg.Data)
		}
	} else {
		Logf("found a git repository in %s: the wiki's history goes on from it", wk.Cfg.Data)
		wk.removeStaleIndexLock()
		if strings.TrimSpace(wk.RunGit("config", "user.name").Stdout) == "" {
			wk.SetCommitter()
		}
	}
	wk.setGitRemote()
	return nil
}

// removeStaleIndexLock removes the .git/index.lock a git stopped while it
// wrote the index left (Zonewiki, its container or machine ended), which
// fails every commit after it ("index.lock: File exists"), if it is older
// than a minute; a younger one may be a person's git, and is left. GitSetup
// asks it before the start's first git write.
func (wk *Wiki) removeStaleIndexLock() {
	lock := filepath.Join(wk.Cfg.Data, ".git", "index.lock")
	info, err := os.Stat(lock)
	if err != nil {
		return
	}
	age := time.Since(info.ModTime()).Round(time.Second)
	if age <= time.Minute {
		Logf("left %s, %v old: a git may be running in the wiki's folder; if none is, remove it, or commits fail", lock, age)
	} else if err := os.Remove(lock); err != nil {
		Logf("could not remove %s, %v old, which a stopped git left (%v): commits fail until it is removed", lock, age, err)
	} else {
		Logf("removed %s, %v old, which a stopped git left", lock, age)
	}
}

// wikiFolderError: why Zonewiki doesn't use the wiki's folder (outerRepo,
// or a .git that is no repository), nil if it does. The start asks it
// first, before anything is written there, so a folder refused is left as
// it was; GitSetup asks it again before it makes the repository.
func (wk *Wiki) wikiFolderError() error {
	if !wk.Cfg.GitEnabled {
		return nil
	}
	if there, err := hasGitDir(wk.Cfg.Data); err != nil {
		return err // one git would pass over
	} else if !there {
		return wk.outerRepo()
	}
	// The wiki's repository already, wherever it lies, if git takes it for
	// one: an empty .git (an unmounted mount point) or a half-written one
	// it doesn't, and GitSetup's git calls, which don't name the
	// repository, would find one above the folder and write in it. Named
	// (--git-dir), git reads it whoever owns it, as usersInHistory does.
	data, err := filepath.Abs(wk.Cfg.Data)
	if err != nil {
		return err
	}
	git := filepath.Join(data, ".git")
	r := wk.RunGit("-c", "safe.directory="+data, "--git-dir="+git, "rev-parse", "--git-dir", "--is-bare-repository")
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

// hasGitDir: whether the wiki's folder has a .git (a folder, or a file or
// symlink naming the repository), false only where none is there. One
// that can't be looked at, or a symlink to nothing (an unmounted volume),
// is an error: git takes it for none and reads the folders above, and
// GitSetup would make a repository in its place, with a history without
// the users the lost one had (MissingUsers).
func hasGitDir(data string) (bool, error) {
	git := filepath.Join(data, ".git")
	if _, err := os.Lstat(git); os.IsNotExist(err) {
		return false, nil
	}
	if _, err := os.Stat(git); err != nil {
		return false, fmt.Errorf("the wiki's %s is there but can't be read (%v): restore the repository it names, "+
			"or remove it to start a new history", git, err)
	}
	return true, nil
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
func (wk *Wiki) outerRepo() error {
	r := wk.RunGit("rev-parse", "--show-toplevel")
	top := strings.TrimSpace(r.Stdout)
	if r.Code != 0 || top == "" {
		return nil // in no repository, or in one git won't read (another owner's): as before
	}
	if real, err := filepath.EvalSymlinks(top); err == nil {
		top = real
	}
	rel, err := filepath.Rel(top, wk.Cfg.Data)
	if err != nil || rel == "." {
		return nil
	}
	// check-ignore takes no literal pathspecs (Zonewiki's default for git), so
	// the folder's name is one with its glob characters escaped.
	spec := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(filepath.ToSlash(rel)) + "/"
	ignored := gitrepo.Repo{Dir: top}.Run(context.Background(),
		gitrepo.Call{Timeout: GitTimeout, Env: []string{"GIT_LITERAL_PATHSPECS=0"}}, "check-ignore", "-q", "--", spec)
	if ignored.Code == 0 {
		return nil
	}
	return fmt.Errorf("%s is inside the git repository %s, which doesn't ignore it. "+
		"Zonewiki keeps the wiki's history in a repository of its own, which would hide the wiki's files from that one. "+
		"Use a folder outside it, or add the folder to that repository's .gitignore (%s/), then start Zonewiki again.",
		wk.Cfg.Data, top, filepath.ToSlash(rel))
}

// setGitRemote points origin at git-remote (the settings file): at start, and when the setting changes.
func (wk *Wiki) setGitRemote() {
	remote := wk.Current.Load().GitRemote
	if remote == "" || !wk.Cfg.GitEnabled {
		return
	}
	args := []string{"remote", "add", "origin", remote}
	if wk.RunGit("remote", "get-url", "origin").Code == 0 {
		args[1] = "set-url"
	}
	if r := wk.RunGit(args...); r.Code != 0 {
		Logf("could not point origin at git-remote: %s", strings.TrimSpace(r.Stderr))
	}
}

// SetCommitter: Zonewiki commits as "Zonewiki <zonewiki@localhost>".
func (wk *Wiki) SetCommitter() {
	for _, kv := range [][2]string{{"user.email", "zonewiki@localhost"}, {"user.name", "Zonewiki"}} {
		if r := wk.RunGit("config", kv[0], kv[1]); r.Code != 0 {
			Logf("git config %s failed: %s", kv[0], strings.TrimSpace(r.Stderr))
		}
	}
}

// CommitAuthor: who a commit is by, as the history shows it, with users: a
// user's name, or whoever committed by hand; "" for Zonewiki's own (and
// for "Zone", its name before 2026-11-23, in an older wiki's history), and
// without users, so a wiki without them shows no names.
func (wk *Wiki) CommitAuthor(name string) string {
	if wk.Settings().Users == nil || name == AppName || name == "Zone" {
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
func (wk *Wiki) GitCommit(user, message string, paths ...string) error {
	_, err := wk.commitPaths(user, message, true, paths...)
	return err
}

// gitCommitSha: GitCommit, and the commit it made, as git named it when it
// made it ("" for none): not HEAD as it is by the time it is asked, which
// another's commit may have moved on.
func (wk *Wiki) gitCommitSha(user, message string, paths ...string) (string, error) {
	return wk.commitPaths(user, message, true, paths...)
}

// gitCommitQuiet: GitCommit for a write that tells nobody of the names its
// pages hold (mentions.go): an import brings text written elsewhere.
func (wk *Wiki) gitCommitQuiet(user, message string, paths ...string) error {
	_, err := wk.commitPaths(user, message, false, paths...)
	return err
}

// commitPaths: GitCommit, and the commit it made (gitCommitSha); tells:
// who the commit's pages name anew is told (tellMentions).
func (wk *Wiki) commitPaths(user, message string, tells bool, paths ...string) (string, error) {
	if !wk.Cfg.GitEnabled {
		// No history: a write still counts as one (usage.go), by its paths.
		var rels []string
		for _, p := range paths {
			if rel, ok := wk.WikiRel(p); ok {
				rels = append(rels, rel)
			}
		}
		wk.usageCommit(message, rels)
		return "", nil
	}
	wk.CommitMu.Lock()
	defer wk.CommitMu.Unlock()
	rels, candidates, err := wk.commitCandidates(message, paths)
	if err != nil {
		return "", err
	}
	if len(candidates) == 0 {
		wk.ForgetDrafts(rels...)
		return "", nil
	}
	changed, err := wk.stageCandidates(message, candidates)
	if err != nil {
		return "", err
	}
	if len(changed) == 0 {
		wk.ForgetDrafts(rels...)
		return "", nil
	}
	return wk.commitChanged(user, message, tells, rels, changed)
}

// commitFailed: the error of a git call of a commit that failed, logged.
func commitFailed(message, what string, r GitResult) error {
	err := fmt.Errorf("git %s for %q failed: %s", what, message, strings.TrimSpace(r.Stderr+" "+r.Stdout))
	Logf("%v", err)
	return err
}

// commitCandidates: the paths relative to the wiki (rels), and those of
// them a commit may take (candidates): those on disk, and those gone that
// git has (a deletion), less what .gitignore leaves out. An error, logged,
// for a path outside the wiki, before git is asked anything, or when git
// check-ignore fails. Called with CommitMu held.
func (wk *Wiki) commitCandidates(message string, paths []string) (rels, candidates []string, err error) {
	var missing []string
	for _, p := range paths {
		rel, ok := wk.WikiRel(p)
		if !ok || rel == ".." || strings.HasPrefix(rel, "../") {
			err := fmt.Errorf("commit %q: %s is outside the wiki", message, p)
			Logf("%v", err)
			return nil, nil, err
		}
		rels = append(rels, rel)
		if Exists(p) {
			candidates = append(candidates, rel)
		} else {
			missing = append(missing, rel)
		}
	}
	if len(missing) > 0 {
		// A deletion: only of what git has (a file, or a folder's files).
		r := wk.runGitShares(missing, "--literal-pathspecs", "ls-files", "-z")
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
		r := wk.RunGitEnv(GitTimeout, strings.Join(candidates, "\x00")+"\x00", []string{"GIT_LITERAL_PATHSPECS=0"},
			"check-ignore", "-z", "--stdin")
		if r.Code > 1 {
			return nil, nil, commitFailed(message, "check-ignore", r)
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
func (wk *Wiki) stageCandidates(message string, candidates []string) ([]string, error) {
	if r := wk.runGitPaths(candidates, "--literal-pathspecs", "add", "-A"); r.Code != 0 {
		return nil, commitFailed(message, "add", r)
	}
	// What of them changed: the commit's paths.
	r := wk.runGitShares(candidates, "--literal-pathspecs", "diff", "--cached", "--no-renames", "--name-only", "-z")
	if r.Code != 0 {
		return nil, commitFailed(message, "diff", r)
	}
	var changed []string
	for _, f := range strings.Split(r.Stdout, "\x00") {
		if f != "" {
			changed = append(changed, f)
		}
	}
	return changed, nil
}

// commitChanged commits the staged paths changed, by user, and after the
// commit forgets the drafts of rels, counts the commit (usageCommit,
// packSoon), notes it for the task files and, with tells, tells who its
// pages name anew; the commit, as git commit says it made it (an
// abbreviation of its sha). An error, logged, when git commit fails: then
// nothing after it is done. Called with CommitMu held.
func (wk *Wiki) commitChanged(user, message string, tells bool, rels, changed []string) (string, error) {
	// Who the pages named before, for who is named anew (mentions.go).
	var named map[string]string
	var before []string
	if tells {
		named, before, tells = wk.mentionsBefore(user, changed)
	}
	args := []string{"--literal-pathspecs", "commit", "-m", message}
	if user == Visitor {
		user = VisitorAuthor // a public wiki's visitor has no name
	}
	if user != "" {
		args = append(args, "--author", user+" <"+user+"@zone>")
	}
	r := wk.runGitPaths(changed, args...)
	if r.Code != 0 {
		return "", commitFailed(message, "commit", r)
	}
	wk.ForgetDrafts(rels...) // committed: no one's draft now
	wk.usageCommit(message, changed)
	wk.packSoon()
	// The commit it made ("[main 3b1b793] Update task"), for the mark of
	// the task files (tasksetup.go).
	sha := ""
	if m := committedRE.FindStringSubmatch(r.Stdout); m != nil {
		sha = m[1]
		wk.noteTaskCommit(changed, sha)
	}
	if tells {
		wk.tellMentions(user, sha, named, before)
	}
	return sha, nil
}

// Packing: a commit leaves loose objects (git's own packing after a commit
// is off: package gitrepo), and every PackEvery commits Zonewiki packs them in
// the background, one run at a time, beside whatever commits meanwhile; and
// once after the start, when an earlier run left many (PackLoose: a Zonewiki
// that is stopped while idle may never count PackEvery commits in one run).
const (
	PackEvery   = 50
	PackLoose   = 4 * PackEvery // loose objects, about what PackEvery commits of a task leave
	packTimeout = 10 * time.Minute
	joinTimeout = 2 * time.Hour // the whole history, on half the processors, beside everything else
)

// packSoon counts a commit and starts a pack when it is time.
func (wk *Wiki) packSoon() {
	wk.Packing.Lock()
	defer wk.Packing.Unlock()
	if wk.Packing.Commits++; wk.Packing.Commits < PackEvery || wk.Packing.Running {
		return
	}
	wk.Packing.Commits, wk.Packing.Running = 0, true
	go wk.PackNow(0)
}

// PackAtStart packs what an earlier run left loose, in the background, when
// it is much: a few loose objects are no reason to pack at every start.
func (wk *Wiki) PackAtStart() {
	if !wk.Cfg.GitEnabled {
		return
	}
	wk.Packing.Lock()
	defer wk.Packing.Unlock()
	if !wk.Packing.Running {
		wk.Packing.Running = true
		go wk.PackNow(PackLoose)
	}
}

// LooseObjects: how many loose objects the wiki's repository has (git
// count-objects: "12 objects, 48 kilobytes"); 0 when git doesn't say.
func (wk *Wiki) LooseObjects() int {
	n, _ := strconv.Atoi(strings.Fields(wk.RunGit("count-objects").Stdout + " 0")[0])
	return n
}

// PackingNow: a pack or a join runs.
func (wk *Wiki) PackingNow() bool {
	wk.Packing.Lock()
	defer wk.Packing.Unlock()
	return wk.Packing.Running
}

// PackNow packs the wiki's repository (packSoon; PackAtStart: only with
// atLeast loose objects). The pack is made beside whatever commits; the
// loose objects it made superfluous are removed while no commit runs
// (CommitMu): removing them takes their folders along, and a git add that
// is writing into one just then fails. When the packs have become many or
// heavy (Repo.TimeToJoin) they are made one, JoinPacks.
func (wk *Wiki) PackNow(atLeast int) {
	defer func() {
		wk.Packing.Lock()
		wk.Packing.Running = false
		wk.Packing.Unlock()
	}()
	repo := wk.WikiRepo()
	if atLeast > 0 && wk.LooseObjects() < atLeast {
		if !repo.HasGraph() { // a wiki from before Zonewiki wrote it
			writeGraph(repo)
		}
		return
	}
	r := repo.Pack(context.Background(), packTimeout)
	if r.Code == 0 {
		wk.CommitMu.Lock()
		r = repo.Prune(context.Background(), GitTimeout)
		wk.CommitMu.Unlock()
	}
	if r.Code == 0 && repo.TimeToJoin() {
		r = wk.JoinPacks(repo)
	}
	if r.Code != 0 {
		Logf("git: packing failed (the repository stays as it is, only larger): %s", strings.TrimSpace(r.Stderr+" "+r.Stdout))
	}
	writeGraph(repo)
}

// writeGraph adds the commits since the last pack to the commit-graph,
// which a log of one path asks (Repo.WriteGraph); without it git reads the
// history as before, only slower.
func writeGraph(repo gitrepo.Repo) {
	if r := repo.WriteGraph(context.Background(), packTimeout); r.Code != 0 {
		Logf("git: writing the commit-graph failed (the history is read without it, more slowly): %s",
			strings.TrimSpace(r.Stderr+" "+r.Stdout))
	}
}

// JoinPacks makes the repository's packs one. The pack is written beside
// whatever commits (Repo.Join: it reads the whole history, minutes in a
// repository of some hundred thousand commits), and no commit waits for
// it; only the packs it stands for, and what is loose and packed now, are
// removed while no commit runs, which reads no object: under CommitMu all
// of it, every save of the wiki would wait for the join, as long as the
// history makes it.
func (wk *Wiki) JoinPacks(repo gitrepo.Repo) gitrepo.Result {
	old, r := repo.Join(context.Background(), joinTimeout)
	if r.Code != 0 || len(old) == 0 {
		return r
	}
	wk.CommitMu.Lock()
	defer wk.CommitMu.Unlock()
	repo.Drop(old)
	return repo.Prune(context.Background(), GitTimeout)
}

// ExcludeState keeps Zonewiki's folder .zone/ out of git, all of it: the
// session key, the caches, the query log, and the settings file, which
// holds the users and their password hashes (docs/spec/users.md: account
// data stays out of git).
func ExcludeState(wiki string) { excludeFromGit(wiki, "/"+StateDirName+"/*") }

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
// (hasGitDir), or a history with no git on the PATH to read it, is an
// error too.
func (wk *Wiki) usersInHistory() (string, error) {
	if there, err := hasGitDir(wk.Cfg.Data); err != nil {
		return "", fmt.Errorf("can't tell whether the wiki's history had users (its settings file %s sets no login): %v",
			ConfigName(), err)
	} else if !there {
		return "", nil
	}
	if !wk.Cfg.GitEnabled {
		return "", fmt.Errorf("this wiki has a git history but its settings file %s sets no login, and git isn't installed (not on PATH) "+
			"to see whether the history had users. Install git, or restore %s from a backup. "+
			"To run this wiki without a login on purpose: zonewiki config set no-login yes (no-login = yes in %s).",
			ConfigName(), ConfigName(), ConfigName())
	}
	data, err := filepath.Abs(wk.Cfg.Data)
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
	r := wk.RunGit(append(git, "log", "-1", "--all", "--author=@zone>", "--format=%an")...)
	if r.Code != 0 {
		return "", fmt.Errorf("git can't read the wiki's history, to see whether it had users (its settings file "+
			"%s sets no login): %s", ConfigName(), strings.TrimSpace(r.Stderr))
	}
	if user := author(r.Stdout); user != "" {
		return user, nil
	}
	return wk.userInObjects(git)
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
func (wk *Wiki) userInObjects(git []string) (string, error) {
	if err := wk.lostPackIndex(git); err != nil {
		return "", err
	}
	r := wk.RunGitEnv(GitTimeout, "", []string{"LC_ALL=C"}, // git's own words, not a translation
		append(git, "cat-file", "--batch-all-objects", "--unordered", "--batch-check=%(objecttype) %(objectname)")...)
	if strings.TrimSpace(strings.ReplaceAll(r.Stderr, promisorWarning, "")) != "" {
		r.Code = max(r.Code, 1)
	}
	var ids strings.Builder
	for line := range strings.Lines(r.Stdout) {
		if id, ok := strings.CutPrefix(line, "commit "); ok {
			ids.WriteString(id)
		}
	}
	if r.Code == 0 && ids.Len() > 0 {
		r = wk.RunGitEnv(GitTimeout, ids.String(), nil, append(git, "log", "--no-walk=unsorted", "--stdin", "-1", "--author=@zone>", "--format=%an")...)
	}
	if r.Code != 0 {
		return "", fmt.Errorf("git can't read the wiki's history, to see whether it had users (its settings file "+
			"%s sets no login): %s", ConfigName(), strings.TrimSpace(r.Stderr))
	}
	if ids.Len() == 0 {
		return "", nil
	}
	return author(r.Stdout), nil
}

// author: the user log's search printed, "" if it printed nothing. A line
// without a name (a commit's header names an encoding the name's bytes
// aren't in, and git's formatting converts from it) is a user too.
func author(out string) string {
	if name := strings.TrimSpace(out); name != "" || out == "" {
		return name
	}
	return "someone"
}

// promisorWarning: what git cat-file --batch-all-objects says on stderr in
// a partial clone (git clone --filter), in git's own words (LC_ALL=C).
const promisorWarning = "warning: This repository uses promisor remotes. Some objects may not be loaded.\n"

// lostPackIndex: an error when a pack of the repository has lost its index
// (a .pack without its .idx), whose objects git passes over, so a user's
// commit there would go unseen; or when the packs' folder can't be read.
// What else lies there (an interrupted gc's tmp_pack_*, a stray file),
// which git calls garbage too, is no error.
func (wk *Wiki) lostPackIndex(git []string) error {
	r := wk.RunGit(append(git, "rev-parse", "--git-path", "objects/pack")...)
	dir := strings.TrimSpace(r.Stdout)
	if r.Code != 0 || dir == "" {
		return fmt.Errorf("git can't find the wiki's objects, to see whether its history had users (its settings file "+
			"%s sets no login): %s", ConfigName(), strings.TrimSpace(r.Stderr))
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(wk.Cfg.Data, dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("can't tell whether the wiki's history had users (its settings file %s sets no login): %v", ConfigName(), err)
	}
	for _, e := range entries {
		if base, ok := strings.CutSuffix(e.Name(), ".pack"); ok && !Exists(filepath.Join(dir, base+".idx")) {
			return fmt.Errorf("the wiki's git repository has a pack without its index (%s), which git can't read, "+
				"and its settings file %s sets no login, so its history can't say whether it had users. "+
				"Restore the repository or %s from a backup. "+
				"To run this wiki without a login on purpose: zonewiki config set no-login yes (no-login = yes in %s).",
				filepath.Join(dir, e.Name()), ConfigName(), ConfigName(), ConfigName())
		}
	}
	return nil
}

// MissingUsers: why Zonewiki won't start, if the settings it took set no
// login (no users, no password: their file gone, emptied, of comments or
// of other keys only) and its wiki had users, or its history can't say:
// else it would run without a login. Only no-login = yes says no login on
// purpose, as an emptied file can't; settings with a login ask no git.
func (wk *Wiki) MissingUsers() error {
	if s := wk.Settings(); s.AuthOn() || s.NoLogin {
		return nil
	}
	user, err := wk.usersInHistory()
	if err != nil {
		return err
	}
	if user != "" {
		return fmt.Errorf("this wiki had users (%s made changes in its history), but its settings file %s, "+
			"which holds them, sets no users and no password: it isn't there or holds none (Zonewiki doesn't keep it in git, "+
			"so a clone of the git remote has none). "+
			"Restore %s from a backup, or add the users again (zonewiki user add NAME). "+
			"To run this wiki without a login on purpose: zonewiki config set no-login yes (no-login = yes in %s).",
			user, ConfigName(), ConfigName(), ConfigName())
	}
	return nil
}

// excludeFromGit lists entry (e.g. /.zone/*: cache, secret key) in
// .git/info/exclude, not .gitignore, which would itself show up as an
// uncommitted change.
func excludeFromGit(wiki, entry string) {
	if !IsDir(filepath.Join(wiki, ".git")) {
		return
	}
	info := filepath.Join(wiki, ".git", "info")
	exclude := filepath.Join(info, "exclude")
	b, err := os.ReadFile(exclude)
	if err != nil && !os.IsNotExist(err) {
		Logf("could not update %s: %v", exclude, err)
		return
	}
	text := string(b)
	for _, line := range strings.Split(text, "\n") {
		if line == entry {
			return
		}
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	_ = os.Mkdir(info, 0o777)
	if err := os.WriteFile(exclude, []byte(text+entry+"\n"), 0o666); err != nil {
		Logf("could not update %s: %v", exclude, err)
	}
}

// NoDeltaForUploads tells the wiki's repository (its own
// .git/info/attributes, which is in no commit) not to look for differences
// between uploads when it packs: gitrepo.NoDeltaAttributes.
func NoDeltaForUploads(wiki string) {
	if !IsDir(filepath.Join(wiki, ".git")) {
		return
	}
	info := filepath.Join(wiki, ".git", "info")
	path := filepath.Join(info, "attributes")
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		Logf("could not update %s: %v", path, err)
		return
	}
	text, have := string(b), strings.Split(string(b), "\n")
	var add []string
	for _, line := range gitrepo.NoDeltaAttributes(UploadFolderGlobs()...) {
		if !slices.Contains(have, line) {
			add = append(add, line)
		}
	}
	if len(add) == 0 {
		return
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	_ = os.Mkdir(info, 0o777)
	if err := os.WriteFile(path, []byte(text+strings.Join(add, "\n")+"\n"), 0o666); err != nil {
		Logf("could not update %s: %v", path, err)
	}
}

// ShaRE: a commit's hash as a request, a tool's argument or an imported file
// names it: 7 to 40 lowercase hex digits. Asked before such a name is used,
// so that nothing else (a branch, an option) is taken for one.
var ShaRE = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// committedRE: the commit git commit says it made, in its first line.
var committedRE = regexp.MustCompile(`^\[[^\]\n]* ([0-9a-f]{7,40})\]`)

// movePage moves a page's file, points the links to it at the new slug
// (wherever every reader sees where it went: moveWithLinks), and commits
// the move (by user) with the copies of the uploads it takes along, the pages and tasks files whose links changed
// beside the page where it went that user writes; the others are
// committed right after, as Zonewiki's, a commit per place, and not when
// the move's own commit failed (repointedApart, commitRepointed). Once the move may be made, first is done (the text
// the page held uncommitted kept, another user's draft too), then the
// other users' drafts of the pages and task files whose links it
// re-points are committed, and of no other: a refused move commits
// nothing (othersFirst).
func (wk *Wiki) movePage(user Asker, oldPath, newPath, slug, newSlug, message string, first func() error) ([]string, error) {
	moves := map[string]string{slug: newSlug}
	changed, taken, linkErr, err := wk.moveWithLinks(user, [][2]string{{oldPath, newPath}}, moves, map[string]string{newSlug: newPath}, first)
	if err != nil {
		return nil, err
	}
	wk.WatchesMoved(user, moves, "", "", false)
	files := append([]string{oldPath, newPath}, taken...)
	mine, theirs := wk.repointedApart(user, wk.placesOf(newSlug), nil, changed)
	if err := NotCommitted(wk.GitCommit(user.Name, message, append(files, mine...)...)); err != nil {
		return changed, err
	}
	return changed, moreLinksLeft(linkErr, wk.commitRepointed(user, newSlug, theirs))
}

// othersFirst: what an operation that writes many pages does once it may
// be made (fileWrites.first): first (nil: nothing), what the pages it
// replaces held uncommitted kept (keepPending), then the other users'
// drafts of the rest committed (CommitOthersDrafts), those in what it
// writes alone (in: writtenBy). first comes first so
// that it commits another user's draft of such a page too and says so
// (kept): committed by CommitOthersDrafts, it would find nothing left.
func (wk *Wiki) othersFirst(user Asker, first func() error, in func(rel string) bool) func() error {
	return func() error {
		if first != nil {
			if err := first(); err != nil {
				return err
			}
		}
		return wk.CommitOthersDrafts(user, in)
	}
}

// writtenBy: whether a file (its path from the wiki's folder, as git names
// it) is one of files (absolute paths), those an operation writes: the
// pages it moves or appends to, and the pages and task files whose links
// it re-points (linksInto). What others left uncommitted anywhere else,
// in a place it writes in too, isn't the operation's to commit
// (othersFirst).
func (wk *Wiki) writtenBy(files []string) func(rel string) bool {
	return func(rel string) bool {
		return slices.Contains(files, filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
	}
}

// moveFolder moves every page in a folder (and its subfolders) to
// newFolder, as movePage does for one, all in one commit of user's (the
// links elsewhere than where the pages went, or user doesn't write,
// re-pointed in Zonewiki's right after: repointedApart, commitRepointed): returns the (slug, new slug) moves, A–Z, and the
// files whose links changed (moveWithLinks).
// The caller checks that no target exists. Other files in the folder
// (images…) stay; folders left empty go. first, then the other users'
// drafts, as for movePage.
func (wk *Wiki) moveFolder(user Asker, folder, newFolder, message string, first func() error) ([][2]string, []string, error) {
	var moves, pairs [][2]string
	var touched []string
	moved, paths := map[string]string{}, map[string]string{}
	for _, p := range wk.SortedPages() {
		if !strings.HasPrefix(p.Slug, folder+"/") {
			continue
		}
		newSlug := newFolder + p.Slug[len(folder):]
		newPath := filepath.Join(wk.Cfg.Data, filepath.FromSlash(newSlug+".md"))
		moves = append(moves, [2]string{p.Slug, newSlug})
		pairs = append(pairs, [2]string{p.Path, newPath})
		moved[p.Slug], paths[newSlug] = newSlug, newPath
		touched = append(touched, p.Path, newPath)
	}
	// Nothing moved when one can't be, as the refusals promise.
	changed, taken, linkErr, err := wk.moveWithLinks(user, pairs, moved, paths, first)
	if err != nil {
		return nil, nil, err
	}
	wk.WatchesMoved(user, moved, folder, newFolder, false)
	touched = append(touched, taken...)
	var dirs []string
	_ = filepath.WalkDir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder)), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- { // the deepest first
		_ = os.Remove(dirs[i]) // fails when not empty
	}
	commit := append([]string{}, touched...)
	var still []string
	for _, p := range changed {
		if Exists(p) {
			still = append(still, p)
		}
	}
	var to []Place
	for _, m := range moves {
		to = append(to, wk.placesOf(m[1])...)
	}
	mine, theirs := wk.repointedApart(user, to, nil, changed)
	for _, p := range mine {
		if !slices.Contains(touched, p) {
			commit = append(commit, p)
		}
	}
	if err := NotCommitted(wk.GitCommit(user.Name, message, commit...)); err != nil {
		return moves, still, err
	}
	return moves, still, moreLinksLeft(linkErr, wk.commitRepointed(user, newFolder+"/", theirs))
}

// LogRecord: a commit in git log's output with -z and a format that starts
// with \x1e: the format's text (head), and what git says of its files
// (fields: --name-status's letter and name, --numstat's counts and name,
// --name-only's names), each a field of its own. With -z a name is the
// file's own, whatever it holds; without it git quotes a name with a byte
// outside ASCII, a quote, a backslash or a control character
// ("spaces/~alice/K\303\274ndigung.pdf"), which read as a path is another
// one: it named no private folder, and Changes showed it to everyone.
type LogRecord struct {
	Head   string
	Fields []string
}

// LogRecords: the commits of git log -z's output, as LogRecord says. A
// commit starts after a NUL (or at the start), which no message holds, so
// a \x1e in a subject (a tag's name in "Rename tag #…") starts none.
func LogRecords(out string) []LogRecord {
	var records []LogRecord
	if !strings.HasPrefix(out, "\x1e") {
		return nil
	}
	for _, record := range strings.Split(out[1:], "\x00\x1e") {
		records = append(records, logRecordOf(record))
	}
	return records
}

// logRecordOf: one commit of git log -z's output, without the \x1e that
// starts it.
func logRecordOf(record string) LogRecord {
	head, rest, _ := strings.Cut(record, "\x00")
	rest = strings.TrimPrefix(rest, "\n")
	var fields []string
	if rest != "" {
		fields = strings.Split(strings.TrimSuffix(rest, "\x00"), "\x00")
	}
	return LogRecord{head, fields}
}

// eachLogRecord streams git log -z's output (a format that starts with
// \x1e) to each, a commit at a time, until each returns true (it has what
// it wanted) or the output ends; as LogRecords, a commit starts only after
// a NUL. False when it ended before each had enough.
func eachLogRecord(out io.Reader, each func(LogRecord) bool) bool {
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 0, 64*1024), logRecordMax)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.Index(data, []byte("\x00\x1e")); i >= 0 {
			return i + 2, data[:i+1], nil // the NUL ends its file names
		}
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	})
	for first := true; sc.Scan(); first = false {
		record := sc.Text()
		if first {
			var ok bool
			if record, ok = strings.CutPrefix(record, "\x1e"); !ok {
				return false // not a log of records
			}
		}
		if each(logRecordOf(record)) {
			return true
		}
	}
	return false
}

// logRecordMax: the longest commit eachLogRecord reads (its file names: an
// import of a large wiki is one commit of every page).
const logRecordMax = 256 << 20

// GitEntry is a commit of a page: its sha, day, relative date, time
// (YYYY-MM-DD HH:MM), message, author (CommitAuthor), lines added and
// deleted, and the file's path at that commit (relative to the wiki;
// another before a rename).
type GitEntry struct {
	Sha, Date, Rel, Time, Msg, Author string
	CommitMark                        // whether an assistant wrote it, which, and where its text is from
	Added, Deleted                    int
	Path                              string
	created                           bool   // the commit made the file (GitLog asks whether by a rename)
	movedFrom                         string // the file's path in another place, which the commit moved it from (GitLog): where its history starts
}

// followMost: how many renames a file's history (GitLog) follows back.
const followMost = 100

// GitLog: the commits of a file, newest first, across renames; max 0: all.
// As git log --follow has them, but without it: --follow walks the whole
// history and compares every commit's files (2 s for a page at 200,000
// commits), where a log of one path asks the commit-graph's filters which
// commits touched it (0.1 s; WriteGraph in package gitrepo). So the path's
// own log is read, and where a commit created the file (--raw's A) git is
// asked whether that commit renamed another to it (renamedTo); the newest
// such commit ends what is the file's, and its history goes on under the
// old name from the commit before. A creation that is no rename (a page
// deleted and made again) goes on under the same name, as --follow does,
// and so does a rename from another place (OnePast): a page's history
// doesn't cross spaces, so in the one it entered it starts with the move
// (marked movedFrom), and what it was before is the old name's, read
// there. A page moved away and back reads its stretches in this place.
func (wk *Wiki) GitLog(path string, max int) []GitEntry {
	if !wk.Cfg.GitEnabled {
		return nil
	}
	rel, ok := wk.WikiRel(path)
	if !ok {
		return nil
	}
	var entries []GitEntry
	from, name := "HEAD", rel
	for hops := 0; ; hops++ {
		args := []string{"log"}
		if max > 0 {
			args = append(args, "-n", strconv.Itoa(max-len(entries)))
		}
		args = append(args, "-z", "--raw", "--numstat", "--date=format-local:%Y-%m-%d %H:%M",
			"--format=\x1e%H\x1f%as\x1f%ar\x1f%ad\x1f%an\x1f"+markFormat+"\x1f%s", from, "--", name)
		got := wk.parseFileLog(wk.RunGit(args...).Stdout, name)
		cut, old := -1, ""
		for i := range got {
			if !got[i].created {
				continue
			}
			if added, deleted, src, ok := wk.renamedTo(got[i].Sha, name); ok {
				if !wk.OnePast(src, name) {
					got[i].movedFrom = src
					continue
				}
				got[i].Added, got[i].Deleted = added, deleted
				cut, old = i, src
				break
			}
		}
		if cut < 0 {
			return append(entries, got...)
		}
		entries = append(entries, got[:cut+1]...)
		if (max > 0 && len(entries) >= max) || hops == followMost {
			return entries
		}
		from, name = got[cut].Sha+"^", old
	}
}

// parseFileLog: GitLog's records of the file rel (git log -z --raw
// --numstat with GitLog's format).
func (wk *Wiki) parseFileLog(out, rel string) []GitEntry {
	var entries []GitEntry
	for _, record := range LogRecords(out) {
		parts := strings.SplitN(record.Head, "\x1f", 8)
		if len(parts) != 8 {
			continue
		}
		e := GitEntry{Sha: parts[0], Date: parts[1], Rel: parts[2], Time: parts[3], Author: wk.CommitAuthor(parts[4]),
			Msg: parts[7], CommitMark: commitMarkOf(parts[5], parts[6]), Path: rel}
		// --raw: ":100644 100644 <sha> <sha> M" and the name, a field each
		// (A: the commit made the file); --numstat: "added\tdeleted\tname".
		// A log of one path: no rename in it.
		for i := 0; i < len(record.Fields); i++ {
			field := record.Fields[i]
			if strings.HasPrefix(field, ":") {
				f := strings.Fields(field)
				e.created = e.created || (len(f) > 0 && strings.HasPrefix(f[len(f)-1], "A"))
				i++ // its name
				continue
			}
			if cols := strings.SplitN(field, "\t", 3); len(cols) == 3 {
				if n, err := strconv.Atoi(cols[0]); err == nil {
					e.Added += n
				}
				if n, err := strconv.Atoi(cols[1]); err == nil {
					e.Deleted += n
				}
			}
		}
		entries = append(entries, e)
	}
	return entries
}

// renamedTo: whether commit sha made rel by renaming another file (git's
// rename detection, as --follow uses it, on that one commit), which, and the
// lines the rename added and deleted.
func (wk *Wiki) renamedTo(sha, rel string) (added, deleted int, old string, ok bool) {
	r := wk.RunGit("diff-tree", "-M", "-r", "--numstat", "-z", sha)
	if r.Code != 0 {
		return 0, 0, "", false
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
			return added, deleted, src, true
		}
	}
	return 0, 0, "", false
}

// LogEntry is a commit of the wiki: sha, time (YYYY-MM-DD HH:MM), how long
// ago, message, author (CommitAuthor) and the files it changed (relative
// to the wiki) and what it did to each (Kinds, a letter a file: A added, M
// changed, D deleted; a rename is a D and an A); Hidden: how many more it
// changed that see didn't take, hidden those files (for HideNames);
// outside: the files it changed that the log's paths didn't ask for, which
// are no part of Files or Hidden (for HideNames too, and for what is asked
// of the whole commit: WikiChanges, UndoOffers).
type LogEntry struct {
	Sha, Time, Rel, Msg, Author string
	At                          int64 // when it was committed (unix seconds)
	CommitMark                        // whether an assistant wrote it, which, and where its text is from
	taskMark                          // which tasks it says it changed
	Files                       []string
	Kinds                       string
	Hidden                      int
	hidden, Outside             []FileChange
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
// of them is left out, as is one keep refuses (nil: none; it is given the
// commit with the files see took); git is asked for more until limit are found, twice
// as many each time (each call walks the history from the start again, so
// a fixed batch would cost quadratic time on a long history where see
// and keep take few commits).
func (wk *Wiki) GitLogAll(since string, paths []string, limit int, see func(sha, path string) bool, keep func(LogEntry) bool) []LogEntry {
	if !wk.Cfg.GitEnabled {
		return nil
	}
	batch := limit
	if see != nil || keep != nil {
		batch = max(2*limit, 50)
	}
	asked := PathsOf(paths)
	var entries []LogEntry
	for skip := 0; len(entries) < limit; skip, batch = skip+batch, 2*batch {
		args := []string{"log", "-z", "-n", strconv.Itoa(batch), "--skip", strconv.Itoa(skip), "--name-status", "--no-renames",
			"--date=format-local:%Y-%m-%d %H:%M", "--format=\x1e%H\x1f%ad\x1f%ar\x1f%an\x1f%ct\x1f" + markFormat + "\x1f" + tasksFormat + "\x1f%s"}
		if since != "" {
			args = append(args, "--since="+since+" 00:00")
		}
		if len(paths) > 0 {
			args = append(append(args, "--full-diff", "--"), paths...)
		}
		records := LogRecords(wk.RunGit(args...).Stdout)
		for _, record := range records {
			parts := strings.SplitN(record.Head, "\x1f", 10)
			if len(parts) != 10 {
				continue
			}
			e := LogEntry{Sha: parts[0], Time: parts[1], Rel: parts[2], Author: wk.CommitAuthor(parts[3]), Msg: parts[9],
				CommitMark: commitMarkOf(parts[5], parts[6]), taskMark: taskMarkOf(parts[7], parts[8])}
			e.At, _ = strconv.ParseInt(parts[4], 10, 64)
			for i := 0; i+1 < len(record.Fields); i += 2 {
				kind, n := record.Fields[i], record.Fields[i+1]
				switch {
				case n == "" || kind == "":
				case !asked.Takes(n):
					e.Outside = append(e.Outside, FileChange{n, kind[0]})
				case see == nil || see(e.Sha, n):
					e.Files = append(e.Files, n)
					e.Kinds += kind[:1]
				default:
					e.Hidden++
					e.hidden = append(e.hidden, FileChange{n, kind[0]})
				}
			}
			if (see == nil || len(e.Files) > 0) && (keep == nil || keep(e)) {
				entries = append(entries, e)
			}
		}
		if len(records) < batch {
			break
		}
	}
	return entries[:min(limit, len(entries))]
}

// pathSet: the paths of a log (GitLogAll) to hold a commit's files against,
// as git matches a literal pathspec: each path as path.Clean leaves it, and
// whether it takes a folder only, which is what a "/" after it says ("solo/"
// is no file named solo; "solo" is the file or what is in the folder).
type pathSet map[string]bool

// PathsOf: the paths as a set, each cleaned once.
func PathsOf(paths []string) pathSet {
	set := pathSet{}
	for _, p := range paths {
		clean, folderOnly := path.Clean(p), strings.HasSuffix(p, "/")
		if was, ok := set[clean]; !ok || was {
			set[clean] = folderOnly
		}
	}
	return set
}

// Takes: the file (relative to the wiki) is one of the paths or in one
// that is a folder: the file and each folder around it, looked up; no
// paths take every file.
func (s pathSet) Takes(file string) bool {
	if len(s) == 0 {
		return true
	}
	if folderOnly, ok := s[file]; ok && !folderOnly {
		return true
	}
	for i := strings.LastIndexByte(file, '/'); i > 0; i = strings.LastIndexByte(file[:i], '/') {
		if _, ok := s[file[:i]]; ok {
			return true
		}
	}
	_, all := s["."]
	return all
}

// FileChange: a file a commit changed (relative to the wiki) and how: 'A'
// added, 'M' changed, 'D' deleted.
type FileChange struct {
	Path string
	Kind byte
}

// CommitOf: the commit a version names (a sha or its start), whole, and
// what it says it did (CommitWhat: its first line, an assistant's without
// its mark); false for none.
func (wk *Wiki) CommitOf(version string) (sha, what string, ok bool) {
	if !ShaRE.MatchString(version) {
		return "", "", false
	}
	r := wk.RunGit("log", "-n", "1", "--format=%H\x1f"+markFormat+"\x1f%s", version+"^{commit}", "--")
	parts := strings.SplitN(strings.TrimRight(r.Stdout, "\n"), "\x1f", 4)
	if r.Code != 0 || len(parts) != 4 || !ShaRE.MatchString(parts[0]) {
		return "", "", false
	}
	return parts[0], CommitWhat(parts[3], commitMarkOf(parts[1], parts[2])), true
}

// commitChanges: every file the commit changed, with how (a rename is a
// deletion and an addition; a merge changed none).
func (wk *Wiki) commitChanges(sha string) []FileChange {
	r := wk.RunGit("diff-tree", "--root", "--no-commit-id", "-r", "--name-status", "--no-renames", "-z", sha)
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

// commitsChanges: the files each of the commits shas changed, by sha, from
// one git (diff-tree --stdin; -z: a commit's sha, then each file's letter
// and name): of a merge those it changed against each of its parents
// (-m), each file once. A commit git didn't answer for (a failed call, an
// empty commit) has none: its files aren't known, and whoever asks what
// it says is told in Zonewiki's words (pastSeer.split).
func (wk *Wiki) commitsChanges(shas []string) map[string][]FileChange {
	out := map[string][]FileChange{}
	if len(shas) == 0 {
		return out
	}
	r := wk.RunGitIn(GitTimeout, strings.Join(shas, "\n")+"\n", "diff-tree", "--stdin", "--root", "-m", "-r", "--name-status", "--no-renames", "-z")
	if r.Code != 0 {
		return out
	}
	parts := strings.Split(r.Stdout, "\x00")
	sha := ""
	listed := map[string]map[string]bool{} // by sha, its files listed
	for i := 0; i < len(parts); i++ {
		switch p := strings.TrimSpace(parts[i]); {
		case p == "":
		case ShaRE.MatchString(p) && len(p) >= 40:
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
func (wk *Wiki) lastCommitsOf(rel string, n int) []string {
	return strings.Fields(wk.RunGit("log", "-n", strconv.Itoa(n), "--format=%H", "--", rel).Stdout)
}

// fileHistory: the commits that changed each file since a commit, as
// lastCommitsOf asks them file by file, in one git log: an undo of an
// import asks for thousands of files, a git process each otherwise.
type fileHistory map[string][]string

// historySince: for every file, the commits from oldest (it included) to
// HEAD that changed it, newest first. A file's lastCommitsOf(rel, n) is
// its first n here as long as every commit asked about is in the range;
// ok false when the range holds a merge, which a log limited to a path
// simplifies and a plain one doesn't: then ask file by file (of).
func (wk *Wiki) historySince(oldest string) (fileHistory, bool) {
	args := []string{"log", "-z", "--name-only", "--no-renames", "--format=%x1e%H %P", "HEAD"}
	if parent := wk.RunGit("rev-parse", "--verify", "-q", oldest+"^"); parent.Code == 0 {
		args = append(args, "--not", strings.TrimSpace(parent.Stdout))
	}
	r := wk.RunGit(args...)
	if r.Code != 0 {
		return nil, false
	}
	h := fileHistory{}
	for _, record := range LogRecords(r.Stdout) {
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

// of: the last n commits that changed rel, as lastCommitsOf gives them;
// a nil history asks git.
func (h fileHistory) of(wk *Wiki, rel string, n int) []string {
	if h == nil {
		return wk.lastCommitsOf(rel, n)
	}
	last := h[rel]
	return last[:min(n, len(last))]
}

// oldestCommit: of commits on HEAD's line, the one furthest from HEAD.
func (wk *Wiki) oldestCommit(shas []string) string {
	oldest, far := "", -1
	for _, sha := range shas {
		if n, err := strconv.Atoi(strings.TrimSpace(wk.RunGit("rev-list", "--count", sha+"..HEAD").Stdout)); err == nil && n > far {
			oldest, far = sha, n
		}
	}
	return oldest
}

// uncommittedSet: the files (relative to the wiki) git status calls
// changed, in one call, as IsUncommitted asks for one file.
func (wk *Wiki) uncommittedSet() map[string]bool {
	set := map[string]bool{}
	for _, f := range wk.GitUncommittedFiles() {
		set[f.Filepath] = true
	}
	return set
}

// recentCommits: the wiki's latest commits as Changes asks them whether
// something was changed again (UndoOffers): files, for each file they
// changed, those of them that did, newest first; tasks, the tasks each
// names (its taskMark), by sha.
type recentCommits struct {
	Files map[string][]string
	tasks map[string]taskMark
}

// LatestCommits: the wiki's n latest commits, as recentCommits.
func (wk *Wiki) LatestCommits(n int) recentCommits {
	out := recentCommits{Files: map[string][]string{}, tasks: map[string]taskMark{}}
	r := wk.RunGit("log", "-z", "-n", strconv.Itoa(n), "--name-only", "--no-renames", "--format=%x1e%H\x1f"+tasksFormat)
	for _, record := range LogRecords(r.Stdout) {
		sha, rest, _ := strings.Cut(record.Head, "\x1f")
		ids, more, _ := strings.Cut(rest, "\x1f")
		out.tasks[sha] = taskMarkOf(ids, more)
		for _, name := range record.Fields {
			if name != "" {
				out.Files[name] = append(out.Files[name], sha)
			}
		}
	}
	return out
}

// newestFirst: where each of the wiki's n latest commits stands among
// them, newest first, children before their parents (--topo-order: commits
// of one second are in their order too).
func (wk *Wiki) newestFirst(n int) map[string]int {
	at := map[string]int{}
	for i, sha := range strings.Fields(wk.RunGit("rev-list", "--topo-order", "-n", strconv.Itoa(n), "HEAD", "--").Stdout) {
		at[sha] = i
	}
	return at
}

// IsUncommitted: the file differs from its last commit (or was never
// committed): edits auto-saved by the editor, or made on disk.
func (wk *Wiki) IsUncommitted(path string) bool {
	if !wk.Cfg.GitEnabled {
		return false
	}
	rel, ok := wk.WikiRel(path)
	if !ok {
		return false
	}
	r := wk.RunGit("status", "--porcelain", "--", rel)
	return r.Code == 0 && strings.TrimSpace(r.Stdout) != ""
}

// A pattern search (GrepPages) gets far less time than other git calls: a
// pattern that backtracks badly is killed, instead of a whole minute of work.
var GrepTimeout = 10 * time.Second

// grepPerl: whether this git has Perl-style patterns (grep -P, built with
// PCRE); else GrepPages uses extended regexes (-E). Found out on the first
// search.
var grepPerl struct {
	sync.Mutex
	known, perl bool
}

// globEscapeRE: what a pathspec with glob magic reads as a wildcard, or as
// its escape, in a folder's name.
var globEscapeRE = regexp.MustCompile(`[*?\[\]\\]`)

// GrepHit is a line of a page that matched.
type GrepHit struct {
	Slug   string
	Number int
	Line   string
}

// grepSpecs: what git grep is told to read for user (GrepPages), as
// pathspecs: the folders of seenFolders, Zonewiki's own (_…, .…) left out
// below them too, and at the wiki's top its pages but those user doesn't
// see (unseenAtTop: with users a page named spaces, private or groups is
// no one's). The pathspecs are patterns (package gitrepo takes paths
// literally): git's, since Zonewiki wrote them, a name escaped.
func (wk *Wiki) grepSpecs(user Asker) []string {
	specs := []string{":(exclude,glob)**/_*/**", ":(exclude,glob)**/.*/**"}
	for _, folder := range wk.seenFolders(user) {
		if folder == "" {
			specs = append(specs, ":(glob)*.md")
			for _, name := range wk.unseenAtTop(user) {
				specs = append(specs, ":(exclude,glob)"+globEscapeRE.ReplaceAllString(name, `\$0`))
			}
		} else {
			specs = append(specs, ":(glob)"+globEscapeRE.ReplaceAllString(folder, `\$0`)+"/**/*.md")
		}
	}
	return specs
}

// GrepPages: every line of every page user sees matching a regex, in file
// order. git matches (git grep --no-index, so pages not yet committed count
// too) in its own process, which a timeout can kill. Without git, the
// pattern is matched as plain text. A pattern git refuses (bad syntax)
// or that takes too long is a refusal.
//
// The regex never reads a file user may not see: git is given only the
// folders of seenFolders and the pages at the top user sees (grepSpecs).
// Hits it doesn't return still tell: a pattern that gives up on a line
// holding a word (PCRE's match limit, or the timeout) is an error only
// where that word is, so a search over everything, its hits filtered
// after, read other users' pages a guess at a time.
func (wk *Wiki) GrepPages(user Asker, pattern string, ignoreCase bool) ([]GrepHit, error) {
	slugs := wk.VisibleSlugs(user)
	var hits []GrepHit
	if !wk.Cfg.GitEnabled {
		needle := pattern
		if ignoreCase {
			needle = strings.ToLower(pattern)
		}
		for _, p := range wk.SortedPages() {
			if !slugs[p.Slug] {
				continue
			}
			text, err := ReadText(p.Path)
			if err != nil {
				continue
			}
			for n, line := range mdtext.SplitLines(strings.ToValidUTF8(text, "\uFFFD")) {
				line = mdtext.LineBody(line)
				hay := line
				if ignoreCase {
					hay = strings.ToLower(line)
				}
				if strings.Contains(hay, needle) {
					hits = append(hits, GrepHit{p.Slug, n + 1, line})
				}
			}
		}
		return hits, nil
	}
	grepPerl.Lock()
	tries := []bool{true, false}
	if grepPerl.known {
		tries = []bool{grepPerl.perl}
	}
	grepPerl.Unlock()
	specs := wk.grepSpecs(user)
	var r GitResult
	for _, perl := range tries {
		args := []string{"grep", "--no-index", "--no-color", "-I", "-n", "-z", "-E"}
		if perl {
			args[len(args)-1] = "-P"
		}
		if ignoreCase {
			args = append(args, "-i")
		}
		r = wk.RunGitEnv(GrepTimeout, "", []string{"GIT_LITERAL_PATHSPECS=0"}, append(append(args, "-e", pattern, "--"), specs...)...)
		if r.Code == gitrepo.TimedOut {
			return nil, Refuse(msgGrepTookTooLong, int(GrepTimeout.Seconds()))
		}
		if perl && r.Code != 0 && r.Code != 1 && strings.Contains(r.Stderr, "PCRE") {
			continue // this git has no -P: extended regexes instead
		}
		grepPerl.Lock()
		grepPerl.known, grepPerl.perl = true, perl
		grepPerl.Unlock()
		break
	}
	if r.Code != 0 && r.Code != 1 {
		// What is wrong with the pattern itself is the asker's to hear
		// ("-e option, '(': missing closing parenthesis"); anything else
		// (the regex giving up on a line) only that it failed.
		stderr := strings.TrimSpace(r.Stderr)
		if msg, ok := strings.CutPrefix(stderr, "fatal: -e option, "); ok {
			return nil, Refuse(msgGrepBadPattern, msg)
		}
		Logf("git grep failed (%d): %s", r.Code, stderr)
		return nil, Refuse(msgGrepTooHard)
	}
	for _, row := range mdtext.SplitLines(strings.ToValidUTF8(r.Stdout, "\uFFFD")) {
		parts := strings.SplitN(mdtext.LineBody(row), "\x00", 3)
		if len(parts) != 3 {
			continue
		}
		n, err := strconv.Atoi(parts[1])
		slug, ok := strings.CutSuffix(filepath.ToSlash(parts[0]), ".md")
		if err == nil && ok && slugs[slug] { // pages only: not _assets/, _tasks/, …
			hits = append(hits, GrepHit{slug, n, parts[2]})
		}
	}
	return hits, nil
}

// GitShow: a file as a commit has it (ok false when it hasn't).
func (wk *Wiki) GitShow(sha, path string) (string, bool) {
	rel, ok := wk.WikiRel(path)
	if !ok {
		return "", false
	}
	r := wk.RunGit("show", sha+":"+rel)
	return r.Stdout, r.Code == 0
}

// gitBlob: the file rel (relative to the wiki) as a commit has it, byte
// for byte (ok false when it hasn't): an upload put back as it was. Not
// GitShow, which reads text and makes its line ends "\n", which would
// change a picture's bytes.
func (wk *Wiki) gitBlob(sha, rel string) ([]byte, bool) {
	var buf bytes.Buffer
	failed := false
	r := wk.WikiRepo().Stream(context.Background(), gitrepo.Call{Timeout: GitTimeout}, func(out io.Reader) bool {
		_, err := io.Copy(&buf, out)
		failed = err != nil
		return false
	}, "cat-file", "blob", sha+":"+rel)
	return buf.Bytes(), r.Code == 0 && !failed
}

// RelativeTime: "2 days ago".
func (wk *Wiki) RelativeTime(t time.Time) string {
	seconds := int(wk.Now().Sub(t).Seconds())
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

// UncommittedFile is a file with uncommitted changes (modified, added,
// deleted, untracked): its path in the wiki, and for a page its slug and
// title; mtime and rel are empty for a deleted file.
type UncommittedFile struct {
	Slug, Title, Filepath, Mtime, Rel string
}

// GitUncommittedFiles: -z, so paths come unquoted (a name with a space or
// an umlaut). Only under the given paths (relative to the wiki), if any.
func (wk *Wiki) GitUncommittedFiles(under ...string) []UncommittedFile {
	if !wk.Cfg.GitEnabled {
		return nil
	}
	args := []string{"status", "--porcelain", "-z", "--untracked-files=all"}
	if len(under) > 0 {
		args = append(append(args, "--"), under...)
	}
	r := wk.RunGit(args...)
	fields := strings.Split(r.Stdout, "\x00")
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
		if st, err := os.Stat(filepath.Join(wk.Cfg.Data, fp)); err == nil {
			f.Mtime, f.Rel = st.ModTime().Format("2006-01-02"), wk.RelativeTime(st.ModTime())
		}
		files = append(files, f)
	}
	return files
}

// CommitMessage: the message for committing a file from the uncommitted list.
func CommitMessage(fp string) string {
	if strings.HasSuffix(fp, ".md") {
		return "Save " + strings.TrimSuffix(fp, ".md")
	}
	return "Update " + fp
}

// gitDiff: what a commit changed in a file; also: its name before the
// commit, when the commit renamed it, so the rename is seen as one.
func (wk *Wiki) gitDiff(sha string, paths ...string) (string, bool) {
	args := []string{"show", "--format=", "--patch", "-M", sha, "--"}
	seen := map[string]bool{}
	for _, p := range paths {
		rel, ok := wk.WikiRel(p)
		if !ok {
			return "", false
		}
		if !seen[rel] {
			seen[rel] = true
			args = append(args, rel)
		}
	}
	r := wk.RunGit(args...)
	return strings.TrimSpace(r.Stdout), r.Code == 0
}

// GitDiffRange: what changed in a page from the commit from to the commit
// to, as one patch: its file then (fromPath) against its file now
// (toPath), which a rename in between makes two names.
func (wk *Wiki) GitDiffRange(from, to, fromPath, toPath string) (string, bool) {
	a, ok := wk.WikiRel(fromPath)
	b, ok2 := wk.WikiRel(toPath)
	if !ok || !ok2 {
		return "", false
	}
	args := []string{"diff", "-M", from, to, "--", a}
	if b != a {
		args = append(args, b)
	}
	r := wk.RunGit(args...)
	return strings.TrimSpace(r.Stdout), r.Code == 0
}

// UncommittedEntries: the uncommitted files, a page's with its slug and title.
func (wk *Wiki) UncommittedEntries() []UncommittedFile {
	files := wk.GitUncommittedFiles()
	for i, f := range files {
		if strings.HasSuffix(f.Filepath, ".md") && !strings.HasPrefix(f.Filepath, "_assets") {
			f.Slug = strings.TrimSuffix(f.Filepath, ".md")
			// Its title from the page SafePath opens: not through a symlink,
			// whose target may be a page the list's reader doesn't see.
			if p := wk.SafePath(f.Slug); p == "" {
				f.Title = mdtext.SlugDisplayName(f.Slug)
			} else if text, err := ReadText(p); err == nil {
				f.Title = mdtext.PageTitle(text, f.Slug)
			} else {
				f.Title = mdtext.SlugDisplayName(f.Slug)
			}
			files[i] = f
		}
	}
	return files
}

// DeletedPage is a page in git history but not on disk.
type DeletedPage struct {
	Slug, Title, Sha, Date string
	parent                 string // the commit before the deletion, which has the page's last text
	// to: the page the commit Sha renamed it to ("" for a delete): a move
	// to another place is a delete in the place it left, a rename inside
	// one place none (movedOut), and hides no older delete of the name.
	to string
}

// movedOut: the page p went away from its place: deleted, or renamed into
// another place, as the history reads the two names (HistoryPlaceOf: a
// page of private/<user>/ that became spaces/~<user>/ stayed with its
// user); judged as it is asked, so a change of the users counts at once.
func (wk *Wiki) movedOut(p DeletedPage) bool {
	return p.to == "" || wk.HistoryPlaceOf(p.Slug) != wk.HistoryPlaceOf(p.to)
}

// ListDeletedPages: the deleted pages (not on disk now), newest deletion
// first; a page moved to another place is deleted in the one it left
// (movedOut).
func (wk *Wiki) ListDeletedPages() []DeletedPage {
	if !wk.Cfg.GitEnabled {
		return nil
	}
	head := strings.TrimSpace(wk.RunGit("rev-parse", "--verify", "-q", "HEAD").Stdout)
	if head == "" {
		return nil
	}
	wk.deletions.Lock()
	defer wk.deletions.Unlock()
	if wk.deletions.wiki != wk.Cfg.Data {
		wk.deletions.wiki, wk.deletions.head, wk.deletions.pages, wk.deletions.titles = wk.Cfg.Data, "", nil, nil
	}
	if head != wk.deletions.head {
		since := head
		if wk.deletions.head != "" && wk.RunGit("merge-base", "--is-ancestor", wk.deletions.head, head).Code == 0 {
			since = wk.deletions.head + ".." + head
		}
		newer, ok := wk.readDeletions(since)
		if !ok {
			return nil
		}
		if since == head { // the first look, or a history that was rewritten
			wk.deletions.pages = nil
		}
		// A name deleted in what is new has nothing older to keep; one only
		// renamed there keeps its older events behind the new.
		taken := map[string]bool{}
		for _, p := range newer {
			taken[p.Slug] = taken[p.Slug] || p.to == ""
		}
		wk.deletions.pages = append(newer, slices.DeleteFunc(wk.deletions.pages, func(p DeletedPage) bool { return taken[p.Slug] })...)
		wk.deletions.head = head
	}
	existing := wk.SlugSet()
	var out []DeletedPage
	listed := map[string]bool{}
	for _, p := range wk.deletions.pages {
		// A name's newest event that took a page out of its place: a rename
		// inside it hides nothing older than itself.
		if !existing[p.Slug] && !listed[p.Slug] && wk.movedOut(p) {
			listed[p.Slug] = true
			out = append(out, p)
		}
	}
	wk.addDeletedTitles(out)
	return out
}

// readDeletions: the pages deleted or renamed in the commits of revs
// (git log's range, renames found as git finds them), newest first, each
// slug's renames down to its latest deletion and that deletion, with the
// commit before each (DeletedPage.parent: its tree has the last text) and,
// for a rename, the name it went to (DeletedPage.to): whether a rename
// left the page's place is asked as the list is (movedOut), which lists a
// slug's newest event that did. The same walk of the history as deletions
// alone took: git finds the renames to tell them from deletions either way.
func (wk *Wiki) readDeletions(revs string) ([]DeletedPage, bool) {
	r := wk.RunGit("log", "-M", "--diff-filter=DR", "--format=%x1e%H\t%P\t%as", "--name-status", "-z", revs)
	if r.Code != 0 {
		return nil, false
	}
	deleted := map[string]bool{}
	var out []DeletedPage
	for _, record := range LogRecords(r.Stdout) {
		sha, parent, date := deletionCommit(record.Head)
		if parent == "" {
			continue
		}
		// -z --name-status: a status, then its path, or a rename's two.
		for f := record.Fields; len(f) >= 2; {
			name, to := f[1], ""
			if strings.HasPrefix(f[0], "R") && len(f) >= 3 {
				to, f = f[2], f[3:]
			} else {
				f = f[2:]
			}
			if !strings.HasSuffix(name, ".md") || strings.HasPrefix(name, ".") {
				continue
			}
			slug := strings.TrimSuffix(name, ".md")
			if deleted[slug] || !deletedPageName(slug) {
				continue
			}
			deleted[slug] = to == ""
			out = append(out, DeletedPage{Slug: slug, Sha: sha, Date: date, parent: parent, to: strings.TrimSuffix(to, ".md")})
		}
	}
	return out, true
}

// deletedPageName: slug, a deleted file's path without .md, names a page
// as the wiki's walk finds pages (walkPages): every part of it a page's,
// no folder of it hidden or beginning with "_" (an upload's folder, a
// task's files' at the top and in every space), a user's mark only where
// it may be. Anything else git holds as .md is no page Deleted Pages lists
// or brings back.
func deletedPageName(slug string) bool {
	parts := strings.Split(slug, "/")
	for i, part := range parts {
		if !pagePart(part) || i < len(parts)-1 && (strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".")) {
			return false
		}
	}
	return UserMarkPlaced(slug)
}

// addDeletedTitles gives each page its title as its last version has it
// (DeletedTitle), those not known yet asked of git in one call; under
// deletions' lock.
func (wk *Wiki) addDeletedTitles(pages []DeletedPage) {
	if wk.deletions.titles == nil {
		wk.deletions.titles = map[string]string{}
	}
	var ask []string
	for _, p := range pages {
		// A name with a line break can't be asked in a batch (a line a name).
		if _, ok := wk.deletions.titles[p.parent+":"+p.Slug]; !ok && !strings.ContainsAny(p.Slug, "\n\r") {
			ask = append(ask, p.parent+":"+p.Slug+".md")
		}
	}
	if len(ask) > 0 {
		// cat-file --batch: "<sha> blob <size>\n<content>\n" an object, "<name> missing\n" for none.
		out := wk.RunGitIn(GitTimeout, strings.Join(ask, "\n")+"\n", "cat-file", "--batch").Stdout
		for _, name := range ask {
			key := strings.TrimSuffix(name, ".md")
			line, rest, _ := strings.Cut(out, "\n")
			f := strings.Fields(line)
			size, err := 0, error(nil)
			if len(f) == 3 && f[1] == "blob" {
				size, err = strconv.Atoi(f[2])
			}
			if len(f) != 3 || f[1] != "blob" || err != nil || size > len(rest) {
				wk.deletions.titles[key] = ""
				out = rest
				continue
			}
			_, slug, _ := strings.Cut(key, ":")
			wk.deletions.titles[key] = mdtext.PageTitle(rest[:size], slug)
			out = strings.TrimPrefix(rest[size:], "\n")
		}
	}
	for i := range pages {
		if t := wk.deletions.titles[pages[i].parent+":"+pages[i].Slug]; t != "" {
			pages[i].Title = t
		} else {
			pages[i].Title = mdtext.SlugDisplayName(pages[i].Slug)
		}
	}
}

// deletionCommit: a commit as "%H\t%P\t%as" reads: its sha, its first
// parent ("" for none) and its day.
func deletionCommit(line string) (sha, parent, date string) {
	parts := strings.SplitN(line, "\t", 3)
	if len(parts) > 1 {
		if ps := strings.Fields(parts[1]); len(ps) > 0 {
			parent = ps[0]
		}
	}
	if len(parts) > 2 {
		date = parts[2]
	}
	return parts[0], parent, date
}

// LastDeletion: what Deleted Pages lists for the page slug: the newest
// commit that took a page of that name out of its place (sha: deleted it,
// or moved it to another place; a rename inside one is passed by,
// movedOut), the commit before it (which has its last text) and the day;
// ok false when git has none, for a name of no page (deletedPageName),
// and for user where the history doesn't give them that last text
// (CanSeeInHistoryAt), as for a name that never had a page. A log of the
// one file sees every rename away as a deletion: each is asked what it
// renamed the file to, newest first, until one left the place.
func (wk *Wiki) LastDeletion(user Asker, slug string) (sha, parent, date string, ok bool) {
	rel := slug + ".md"
	if !wk.Cfg.GitEnabled || strings.ContainsAny(rel, "\n\r") || !deletedPageName(slug) || !wk.CanSeeInHistory(user, rel) {
		return "", "", "", false
	}
	r := wk.RunGit("--literal-pathspecs", "log", "--format=%H\t%P\t%as", "--diff-filter=D", "--", rel)
	if r.Code != 0 {
		return "", "", "", false
	}
	for _, line := range strings.Split(strings.TrimSpace(r.Stdout), "\n") {
		if sha, parent, date = deletionCommit(line); parent != "" && wk.movedOut(DeletedPage{Slug: slug, to: wk.wentTo(rel, sha)}) {
			return sha, parent, date, wk.CanSeeInHistoryAt(user, rel, parent)
		}
	}
	return "", "", "", false
}

// DeletedVersion: the page slug that the commit sha took out of its
// place (deleted it, or moved it to another place: movedOut, as Deleted
// Pages has it), as it was last: its last version before sha (the newest
// commit before sha that changed its file) and that version's text. The
// file at that name, read at the name, so a version of that place alone;
// whatever the page's history (PageLog) follows to under another name.
// Only a version user may read in the history (CanSeeInHistoryAt), as
// PageLog gives none other, asked of the path before git is: who writes
// the name now may still not read every version git holds there. ok
// false when sha took no page of that name out of its place, or for a
// version user may not read.
func (wk *Wiki) DeletedVersion(user Asker, slug, sha string) (version, text string, ok bool) {
	rel := slug + ".md"
	if !wk.Cfg.GitEnabled || !ShaRE.MatchString(sha) || strings.ContainsAny(rel, "\n\r") || !deletedPageName(slug) || !wk.CanSeeInHistory(user, rel) ||
		wk.RunGit("cat-file", "-e", sha+":"+rel).Code == 0 || wk.RunGit("cat-file", "-e", sha+"^:"+rel).Code != 0 ||
		!wk.movedOut(DeletedPage{Slug: slug, to: wk.wentTo(rel, sha)}) {
		return "", "", false
	}
	r := wk.RunGit("--literal-pathspecs", "log", "-1", "--format=%H", sha+"^", "--", rel)
	if version = strings.TrimSpace(r.Stdout); r.Code != 0 || version == "" || !wk.CanSeeInHistoryAt(user, rel, version) {
		return "", "", false
	}
	show := wk.RunGit("show", version+":"+rel)
	return version, show.Stdout, show.Code == 0
}

// wentTo: the page the file rel went to in the commit sha, as git
// finds renames in it against its first parent (as readDeletions reads
// them): "" when sha deleted it, or didn't take it away.
func (wk *Wiki) wentTo(rel, sha string) string {
	r := wk.RunGit("diff-tree", "-M", "-r", "--name-status", "-z", sha+"^", sha)
	f := strings.Split(strings.TrimSuffix(r.Stdout, "\x00"), "\x00")
	for len(f) >= 2 {
		if strings.HasPrefix(f[0], "R") && len(f) >= 3 {
			if f[1] == rel {
				return strings.TrimSuffix(f[2], ".md")
			}
			f = f[3:]
		} else {
			f = f[2:]
		}
	}
	return ""
}

// DeletedTitle: a deleted page's title as its last version (at parent)
// has it, read only where the history gives user that version
// (CanSeeInHistoryAt); its name's otherwise.
func (wk *Wiki) DeletedTitle(user Asker, parent, slug string) string {
	if wk.CanSeeInHistoryAt(user, slug+".md", parent) {
		if r := wk.RunGit("show", parent+":"+slug+".md"); r.Code == 0 {
			return mdtext.PageTitle(r.Stdout, slug)
		}
	}
	return mdtext.SlugDisplayName(slug)
}

// ReadsDeleted: user may read the page p of Deleted Pages in the history
// as it was last (CanSeeInHistoryAt of its last version, whose title the
// list shows): the list shows no other.
func (wk *Wiki) ReadsDeleted(user Asker, p DeletedPage) bool {
	return wk.CanSeeInHistoryAt(user, p.Slug+".md", p.parent)
}

var (
	editedRE   = regexp.MustCompile(`^(?:Update|Save) \S+$`)
	createdRE  = regexp.MustCompile(`^Create \S+$`)
	deletedRE  = regexp.MustCompile(`^Delete \S+$`)
	renamedRE  = regexp.MustCompile(`^Rename (\S+) to (\S+)$`)
	promotedRE = regexp.MustCompile(`^Promote (\S+) to (\S+)$`)
	appendedRE = regexp.MustCompile(`^Append (\S+) to (\S+)$`)
	restoredRE = regexp.MustCompile(`^Restore \S+ to ([0-9a-f]{7,40})$`)
	undoneRE   = regexp.MustCompile(`^Undo ([0-9a-f]{7,40}): `)
	undoneNRE  = regexp.MustCompile(`^Undo (\d+) changes: `)
)

// VersionLabel: what a commit did to the page, in words: Zonewiki's own commit
// messages read alike in a list, so they are named by kind; others as written.
func VersionLabel(e GitEntry, entries []GitEntry) string {
	msg := CommitWhat(e.Msg, e.CommitMark)
	switch {
	case editedRE.MatchString(msg):
		return "Edited"
	case createdRE.MatchString(msg):
		return "Created"
	case deletedRE.MatchString(msg):
		return "Deleted"
	case msg == "Initial import":
		return "Imported"
	}
	if m := renamedRE.FindStringSubmatch(msg); m != nil {
		switch e.Path {
		case m[2] + ".md":
			return "Renamed from “" + m[1] + "”"
		case m[1] + ".md":
			return "Renamed to “" + m[2] + "”" // the old name's last version
		}
		return "Link updated (“" + m[1] + "” renamed)"
	}
	if m := promotedRE.FindStringSubmatch(msg); m != nil {
		switch e.Path {
		case m[2] + ".md":
			return "Moved from Notes"
		case m[1] + ".md":
			return "Moved to the wiki as “" + m[2] + "”"
		}
		return "Link updated (a note moved to the wiki)"
	}
	if m := appendedRE.FindStringSubmatch(msg); m != nil {
		switch e.Path {
		case m[2] + ".md":
			return "Note appended"
		case m[1] + ".md":
			return "Appended to “" + m[2] + "”"
		}
		return "Link updated (a note appended to a page)"
	}
	if m := restoredRE.FindStringSubmatch(msg); m != nil {
		for _, old := range entries {
			if strings.HasPrefix(old.Sha, m[1]) {
				return "Restored the version of " + old.Time
			}
		}
		return "Restored an older version"
	}
	if m := undoneRE.FindStringSubmatch(msg); m != nil {
		for _, old := range entries {
			if strings.HasPrefix(old.Sha, m[1]) {
				return "Undid the change of " + old.Time
			}
		}
		return "Undid a change"
	}
	if m := undoneNRE.FindStringSubmatch(msg); m != nil {
		return "Undid " + m[1] + " changes"
	}
	return msg
}

// VersionIndex: the entry of sha (a prefix), -1 when none.
func VersionIndex(entries []GitEntry, sha string) int {
	for i, e := range entries {
		if strings.HasPrefix(e.Sha, sha) {
			return i
		}
	}
	return -1
}

// VersionText: the text of the version sha (a prefix) of a page (path,
// its entries: PageLog): its file as that commit has it, or, for the
// commit that deleted it, the text it deleted (deleted true). ok false for
// a sha none of entries is: a version from before the page came into its
// space answers as one it never had.
func (wk *Wiki) VersionText(path string, entries []GitEntry, sha string) (text string, deleted, ok bool) {
	i := VersionIndex(entries, sha)
	if i < 0 {
		return "", false, false
	}
	at := wk.VersionPath(path, entries, sha)
	if text, ok = wk.GitShow(entries[i].Sha, at); ok {
		return text, false, true
	}
	text, ok = wk.GitShow(entries[i].Sha+"^", at)
	return text, true, ok
}

// VersionPath: the file's path at a commit: before a rename it had another name.
func (wk *Wiki) VersionPath(path string, entries []GitEntry, sha string) string {
	if i := VersionIndex(entries, sha); i >= 0 {
		return filepath.Join(wk.Cfg.Data, filepath.FromSlash(entries[i].Path))
	}
	return path
}

// VersionDiff: what the version sha of a page (path, its entries) changed.
func (wk *Wiki) VersionDiff(path string, entries []GitEntry, sha string) (string, bool) {
	paths := []string{wk.VersionPath(path, entries, sha)}
	if i := VersionIndex(entries, sha); i >= 0 && i+1 < len(entries) {
		paths = append(paths, filepath.Join(wk.Cfg.Data, filepath.FromSlash(entries[i+1].Path)))
	}
	return wk.gitDiff(sha, paths...)
}

// IsCurrent: the newest commit is what the page holds now (no edits on
// disk since, not deleted).
func (wk *Wiki) IsCurrent(path string, entries []GitEntry) bool {
	if len(entries) == 0 || !Exists(path) {
		return false
	}
	old, ok := wk.GitShow(entries[0].Sha, wk.VersionPath(path, entries, entries[0].Sha))
	text, err := ReadText(path)
	return ok && err == nil && old == text
}
