// What a Land does once its files are in place: the folders synced, the
// rels committed together as the Landing's user (git add, diff, commit),
// the drafts forgotten and the hook called, all under the commit lock
// (landPlaced); and the same for files written above the store
// (LandPaths: store.Landing's Paths, until B6.3 moves their last writer),
// with today's span: synced before the lock.

package gitstore

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
)

// Git: git run in the wiki's repository, as the wiki's store runs it:
// RunGitPaths with a pathspec that may be long, RunGitShares for a
// command that takes it only as arguments.
type Git interface {
	RunGit(args ...string) gitrepo.Result
	RunGitPaths(paths []string, args ...string) gitrepo.Result
	RunGitShares(paths []string, args ...string) gitrepo.Result
	RunGitEnv(timeout time.Duration, input string, env []string, args ...string) gitrepo.Result
}

// checkIgnoreTimeout: git check-ignore's time limit (as history.GitTimeout).
const checkIgnoreTimeout = 60 * time.Second

// LandPaths: rels, written above the store under root, landed as l's:
// the hook's step sync, the folders synced, its step commit, then under
// the commit lock committed as landPlaced commits them. An error (a step's
// stop, a sync, git): the files stay as written, uncommitted, l.User's
// drafts.
func LandPaths(o *Options, root string, l storage.Landing, rels []string) (storage.Landed, error) {
	if err := o.landable(context.Background()); err != nil {
		return storage.Landed{}, err
	}
	d, err := synced(o, root, l, rels)
	if err != nil || o.Git == nil {
		return d, err
	}
	if err := o.step(storage.StepCommit, l); err != nil {
		o.keepDrafts(l.User, rels)
		return storage.Landed{}, err
	}
	lock := o.lock()
	lock.Lock()
	defer lock.Unlock()
	return commitRels(o, root, l, rels)
}

// landPlaced: Land's steps once its writes are placed, under the commit
// lock: synced (synced), its step commit, committed (commitRels).
func landPlaced(o *Options, root string, l storage.Landing, rels []string) (storage.Landed, error) {
	d, err := synced(o, root, l, rels)
	if err != nil || o.Git == nil {
		return d, err
	}
	if err := o.step(storage.StepCommit, l); err != nil {
		o.keepDrafts(l.User, rels)
		return storage.Landed{}, err
	}
	return commitRels(o, root, l, rels)
}

// synced: the hook's step sync, then rels' folders synced (where o.Sync);
// without git the hook told of the Land (Version "", rels as changed). An
// error leaves rels l.User's drafts.
func synced(o *Options, root string, l storage.Landing, rels []string) (storage.Landed, error) {
	err := o.step(storage.StepSync, l)
	if err == nil && o.Sync {
		paths := make([]string, len(rels))
		for i, rel := range rels {
			paths[i] = filepath.Join(root, filepath.FromSlash(rel))
		}
		if err = atomicfile.SyncDirs(root, paths...); err != nil {
			err = fmt.Errorf("commit %q: the folders not synced: %w", l.Message, err)
		}
	}
	if err != nil {
		o.keepDrafts(l.User, rels)
		return storage.Landed{}, err
	}
	d := storage.Landed{Tells: !l.Quiet}
	if o.Git == nil {
		d.Changed = rels
		if o.Hooks.Landed != nil {
			o.Hooks.Landed(l, d)
		}
	}
	return d, nil
}

// commitRels: rels committed as l.User's (o.Author), under the commit
// lock (held: another's add between this add and its commit would go into
// this commit), the drafts of rels forgotten and the hook called (also
// for a commit git didn't name: Version ""); nothing to commit is no
// error, no version and no hook. An error (git's) leaves rels
// l.User's drafts.
func commitRels(o *Options, root string, l storage.Landing, rels []string) (storage.Landed, error) {
	d := storage.Landed{}
	candidates, err := commitCandidates(o.Git, root, l.Message, rels)
	var changed []string
	if err == nil && len(candidates) > 0 {
		changed, err = stageCandidates(o.Git, l.Message, candidates)
	}
	if err == nil && len(changed) > 0 {
		d, err = commitChanged(o, l, changed)
	}
	if err != nil {
		o.keepDrafts(l.User, rels)
		return storage.Landed{}, err
	}
	if o.Drafts != nil {
		o.Drafts.ForgetDrafts(rels...)
	}
	if len(d.Changed) > 0 && o.Hooks.Landed != nil { // a commit made, named or not
		o.Hooks.Landed(l, d)
	}
	return d, nil
}

