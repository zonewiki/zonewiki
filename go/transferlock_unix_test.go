//go:build unix

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	page := filepath.Join(data, "main", "page.md")
	if err := os.MkdirAll(filepath.Dir(page), 0o777); err != nil {
		t.Fatal(err)
	}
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

// An import moves its .zone into place under the settings lock, as every
// writer of .zone/config takes it: held by another (a settings command),
// the move waits, writing nothing, and then moves the files in beside
// the lock's own file.
func TestAnImportMovesInUnderTheSettingsLock(t *testing.T) {
	wk := importFolder(t)
	r := &importRun{stderr: &bytes.Buffer{}}
	if err := r.makeStage(wk); err != nil {
		t.Fatal(err)
	}
	r.wiki = filepath.Join(r.stage, "wiki")
	for rel, text := range map[string]string{".zone/config": "locale = de-AT\n", ".zone/spaces/dev": "members = alice:owns\n", "main/page.md": "# Page\n", "main/.git/HEAD": "x\n"} {
		p := filepath.Join(r.wiki, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h, err := wk.Store.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() { done <- r.moveIntoPlace(wk) }()
	select {
	case err := <-done:
		h.Unlock()
		t.Fatalf("moved in under another's settings lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, "main", "page.md")); err == nil {
		t.Error("a page moved in under another's settings lock")
	}
	h.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".zone/config", ".zone/spaces/dev", ".zone/config.lock", "main/page.md", "main/.git/HEAD"} {
		if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s after the move: %v", rel, err)
		}
	}
	if _, err := os.Stat(r.stage); err == nil {
		t.Error("the stage is left")
	}
}

// A settings command run while the import fetched (no lock held then)
// wrote .zone/config: moving in refuses, keeping the command's file,
// rather than silently replacing it.
func TestAnImportRefusesWhatWasWrittenBesideIt(t *testing.T) {
	wk := importFolder(t)
	r := &importRun{stderr: &bytes.Buffer{}}
	if err := r.makeStage(wk); err != nil {
		t.Fatal(err)
	}
	r.wiki = filepath.Join(r.stage, "wiki")
	for rel, text := range map[string]string{".zone/config": "locale = de-AT\n", "main/page.md": "# Page\n", "main/.git/HEAD": "x\n"} {
		p := filepath.Join(r.wiki, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(wk.Store.Cfg.Data, ".zone", "config")
	if err := os.MkdirAll(filepath.Dir(config), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("[user bob]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := r.moveIntoPlace(wk)
	if err == nil || !strings.Contains(err.Error(), "during the import (.zone/config)") {
		t.Errorf("moved in over a file written beside the import: %v", err)
	}
	if b, _ := os.ReadFile(config); string(b) != "[user bob]\n" {
		t.Errorf("the command's file is now %q", b)
	}
	if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, "main", "page.md")); err == nil {
		t.Error("a page moved in beside the command's file")
	}
	// Nothing was moved: the stage goes, and an import run again refuses
	// the folder, the command's file still there.
	r.giveUp()
	if err := r.makeStage(wk); err == nil || !strings.Contains(err.Error(), "isn't empty (it holds .zone/config)") {
		t.Errorf("the import run again: %v", err)
	}
	if got := folderNames(t, wk.Store.Cfg.Data); len(got) != 1 {
		t.Errorf("the folder holds %q", got)
	}
	if b, _ := os.ReadFile(config); string(b) != "[user bob]\n" {
		t.Errorf("the command's file after the import run again is %q", b)
	}
}
