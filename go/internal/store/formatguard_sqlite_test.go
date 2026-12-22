//go:build sqlitestore

package store

import (
	"os"
	"path/filepath"
	"testing"
)

// A wiki in SQLite has the guard too: its first start writes it, the
// next puts a lost one back.
func TestSQLiteFormatGuard(t *testing.T) {
	st := dbMissingStore(t)
	for _, when := range []string{"a new wiki", "the guard lost"} {
		if err := st.StartFolder(st.Settings()); err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		formatGuardIs(t, st.Cfg.Data, "4\n")
		if err := os.RemoveAll(filepath.Join(st.Cfg.Data, ".zone-format")); err != nil {
			t.Fatal(err)
		}
	}
}
