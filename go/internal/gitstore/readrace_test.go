package gitstore

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/storage/storagetest"
)

// A page whose file a link takes the place of, again and again, while it
// is read (a link swapped in between the store's look at the file and its
// open) never reads as the link's target: Read reads the file it judged,
// or judges again. The writer swaps by renames, as a hand on the disk
// could; the reader reads for a while.
func TestGitstoreReadsNoLinkSwappedInBetweenItsLookAndItsOpen(t *testing.T) {
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"a.md": "mine\n"})
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("secret\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(st.root, "a.md")
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		link, file := filepath.Join(st.root, "l"), filepath.Join(st.root, "f")
		for !stop.Load() {
			_ = os.Symlink(outside, link)
			_ = os.Rename(link, page)
			_ = os.WriteFile(file, []byte("mine\n"), 0o666)
			_ = os.Rename(file, page)
		}
	}()
	defer func() { stop.Store(true); <-done }()
	ctx := context.Background()
	reads := 0
	for end := time.Now().Add(time.Second); time.Now().Before(end); reads++ {
		if text, _, err := st.Read(ctx, "a"); err == nil && text != "mine\n" {
			t.Fatalf("read %q through a link swapped in, after %d reads", text, reads)
		}
	}
}
