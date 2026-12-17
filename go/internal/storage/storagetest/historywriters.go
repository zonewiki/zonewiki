// The unversioned files' writers (RunHistoryWriters): a draft's Land
// names its writer in Unversioned, and since when (the draft's Land, a
// later draft moving it), each draft its own (another writer's never
// read as yours, nor as nobody's), a hand edit nobody, a version
// that takes a draft in forgets its writer, and its author's address
// (Landing.Email) is read back in Log.

package storagetest

import (
	"context"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// HandEdit: text written at rel beside the store, as a person editing
// the wiki's files would (no Land).
type HandEdit func(t *testing.T, st storage.Pages, rel, text string)

// RunHistoryWriters: the writers' contract for the store named store;
// make's stores are whole stores (storage.Store: they land and keep a
// History; a store that takes its authors from elsewhere, as git's, gives
// "user <user@zone>"), edit writes by hand.
func RunHistoryWriters(t *testing.T, store string, make StoreMaker, edit HandEdit) {
	t.Helper()
	st := make(t, Rules(), storage.Hooks{}, landWiki)
	whole, ok := st.(storage.Store)
	if !ok {
		t.Fatalf("the %s store isn't a whole store (storage.Store)", store)
	}
	h, l := storage.History(whole), storage.Lander(whole)
	ctx := context.Background()
	draft := func(user, rel, text string) {
		t.Helper()
		if _, err := l.Land(ctx, storage.Landing{User: user, Draft: true, Writes: []storage.Write{{Rel: rel, Text: Text(text)}}}); err != nil {
			t.Fatalf("%s's draft of %s: %v", user, rel, err)
		}
	}
	before := time.Now()
	draft("alice", "notes/a.md", "# A\nalice's\n")
	alices := time.Now()
	historyWritersSince(t, h, "notes/a.md", before, alices)
	draft("bob", "notes/b.md", "# B\nbob's\n")
	draft("bob", "notes/new.md", "# New\n")
	edit(t, st, "index.md", "# Home\nby hand\n")
	edit(t, st, "loose.md", "# Loose\n")
	historyWritersWant(t, h, storage.UnversionedAsk{In: storage.Whole()},
		[]string{"M index.md ", "M notes/a.md alice", "M notes/b.md bob", "? loose.md ", "? notes/new.md bob"})
	historyWritersWant(t, h, storage.UnversionedAsk{Rel: "notes/b.md"}, []string{"M notes/b.md bob"})
	historyWritersWant(t, h, storage.UnversionedAsk{In: storage.Under("notes")},
		[]string{"M notes/a.md alice", "M notes/b.md bob", "? notes/new.md bob"})
	before = time.Now()
	draft("alice", "notes/a.md", "# A\nalice's again\n")
	historyWritersSince(t, h, "notes/a.md", before, time.Now())

	// bob's draft taken into alice's version: nobody's once edited by hand again.
	if _, err := l.Land(ctx, storage.Landing{User: "alice", Email: "alice@zone", Message: "both", Also: []string{"notes/a.md", "notes/b.md"}}); err != nil {
		t.Fatalf("landing the drafts: %v", err)
	}
	var authors []string
	err := h.Log(ctx, storage.LogAsk{In: storage.Whole(), Max: 1}, func(c storage.Change) bool {
		authors = append(authors, c.Author+" <"+c.Email+">")
		return true
	})
	if err != nil || !slices.Equal(authors, []string{"alice <alice@zone>"}) {
		t.Errorf("the version's author: %q, %v; want alice <alice@zone>", authors, err)
	}
	edit(t, st, "notes/b.md", "# B\nby hand\n")
	historyWritersWant(t, h, storage.UnversionedAsk{In: storage.Under("notes")}, []string{"M notes/b.md ", "? notes/new.md bob"})
}

// historyWritersSince: rel's Since, as Unversioned of it says, is from
// from to to.
func historyWritersSince(t *testing.T, h storage.History, rel string, from, to time.Time) {
	t.Helper()
	us, err := h.Unversioned(context.Background(), storage.UnversionedAsk{Rel: rel})
	if err != nil || len(us) != 1 || us[0].Since.Before(from) || us[0].Since.After(to) {
		t.Errorf("Unversioned of %s: %+v, %v; want it since a time from %v to %v", rel, us, err, from, to)
	}
}

// historyWritersWant: Unversioned of ask, each file as "How rel writer",
// sorted, is want.
func historyWritersWant(t *testing.T, h storage.History, ask storage.UnversionedAsk, want []string) {
	t.Helper()
	us, err := h.Unversioned(context.Background(), ask)
	var got []string
	for _, u := range us {
		got = append(got, string(rune(u.How))+" "+u.Rel+" "+u.Writer)
	}
	slices.Sort(got)
	slices.Sort(want)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Unversioned(%+v): %q %v, want %q", ask, got, err, want)
	}
}
