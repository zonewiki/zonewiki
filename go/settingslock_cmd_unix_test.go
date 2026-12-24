//go:build unix

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// settingsWaitBuffer: a command's stderr, read while it runs.
type settingsWaitBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *settingsWaitBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *settingsWaitBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// settingsWaitWiki: a wiki folder with the user alice, by zonewiki user add,
// and its environment.
func settingsWaitWiki(t *testing.T) (dir string, getenv func(string) string) {
	t.Helper()
	dir = t.TempDir()
	getenv = func(k string) string {
		if k == "ZONE_DATA" {
			return dir
		}
		return ""
	}
	var out, errs bytes.Buffer
	if code := userMain(wiki.NewWiki(), []string{"add", "alice"}, getenv, strings.NewReader("password\npassword\n"), &out, &errs); code != 0 {
		t.Fatalf("user add alice: %s", errs.String())
	}
	return dir, getenv
}

// A settings command that finds the settings lock held by another waits
// for it: nothing is written until it is let go, then it makes its change,
// a space's file (zonewiki space) and the settings file (zonewiki user)
// alike.
func TestSpaceCommandWaitsForSettingsLock(t *testing.T) {
	dir, getenv := settingsWaitWiki(t)
	for _, c := range []struct {
		name string
		run  func(stderr io.Writer) int
		file string
		has  string
	}{
		{"space add", func(stderr io.Writer) int {
			return spaceMain(wiki.NewWiki(), []string{"add", "garden", "+alice:owns"}, getenv, io.Discard, stderr)
		}, filepath.Join(dir, ".zone", "spaces", "garden"), "alice:owns"},
		{"space members", func(stderr io.Writer) int {
			return spaceMain(wiki.NewWiki(), []string{"members", "garden", "+alice:owns", "+everyone:reads"}, getenv, io.Discard, stderr)
		}, filepath.Join(dir, ".zone", "spaces", "garden"), "everyone:reads"},
		{"user add", func(stderr io.Writer) int {
			return userMain(wiki.NewWiki(), []string{"add", "bob"}, getenv, strings.NewReader("password\npassword\n"), io.Discard, stderr)
		}, filepath.Join(dir, ".zone", "config"), "[user bob]"},
	} {
		unlock, err := store.LockFile(filepath.Join(dir, ".zone", "config.lock"))
		if err != nil {
			t.Fatal(err)
		}
		var errs settingsWaitBuffer
		done := make(chan int)
		go func() { done <- c.run(&errs) }()
		select {
		case code := <-done:
			t.Fatalf("%s: ran under another's lock: %d %q", c.name, code, errs.String())
		case <-time.After(100 * time.Millisecond):
		}
		if b, _ := os.ReadFile(c.file); strings.Contains(string(b), c.has) {
			t.Errorf("%s: written under another's lock", c.name)
		}
		unlock()
		if code := <-done; code != 0 || strings.Contains(errs.String(), "waiting") {
			t.Fatalf("%s: after the lock was let go: %d %q", c.name, code, errs.String())
		}
		if b, _ := os.ReadFile(c.file); !strings.Contains(string(b), c.has) {
			t.Errorf("%s: not written: %q", c.name, b)
		}
	}
}

// The settings commands run beside a running Zonewiki, which holds the
// wiki folder's lock (LockFolder) as long as it runs: none of them takes
// it, so none is refused, and none says it waits.
func TestUserCommandRunsBesideServer(t *testing.T) {
	dir, getenv := settingsWaitWiki(t)
	lock, err := store.LockFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	for _, c := range []struct {
		name string
		run  func(stdout, stderr io.Writer) int
	}{
		{"user add", func(stdout, stderr io.Writer) int {
			return userMain(wiki.NewWiki(), []string{"add", "bob"}, getenv, strings.NewReader("password\npassword\n"), stdout, stderr)
		}},
		{"user group", func(stdout, stderr io.Writer) int {
			return userMain(wiki.NewWiki(), []string{"group", "bob", "+dev"}, getenv, strings.NewReader(""), stdout, stderr)
		}},
		{"group owners", func(stdout, stderr io.Writer) int {
			return groupMain(wiki.NewWiki(), []string{"owners", "dev", "+alice"}, getenv, stdout, stderr)
		}},
		{"space add", func(stdout, stderr io.Writer) int {
			return spaceMain(wiki.NewWiki(), []string{"add", "garden", "+alice:owns", "+bob"}, getenv, stdout, stderr)
		}},
		{"config set", func(stdout, stderr io.Writer) int {
			return configMain(wiki.NewWiki(), []string{"set", "locale", "de-AT"}, getenv, strings.NewReader(""), stdout, stderr)
		}},
	} {
		var out, errs bytes.Buffer
		if code := c.run(&out, &errs); code != 0 || strings.Contains(errs.String(), "waiting") {
			t.Errorf("%s beside a running Zonewiki: %d %q %q", c.name, code, out.String(), errs.String())
		}
	}
	if _, err := store.LockFolder(dir); err != store.ErrFolderTaken {
		t.Errorf("the folder's lock after the commands: %v, want still the server's", err)
	}
}
