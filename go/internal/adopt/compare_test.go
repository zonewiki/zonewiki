package adopt

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/reformat"
)

// compareFiles: files written below dir, by slash path.
func compareFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// compareFolderAndStage: a folder and a staged checkout, each with its own .git,
// holding the same pages.
func compareFolderAndStage(t *testing.T) (folder, staged string) {
	t.Helper()
	folder, staged = t.TempDir(), t.TempDir()
	pages := map[string]string{"index.md": "# Home\n", "notes/a.md": "a\n", "_assets/p.png": "\x89PNG"}
	compareFiles(t, folder, pages)
	compareFiles(t, staged, pages)
	compareFiles(t, folder, map[string]string{".git/HEAD": "ref: refs/heads/main\n", ".git/config": "[core]\n"})
	compareFiles(t, staged, map[string]string{".git/HEAD": "ref: refs/heads/trunk\n"})
	return folder, staged
}

// compareRefused: Compare's reasons, each "word: text"; nil where it passes.
func compareRefused(t *testing.T, folder, staged string, gitignoreAdded bool) []string {
	t.Helper()
	err := Compare(folder, staged, gitignoreAdded)
	if err == nil {
		return nil
	}
	var refused reformat.Refused
	if !errors.As(err, &refused) {
		t.Fatalf("Compare: %v, not a refusal", err)
	}
	var lines []string
	for _, r := range refused {
		lines = append(lines, r.Error())
	}
	return lines
}

