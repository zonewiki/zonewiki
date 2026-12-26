package store

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
)

// formatGuardIs fails unless the root .zone-format of the wiki in dir
// says want ("": isn't there).
func formatGuardIs(t *testing.T, dir, want string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".zone-format"))
	if string(b) != want || err != nil && !os.IsNotExist(err) {
		t.Errorf("root .zone-format = %q (%v), want %q", b, err, want)
	}
}

// What writes the format file in format 4 writes the guard too, at the
// root, saying the number alone, over one that says another; a format
// below 4 is written to .zone/format alone.
func TestFormatGuardWrittenWithTheFormat(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		write func(dir string) error
		old   string
		want  string
	}{
		"named":         {func(dir string) error { return WriteFormatIn(dir) }, "", "4\n"},
		"not named":     {WriteUnnamedIn, "", "4\n"},
		"over an old 2": {func(dir string) error { return WriteFormatIn(dir) }, "2\n", "4\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if c.old != "" {
				if err := os.WriteFile(filepath.Join(dir, ".zone-format"), []byte(c.old), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			if err := c.write(dir); err != nil {
				t.Fatal(err)
			}
			formatGuardIs(t, dir, c.want)
		})
	}
}

// A format file that can't be written is an error, the guard not written
// either: an import stops there rather than leave a wiki that says no
// format.
func TestWriteFormatInSaysTheFormatFileCantBeWritten(t *testing.T) {
	t.Parallel()
	for name, write := range map[string]func(string) error{"named": WriteFormatIn, "unnamed": WriteUnnamedIn} {
		dir := t.TempDir()
		if err := os.WriteFile(StateDirIn(dir), nil, 0o666); err != nil { // a file where its folder goes
			t.Fatal(err)
		}
		if err := write(dir); err == nil {
			t.Errorf("%s: no error for a format file that can't be written", name)
		}
		if _, err := os.Lstat(oldFormatPathIn(dir)); !os.IsNotExist(err) {
			t.Errorf("%s: the guard is written without the format file (%v)", name, err)
		}
	}
}

// A guard that says 4 already is left as it is: a naming on a root that
// takes no new file goes on.
func TestFormatGuardLeftWhereItSaysSo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := WriteUnnamedIn(dir); err != nil {
		t.Fatal(err)
	}
	was, err := os.Stat(filepath.Join(dir, ".zone-format"))
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteFormatIn(dir); err != nil {
		t.Fatal(err)
	}
	now, err := os.Stat(filepath.Join(dir, ".zone-format"))
	if err != nil || !os.SameFile(was, now) {
		t.Errorf("the guard was written again (%v)", err)
	}
}

