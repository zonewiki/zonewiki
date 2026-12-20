package reformat

import (
	"os"
	"path/filepath"
	"testing"
)

// Status reads the root .zone-format and the journal's step: none where
// there is no journal, 0 where there is no format file; an error for a
// format file or a journal that can't be read, or a step it doesn't know.
func TestReformatStatus(t *testing.T) {
	for _, c := range []struct {
		name, format, journal string
		want                  Progress
		fails                 bool
	}{
		{"nothing", "", "", Progress{0, JournalNone}, false},
		{"format 3", "3\n", "", Progress{3, JournalNone}, false},
		{"stage", "3\n", `{"step":"stage","at":1}`, Progress{3, JournalStage}, false},
		{"switch", "4\n", `{"step":"switch"}`, Progress{4, JournalSwitch}, false},
		{"done", "4\n", `{"step":"done"}`, Progress{4, JournalDone}, false},
		{"format not a number", "four\n", "", Progress{}, true},
		{"journal not JSON", "3\n", `{`, Progress{}, true},
		{"unknown step", "3\n", `{"step":"halfway"}`, Progress{}, true},
		{"no step", "3\n", `{}`, Progress{}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, ".zone"), 0o777); err != nil {
				t.Fatal(err)
			}
			if c.format != "" {
				if err := os.WriteFile(filepath.Join(dir, ".zone-format"), []byte(c.format), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			if c.journal != "" {
				if err := os.WriteFile(filepath.Join(dir, ".zone", JournalName), []byte(c.journal), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			got, err := Status(dir)
			if (err != nil) != c.fails || got != c.want {
				t.Errorf("Status = %+v, %v; want %+v, fails %v", got, err, c.want, c.fails)
			}
		})
	}
}

// A journal that is there but can't be read (a folder in its place) is
// an error, never "no journal".
func TestReformatStatusJournalUnreadable(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".zone", JournalName), 0o777); err != nil {
		t.Fatal(err)
	}
	if p, err := Status(dir); err == nil {
		t.Errorf("Status = %+v, no error", p)
	}
}

// StateKept carries over every entry of the old .zone but the stage's
// own, the journal, archive/, index/ and the lock files at its top.
func TestReformatStateKept(t *testing.T) {
	for _, c := range []struct {
		name string
		dir  bool
		want bool
	}{
		{"config", false, true},
		{"spaces", true, true},
		{"spaces/dev.json", false, true},
		{"watch/alice.json", false, true},
		{"aside/x.lock", false, true},
		{StageDirName, true, false},
		{StageDirName + "/new/main/a.md", false, false},
		{"archive", true, false},
		{"index/pages.db", false, false},
		{JournalName, false, false},
		{"format.lock", false, false},
		{"config.lock", false, false},
	} {
		if got := StateKept(c.name, c.dir); got != c.want {
			t.Errorf("StateKept(%q, %v) = %v", c.name, c.dir, got)
		}
	}
}
