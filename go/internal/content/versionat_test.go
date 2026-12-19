package content

import (
	"testing"
	"zonewiki/internal/storage"
)

// undoVersionsAt: texts as an undo's door hands them on, each read as a
// version of the form alone (storage.ParseVersionAt: whether a store has
// it is the undo's to say); fails the test for one that isn't.
func undoVersionsAt(t *testing.T, texts ...string) []storage.VersionAt {
	t.Helper()
	out := make([]storage.VersionAt, len(texts))
	for i, text := range texts {
		v, ok := storage.ParseVersionAt(text)
		if !ok {
			t.Fatalf("%q: no version's form", text)
		}
		out[i] = v
	}
	return out
}