// A guard that is no plain file, or says no format, keeps no older
// Zonewiki off the wiki: the start and the commands refuse it, saying to
// remove it, whatever a link leads to; the start after that writes it. A
// write of the guard never goes through a link.
func TestFormatGuardThatIsNoneStopsTheStart(t *testing.T) {
	t.Parallel()
	for name, put := range map[string]func(guard string) error{
		"empty":                      func(p string) error { return os.WriteFile(p, nil, 0o666) },
		"a folder":                   func(p string) error { return os.Mkdir(p, 0o777) },
		"a link leading nowhere":     func(p string) error { return os.Symlink("nowhere", p) },
		"a link to a file saying 4":  func(p string) error { return os.Symlink(".zone/format", p) },
		"a link to a file not a 4's": func(p string) error { return os.Symlink("main/other", p) },
	} {
		t.Run(name, func(t *testing.T) {
			st := initFolderStore(t)
			if err := st.StartFolder(st.Settings()); err != nil {
				t.Fatal(err)
			}
			if err := st.NoteFormat(); err != nil {
				t.Fatal(err)
			}
			other := filepath.Join(st.Cfg.Data, "main", "other")
			if err := os.WriteFile(other, []byte("a page's\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			guard := filepath.Join(st.Cfg.Data, ".zone-format")
			if err := os.Remove(guard); err != nil {
				t.Fatal(err)
			}
			if err := put(guard); err != nil {
				t.Fatal(err)
			}
			for who, err := range map[string]error{"StartFolder": st.StartFolder(st.Settings()), "FormatRefusalIn": FormatRefusalIn(st.Cfg.Data)} {
				if err == nil || !strings.Contains(err.Error(), "put a plain file saying 4 in the place of "+guard+", then start again") || strings.Contains(err.Error(), "remove") || strings.Contains(err.Error(), ".zone/format can't be read") {
					t.Errorf("%s: %v, want refused with the way out", who, err)
				}
			}
			if fi, err := os.Lstat(guard); err == nil && !fi.Mode().IsRegular() {
				if err := writeFormatGuard(st.Cfg.Data); err == nil {
					t.Error("writeFormatGuard took it for the guard")
				}
			}
			if b, err := os.ReadFile(other); err != nil || string(b) != "a page's\n" {
				t.Errorf("the file beside it says %q (%v)", b, err)
			}
			if err := os.Remove(guard); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(guard, []byte("4\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := st.StartFolder(st.Settings()); err != nil {
				t.Errorf("the start after: %v", err)
			}
			formatGuardIs(t, st.Cfg.Data, "4\n")
		})
	}
}

// A new wiki's start and --init write the guard; the next start, which
// finds it lost, writes it again and says so once, on a wiki not named
// yet and on a named one, and says neither the guard nor the empty
// _assets/ a refused 0.8 leaves as no store's place.
func TestFormatGuardLostPutBackByAStart(t *testing.T) {
	made := map[string]func(t *testing.T) *Store{
		"a new folder": func(t *testing.T) *Store { return initFolderStore(t) },
		"--init": func(t *testing.T) *Store {
			st := initFolderStore(t, "a.md")
			if err := st.InitFolder(initFolderAsk(new(string))); err != nil {
				t.Fatal(err)
			}
			formatGuardIs(t, st.Cfg.Data, "4\n")
			return st
		},
	}
	for name, store := range made {
		for _, named := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				st := store(t)
				if err := st.StartFolder(st.Settings()); err != nil {
					t.Fatal(err)
				}
				formatGuardIs(t, st.Cfg.Data, "4\n")
				if named {
					if err := st.NoteFormat(); err != nil {
						t.Fatal(err)
					}
				}
				said, err := os.ReadFile(st.FormatPath())
				if err != nil {
					t.Fatal(err)
				}
				if err := os.RemoveAll(filepath.Join(st.Cfg.Data, ".zone-format")); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(filepath.Join(st.Cfg.Data, "_assets"), 0o777); err != nil {
					t.Fatal(err)
				}
				log := finishStderr(t, func() { err = st.StartFolder(st.Settings()) })
				if err != nil || strings.Count(log, "which was lost") != 1 || strings.Contains(log, "no store's place") {
					t.Errorf("the next start: %v, said %q", err, log)
				}
				formatGuardIs(t, st.Cfg.Data, "4\n")
				if now, err := os.ReadFile(st.FormatPath()); err != nil || string(now) != string(said) {
					t.Errorf("the format file says %q (%v), was %q", now, err, said)
				}
				log = finishStderr(t, func() { err = st.StartFolder(st.Settings()) })
				if err != nil || strings.Contains(log, ".zone-format") {
					t.Errorf("a start that finds it: %v, said %q", err, log)
				}
			})
		}
	}
}

// A lost guard that can't be written stops the start, saying what to
// mend; the wiki is left as it was.
func TestFormatGuardThatCantBeWrittenStopsTheStart(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t)
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(st.Cfg.Data, ".zone-format")); err != nil {
		t.Fatal(err)
	}
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process writes past a folder's mode")
	}
	if err := os.Chmod(st.Cfg.Data, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(st.Cfg.Data, 0o755) //nolint:errcheck // for TempDir's cleanup
	err := st.StartFolder(st.Settings())
	if err == nil || !strings.Contains(err.Error(), ".zone-format") || !strings.Contains(err.Error(), "start again") {
		t.Errorf("the start: %v, want stopped", err)
	}
	formatGuardIs(t, st.Cfg.Data, "")
}

// A stop between the format file, with its guard, and main/: neither the
// next start nor --init takes the guard for a file of the folder's.
func TestFormatGuardIsNoFileOfTheFolders(t *testing.T) {
	t.Parallel()
	for name, files := range map[string][]string{"nothing else": nil, "a file --init moves": {"late.md"}} {
		t.Run(name, func(t *testing.T) {
			st := initFolderStore(t, files...)
			if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
				t.Fatal(err)
			}
			var q string
			if err := st.InitFolder(initFolderAsk(&q)); err != nil || strings.Contains(q, ".zone-format") {
				t.Fatalf("--init: %v, asked %q", err, q)
			}
			if err := st.TakeFolder(st.Cfg); err != nil {
				t.Fatal(err)
			}
			if err := st.StartFolder(st.Settings()); err != nil {
				t.Fatal(err)
			}
			if got := startFolderRoot(t, st); !slices.Equal(got, []string{".zone", ".zone-format", "main"}) {
				t.Errorf("the top: %v", got)
			}
		})
	}
}

// A write of the guard a kill cut off leaves a temp file at the root,
// taken away with the format file's.
func TestFormatGuardTempsDropped(t *testing.T) {
	st := initFolderStore(t)
	temp := filepath.Join(st.Cfg.Data, "..zone-format.tmp-12")
	if err := os.WriteFile(temp, []byte("4"), 0o666); err != nil {
		t.Fatal(err)
	}
	finishStderr(t, st.DropFormatTemps)
	if _, err := os.Lstat(temp); !os.IsNotExist(err) {
		t.Errorf("the temp file: %v, want dropped", err)
	}
}
