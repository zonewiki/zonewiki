package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/storage"
)

// unlistedStore: a store whose table has main and dev, with what lies
// beside them on disk: the folders lone and ~/ghost/shed of no space
// listed, each with a registry; the file stray, the folder Loud (no
// store's key) and a link to lone.
func unlistedStore(t *testing.T) *Store {
	t.Helper()
	st := firstWriteStore(t, false, "main", "dev")
	for _, key := range []string{"lone", "~/ghost/shed", "Loud"} {
		dir := filepath.Join(st.Cfg.Data, key, "_tasks")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "lists.json"), []byte(key), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "stray"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("lone", filepath.Join(st.Cfg.Data, "linked")); err != nil {
		t.Fatal(err)
	}
	return st
}

// unlistedRules: rules that take every name.
var unlistedRules = storage.NameRules{Page: func(string) bool { return true }, File: func(string) bool { return true }}

// UnlistedSpaces names the folders at the top that could be a made
// space's and are none of the table's stores: no link, file, main or
// users' folder; an error where the top can't be listed.
func TestUnlistedSpaces(t *testing.T) {
	st := unlistedStore(t)
	if got, err := st.UnlistedSpaces(); err != nil || !slices.Equal(got, []string{"lone"}) {
		t.Errorf("UnlistedSpaces = %q, %v", got, err)
	}
	modetest.Unreadable(t, st.Cfg.Data)
	if got, err := st.UnlistedSpaces(); err == nil {
		t.Errorf("the top can't be listed: %q", got)
	}
}

// UnlistedFiles reads a folder the table lacks, by its own rels, and
// leaves nothing of it in the process; a listed store, a link at the
// folder or on its way and a file are refused, never "not there", which
// alone means that no folder is there.
func TestUnlistedFiles(t *testing.T) {
	st := unlistedStore(t)
	for _, key := range []storage.StoreKey{"lone", "~/ghost/shed"} {
		files, err := st.UnlistedFiles(key, unlistedRules)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		f, err := files.Open(t.Context(), "_tasks/lists.json")
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if text, err := io.ReadAll(f); err != nil || string(text) != string(key) {
			t.Errorf("%s: read %q, %v", key, text, err)
		}
		_ = f.Close()
		st.repos.Lock()
		if st.repos.by[key] != nil {
			t.Errorf("%s: a repository kept for it", key)
		}
		st.repos.Unlock()
	}
	if _, err := st.UnlistedFiles("nowhere", unlistedRules); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("no folder: %v", err)
	}
	storeWayLinked(t, st, "~/ghost")
	for _, key := range []storage.StoreKey{"dev", "main", "linked", "stray", "~/ghost/shed", "Loud", ""} {
		_, err := st.UnlistedFiles(key, unlistedRules)
		storeWayRefused(t, string(key), err)
	}
}

// PrivateHolders names every user with a private space's folder, listed
// or not, by the space's name; none for a link, a file or the personal
// space; an error where a user's folder, or that of them all, can't be
// listed.
func TestPrivateHolders(t *testing.T) {
	st := unlistedStore(t)
	ghost := filepath.Join(st.Cfg.Data, "~", "ghost")
	if err := errors.Join(os.Symlink("shed", filepath.Join(ghost, "attic")), os.WriteFile(filepath.Join(ghost, "barn"), nil, 0o600),
		os.Mkdir(filepath.Join(ghost, "home"), 0o755)); err != nil {
		t.Fatal(err)
	}
	if got, err := st.PrivateHolders(); err != nil || len(got) != 1 || !slices.Equal(got["shed"], []string{"ghost"}) {
		t.Errorf("the holders: %q, %v", got, err)
	}
	for _, dir := range []string{ghost, filepath.Dir(ghost)} {
		modetest.Unreadable(t, dir)
		if got, err := st.PrivateHolders(); err == nil {
			t.Errorf("%s can't be listed: %q", dir, got)
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	storeWayLinked(t, st, "~/ghost")
	if got, err := st.PrivateHolders(); err != nil || len(got) != 0 {
		t.Errorf("behind a link: %q, %v", got, err)
	}
}
