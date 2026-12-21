package adopt

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"zonewiki/internal/store"
)

// journalOfSwitch: a journal as A10 writes it.
func journalOfSwitch() Journal {
	return Journal{
		Key: "~/alice/journal", Folder: "~/alice/journal", N: 2, Step: JournalSwitch, At: 1766300000,
		Branch: "main", Head: "1111111111111111111111111111111111111111", Adopted: "2222222222222222222222222222222222222222",
		Entries: []string{"+alice"}, Title: "Journal", Archive: ".zone/archive/adopted/~-alice-journal-1766300000",
	}
}

// journalFile: text written as the journal of a new wiki folder.
func journalFile(t *testing.T, text string) string {
	t.Helper()
	data := t.TempDir()
	compareFiles(t, data, map[string]string{filepath.ToSlash(filepath.Join(filepath.Base(store.StateDirIn(data)), JournalName)): text})
	return data
}

func TestAdoptJournalRoundTrip(t *testing.T) {
	data := t.TempDir()
	if _, found, err := ReadJournal(data); found || err != nil {
		t.Fatalf("ReadJournal of a wiki without one: found %v, %v; want none", found, err)
	}
	if err := os.MkdirAll(store.StateDirIn(data), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, j := range []Journal{journalOfSwitch(), {Key: "dev", Folder: "dev", N: 1, Step: JournalStage, At: 1766300000, Branch: "main"}} {
		if err := WriteJournal(data, j); err != nil {
			t.Fatalf("WriteJournal: %v", err)
		}
		got, found, err := ReadJournal(data)
		j.Version = journalVersion
		if err != nil || !found || !reflect.DeepEqual(got, j) {
			t.Errorf("ReadJournal = %+v, %v, %v; want %+v", got, found, err, j)
		}
	}
	if info, err := os.Stat(JournalPath(data)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("journal's mode: %v, %v; want 0600", info, err)
	}
}

func TestAdoptJournalDamagedIsError(t *testing.T) {
	whole := `{"key":"dev","folder":"dev","n":1,"step":"stage","at":1766300000,"version":1}`
	cases := []struct{ name, text string }{
		{"empty", ""},
		{"cut off", whole[:len(whole)/2]},
		{"not JSON", "step: stage\n"},
		{"two journals", whole + whole},
		{"a field it doesn't know", strings.Replace(whole, `"n":1`, `"n":1,"more":true`, 1)},
		{"another version", strings.Replace(whole, `"version":1`, `"version":2`, 1)},
		{"no version", strings.Replace(whole, `,"version":1`, ``, 1)},
		{"a step it doesn't know", strings.Replace(whole, `"stage"`, `"done"`, 1)},
		{"no key", strings.Replace(whole, `"key":"dev"`, `"key":""`, 1)},
		{"a switch without its archive", strings.Replace(whole, `"stage"`, `"switch"`, 1)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, found, err := ReadJournal(journalFile(t, c.text)); err == nil {
				t.Errorf("ReadJournal of %q: found %v, no error", c.text, found)
			}
		})
	}
	t.Run("the whole one reads", func(t *testing.T) {
		if _, found, err := ReadJournal(journalFile(t, whole)); !found || err != nil {
			t.Errorf("ReadJournal of %q: found %v, %v", whole, found, err)
		}
	})
	t.Run("a folder in its place", func(t *testing.T) {
		data := t.TempDir()
		if err := os.MkdirAll(JournalPath(data), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, found, err := ReadJournal(data); err == nil {
			t.Errorf("ReadJournal of a folder: found %v, no error", found)
		}
	})
	t.Run("not written incomplete", func(t *testing.T) {
		data := t.TempDir()
		j := journalOfSwitch()
		j.Archive = ""
		if err := WriteJournal(data, j); err == nil {
			t.Error("WriteJournal of a switch without its archive: no error")
		}
		if _, err := os.Stat(JournalPath(data)); !os.IsNotExist(err) {
			t.Errorf("a refused journal was written: %v", err)
		}
	})
}
