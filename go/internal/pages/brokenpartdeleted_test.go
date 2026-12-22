package pages

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// On SQLite the damaged row of a removal in garden, which bob isn't in,
// read for the first time, takes nothing from his Deleted Pages; alice,
// who is in it, is refused.
func TestOnSQLiteDeletedPagesPastADamagedRemovalNotSeen(t *testing.T) {
	cn := grepSeenOnSQLite(t, func(s storage.Store) storage.Store { return s })
	deletedB6Gone(t, cn, "main/gone.md", "# Gone\n")
	deletedB6Gone(t, cn, "garden/gone.md", "# Gone\n")
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(cn.Cfg.Data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE changes SET before = 'broken' WHERE rel = 'garden/gone.md' AND how = 3"); err != nil {
		t.Fatal(err)
	}
	if got, err := cn.DeletedPagesFor(&shared.Req{User: access.AsUser("alice")}); err == nil {
		t.Errorf("alice's deleted pages: %+v, no error", got)
	}
	var slugs []string
	for _, p := range must(cn.DeletedPagesFor(&shared.Req{User: access.AsUser("bob")})) {
		slugs = append(slugs, p.Slug)
	}
	if !slices.Equal(slugs, []string{"main/gone"}) {
		t.Errorf("bob's deleted pages: %q; want main/gone alone", slugs)
	}
}
