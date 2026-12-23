package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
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
	st := startedStore(t, nil)
	freshUsage(t, st)
	for name, size := range map[string]int{
		"main/index.md": 5, "main/notes/a.md": 3,
		layouttest.Uploads(layouttest.Main, "photo.png"): 100, layouttest.TasksFile(layouttest.Main): 10, layouttest.Own("alice", "b.md"): 7, ".obsidian/app.json": 2,
		// Not the user's: git's history, a space's no store is kept in
		// (alice is no user) too, Zonewiki's own folder
		// (and, there since the start, .zone-format).
		"main/.git/objects/pack/x.pack": 1000, layouttest.Own("alice", ".git/objects/pack/x.pack"): 1000,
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
	// The store's settings file is in .zone/ too.
	if got, err := st.UsedBytes(false); err != nil || got != 5+3+100+10+7+2 {
		t.Errorf("%d bytes, %v; want %d", got, err, 5+3+100+10+7+2)
	}
	// A figure a minute old at most, plus what was added since.
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "c.md"), make([]byte, 50), 0o666); err != nil {
		t.Fatal(err)
	}
	st.Added(50)
	if got, err := st.UsedBytes(false); err != nil || got != 177 {
		t.Errorf("%d bytes, want 177", got)
	}
}

func TestCheckRoom(t *testing.T) {
	st := startedStore(t, map[string]string{"main/index": strings.Repeat("x", 900)})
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
	if err := os.Remove(filepath.Join(st.Cfg.Data, "main", "index.md")); err != nil {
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

// A folder the walk can't read, in a space's store or beside them all,
// makes the wiki's size untold: UsedBytes an error (never a smaller
// figure), CheckRoom refusing an add where storage-max is set (its own
// words, no figure) and not where it isn't.
func TestCheckRoomRefusesASizeItCantTell(t *testing.T) {
	for _, folder := range []string{"main/hidden", "beside"} {
		t.Run(folder, func(t *testing.T) {
			st := startedStore(t, map[string]string{"main/index": "12345"})
			writePage(t, st, folder+"/a.md")
			freshUsage(t, st)
			hidden := filepath.Join(st.Cfg.Data, filepath.FromSlash(folder))
			if err := os.Chmod(hidden, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(hidden, 0o755) })
			if n, err := st.UsedBytes(true); err == nil {
				t.Errorf("%d bytes, no error: a folder it can't read counted as nothing", n)
			}
			if err := st.CheckRoom(1); err != nil {
				t.Errorf("no storage-max: %v", err)
			}
			s := *st.Settings()
			s.StorageMax = 1 << 30
			st.Current.Store(&s)
			err := st.CheckRoom(1)
			if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedFull || !strings.Contains(pe.Text(), "can't be told") || strings.Contains(pe.Text(), hidden) {
				t.Errorf("an untold size: %v; want refused as full, in its words, no path", err)
			}
			if err := os.Chmod(hidden, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := st.CheckRoom(1); err != nil {
				t.Errorf("readable again: %v", err)
			}
		})
	}
}
