//go:build unix

package wiki

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// startFlipFolder: a folder holding files (wiki rels and their text;
// a rel ending in / a folder, one ending in .git a repository made by
// git init), for a start in a child process (startKindChildRun).
func startFlipFolder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		switch {
		case strings.HasSuffix(rel, ".git"):
			if out, err := exec.Command("git", "init", "-q", filepath.Dir(p)).CombinedOutput(); err != nil {
				t.Fatalf("git init: %v %s", err, out)
			}
		case strings.HasSuffix(rel, "/"):
			if err := os.MkdirAll(p, 0o777); err != nil {
				t.Fatal(err)
			}
		default:
			if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

// startFlipSkipNoGit: the test skipped where git isn't installed.
func startFlipSkipNoGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
}

// A start on a folder whose lock is held (a Zonewiki or a zonewiki
// format running there) is refused before it writes or drops anything:
// the cut-off temp file of .zone/format stays, no uploads' folder is
// made. With the lock free, the same start drops the temp file.
func TestStartWritesNothingBeforeLock(t *testing.T) {
	startFlipSkipNoGit(t)
	temp := ".zone/.format.tmp-1"
	dir := startFlipFolder(t, map[string]string{store.FormatFileName: "4\n", temp: "4", "main/.git": "",
		people.ConfigName(): "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n"})
	lock, err := store.LockFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	out, err := startKindChildRun(dir)
	if err == nil || !strings.Contains(out, "another Zonewiki is running") {
		t.Errorf("start under a held lock: %v\n%s", err, out)
	}
	for _, rel := range []string{temp, store.FormatFileName} {
		if _, err := os.Lstat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("%s after the refused start: %v", rel, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "_assets")); err == nil {
		t.Error("the refused start made _assets")
	}
	lock.Close()
	if out, err := startKindChildRun(dir); err != nil {
		t.Fatalf("start with the lock free: %v\n%s", err, out)
	}
	if _, err := os.Lstat(filepath.Join(dir, temp)); err == nil {
		t.Error("the start didn't drop the cut-off temp file")
	}
	if _, err := os.Lstat(filepath.Join(dir, "_assets")); err == nil {
		t.Error("the start made _assets")
	}
}

// The start refuses what it doesn't serve, saying what to do, and writes
// nothing. Through the format's one check (FormatRefusalIn): formats
// 1 to 3, a wiki served before the format file and one imported from an
// archive of before it are sent up release by release; a folder with repositories Zonewiki made (.zone/repos) and no format
// file says the file is missing, one with someone else's how to take them
// in, never to write the file; a root .git under format 4 is refused once, for the root,
// and the cut-off store in .zone/tmp is kept: refused, nothing is swept.
// Through the store's own check alone (storesCheck), once the stores are
// read: a bare repository in main/.
func TestStartRefusesWhatItDoesNotServe(t *testing.T) {
	startFlipSkipNoGit(t)
	for _, c := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"format 3", map[string]string{store.OldFormatFileName: "3\n", ".git": ""}, store.GoUp},
		{"format 1", map[string]string{store.OldFormatFileName: "1\n"}, store.GoUp},
		{"format 2", map[string]string{store.OldFormatFileName: "2\n", ".git": ""}, store.GoUp},
		{"served before the file", map[string]string{".zone/secret_key": "k"}, store.GoUp},
		{"imported before the file", map[string]string{".zone/" + store.ImportedName: ""}, store.GoUp},
		{"repositories, no format file", map[string]string{"main/.git": "", "dev/.git": "",
			".zone/" + store.ReposListName: "main\tstart\t\ndev\twrite\t\n"}, "has no " + store.FormatFileName},
		{"another's repositories, no format file", map[string]string{"main/.git": "", "dev/.git": ""}, "zonewiki space adopt THAT-FOLDER dev"},
		{"root repository in format 4", map[string]string{store.FormatFileName: "4\n", ".git": "", "main/.git": "",
			".zone/tmp/store-1/store/x.md": "x"}, "no repository holds another"},
		{"a bare repository in main/", map[string]string{store.FormatFileName: "4\n", store.OldFormatFileName: "4\n",
			"main/.git/HEAD": "ref: refs/heads/main\n", "main/.git/config": "[core]\n\trepositoryformatversion = 0\n\tbare = true\n",
			"main/.git/objects/": "", "main/.git/refs/": "", ".zone/" + store.ReposListName: "main\tstart\t\n",
			people.ConfigName(): "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n"}, "is a bare repository"},
	} {
		dir := startFlipFolder(t, c.files)
		before := startFlipTree(t, dir)
		out, err := startKindChildRun(dir)
		if err == nil || !strings.Contains(out, c.want) {
			t.Errorf("%s: %v, want refused saying %q\n%s", c.name, err, c.want, out)
		}
		if after := startFlipTree(t, dir); !slices.Equal(before, after) {
			t.Errorf("%s: the refused start changed the folder: %v, was %v", c.name, after, before)
		}
	}
}

// A start on an empty folder makes a new wiki: its format file says 4,
// not named yet, and main/ is a repository. Its next start is refused where
// its session key can't be read.
func TestStartNewWikiFileThenMainThroughStart(t *testing.T) {
	startFlipSkipNoGit(t)
	dir := t.TempDir()
	if out, err := startKindChildRun(dir); err != nil {
		t.Fatalf("start: %v\n%s", err, out)
	}
	if b, err := os.ReadFile(filepath.Join(dir, store.FormatFileName)); err != nil || string(b) != "4 unnamed\n" {
		t.Errorf("format file %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "main", ".git", "HEAD")); err != nil {
		t.Errorf("main's repository: %v", err)
	}
	key := filepath.Join(dir, people.StateDirName, "secret_key")
	if err := errors.Join(os.Remove(key), os.Mkdir(key, 0o700)); err != nil {
		t.Fatal(err)
	}
	if out, err := startKindChildRun(dir); err == nil || !strings.Contains(out, "the session key can't be read") {
		t.Errorf("a session key that can't be read: %v, want refused\n%s", err, out)
	}
	if st, err := os.Lstat(key); err != nil || !st.IsDir() {
		t.Errorf("what is at the key's name is changed: %v", err)
	}
}

// main/ as a new wiki's start makes it (its empty ignore file and
// repository) without a format file is no stopped start's, which writes
// the file first, but a wiki that lost it: refused, no file written.
func TestStartMainWithoutFormatFileRefusedThroughStart(t *testing.T) {
	startFlipSkipNoGit(t)
	dir := t.TempDir()
	main := filepath.Join(dir, "main")
	if err := os.MkdirAll(main, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(main, ".gitignore"), nil, 0o666); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", ".gitignore"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "Make the main space's store of a new wiki"}} {
		if out, err := exec.Command("git", append([]string{"-C", main}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if out, err := startKindChildRun(dir); err == nil || !strings.Contains(out, "isn't on .zone/"+store.ReposListName) {
		t.Fatalf("the start: %v, want refused\n%s", err, out)
	}
	if b, err := os.ReadFile(filepath.Join(dir, store.FormatFileName)); err == nil {
		t.Errorf("format file %q written, want none", b)
	}
}

// startFlipTree: every path in dir (wiki rels, A–Z) outside .git
// folders.
func startFlipTree(t *testing.T, dir string) []string {
	t.Helper()
	var rels []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(dir, p)
		rels = append(rels, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return rels
}
