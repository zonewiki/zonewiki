package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// landBodyOf: a Body writing text from a reader of its own each call,
// its first call failing with ErrBusy after half the bytes where busy;
// and how often it was called.
func landBodyOf(text string, busy bool) (func(io.Writer) error, *int) {
	calls := 0
	return func(w io.Writer) error {
		calls++
		if busy && calls == 1 {
			io.Copy(w, strings.NewReader(text[:len(text)/2]))
			return fmt.Errorf("slow: %w", storage.ErrBusy)
		}
		_, err := io.Copy(w, strings.NewReader(text))
		return err
	}, &calls
}

// A Landing whose Body is refused for now (ErrBusy, after half its
// bytes) is handed in again by LandWrites, its Body called again: the
// file holds all its bytes, in one commit.
func TestLandWritesCallsABodyAgainOnABusyTry(t *testing.T) {
	t.Parallel()
	st, _, hooked := landWritesStore(t)
	text := strings.Repeat("upload ", 1000)
	body, calls := landBodyOf(text, true)
	d, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: "Upload",
		Writes: []storage.Write{{Rel: "main/d/up.md", Body: body, Size: int64(len(text))}}, Expect: []storage.Expect{{Rel: "main/d/up.md"}}})
	if err != nil || *calls != 2 || len(*hooked) != 1 {
		t.Fatalf("%+v, %v; Body called %d times, %d commits: want landed, called twice", d, err, *calls, len(*hooked))
	}
	if b, err := os.ReadFile(filepath.Join(st.Cfg.Data, "main", "d", "up.md")); err != nil || string(b) != text {
		t.Errorf("d/up.md: %d bytes, %v; want %d", len(b), err, len(text))
	}
}

// A Body added where nothing is (an Expect of the zero stamp) asks for
// its Size's room: refused past storage-max before it is called.
func TestLandWritesCountsABodysSize(t *testing.T) {
	t.Parallel()
	st, _, _ := landWritesStore(t)
	freshUsage(t, st)
	s := *st.Settings()
	used, err := st.UsedBytes(true)
	if err != nil {
		t.Fatal(err)
	}
	s.StorageMax = used + 100
	st.Current.Store(&s)
	body, calls := landBodyOf(strings.Repeat("x", 101), false)
	_, err = st.LandWrites(context.Background(), Landing{User: "alice", Message: "Upload",
		Writes: []storage.Write{{Rel: "main/up.md", Body: body, Size: 101}}, Expect: []storage.Expect{{Rel: "main/up.md"}}})
	if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedFull || *calls != 0 {
		t.Errorf("101 bytes into 100 of room: %v, Body called %d times; want refused as full, never called", err, *calls)
	}
	if _, err := os.Stat(filepath.Join(st.Cfg.Data, "main/up.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("up.md: %v", err)
	}
}
