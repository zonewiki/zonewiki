// Whether a space's history names a user of a Zonewiki (UserInHistory),
// which a wiki about to be named as a new one is asked first.

package spacerepo

import (
	"errors"
	"fmt"
	"strings"

	"zonewiki/internal/history"
)

// UserInHistory: a user who made a commit in the repository's history
// (Zonewiki commits as "name <name@zone>" for a user: commitAuthor; from
// 2026-10-27 to 10-31 it wrote name@leaf, which counts too), "" if none
// did. A history git can't read is an error, not one with no user's
// commit: else a lost object opened the wiki. Every branch is read
// (--all): a repository with no commit yet has none and git says so with
// success, so any failure, one of a git that can't start too, is an error.
// Where the branches show no user, commits no ref reaches are searched too
// (userInObjects). The reads name the repository (--git-dir), which git
// then reads whoever owns it: a data folder another user owns (root in a
// container on the host user's folder) started before, without a history,
// and is answered as any other; safe.directory is kept for a git that asks
// the owner there too. Only a .git that isn't there is no history: a .git
// file (a worktree, --separate-git-dir) is read as git reads it, and a .git
// that can't be looked at or names nothing (history.HasGitDir), or a
// history with no git on the PATH to read it (hasGit false), is an error
// too.
func (r Repo) UserInHistory(hasGit bool) (string, error) {
	if there, err := history.HasGitDir(r.Dir); err != nil {
		return "", fmt.Errorf("the wiki's history can't be read, to see whether it had users: %v", err)
	} else if !there {
		return "", nil
	}
	if !hasGit {
		return "", errors.New("this wiki has a git history (.git), and git isn't installed (not on PATH) to read it, " +
			"to see whether it had users: install git")
	}
	git, err := HistoryGit(r.Dir)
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

// userInObjects: a user who made a commit no branch or other ref reaches,
// "" if none did: the commits among all the repository's objects (packed
// ones too), searched as the history read searches. Refs lost (a botched
// copy, a corrupted repository) or only partly (a tag or a stash left)
// can't hide a user's commit so; a repository with no user's commit among
// those no ref reaches (undo's leftovers, a detached HEAD whose branch was
// deleted) starts. No commit at all (one whose first commit
// failed) needs no search. A failure of either git call is an error, and
// so is anything the listing says on stderr: it passes over what it can't
// read (a pack whose index is empty or corrupt, a damaged object) with a
// word there and success. Only a partial clone's warning of its promisor
// remote, which every listing of one gives, is no error.
func (r Repo) userInObjects(git []string) (string, error) {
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
