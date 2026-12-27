// One space's repository as git runs in it (Repo): the RunGit family, and
// git's arguments for a read of its own history (HistoryGit).

package spacerepo

import (
	"context"
	"path/filepath"
	"time"

	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
)

// Repo: a space's repository, as git runs in it now: its folder, the
// environment and the syncing read when it was made, so one is made for
// each operation and none is kept.
type Repo struct{ gitrepo.Repo }

// RunGit runs git in the repository. A git that can't start or times
// out counts as failed, like a git that exits non-zero.
func (r Repo) RunGit(args ...string) gitrepo.Result { return r.RunGitFor(history.GitTimeout, args...) }

// RunGitFor: RunGit with its own time limit in place of GitTimeout.
func (r Repo) RunGitFor(timeout time.Duration, args ...string) gitrepo.Result {
	return r.RunGitIn(timeout, "", args...)
}

// RunGitIn: RunGitFor with input on git's standard input ("": none).
func (r Repo) RunGitIn(timeout time.Duration, input string, args ...string) gitrepo.Result {
	return r.RunGitEnv(timeout, input, nil, args...)
}

// RunGitEnv: RunGitIn with more of git's environment (GIT_INDEX_FILE=…).
// Not under a request's context: a write goes through to its commit
// whether or not the client waits for the answer.
func (r Repo) RunGitEnv(timeout time.Duration, input string, env []string, args ...string) gitrepo.Result {
	return r.Run(context.Background(), gitrepo.Call{Timeout: timeout, Input: input, Env: env}, args...)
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
func (r Repo) RunGitPaths(paths []string, args ...string) gitrepo.Result {
	if len(paths) == 0 {
		return gitrepo.Result{}
	}
	argv, input := history.GitPathsCall(paths, args...)
	return r.RunGitIn(history.GitTimeout, input, argv...)
}

// RunGitShares: RunGit with args, "--" and the paths, as often as it
// takes for the paths to fit (for a command that reads them from nowhere
// else: status, diff, ls-files, ls-tree, log); the outputs one after the
// other, and the first failure, which ends it. No paths: git is run with
// none, as before.
func (r Repo) RunGitShares(paths []string, args ...string) gitrepo.Result {
	args = append(args[:len(args):len(args)], "--")
	var out gitrepo.Result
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

// HistoryGit: git's arguments for a read of the own history of the
// repository at dir (whether it had users, a lost pack index, adopt's
// stage), as nothing the repository says may change what it holds.
func HistoryGit(dir string) ([]string, error) {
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
