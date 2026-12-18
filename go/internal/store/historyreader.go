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
// reads none (the history couldn't say), not the process's working
// folder. Head and Stamp ask the git store's History of that folder;
// Changes reads git's log itself until the scan takes a storage.Change
// (B6.4b1: its commit's assistant read from the message's trailers).
// Its drafts are the wiki's (Store.drafts), which its history's
// Unversioned names the writers from; one without them reads no history.
type HistoryReader struct {
	repo   gitrepo.Repo
	drafts *gitstore.DraftMap
}

// bound: whether h has a repository (a zero HistoryReader has none).
func (h HistoryReader) bound() bool { return h.repo.Dir != "" }

// HistoryReader: the wiki's history as it is now (HistoryReader says).
// Tests' alone: no code of Zonewiki calls it, and it takes git's ids
// (history.ShaRE), no other store's.
func (st *Store) HistoryReader() HistoryReader { return HistoryReader{st.WikiRepo(), &st.drafts} }

// history: the History of h's folder (storeHistory); an error for a
// HistoryReader bound to none.
func (h HistoryReader) history() (storage.History, error) {
	if !h.bound() {
		return nil, fmt.Errorf("history: no repository")
	}
	return storeHistory(h.repo.Dir, h.drafts)
}

// Head: the commit the repository is at, as Store.Head says it: "" with
// ok true for no commit yet, ok false where the history couldn't say.
func (h HistoryReader) Head() (sha string, ok bool) {
	hist, err := h.history()
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), history.GitTimeout)
	defer cancel()
	v, err := hist.Head(ctx)
	return string(v), err == nil
}

// Stamp: the history's stamp of the repository (storage.History's
// Stamp), which moves with HEAD and with git's index; an error where it
// can't be told (no reflog), and for a HistoryReader bound to none.
func (h HistoryReader) Stamp(ctx context.Context) (storage.Stamp, error) {
	hist, err := h.history()
	if err != nil {
		return storage.Stamp{}, fmt.Errorf("history stamp: %w", err)
	}
	return hist.Stamp(ctx)
}

// Changes: the commits after from ("" from the start) up to to, newest
// first, as history.LastCommitFormat writes them with each file's status
// and path (no renames), handed to see until it says stop; an error where
// git failed or its log couldn't be read to its end. From the start:
// streamed, within ScanTimeout; after from: within GitTimeout.
func (h HistoryReader) Changes(from, to string, see func(history.LogRecord) (stop bool)) error {
	if !h.bound() {
		return fmt.Errorf("git log: no repository")
	}
	if !commitRev(to) || from != "" && !commitRev(from) {
		return fmt.Errorf("git log: %q..%q is no range of commits", from, to)
	}
	args := []string{"log", "-z", "--name-status", "--no-renames", history.LastCommitFormat, to, "--"}
	var r gitrepo.Result
	var unread error
	if from == "" {
		r = h.repo.Stream(context.Background(), gitrepo.Call{Timeout: history.ScanTimeout}, func(out io.Reader) (enough bool) {
			enough, unread = history.EachLogRecord(out, see)
			return enough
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
	if unread != nil {
		return fmt.Errorf("git log: %w", unread)
	}
	return nil
}

// CommittedSince: whether a commit after the commit sha, up to HEAD,
// touched something under one of the folders (relative to the wiki;
// none: anything); ok false where the history couldn't say, and where sha
// is no longer in HEAD's line (a history rewritten: the caller looks
// again).
func (st *Store) CommittedSince(sha string, folders ...string) (committed, ok bool) {
	if !commitRev(sha) {
		return false, false
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return false, false
	}
	defer cancel()
	v, ok := versionOf(ctx, h, sha)
	if !ok {
		return false, false
	}
	err = h.Log(ctx, storage.LogAsk{In: scopeOf(folders), After: v, Max: 1}, func(storage.Change) bool {
		committed = true
		return false
	})
	return committed, err == nil
}
