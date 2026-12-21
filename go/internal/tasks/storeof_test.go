package tasks

import (
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// sameStore compares where both rels are kept and whether a store keeps
// them at all: a rel in no store (ok false, key "") is never in one store
// with a rel of SQLite's one store "", nor with a git store's.
func TestStoreOfSameStoreAsksOK(t *testing.T) {
	t.Parallel()
	m := taskFilesMend{storeOf: func(rel string) (storage.StoreKey, string, bool) {
		key, _, _ := strings.Cut(rel, "/")
		switch key {
		case "none":
			return "", "", false
		case "whole":
			return "", rel, true
		}
		return storage.StoreKey(key), rel, true
	}}
	for _, c := range []struct {
		from, at string
		want     bool
	}{
		{"whole/a", "whole/b", true},
		{"main/a", "main/b", true},
		{"none/a", "none/b", true},
		{"main/a", "dev/b", false},
		{"none/a", "whole/b", false},
		{"whole/a", "none/b", false},
		{"none/a", "main/b", false},
	} {
		if got := m.sameStore(c.from, c.at); got != c.want {
			t.Errorf("sameStore(%s, %s) = %v, want %v", c.from, c.at, got, c.want)
		}
	}
}
