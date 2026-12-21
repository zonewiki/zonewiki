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
