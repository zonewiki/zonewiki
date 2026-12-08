package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/refusal"
)

// freshUsage: the next UsedBytes walks the wiki (the figure is the
// process's, not a test's).
func freshUsage(t *testing.T, st *Store) {
	st.ForgetUsage()
	t.Cleanup(st.ForgetUsage)
}

func TestUsageCountsWhatTheUserHas(t *testing.T) {
	t.Parallel()
	st := testStore(t, map[string]string{"index": "12345", "notes/a": "123"})
	freshUsage(t, st)
	for name, size := range map[string]int{
		"_assets/photo.png": 100, "_tasks/tasks.json": 10, "spaces/~/alice/b.md": 7, ".obsidian/app.json": 2,
		// Not the user's: git's history, Zonewiki's own folder.
		".git/objects/pack/x.pack": 1000, ".zone/index/cache": 5000,
	} {
		p := filepath.Join(st.Cfg.Data, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	// testStore's settings file is in .zone/ too.
	if got, want := st.UsedBytes(false), int64(5+3+100+10+7+2); got != want {
		t.Errorf("%d bytes, want %d", got, want)
	}
	// A figure a minute old at most, plus what was added since.
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "c.md"), make([]byte, 50), 0o666); err != nil {
		t.Fatal(err)
	}
	st.Added(50)
	if got := st.UsedBytes(false); got != 177 {
		t.Errorf("%d bytes, want 177", got)
	}
}

func TestCheckRoom(t *testing.T) {
	st := testStore(t, map[string]string{"index": strings.Repeat("x", 900)})
	freshUsage(t, st)
	if err := st.CheckRoom(1 << 30); err != nil {
		t.Errorf("no storage-max: %v", err)
	}
	s := *st.Settings()
	s.StorageMax = 1000
	st.Current.Store(&s)
	if err := st.CheckRoom(100); err != nil {
		t.Errorf("900 + 100 of 1000: %v", err)
	}
	err := st.CheckRoom(101)
	if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedFull ||
		pe.Text() != "The wiki is full: 900 bytes of 1000 bytes used. Delete pages or files to make room." {
		t.Errorf("900 + 101 of 1000: %v", err)
	}
	// Past the limit, what adds nothing still fits.
	s.StorageMax = 500
	if err := st.CheckRoom(0); err != nil {
		t.Errorf("900 + 0 of 500: %v", err)
	}
	if err := st.CheckRoom(-100); err != nil {
		t.Errorf("900 - 100 of 500: %v", err)
	}
	s.StorageMax = 1000
	// A file deleted on disk: a figure that says full is walked again, but
	// not on every check.
	if err := os.Remove(filepath.Join(st.Cfg.Data, "index.md")); err != nil {
		t.Fatal(err)
	}
	if err := st.CheckRoom(101); err == nil {
		t.Error("walked again at once")
	}
	oldRecheck := usageRecheck
	usageRecheck = 0
	t.Cleanup(func() { usageRecheck = oldRecheck })
	if err := st.CheckRoom(101); err != nil {
		t.Errorf("after the delete: %v", err)
	}
}