// commitCandidates: those of rels (under root; "." the whole wiki) a
// commit may take: those on disk, and those gone that git has (a
// deletion), less what .gitignore leaves out. An error where one can't be looked at, or git ls-files or
// check-ignore fails: a file or a deletion that can't be told is never
// "nothing to commit".
func commitCandidates(git Git, root, message string, rels []string) ([]string, error) {
	var candidates, missing []string
	for _, rel := range rels {
		if rel != "." && !storage.CleanRel(rel) { // ".": the whole wiki
			return nil, fmt.Errorf("commit %q: %s is outside the wiki", message, rel)
		}
		switch _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); {
		case err == nil:
			candidates = append(candidates, rel)
		case notThere(err):
			missing = append(missing, rel)
		default:
			return nil, fmt.Errorf("commit %q: %w", message, err)
		}
	}
	gone, err := tracked(git, message, missing)
	if err != nil {
		return nil, err
	}
	candidates = append(candidates, gone...)
	if len(candidates) > 0 {
		// What .gitignore leaves out (and git doesn't track) stays out: git
		// add would refuse it (exit 1, 0 when some are). check-ignore takes
		// names, not pathspecs, and refuses the literal kind.
		r := git.RunGitEnv(checkIgnoreTimeout, strings.Join(candidates, "\x00")+"\x00", []string{"GIT_LITERAL_PATHSPECS=0"},
			"check-ignore", "-z", "--stdin")
		if r.Code > 1 {
			return nil, commitFailed(message, "check-ignore", r)
		}
		ignored := map[string]bool{}
		for _, f := range strings.Split(r.Stdout, "\x00") {
			ignored[f] = true
		}
		candidates = slices.DeleteFunc(candidates, func(rel string) bool { return ignored[rel] })
	}
	return candidates, nil
}

// tracked: those of missing that git has (a deletion: a file, or a
// folder's files); an error where git ls-files fails.
func tracked(git Git, message string, missing []string) ([]string, error) {
	if len(missing) == 0 {
		return nil, nil
	}
	r := git.RunGitShares(missing, "--literal-pathspecs", "ls-files", "-z")
	if r.Code != 0 {
		return nil, commitFailed(message, "ls-files", r)
	}
	has := map[string]bool{} // its files and their folders
	for _, f := range strings.Split(r.Stdout, "\x00") {
		for ; f != "" && f != "." && !has[f]; f = path.Dir(f) {
			has[f] = true
		}
	}
	return slices.DeleteFunc(missing, func(rel string) bool { return !has[rel] }), nil
}

// commitFailed: git's what for message failed, as r says.
func commitFailed(message, what string, r gitrepo.Result) error {
	return fmt.Errorf("git %s for %q failed: %s", what, message, strings.TrimSpace(r.Stderr+" "+r.Stdout))
}

// stageCandidates stages the candidates (git add) and says which of them
// changed: the commit's paths, none when the files are as committed.
func stageCandidates(git Git, message string, candidates []string) ([]string, error) {
	if r := git.RunGitPaths(candidates, "--literal-pathspecs", "add", "-A"); r.Code != 0 {
		return nil, commitFailed(message, "add", r)
	}
	r := git.RunGitShares(candidates, "--literal-pathspecs", "diff", "--cached", "--no-renames", "--name-only", "-z")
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

// committedRE: the commit git commit says it made ("[main 3b1b793] Update
// task"), as history.CommittedRE.
var committedRE = regexp.MustCompile(`^\[[^\]\n]* ([0-9a-f]{7,40})\]`)

// commitChanged commits the staged paths changed, by l's user: the
// version (its full sha) and its parent (HEAD before it, "" for the
// first), asked of git after the commit; where git can't say them, the
// version as git commit named it, no parent, and nobody told. An error
// when git commit fails.
func commitChanged(o *Options, l storage.Landing, changed []string) (storage.Landed, error) {
	args := []string{"--literal-pathspecs", "commit", "--allow-empty-message", "-m", l.Message}
	if o.Author != nil {
		if a := o.Author(l.User); a != "" {
			args = append(args, "--author", a)
		}
	}
	r := o.Git.RunGitPaths(changed, args...)
	if r.Code != 0 {
		return storage.Landed{}, commitFailed(l.Message, "commit", r)
	}
	d := storage.Landed{Changed: changed, Tells: !l.Quiet}
	if m := committedRE.FindStringSubmatch(r.Stdout); m != nil {
		d.Version = storage.Version(m[1])
	}
	// Exit 0 and "sha parent", or "sha" alone for the first commit.
	log := o.Git.RunGit("log", "-1", "--format=%H %P", "HEAD")
	if f := strings.Fields(log.Stdout); log.Code == 0 && len(f) >= 1 && (d.Version == "" || strings.HasPrefix(f[0], string(d.Version))) {
		d.Version = storage.Version(f[0])
		if len(f) > 1 {
			d.Parent = storage.Version(f[1])
		}
	} else {
		d.Tells = false
	}
	return d, nil
}
