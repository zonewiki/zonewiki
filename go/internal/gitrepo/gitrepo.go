// Package gitrepo runs git in a repository: one process a call, under a
// time limit and a context, its output as text. What Zonewiki asks of git, and
// what it makes of the answers, is the callers': one repository's upkeep
// (go/internal/spacerepo), pages and commits (go/internal/gitstore), and
// which repository and when (go/internal/store).
package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
)

// TimedOut: the exit code of a git that ran out of time or was stopped (as
// the shell's timeout gives it).
const TimedOut = 124

// SyncWhole: all of the repository's own folder on disk, where r syncs
// (atomicfile.SyncTree): git syncs only packs, and no folder. For a
// repository made or added to in place, before it is taken as the wiki's.
func (r Repo) SyncWhole() error {
	if !r.Sync {
		return nil
	}
	return atomicfile.SyncTree(filepath.Join(r.Dir, ".git"))
}

// quiet: res, failed (code 1) when git said anything on stderr though it
// exited 0: a warning before a removal stops it.
func quiet(res Result) Result {
	if res.Code == 0 && strings.TrimSpace(res.Stderr) != "" {
		res.Code = 1
	}
	return res
}

// Repo is a repository's working tree.
type Repo struct {
	Dir string
	// Env: what every call in this repository adds to git's environment,
	// before a call's own (the wiki's timezone, TZ).
	Env []string
	// Sync: git syncs the packs it writes (core.fsync: syncPairs) before
	// it says it is done, as ZONE_SYNC asks (Config.Sync), and a whole
	// repository or its packs' folder can be (SyncWhole, SyncPacks).
	// Through the environment, never the repository's config, which the
	// user may share with their own git.
	Sync bool
	// syncRefs: git syncs its loose objects and refs too: for the branch
	// a repair puts back (historyMend.goBack). As it does, with Sync, in
	// each repository that isn't of the plain layout.
	syncRefs bool
	// Find: git looks for the repository itself, as it does by default:
	// from Dir up through the folders above it. Without it every call
	// names Dir's own (GIT_DIR=<Dir>/.git, GIT_WORK_TREE=<Dir>, Dir made
	// absolute), and a .git git can't read there (a garbage HEAD, an empty
	// folder) is git's "not a git repository": looking further up, git took
	// a repository around Dir for Dir's, and a wiki's reads came from it and
	// its commits and config went to it. Even a ceiling
	// (GIT_CEILING_DIRECTORIES) didn't stop that for a relative Dir, which
	// git ignores in it, or one with a ':' in its path, where git splits
	// it. For a call about another repository than Dir's own (the one a
	// folder lies in: the start's OuterRepo), one that makes it (a clone),
	// or one that names it itself (--git-dir) and asks what git makes of
	// it alone.
	Find bool
}

// env: the environment of a call in r: baseEnv, r's repository named
// (unless r is to Find it), r.Env and the call's own, a later one of a name
// winning (os/exec), and last the settings (basePairs, and syncPairs or
// syncRefPairs when r syncs), so that no Env drops one (GIT_CONFIG_COUNT=0) or puts another in
// its place. An error when Dir can't be made absolute (no working
// directory).
func (r Repo) env(call Call) ([]string, error) {
	env := slices.Clone(baseEnv)
	if !r.Find {
		dir, err := filepath.Abs(r.Dir)
		if err != nil {
			return nil, err
		}
		env = append(env, "GIT_DIR="+filepath.Join(dir, ".git"), "GIT_WORK_TREE="+dir)
	}
	env = append(append(env, r.Env...), call.Env...)
	env = slices.DeleteFunc(env, func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_CONFIG_PARAMETERS=") || strings.HasPrefix(kv, "GIT_DEFAULT_REF_FORMAT=")
	})
	pairs := basePairs
	switch {
	case r.syncRefs || r.Sync && !r.plain():
		pairs = append(slices.Clone(basePairs), syncRefPairs...)
	case r.Sync:
		pairs = append(slices.Clone(basePairs), syncPairs...)
	}
	return append(env, configEnv(pairs)...), nil
}

// Result: how a call ended. Code is git's exit code, TimedOut when it ran
// out of time or its context ended, 1 when it couldn't start.
type Result struct {
	Code           int
	Stdout, Stderr string
}

// Call: how a call runs: at most Timeout, with Input on git's stdin and
// Env after git's own environment (GIT_INDEX_FILE=…).
type Call struct {
	Timeout time.Duration
	Input   string
	Env     []string
}

// Run runs git with args in the repository. A git that can't start, runs
// out of time or is stopped with ctx counts as failed, like one that exits
// non-zero. Line ends in its output are "\n".
func (r Repo) Run(ctx context.Context, call Call, args ...string) Result {
	ctx, cancel := context.WithTimeout(ctx, call.Timeout)
	defer cancel()
	env, err := r.env(call)
	if err == nil {
		err = settingInArgs(args)
	}
	if err != nil {
		return Result{1, "", err.Error()}
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Env = r.Dir, env
	stopTogether(cmd)
	if call.Input != "" {
		cmd.Stdin = strings.NewReader(call.Input)
	}
	// A process git started (a hook, an alias) may hold its output open
	// after git is killed: stop waiting for it soon after.
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	switch ctx.Err() {
	case context.DeadlineExceeded:
		return Result{TimedOut, "", fmt.Sprintf("git timed out after %ds", int(call.Timeout.Seconds()))}
	case context.Canceled:
		return Result{TimedOut, "", "git was stopped: the request ended"}
	}
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		return Result{1, "", err.Error()}
	}
	return Result{code, newlines(stdout.String()), newlines(stderr.String())}
}

// Stream runs git as Run does, but hands its output to read as it comes
// instead of keeping it: for an answer too long to hold (the history from
// its start). When read returns true it has what it wanted, and git is
// stopped, which is no failure; Stdout is empty either way.
func (r Repo) Stream(ctx context.Context, call Call, read func(io.Reader) bool, args ...string) Result {
	ctx, cancel := context.WithTimeout(ctx, call.Timeout)
	defer cancel()
	env, err := r.env(call)
	if err == nil {
		err = settingInArgs(args)
	}
	if err != nil {
		return Result{1, "", err.Error()}
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Env = r.Dir, env
	stopTogether(cmd)
	if call.Input != "" {
		cmd.Stdin = strings.NewReader(call.Input)
	}
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return Result{1, "", err.Error()}
	}
	enough := read(out)
	if enough {
		_ = cmd.Cancel()
	} else {
		_, _ = io.Copy(io.Discard, out) // what read left, so that git ends
	}
	err = cmd.Wait()
	switch ctx.Err() {
	case context.DeadlineExceeded:
		return Result{TimedOut, "", fmt.Sprintf("git timed out after %ds", int(call.Timeout.Seconds()))}
	case context.Canceled:
		return Result{TimedOut, "", "git was stopped: the request ended"}
	}
	if enough {
		return Result{0, "", newlines(stderr.String())}
	}
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		return Result{1, "", err.Error()}
	}
	return Result{code, "", newlines(stderr.String())}
}

// newlines: s with "\n" for every line end.
func newlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}
