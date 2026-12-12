// Reads of the wiki's whole history for who changed a page last (search's
// "by" line, content/lastchange.go): where the repository is, and the
// commits with the files each changed, from the start or since a commit;
// and whether a commit since one touched a folder (the task files' mark).
// Facts only: what a visitor is told of them is content's (changedBy).

package store

import (
	"context"
	"fmt"
	"io"
	"strings"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// HistoryReader: reads of the wiki's whole history bound to the
// repository the wiki is in when it is made, so that a read that runs on
// after the wiki changed (a test's swap) reads the one it began in. One
// not made by Store.HistoryReader (its zero value) is bound to none and
// reads none (git couldn't say), not the process's working folder.
type HistoryReader struct{ repo gitrepo.Repo }

// bound: whether h has a repository (a zero HistoryReader has none).
func (h HistoryReader) bound() bool { return h.repo.Dir != "" }

// HistoryReader: the wiki's history as it is now (HistoryReader says).
func (st *Store) HistoryReader() HistoryReader { return HistoryReader{st.WikiRepo()} }

// Head: the commit the repository is at, as Store.Head says it: "" with
// ok true for no commit yet, ok false where git couldn't say.
func (h HistoryReader) Head() (sha string, ok bool) {
	if !h.bound() {
		return "", false
	}
	return headOf(h.repo)
}

// Stamp: the history's stamp of the repository (gitstore.RepoStamp), which
// moves with HEAD and with git's index; an error where it can't be told
// (no reflog), and for a HistoryReader bound to none.
func (h HistoryReader) Stamp(ctx context.Context) (storage.Stamp, error) {
	if !h.bound() {
		return storage.Stamp{}, fmt.Errorf("history stamp: no repository")
	}
	return gitstore.RepoStamp(ctx, h.repo.Dir)
}

// HistoryStamp: the history's stamp of the wiki's repository as it is now
// (HistoryReader.Stamp), for the page view's cache of what git says of a
// page, which also keys by the page's own file.
func (st *Store) HistoryStamp(ctx context.Context) (storage.Stamp, error) {
	return st.HistoryReader().Stamp(ctx)
}

// Changes: the commits after from ("" from the start) up to to, newest
// first, as history.LastCommitFormat writes them with each file's status
// and path (no renames), handed to see until it says stop; an error where
// git failed. From the start: streamed, within ScanTimeout; after from:
// within GitTimeout.
func (h HistoryReader) Changes(from, to string, see func(history.LogRecord) (stop bool)) error {
	if !h.bound() {
		return fmt.Errorf("git log: no repository")
	}
	if !commitRev(to) || from != "" && !commitRev(from) {
		return fmt.Errorf("git log: %q..%q is no range of commits", from, to)
	}
	args := []string{"log", "-z", "--name-status", "--no-renames", history.LastCommitFormat, to, "--"}
	var r gitrepo.Result
	if from == "" {
		r = h.repo.Stream(context.Background(), gitrepo.Call{Timeout: history.ScanTimeout}, func(out io.Reader) bool {
			return history.EachLogRecord(out, see)
		}, args...)
	} else {
		args[5] = from + ".." + to
		if r = h.repo.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout}, args...); r.Code == 0 {
			for _, record := range history.LogRecords(r.Stdout) {
				if see(record) {
					break
				}
			}
		}
	}
	if r.Code != 0 {
		return fmt.Errorf("git log: %s", strings.TrimSpace(r.Stderr))
	}
	return nil
}

// CommittedSince: whether a commit after the commit sha, up to HEAD,
// touched something under one of the folders (relative to the wiki;
// none: anything); ok false where git couldn't say (sha no longer there
// among them).
func (st *Store) CommittedSince(sha string, folders ...string) (committed, ok bool) {
	if !commitRev(sha) {
		return false, false
	}
	r := st.RunGitShares(folders, "log", "--format=%H", sha+"..HEAD")
	return strings.TrimSpace(r.Stdout) != "", r.Code == 0
}
