// The wiki's newest versions, as the history (storage.History) keeps
// them: what the undo offers (UndoOffers' latest: RecentCommits) and the
// task undo's order read of the latest ones (B6.4b1 and b2 move them onto
// it); one commit by its id, for the undo and what Changes says of one
// (CommitOf).

package shared

import (
	"context"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// LatestVersions: the wiki's n newest versions, newest first (a version
// never before its children), each with its files (none for a version
// that changed no file, as git lists one); none for n < 1. An
// error where the history couldn't give them, or the wiki's store keeps
// none: never an empty list for a failure.
func (sh *Shared) LatestVersions(ctx context.Context, n int) ([]storage.Change, error) {
	if n < 1 {
		return nil, nil
	}
	h := sh.HistoryStore()
	var out []storage.Change
	if err := h.Log(ctx, storage.LogAsk{In: storage.Whole(), Max: n, Files: true}, func(c storage.Change) bool {
		out = append(out, c)
		return true
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// RecentCommits: the wiki's latest history.UndoWindow commits as Changes
// asks whether something was changed again (UndoOffers): of each that
// changed files, which, and the tasks it names. A merge's files are none
// of them, as git's log without -m listed none; a commit that changed no
// file isn't among them, so no undo of it is offered. None where the
// history couldn't give them: nothing is offered then.
func (sh *Shared) RecentCommits() history.RecentCommits {
	out := history.RecentCommits{Files: map[string][]string{}, Tasks: map[string]history.TaskMark{}}
	latest, err := sh.LatestVersions(context.Background(), history.UndoWindow)
	if err != nil {
		return out
	}
	for _, c := range latest {
		if len(c.Parents) > 1 || len(c.Files) == 0 {
			continue
		}
		sha := string(c.ID)
		out.Tasks[sha] = history.TaskMarkOfMessage(c.Message)
		for _, f := range c.Files {
			out.Files[f.Rel] = append(out.Files[f.Rel], sha)
		}
	}
	return out
}

// VersionForm: version, handed in by a request or a tool, is written as
// one of the wiki's stores names its versions (storage.VersionForm: git's
// sha or its start of 7 digits, the SQLite store's decimal id): the gate
// before any such version reaches a history. Whether a store has it, its
// answer says (ErrNoVersion: none). A store that can't be opened takes
// none.
func (sh *Shared) VersionForm(version string) bool {
	for _, key := range sh.HistoryKeys() {
		if h, err := sh.HistoryIn(key); err == nil && storage.VersionForm(h, version) {
			return true
		}
	}
	return false
}

// CommitOf: the commit a version names (in the store's form,
// VersionForm), whole, and what it says it did (history.CommitWhat: its
// subject, an assistant's without its mark); false for none, and where
// the history couldn't say.
func (sh *Shared) CommitOf(version string) (sha, what string, ok bool) {
	if !sh.VersionForm(version) {
		return "", "", false
	}
	ctx := context.Background()
	_, h, err := sh.HistoryOfVersion(ctx, storage.Version(version))
	if err != nil {
		return "", "", false
	}
	c, err := h.Change(ctx, storage.Version(version))
	if err != nil {
		return "", "", false
	}
	return string(c.ID), history.CommitWhat(history.Subject(c.Message), history.CommitMarkOfMessage(c.Message)), true
}
