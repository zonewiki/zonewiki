//go:build sqlitestore

package store

import (
	"testing"
	"zonewiki/internal/storage"
)

// On SQLite, which keeps every space in its one store (format 1-3's
// contract, place.KeptWholeOf), a commit's message is stored as written:
// a same-space rename, a summary naming another space's page or a
// private one, and a Source trailer keep their paths. The doors hide
// what a reader can't see (CommitSaid), not the store's write rule.
func TestOnSQLiteACommitsMessageIsStoredAsWritten(t *testing.T) {
	st := openStoreSQLite(t)
	text := "# A\n"
	for _, message := range []string{
		"Rename main/a to main/b",
		"Edit main/a: as dev/x, from ~/alice/home/salary",
		"Edit main/a\n\nAssistant: claude\nSource: https://zone.example/dev/plan",
	} {
		var v string
		if logged := openStoreStderr(t, func() { v = x5Land(t, st, message, storage.Write{Rel: "main/a.md", Text: &text}) }); logged != "" {
			t.Errorf("%q logged %q, want nothing", message, logged)
		}
		cs, err := portChangesOf(st, []string{v}, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := cs[v].Message; got != message {
			t.Errorf("%q stored as %q, want it as written", message, got)
		}
		text += "x\n"
	}
}
