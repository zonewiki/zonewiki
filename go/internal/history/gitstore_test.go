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

// Where a folder's history is kept: in it or nowhere "", else as a link
// or git's file says it; what says nothing is an error, never "".
func TestGitElsewhere(t *testing.T) {
	for name, c := range map[string]struct {
		put  func(git string) error
		want string
		bad  bool
	}{
		"none":         {func(string) error { return nil }, "", false},
		"a folder":     {func(git string) error { return os.Mkdir(git, 0o700) }, "", false},
		"a link":       {func(git string) error { return os.Symlink("../away.git", git) }, "../away.git", false},
		"a file":       {func(git string) error { return os.WriteFile(git, []byte("gitdir: /srv/away.git\n"), 0o600) }, "/srv/away.git", false},
		"another file": {func(git string) error { return os.WriteFile(git, []byte("notes\n"), 0o600) }, "", true},
	} {
		dir := t.TempDir()
		if err := c.put(filepath.Join(dir, ".git")); err != nil {
			t.Fatal(err)
		}
		if at, err := GitElsewhere(dir); at != c.want || (err != nil) != c.bad {
			t.Errorf("%s: %q, %v", name, at, err)
		}
	}
}
