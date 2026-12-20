// Each store's newest versions, as its history (storage.History) keeps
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

// latestVersion: one of a store's newest versions, with its store.
type latestVersion struct {
	Version storage.VersionAt
	storage.Change
}

// LatestVersions: the n newest versions of the wiki's store key, newest
// first (a version never before its children), each with its files (none
// for a version that changed no file, as git lists one); none for n < 1.
// One store's alone: what another store keeps, however busy, pushes none
// of them out. An error where the store isn't the wiki's, can't be opened
// or its history couldn't give them: never an empty list for a failure.
func (sh *Shared) LatestVersions(ctx context.Context, key storage.StoreKey, n int) ([]latestVersion, error) {
	if n < 1 {
		return nil, nil
	}
	h, err := sh.HistoryIn(key)
	if err != nil {
		return nil, err
	}
	var out []latestVersion
	if err := h.Log(ctx, storage.LogAsk{In: storage.Whole(), Max: n, Files: true}, func(c storage.Change) bool {
		out = append(out, latestVersion{storage.VersionAt{Store: key, ID: c.ID}, c})
		return true
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// RecentCommits: the latest history.UndoWindow commits of each of the
// stores (those of the versions asked or shown), as Changes asks whether
// something was changed again (UndoOffers): of each that changed files,
// which, and the tasks it names. A window per store, read only for these:
// a busy store pushes no other's changes out of it, and what a reader is
// offered doesn't change with what happens in a store they don't ask of
// (a space they can't see). A merge's files are none of them, as git's
// log without -m listed none; a commit that changed no file isn't among
// them, so no undo of it is offered. None of a store whose history
// couldn't give them: nothing of it is offered then, and its undo is
// refused.
func (sh *Shared) RecentCommits(stores []storage.StoreKey) history.RecentCommits {
	out := history.RecentCommits{Files: map[string][]storage.VersionAt{}, Tasks: map[storage.VersionAt]history.TaskMark{}}
	read := map[storage.StoreKey]bool{}
	for _, key := range stores {
		if read[key] {
			continue
		}
		read[key] = true
		latest, err := sh.LatestVersions(context.Background(), key, history.UndoWindow)
		if err != nil {
			continue
		}
		for _, c := range latest {
			if len(c.Parents) > 1 || len(c.Files) == 0 {
				continue
			}
			out.Tasks[c.Version] = history.TaskMarkOfMessage(c.Message)
			for _, f := range c.Files {
				out.Files[f.Rel] = append(out.Files[f.Rel], c.Version)
			}
		}
	}
	return out
}

// Version: the version text names, handed in by a request or a tool at
// a door that names no page (the Undo on Changes, undo_changes): a
// token of version form D (storage.ParseVersionAt), its store one of the
// wiki's (a bare id only where it is kept whole) and its id written as
// that store names its versions (git's sha or its start of 7 digits, the
// SQLite store's decimal id): the gate before any such version reaches a
// history (Access.HistoryOfVersion). Whether the store has it, its
// answer says (ErrNoVersion: none). A store that can't be opened, or the
// asker can't see, takes none, alike.
func (sh *Shared) Version(text string) (storage.VersionAt, bool) {
	v, _, ok := sh.HistoryOfVersion(text)
	return v, ok
}

// PageVersion: the version text names at a door that names the page
// slug (/revision/, /diff/, /restore/, restore-deleted, MCP history and
// restore_page), as the page's log is looked in for it: a token of
// version form D whose id is written as the store slug's file is kept in
// names its versions; for a bare id or a token of that store the id, as
// that store names it; for a token of another store (one that isn't the
// wiki's, or can't be opened, alike) the text as it is, which no
// version in the log is (no id holds "@"), so the door answers it
// exactly as a version the page hasn't, and which is never handed to a
// store. False for anything else, as a version no store's form takes.
func (sh *Shared) PageVersion(slug, text string) (string, bool) {
	v, ok := storage.ParseVersionAt(text)
	if !ok {
		return "", false
	}
	key, h, err := sh.HistoryOfRel(slug + ".md")
	if err != nil || !storage.VersionForm(h, string(v.ID)) {
		return "", false
	}
	if v.Store != "" && v.Store != key {
		return text, true
	}
	return string(v.ID), true
}

// CommitOf: the commit the version v names, its id whole in v's store, and what
// it says it did (history.CommitWhat: its subject, an assistant's without
// its mark); false for none: a store that isn't the wiki's or can't be
// opened, an id not of its store's form, and where the history couldn't
// say.
func (sh *Shared) CommitOf(v storage.VersionAt) (full storage.VersionAt, what string, ok bool) {
	h, err := sh.HistoryIn(v.Store)
	if err != nil || !storage.VersionForm(h, string(v.ID)) {
		return storage.VersionAt{}, "", false
	}
	c, err := h.Change(context.Background(), v.ID)
	if err != nil {
		return storage.VersionAt{}, "", false
	}
	return storage.VersionAt{Store: v.Store, ID: c.ID}, history.CommitWhat(history.Subject(c.Message), history.CommitMarkOfMessage(c.Message)), true
}
