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

// latestVersion: one of the wiki's newest versions, with its store.
type latestVersion struct {
	Version storage.VersionAt
	storage.Change
}

// LatestVersions: the wiki's n newest versions, its stores' merged
// (Access.LogOfStores), newest first (a version never before its children in
// its store), each with its files (none for a version that changed no
// file, as git lists one); none for n < 1. An error where a store's
// history couldn't give them, or the wiki's store keeps none: never an
// empty list for a failure.
func (sh *Shared) LatestVersions(ctx context.Context, n int) ([]latestVersion, error) {
	if n < 1 {
		return nil, nil
	}
	var out []latestVersion
	if err := sh.LogOfStores(ctx, storage.LogAll{In: storage.Whole(), Max: n, Files: true}, func(v storage.VersionAt, c storage.Change) bool {
		out = append(out, latestVersion{v, c})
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
	out := history.RecentCommits{Files: map[string][]storage.VersionAt{}, Tasks: map[storage.VersionAt]history.TaskMark{}}
	latest, err := sh.LatestVersions(context.Background(), history.UndoWindow)
	if err != nil {
		return out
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
