package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/adopt"
	"zonewiki/internal/store"
)

// adoptSwitchListRun: an adopt of dev at its switch in a new wiki
// folder, for switchList alone, its stderr in errs.
func adoptSwitchListRun(t *testing.T) (r *adoptRun, errs *bytes.Buffer) {
	t.Helper()
	data := t.TempDir()
	if err := os.MkdirAll(store.StateDirIn(data), 0o700); err != nil {
		t.Fatal(err)
	}
	errs = &bytes.Buffer{}
	r = &adoptRun{data: data, stderr: errs, journal: adopt.Journal{
		Key: "dev", Folder: "dev", N: 1, Step: adopt.JournalSwitch, At: 1766300000, Branch: "main",
		Head: strings.Repeat("1", 40), Adopted: strings.Repeat("2", 40), Archive: adopt.ArchivePath("dev", 1766300000),
	}}
	return r, errs
}

// adoptSwitchListed: whether .zone/repos names dev.
func adoptSwitchListed(t *testing.T, r *adoptRun) bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(store.StateDirIn(r.data), store.ReposListName))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Contains(string(b), "dev")
}

// switchList stops where a step of A13 fails, said with the step, and
// goes no further (review 1 L6): a journal that can't be written lists
// nothing, a list that can't be read writes no file, a file that can't
// be written is said after the key is listed; a file left is said with
// why.
func TestAdoptSwitchListStops(t *testing.T) {
	written := func() (string, error) { return "", nil }
	t.Run("journal", func(t *testing.T) {
		r, _ := adoptSwitchListRun(t)
		if err := os.MkdirAll(filepath.Join(adopt.JournalPath(r.data), "x"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := r.switchList(written); err == nil || !strings.Contains(err.Error(), "at list") || r.journal.Listed || adoptSwitchListed(t, r) {
			t.Errorf("%v, listed %v", err, r.journal.Listed)
		}
	})
	t.Run("list", func(t *testing.T) {
		r, _ := adoptSwitchListRun(t)
		if err := os.WriteFile(filepath.Join(store.StateDirIn(r.data), store.ReposListName), []byte("dev\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		asked := false
		err := r.switchList(func() (string, error) { asked = true; return "", nil })
		if err == nil || !strings.Contains(err.Error(), "at list") || !r.journal.Listed || asked {
			t.Errorf("%v, listed %v, file asked %v", err, r.journal.Listed, asked)
		}
	})
	t.Run("file", func(t *testing.T) {
		r, _ := adoptSwitchListRun(t)
		err := r.switchList(func() (string, error) { return "", errors.New("no room") })
		if err == nil || !strings.Contains(err.Error(), "the space's file: no room") || !adoptSwitchListed(t, r) {
			t.Errorf("%v", err)
		}
	})
	t.Run("left", func(t *testing.T) {
		r, errs := adoptSwitchListRun(t)
		if err := r.switchList(func() (string, error) { return "it can't be read (x)", nil }); err != nil || !strings.Contains(errs.String(), "left as it is, it can't be read (x)") {
			t.Errorf("%v %q", err, errs)
		}
	})
}
