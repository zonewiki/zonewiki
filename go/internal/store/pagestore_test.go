package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
)

// pagestoreRules: the name rules the tests open the pages on (any name).
var pagestoreRules = storage.NameRules{Page: pagestoreAny, File: pagestoreAny}

// pagestoreAny: every name passes.
func pagestoreAny(string) bool { return true }

// A store of the pages that couldn't be opened (the wiki's folder not
// there yet: a mount not ready) fails every call, never "no page", and is
// tried again on the next: the folder there, its pages are read; and the
// store opened once answers a caller with other name rules by an error,
// never with the store held to the first ones.
func TestPagestoreOpensAgainAfterAFailedOpen(t *testing.T) {
	st := testStore(t, map[string]string{"a": "# A\n"})
	ctx := context.Background()
	data := st.Cfg.Data
	st.Cfg.Data = filepath.Join(t.TempDir(), "later")
	if _, _, err := st.OpenPages(pagestoreRules).Read(ctx, "a"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read in a folder that isn't there: %v", err)
	}
	if err := os.Symlink(data, st.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if text, _, err := st.OpenPages(pagestoreRules).Read(ctx, "a"); err != nil || text != "# A\n" {
		t.Errorf("Read once the folder is there: %q, %v", text, err)
	}
	other := storage.NameRules{Page: func(string) bool { return false }, File: pagestoreAny}
	if _, _, err := st.OpenPages(other).Read(ctx, "a"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read on other rules: %v", err)
	}
	if err := st.OpenPages(other).Names(ctx, storage.Whole(), func(string) bool { return true }); err == nil {
		t.Error("Names on other rules: no error")
	}
}
