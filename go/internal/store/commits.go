// What the history says about its commits: where HEAD is, which commit
// comes after which, what a commit has of a file and when it was last
// written, which files each commit changed, and whether a commit touched
// a folder or names an author. Facts only: who reads what of them is
// access's (listChangeHidden, ClosedTaskFilesPast) and a name's owner's
// (FolderHasHistory, a sign-up's name). Each answers ok false (or an
// error) where git couldn't say, never "none".

package store

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
)

// commitRevRE: what commitRev lets through.
var commitRevRE = regexp.MustCompile(`^(?:[0-9a-f]{7,64}\^?|HEAD)$`)

// commitRev: rev names a commit as the operations here take one: its id
// (SHA-1 or SHA-256, whole or its start), the same followed by "^" (its
// first parent), or HEAD; anything else (an option, a range) isn't handed
// to git.
func commitRev(rev string) bool { return commitRevRE.MatchString(rev) }

// Head: the commit HEAD is at, and ok false where git couldn't say; ""
// with ok true: the repository has no commit at all (HEAD names a branch
// not made yet, and no ref is there). HEAD naming no commit while refs are
// there, or detached at one git can't find: ok false (rev-parse exits 1
// for any failure, a git that couldn't start too).
func (st *Store) Head() (sha string, ok bool) { return headOf(st.WikiRepo()) }

// headOf: Head of the repository repo, each git within GitTimeout.
func headOf(repo gitrepo.Repo) (sha string, ok bool) {
	run := func(args ...string) gitrepo.Result {
		return repo.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout}, args...)
	}
	r := run("rev-parse", "--verify", "-q", "HEAD^{commit}")
	if sha = strings.TrimSpace(r.Stdout); r.Code == 0 {
		return sha, sha != ""
	}
	if r.Code != 1 || run("symbolic-ref", "-q", "HEAD").Code != 0 {
		return "", false
	}
	refs := run("for-each-ref", "--count=1")
	return "", refs.Code == 0 && strings.TrimSpace(refs.Stdout) == ""
}

// IsAncestor: whether the commit a is b or in b's history; ok false where
// git couldn't say (either isn't a commit, or git failed: its "no" is an
// exit 1 that says nothing).
func (st *Store) IsAncestor(a, b string) (is, ok bool) {
	if !commitRev(a) || !commitRev(b) {
		return false, false
	}
	r := st.RunGit("merge-base", "--is-ancestor", a, b)
	switch {
	case r.Code == 0:
		return true, true
	case r.Code == 1 && strings.TrimSpace(r.Stderr) == "":
		return false, true
	}
	return false, false
}

// Parents: the commit sha's parents, first first (none for a root
// commit); ok false where git couldn't say.
func (st *Store) Parents(sha string) (parents []string, ok bool) {
	if !commitRev(sha) {
		return nil, false
	}
	r := st.RunGit("log", "-1", "--format=%P", sha)
	if r.Code != 0 {
		return nil, false
	}
	return strings.Fields(r.Stdout), true
}

// HasFile: whether the commit at has the file rel (relative to the wiki);
// ok false where git couldn't say, never read as "not there".
func (st *Store) HasFile(at, rel string) (has, ok bool) {
	if !commitRev(at) {
		return false, false
	}
	r := st.RunGit("ls-tree", "-z", at, "--", rel)
	if r.Code != 0 {
		return false, false
	}
	return r.Stdout != "", true
}

// LastWrite: the newest commit up to at that changed the file rel (""
// for none: rel has no version there); ok false where git couldn't say.
func (st *Store) LastWrite(at, rel string) (sha string, ok bool) {
	if !commitRev(at) {
		return "", false
	}
	r := st.RunGit("rev-list", "-1", at, "--", rel)
	return strings.TrimSpace(r.Stdout), r.Code == 0
}

// HistoryFiles: every commit of upTo's history, newest first, with the
// files it changed (a rename as a deletion and an addition), handed to
// see; an error where git couldn't give it whole (its time limit: ten
// minutes).
func (st *Store) HistoryFiles(upTo string, see func(sha string, files []string)) error {
	if !commitRev(upTo) {
		return fmt.Errorf("%q is no commit", upTo)
	}
	log := st.RunGitFor(10*time.Minute, "log", "-z", "--format=\x1e%H", "--name-only", "--no-renames", upTo)
	if log.Code != 0 {
		return fmt.Errorf("git log: %s", strings.TrimSpace(log.Stderr))
	}
	for _, record := range history.LogRecords(log.Stdout) {
		see(record.Head, record.Fields)
	}
	return nil
}

// HasCommit: whether the history has a commit by the user named (its
// author <user@zone>; "": anyone) that touched something in one of
// folders (in any case, each a folder's name, not a pattern; none:
// anything). false with no error where there is no repository, or no
// commit at all; an error (LogError) where git couldn't say, or .git
// can't be looked at (history.HasGitDir): what that counts as is the caller's.
func (st *Store) HasCommit(user string, folders ...string) (bool, error) {
	if there, err := history.HasGitDir(st.Cfg.Data); !there || err != nil {
		return false, err
	}
	args := []string{"log", "-1", "--format=%H"}
	if user != "" {
		args = append(args, "--fixed-strings", "--author=<"+user+"@zone>")
	}
	var env []string
	if len(folders) > 0 {
		// Each folder literal by its magic, in any case: so not literal
		// as the store's gits are otherwise.
		env, args = []string{"GIT_LITERAL_PATHSPECS=0"}, append(args, "--")
		for _, f := range folders {
			args = append(args, ":(icase,literal)"+f)
		}
	}
	r := st.RunGitEnv(history.GitTimeout, "", env, args...)
	if r.Code != 0 {
		return false, st.LogError(r, "log")
	}
	return strings.TrimSpace(r.Stdout) != "", nil
}
