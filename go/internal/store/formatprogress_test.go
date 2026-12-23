package store

import (
	"errors"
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
				if err := os.WriteFile(formatSaidPath(dir, c.format), []byte(c.format), 0o666); err != nil {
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
		{"there", "archive/before-format-4/git/HEAD", "write 4 into " + FormatFileName},
		{"there, not formatted", "archive/before-format-4/git/HEAD", "restore the whole wiki"},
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
				if err := os.WriteFile(formatSaidPath(dir, c.format), []byte(c.format), 0o600); err != nil {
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

// FormatRefusalIn: a format cut off in its switch first (FormatCutOffIn's
// words, which no longer name --unserved), then the number: only format
// 4 and a folder with neither format file nor session key pass; format
// 3 names zonewiki format; 1, 2 and a wiki served before the file are said
// to run on with Zonewiki 0.8, with no way into this release; a newer
// format and a file that can't be read refuse.
func TestFormatRefusalIn(t *testing.T) {
	for _, c := range []struct {
		name, format, journal string
		key                   bool
		want                  string // "" where nothing is refused
	}{
		{"format 4", "4\n", "", false, ""},
		{"new wiki", "", "", false, ""},
		{"format 3", "3\n", "", false, "files are in format 3; this Zonewiki keeps each space in a repository of its own (format 4). Stop the Zonewiki that serves it, if one does, take a snapshot of its folder, then run zonewiki format"},
		{"format 3 staging", "3\n", "stage", false, "in format 3; this Zonewiki keeps"},
		{"format 2", "2\n", "", true, "files are in format 2 (" + OldFormatFileName + "), from Zonewiki 0.8 or older: " + runsOn08},
		{"format 1", "1\n", "", false, "files are in format 1 (" + OldFormatFileName + "), from Zonewiki 0.8 or older: " + runsOn08},
		{"served before the file", "", "", true, "has no format file, as one of Zonewiki 0.8 or older from before " + OldFormatFileName + ": " + runsOn08},
		{"imported before the file", "", "imported", false, "has no format file, as one of Zonewiki 0.8 or older from before " + OldFormatFileName + ": " + runsOn08},
		{"newer", "5\n", "", false, "format 5 (" + FormatFileName + "), which a newer Zonewiki wrote"},
		{"newer cut off", "5\n", "switch", false, "format 5 (" + FormatFileName + "), which a newer Zonewiki wrote"},
		{"format file unreadable", "four\n", "", false, "how far a format of the wiki got can't be read"},
		{"cut off", "4\n", "switch", false, "cut off in its switch (format 4, its journal says switch): run zonewiki format again to finish it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := formatRefusalWiki(t, c.format, c.journal, c.key)
			err := FormatRefusalIn(dir)
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("FormatRefusalIn = %v, want %q", err, c.want)
			}
			if err != nil && strings.Contains(err.Error(), "--unserved") {
				t.Errorf("FormatRefusalIn names --unserved: %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "Zonewiki 0.9") {
				t.Errorf("FormatRefusalIn sends the wiki to a Zonewiki 0.9, which this release is: %v", err)
			}
		})
	}
}

// formatSaidPath: the file in which the wiki in dir whose format file is
// format says it: the root's for 0 to 3, .zone/format for anything else.
func formatSaidPath(dir, format string) string {
	if format != "" && format < "4" {
		return oldFormatPathIn(dir)
	}
	return FormatPathIn(dir)
}

// formatRefusalWiki: a wiki's folder for FormatRefusalIn's tests: .zone,
// the format file saying format ("" none; below 4 an older wiki's root
// file, OldFormatFileName), the journal at step journal
// ("" none; ImportedName: an import's file instead), and a session key
// where key.
func formatRefusalWiki(t *testing.T, format, journal string, key bool) string {
	t.Helper()
	dir := t.TempDir()
	zone := filepath.Join(dir, ".zone")
	files := map[string]string{}
	if format != "" {
		files[formatSaidPath(dir, format)] = format
	}
	switch journal {
	case "":
	case ImportedName: // not a journal: the file an import leaves
		files[filepath.Join(zone, ImportedName)] = ""
	default:
		files[filepath.Join(zone, FormatJournalName)] = `{"step":"` + journal + `"}`
	}
	if key {
		files[filepath.Join(zone, "secret_key")] = strings.Repeat("k", 64)
	}
	if err := os.Mkdir(zone, 0o700); err != nil {
		t.Fatal(err)
	}
	for path, body := range files {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// filesWithoutFormat: a session key or an import's file that can't be
// looked for is an error, never read as no wiki before the file.
func TestFilesWithoutFormatUnreadable(t *testing.T) {
	dir := formatRefusalWiki(t, "", "", false)
	zone := filepath.Join(dir, ".zone")
	if err := os.Chmod(zone, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(zone, 0o700) })
	if _, err := os.Lstat(filepath.Join(zone, "secret_key")); !os.IsPermission(err) {
		t.Skip("a folder without permissions can still be looked into (root)")
	}
	if old, names, err := filesWithoutFormat(dir); err == nil || old || names != nil || !strings.Contains(err.Error(), "can't be looked for, to see whether the wiki is from before "+OldFormatFileName) {
		t.Errorf("filesWithoutFormat = %v, %v, %v; want an error", old, names, err)
	}
}

// One check of the format for the start and the commands: on each row of
// design-6e's S3, a command's store (FormatRefusal set, as the commands
// set it) refuses when it takes the folder and again under the settings
// lock with exactly the words of FormatRefusalIn, which the start asks;
// where that passes (format 4, a new wiki), neither refuses.
func TestFormatCutOffOneCheck(t *testing.T) {
	for _, c := range []struct {
		name, format, journal string
		key                   bool
	}{
		{"format 4", "4\n", "", false},
		{"new wiki", "", "", false},
		{"format 3", "3\n", "", false},
		{"format 2", "2\n", "", false},
		{"served before the file", "", "", true},
		{"imported before the file", "", ImportedName, false},
		{"newer", "5\n", "", false},
		{"cut off", "4\n", "done", false},
		{"format file unreadable", "four\n", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := formatRefusalWiki(t, c.format, c.journal, c.key)
			want := FormatRefusalIn(dir)
			// Never started: the subject is the folder before its start.
			st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { settleStore(st) })
			st.FormatRefusal = FormatRefusalIn
			cfg := *st.Cfg
			cfg.Data = dir
			if err := st.TakeFolder(&cfg); !formatRefusalSame(err, want) {
				t.Errorf("TakeFolder = %v, want %v", err, want)
			}
			h, err := st.LockSettings()
			if err == nil {
				h.Unlock()
			}
			if !formatRefusalSame(err, want) {
				t.Errorf("LockSettings = %v, want %v", err, want)
			}
		})
	}
}

// formatRefusalSame: both nil, or both errors saying the same.
func formatRefusalSame(a, b error) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Error() == b.Error()
}

