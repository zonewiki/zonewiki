package gitstore

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A page whose file a link takes the place of, again and again, while it
// is read (a link swapped in between the store's look at the file and its
// open) never reads as the link's target: Read reads the file it judged,
// or judges again. The writer swaps by renames, as a hand on the disk
// could; the reader reads 5000 times, or for a second: with the guards
// gone the link's target is read within some hundred.
func TestGitstoreReadsNoLinkSwappedInBetweenItsLookAndItsOpen(t *testing.T) {
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"main/a.md": "mine\n"})
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("secret\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(st.root, "main/a.md")
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		link, file := filepath.Join(st.root, "main", "l"), filepath.Join(st.root, "main", "f")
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
	for end := time.Now().Add(time.Second); reads < 5000 && time.Now().Before(end); reads++ {
		if text, _, err := st.Read(ctx, "main/a"); err == nil && text != "mine\n" {
			t.Fatalf("read %q through a link swapped in, after %d reads", text, reads)
		}
	}
}

// A folder on the way to a page that a link to another folder takes the
// place of, again and again, while the page is read (between the store's
// look at the path and its open) never has the page read through the
// link: Read and Texts read the file in the wiki's own folders or fail.
func TestGitstoreReadsNoFolderSwappedForALinkOnTheWay(t *testing.T) {
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"main/d/a.md": "mine\n"})
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a.md"), []byte("secret\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	dir, kept := filepath.Join(st.root, "main", "d"), filepath.Join(st.root, "main", "kept")
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			_ = os.Rename(dir, kept)
			_ = os.Symlink(outside, dir)
			_ = os.Remove(dir)
			_ = os.Rename(kept, dir)
		}
	}()
	defer func() { stop.Store(true); <-done }()
	ctx := context.Background()
	reads := 0
	for end := time.Now().Add(2 * time.Second); reads < 5000 && time.Now().Before(end); reads++ {
		if text, _, err := st.Read(ctx, "main/d/a"); err == nil && text != "mine\n" {
			t.Fatalf("Read: %q through a folder swapped for a link, after %d reads", text, reads)
		}
		_ = st.Texts(ctx, storage.Under("main/d"), func(_ storage.PageInfo, text string) bool {
			if text != "mine\n" {
				t.Fatalf("Texts: %q through a folder swapped for a link, after %d reads", text, reads)
			}
			return true
		})
	}
}
