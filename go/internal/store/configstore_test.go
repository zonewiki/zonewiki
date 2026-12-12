package store

import "testing"

// configStore: a store of its own (as testStore) whose settings file is
// text, read and put in effect as a start reads it (NewIn).
func configStore(t *testing.T, text string) *Store {
	t.Helper()
	st, err := NewIn(t.TempDir(), nil, text, func(Commit) {}, func() {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	return st
}
