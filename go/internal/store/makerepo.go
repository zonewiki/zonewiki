// A space's repository made in place in a folder (MakeSpaceRepo): the
// format's stage, its switch's temp folder and the first start of a
// wiki share it.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// RepoMakeError: why MakeSpaceRepo stopped. Kind says at which step:
// "folder" (the folder or its .gitignore can't be made, or the caller's
// Writing stopped it there: Cause that error), "init" (git init fails:
// Cause git's words) or "git" (a later git step); Err its words, which
// name no caller's step, so a caller may say them in its own (the
// format's stage: stageRepos).
type RepoMakeError struct {
	Kind  string
	Err   error
	Cause error
}

// Error: the words of Err.
func (e *RepoMakeError) Error() string { return e.Err.Error() }

// Unwrap: Err, for errors.Is and As.
func (e *RepoMakeError) Unwrap() error { return e.Err }

// SpaceRepoRun: how MakeSpaceRepo runs what it does. Git runs git in the
// folder with env added (nil Git: no git on this host, so the folder is
// all that is made). Writing runs one write of files (nil: at once); a
// caller that must keep a signal off a write holds its lock in it, and
// Git takes its own. Ignored has the first commit take the files an
// ignore rule names too, all but Zonewiki's own folder: the format's,
// whose stage holds only what the old history tracks.
type SpaceRepoRun struct {
	Git     func(env []string, args ...string) GitResult
	Writing func(write func() error) error
	Ignored bool
	Sync    bool // what is written beside git's own files synced to disk, as Git syncs those (Config.Sync)
}

// ZonewikiCommitter: the environment of a commit by Zonewiki itself,
// author and committer (as setCommitter's), at the unix time at.
func ZonewikiCommitter(at int64) []string {
	date := strconv.FormatInt(at, 10) + " +0000"
	return []string{"GIT_AUTHOR_NAME=" + AppName, "GIT_AUTHOR_EMAIL=" + history.OwnEmail, "GIT_COMMITTER_NAME=" + AppName,
		"GIT_COMMITTER_EMAIL=" + history.OwnEmail, "GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}
}

// MakeSpaceRepo: the folder dir of the space key made a repository, in
// place: the folder (kept as it is if there), a .gitignore where it has
// none (as gitSetup makes it), git init, the exclude rules, its files kept
// as they are whatever a .gitattributes says (history.KeepFilesAsStored), and one
// commit of all its files by Zonewiki at at (commitwords.
// SpaceHistoryStarted, the key in a trailer, so no two repositories
// share a sha). Its first sha, "" without git. A *RepoMakeError for a
// failure, a stop of run's Writing at the folder's step too (as the
// format said it); one at the exclude rules' passes through as it is.
func MakeSpaceRepo(dir, key string, at int64, run SpaceRepoRun) (string, error) {
	writing := run.Writing
	if writing == nil {
		writing = func(write func() error) error { return write() }
	}
	if err := writing(func() error { return makeSpaceFolder(dir) }); err != nil {
		return "", &RepoMakeError{"folder", fmt.Errorf("the folder of %s can't be made (%w)", key, err), err}
	}
	if run.Git == nil {
		return "", nil
	}
	if res := run.Git(nil, "init", "-q"); res.Code != 0 {
		cause := errors.New(strings.TrimSpace(res.Stderr))
		return "", &RepoMakeError{"init", fmt.Errorf("git init in the folder of %s fails: %w", key, cause), cause}
	}
	var asStored error
	if err := writing(func() error {
		history.ExcludeState(dir)
		asStored = history.KeepFilesAsStored(dir, run.Sync)
		return nil
	}); err != nil {
		return "", err
	}
	if asStored != nil {
		return "", &RepoMakeError{"git", fmt.Errorf("the attributes of the repository of %s can't be written: %w", key, asStored), nil}
	}
	adds := [][]string{{"add", "-A", "--", "."}}
	if run.Ignored {
		adds = [][]string{{"add", "-A", "-f", "--", "."}, {"rm", "-r", "-q", "--cached", "--ignore-unmatch", "--", people.StateDirName}}
	}
	msg := commitwords.SpaceHistoryStarted.Say() + "\n\n" + history.SpaceTrailerKey + ": " + key
	steps := append([][]string{{"config", "user.email", history.OwnEmail}, {"config", "user.name", AppName}}, adds...)
	for _, args := range append(steps, []string{"commit", "-q", "--no-verify", "--allow-empty", "-m", msg}) {
		if res := run.Git(ZonewikiCommitter(at), args...); res.Code != 0 {
			return "", &RepoMakeError{"git", fmt.Errorf("the repository of %s can't be made (git %s): %s", key, args[0], strings.TrimSpace(res.Stderr+" "+res.Stdout)), nil}
		}
	}
	res := run.Git(nil, "rev-parse", "HEAD")
	if res.Code != 0 {
		return "", &RepoMakeError{"git", fmt.Errorf("the first commit of %s can't be read: %s", key, strings.TrimSpace(res.Stderr)), nil}
	}
	sha := strings.TrimSpace(res.Stdout)
	if sha == "" {
		return "", &RepoMakeError{"git", fmt.Errorf("the first commit of %s can't be read: git printed nothing", key), nil}
	}
	return sha, nil
}

// makeSpaceFolder: dir made with a .gitignore in it where it has none.
func makeSpaceFolder(dir string) error {
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	gitignore := filepath.Join(dir, place.StoreIgnoreFile)
	if _, err := os.Lstat(gitignore); errors.Is(err, fs.ErrNotExist) {
		return os.WriteFile(gitignore, nil, 0o666)
	}
	return nil
}
