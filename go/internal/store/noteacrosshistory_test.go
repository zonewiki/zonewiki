package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// A move into a listed store not made yet is refused by its checks with
// why, with history and without, not as none of the wiki's stores; asking
// makes nothing. A store not listed keeps its refusal.
func TestSequenceHistoryRefusedListedStoreNotMadeYet(t *testing.T) {
	t.Parallel()
	st := scannedStore(t, true)
	if err := st.SequenceHistoryRefused("~/alice/journal"); !errors.Is(err, router.ErrNotMade) {
		t.Errorf("~/alice/journal, listed, not made: %v, want ErrNotMade", err)
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "~", "alice", "journal")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("asking made its folder: %v", err)
	}
	for _, key := range []storage.StoreKey{"ops", "~/bob/home", "~/alice/notes"} {
		if err := st.SequenceHistoryRefused(key); err == nil || err.Error() != MsgSequenceNoStore.With().String() {
			t.Errorf("%s, not listed: %v, want refused as no such store", key, err)
		}
	}
	st = scannedStore(t, false)
	if err := st.SequenceHistoryRefused("~/alice/journal"); !errors.Is(err, router.ErrNotMade) {
		t.Errorf("without history: %v, want ErrNotMade", err)
	}
}

// The move's check fails closed: where the registry can't be read, or the
// table is refused, it answers that error.
func TestSequenceHistoryRefusedFailsClosed(t *testing.T) {
	t.Parallel()
	st := scannedStore(t, true)
	st.Current.Store(st.Settings().WithSpaceBook(nil))
	if err := st.SequenceHistoryRefused("~/alice/journal"); err == nil || err.Error() == MsgSequenceNoStore.With().String() {
		t.Errorf("the registry unread: %v, want its error", err)
	}
	st = scannedStore(t, true)
	refused := errors.New("refused")
	set(t, &st.repos.refused, refused)
	if err := st.SequenceHistoryRefused("~/alice/journal"); !errors.Is(err, refused) {
		t.Errorf("a table refused: %v, want why", err)
	}
}
