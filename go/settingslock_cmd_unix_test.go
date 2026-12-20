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

// formatWaitBuffer: a command's stderr, read while it runs.
type formatWaitBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *formatWaitBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *formatWaitBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// formatWaitWiki: a wiki folder with the user alice, by zonewiki user add,
// and its environment.
func formatWaitWiki(t *testing.T) (dir string, getenv func(string) string) {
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

// A settings command that finds the settings lock held by a running
// format (LockSettingsForFormat, from its start to its end), says
// "waiting for a running format" once and waits: nothing written until the lock is let go, then
// it refuses (store's errFormatRan: what it checked may be of the layout
// before the format), and run again it makes its change. A space's file (zonewiki space) and the settings file
// (zonewiki user) alike.
func TestSpaceCommandWaitsForSettingsLock(t *testing.T) {
	dir, getenv := formatWaitWiki(t)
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
		unlock := formatWaitHold(t, getenv)
		var errs formatWaitBuffer
		done := make(chan int)
		go func() { done <- c.run(&errs) }()
		for deadline := time.Now().Add(10 * time.Second); !strings.Contains(errs.String(), "waiting for a running format"); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				unlock()
				t.Fatalf("%s: never said it waits: %q", c.name, errs.String())
			}
		}
		select {
		case code := <-done:
			t.Fatalf("%s: ran under the format's lock: %d %q", c.name, code, errs.String())
		case <-time.After(50 * time.Millisecond):
		}
		if b, _ := os.ReadFile(c.file); strings.Contains(string(b), c.has) {
			t.Errorf("%s: written under the format's lock", c.name)
		}
		unlock()
		if code := <-done; code == 0 || !strings.Contains(errs.String(), "run it again") {
			t.Fatalf("%s: ran on what it checked before the format: %d %q", c.name, code, errs.String())
		}
		if n := strings.Count(errs.String(), "waiting for a running format"); n != 1 {
			t.Errorf("%s: said it waits %d times: %q", c.name, n, errs.String())
		}
		if b, _ := os.ReadFile(c.file); strings.Contains(string(b), c.has) {
			t.Errorf("%s: written after a format ran: %q", c.name, b)
		}
		if code := c.run(io.Discard); code != 0 {
			t.Fatalf("%s run again: %d", c.name, code)
		}
		if b, _ := os.ReadFile(c.file); !strings.Contains(string(b), c.has) {
			t.Errorf("%s: not written when run again: %q", c.name, b)
		}
	}
}

// formatWaitHold: the settings lock held as a format holds it, until the
// func returned is called.
func formatWaitHold(t *testing.T, getenv func(string) string) func() {
	t.Helper()
	wk := wiki.NewWiki()
	if _, err := openConfig(wk, getenv); err != nil {
		t.Fatal(err)
	}
	h, err := wk.Store.LockSettingsForFormat()
	if err != nil {
		t.Fatal(err)
	}
	return h.Unlock
}

// Held by another command for a write (LockSettings, no format), a
// command waits for it without a word.
func TestSettingsCommandWaitsUnsaidForAWrite(t *testing.T) {
	dir, getenv := formatWaitWiki(t)
	unlock, err := store.LockFile(filepath.Join(dir, ".zone", "config.lock"))
	if err != nil {
		t.Fatal(err)
	}
	var errs formatWaitBuffer
	done := make(chan int)
	go func() {
		done <- userMain(wiki.NewWiki(), []string{"add", "bob"}, getenv, strings.NewReader("password\npassword\n"), io.Discard, &errs)
	}()
	select {
	case code := <-done:
		t.Fatalf("ran under another's lock: %d %q", code, errs.String())
	case <-time.After(100 * time.Millisecond):
	}
	unlock()
	if code := <-done; code != 0 || strings.Contains(errs.String(), "waiting") {
		t.Errorf("user add after a write: %d %q", code, errs.String())
	}
}

// The settings commands run beside a running Zonewiki, which holds the
// wiki folder's lock (LockFolder) as long as it runs: none of them takes
// it, so none is refused, and none says it waits.
func TestUserCommandRunsBesideServer(t *testing.T) {
	dir, getenv := formatWaitWiki(t)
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
