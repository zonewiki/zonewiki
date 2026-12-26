//go:build sqlitestore

package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

// On SQLite a draft's co-writers are named on the version that takes it
// in, by Also or Writes (it lands no files on disk: no Paths).
func TestASQLiteLandNamesTheDraftsCoWriters(t *testing.T) {
	coWritersLanded(t, openStoreSQLite, coWritersCases("also", "writes"))
}

// coWritersUnread: a SQLite store whose drafts can't be read
// (Unversioned fails), its landings as SQLite's.
type coWritersUnread struct{ *sqlitestore.Store }

func (coWritersUnread) Unversioned(context.Context, storage.UnversionedAsk) ([]storage.Unversioned, error) {
	return nil, errors.New("drafts unread")
}

// A landing whose drafts' writers can't be read is refused, nothing
// written: never a version without its co-writers.
func TestASQLiteLandRefusesWhereTheDraftCantBeRead(t *testing.T) {
	ctx := context.Background()
	unread := false
	setAlone(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			s, err := sqlitestore.Open(ctx, db, rules, sqlitestore.Options{NoSync: !sync})
			if err != nil {
				return nil, err
			}
			t.Cleanup(func() { s.Close() })
			if unread {
				return coWritersUnread{s}, nil
			}
			return s, nil
		}})
	st := startedStore(t, nil)
	st.Cfg.Caps = openStore.Caps
	rules := storage.NameRules{Page: func(string) bool { return true }}
	st.OpenPages(rules)
	text := "# Draft\n"
	for _, user := range []string{"bob", "alice"} {
		if _, err := st.LandWrites(ctx, Landing{User: user, Message: "Edit", Draft: true, Writes: []storage.Write{{Rel: "main/a.md", Text: &text}}}); err != nil {
			t.Fatal(err)
		}
	}
	st.ClosePages()
	unread = true
	pages := st.OpenPages(rules)
	other := "# Other\n"
	for _, l := range []Landing{
		{User: "alice", Message: "Save", Also: []string{filepath.Join(st.Cfg.Data, "main", "a.md")}},
		{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: "main/a.md", Text: &other}}},
		{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: "main/b.md", Text: &other}}},
	} {
		if _, err := st.LandWrites(ctx, l); err == nil {
			t.Errorf("%+v: landed, want refused", l)
		}
	}
	n := 0
	if err := r5WholeHistory(pages).Log(ctx, storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { n++; return true }); err != nil || n != 0 {
		t.Errorf("%d versions, %v; want none written", n, err)
	}
	if got, _, err := pages.Read(ctx, "main/a"); err != nil || got != text {
		t.Errorf("a.md: %q, %v; want the draft as it was", got, err)
	}
}
