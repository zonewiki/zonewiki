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
		if err := st.SequenceHistoryRefused(key); err == nil || err.Error() != msgSequenceNoStore.With().String() {
			t.Errorf("%s, not listed: %v, want refused as no such store", key, err)
		}
	}
	st = firstWriteStore(t, false)
	if re, ok := refusal.RefusalOf(st.SequenceHistoryRefused("~/alice/journal")); !ok || re.Kind != refusal.RefusedConflict {
		t.Errorf("without history: %v, want refused as keeping none", re)
	}
}
