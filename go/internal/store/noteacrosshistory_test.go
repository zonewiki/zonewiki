package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// A move into a listed store the table lacks (a space made, nothing in
// it yet) isn't refused by its checks as none of the wiki's stores: its
// first write makes it (firstWriteStores), with history where the wiki
// keeps it; asking makes nothing. A store not listed keeps its refusal,
// and without history the listed one is refused as keeping none.
func TestSequenceHistoryRefusedListedStoreNotMadeYet(t *testing.T) {
	st := firstWriteStore(t, true)
	if err := st.SequenceHistoryRefused("~/alice/journal"); err != nil {
		t.Errorf("~/alice/journal, listed, not made: %v, want nil", err)
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "~", "alice", "journal")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("asking made its folder: %v", err)
	}
	for _, key := range []storage.StoreKey{"ops", "~/bob/home", "~/alice/notes"} {
		if err := st.SequenceHistoryRefused(key); err == nil || err.Error() != MsgSequenceNoStore.With().String() {
			t.Errorf("%s, not listed: %v, want refused as no such store", key, err)
		}
	}
	st = firstWriteStore(t, false)
	if re, ok := refusal.RefusalOf(st.SequenceHistoryRefused("~/alice/journal")); !ok || re.Kind != refusal.RefusedConflict {
		t.Errorf("without history: %v, want refused as keeping none", re)
	}
}

// madeOnFirstWrite fails closed: where the registry can't be read it
// answers the error (the move refused with why), and so where the table is
// refused; without a table the wiki's folders give (a test's) a store the
// table lacks is none a first write makes.
func TestMadeOnFirstWriteFailsClosed(t *testing.T) {
	st := firstWriteStore(t, true)
	st.Current.Store(st.Settings().WithSpaceBook(nil))
	if made, err := st.madeOnFirstWrite("~/alice/journal"); made || err == nil {
		t.Errorf("the registry unread: %v, %v; want false and its error", made, err)
	}
	if err := st.SequenceHistoryRefused("~/alice/journal"); err == nil {
		t.Error("the registry unread: the move's check answers nil")
	}
	st = firstWriteStore(t, true)
	st.repos.Lock()
	st.repos.refused = errors.New("refused")
	st.repos.Unlock()
	if made, err := st.madeOnFirstWrite("~/alice/journal"); made || err == nil {
		t.Errorf("a table refused: %v, %v; want false and its error", made, err)
	}
	st.repos.Lock()
	st.repos.refused, st.repos.found = nil, false
	st.repos.Unlock()
	if made, err := st.madeOnFirstWrite("~/alice/journal"); made || err != nil {
		t.Errorf("a table not found: %v, %v; want false, nil", made, err)
	}
}
