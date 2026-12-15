//go:build unix

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// An import into a folder whose lock is held (a Zonewiki running on it)
// is refused before it touches anything: here an import's stage that
// looks unfinished beside a page, which an import would empty the folder
// of, starting over.
func TestAnImportBesideARunningZonewikiIsRefused(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	data := t.TempDir()
	page := filepath.Join(data, "page.md")
	if err := os.WriteFile(page, []byte("# Page\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(data, store.ImportDirName), 0o700); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "w.tar.gz")
	if err := os.WriteFile(archive, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	lock, err := store.LockFolder(data)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	getenv := func(k string) string {
		if k == "ZONE_DATA" {
			return data
		}
		return ""
	}
	var stdout, stderr bytes.Buffer
	if code := importMain(wiki.NewWiki(), []string{archive}, getenv, nil, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "another Zonewiki is running") {
		t.Errorf("an import beside a running Zonewiki: %d, %q", code, stderr.String())
	}
	if _, err := os.Stat(page); err != nil {
		t.Errorf("the page is gone: %v", err)
	}
}
