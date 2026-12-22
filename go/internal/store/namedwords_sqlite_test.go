//go:build sqlitestore

package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On the SQLite store the history that says a wiki never had a user is
// its versions': Zonewiki's alone name the way of such a wiki; a user's,
// or no database to read, don't. And a naming refused for a user's
// version names a backup in format 4, not Zonewiki 0.8.
func TestSQLiteNamedWords(t *testing.T) {
	for _, c := range []struct {
		user  string
		never bool
	}{{"", true}, {"alice", false}} {
		st := openStoreSQLite(t)
		startKindSQLiteLand(t, st, c.user, "main/home.md")
		namedWordsWrite(t, st, FormatFileName, "4\n")
		if err := st.usersLost(); err == nil || strings.Contains(err.Error(), namedWordsNever) != c.never {
			t.Errorf("a version by %q: %v; want never had a user named: %v", c.user, err, c.never)
		}
		namedWordsWrite(t, st, FormatFileName, "4 unnamed\n")
		err := st.HadUsersBefore()
		if c.never && err != nil || !c.never && (err == nil || !strings.Contains(err.Error(), "alice made changes") ||
			!strings.Contains(err.Error(), "from one backup") || strings.Contains(err.Error(), "0.8")) {
			t.Errorf("a version by %q: the naming: %v", c.user, err)
		}
	}
	st := dbMissingStore(t)
	namedWordsWrite(t, st, FormatFileName, "4\n")
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, DBName)); err == nil {
		t.Fatal("a database is there")
	}
	if err := st.usersLost(); err == nil || strings.Contains(err.Error(), namedWordsNever) {
		t.Errorf("no database: %v", err)
	}
}
