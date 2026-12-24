package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/modetest"
)

// syncDirsSeen swaps SyncFile for the test: what SyncDirs syncs, as
// folders relative to top, each answered with answer(rel), one at a time.
// In no order: they are synced side by side (syncDirsSame).
func syncDirsSeen(t *testing.T, top string, answer func(rel string) error) *[]string {
	var mu sync.Mutex
	var seen []string
	was := SyncFile
	SyncFile = func(f *os.File) error {
		mu.Lock()
		defer mu.Unlock()
		rel, _ := filepath.Rel(top, f.Name())
		seen = append(seen, filepath.ToSlash(rel))
		return answer(rel)
	}
	t.Cleanup(func() { SyncFile = was })
	return &seen
}

// syncDirsSame: seen is want, each once, in any order.
func syncDirsSame(seen, want []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(seen)), slices.Sorted(slices.Values(want)))
}

// The deepest folder of each path that exists and every folder above it
// up to the top, each once: a file in folders a write made, a folder a
// write removed, two files in one folder.
func TestSyncDirsSyncsEachFolderUpToTheTopOnce(t *testing.T) {
	top := t.TempDir()
	if err := os.MkdirAll(filepath.Join(top, "a", "b", "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(top, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	seen := syncDirsSeen(t, top, func(string) error { return nil })
	err := SyncDirs(top,
		filepath.Join(top, "a", "b", "c", "new.md"),   // made a/b/c
		filepath.Join(top, "a", "b", "c", "other.md"), // the same folders again
		filepath.Join(top, "x", "gone", "old.md"),     // x/gone removed
	)
	want := []string{"a/b/c", "a/b", "a", ".", "x"}
	if err != nil || !syncDirsSame(*seen, want) {
		t.Errorf("SyncDirs: %v, synced %q, want %q", err, *seen, want)
	}
}

// A filesystem that can't sync a folder fails nothing; any other error
// is the write's.
func TestSyncDirsIgnoresOnlyAFolderThatCantSync(t *testing.T) {
	top := t.TempDir()
	if err := os.Mkdir(filepath.Join(top, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(top, "d", "f.md")
	for _, ignored := range []error{syscall.EINVAL, syscall.ENOTSUP} {
		syncDirsSeen(t, top, func(string) error { return &os.PathError{Op: "sync", Err: ignored} })
		if err := SyncDirs(top, p); err != nil {
			t.Errorf("%v: SyncDirs said %v", ignored, err)
		}
	}
	syncDirsSeen(t, top, func(rel string) error {
		if rel == "." {
			return &os.PathError{Op: "sync", Err: syscall.EIO}
		}
		return nil
	})
	if err := SyncDirs(top, p); !errors.Is(err, syscall.EIO) {
		t.Errorf("an EIO at the top: SyncDirs said %v", err)
	}
}

// The folders are synced side by side: a sync that waits for a second one
// to begin ends.
func TestSyncDirsSyncsSideBySide(t *testing.T) {
	top := t.TempDir()
	if err := os.MkdirAll(filepath.Join(top, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	was := SyncFile
	t.Cleanup(func() { SyncFile = was })
	var mu sync.Mutex
	begun, second := 0, make(chan struct{})
	SyncFile = func(*os.File) error {
		mu.Lock()
		if begun++; begun == 2 {
			close(second)
		}
		mu.Unlock()
		select {
		case <-second:
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("no second sync began beside it")
		}
	}
	if err := SyncDirs(top, filepath.Join(top, "a", "b")); err != nil {
		t.Error(err)
	}
}

// Every sync has ended when SyncDirs, SyncFiles and SyncTree return, one
// that failed at once beside it or not, and every error is told.
func TestSyncsEndBeforeTheyReturnWithEveryError(t *testing.T) {
	top := t.TempDir()
	var files []string
	for _, d := range []string{"a", "b", "c"} {
		if err := os.Mkdir(filepath.Join(top, d), 0o755); err != nil {
			t.Fatal(err)
		}
		files = append(files, filepath.Join(top, d, "f.md"))
		if err := os.WriteFile(files[len(files)-1], []byte(d), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	first, second := errors.New("the first"), errors.New("the second")
	was := SyncFile
	t.Cleanup(func() { SyncFile = was })
	for name, run := range map[string]func() error{
		"SyncDirs":  func() error { return SyncDirs(top, files...) },
		"SyncFiles": func() error { return SyncFiles(top, files...) },
		"SyncTree":  func() error { return SyncTree(top) },
	} {
		var mu sync.Mutex
		begun, ended := 0, 0
		SyncFile = func(f *os.File) error {
			mu.Lock()
			begun++
			mu.Unlock()
			rel, _ := filepath.Rel(top, f.Name())
			if rel[0] == 'c' {
				time.Sleep(50 * time.Millisecond)
			}
			mu.Lock()
			ended++
			mu.Unlock()
			return map[byte]error{'a': first, 'b': second}[rel[0]]
		}
		err := run()
		mu.Lock()
		if begun < 3 || ended != begun || !errors.Is(err, first) || !errors.Is(err, second) {
			t.Errorf("%s: %d of %d syncs ended, %v", name, ended, begun, err)
		}
		mu.Unlock()
	}
}

// SyncTree: every file, and only then every folder, the top among them; a
// link's target isn't touched.
func TestSyncTreeSyncsFilesThenFolders(t *testing.T) {
	root := t.TempDir()
	top, out := filepath.Join(root, "made"), filepath.Join(root, "out")
	for _, d := range []string{filepath.Join(top, "a", "empty"), out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Join(top, "HEAD"), filepath.Join(top, "a", "f"), filepath.Join(out, "f")} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(out, filepath.Join(top, "link")); err != nil {
		t.Fatal(err)
	}
	seen := syncDirsSeen(t, top, func(string) error { return nil })
	if err := SyncTree(top); err != nil || len(*seen) != 5 ||
		!syncDirsSame((*seen)[:2], []string{"HEAD", "a/f"}) || !syncDirsSame((*seen)[2:], []string{".", "a", "a/empty"}) {
		t.Errorf("%v, synced %q", err, *seen)
	}
	if err := SyncTree(filepath.Join(root, "gone")); err == nil {
		t.Error("a folder that isn't there: no error")
	}
}

// A folder that can't be opened is an error, not a folder synced.
func TestSyncDirsFailsOnAFolderItCantOpen(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("root opens any folder")
	}
	top := t.TempDir()
	dir := filepath.Join(top, "d")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o333); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	if err := SyncDirs(top, filepath.Join(dir, "f.md")); !errors.Is(err, os.ErrPermission) {
		t.Errorf("SyncDirs: %v, want a permission error", err)
	}
}

// A path not under the top is no write of the wiki's: an error, nothing
// synced (the paths are checked first), not a write landed as synced.
func TestSyncDirsRefusesAPathOutsideTheTop(t *testing.T) {
	top := filepath.Join(t.TempDir(), "wiki")
	if err := os.Mkdir(top, 0o755); err != nil {
		t.Fatal(err)
	}
	seen := syncDirsSeen(t, top, func(string) error { return nil })
	for _, p := range []string{filepath.Join(filepath.Dir(top), "elsewhere.md"), filepath.Join(top, "..", "x.md"), "rel.md"} {
		if err := SyncDirs(top, filepath.Join(top, "a.md"), p); err == nil {
			t.Errorf("SyncDirs of %s: no error", p)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("synced %q", *seen)
	}
}

// A path that is itself a folder (one a write made or moved) syncs that
// folder's own entries too; the top as a path syncs the top alone.
func TestSyncDirsSyncsAFolderPathItself(t *testing.T) {
	top := t.TempDir()
	if err := os.MkdirAll(filepath.Join(top, "a", "moved"), 0o755); err != nil {
		t.Fatal(err)
	}
	seen := syncDirsSeen(t, top, func(string) error { return nil })
	if err := SyncDirs(top, filepath.Join(top, "a", "moved")); err != nil || !syncDirsSame(*seen, []string{"a/moved", "a", "."}) {
		t.Errorf("a folder: %v, synced %q", err, *seen)
	}
	*seen = nil
	if err := SyncDirs(top, top); err != nil || !syncDirsSame(*seen, []string{"."}) {
		t.Errorf("the top: %v, synced %q", err, *seen)
	}
}

// A link on the way is not followed: the folder that holds the link is
// synced, never what it points at, out of the top or in it, whether the
// link is the path or a folder on its way.
func TestSyncDirsSyncsALinksFolderNotItsTarget(t *testing.T) {
	root := t.TempDir()
	top, out := filepath.Join(root, "wiki"), filepath.Join(root, "out")
	for _, d := range []string{filepath.Join(top, "a", "in"), filepath.Join(out, "sub")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{filepath.Join(top, "a", "away"): out, filepath.Join(top, "near"): filepath.Join(top, "a", "in")} {
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		path string
		want []string
	}{
		{filepath.Join(top, "a", "away"), []string{"a", "."}},
		{filepath.Join(top, "a", "away", "sub", "f.md"), []string{"a", "."}},
		{filepath.Join(top, "near", "f.md"), []string{"."}},
	} {
		seen := syncDirsSeen(t, top, func(string) error { return nil })
		if err := SyncDirs(top, c.path); err != nil || !syncDirsSame(*seen, c.want) {
			t.Errorf("%s: %v, synced %q, want %q", c.path, err, *seen, c.want)
		}
	}
}

// WriteSynced and WriteFromSynced sync the temp file before its rename,
// and its folder not (a write's Land syncs that once); Write syncs
// nothing.
func TestWriteSyncedSyncsTheFileOnly(t *testing.T) {
	top := t.TempDir()
	seen := syncDirsSeen(t, top, func(string) error { return nil })
	p := filepath.Join(top, "d", "p.md")
	for _, c := range []struct {
		write  func() error
		synced bool
	}{
		{func() error { return Write(p, "a") }, false},
		{func() error { return WriteSynced(p, "b") }, true},
		{func() error { return WriteFromSynced(p, strings.NewReader("c"), 0) }, true},
	} {
		*seen = nil
		if err := c.write(); err != nil {
			t.Fatal(err)
		}
		temp := len(*seen) == 1 && strings.HasPrefix((*seen)[0], "d/.p.md"+tempMark)
		if c.synced != temp || !c.synced && len(*seen) != 0 {
			t.Errorf("synced %q, want the temp file only: %v", *seen, c.synced)
		}
	}
	if b, _ := os.ReadFile(p); string(b) != "c" {
		t.Errorf("the file says %q", b)
	}
}

// createFromCut: a reader that fails after its first bytes (a full disk).
type createFromCut struct{ sent bool }

func (c *createFromCut) Read(p []byte) (int, error) {
	if c.sent {
		return 0, errors.New("cut off")
	}
	c.sent = true
	return copy(p, "part"), nil
}

// CreateFrom names its file only once it is whole: synced, the name isn't
// there when its bytes are synced, unsynced nothing is; a copy cut off
// leaves no file under the name, and a name that is there refuses, its
// bytes kept. No temp file is left by any.
func TestCreateFromNamesOnlyAWholeFile(t *testing.T) {
	top := t.TempDir()
	p, q := filepath.Join(top, "a.bin"), filepath.Join(top, "b.bin")
	namedAtSync := false
	seen := syncDirsSeen(t, top, func(string) error {
		_, err := os.Lstat(q)
		namedAtSync = namedAtSync || err == nil
		return nil
	})
	if n, err := CreateFrom(p, &createFromCut{}, 0o666, true); err == nil || n != 0 || len(*seen) != 0 {
		t.Errorf("cut off: %d, %v, synced %q", n, err, *seen)
	}
	if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a cut-off copy left its name: %v", err)
	}
	if n, err := CreateFrom(p, strings.NewReader("whole"), 0o666, false); err != nil || n != 5 || len(*seen) != 0 {
		t.Errorf("unsynced: %d, %v, synced %q", n, err, *seen)
	}
	if n, err := CreateFrom(q, strings.NewReader("bee"), 0o666, true); err != nil || n != 3 || len(*seen) != 1 || namedAtSync {
		t.Errorf("synced: %d, %v, synced %q, named at its sync %v", n, err, *seen, namedAtSync)
	}
	if _, err := CreateFrom(p, strings.NewReader("other"), 0o666, true); !errors.Is(err, os.ErrExist) {
		t.Errorf("a name there: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != "whole" {
		t.Errorf("the file there now says %q", b)
	}
	if temps, err := TempsIn(top); err != nil || len(temps) != 0 {
		t.Errorf("temp files left: %q, %v", temps, err)
	}
}

// SyncFoldersIn: the folder and those in it, no deeper, no file and no
// link; one gone meanwhile is passed over, every other error is one, and so
// is the folder itself gone.
func TestSyncFoldersInPassesOverOnlyAVanishedOne(t *testing.T) {
	top := t.TempDir()
	for _, d := range []string{"aa/deep", "pack"} {
		if err := os.MkdirAll(filepath.Join(top, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.WriteFile(filepath.Join(top, "f"), nil, 0o644), os.Symlink(top, filepath.Join(top, "link"))); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("the disk refuses")
	var answer error
	seen := syncDirsSeen(t, top, func(rel string) error {
		if rel == "pack" {
			return answer
		}
		return nil
	})
	if err := SyncFoldersIn(top); err != nil || !syncDirsSame(*seen, []string{".", "aa", "pack"}) {
		t.Errorf("%v, synced %q", err, *seen)
	}
	answer = broken
	if err := SyncFoldersIn(top); !errors.Is(err, broken) {
		t.Errorf("%v, want the disk's error", err)
	}
	many := filepath.Join(top, "many")
	for i := range 4 * stagers {
		if err := os.MkdirAll(filepath.Join(many, strconv.Itoa(i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gone := false
	syncDirsSeen(t, many, func(string) error {
		for i := range 4 * stagers {
			gone = os.Remove(filepath.Join(many, strconv.Itoa(i))) == nil || gone
		}
		return nil
	})
	if err := SyncFoldersIn(many); err != nil || !gone {
		t.Errorf("folders gone meanwhile (%v): %v", gone, err)
	}
	if err := SyncFoldersIn(filepath.Join(top, "gone")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a folder that isn't there: %v", err)
	}
}

// No more than stagers run side by side, however many there are: each
// holds a file open.
func TestSideBySideRunsNoMoreThanItsLimitAtOnce(t *testing.T) {
	var mu sync.Mutex
	now, most := 0, 0
	sideBySide(8*stagers, func(int) {
		mu.Lock()
		now++
		most = max(most, now)
		mu.Unlock()
		time.Sleep(2 * time.Millisecond)
		mu.Lock()
		now--
		mu.Unlock()
	})
	if most > stagers || most < 2 {
		t.Errorf("%d ran at once, want up to %d", most, stagers)
	}
}

// SyncDirsAndFile syncs the folders SyncDirs does and the file, side by
// side: a sync that waits for all of them to begin ends.
func TestSyncDirsAndFileSyncsTheFileBesideTheFolders(t *testing.T) {
	top := t.TempDir()
	file := filepath.Join(top, "note")
	if err := errors.Join(os.Mkdir(filepath.Join(top, "a"), 0o755), os.WriteFile(file, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	was := SyncFile
	t.Cleanup(func() { SyncFile = was })
	var mu sync.Mutex
	var begun []string
	all := make(chan struct{})
	SyncFile = func(f *os.File) error {
		mu.Lock()
		if begun = append(begun, f.Name()); len(begun) == 3 {
			close(all)
		}
		mu.Unlock()
		select {
		case <-all:
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("not all began beside it")
		}
	}
	if err := SyncDirsAndFile(top, file, filepath.Join(top, "a", "f.md")); err != nil || !syncDirsSame(begun, []string{top, filepath.Join(top, "a"), file}) {
		t.Errorf("%v, synced %q", err, begun)
	}
}

// Any failure of the file's is an error, also its absence and a filesystem
// that can't sync it, which fails no folder; a folder's is as SyncDirs'.
func TestSyncDirsAndFileFailsOnAnyFailureOfTheFile(t *testing.T) {
	top := t.TempDir()
	file := filepath.Join(top, "note")
	if err := SyncDirsAndFile(top, file, top); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no file: %v", err)
	}
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		at   string
		fail error
		want bool
	}{{"note", syscall.EINVAL, true}, {"note", syscall.EIO, true}, {".", syscall.EINVAL, false}, {".", syscall.EIO, true}} {
		syncDirsSeen(t, top, func(rel string) error {
			if rel == c.at {
				return &os.PathError{Op: "sync", Err: c.fail}
			}
			return nil
		})
		if err := SyncDirsAndFile(top, file, top); errors.Is(err, c.fail) != c.want || (err != nil) != c.want {
			t.Errorf("%v at %s: %v", c.fail, c.at, err)
		}
	}
	if err := SyncDirsAndFile(top, file, filepath.Dir(top)); err == nil {
		t.Error("a path outside the top: no error")
	}
}
