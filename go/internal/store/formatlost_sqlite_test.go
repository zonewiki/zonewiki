//go:build sqlitestore

package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// A wiki in SQLite that lost its format file alone (its session key and
// its database there) is told to put it back, never to start Zonewiki
// 0.9, which doesn't take it on. Without the database it is told as
// before.
func TestFormatRefusalInLostFormatFileSQLite(t *testing.T) {
	set(t, &openStore, &Opener{Caps: storage.Caps{History: true}}) // opened by nothing here
	dir := formatRefusalWiki(t, "", "", true)
	if err := FormatRefusalIn(dir); err == nil || strings.Contains(err.Error(), "put it back") {
		t.Errorf("no database there: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, DBName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := FormatRefusalIn(dir); err == nil || !strings.Contains(err.Error(), "has lost its "+FormatFileName+": put it back") || strings.Contains(err.Error(), "0.9") {
		t.Errorf("the format file lost: %v, want told to put it back", err)
	}
}
