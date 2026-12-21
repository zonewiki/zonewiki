package adopt

import (
	"encoding/json"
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
	whole := `{"key":"dev","folder":"dev","n":1,"step":"stage","at":1766300000,"branch":"main","version":1}`
	cases := []struct{ name, text string }{
		{"empty", ""},
		{"cut off", whole[:len(whole)/2]},
		{"not JSON", "step: stage\n"},
		{"two journals", whole + whole},
		{"a brace after it", whole + "}"},
		{"a bracket after it", whole + "]"},
		{"no branch", strings.Replace(whole, `"branch":"main"`, `"branch":""`, 1)},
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
	t.Run("a dangling link in its place", func(t *testing.T) {
		data := journalFile(t, whole)
		if err := os.Remove(JournalPath(data)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("gone.json", JournalPath(data)); err != nil {
			t.Fatal(err)
		}
		if _, found, err := ReadJournal(data); err == nil {
			t.Errorf("ReadJournal of a dangling link: found %v, no error", found)
		}
	})
	t.Run("a link to a whole journal in its place", func(t *testing.T) {
		data := journalFile(t, whole)
		if err := os.Rename(JournalPath(data), JournalPath(data)+".real"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(JournalName+".real", JournalPath(data)); err != nil {
			t.Fatal(err)
		}
		if _, found, err := ReadJournal(data); err == nil {
			t.Errorf("ReadJournal of a link: found %v, no error", found)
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

// ArchivePath: one entry of the archive's folder, the key's slashes as
// dashes, the journal's date after it; the one archive a switch's
// journal takes (TestAdoptJournalFieldsChecked).
func TestAdoptArchivePath(t *testing.T) {
	for key, want := range map[string]string{
		"dev":             ".zone/archive/adopted/dev-1766300000",
		"~/alice/journal": ".zone/archive/adopted/~-alice-journal-1766300000",
		"~/alice/home":    ".zone/archive/adopted/~-alice-home-1766300000",
	} {
		if got := ArchivePath(key, 1766300000); got != want {
			t.Errorf("ArchivePath(%q): %q, want %q", key, got, want)
		}
	}
	if j := journalOfSwitch(); j.Archive != ArchivePath(j.Key, j.At) {
		t.Errorf("the test's journal's archive %q isn't its ArchivePath", j.Archive)
	}
}

func TestAdoptJournalFieldsChecked(t *testing.T) {
	cases := []struct {
		name string
		mend func(j *Journal)
	}{
		{"an archive outside adopted/", func(j *Journal) { j.Archive = ".zone/archive/x" }},
		{"an archive climbing out", func(j *Journal) { j.Archive = ".zone/archive/adopted/../../../x" }},
		{"an archive by an absolute path", func(j *Journal) { j.Archive = "/tmp/x" }},
		{"an archive with a folder below", func(j *Journal) { j.Archive = ".zone/archive/adopted/a/b" }},
		{"an archive of another adopt", func(j *Journal) { j.Archive = ".zone/archive/adopted/~-alice-journal-1" }},
		{"an archive of another key", func(j *Journal) { j.Archive = ".zone/archive/adopted/dev-1766300000" }},
		{"an archive in a stage", func(j *Journal) { j.Step = JournalStage }},
		{"listed in a stage", func(j *Journal) { j.Step, j.Archive, j.Listed = JournalStage, "", true }},
		{"a key that is no store's", func(j *Journal) { j.Key = "../dev" }},
		{"a key of the spaces' folder", func(j *Journal) { j.Key = "spaces" }},
		{"a folder that is no store's", func(j *Journal) { j.Folder = "~/alice/../journal" }},
		{"a folder other than the key", func(j *Journal) { j.Folder = "dev" }},
		{"a head that is no sha", func(j *Journal) { j.Head = "main" }},
		{"a commit that is no sha", func(j *Journal) { j.Adopted = strings.Repeat("A", 40) }},
		{"a branch git refuses", func(j *Journal) { j.Branch = "ma in" }},
		{"a branch climbing out", func(j *Journal) { j.Branch = "../config" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			j := journalOfSwitch()
			j.Version = journalVersion
			c.mend(&j)
			b, err := json.Marshal(j)
			if err != nil {
				t.Fatal(err)
			}
			if _, found, err := ReadJournal(journalFile(t, string(b))); err == nil {
				t.Errorf("ReadJournal of %s: found %v, no error", b, found)
			}
			if err := WriteJournal(t.TempDir(), j); err == nil {
				t.Errorf("WriteJournal of %+v: no error", j)
			}
		})
	}
}
