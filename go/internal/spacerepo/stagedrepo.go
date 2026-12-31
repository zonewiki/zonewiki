// The staged repository of zonewiki space adopt: a repository Zonewiki
// makes itself in adopt's temp folder (AdoptTemp), which
// fetches the source's branch from its skeleton, is checked and gets
// Zonewiki's commit. Its git runs are this package's operations (the guard
// of git's argument lists): each names what it does. No git here ever
// runs in or on the source.

package spacerepo

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
)

// stagedTimeout: how long one git call of a stage may take: the fetch
// of a whole history.
const stagedTimeout = time.Hour

// StagedRepo: the staged repository at Dir, its git calls ended with
// Ctx (a signal's), syncing what git writes where Sync (Config.Sync).
type StagedRepo struct {
	Dir  string
	Ctx  context.Context
	Sync bool
}

// TreeEntry: one line of the staged head's listing (ls-tree -r): its
// mode, type (blob, commit for a gitlink), object id and slash path.
type TreeEntry struct {
	Mode, Type, ID, Path string
}

// run: git in the staged repository with env added, its output; an
// error naming the git command and what it said where it fails.
func (s StagedRepo) run(env []string, args ...string) (string, error) {
	ctx := s.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	res := gitrepo.Repo{Dir: s.Dir, Sync: s.Sync}.Run(ctx, gitrepo.Call{Timeout: stagedTimeout, Env: env}, args...)
	return res.Stdout, history.GitError(gitVerb(args), res)
}

// gitVerb: the command of git's arguments args, past the -c pairs and
// the other switches before it.
func gitVerb(args []string) string {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-c":
			i++
		case !strings.HasPrefix(args[i], "-"):
			return args[i]
		}
	}
	return "git"
}

// Init: the repository made at Dir (there, empty) with no template (no
// hooks or config the host's init.templateDir would copy), of SHA-1
// objects whatever the host's default (the folder's are: A1 reads its
// head as 40 hex digits; SHA-256 is the git row's refusal), checked out
// without symlinks and without line-ending conversion (F13), committing
// as Zonewiki (ownCommitter), .zone kept out (history.ExcludeState), its
// files as they are stored (history.KeepFilesAsStored).
func (s StagedRepo) Init() error {
	steps := [][]string{{"init", "-q", "--template=", "--object-format=sha1"}, {"config", "core.symlinks", "false"}, {"config", "core.autocrlf", "false"},
		{"config", "user.email", history.OwnEmail}, {"config", "user.name", history.OwnName}}
	for _, args := range steps {
		if _, err := s.run(nil, args...); err != nil {
			return err
		}
	}
	history.ExcludeState(s.Dir)
	return history.KeepFilesAsStored(s.Dir, s.Sync)
}

// FetchSkeleton: the branch of the skeleton at skel (adopt.MakeSkeleton,
// a repository with no config) fetched into the same branch here, every
// object checked (transfer.fsckObjects), no tag; then HEAD on branch. An
// error where git refuses an object or the ref's name, or the skeleton's
// objects are of another hash (SHA-256).
func (s StagedRepo) FetchSkeleton(skel, branch string) error {
	ref := "refs/heads/" + branch
	steps := [][]string{{"check-ref-format", ref}, {"-c", "transfer.fsckObjects=true", "fetch", "--quiet", "--no-tags", "--update-head-ok", skel, ref + ":" + ref},
		{"symbolic-ref", "HEAD", ref}}
	for _, args := range steps {
		if _, err := s.run(nil, args...); err != nil {
			return err
		}
	}
	return nil
}

