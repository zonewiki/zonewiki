//go:build sqlitestore

package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The database's own files at a SQLite wiki's root are the store's: a
// start says none of them as no store's place, and still says what else
// lies there.
func TestSQLiteStartSaysNotItsDatabaseIsNoOnes(t *testing.T) {
	st := dbMissingStore(t)
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatalf("a new wiki's start: %v", err)
	}
	for _, name := range append([]string{"notes.txt"}, DBFiles()[1:]...) {
		f, err := os.OpenFile(filepath.Join(st.Cfg.Data, name), os.O_CREATE, 0o600) // -wal and -shm are there while it is open
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	var err error
	log := finishStderr(t, func() { err = st.StartFolder(st.Settings()) })
	if err != nil {
		t.Fatalf("the next start: %v", err)
	}
	if strings.Contains(log, filepath.Join(st.Cfg.Data, DBName)) {
		t.Errorf("the start says the database is no store's: %q", log)
	}
	if n := strings.Count(log, filepath.Join(st.Cfg.Data, "notes.txt")+" is no store's place"); n != 1 {
		t.Errorf("notes.txt said %d times in %q, want once", n, log)
	}
}
