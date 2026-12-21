package store

import (
	"context"
	"strings"
	"testing"
)

// takeFolderRefusesStoreList: every reader of the store list answers the
// table's error while it refuses, never "nothing there": no repository,
// no users in the history, the folder used, no drafts, no size, no
// history of the whole.
func takeFolderRefusesStoreList(t *testing.T, st *Store) {
	t.Helper()
	if there, err := st.anyRepository(); err == nil {
		t.Errorf("anyRepository: %v, nil error; want refused", there)
	}
	if user, err := st.usersInHistory(); err == nil {
		t.Errorf("usersInHistory: %q, nil error; want refused", user)
	}
	if err := st.WikiFolderError(); err == nil {
		t.Error("WikiFolderError: nil; want refused")
	}
	if d, err := st.Drafts(); err == nil {
		t.Errorf("Drafts: %v, nil error; want refused", d)
	}
	if n, err := st.contentSize(context.Background()); err == nil {
		t.Errorf("contentSize: %d, nil error; want refused", n)
	}
	if err := st.GitSetup(); err == nil {
		t.Error("GitSetup: nil; want refused")
	}
	if err := st.mendPackIndex(); err == nil {
		t.Error("mendPackIndex: nil; want refused")
	}
	if _, _, cancel, err := st.history(); err == nil || err == errSeveralStores {
		cancel()
		t.Errorf("history: %v; want the table's error", err)
	}
}

// TestTakeFolderRefusedStoreList: between TakeFolder and the first scan
// no reader of the store list reads none as nothing there.
func TestTakeFolderRefusedStoreList(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	takeFolderRefusesStoreList(t, st)
}

// A user's folder whose name differs from a user's in case alone is said
// in the log, as at the other levels, not passed over silently.
func TestTakeFolderCaseOnlyUserFolderLogged(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "~/Alice/home")
	var err error
	log := finishStderr(t, func() { err = takeFolderScan(t, st) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log, "~/Alice differs from a user's folder (~/alice) in case alone") {
		t.Errorf("log %q", log)
	}
}

// TakeFolder and a scan side by side: the scan reads the folder (Cfg)
// under the table's lock, where TakeFolder sets it: go test -race sees
// the two otherwise.
func TestTakeFolderBesideScan(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	cfg := *st.Cfg
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 20 {
			_ = st.scanStores()
		}
	}()
	for range 20 {
		c := cfg
		if err := st.TakeFolder(&c); err != nil {
			t.Error(err)
		}
	}
	<-done
}
