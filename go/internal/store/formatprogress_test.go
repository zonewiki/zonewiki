package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ReadFormatProgress reads the root .zone-format and the journal's step: none where
// there is no journal, 0 where there is no format file; an error for a
// format file or a journal that can't be read, or a step it doesn't know.
func TestFormatProgress(t *testing.T) {
	for _, c := range []struct {
		name, format, journal string
		want                  FormatProgress
		fails                 bool
	}{
		{"nothing", "", "", FormatProgress{0, FormatJournalNone}, false},
		{"format 3", "3\n", "", FormatProgress{3, FormatJournalNone}, false},
		{"stage", "3\n", `{"step":"stage","at":1}`, FormatProgress{3, FormatJournalStage}, false},
		{"switch", "4\n", `{"step":"switch"}`, FormatProgress{4, FormatJournalSwitch}, false},
		{"done", "4\n", `{"step":"done"}`, FormatProgress{4, FormatJournalDone}, false},
		{"format not a number", "four\n", "", FormatProgress{}, true},
		{"journal not JSON", "3\n", `{`, FormatProgress{}, true},
		{"unknown step", "3\n", `{"step":"halfway"}`, FormatProgress{}, true},
		{"no step", "3\n", `{}`, FormatProgress{}, true},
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
				if err := os.WriteFile(filepath.Join(dir, ".zone", FormatJournalName), []byte(c.journal), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			got, err := ReadFormatProgress(dir)
			if (err != nil) != c.fails || got != c.want {
				t.Errorf("ReadFormatProgress = %+v, %v; want %+v, fails %v", got, err, c.want, c.fails)
			}
		})
	}
}

// A journal that is there but can't be read (a folder in its place) is
// an error, never "no journal".
func TestFormatProgressJournalUnreadable(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".zone", FormatJournalName), 0o777); err != nil {
		t.Fatal(err)
	}
	if p, err := ReadFormatProgress(dir); err == nil {
		t.Errorf("ReadFormatProgress = %+v, no error", p)
	}
}

// formatArchiveLeft: for a wiki below format 4, nil where no archive of a
// switch is there; an error saying to write 4 where it is (the tombstone
// lost), and one where it can't be looked for (.zone/archive a file),
// never "no archive". Where it is there, the words tell a formatted wiki
// by its spaces' repositories and send any other to one backup of the
// whole wiki: never to move the archive away, which lets a start make a
// repository at the root over the spaces' own (6c3b review 5, R1).
func TestFormatArchiveLeft(t *testing.T) {
	for _, c := range []struct {
		name, file, want string
	}{
		{"none", "", ""},
		{"there", "archive/format-3/git/HEAD", "write 4 into " + FormatFileName},
		{"there, not formatted", "archive/format-3/git/HEAD", "restore the whole wiki"},
		{"can't be looked for", "archive", "can't be looked for"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, ".zone", filepath.FromSlash(c.file))
			if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
				t.Fatal(err)
			}
			if c.file != "" {
				if err := os.WriteFile(p, []byte("x"), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			err := formatArchiveLeft(dir, 3)
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("formatArchiveLeft = %v, want %q", err, c.want)
			}
			if err != nil && strings.Contains(err.Error(), "move the archive") {
				t.Errorf("formatArchiveLeft = %v, which says to move the archive away", err)
			}
		})
	}
}

// FormatCutOffIn, in store's own tests: every state a start refuses
// (a journal past the stage whatever the format, the tombstone beside a
// journal, format 4 with the stage left and no journal, a format below 4
// beside the archive, a progress that can't be read) refused in its
// words, and the states a start goes ahead in (format 4 done, format 3
// staging, no format yet) nil.
func TestFormatCutOffIn(t *testing.T) {
	for _, c := range []struct {
		name, format, journal string
		stage, archive        bool
		want                  string // "" where nothing is refused
	}{
		{"format 4, done", "4\n", "", false, false, ""},
		{"format 3, staging", "3\n", "stage", true, false, ""},
		{"no format", "", "", false, false, ""},
		{"journal says switch", "3\n", "switch", false, false, "cut off in its switch (format 3, its journal says switch)"},
		{"journal says done", "4\n", "done", false, false, "its journal says done"},
		{"tombstone beside a stage journal", "4\n", "stage", true, false, "its journal says stage"},
		{"stage left, journal lost", "4\n", "", true, false, "without it the switch can't be finished"},
		{"archive below format 4", "3\n", "", false, true, "write 4 into " + FormatFileName},
		{"journal unreadable", "4\n", "{", false, false, "how far a format of the wiki got can't be read"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			zone := filepath.Join(dir, ".zone")
			for _, d := range []struct {
				on   bool
				path string
			}{{true, zone}, {c.stage, filepath.Join(zone, FormatStageDirName)}, {c.archive, filepath.Join(zone, filepath.FromSlash(FormatArchiveDirName))}} {
				if d.on {
					if err := os.MkdirAll(d.path, 0o700); err != nil {
						t.Fatal(err)
					}
				}
			}
			if c.format != "" {
				if err := os.WriteFile(filepath.Join(dir, FormatFileName), []byte(c.format), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if c.journal != "" {
				body := c.journal
				if body != "{" {
					body = `{"step":"` + body + `"}`
				}
				if err := os.WriteFile(filepath.Join(zone, FormatJournalName), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := FormatCutOffIn(dir)
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("FormatCutOffIn = %v, want %q", err, c.want)
			}
		})
	}
}
