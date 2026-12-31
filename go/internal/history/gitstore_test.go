package history

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCommitMessage(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"notes.md": "Save notes", "journal/day.md": "Save journal/day", "_assets/a.png": "Update _assets/a.png",
	} {
		if got := string(CommitMessage(path)); got != want {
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

// Whose alternates lead into a folder: said whole or from its objects, a
// link followed; none, a comment, a path elsewhere, beside it or gone
// borrows nothing; one in quotes, or a file that can't be read, is an
// error, never "no".
func TestBorrowsFrom(t *testing.T) {
	top := t.TempDir()
	lender, dir := filepath.Join(top, "dev"), filepath.Join(top, "main")
	info := filepath.Join(dir, ".git", "objects", "info")
	for _, at := range []string{filepath.Join(lender, ".git", "objects"), filepath.Join(top, "dev2"), info} {
		if err := os.MkdirAll(at, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(lender, filepath.Join(top, "link")); err != nil {
		t.Fatal(err)
	}
	if lent, err := BorrowsFrom(dir, lender); lent || err != nil {
		t.Errorf("no alternates: %v, %v", lent, err)
	}
	alternates := filepath.Join(info, "alternates")
	for text, want := range map[string]struct{ lent, bad bool }{
		filepath.Join(lender, ".git", "objects") + "\n":      {true, false},
		"# one\n\n../../../dev/.git/objects":                 {true, false},
		filepath.Join(top, "link", ".git", "objects") + "\n": {true, false},
		"# " + lender + "\n":                                 {false, false},
		filepath.Join(top, "dev2") + "\n/nowhere/objects\n":  {false, false},
		`"` + lender + `"`:                                   {false, true},
	} {
		if err := os.WriteFile(alternates, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if lent, err := BorrowsFrom(dir, lender); lent != want.lent || (err != nil) != want.bad {
			t.Errorf("%q: %v, %v", text, lent, err)
		}
	}
	if err := os.Remove(alternates); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(alternates, 0o700); err != nil {
		t.Fatal(err)
	}
	if lent, err := BorrowsFrom(dir, lender); lent || err == nil {
		t.Errorf("unreadable: %v, %v", lent, err)
	}
}

// Borrowed another way than by its own alternates: a worktree of the
// lender or a link to its .git keeps the whole history there, an objects
// folder linked elsewhere says its relative path from there, a link among
// the objects leads there, and an
// alternate has alternates of its own, which may lead round in a ring. A
// single file linked there is borrowed too.
func TestBorrowsFromByAnotherWay(t *testing.T) {
	for name, c := range map[string]struct {
		links, files map[string]string
		lent, loses  bool // borrows from dev; a prune of dev could take what it needs
	}{
		"worktree":      {nil, map[string]string{"main/.git": "gitdir: TOP/dev/.git/worktrees/main\n"}, true, false},
		"relative file": {nil, map[string]string{"main/.git": "gitdir: ../dev/.git/worktrees/main\n"}, true, false},
		"linked .git":   {map[string]string{"main/.git": "../dev/.git"}, nil, true, false},
		"worktree of a borrower": {nil, map[string]string{"main/.git": "gitdir: TOP/away/.git/worktrees/main\n",
			"away/.git/worktrees/main/commondir": "../..\n", "away/.git/objects/info/alternates": "TOP/dev/.git/objects\n"}, true, true},
		"worktree git knows": {nil, map[string]string{"main/.git": "gitdir: TOP/dev/.git/worktrees/main\n",
			"dev/.git/worktrees/main/commondir": "../..\n", "dev/.git/worktrees/main/gitdir": "TOP/main/.git\n"}, true, false},
		"worktree git passes over": {nil, map[string]string{"main/.git": "gitdir: TOP/dev/.git/worktrees/main\n",
			"dev/.git/worktrees/main/commondir": "../..\n"}, true, true},
		"commondir": {nil, map[string]string{"main/.git/commondir": "TOP/dev/.git\n"}, true, true},
		"submodule": {nil, map[string]string{"main/.git": "gitdir: ../dev/.git/modules/main\n", "dev/.git/modules/main/objects/ab/x": ""}, true, false},
		"linked objects": {map[string]string{"main/.git/objects": "TOP/away/objects"},
			map[string]string{"away/objects/info/alternates": "../../dev/.git/objects\n"}, true, true},
		"chain": {nil, map[string]string{"main/.git/objects/info/alternates": "TOP/away/objects\n",
			"away/objects/info/alternates": "TOP/dev/.git/objects\n"}, true, true},
		"linked packs":        {map[string]string{"main/.git/objects/pack": "TOP/dev/.git/objects/pack"}, nil, true, true},
		"linked loose folder": {map[string]string{"main/.git/objects/ab": "TOP/dev/.git/objects/pack"}, nil, true, true},
		"linked pack file": {map[string]string{"main/.git/objects/pack/a.pack": "TOP/dev/.git/objects/pack/a.pack"},
			map[string]string{"dev/.git/objects/pack/a.pack": ""}, true, true},
		"linked loose file": {map[string]string{"main/.git/objects/ab/x": "TOP/dev/.git/objects/ab/x"},
			map[string]string{"dev/.git/objects/ab/x": ""}, true, true},
		"linked file in linked packs": {map[string]string{"main/.git/objects/pack": "TOP/away/pack", "away/pack/a.pack": "TOP/dev/.git/objects/pack/a.pack"},
			map[string]string{"dev/.git/objects/pack/a.pack": ""}, true, true},
		"ring": {nil, map[string]string{"main/.git/objects/info/alternates": "TOP/away/objects\n",
			"away/objects/info/alternates": "TOP/main/.git/objects\n"}, false, false},
		"lender a worktree": {nil, map[string]string{"main/.git/objects/info/alternates": "TOP/away/objects\n", "away/objects/ab/x": "",
			"dev/.git": "gitdir: TOP/away/.git/worktrees/dev\n"}, false, false},
		"kept elsewhere": {nil, map[string]string{"main/.git": "gitdir: TOP/away/.git\n", "away/.git/HEAD": "x"}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			top := t.TempDir()
			var err error
			if c.files["dev/.git"] == "" {
				err = errors.Join(os.MkdirAll(filepath.Join(top, "dev", ".git", "worktrees", "main"), 0o700),
					os.MkdirAll(filepath.Join(top, "dev", ".git", "objects", "pack"), 0o700))
			}
			for at, text := range c.files {
				at = filepath.Join(top, at)
				err = errors.Join(err, os.MkdirAll(filepath.Dir(at), 0o700),
					os.WriteFile(at, []byte(strings.ReplaceAll(text, "TOP", top)), 0o600))
			}
			for at, to := range c.links {
				at = filepath.Join(top, at)
				err = errors.Join(err, os.MkdirAll(filepath.Dir(at), 0o700), os.Symlink(strings.ReplaceAll(to, "TOP", top), at))
			}
			if err != nil {
				t.Fatal(err)
			}
			if lent, err := BorrowsFrom(filepath.Join(top, "main"), filepath.Join(top, "dev")); lent != c.lent || err != nil {
				t.Errorf("%v, %v; want %v", lent, err, c.lent)
			}
			r, err := ReadsOf(filepath.Join(top, "main"))
			if err != nil {
				t.Fatal(err)
			}
			if loses, err := r.LosesBy(filepath.Join(top, "dev")); loses != c.loses || err != nil {
				t.Errorf("a prune of it: %v, %v; want %v", loses, err, c.loses)
			}
		})
	}
}

// Where a repository reads from can't be told, and is an error, never
// "nowhere": its .git, or its commondir, leads to what isn't there, as on a
// disk not mounted, or a folder of its objects, or one on the way to an
// alternate, can't be read. No .git reads nothing.
func TestReadsOfCantTell(t *testing.T) {
	shut := func(at string) func(t *testing.T, git string) error {
		return func(t *testing.T, git string) error {
			dir := filepath.Join(git, at)
			err := errors.Join(os.MkdirAll(filepath.Join(dir, "in"), 0o700), os.Chmod(dir, 0))
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			if _, err := os.ReadDir(dir); err == nil {
				t.Skip("this user reads any folder")
			}
			return err
		}
	}
	for name, c := range map[string]struct {
		make func(t *testing.T, git string) error
		bad  bool
	}{
		"no .git":            {func(*testing.T, string) error { return nil }, false},
		"a link to nowhere":  {func(_ *testing.T, git string) error { return os.Symlink("nowhere", git) }, true},
		"a file for nowhere": {func(_ *testing.T, git string) error { return os.WriteFile(git, []byte("gitdir: nowhere\n"), 0o600) }, true},
		"commondir to nowhere": {func(_ *testing.T, git string) error {
			return errors.Join(os.Mkdir(git, 0o700), os.WriteFile(filepath.Join(git, "commondir"), []byte("nowhere\n"), 0o600))
		}, true},
		"a loose folder shut": {shut("objects/ab"), true},
		"git folder shut":     {shut(""), true},
		"way to an alternate shut": {func(t *testing.T, git string) error {
			info := filepath.Join(git, "objects", "info")
			return errors.Join(shut("../away")(t, git), os.MkdirAll(info, 0o700),
				os.WriteFile(filepath.Join(info, "alternates"), []byte("../../away/in\n"), 0o600))
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := c.make(t, filepath.Join(dir, ".git")); err != nil {
				t.Fatal(err)
			}
			if r, err := ReadsOf(dir); (err != nil) != c.bad {
				t.Errorf("%+v, %v; want an error %v", r, err, c.bad)
			}
		})
	}
}
