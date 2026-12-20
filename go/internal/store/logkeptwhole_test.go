package store

import (
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// LogKeptWhole asks the whole wiki's history as its one store's Log does
// (the format's pass over the old history, D6): newest first, until see
// says no more; an error from a store with no repository, never no
// versions.
func TestLogKeptWholeAsksTheOneStore(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	a1 := pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	b1 := pageHistoryWrite(t, st, "b.md", "# B\n", "Create b")
	var ids []string
	err := st.LogKeptWhole(storage.LogAsk{In: storage.Whole(), Files: true}, func(c storage.Change) bool {
		ids = append(ids, string(c.ID))
		return len(ids) < 1
	})
	if err != nil || !slices.Equal(ids, []string{b1}) {
		t.Errorf("the log %v (%v), want only %s before %s", ids, err, b1, a1)
	}
	if err := testStore(t, nil).LogKeptWhole(storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { return true }); err == nil {
		t.Error("a store with no repository gave a log")
	}
}
