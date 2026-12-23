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
// its database there) is told to put it back, never that it is an
// older Zonewiki's. Without the database it is told as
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
	if err := FormatRefusalIn(dir); err == nil || !strings.Contains(err.Error(), "has lost its "+FormatFileName+": put it back") || strings.Contains(err.Error(), "0.8") {
		t.Errorf("the format file lost: %v, want told to put it back", err)
	}
}

// A build on another store (SQLite) names for a wiki in format 3 the
// command that moves it, of the build that has it, and for an older one
// no build at all, from the folder's taking (a start) and FormatRefusalIn
// (the commands) alike.
func TestFormatRefusalOnAnotherStoreNamesTheGitBuild(t *testing.T) {
	set(t, &openStore, &Opener{Caps: storage.Caps{History: true}})
	for format, says := range map[string]string{"3\n": "run zonewiki format of the build with the git store", "2\n": runsOn08} {
		dir := formatRefusalWiki(t, format, "", false)
		// Never started: the subject is the folder before its start.
		st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { settleStore(st) })
		cfg := *st.Cfg
		cfg.Data = dir
		for who, err := range map[string]error{"TakeFolder": st.TakeFolder(&cfg), "FormatRefusalIn": FormatRefusalIn(dir)} {
			if err == nil || !strings.Contains(err.Error(), says) {
				t.Errorf("format %q, %s: %v, want %q", format, who, err, says)
			}
		}
	}
}
