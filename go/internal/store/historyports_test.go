package store

import (
	"io"
	"testing"
	"zonewiki/internal/storage"
)

// The reads of the store's own History (storage.History, as st.history
// opens it) the tests of the removed string readers (Head, IsAncestor,
// CommittedSince, GitShow, GitBlob, LatestShas, NewestFirst, HistorySince,
// OldestCommit, RemovalsSince, LastRemoval) ask now: each a plain call,
// the error it answers handed on, no refusal of its own.

// portHeadErr: History's Head; an error where it couldn't say.
func portHeadErr(st *Store) (storage.Version, error) {
	h, ctx, cancel, err := st.history()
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
	h, ctx, cancel, err := st.history()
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

// portText: History's TextAt of rel (relative to the wiki) at version v.
func portText(st *Store, v, rel string) (string, error) {
	h, ctx, cancel, err := st.history()
	if err != nil {
		return "", err
	}
	defer cancel()
	return h.TextAt(ctx, storage.Version(v), rel)
}

// portBlob: History's OpenAt of rel at version v, read whole.
func portBlob(st *Store, v, rel string) ([]byte, error) {
	h, ctx, cancel, err := st.history()
	if err != nil {
		return nil, err
	}
	defer cancel()
	f, err := h.OpenAt(ctx, storage.Version(v), rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// portRemoval: the history's removal rm as a Removal, its day in the
// wiki's zone.
func portRemoval(st *Store, rm storage.Removal) Removal {
	return Removal{Sha: string(rm.Version), Parent: string(rm.Parent), Date: rm.At.In(st.Zone()).Format("2006-01-02"),
		Path: rm.Rel, To: rm.To}
}

// portRemovals: History's Deleted of the whole wiki after the version
// after ("": from the start), as Removals, newest first.
func portRemovals(st *Store, after string) (rs []Removal, err error) {
	h, ctx, cancel, err := st.history()
	if err != nil {
		return nil, err
	}
	defer cancel()
	err = h.Deleted(ctx, storage.DeletedAsk{In: storage.Whole(), After: storage.Version(after)}, func(rm storage.Removal) bool {
		rs = append(rs, portRemoval(st, rm))
		return true
	})
	return rs, err
}

// portRemovalsOf: History's Deleted of the one file rel, as Removals,
// newest first.
func portRemovalsOf(st *Store, rel string) (rs []Removal, err error) {
	h, ctx, cancel, err := st.history()
	if err != nil {
		return nil, err
	}
	defer cancel()
	err = h.Deleted(ctx, storage.DeletedAsk{Rel: rel}, func(rm storage.Removal) bool {
		rs = append(rs, portRemoval(st, rm))
		return true
	})
	return rs, err
}

// portSince: the first version after v (up to HEAD) that touched
// something under one of the folders (none: anything), as History's Log
// gives it; none where there is none; an error where the history couldn't
// say, and where v isn't in HEAD's line (storage.ErrNoVersion).
func portSince(st *Store, v string, folders ...string) ([]storage.Change, error) {
	scope := storage.Whole()
	if len(folders) > 0 {
		scope = storage.Under(folders...)
	}
	return portChanges(st, storage.LogAsk{In: scope, After: storage.Version(v), Max: 1})
}