// A wiki from before .zone-format that has neither a session key nor an
// import's file (a 0.8 wiki cloned from its repository: .zone is out of
// git) is no new wiki: FormatRefusalIn refuses it, as NewWikiError's
// listing does at a start, and says it runs on with Zonewiki 0.8; so do the commands'
// TakeFolder and settings lock. Only .zone and an empty .git pass.
func TestFormatRefusalInClonedBeforeFormatFile(t *testing.T) {
	dir := formatRefusalWiki(t, "", "", false)
	for _, rel := range []string{".git/HEAD", "home.md", "spaces/dev/b.md"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := "if it is a wiki of an older Zonewiki, from before .zone-format: " + runsOn08
	err := FormatRefusalIn(dir)
	if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "home.md, spaces/") {
		t.Fatalf("FormatRefusalIn = %v, want %q", err, want)
	}
	// Never started: the subject is the folder before its start.
	st, newErr := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if newErr != nil {
		t.Fatal(newErr)
	}
	t.Cleanup(func() { settleStore(st) })
	st.FormatRefusal = FormatRefusalIn
	cfg := *st.Cfg
	cfg.Data = dir
	if got := st.TakeFolder(&cfg); !formatRefusalSame(got, err) {
		t.Errorf("TakeFolder = %v, want %v", got, err)
	}
	if got := st.NewWikiError(); !formatRefusalSame(got, err) {
		t.Errorf("NewWikiError = %v, want the same words %v", got, err)
	}
	for _, rel := range []string{"home.md", "spaces"} {
		if err := os.RemoveAll(filepath.Join(dir, rel)); err != nil {
			t.Fatal(err)
		}
	}
	if err := FormatRefusalIn(dir); err != nil {
		t.Errorf("FormatRefusalIn on .zone and .git alone = %v, want nil", err)
	}
}

