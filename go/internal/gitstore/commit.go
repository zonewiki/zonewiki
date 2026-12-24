// What a Land does once its files are in place: the folders synced, the
// rels committed together as the Landing's user (git add, diff, commit),
// the drafts forgotten and the hook called, all under the commit lock
// (landPlaced); and the same for files written above the store
// (LandPaths: store.Landing's Paths, until B6.3 moves their last writer).

package gitstore

import (
	"context"
	"errors"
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

// LandPaths: rels, written above the store under root, landed as l's
// under the commit lock, as landPlaced lands a Land's. An error (a step's
// stop, a sync, git): the files stay as written, uncommitted, l.User's
// drafts (since a draft's own time where one is noted).
func LandPaths(o *Options, root string, l storage.Landing, rels []string) (storage.Landed, error) {
	if err := o.landable(context.Background()); err != nil {
		return storage.Landed{}, err
	}
	l.Also = rels // all on disk already, as a Land's Also: a failed commit keeps their drafts' times
	lock := o.lock()
	lock.Lock()
	defer lock.Unlock()
	return landPlaced(o, storage.NameRules{}, root, l, rels, nil) // the wiki's folder: its top
}

// landPlaced: Land's steps once its writes are placed, under the commit
// lock: synced with the saved note's line (synced), its step commit,
// committed (commitRels). The lock is held from the line to the commit,
// so no other landing's line or commit comes between them.
func landPlaced(o *Options, rules storage.NameRules, root string, l storage.Landing, rels []string, before map[string]draftBefore) (storage.Landed, error) {
	d, note, err := synced(o, root, l, rels, before)
	if err != nil || o.Git == nil {
		return d, err
	}
	if err := o.step(storage.StepCommit, l); err != nil {
		return storage.Landed{}, o.notSaved(root, l, rels, before, note, err)
	}
	return commitRels(o, rules, root, l, rels, before, note)
}

// notSaved: err, of a landing that ends uncommitted with rels in place:
// they are l.User's drafts (keepDrafts), its line is taken out of the
// saved note; where that fails, that error too.
func (o *Options) notSaved(root string, l storage.Landing, rels []string, before map[string]draftBefore, note *savedNote, err error) error {
	o.keepDrafts(root, l, rels, before)
	if cut := note.cutBack(); cut != nil {
		return errors.Join(err, cut)
	}
	return err
}

// synced: the hook's step sync, then (where o.Sync) the landing's line in
// the saved note, and rels' folders and the note synced side by side;
// without git the hook told of the Land (Version "", rels as changed). An
// error leaves rels l.User's drafts and no line.
func synced(o *Options, root string, l storage.Landing, rels []string, before map[string]draftBefore) (storage.Landed, *savedNote, error) {
	var note *savedNote
	err := o.step(storage.StepSync, l)
	if err == nil && o.Sync {
		if note, err = noteSaved(o, root, rels); err != nil {
			err = fmt.Errorf("commit %q: the saved note not written: %w", l.Message, err)
		}
	}
	if err == nil && o.Sync {
		paths := make([]string, len(rels))
		for i, rel := range rels {
			paths[i] = filepath.Join(root, filepath.FromSlash(rel))
		}
		if err = note.syncWith(root, paths); err != nil {
			err = fmt.Errorf("commit %q: the folders not synced: %w", l.Message, err)
		}
	}
	if err != nil {
		return storage.Landed{}, nil, o.notSaved(root, l, rels, before, note, err)
	}
	d := storage.Landed{Tells: !l.Quiet}
	if o.Git == nil {
		d.Changed = rels
		if o.Hooks.Landed != nil {
			o.Hooks.Landed(l, d)
		}
	}
	return d, note, nil
}

// commitRels: rels committed as l.User's (o.Author), under the commit
// lock (held: another's add between this add and its commit would go into
// this commit), the commit's names synced (SyncCommitted), the drafts of
// rels forgotten and the hook called (also for a commit git didn't name:
// Version ""); nothing to commit is no error, no version and no hook, but
// synced too, a deletion git has already as well: the commit that has it
// may be one whose sync failed or was cut off. The commit is noted as the
// one of note's line. An error of git's leaves rels l.User's drafts and no line; one of
// SyncCommitted's doesn't: the commit stands, and is told, without a
// version (storage.ErrCommitUnsynced).
func commitRels(o *Options, rules storage.NameRules, root string, l storage.Landing, rels []string, before map[string]draftBefore, note *savedNote) (storage.Landed, error) {
	d := storage.Landed{}
	candidates, err := commitCandidates(o.Git, rules, root, l.Message, rels)
	var changed []string
	if err == nil && len(candidates) > 0 {
		changed, err = stageCandidates(o, root, l.Message, candidates)
	}
	if err == nil && len(changed) > 0 {
		d, err = commitChanged(o, l, changed)
	}
	if err != nil {
		return storage.Landed{}, o.notSaved(root, l, rels, before, note, err)
	}
	note.made(d.Version)
	var unsynced error
	if o.Sync && len(rels) > 0 {
		unsynced = SyncCommitted(o.Git, root)
	}
	if o.Drafts != nil {
		o.Drafts.ForgetDrafts(rels...)
	}
	if len(d.Changed) > 0 && o.Hooks.Landed != nil { // a commit made, named or not
		o.Hooks.Landed(l, d)
	}
	if unsynced != nil {
		return storage.Landed{}, fmt.Errorf("commit %q: %w: %w", l.Message, storage.ErrCommitUnsynced, unsynced)
	}
	return d, nil
}

// SyncCommitted: the names of the commits of the repository in root, up to
// the newest, on disk: git syncs an object and a ref before it renames them, never the
// folder after, so a power cut could take away the commit of a save said
// done. First the objects' folders, all of them (an unchanged one costs next to
// nothing, and an object git finds there may be one whose folder a stop
// left unsynced; one that vanishes meanwhile is passed over), then those of HEAD's branch, up to .git: a branch with
// slashes in its name may have new ones, and .git holds packed-refs and a
// detached HEAD (git symbolic-ref's exit 1). Nothing where .git or its
// objects are no folder of their own (a .git file that names the repository
// elsewhere); one that can't be looked at is an error.
func SyncCommitted(git Git, root string) error {
	gitDir := filepath.Join(root, ".git")
	objects := filepath.Join(gitDir, "objects")
	switch st, err := os.Lstat(objects); {
	case notThere(err) || err == nil && !st.IsDir():
		return nil
	case err != nil:
		return err
	}
	if err := atomicfile.SyncFoldersIn(objects); err != nil {
		return err
	}
	ref := "HEAD"
	switch r := git.RunGit("symbolic-ref", "-q", "HEAD"); r.Code {
	case 0:
		ref = strings.TrimSpace(r.Stdout)
	case 1: // detached
	default:
		return fmt.Errorf("git symbolic-ref failed: %s", strings.TrimSpace(r.Stderr))
	}
	return atomicfile.SyncDirs(gitDir, filepath.Join(gitDir, filepath.FromSlash(ref)))
}

// commitCandidates: those of rels (under root; "." the whole wiki) a
// commit may take: those on disk, and those gone that git has (a
// deletion), less what .gitignore leaves out. An error where one can't be looked at, or git ls-files or
// check-ignore fails: a file or a deletion that can't be told is never
// "nothing to commit".
func commitCandidates(git Git, rules storage.NameRules, root, message string, rels []string) ([]string, error) {
	var candidates, missing []string
	for _, rel := range rels {
		if rel != "." && !rules.CleanRel(rel) { // ".": the whole wiki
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
// changed: the commit's paths, none when the files are as committed. With
// o.Sync, packMin of them or more are a bulk landing: git add writes their
// blobs into one pack (core.bigFileThreshold=1, git's bulk checkin), synced
// once with its index, instead of syncing each loose object, and the packs'
// folder is synced after it: git syncs the pack before its rename, not the
// folder after, so a host's crash could keep the commit that names them
// and lose the pack's name.
func stageCandidates(o *Options, root, message string, candidates []string) ([]string, error) {
	add := []string{"--literal-pathspecs", "add", "-A"}
	packDir := filepath.Join(root, ".git", "objects", "pack")
	bulk := o.Sync && len(candidates) >= packMin && isFolder(packDir)
	if bulk {
		add = append([]string{"-c", "core.bigFileThreshold=1"}, add...)
	}
	if r := o.Git.RunGitPaths(candidates, add...); r.Code != 0 {
		return nil, commitFailed(message, "add", r)
	}
	r := o.Git.RunGitShares(candidates, "--literal-pathspecs", "diff", "--cached", "--no-renames", "--name-only", "-z")
	if r.Code != 0 {
		return nil, commitFailed(message, "diff", r)
	}
	if bulk {
		if err := atomicfile.SyncDirs(packDir, packDir); err != nil {
			return nil, fmt.Errorf("commit %q: the packs' folder not synced: %w", message, err)
		}
	}
	var changed []string
	for _, f := range strings.Split(r.Stdout, "\x00") {
		if f != "" {
			changed = append(changed, f)
		}
	}
	return changed, nil
}

// packMin: how many files a landing has from which it is a bulk one
// (stageCandidates): git's own sync of a loose object costs about 6 ms
// each on a disk, a pack's a few syncs whatever it holds.
const packMin = 32

// isFolder: p is a folder (no link to one). Only there a bulk landing
// knows the packs' folder to sync: a .git that names its repository
// elsewhere (a gitdir file) lands each object on its own.
func isFolder(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.IsDir()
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
