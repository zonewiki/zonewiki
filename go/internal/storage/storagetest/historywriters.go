// The unversioned files' writers (RunHistoryWriters): a draft's Land
// names its writer in Unversioned, each draft its own (another writer's
// never read as yours, nor as nobody's), a hand edit nobody, and a
// version that takes a draft in forgets its writer.

package storagetest

import (
	"context"
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// HandEdit: text written at rel beside the store, as a person editing
// the wiki's files would (no Land).
type HandEdit func(t *testing.T, st storage.Pages, rel, text string)

// RunHistoryWriters: the writers' contract for the store named store (as
// historyYet names it); make's stores land (storage.Lander), edit writes
// by hand.
func RunHistoryWriters(t *testing.T, store string, make StoreMaker, edit HandEdit) {
	t.Helper()
	st := make(t, Rules(), storage.Hooks{}, landWiki)
	h, has := storage.HistoryOf(st)
	if piece, listed := historyYet[store]; !has {
		if !listed {
			t.Fatalf("the %s store keeps no History, and historyYet doesn't name the piece that brings it", store)
		}
		t.Skipf("the %s store keeps no History yet (%s)", store, piece)
	}
	l, ok := st.(storage.Lander)
	if !ok {
		t.Fatalf("the %s store keeps a History but doesn't land", store)
	}
	ctx := context.Background()
	draft := func(user, rel, text string) {
		t.Helper()
		if _, err := l.Land(ctx, storage.Landing{User: user, Draft: true, Writes: []storage.Write{{Rel: rel, Text: Text(text)}}}); err != nil {
			t.Fatalf("%s's draft of %s: %v", user, rel, err)
		}
	}
	draft("alice", "notes/a.md", "# A\nalice's\n")
	draft("bob", "notes/b.md", "# B\nbob's\n")
	draft("bob", "notes/new.md", "# New\n")
	edit(t, st, "index.md", "# Home\nby hand\n")
	edit(t, st, "loose.md", "# Loose\n")
	historyWritersWant(t, h, storage.UnversionedAsk{In: storage.Whole()},
		[]string{"M index.md ", "M notes/a.md alice", "M notes/b.md bob", "? loose.md ", "? notes/new.md bob"})
	historyWritersWant(t, h, storage.UnversionedAsk{Rel: "notes/b.md"}, []string{"M notes/b.md bob"})
	historyWritersWant(t, h, storage.UnversionedAsk{In: storage.Under("notes")},
		[]string{"M notes/a.md alice", "M notes/b.md bob", "? notes/new.md bob"})

	// bob's draft taken into alice's version: nobody's once edited by hand again.
	if _, err := l.Land(ctx, storage.Landing{User: "alice", Message: "both", Also: []string{"notes/a.md", "notes/b.md"}}); err != nil {
		t.Fatalf("landing the drafts: %v", err)
	}
	edit(t, st, "notes/b.md", "# B\nby hand\n")
	historyWritersWant(t, h, storage.UnversionedAsk{In: storage.Under("notes")}, []string{"M notes/b.md ", "? notes/new.md bob"})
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
