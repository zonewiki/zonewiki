package store

import (
	"context"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// The reads of a store's own History (storage.History, as portHistory
// opens it) the tests of the removed string readers (Head, IsAncestor,
// CommittedSince, GitShow, GitBlob, LatestShas, NewestFirst, HistorySince,
// OldestCommit, RemovalsSince, LastRemoval) ask now: each a plain call,
// the error it answers handed on, no refusal of its own.

// portHistory: the history the tests' reads are asked of, and a context
// within GitTimeout to ask it in: main/'s of a started wiki on git, opened
// as the git store's is (storeHistory; rels are the repository's, without
// main/), the whole wiki's (Store.history) on a store that keeps it whole.
func portHistory(st *Store) (h storage.History, ctx context.Context, cancel context.CancelFunc, err error) {
	if openStore != nil {
		return st.history()
	}
	main := gitStoreMain(st)
	ctx, cancel = context.WithTimeout(context.Background(), history.GitTimeout)
	if h, err = storeHistory(main.dir(), &main.drafts); err != nil {
		cancel()
	}
	return h, ctx, cancel, err
}

// portHeadErr: History's Head; an error where it couldn't say.
func portHeadErr(st *Store) (storage.Version, error) {
	h, ctx, cancel, err := portHistory(st)
	if err != nil {
		return "", err
	}
	defer cancel()
	return h.Head(ctx)
}

// commitsHead: the commit HEAD is at, failing the test where the history
// couldn't say.
func commitsHead(t *testing.T, st *Store) string {
	t.Helper()
	v, err := portHeadErr(st)
	if err != nil {
		t.Fatal("Head couldn't say:", err)
	}
	return string(v)
}

// portChanges: the versions History's Log picks for ask, newest first.
func portChanges(st *Store, ask storage.LogAsk) (out []storage.Change, err error) {
	h, ctx, cancel, err := portHistory(st)
	if err != nil {
		return nil, err
	}
	defer cancel()
	err = h.Log(ctx, ask, func(c storage.Change) bool {
		out = append(out, c)
		return true
	})
	return out, err
}

// portIDs: the ids of portChanges.
func portIDs(st *Store, ask storage.LogAsk) ([]string, error) {
	cs, err := portChanges(st, ask)
	var ids []string
	for _, c := range cs {
		ids = append(ids, string(c.ID))
	}
	return ids, err
}

// portText: History's TextAt of rel (relative to main/) at version v.
func portText(st *Store, v, rel string) (string, error) {
	h, ctx, cancel, err := portHistory(st)
	if err != nil {
		return "", err
	}
	defer cancel()
	return h.TextAt(ctx, storage.Version(v), rel)
}

// portChangesOf: History's Changes of the versions ids, by id, moves
// found or not (the reads CommitsChanges, CommitsRenames and RenamedTo
// made before R5 removed them).
func portChangesOf(st *Store, ids []string, moves bool) (map[string]storage.Change, error) {
	h, ctx, cancel, err := portHistory(st)
	if err != nil {
		return nil, err
	}
	defer cancel()
	vs := make([]storage.Version, 0, len(ids))
	for _, id := range ids {
		vs = append(vs, storage.Version(id))
	}
	out := map[string]storage.Change{}
	err = h.Changes(ctx, vs, storage.ChangesAsk{Moves: moves}, func(c storage.Change) bool {
		out[string(c.ID)] = c
		return true
	})
	return out, err
}

// portMoves: what each of cs moved, old → new, by id (a merge's none).
func portMoves(cs map[string]storage.Change) map[string]map[string]string {
	got := map[string]map[string]string{}
	for id, c := range cs {
		for _, f := range c.Files {
			if f.How == storage.Moved && len(c.Parents) < 2 {
				if got[id] == nil {
					got[id] = map[string]string{}
				}
				got[id][f.From] = f.Rel
			}
		}
	}
	return got
}

// portRenamedTo: the file version v moved to make rel ("": none) and the
// lines the move added and deleted, as History's Log of rel up to v
// gives them; an error where the history couldn't say.
func portRenamedTo(st *Store, v, rel string) (added, deleted int, old string, err error) {
	cs, err := portChanges(st, storage.LogAsk{Rel: rel, Upto: storage.Version(v), Max: 1, Files: true, Moves: true, Lines: true})
	if err != nil || len(cs) == 0 || string(cs[0].ID) != v {
		return 0, 0, "", err
	}
	for _, f := range cs[0].Files {
		if f.Rel == rel && f.How == storage.Moved {
			return max(f.Added, 0), max(f.Deleted, 0), f.From, nil
		}
	}
	return 0, 0, "", nil
}
