package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/storage"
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
	t.Parallel()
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
	t.Parallel()
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	cfg := *st.Cfg
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 20 {
			_, _ = st.scanStores()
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

// Pages opened before the folder is taken again, held by a caller, never
// answer "no page there" or no size: their router is closed and keeps
// the keys it was opened with, so each call says it is closed.
func TestTakeFolderHeldPagesAfterRetake(t *testing.T) {
	t.Parallel()
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "main", "index.md"), []byte("# Main\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	if _, _, err := p.Read(ctx, "main/index"); err != nil {
		t.Fatal(err)
	}
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Read(ctx, "main/index"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("held Read: %v; want the router closed", err)
	}
	if taken, err := p.Taken(ctx, "main/index"); err == nil {
		t.Errorf("held Taken: %v, nil error; want the router closed", taken)
	}
}

// A pack that runs in a repository while the table refuses (the folder
// taken again) still counts: Settle waits for it, never reads the
// refused list as no pack running.
func TestTakeFolderPackingNowWhileRefused(t *testing.T) {
	t.Parallel()
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	r := st.repoOf("dev")
	r.packing.Lock()
	r.packing.Running = true
	r.packing.Unlock()
	t.Cleanup(func() { endPack(r) })
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	if !st.PackingNow() {
		t.Error("PackingNow: false while dev's pack runs; want true")
	}
}
