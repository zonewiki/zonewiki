package atomicfile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// A batch syncs every file's temp before any is placed, places each
// whole under its name (StageSynced over the old text, StageNew only
// where none is), and a staged file dropped leaves nothing. Not parallel:
// it swaps SyncFile.
func TestABatchSyncsAllBeforeAnyIsNamed(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	synced := 0
	was := SyncFile
	SyncFile = func(f *os.File) error {
		mu.Lock()
		synced++
		mu.Unlock()
		return was(f)
	}
	defer func() { SyncFile = was }()
	var paths, texts []string
	for i := range 40 {
		paths, texts = append(paths, filepath.Join(dir, fmt.Sprintf("p%d.md", i))), append(texts, fmt.Sprint("text ", i))
	}
	if err := os.WriteFile(paths[0], []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	staged, errs := StageSynced(paths, texts)
	if synced != len(paths) {
		t.Errorf("%d of %d synced once staged", synced, len(paths))
	}
	for i, s := range staged {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if _, err := os.Lstat(paths[i]); i > 0 && err == nil {
			t.Errorf("%s named before its Place", paths[i])
		}
		if err := s.Place(); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(paths[i]); string(b) != texts[i] {
			t.Errorf("%s holds %q", paths[i], b)
		}
	}
	if st, _ := os.Stat(paths[0]); st.Mode().Perm() != 0o640 {
		t.Errorf("the old file's mode not kept: %o", st.Mode().Perm())
	}
	open := func(i int) (io.ReadCloser, error) {
		if i == 2 {
			return nil, errors.New("no such file")
		}
		return io.NopCloser(strings.NewReader("new")), nil
	}
	news, errs := StageNew([]string{paths[1], filepath.Join(dir, "a.bin"), filepath.Join(dir, "b.bin")}, open, false)
	if errs[0] != nil || !errors.Is(news[0].Place(), os.ErrExist) || errs[1] != nil || news[1].Place() != nil || errs[2] == nil || news[2] != nil {
		t.Errorf("StageNew: %v", errs)
	}
	if b, _ := os.ReadFile(paths[1]); string(b) != texts[1] {
		t.Errorf("StageNew wrote over %s: %q", paths[1], b)
	}
	dropped, _ := StageSynced([]string{filepath.Join(dir, "gone.md")}, []string{"x"})
	dropped[0].Drop()
	if temps, err := TempsIn(dir); err != nil || len(temps) != 0 {
		t.Errorf("temp files left: %v (%v)", temps, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "gone.md")); err == nil {
		t.Error("a dropped file is named")
	}
}

// StageTexts unsynced stages and places as StageSynced does, the mode of
// the file it replaces kept, without a sync of any temp. Not parallel: it
// swaps SyncFile.
func TestStageTextsUnsyncedSyncsNothing(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.md")
	if err := os.WriteFile(p, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	was := SyncFile
	t.Cleanup(func() { SyncFile = was })
	SyncFile = func(*os.File) error { return errors.New("synced") }
	staged, errs := StageTexts([]string{p}, []string{"new"}, false)
	if errs[0] != nil {
		t.Fatal(errs[0])
	}
	if err := staged[0].Place(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "new" {
		t.Errorf("%q, %v", b, err)
	}
	if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the mode: %v, %v", st, err)
	}
}

// StageWritten holds what write wrote in a temp beside the file, synced
// when asked, the old file untouched until Place renames it over; a
// write that fails leaves no temp and nothing placed.
func TestStageWrittenPlacesWhatWasWritten(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "up.png")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, synced := range []bool{false, true} {
		was, _ := os.ReadFile(p)
		st, err := StageWritten(p, func(w io.Writer) error { _, err := io.WriteString(w, "new bytes"); return err }, synced)
		if err != nil || st.Size != 9 {
			t.Fatalf("synced %v: %+v, %v", synced, st, err)
		}
		if b, _ := os.ReadFile(p); string(b) != string(was) {
			t.Errorf("before Place: %q, was %q", b, was)
		}
		if err := st.Place(); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(p); err != nil || string(b) != "new bytes" {
			t.Errorf("placed: %q, %v", b, err)
		}
	}
	own := errors.New("the source failed")
	if st, err := StageWritten(p, func(w io.Writer) error { io.WriteString(w, "part"); return own }, true); !errors.Is(err, own) || st != nil {
		t.Errorf("a failing write: %+v, %v", st, err)
	}
	if temps, err := TempsIn(dir); err != nil || len(temps) != 0 {
		t.Errorf("temps left: %q, %v", temps, err)
	}
}
