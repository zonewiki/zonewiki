package adopt

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fingerprintFolder: a folder as adopt finds it: pages, and a .git whose
// HEAD names main, with a loose ref and a packed-refs.
func fingerprintFolder(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	compareFiles(t, folder, map[string]string{
		"index.md": "# Home\n", "notes/a.md": "a\n",
		".git/HEAD":            "ref: refs/heads/main\n",
		".git/refs/heads/main": "1111111111111111111111111111111111111111\n",
		".git/packed-refs":     "2222222222222222222222222222222222222222 refs/heads/old\n",
		".git/index":           "DIRC",
	})
	return folder
}

// fingerprintLater: a clock an hour on, by which a test's files are no
// longer just written (fingerprintRacy).
func fingerprintLater() time.Time { return time.Now().Add(time.Hour) }

// fingerprintOf: the fingerprint of folder, which must not fail.
func fingerprintOf(t *testing.T, folder string) string {
	t.Helper()
	f, err := fingerprintTree(os.DirFS(folder), fingerprintLater())
	if err != nil {
		t.Fatalf("Fingerprint: %v", err)
	}
	return f
}

func TestAdoptFingerprintSeesChange(t *testing.T) {
	later := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cases := []struct {
		name   string
		change func(t *testing.T, folder string)
		seen   bool
	}{
		{"nothing", func(*testing.T, string) {}, false},
		{"git's index written", func(t *testing.T, folder string) {
			compareFiles(t, folder, map[string]string{".git/index": "DIRC2"})
		}, false},
		{"a file added", func(t *testing.T, folder string) {
			compareFiles(t, folder, map[string]string{"notes/b.md": ""})
		}, true},
		{"a file touched", func(t *testing.T, folder string) {
			if err := os.Chtimes(filepath.Join(folder, "notes/a.md"), later, later); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"a file replaced by one of the same size and time", func(t *testing.T, folder string) {
			path := filepath.Join(folder, "notes/a.md")
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			compareFiles(t, folder, map[string]string{"notes/new": "b\n"})
			if err := os.Chtimes(filepath.Join(folder, "notes/new"), info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(folder, "notes/new"), path); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"HEAD moved", func(t *testing.T, folder string) {
			compareFiles(t, folder, map[string]string{".git/refs/heads/main": "3333333333333333333333333333333333333333\n"})
		}, true},
		{"the ref packed", func(t *testing.T, folder string) {
			compareFiles(t, folder, map[string]string{".git/packed-refs": "1111111111111111111111111111111111111111 refs/heads/main\n"})
			if err := os.Remove(filepath.Join(folder, ".git/refs/heads/main")); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"HEAD on another branch", func(t *testing.T, folder string) {
			compareFiles(t, folder, map[string]string{".git/HEAD": "ref: refs/heads/old\n"})
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			folder := fingerprintFolder(t)
			before := fingerprintOf(t, folder)
			c.change(t, folder)
			if after := fingerprintOf(t, folder); (after != before) != c.seen {
				t.Errorf("fingerprint changed: %v, want %v", after != before, c.seen)
			}
		})
	}
}

func TestAdoptFingerprintUnreadableIsError(t *testing.T) {
	cases := []struct {
		name string
		make func(t *testing.T, folder string)
	}{
		{"HEAD detached", func(t *testing.T, folder string) {
			compareFiles(t, folder, map[string]string{".git/HEAD": "1111111111111111111111111111111111111111\n"})
		}},
		{"HEAD out of the heads", func(t *testing.T, folder string) {
			compareFiles(t, folder, map[string]string{".git/HEAD": "ref: refs/heads/../../config\n"})
		}},
		{"HEAD with a trailing space", func(t *testing.T, folder string) {
			compareFiles(t, folder, map[string]string{".git/HEAD": "ref: refs/heads/main \n"})
		}},
		{"HEAD with CRLF", func(t *testing.T, folder string) {
			compareFiles(t, folder, map[string]string{".git/HEAD": "ref: refs/heads/main\r\n"})
		}},
		{"HEAD naming a branch git refuses", func(t *testing.T, folder string) {
			compareFiles(t, folder, map[string]string{".git/HEAD": "ref: refs/heads/ma~in\n"})
		}},
		{"no HEAD", func(t *testing.T, folder string) {
			if err := os.Remove(filepath.Join(folder, ".git/HEAD")); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			folder := fingerprintFolder(t)
			c.make(t, folder)
			if f, err := fingerprintTree(os.DirFS(folder), fingerprintLater()); err == nil {
				t.Errorf("Fingerprint = %s, want an error", f)
			}
		})
	}
	for _, fail := range []string{".", "notes", ".git/HEAD", ".git/refs/heads/main", ".git/packed-refs"} {
		t.Run(fail+" unreadable", func(t *testing.T) {
			if f, err := fingerprintTree(compareFailing(fingerprintFolder(t), fail), fingerprintLater()); err == nil {
				t.Errorf("Fingerprint = %s, want an error", f)
			}
		})
	}
	t.Run("an entry's Info failing", func(t *testing.T) {
		folder := fingerprintFolder(t)
		if f, err := fingerprintTree(adoptFailingFS{os.DirFS(folder), "notes/a.md", "info"}, fingerprintLater()); !errors.Is(err, adoptFailed) {
			t.Errorf("Fingerprint = %s, %v; want the Info's error", f, err)
		}
	})
}

func TestAdoptFingerprintRefusesJustWritten(t *testing.T) {
	folder := fingerprintFolder(t)
	if f, err := Fingerprint(folder); err == nil {
		t.Errorf("Fingerprint of files written just now = %s, want an error (their next write may keep every stamp)", f)
	}
	if _, err := fingerprintTree(os.DirFS(folder), fingerprintLater()); err != nil {
		t.Errorf("Fingerprint an hour on: %v", err)
	}
}
