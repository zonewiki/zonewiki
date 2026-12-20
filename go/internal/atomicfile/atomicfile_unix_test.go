//go:build unix

package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/modetest"
)

// Write: a new file's mode as os.WriteFile gives it (the umask's), an
// old one's kept, a link written through.
func TestAtomicWriteModesAndLinks(t *testing.T) {
	dir := t.TempDir()
	old := syscall.Umask(0o002)
	defer syscall.Umask(old)
	fresh := filepath.Join(dir, "new.md")
	if err := Write(fresh, "# New\n"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(fresh); st.Mode().Perm() != 0o664 {
		t.Errorf("new file: %o", st.Mode().Perm())
	}
	_ = os.Chmod(fresh, 0o600)
	if err := Write(fresh, "# Again\n"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(fresh); st.Mode().Perm() != 0o600 {
		t.Errorf("kept: %o", st.Mode().Perm())
	}
	target, link := filepath.Join(dir, "elsewhere.md"), filepath.Join(dir, "link.md")
	_ = os.WriteFile(target, []byte("# Old\n"), 0o644)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Write(link, "# Through\n"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(target)
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 || string(b) != "# Through\n" {
		t.Errorf("link replaced, or its file not written: %q", b)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 3 {
		t.Errorf("left over: %v", entries)
	}
}

// WriteOwnerOnly: the file is its owner's alone, a new one and an old one
// that others could read.
func TestWriteOwnerOnly(t *testing.T) {
	dir := t.TempDir()
	fresh, old := filepath.Join(dir, "new.json"), filepath.Join(dir, "old.json")
	_ = os.WriteFile(old, []byte("{}\n"), 0o644)
	for _, p := range []string{fresh, old} {
		if err := WriteOwnerOnly(p, "{}\n"); err != nil {
			t.Fatal(err)
		}
		if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
			t.Errorf("%s: %o", p, st.Mode().Perm())
		}
	}
}

// A failure after the temp file is made leaves no target, not an empty
// one (a kill there left an empty file that read as a list of no one),
// and an old target as it was; no temp file stays.
func TestFailureLeavesNoEmptyTarget(t *testing.T) {
	dir := t.TempDir()
	fail := errors.New("killed")
	beforeRename = func(tmp string) error {
		if _, err := os.Stat(tmp); err != nil {
			t.Errorf("no temp file: %v", err)
		}
		return fail
	}
	defer func() { beforeRename = func(string) error { return nil } }()
	fresh, old := filepath.Join(dir, "main"), filepath.Join(dir, "old")
	_ = os.WriteFile(old, []byte("was\n"), 0o600)
	durable := func(p, text string) error { return WriteDurable(p, text, 0o600) }
	for _, write := range []func(string, string) error{Write, WriteOwnerOnly, durable} {
		if err := write(fresh, "members = everyone\n"); !errors.Is(err, fail) {
			t.Errorf("error: %v", err)
		}
		if _, err := os.Lstat(fresh); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("target left: %v", err)
		}
		if err := write(old, "new\n"); !errors.Is(err, fail) {
			t.Errorf("error: %v", err)
		}
		if b, _ := os.ReadFile(old); string(b) != "was\n" {
			t.Errorf("old target: %q", b)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("left over: %v", entries)
	}
}

// A link whose file isn't there is an error, and stays a link: a file in
// its place would end it.
func TestDanglingLinkStaysALink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "page.md")
	if err := os.Symlink(filepath.Join(dir, "gone", "x.md"), link); err != nil {
		t.Fatal(err)
	}
	err := Write(link, "# Text\n")
	if st, _ := os.Lstat(link); err == nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is replaced by a file (err %v)", err)
	}
}

// A folder the process may write into but not list (0333): the rename
// takes place, so the durable write did, though the folder can't be opened
// for its sync: no error.
func TestSyncErrorAfterTheRenameIsNoFailure(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("root opens any folder")
	}
	dir := filepath.Join(t.TempDir(), "d")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "f")
	if err := os.WriteFile(p, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o333); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	err := WriteDurable(p, "new\n", 0)
	if b, _ := os.ReadFile(p); err != nil || string(b) != "new\n" {
		t.Errorf("WriteDurable: %v; the file says %q", err, b)
	}
}

