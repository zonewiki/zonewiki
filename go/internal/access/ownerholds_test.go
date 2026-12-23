package access

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/store/storetest"
)

// putTestFile writes text to rel in wk's data, for a test.
func putTestFile(t *testing.T, ac *Access, rel, text string) {
	t.Helper()
	if storetest.KeptWhole() { // a file by hand in the wiki's own store
		accessByHand(t, ac, rel, &text)
		return
	}
	path := filepath.Join(ac.Cfg.Data, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const oneTaskJSON = `[{"id":"t1","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
