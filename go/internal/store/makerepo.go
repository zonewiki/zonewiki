// A space's repository made in place in a folder (MakeSpaceRepo): a first
// write's temp folder and the first start of a wiki share it.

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
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
)

// RepoMakeError: why MakeSpaceRepo stopped. Kind says at which step:
// "folder" (the folder or its .gitignore can't be made: Cause that
// error), "init" (git init fails: Cause git's words) or "git" (a later git
// step); Err its words, which
// name no caller's step, so a caller may say them in its own.
// Open to the doors for a space's repository made with no Store, as adopt
// and storetest make theirs.
//
//zone:door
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
// all that is made).
// Open to the doors for a space's repository made with no Store, as adopt
// and storetest make theirs.
//
//zone:door
type SpaceRepoRun struct {
	Git  func(env []string, args ...string) gitrepo.Result
	Sync bool // what is written beside git's own files synced to disk, as Git syncs those (Config.Sync)
}

// zonewikiCommitter: the environment of a commit by Zonewiki itself,
// author and committer (as ownCommitter's), at the unix time at.
func zonewikiCommitter(at int64) []string {
	date := strconv.FormatInt(at, 10) + " +0000"
	return []string{"GIT_AUTHOR_NAME=" + history.OwnName, "GIT_AUTHOR_EMAIL=" + history.OwnEmail, "GIT_COMMITTER_NAME=" + history.OwnName,
		"GIT_COMMITTER_EMAIL=" + history.OwnEmail, "GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}
}

// MakeSpaceRepo: the folder dir of the space key made a repository, in
// place: the folder (kept as it is if there), a .gitignore where it has
// none, git init (without git's template: no sample hooks), the exclude rules, its files kept
// as they are whatever a .gitattributes says (history.KeepFilesAsStored), and one
// commit of all its files by Zonewiki at at (commitwords.
// SpaceHistoryStarted, the key in a trailer, so no two repositories
// share a sha). Its first sha, "" without git. A *RepoMakeError for a
// failure.
// Open to the doors for a space's repository made with no Store, as adopt
// and storetest make theirs.
//
//zone:door
func MakeSpaceRepo(dir, key string, at int64, run SpaceRepoRun) (string, error) {
	if err := makeSpaceFolder(dir); err != nil {
		return "", &RepoMakeError{"folder", fmt.Errorf("the folder of %s can't be made (%w)", key, err), err}
	}
	if run.Git == nil {
		return "", nil
	}
	if res := run.Git(nil, "init", "-q", "--template="); res.Code != 0 {
		cause := errors.New(strings.TrimSpace(res.Stderr))
		return "", &RepoMakeError{"init", fmt.Errorf("git init in the folder of %s fails: %w", key, cause), cause}
	}
	history.ExcludeState(dir)
	if err := history.KeepFilesAsStored(dir, run.Sync); err != nil {
		return "", &RepoMakeError{"git", fmt.Errorf("the attributes of the repository of %s can't be written: %w", key, err), nil}
	}
	msg := string(history.WithTrailers(commitwords.SpaceHistoryStarted.Say(), []string{history.SpaceTrailerKey + ": " + key}))
	for _, args := range [][]string{{"config", "user.email", history.OwnEmail}, {"config", "user.name", history.OwnName}, {"add", "-A", "--", "."},
		{"commit", "-q", "--no-verify", "--allow-empty", "-m", msg}} {
		if res := run.Git(zonewikiCommitter(at), args...); res.Code != 0 {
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