func TestAdoptCompare(t *testing.T) {
	cases := []struct {
		name string
		mend func(t *testing.T, folder, staged string)
		want []string
	}{
		{"same", func(*testing.T, string, string) {}, nil},
		{"mode only", func(t *testing.T, folder, _ string) {
			if err := os.Chmod(filepath.Join(folder, "notes/a.md"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, nil},
		{"changed", func(t *testing.T, folder, _ string) {
			compareFiles(t, folder, map[string]string{"notes/a.md": "b\n"})
		}, []string{"dirty: changed since the last commit: notes/a.md"}},
		{"deleted", func(t *testing.T, folder, _ string) {
			if err := os.Remove(filepath.Join(folder, "index.md")); err != nil {
				t.Fatal(err)
			}
		}, []string{"dirty: deleted since the last commit: index.md"}},
		{"untracked and ignored", func(t *testing.T, folder, _ string) {
			compareFiles(t, folder, map[string]string{"draft.md": "x", ".DS_Store": "x", "notes/.git/HEAD": "x"})
		}, []string{"dirty: not in git (untracked or ignored): .DS_Store, draft.md, notes/.git/HEAD"}},
		{"each kind", func(t *testing.T, folder, staged string) {
			compareFiles(t, folder, map[string]string{"notes/a.md": "b\n", "new.md": "x"})
			compareFiles(t, staged, map[string]string{"gone.md": "x"})
		}, []string{
			"dirty: changed since the last commit: notes/a.md",
			"dirty: deleted since the last commit: gone.md",
			"dirty: not in git (untracked or ignored): new.md",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			folder, staged := compareFolderAndStage(t)
			c.mend(t, folder, staged)
			if got := compareRefused(t, folder, staged, false); strings.Join(got, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("Compare refused\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}

func TestAdoptCompareNamesAtMostTwenty(t *testing.T) {
	folder, staged := compareFolderAndStage(t)
	for i := range 25 {
		compareFiles(t, folder, map[string]string{fmt.Sprintf("n%02d.md", i): "x"})
	}
	got := compareRefused(t, folder, staged, false)
	if len(got) != 1 || !strings.Contains(got[0], "n19.md and 5 more") || strings.Contains(got[0], "n20.md") {
		t.Errorf("Compare refused %q, want twenty named and 5 more", got)
	}
}

func TestAdoptCompareGitignoreOnlyWhereNone(t *testing.T) {
	cases := []struct {
		name           string
		folderHas      *string
		gitignoreAdded bool
		want           string
	}{
		{"added, folder has none", nil, true, ""},
		{"added, folder has one with content", compareText("*.tmp\n"), true, "dirty: not in git (untracked or ignored): .gitignore"},
		{"added, folder has one with CRLF", compareText("\r\n"), true, "dirty: not in git (untracked or ignored): .gitignore"},
		{"added, folder has an empty one", compareText(""), true, ""},
		{"in the history, folder deleted it", nil, false, "dirty: deleted since the last commit: .gitignore"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			folder, staged := compareFolderAndStage(t)
			compareFiles(t, staged, map[string]string{".gitignore": ""})
			if c.folderHas != nil {
				compareFiles(t, folder, map[string]string{".gitignore": *c.folderHas})
			}
			if got := strings.Join(compareRefused(t, folder, staged, c.gitignoreAdded), "\n"); got != c.want {
				t.Errorf("Compare refused %q, want %q", got, c.want)
			}
		})
	}
}

func compareText(s string) *string { return &s }

func TestAdoptCompareSaysLineEndings(t *testing.T) {
	folder, staged := compareFolderAndStage(t)
	compareFiles(t, folder, map[string]string{"notes/b.md": "one\r\ntwo\r\n", "notes/c.md": "one\r\n"})
	compareFiles(t, staged, map[string]string{"notes/b.md": "one\ntwo\n", "notes/c.md": "two\n"})
	want := "dirty: changed since the last commit: notes/c.md\n" +
		"dirty: line endings changed by git's config (core.autocrlf?): notes/b.md"
	if got := strings.Join(compareRefused(t, folder, staged, false), "\n"); got != want {
		t.Errorf("Compare refused\n%s\nwant\n%s", got, want)
	}
}

func TestAdoptCompareReadErrorRefuses(t *testing.T) {
	cases := []struct {
		name               string
		folderOf, stagedOf string // the path whose read fails, in the folder or in the stage
		how                string // how the read fails: "open" where empty
		make               func(t *testing.T, folder, staged string)
	}{
		{name: "a file of the folder failing midway", folderOf: "notes/a.md", how: "read"},
		{name: "a staged file failing midway", stagedOf: "notes/a.md", how: "read"},
		{name: "a file of the folder unreadable", folderOf: "notes/a.md"},
		{name: "a staged file unreadable", stagedOf: "index.md"},
		{name: "a folder of the folder unreadable", folderOf: "notes"},
		{name: "the folder unreadable", folderOf: "."},
		{name: "a symlink in the folder", make: func(t *testing.T, folder, _ string) {
			if err := os.Symlink("index.md", filepath.Join(folder, "link.md")); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "no staged checkout", make: func(t *testing.T, _, staged string) {
			if err := os.RemoveAll(staged); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			folder, staged := compareFolderAndStage(t)
			if c.make != nil {
				c.make(t, folder, staged)
			}
			how := cmp.Or(c.how, "open")
			err := compareTrees(adoptTree{folder, adoptFailingFS{os.DirFS(folder), c.folderOf, how}}, adoptTree{staged, adoptFailingFS{os.DirFS(staged), c.stagedOf, how}}, false)
			var refused reformat.Refused
			if !errors.As(err, &refused) || len(refused) != 1 || !strings.HasPrefix(refused[0].Error(), "dirty: the folder can't be compared with its history") {
				t.Errorf("Compare: %v; want the folder can't be compared", err)
			}
		})
	}
}

// adoptFailingFS: a folder whose read of the path fail fails, as a
// file or folder that can't be read does (for root too, which reads
// every file whatever its mode): its Open where how is "open", a Read
// of the open file where "read", its entry's Info where "info".
type adoptFailingFS struct {
	fsys      fs.FS
	fail, how string
}

// adoptFailed: the error adoptFailingFS fails with.
var adoptFailed = errors.New("can't be read (the test's)")

func (f adoptFailingFS) Open(name string) (fs.File, error) {
	if name == f.fail && f.how == "open" {
		return nil, &fs.PathError{Op: "open", Path: name, Err: adoptFailed}
	}
	file, err := f.fsys.Open(name)
	if err == nil && name == f.fail && f.how == "read" {
		return &adoptFailingFile{File: file}, nil
	}
	return file, err
}

// ReadDir: fs.ReadDir of f's folder, failing as Open does where how is
// "open", the entry fail's Info failing where "info".
func (f adoptFailingFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == f.fail && f.how == "open" {
		return nil, &fs.PathError{Op: "open", Path: name, Err: adoptFailed}
	}
	entries, err := fs.ReadDir(f.fsys, name)
	for i, e := range entries {
		if path.Join(name, e.Name()) == f.fail && f.how == "info" {
			entries[i] = adoptFailingEntry{e}
		}
	}
	return entries, err
}

// adoptFailingFile: a file whose first Read gives one byte, the next
// fail.
type adoptFailingFile struct {
	fs.File
	read bool
}

func (f *adoptFailingFile) Read(p []byte) (int, error) {
	if f.read || len(p) == 0 {
		return 0, adoptFailed
	}
	f.read = true
	return f.File.Read(p[:1])
}

// adoptFailingEntry: an entry whose Info fails.
type adoptFailingEntry struct{ fs.DirEntry }

func (adoptFailingEntry) Info() (fs.FileInfo, error) { return nil, adoptFailed }

// compareFailing: the folder dir, its Open of fail failing ("": none).
func compareFailing(dir, fail string) fs.FS {
	return adoptFailingFS{os.DirFS(dir), fail, "open"}
}

func TestAdoptTreeSize(t *testing.T) {
	folder, _ := compareFolderAndStage(t)
	size, err := TreeSize(folder)
	want := int64(len("# Home\n") + len("a\n") + len("\x89PNG") + len("ref: refs/heads/main\n") + len("[core]\n"))
	if err != nil || size != want {
		t.Fatalf("TreeSize = %d, %v; want %d", size, err, want)
	}
	for _, failing := range []adoptFailingFS{{os.DirFS(folder), "notes", "open"}, {os.DirFS(folder), "notes/a.md", "info"}} {
		if size, err := treeSize(failing); !errors.Is(err, adoptFailed) {
			t.Errorf("TreeSize with %s's %s failing = %d, %v; want its error", failing.fail, failing.how, size, err)
		}
	}
}