// ListHead: every blob and gitlink of the head's tree, at any depth, no
// replace ref read (HistoryGit's switches).
func (s StagedRepo) ListHead() ([]TreeEntry, error) {
	git, err := HistoryGit(s.Dir)
	if err != nil {
		return nil, err
	}
	out, err := s.run(nil, append(git, "ls-tree", "-r", "-z", "--full-tree", "HEAD")...)
	if err != nil {
		return nil, err
	}
	var entries []TreeEntry
	if out == "" {
		return nil, nil // an empty tree (a history of empty commits)
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		meta, rel, ok := strings.Cut(line, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || rel == "" {
			return nil, fmt.Errorf("git ls-tree said a line it doesn't write: %q", line)
		}
		entries = append(entries, TreeEntry{Mode: f[0], Type: f[1], ID: f[2], Path: rel})
	}
	return entries, nil
}

// ReadBlob: the bytes of the blob id, as stored (no filter, no
// conversion).
func (s StagedRepo) ReadBlob(id string) ([]byte, error) {
	out, err := s.run(nil, "cat-file", "blob", id)
	return []byte(out), err
}

// CheckOut: the head's files written into Dir, as reset --hard writes
// them.
func (s StagedRepo) CheckOut() error {
	_, err := s.run(nil, "reset", "-q", "--hard", "HEAD")
	return err
}

// CommitAdopted: Zonewiki's commit on the head, with message, the paths
// add added first (the .gitignore the stage wrote), by Zonewiki at the
// date at (seconds, UTC) for committer and author, so that a second
// stage of the same head makes the same sha; no hook (--no-verify, F8),
// empty where nothing is added. Its sha.
func (s StagedRepo) CommitAdopted(message commitwords.Subject, at int64, add ...string) (string, error) {
	if len(add) > 0 {
		if _, err := s.run(nil, append([]string{"add", "--"}, add...)...); err != nil {
			return "", err
		}
	}
	if _, err := s.run(zonewikiCommitter(at), "commit", "-q", "--no-verify", "--allow-empty", "-m", string(message)); err != nil {
		return "", err
	}
	out, err := s.run(nil, "rev-parse", "--verify", "HEAD")
	return strings.TrimSpace(out), err
}

// ZoneAuthorsIn: whether a commit of the head's history in the
// repository at dir is authored by a user of a Zonewiki (…@zone>) or a
// leaf (…@leaf>), searched as UserInHistory searches (HistoryGit's
// switches: no mailmap, no replace refs, no conversion), and whether one
// names such a user as its co-author, by the lines the wiki's history shows
// as co-writers (history.CommitMarkOfMessage, of the message in UTF-8 as the
// history has it), a leaf's address read as a Zonewiki's; an error where
// git fails, never "none" (F3, F10).
func ZoneAuthorsIn(ctx context.Context, dir string) (author, coAuthor bool, err error) {
	git, err := HistoryGit(dir)
	if err != nil {
		return false, false, err
	}
	repo := StagedRepo{Dir: dir, Ctx: ctx}
	out, err := repo.run(nil, append(git, "log", "-1", "--author=@zone>", "--author=@leaf>", "--format=%an", "HEAD")...)
	if err != nil {
		return false, false, fmt.Errorf("git can't read the history, to see whether a Zonewiki's user made a commit: %w", err)
	}
	messages, err := repo.run(nil, append(git, "log", "-z", "--no-show-signature", "--encoding=UTF-8", "--format=%B", "HEAD")...)
	if err != nil || messages == "" {
		return false, false, fmt.Errorf("git can't read the history's messages, to see whether one names a Zonewiki's user as co-author: %w", cmp.Or(err, errors.New("it said none")))
	}
	for message := range strings.SplitSeq(messages, "\x00") {
		if len(history.CommitMarkOfMessage(strings.ReplaceAll(message, "@leaf>", "@zone>")).With) > 0 {
			coAuthor = true
			break
		}
	}
	return strings.TrimSpace(out) != "", coAuthor, nil
}

// StagedHistory: what the staged head's history holds, which adopt's
// report tells the admin before members read it (design-8 section 5):
// its commits, the people named in them (each author's and committer's
// name and address as written, as members read them) and every path a
// commit of it ever held.
type StagedHistory struct {
	Commits, People int
	Paths           map[string]bool
}

// History: the head's history, read with HistoryGit's switches (no
// mailmap folds two people into one, no replace ref hides a commit),
// each commit's author and committer, each commit's paths against every
// parent (--diff-merges=separate, whatever the host's log.diffMerges:
// what only a merge's resolution added is named too), no rename paired
// (a rename's old name is a path it held); an error where git fails,
// never an empty history.
func (s StagedRepo) History() (StagedHistory, error) {
	git, err := HistoryGit(s.Dir)
	if err != nil {
		return StagedHistory{}, err
	}
	people, err := s.run(nil, append(git, "log", "-z", "--no-show-signature", "--format=%an <%ae>%x00%cn <%ce>", "HEAD")...)
	if err != nil {
		return StagedHistory{}, fmt.Errorf("git can't read the history's commits: %w", err)
	}
	paths, err := s.run(nil, append(git, "log", "-z", "--no-show-signature", "--format=", "--name-only", "--no-renames", "--diff-merges=separate", "HEAD")...)
	if err != nil {
		return StagedHistory{}, fmt.Errorf("git can't read the paths of the history: %w", err)
	}
	if people == "" {
		return StagedHistory{}, fmt.Errorf("git said no commit of the head's history")
	}
	h, who := StagedHistory{Paths: map[string]bool{}}, map[string]bool{}
	fields := strings.Split(strings.TrimSuffix(people, "\x00"), "\x00")
	if len(fields)%2 != 0 {
		return StagedHistory{}, fmt.Errorf("git named an author without a committer in the history")
	}
	for i := 0; i < len(fields); i += 2 {
		h.Commits++
		who[fields[i]], who[fields[i+1]] = true, true
	}
	for p := range strings.SplitSeq(paths, "\x00") {
		if p = strings.TrimLeft(p, "\n"); p != "" {
			h.Paths[p] = true
		}
	}
	h.People = len(who)
	return h, nil
}