// The format file's two places: .zone/format (FormatPathIn), and the root
// .zone-format of a wiki in format 3 or older (OldFormatFileName), read
// where the new one isn't there. A root file that says 4 or more alone
// (the guard of a wiki that lost its format file) and two files that
// disagree are refused, never read as one of them; beside a format's
// journal the format file decides, and the guard alone says that the
// switch began.
func TestReadFormatInPlaces(t *testing.T) {
	for _, c := range []struct {
		name, now, old, journal string
		want                    int
		refused                 string
		journal09               string // an earlier build's own journal, .zone/format.json
	}{
		{"none", "", "", "", 0, "", ""},
		{"format 4", "4\n", "", "", 4, "", ""},
		{"an old wiki's root file", "", "3\n", "", 3, "", ""},
		{"a root file of format 4", "", "4\n", "", 0, "Restore .zone from a backup, or write 4 into .zone/format", ""},
		{"a root file newer still", "", "5\n", "", 0, "format 5 (.zone-format), which a newer Zonewiki wrote", ""},
		{"the guard alone, the switch begun", "", "4\n", `{"step":"stage"}`, 4, "", ""},
		{"the guard alone, the format file lost in the switch", "", "4\n", `{"step":"switch"}`, 4, "", ""},
		{"both, the guard's 4 beside a journal", "4 unnamed\n", "4\n", `{"step":"stage"}`, 4, "", ""},
		{"both, disagreeing", "4\n", "3\n", "", 0, "put a plain file saying 4 in the place of", ""},
		{"both, the guard right", "3\n", "4\n", "", 0, "restore .zone from a backup, or write 4 into .zone/format", ""},
		{"both, an old wiki's right", "2\n", "3\n", "", 0, "move .zone/format out of the wiki's folder", ""},
		{"both, the root's newer", "4\n", "5\n", "", 0, "format 5 (.zone-format), which a newer Zonewiki wrote", ""},
		{"both, the same", "4\n", "4\n", "", 4, "", ""},
		{"both, mid-switch", "4\n", "3\n", `{"step":"switch"}`, 4, "", ""},
		{"the root file unreadable", "", "three\n", "", 0, "not a number. It says which format the wiki's files are in: take it back from a backup", ""},
		{"the root file empty", "", "\n", "", 0, "not a number. It says which format the wiki's files are in: take it back from a backup", ""},
		{"the format file unreadable", "three\n", "", "", 0, "not a number. It says which format the wiki's files are in: take it back from a backup", ""},
		{"both, an old wiki's the same", "2\n", "2\n", "", 2, "", ""},
		{"an earlier build's stage left there", "stage", "3\n", "", 0, "finish or abort it with that build", ""},
		{"an earlier build's journal left there", "", "3\n", "", 0, "finish or abort it with that build", `{"step":"stage"}`},
		{"an earlier build's journal beside format 4", "4\n", "", "", 0, "finish or abort it with that build", `{"step":"switch"}`},
		{"an earlier build's journal mid-switch", "4\n", "3\n", `{"step":"switch"}`, 0, "finish or abort it with that build", `{"step":"switch"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(StateDirIn(dir), 0o700); err != nil {
				t.Fatal(err)
			}
			for path, body := range map[string]string{FormatPathIn(dir): c.now, filepath.Join(dir, OldFormatFileName): c.old,
				filepath.Join(StateDirIn(dir), FormatJournalName): c.journal, filepath.Join(dir, ".zone", "format.json"): c.journal09} {
				if body == "" {
					continue
				}
				if body == "stage" { // an earlier build's stage folder, where the format file is now
					if err := os.MkdirAll(filepath.Join(path, "new"), 0o700); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			p, err := ReadFormatProgress(dir)
			got := p.Format
			if c.journal == "" {
				got, err = ReadFormatIn(dir)
			}
			if c.refused != "" {
				if err == nil || !strings.Contains(err.Error(), c.refused) {
					t.Errorf("read = %d, %v; want refused with %q", got, err, c.refused)
				}
				if rerr := FormatRefusalIn(dir); rerr == nil {
					t.Errorf("FormatRefusalIn = nil, want refused")
				}
				return
			}
			if err != nil || got != c.want {
				t.Errorf("read = %d, %v; want %d", got, err, c.want)
			}
		})
	}
}

// A format file above the one this release serves is a newer Zonewiki's
// whatever the root file says or is, and is refused in those words by the
// start's and the commands' check, the folder's taking and --status; the
// words of two files that differ never tell to remove one.
func TestANewerFormatIsSaidWhateverTheRootFileSays(t *testing.T) {
	for _, root := range []string{"", "3\n", "4\n", "98\n", "99\n", "three\n", "link"} {
		dir := formatRefusalWiki(t, "99\n", "", false)
		old := filepath.Join(dir, OldFormatFileName)
		var err error
		switch root {
		case "":
		case "link":
			err = os.Symlink("nowhere", old)
		default:
			err = os.WriteFile(old, []byte(root), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		// Never started: the subject is the folder before its start.
		st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { settleStore(st) })
		cfg := *st.Cfg
		cfg.Data = dir
		for who, err := range map[string]error{"FormatRefusalIn": FormatRefusalIn(dir), "TakeFolder": st.TakeFolder(&cfg), "FormatCutOffIn": FormatCutOffIn(dir)} {
			if err == nil || !strings.HasPrefix(err.Error(), "the wiki's files are in format 99 ("+FormatFileName+"), which a newer Zonewiki wrote") {
				t.Errorf("the root file %q, %s: %v", root, who, err)
			}
		}
	}
	for _, c := range [][2]string{{"4\n", "3\n"}, {"3\n", "4\n"}, {"2\n", "3\n"}, {"1\n", "0\n"}, {"0\n", "4\n"}, {"4 unnamed\n", "2\n"}} {
		dir := t.TempDir()
		if err := errors.Join(os.Mkdir(StateDirIn(dir), 0o700), os.WriteFile(FormatPathIn(dir), []byte(c[0]), 0o600),
			os.WriteFile(filepath.Join(dir, OldFormatFileName), []byte(c[1]), 0o600)); err != nil {
			t.Fatal(err)
		}
		if err := FormatRefusalIn(dir); err == nil || !strings.Contains(err.Error(), "both say a format") || strings.Contains(err.Error(), "remove") {
			t.Errorf("%q and %q: %v", c[0], c[1], err)
		}
	}
}

// A .zone/format saying 0 to 3 without the root file, in which a wiki in
// such a format says it, is no wiki a Zonewiki left (a format 4 one
// changed by hand and without its guard, say): refused, naming a backup,
// and never sent to Zonewiki 0.8, which would show every space's pages, nor
// to zonewiki format. With the root file it is the older wiki it says.
func TestAnOldNumberInTheFormatFileAloneNamesABackup(t *testing.T) {
	for _, n := range []string{"0", "1", "2", "3"} {
		for _, journal := range []string{"", FormatJournalStage} {
			dir := formatRefusalWiki(t, "", journal, true)
			if err := os.WriteFile(FormatPathIn(dir), []byte(n+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			// Never started: the subject is the folder before its start.
			st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { settleStore(st) })
			cfg := *st.Cfg
			cfg.Data = dir
			for who, err := range map[string]error{"FormatRefusalIn": FormatRefusalIn(dir), "TakeFolder": st.TakeFolder(&cfg)} {
				if err == nil || !strings.Contains(err.Error(), FormatFileName+" says format "+n) || !strings.Contains(err.Error(), "from a backup") ||
					strings.Contains(err.Error(), "0.8") || strings.Contains(err.Error(), "run zonewiki format") {
					t.Errorf("%s, journal %q, %s: %v", n, journal, who, err)
				}
			}
		}
	}
}

// WriteFormatIn writes .zone/format, making .zone where it isn't there
// yet.
func TestWriteFormatInMakesZone(t *testing.T) {
	dir := t.TempDir()
	if err := WriteFormatIn(dir, ReposFormat); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, ".zone", "format")); err != nil || string(b) != "4\n" {
		t.Errorf(".zone/format = %q, %v; want 4", b, err)
	}
}

// NewWikiError: a folder of files whose session key can't be looked for
// (.zone unsearchable) is refused with filesWithoutFormat's error, never
// passed as an older wiki (6e-k round 2 L2).
func TestNewWikiErrorStateUnsearchable(t *testing.T) {
	dir := formatRefusalWiki(t, "", "", false)
	if err := os.WriteFile(filepath.Join(dir, "home.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	zone := filepath.Join(dir, ".zone")
	if err := os.Chmod(zone, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(zone, 0o700) })
	if _, err := os.Lstat(filepath.Join(zone, "secret_key")); !os.IsPermission(err) {
		t.Skip("a folder without permissions can still be looked into (root)")
	}
	// Never started: the subject is the folder before its start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Data = dir
	if err := st.NewWikiError(); err == nil || !strings.Contains(err.Error(), "can't be looked for") {
		t.Errorf("NewWikiError = %v, want refused: the session key can't be looked for", err)
	}
}

// A wiki in ReposFormat whose .zone/format was lost (main/.git and a
// session key there, no archive) gets formatMissing's words from
// FormatRefusalIn, the commands' check, as from the start's TakeFolder:
// put the format file back, never that it is an older Zonewiki's wiki, which
// would make one repository at the root over the spaces' own.
func TestFormatRefusalInLostFormatFile(t *testing.T) {
	dir := formatRefusalWiki(t, "", "", true)
	if err := os.MkdirAll(filepath.Join(dir, "main", ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main", ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := formatMissing(dir, "main", nil)
	err := FormatRefusalIn(dir)
	if !formatRefusalSame(err, want) {
		t.Fatalf("FormatRefusalIn = %v, want %v", err, want)
	}
	// Never started: the subject is the folder before its start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.FormatRefusal = FormatRefusalIn
	cfg := *st.Cfg
	cfg.Data = dir
	if got := st.TakeFolder(&cfg); !formatRefusalSame(got, want) {
		t.Errorf("TakeFolder = %v, want %v", got, want)
	}
}

// A regular file named main at a wiki's top is a stray file like any
// other, no store per space: storeRepoIn skips it rather than refusing
// the folder because main/.git can't be looked at.
func TestStoreRepoInSkipsFileMain(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main"), []byte("notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if at, err := storeRepoIn(dir, ""); at != "" || err != nil {
		t.Errorf("storeRepoIn = %q, %v; want \"\", nil: a file main is no store", at, err)
	}
}

// NewWikiError counts a format file only: an earlier build's stage folder where the
// file is now (.zone/format/) makes no folder of notes a wiki.
func TestNewWikiErrorFormatStageFolder(t *testing.T) {
	dir := formatRefusalWiki(t, "", "", false)
	if err := os.MkdirAll(filepath.Join(FormatPathIn(dir), "new"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "home.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Never started: the subject is the folder before its start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Data = dir
	if err := st.NewWikiError(); err == nil {
		t.Errorf("NewWikiError = nil, want refused: a folder at .zone/format is no format file")
	}
}
