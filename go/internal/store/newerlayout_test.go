package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newerLayoutFolder: st pointed at a new folder holding the entries made
// (a name ending in / a folder, in -> a symlink to nowhere, else a file).
func newerLayoutFolder(t *testing.T, st *Store, entries ...string) {
	t.Helper()
	dir := t.TempDir()
	for _, e := range entries {
		p := filepath.Join(dir, strings.TrimSuffix(strings.TrimSuffix(e, "->"), "/"))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		var err error
		switch {
		case strings.HasSuffix(e, "/"):
			err = os.Mkdir(p, 0o777)
		case strings.HasSuffix(e, "->"):
			err = os.Symlink(filepath.Join(dir, "nowhere"), p)
		default:
			err = os.WriteFile(p, []byte("4\n"), 0o666)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	c := *st.Cfg
	c.Data = dir
	st.Cfg = &c
}

// A folder in a newer Zonewiki's layout is refused by the check every
// door asks first (OtherStoreError), in the newer format's words: its
// format file in .zone (a file, a symlink), or a repository in main/
// with neither a format file nor a repository at the root, or a newer
// Zonewiki's format stage (.zone/format-stage), whatever else. A folder
// .zone/format, this Zonewiki's own format stage, and its wikis are not.
func TestANewerLayoutIsRefusedAtEveryDoor(t *testing.T) {
	t.Parallel()
	st := testStore(t, nil)
	for name, entries := range map[string][]string{
		"a format file in .zone":            {".zone/format", ".zone/secret_key"},
		"a symlink .zone/format":            {".zone/format->"},
		"a repository per space, no format": {"main/.git/", "dev/.git/", ".zone/secret_key"},
		"a .git file in main, no format":    {"main/.git"},
		"a newer Zonewiki's stage":          {".zone/format-stage/"},
		"a newer stage beside a journal":    {".zone/format-stage/", ".zone/format.json", "main/.git/"},
	} {
		newerLayoutFolder(t, st, entries...)
		if err := st.OtherStoreError(); err == nil || !strings.Contains(err.Error(), "which a newer Zonewiki wrote") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, entries := range map[string][]string{
		"an empty folder":                   nil,
		"this Zonewiki's stage":             {".zone/format/", ".zone/format.json"},
		"a stage whose journal is gone":     {".zone/format/"},
		"a wiki with a page folder main":    {"main/.git/", ".git/", FormatFileName},
		"format 4 in its format file":       {"main/.git/", FormatFileName},
		"a page folder main, no repository": {"main/index.md", ".zone/secret_key"},
		"a switch cut off, its format lost": {"main/.git/", ".zone/format.json"},
		"a file named main":                 {"main"},
	} {
		newerLayoutFolder(t, st, entries...)
		if err := st.OtherStoreError(); err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
}

// A newer Zonewiki's folder cut off in its own switch (its format file in
// .zone, its journal, of the same name and steps, past the stage) is
// worded as the newer layout by FormatCutOffIn, which the start, the
// settings commands and export and import ask: never "run zonewiki
// format --unserved again", which then refuses.
func TestAFormatCutOffInANewerLayoutIsWordedNewer(t *testing.T) {
	t.Parallel()
	st := testStore(t, nil)
	for _, step := range []string{FormatJournalSwitch, FormatJournalDone} {
		newerLayoutFolder(t, st, ".zone/format", "main/.git/")
		journal := filepath.Join(st.Cfg.Data, ".zone", FormatJournalName)
		if err := os.WriteFile(journal, []byte(`{"step":"`+step+`"}`), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := FormatCutOffIn(st.Cfg.Data); err == nil || !strings.Contains(err.Error(), "which a newer Zonewiki wrote") || strings.Contains(err.Error(), "--unserved") {
			t.Errorf("journal %s: %v", step, err)
		}
	}
}