// A link to a link whose file is gone: an error, both links stay, and
// nothing is made where the last one points.
func TestDanglingChainStaysLinks(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.Symlink(filepath.Join(dir, "gone"), b); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(b, a); err != nil {
		t.Fatal(err)
	}
	if err := Write(a, "x"); err == nil {
		t.Error("written through a chain of links that ends nowhere")
	}
	for _, l := range []string{a, b} {
		if st, err := os.Lstat(l); err != nil || st.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s is no longer a link", l)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "gone")); err == nil {
		t.Error("the file at the chain's end made")
	}
}

// DropTemps takes away the temp files of a file's cut-off writes, those
// of an earlier version too (named without the leading dot), and nothing
// else: not the file, not another file's temp, not a name that
// only looks like one.
func TestDropTempsTakesOnlyThatFilesTemps(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".zone-format")
	names := []string{".zone-format", "..zone-format.tmp-12", "..zone-format.tmp-7", "..zone-format.tmp-x", "..zone-format.tmp-", ".a.md.tmp-3", "..zone-formats.tmp-4", ".zone-format.tmp-5"}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := DropTemps(path)
	if len(got) != 3 || got[0] != filepath.Join(dir, "..zone-format.tmp-12") || got[1] != filepath.Join(dir, "..zone-format.tmp-7") || got[2] != filepath.Join(dir, ".zone-format.tmp-5") {
		t.Errorf("dropped %q", got)
	}
	for i, n := range names {
		if _, err := os.Stat(filepath.Join(dir, n)); (err == nil) != (i != 1 && i != 2 && i != 7) {
			t.Errorf("%s there: %v", n, err == nil)
		}
	}
}

// A folder's short names (a folder "go", a file "a") are no temp file's
// and stop nothing: the sweep at start reads the whole data folder.
func TestTempsInShortNames(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a", "go", "abc", ".x", ".tmp-1", "..tmp-1", ".a.tmp-1"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := TempsIn(dir)
	if len(got) != 1 || got[0] != filepath.Join(dir, ".a.tmp-1") {
		t.Errorf("found %q", got)
	}
}

// The default writes sync neither the file nor its folder; WriteDurable
// syncs the temp file before its rename (the target still the old one) and
// the folder after it (the target the new one), the temp file's mode
// already the one asked.
func TestOnlyTheDurableWriteSyncs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "main")
	var synced []string
	was := SyncFile
	SyncFile = func(f *os.File) error {
		b, _ := os.ReadFile(p)
		if st, _ := f.Stat(); !st.IsDir() && st.Mode().Perm() != 0o640 {
			t.Errorf("the temp file synced with mode %o, before its chmod", st.Mode().Perm())
		}
		synced = append(synced, filepath.Base(f.Name())+" "+string(b))
		return was(f)
	}
	defer func() { SyncFile = was }()
	for name, write := range map[string]func() error{
		"Write":          func() error { return Write(p, "old") },
		"WriteOwnerOnly": func() error { return WriteOwnerOnly(p, "old") },
		"WriteFrom":      func() error { return WriteFrom(p, strings.NewReader("old"), 0o644) },
	} {
		if err := write(); err != nil || len(synced) != 0 {
			t.Errorf("%s: %v, synced %q", name, err, synced)
		}
	}
	if err := WriteDurable(p, "new", 0o640); err != nil {
		t.Fatal(err)
	}
	if len(synced) != 2 || !strings.HasPrefix(synced[0], ".main"+tempMark) || !strings.HasSuffix(synced[0], " old") || synced[1] != filepath.Base(dir)+" new" {
		t.Errorf("WriteDurable synced %q, want its temp file before the rename, then the folder", synced)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o640 {
		t.Errorf("its mode: %o", st.Mode().Perm())
	}
}

// CreateFrom: the file made with the mode it is given (less the umask)
// from its first byte, so that one written owner-only is never readable
// by others, not even between its link and a chmod after it; 0o666 for
// a file anyone of the host may read.
func TestCreateFromMode(t *testing.T) {
	dir := t.TempDir()
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	for _, c := range []struct {
		name string
		perm os.FileMode
	}{{"owner.json", 0o600}, {"any.json", 0o666}} {
		p := filepath.Join(dir, c.name)
		if _, err := CreateFrom(p, strings.NewReader("{}"), c.perm, true); err != nil {
			t.Fatal(err)
		}
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != c.perm {
			t.Errorf("%s: %v, %v, want %o", c.name, st.Mode().Perm(), err, c.perm)
		}
	}
}
