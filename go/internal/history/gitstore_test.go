package history

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCommitMessage(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"notes.md": "Save notes", "journal/day.md": "Save journal/day", "_assets/a.png": "Update _assets/a.png",
	} {
		if got := CommitMessage(path); got != want {
			t.Errorf("CommitMessage(%q) = %q, want %q", path, got, want)
		}
	}
}

// A commit starts only after a NUL: a \x1e in a subject (a tag's name in
// its rename's message) doesn't start another, whose author and files a
// writer would choose.
func TestLogRecordsStartAfterANul(t *testing.T) {
	t.Parallel()
	out := "\x1eaaa\x1falice\x1fRename tag #x\x1ebbb\x1fdana\x1fy\x00\nM\x00notes/a.md\x00\x1eccc\x1fbob\x1fEmpty\x00"
	want := []LogRecord{
		{Head: "aaa\x1falice\x1fRename tag #x\x1ebbb\x1fdana\x1fy", Fields: []string{"M", "notes/a.md"}},
		{Head: "ccc\x1fbob\x1fEmpty", Fields: nil},
	}
	if got := LogRecords(out); !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
}

// .zone/ (the cache, the session key, the settings file) is in
// .git/info/exclude, once.
func TestExcludeFromGit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ExcludeState(dir)
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		t.Fatal("made a .git")
	}
	info := filepath.Join(dir, ".git", "info")
	_ = os.MkdirAll(info, 0o777)
	_ = os.WriteFile(filepath.Join(info, "exclude"), []byte("# *~"), 0o666)
	ExcludeState(dir)
	ExcludeState(dir)
	if b, _ := os.ReadFile(filepath.Join(info, "exclude")); string(b) != "# *~\n/.zone/*\n.*.tmp-[0-9]*\n" {
		t.Errorf("exclude %q", b)
	}
}

// MoveGitDir moves a folder's .git into another folder that has none,
// and refuses, moving nothing, where that folder has one.
func TestMoveGitDir(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(from, ".git", "objects"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := MoveGitDir(from, to); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(to, ".git", "objects")); err != nil {
		t.Errorf("not moved: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(from, ".git"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := MoveGitDir(from, to); err == nil {
		t.Error("moved over a .git there")
	}
	if _, err := os.Stat(filepath.Join(from, ".git")); err != nil {
		t.Errorf("moved after all: %v", err)
	}
}
