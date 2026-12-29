package gitstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// savedNoteStore: a synced store holding main/a.md, its drafts, and the
// path of its saved note.
func savedNoteStore(t *testing.T) (*Store, *gitLandDrafts, string) {
	t.Helper()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	st.opts.Sync, st.opts.SyncWhole = true, func() error { return nil }
	return st, drafts, savedNotePath(st)
}

func savedNotePath(st *Store) string { return filepath.Join(st.root, ".git", savedNoteName) }

// savedNoteBytes: the file at path, "" where there is none.
func savedNoteBytes(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

// savedNoteLines: SavedLines of st.
func savedNoteLines(t *testing.T, st *Store) []SavedLine {
	t.Helper()
	lines, err := SavedLines(st.root)
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

// savedNotePut: text written to rel under st, past the store.
func savedNotePut(t *testing.T, st *Store, rel, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(st.root, filepath.FromSlash(rel)), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Each landing that makes a version is one line of the note: its files as
// they lie, the branch's id before it, then the commit made; a draft is
// none.
func TestSavedNoteHasEachLandingAsItLies(t *testing.T) {
	t.Parallel()
	st, _, path := savedNoteStore(t)
	land := func(l storage.Landing) func() (storage.Landed, error) {
		return func() (storage.Landed, error) { return st.Land(context.Background(), l) }
	}
	upload := func(w io.Writer) error { _, err := io.WriteString(w, "bytes"); return err }
	head := syncNamesGit(t, st, "rev-parse", "HEAD")
	for i, c := range []struct {
		name string
		land func() (storage.Landed, error)
		has  []string // the rels its line names, there
		gone []string // and not there
	}{
		{"a text", land(storage.Landing{Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# B\n")}}}), []string{"main/a.md"}, nil},
		{"an upload", land(storage.Landing{Writes: []storage.Write{{Rel: "main/_assets/f.png", Body: upload, Size: 5}}}), []string{"main/_assets/f.png"}, nil},
		{"a move with its text", land(storage.Landing{Writes: []storage.Write{{Rel: "main/d/m.md", From: "main/a.md", Text: storagetest.Text("# M\n")}}}),
			[]string{"main/d/m.md"}, []string{"main/a.md"}},
		{"a removal", land(storage.Landing{Writes: []storage.Write{{Rel: "main/d/m.md"}}}), nil, []string{"main/d/m.md"}},
		{"Also", func() (storage.Landed, error) {
			savedNotePut(t, st, "main/also.md", "# Also\n")
			return st.Land(context.Background(), storage.Landing{Writes: []storage.Write{{Rel: "main/w.md", Text: storagetest.Text("# W\n")}}, Also: []string{"main/also.md"}})
		}, []string{"main/also.md", "main/w.md"}, nil},
		{"LandPaths", func() (storage.Landed, error) {
			savedNotePut(t, st, "main/p.md", "# P\n")
			savedNotePut(t, st, "main/\xff.md", "# No UTF-8\n")
			if err := os.Symlink("p.md", filepath.Join(st.root, "main/link.md")); err != nil {
				t.Fatal(err)
			}
			// Left out: a link, a name JSON would change.
			return LandPaths(&st.opts, st.root, storage.Landing{Message: "p"}, []string{"main/p.md", "main/link.md", "main/\xff.md"})
		}, []string{"main/p.md"}, nil},
	} {
		d, err := c.land()
		if err != nil || d.Version == "" {
			t.Fatalf("%s: %+v, %v", c.name, d, err)
		}
		lines := savedNoteLines(t, st)
		if len(lines) != i+1 {
			t.Fatalf("%s: %d lines, want %d", c.name, len(lines), i+1)
		}
		line := lines[i]
		if line.Head != head || !line.Closed || line.Made != string(d.Version) || time.Since(time.Unix(line.At, 0)).Abs() > time.Hour {
			t.Errorf("%s: %+v, want head %s, made %s, now", c.name, line, head, d.Version)
		}
		head = line.Made
		if want := slices.Sorted(slices.Values(slices.Concat(c.has, c.gone))); !slices.Equal(slices.Sorted(maps.Keys(line.Files)), want) {
			t.Errorf("%s: names %v, want %q", c.name, line.Files, want)
		}
		for _, rel := range c.gone {
			if line.Files[rel] != nil {
				t.Errorf("%s: %s noted as there", c.name, rel)
			}
		}
		for _, rel := range c.has {
			info, err := os.Lstat(filepath.Join(st.root, rel))
			if err != nil {
				t.Fatal(err)
			}
			if at := line.Files[rel]; at == nil || *at != [2]int64{info.ModTime().UnixNano(), info.Size()} {
				t.Errorf("%s: %s noted as %v", c.name, rel, at)
			}
		}
	}
	was := savedNoteBytes(t, path)
	if _, err := st.Land(context.Background(), storage.Landing{User: "alice", Draft: true, Writes: []storage.Write{{Rel: "main/w.md", Text: storagetest.Text("typed")}}}); err != nil {
		t.Fatal(err)
	}
	if savedNoteBytes(t, path) != was {
		t.Error("a draft is noted")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the note: %v, %v; want 0600", info, err)
	}
}

// A landing with nothing to commit has its line closed as none made, not
// left as if a commit might have been; the next commit is its own line's.
func TestSavedNoteOfNothingToCommit(t *testing.T) {
	t.Parallel()
	st, _, _ := savedNoteStore(t)
	if d, err := syncNamesLand(st, "# A\n"); err != nil || d.Version != "" {
		t.Fatalf("%+v, %v", d, err)
	}
	d, err := syncNamesLand(st, "# B\n")
	if err != nil {
		t.Fatal(err)
	}
	if lines := savedNoteLines(t, st); len(lines) != 2 || !lines[0].Closed || lines[0].Made != "" || lines[1].Made != string(d.Version) || lines[0].Head != lines[1].Head {
		t.Errorf("%+v", lines)
	}
}

// The branch's id is read from git's files: its own file, packed-refs, a
// detached HEAD; "" where they don't tell it, never another's.
func TestSavedNoteHeadIsReadFromGitsFiles(t *testing.T) {
	t.Parallel()
	st, _, _ := savedNoteStore(t)
	gitDir := filepath.Join(st.root, ".git")
	put := func(name, text string) func() {
		return func() {
			if err := os.WriteFile(filepath.Join(gitDir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	git := func(args ...string) func() { return func() { syncNamesGit(t, st, args...) } }
	head := syncNamesGit(t, st, "rev-parse", "HEAD")
	for _, c := range []struct {
		name string
		make func()
		want string
	}{
		{"a branch", git("checkout", "-q", "-b", "team/x"), head},
		{"packed", git("pack-refs", "--all"), head},
		{"detached", git("checkout", "-q", "--detach"), head},
		{"no commit yet", put("HEAD", "ref: refs/heads/none\n"), ""},
		{"its file empty, an older id packed", func() {
			put("HEAD", "ref: refs/heads/team/x\n")()
			if err := os.MkdirAll(filepath.Join(gitDir, "refs/heads/team"), 0o755); err != nil {
				t.Fatal(err)
			}
			put("refs/heads/team/x", "")()
		}, ""},
		{"zeros", put("refs/heads/team/x", strings.Repeat("\x00", 41)), ""},
		{"no branch's name", func() { put("ELSE", head+"\n")(); put("HEAD", "ref: ELSE\n")() }, ""},
		{"no HEAD", func() { os.Remove(filepath.Join(gitDir, "HEAD")) }, ""},
	} {
		c.make()
		if got := headID(gitDir); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A branch's id that can't be read as the line is written is left out of
// it, and the page is saved all the same; git's parent stands in for it.
func TestSavedNoteWithoutAHeadStillSaves(t *testing.T) {
	t.Parallel()
	st, _, _ := savedNoteStore(t)
	ref := filepath.Join(st.root, ".git", syncNamesGit(t, st, "symbolic-ref", "HEAD"))
	id := savedNoteBytes(t, ref)
	st.opts.Hooks.Step = func(s storage.Step, _ storage.Landing) error {
		text := id
		if s == storage.StepSync {
			text = "torn"
		}
		return os.WriteFile(ref, []byte(text), 0o644)
	}
	d, err := syncNamesLand(st, "# B\n")
	if first, _, _ := strings.Cut(savedNoteBytes(t, savedNotePath(st)), "\n"); strings.Contains(first, "head") {
		t.Errorf("a head in %s", first)
	}
	if lines := savedNoteLines(t, st); err != nil || len(lines) != 1 || lines[0].Head != strings.TrimSpace(id) || lines[0].Made != string(d.Version) {
		t.Errorf("%+v, %v; lines %+v", d, err, lines)
	}
}

// The note is synced once a save, before git commits, and .git with it,
// which holds its name.
func TestSavedNoteIsSyncedBeforeTheCommit(t *testing.T) {
	st, _, path := savedNoteStore(t)
	gitDir := filepath.Dir(path)
	for i, want := range [][]string{{".", savedNoteName}, {".", savedNoteName}} {
		var mu sync.Mutex
		var before []string
		head := headID(gitDir)
		seen := syncNamesSeen(t, st, func(rel string) error {
			mu.Lock()
			defer mu.Unlock()
			if headID(gitDir) == head {
				before = append(before, rel)
			}
			return nil
		})
		if _, err := syncNamesLand(st, fmt.Sprintf("# %d\n", i)); err != nil {
			t.Fatal(err)
		}
		slices.Sort(before)
		notes := slices.DeleteFunc(seen(), func(rel string) bool { return rel != savedNoteName })
		if !slices.Equal(before, want) || len(notes) != 1 {
			t.Errorf("save %d: synced %q before the commit, the note %d times; want %q, once", i, before, len(notes), want)
		}
	}
}

// savedNoteDoors: a save of main/a.md as alice's by each way in.
var savedNoteDoors = map[string]func(t *testing.T, st *Store, text string) (storage.Landed, error){
	"Land": func(_ *testing.T, st *Store, text string) (storage.Landed, error) { return syncNamesLand(st, text) },
	"LandPaths": func(t *testing.T, st *Store, text string) (storage.Landed, error) {
		savedNotePut(t, st, "main/a.md", text)
		return LandPaths(&st.opts, st.root, storage.Landing{User: "alice", Message: "Save a"}, []string{"main/a.md"})
	},
}

// A save that fails after its line was written, for its sync alone one not
// known to be there for good (storage.ErrUnsure), takes the line out again:
// the note is byte for byte as it was, nothing is committed, the page is
// its writer's draft.
func TestSavedNoteIsCutBackWhereTheSaveFails(t *testing.T) {
	broken := errors.New("refused")
	for _, at := range []string{"folder", "note", string(storage.StepSync), string(storage.StepCommit), "add", "commit"} {
		for door, land := range savedNoteDoors {
			for _, first := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/first=%v", at, door, first), func(t *testing.T) {
					st, drafts, path := savedNoteStore(t)
					if !first {
						if _, err := syncNamesLand(st, "# Before\n"); err != nil {
							t.Fatal(err)
						}
					}
					was, head := savedNoteBytes(t, path), headID(filepath.Dir(path))
					var mu sync.Mutex
					during, noteSyncs := "", 0 // the note as the failure finds it
					fails := func(what string) error {
						if what != at {
							return nil
						}
						during = savedNoteBytes(t, path)
						return broken
					}
					real := atomicfile.SyncFile
					t.Cleanup(func() { atomicfile.SyncFile = real })
					atomicfile.SyncFile = func(f *os.File) error {
						mu.Lock()
						defer mu.Unlock()
						switch f.Name() {
						case filepath.Join(st.root, "main"):
							return fails("folder")
						case path:
							if noteSyncs++; noteSyncs == 1 {
								return fails("note")
							}
						}
						return nil
					}
					st.opts.Hooks.Step = func(s storage.Step, _ storage.Landing) error { return fails(string(s)) }
					st.opts.Git = savedNoteGit{st.opts.Git, func(args []string) bool { return slices.Contains(args, at) && fails(at) != nil }}
					d, err := land(t, st, "# B\n")
					if err == nil || d.Version != "" || at != "add" && at != "commit" && !errors.Is(err, broken) {
						t.Fatalf("%+v, %v; want the failure", d, err)
					}
					if want := at == "folder" || at == "note" || at == string(storage.StepSync); errors.Is(err, storage.ErrUnsure) != want {
						t.Errorf("%v; want an ErrUnsure %t", err, want)
					}
					if (during != was) != (at != string(storage.StepSync)) {
						t.Errorf("the line as it failed: %q, before %q", during, was)
					}
					if got := savedNoteBytes(t, path); got != was {
						t.Errorf("the note %q, was %q", got, was)
					}
					if at != string(storage.StepSync) && noteSyncs != 2 {
						t.Errorf("the note synced %d times, want its line and its cut", noteSyncs)
					}
					if headID(filepath.Dir(path)) != head || gitstoreDraftWriter(drafts, st.root, "main/a.md") != "alice" {
						t.Errorf("committed, or no draft of alice's: %v", drafts.by)
					}
				})
			}
		}
	}
}

// savedNoteGit: git that refuses the calls refuses names, not run.
type savedNoteGit struct {
	Git
	refuses func(args []string) bool
}

func (g savedNoteGit) RunGitPaths(paths []string, args ...string) gitrepo.Result {
	if g.refuses(args) {
		return gitrepo.Result{Code: 128, Stderr: "refused"}
	}
	return g.Git.RunGitPaths(paths, args...)
}

// A line that can't be taken out again is said beside the save's error.
func TestSavedNoteNotCutBackIsSaid(t *testing.T) {
	st, _, _ := savedNoteStore(t)
	disk, stopped := errors.New("the disk refuses"), errors.New("stopped")
	syncNamesSeen(t, st, func(rel string) error {
		if rel == savedNoteName {
			return disk
		}
		return nil
	})
	if _, err := syncNamesLand(st, "# B\n"); !errors.Is(err, disk) || !strings.Contains(err.Error(), "not cut back") {
		t.Errorf("%v", err)
	}
	st, _, path := savedNoteStore(t)
	st.opts.Hooks.Step = func(s storage.Step, _ storage.Landing) error {
		if s != storage.StepCommit {
			return nil
		}
		if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o755)); err != nil {
			t.Error(err)
		}
		return stopped
	}
	if _, err := syncNamesLand(st, "# B\n"); !errors.Is(err, stopped) || !strings.Contains(err.Error(), "not cut back") {
		t.Errorf("%v", err)
	}
}

// A note that can't be written fails the save as a failed folder sync
// does: nothing committed, the page its writer's draft.
func TestSavedNoteThatCantBeWrittenFailsTheSave(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(path string) error{
		"a folder in its place": func(path string) error { return os.Mkdir(path, 0o755) },
		"a link in its place":   func(path string) error { return os.Symlink("config", path) },
		"its .old a folder, the note large": func(path string) error {
			return errors.Join(os.Mkdir(path+".old", 0o755), os.WriteFile(path, make([]byte, savedNoteMax+1), 0o600))
		},
	} {
		for door, land := range savedNoteDoors {
			st, drafts, path := savedNoteStore(t)
			if err := spoil(path); err != nil {
				t.Fatal(err)
			}
			head, config := headID(filepath.Dir(path)), savedNoteBytes(t, filepath.Join(st.root, ".git/config"))
			d, err := land(t, st, "# B\n")
			if err == nil || d.Version != "" || headID(filepath.Dir(path)) != head || gitstoreDraftWriter(drafts, st.root, "main/a.md") != "alice" {
				t.Errorf("%s, %s: %+v, %v; drafts %v", name, door, d, err, drafts.by)
			}
			if door == "Land" && (!errors.Is(err, storage.ErrNotCommitted) || !pagefiles.WrittenAnyway(err)) {
				t.Errorf("%s: %v: want written, not committed", name, err)
			}
			if savedNoteBytes(t, filepath.Join(st.root, ".git/config")) != config {
				t.Errorf("%s, %s: written through the link", name, door)
			}
		}
	}
}

// Over its size the note becomes .old, but never over one whose last line
// is younger than ten minutes, or of a time to come: it grows till then.
// Its last line is open here, so the repository is synced, before the rename
// that hides it (noteSaved).
func TestSavedNoteIsRenamedAtItsSize(t *testing.T) {
	t.Parallel()
	id := strings.Repeat("a", 40)
	line := `{"at":1,"head":"` + id + `","files":{"old.md":null}}` + "\n"
	large := strings.Repeat(line, savedNoteMax/len(line)+1)
	for _, c := range []struct {
		name    string
		note    string
		old     time.Duration // the age of .old; 0: none
		renamed bool
	}{
		{"no .old", large, 0, true},
		{"an old .old", large, 11 * time.Minute, true},
		{"a young .old", large, 9 * time.Minute, false},
		{"one of a time to come", large, -time.Hour, false},
		{"not large", line, 0, false},
	} {
		st, _, path := savedNoteStore(t)
		if err := os.WriteFile(path, []byte(c.note), 0o600); err != nil {
			t.Fatal(err)
		}
		if c.old != 0 {
			at := time.Now().Add(-c.old)
			if err := errors.Join(os.WriteFile(path+".old", []byte(line), 0o600), os.Chtimes(path+".old", at, at)); err != nil {
				t.Fatal(err)
			}
		}
		syncs := 0
		st.opts.SyncWhole = func() error { syncs++; return nil }
		d, err := syncNamesLand(st, "# B\n")
		if err != nil || syncs != 1 {
			t.Fatalf("%s: %v, synced %d times, want once", c.name, err, syncs)
		}
		note, old := savedNoteBytes(t, path), savedNoteBytes(t, path+".old")
		if renamed := old == c.note && !strings.HasPrefix(note, c.note); renamed != c.renamed || !renamed && !strings.HasPrefix(note, c.note) {
			t.Errorf("%s: renamed %v, the note %d bytes, .old %d", c.name, renamed, len(note), len(old))
		}
		lines := savedNoteLines(t, st)
		if last := lines[len(lines)-1]; last.Made != string(d.Version) || lines[0].Files["old.md"] != nil || lines[0].Head != id {
			t.Errorf("%s: the first line %+v, the last %+v", c.name, lines[0], last)
		}
	}
}

// SavedLines reads .old, then the note; what a crash left torn is skipped,
// a commit after it given to no line before it.
func TestSavedLinesSkipsWhatIsTorn(t *testing.T) {
	t.Parallel()
	id := func(c string) string { return strings.Repeat(c, 40) }
	line := func(c string) string { return `{"at":1,"head":"` + id(c) + `","files":{}}` + "\n" }
	made := func(c string) string { return `{"made":"` + id(c) + `","parent":"` + id("9") + `"}` + "\n" } // the parent wins over head
	none := `{"made":""}` + "\n"
	for _, c := range []struct {
		name, old, note string
		want            string // each line's head and made, by their first letter; =: none made, -: not known
	}{
		{"both files", line("a") + made("b"), line("b") + made("c"), "9b 9c"},
		{"a half line at the end", "", line("a") + made("b") + line("b")[:30], "9b"},
		{"a half line, then another landing's", "", line("a") + line("b")[:30] + "\n" + made("c") + line("c") + made("d"), "a- 9d"},
		{"zeros", "", line("a") + strings.Repeat("\x00", 60) + "\n" + made("c") + line("c"), "a- c-"},
		{"a half made", "", line("a") + made("b")[:20] + "\n" + line("b") + made("c"), "a- 9c"},
		{"none made", "", line("a") + none + line("b"), "a= b-"},
		{"none made of a torn line", "", line("a") + line("b")[:30] + "\n" + none, "a-"},
		{"the first commit, no parent", "", line("a") + `{"made":"` + id("b") + `"}` + "\n", "?b"},
		{"a line of neither kind", "", line("a") + "{}\n" + made("b"), "a-"},
		{"a made that is no id", "", line("a") + `{"made":"b"}` + "\n", "a-"},
		{"two made", "", line("a") + made("b") + made("c"), "9b"},
		{"a made in the other file", line("a"), made("b") + line("b"), "a- b-"},
		{"empty", "", "", ""},
	} {
		st, _, path := savedNoteStore(t)
		if err := errors.Join(os.WriteFile(path+".old", []byte(c.old), 0o600), os.WriteFile(path, []byte(c.note), 0o600)); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range savedNoteLines(t, st) {
			end := "-"
			if l.Closed {
				end = "="
			}
			got = append(got, (l.Head + "?")[:1]+(l.Made + end)[:1])
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s: %q, want %q", c.name, s, c.want)
		}
	}
}

// A file of the note that is there and can't be read is an error, never
// "no note"; no note, and no repository, are none.
func TestSavedLinesTellsAnUnreadableNote(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", ".old"} {
		st, _, path := savedNoteStore(t)
		if err := os.Mkdir(path+name, 0o755); err != nil {
			t.Fatal(err)
		}
		if lines, err := SavedLines(st.root); err == nil {
			t.Errorf("%q unreadable: %v, no error", name, lines)
		}
	}
	st, _, _ := savedNoteStore(t)
	for _, root := range []string{st.root, t.TempDir()} {
		if lines, err := SavedLines(root); err != nil || len(lines) != 0 {
			t.Errorf("no note: %v, %v", lines, err)
		}
	}
}

// A line added after a crash's half one is on a line of its own.
func TestSavedNoteGoesOnAfterAHalfLine(t *testing.T) {
	t.Parallel()
	st, _, path := savedNoteStore(t)
	if err := os.WriteFile(path, []byte(`{"at":1,"he`), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := syncNamesLand(st, "# B\n")
	if lines := savedNoteLines(t, st); err != nil || len(lines) != 1 || lines[0].Made != string(d.Version) {
		t.Errorf("%+v, %v; lines %+v", d, err, lines)
	}
}

// No note is kept without the syncs, without git, and where .git is a file
// naming the repository elsewhere.
func TestSavedNoteIsKeptOnlyBesideASyncedRepository(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(st *Store) string{
		"unsynced": func(st *Store) string { st.opts.Sync = false; return filepath.Join(st.root, ".git") },
		"no git": func(st *Store) string {
			st.opts.Git, st.opts.NoHistory = nil, true
			return filepath.Join(st.root, ".git")
		},
		"a .git file": func(st *Store) string {
			dir := filepath.Join(t.TempDir(), "elsewhere")
			syncNamesGit(t, st, "init", "-q", "--separate-git-dir", dir)
			return dir
		},
	} {
		st, _, _ := savedNoteStore(t)
		dir := change(st)
		for door, land := range savedNoteDoors {
			if _, err := land(t, st, "# "+door+"\n"); err != nil {
				t.Errorf("%s, %s: %v", name, door, err)
			}
		}
		if b := savedNoteBytes(t, filepath.Join(dir, savedNoteName)); b != "" {
			t.Errorf("%s: noted %q", name, b)
		}
	}
}

// Landings at once, by both ways in, give whole lines, each followed by
// its own commit and its head the commit made before it: the lock is held
// from the line to the commit.
func TestSavedNoteOfLandingsAtOnce(t *testing.T) {
	t.Parallel()
	st, _, path := savedNoteStore(t)
	head := headID(filepath.Dir(path))
	const n = 5
	var wg sync.WaitGroup
	for i := range n {
		rel := fmt.Sprintf("main/p%d.md", i)
		savedNotePut(t, st, rel, "# P\n")
		wg.Go(func() {
			if _, err := LandPaths(&st.opts, st.root, storage.Landing{Message: "p"}, []string{rel}); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := st.Land(context.Background(), storage.Landing{Writes: []storage.Write{{Rel: fmt.Sprintf("main/w%d.md", i), Text: storagetest.Text("# W\n")}}}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for text := range strings.Lines(savedNoteBytes(t, path)) {
		if !json.Valid([]byte(text)) {
			t.Errorf("a torn line: %q", text)
		}
	}
	lines := savedNoteLines(t, st)
	if len(lines) != 2*n {
		t.Fatalf("%d lines, want %d", len(lines), 2*n)
	}
	for _, l := range lines {
		if l.Head != head || l.Made == "" {
			t.Errorf("%+v, want head %s", l, head)
		}
		head = l.Made
	}
}

// A person's commit, or another branch taken, between the line and the
// commit: the parent git names is the line's head, not the id read before.
func TestSavedNoteHeadIsGitsParent(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][][]string{
		"a commit": {{"commit", "-q", "--allow-empty", "-m", "a person's"}},
		"a branch": {{"checkout", "-q", "-b", "other"}, {"commit", "-q", "--allow-empty", "-m", "a person's"}},
	} {
		st, _, _ := savedNoteStore(t)
		person := ""
		st.opts.Hooks.Step = func(s storage.Step, _ storage.Landing) error {
			if s == storage.StepCommit {
				for _, a := range args {
					syncNamesGit(t, st, a...)
				}
				person = syncNamesGit(t, st, "rev-parse", "HEAD")
			}
			return nil
		}
		d, err := syncNamesLand(st, "# B\n")
		if lines := savedNoteLines(t, st); err != nil || len(lines) != 1 || lines[0].Made != string(d.Version) || lines[0].Head != person {
			t.Errorf("%s: %+v, %v; lines %+v, want head %s", name, d, err, lines, person)
		}
	}
}

// A commit that git doesn't name in full closes its line all the same,
// with no id: it is no line's, never one that may still be found.
func TestSavedNoteOfACommitNotNamedIsClosed(t *testing.T) {
	t.Parallel()
	st, _, _ := savedNoteStore(t)
	st.opts.Git = gitLandAltered{st.opts.Git, func(args []string, r gitrepo.Result) gitrepo.Result {
		if args[0] == "log" {
			return gitrepo.Result{Code: 128}
		}
		return r
	}}
	d, err := syncNamesLand(st, "# B\n")
	if lines := savedNoteLines(t, st); err != nil || d.Version == "" || len(lines) != 1 || !lines[0].Closed || lines[0].Made != "" {
		t.Errorf("%+v, %v; lines %+v", d, err, lines)
	}
}

// A commit whose id git told in full and whose parent it couldn't say isn't
// noted as a repository's first: its parent is written as unknown, no id a
// way back could take, and told to no caller.
func TestSavedNoteOfAnUnknownParent(t *testing.T) {
	t.Parallel()
	st, _, path := savedNoteStore(t)
	git := st.opts.Git
	st.opts.Git = gitLandAltered{git, func(args []string, r gitrepo.Result) gitrepo.Result {
		switch {
		case args[0] == "log":
			return gitrepo.Result{Code: 128}
		case slices.Contains(args, "commit"): // as with core.abbrev=no
			r.Stdout = "[main " + strings.TrimSpace(git.RunGit("rev-parse", "HEAD").Stdout) + "] Save a\n"
		}
		return r
	}}
	d, err := syncNamesLand(st, "# B\n")
	head := headID(filepath.Dir(path))
	if err != nil || string(d.Version) != head || d.Parent != "" {
		t.Errorf("%+v, %v; HEAD %s", d, err, head)
	}
	if lines := savedNoteLines(t, st); len(lines) != 1 || lines[0].Made != head || lines[0].Head != "" || !strings.Contains(savedNoteBytes(t, path), `"parent":"unknown"`) {
		t.Errorf("%+v, the note %q", lines, savedNoteBytes(t, path))
	}
}

// A git commit that timed out after it moved the branch: the writer is
// told "not committed" and the line is cut, though the commit stands. The
// same save again has nothing to commit: its line is closed as none made,
// its head the commit no line made.
func TestSavedNoteAfterACommitThatTimedOut(t *testing.T) {
	t.Parallel()
	st, _, path := savedNoteStore(t)
	git, first := st.opts.Git, headID(filepath.Dir(path))
	st.opts.Git = gitLandAltered{git, func(args []string, r gitrepo.Result) gitrepo.Result {
		if slices.Contains(args, "commit") {
			return gitrepo.Result{Code: -1, Stderr: "timed out"}
		}
		return r
	}}
	d, err := syncNamesLand(st, "# B\n")
	moved := headID(filepath.Dir(path))
	if err == nil || d.Version != "" || moved == first || savedNoteBytes(t, path) != "" {
		t.Fatalf("%+v, %v; the branch moved: %v; the note %q", d, err, moved != first, savedNoteBytes(t, path))
	}
	st.opts.Git = git
	if d, err := syncNamesLand(st, "# B\n"); err != nil || d.Version != "" {
		t.Fatalf("again: %+v, %v", d, err)
	}
	if lines := savedNoteLines(t, st); len(lines) != 1 || !lines[0].Closed || lines[0].Made != "" || lines[0].Head != moved {
		t.Errorf("%+v, want one of head %s, none made", lines, moved)
	}
}

// A panic before the commit cuts the line back and leaves the draft, as an
// error does; one after it (the hook's) leaves the line, closed.
func TestSavedNoteOfALandingThatPanics(t *testing.T) {
	t.Parallel()
	for door, land := range savedNoteDoors {
		for _, after := range []bool{false, true} {
			st, drafts, path := savedNoteStore(t)
			if after {
				st.opts.Hooks.Landed = func(storage.Landing, storage.Landed) { panic("a test's") }
			} else {
				st.opts.Hooks.Step = func(s storage.Step, _ storage.Landing) error {
					if s == storage.StepCommit {
						panic("a test's")
					}
					return nil
				}
			}
			func() {
				defer func() {
					if recover() == nil {
						t.Error("no panic")
					}
				}()
				land(t, st, "# B\n")
			}()
			lines, writer := savedNoteLines(t, st), gitstoreDraftWriter(drafts, st.root, "main/a.md")
			if after && (len(lines) != 1 || lines[0].Made != headID(filepath.Dir(path))) || !after && (len(lines) != 0 || writer != "alice") {
				t.Errorf("%s, after the commit %v: lines %+v, the draft %q's", door, after, lines, writer)
			}
		}
	}
}

// A large note is synced before it is renamed (its last closing line may
// not be on disk); a rename that fails fails the save, the note as it was.
func TestSavedNoteIsSyncedBeforeItsRename(t *testing.T) {
	large := strings.Repeat("{}\n", savedNoteMax/3+1)
	for _, refused := range []bool{false, true} {
		st, _, path := savedNoteStore(t)
		if err := os.WriteFile(path, []byte(large), 0o600); err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		whole := 0 // syncs of the large note at its place
		syncNamesSeen(t, st, func(rel string) error {
			mu.Lock()
			defer mu.Unlock()
			if info, err := os.Stat(path); rel == savedNoteName && err == nil && info.Size() == int64(len(large)) {
				if whole++; refused {
					return os.Mkdir(path+".old", 0o755) // no file is renamed over a folder
				}
			}
			return nil
		})
		_, err := syncNamesLand(st, "# B\n")
		if whole != 1 || (err != nil) != refused {
			t.Errorf("refused %v: %v, the large note synced %d times", refused, err, whole)
		}
		if refused && savedNoteBytes(t, path) != large {
			t.Error("the note changed though its rename failed")
		}
	}
}

// A .git that can't be looked at (here: a name too long) is an error,
// never "no note to keep".
func TestSavedNoteOfAGitFolderNotLookedAt(t *testing.T) {
	t.Parallel()
	st, _, _ := savedNoteStore(t)
	if n, err := noteSaved(&st.opts, filepath.Join(st.root, strings.Repeat("x", 300)), []string{"main/a.md"}); err == nil {
		t.Errorf("%+v, no error", n)
	}
}

// A noted file lies as saved where any line has it as it is, one that is
// gone where the last line has it so, those after it that aren't closed and
// have it there passed over; not where it was changed, or is no file, and one that can't be looked at is an error. The note goes with
// its .old, and one that isn't there is no error.
func TestLieAsSaved(t *testing.T) {
	root := t.TempDir()
	put := func(rel string) *[2]int64 {
		path := filepath.Join(root, rel)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(rel), 0o644)); err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return &[2]int64{st.ModTime().UnixNano(), st.Size()}
	}
	at := put("a.md")
	other, longer := &[2]int64{at[0] + 1, at[1]}, &[2]int64{at[0], at[1] + 1}
	put("folder/x.md")
	if err := os.Symlink("a.md", filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		rel   string
		lines []*[2]int64
		want  string
	}{
		"as saved":              {"a.md", []*[2]int64{at}, "map[a.md:false]"},
		"as an older line says": {"a.md", []*[2]int64{at, other}, "map[a.md:false]"},
		"its removal cut short": {"a.md", []*[2]int64{at, nil}, "map[a.md:false]"},
		"another time":          {"a.md", []*[2]int64{other}, "map[]"},
		"another size":          {"a.md", []*[2]int64{longer}, "map[]"},
		"there, noted gone":     {"a.md", []*[2]int64{nil}, "map[]"},
		"gone":                  {"b.md", []*[2]int64{at, nil}, "map[b.md:true]"},
		"gone, saved last":      {"b.md", []*[2]int64{nil, at}, "map[]"},
		"a folder":              {"folder", []*[2]int64{at}, "map[]"},
		"a link":                {"link.md", []*[2]int64{at}, "map[]"},
	} {
		var lines []SavedLine
		for _, was := range c.lines {
			lines = append(lines, SavedLine{Closed: true, Files: map[string]*[2]int64{c.rel: was}})
		}
		if lie, unseen := LieAsSaved(root, lines); len(unseen) != 0 || fmt.Sprint(lie) != c.want {
			t.Errorf("%s: %v, not seen %q; want %s", name, lie, unseen, c.want)
		}
	}
	for name, c := range map[string]struct {
		rel         string
		first, last *[2]int64
		there       int // whose commit is there: the first line's, the second's, 2 for both
		want        string
	}{
		"both commits there":                 {"a.md", at, at, 2, "map[]"},
		"the first one's there":              {"a.md", at, other, 0, "map[]"},
		"the first one's there, saved again": {"a.md", other, at, 0, "map[a.md:false]"},
		"a removal there":                    {"b.md", at, nil, 1, "map[]"},
		"a removal lost, saved again":        {"b.md", nil, at, 1, "map[]"},
		"a removal lost":                     {"b.md", at, nil, 0, "map[b.md:true]"},
	} {
		lines := []SavedLine{{Closed: true, There: c.there != 1, Files: map[string]*[2]int64{c.rel: c.first}}, {Closed: true, There: c.there != 0, Files: map[string]*[2]int64{c.rel: c.last}}}
		if lie, unseen := LieAsSaved(root, lines); len(unseen) != 0 || fmt.Sprint(lie) != c.want {
			t.Errorf("%s: %v, not seen %q; want %s", name, lie, unseen, c.want)
		}
	}
	const file, made = `"files":{"b.md":[7,3]}}`, `{"made":""}`
	for name, c := range map[string]struct {
		note  string
		there bool // the first line's commit is there
		want  string
	}{
		"a restore cut short":             {`{"files":{"b.md":null}}` + "\n" + made + "\n{" + file, false, "map[b.md:true]"},
		"two cut short":                   {`{"files":{"b.md":null}}` + "\n" + made + "\n{" + file + "\n{" + file, false, "map[b.md:true]"},
		"another's save after it":         {`{"files":{"b.md":null}}` + "\n" + made + "\n{" + file + "\n" + `{"files":{"c.md":[7,3]}}` + "\n" + made, false, "map[b.md:true]"},
		"restored, then removed by hand":  {`{"files":{"b.md":null}}` + "\n" + made + "\n{" + file + "\n" + made, false, "map[]"},
		"restored, then a save cut short": {`{"files":{"b.md":null}}` + "\n" + made + "\n{" + file + "\n" + made + "\n{" + file, false, "map[]"},
		"no removal, a save cut short":    {"{" + file, false, "map[]"},
		"a removal there, a restore cut":  {`{"files":{"b.md":null}}` + "\n" + made + "\n{" + file, true, "map[]"},
	} {
		lines := parseSaved([]byte(c.note))
		lines[0].There = c.there
		if lie, unseen := LieAsSaved(root, lines); len(unseen) != 0 || fmt.Sprint(lie) != c.want {
			t.Errorf("%s: %v, not seen %q; want %s", name, lie, unseen, c.want)
		}
	}
	long := strings.Repeat("n", 300)
	for _, there := range []bool{false, true} {
		lines := []SavedLine{{There: there, Files: map[string]*[2]int64{long: nil}}, {Files: map[string]*[2]int64{"a.md": at}}}
		if lie, unseen := LieAsSaved(root, lines); fmt.Sprint(lie) != "map[a.md:false]" || slices.Equal(unseen, []string{long}) == there {
			t.Errorf("a name that can't be looked at, its commit there %v: %v, not seen %q", there, lie, unseen)
		}
	}
	put(".git/zonewiki-saved")
	put(".git/zonewiki-saved.old")
	for range 2 {
		if err := DropSaved(root); err != nil {
			t.Error(err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(root, ".git", "*")); len(left) != 0 {
		t.Errorf("left: %q", left)
	}
}

// A line's commit is there where HEAD reaches it, not where its object is;
// where git can't say, it is an error. LeftBehind names those on no ref, and
// asks no git where the lines lead from HEAD to the first.
func TestLookForMade(t *testing.T) {
	st, _, _ := savedNoteStore(t)
	for i := range 3 {
		if _, err := syncNamesLand(st, strings.Repeat("x\n", i+1)); err != nil {
			t.Fatal(err)
		}
	}
	git := st.opts.Git
	lines := append(savedNoteLines(t, st), SavedLine{}, SavedLine{Closed: true})
	last := lines[2].Made
	if ids, err := LeftBehind(nil, st.root, lines); err != nil || len(ids) != 0 {
		t.Errorf("none is left behind, and named are %q, %v", ids, err)
	}
	syncNamesGit(t, st, "update-ref", "HEAD", "HEAD~1")
	for _, lines := range [][]SavedLine{lines, {lines[2], lines[0], lines[1]}} { // the second: saved again since
		if ids, err := LeftBehind(git, st.root, lines); err != nil || !slices.Equal(ids, []string{last}) {
			t.Errorf("left behind is %s, and named are %q, %v", last, ids, err)
		}
	}
	if err := LookForMade(git, lines); err != nil {
		t.Fatal(err)
	}
	var there []bool
	for _, l := range lines {
		there = append(there, l.There)
	}
	if fmt.Sprint(there) != "[true true false false false]" {
		t.Errorf("there: %v", there)
	}
	for _, c := range []struct {
		name string
		do   func()
		want bool
	}{
		{"on another branch alone", func() { syncNamesGit(t, st, "branch", "other", last) }, false},
		{"a merge's second parent", func() {
			merge := syncNamesGit(t, st, "-c", "user.name=h", "-c", "user.email=h@h", "commit-tree", "-m", "By hand", "-p", "HEAD", "-p", last, last+"^{tree}")
			syncNamesGit(t, st, "update-ref", "HEAD", merge)
		}, true},
	} {
		c.do()
		if err := LookForMade(git, lines); err != nil || !lines[0].There || !lines[1].There || lines[2].There != c.want {
			t.Errorf("%s: there %v %v %v, %v", c.name, lines[0].There, lines[1].There, lines[2].There, err)
		}
		if ids, err := LeftBehind(git, st.root, lines); err != nil || len(ids) != 0 {
			t.Errorf("%s: named as left behind are %q, %v", c.name, ids, err)
		}
	}
	syncNamesGit(t, st, "commit-graph", "write", "--reachable")
	lost := lines[0].Made
	if err := os.Remove(filepath.Join(st.root, ".git", "objects", lost[:2], lost[2:])); err != nil {
		t.Fatal(err)
	}
	if err := LookForMade(git, lines); err == nil {
		t.Error("a lost commit a commit graph still names: no error")
	}
	syncNamesGit(t, st, "symbolic-ref", "HEAD", "refs/heads/none")
	if err := LookForMade(git, lines); err == nil {
		t.Error("HEAD without a commit: no error")
	}
}

// NoteClosed is called once for each landing whose line was closed, after
// that, also where nothing was to commit, or a commit was made without the
// save's text (that line stays open where it can't be closed, with no word of a
// cut); not for a draft, a save that failed, a line that couldn't be closed, nor where there is no note.
func TestSavedNoteClosedIsTold(t *testing.T) {
	t.Parallel()
	for door, land := range savedNoteDoors {
		st, _, path := savedNoteStore(t)
		git, told := st.opts.Git, 0
		st.opts.NoteClosed = func() {
			told++
			if lines := savedNoteLines(t, st); len(lines) == 0 || !lines[len(lines)-1].Closed {
				t.Errorf("%s: told before the line is closed: %+v", door, lines)
			}
		}
		is := func(what string, err error, fails bool, want int) {
			t.Helper()
			if (err != nil) != fails || told != want {
				t.Errorf("%s, %s: %v, told %d times, want %d", door, what, err, told, want)
			}
			told = 0
		}
		_, err := land(t, st, "# B\n")
		is("a save", err, false, 1)
		_, err = land(t, st, "# B\n")
		is("nothing to commit", err, false, 1)
		_, err = st.Land(context.Background(), storage.Landing{User: "alice", Draft: true, Writes: []storage.Write{{Rel: "main/w.md", Text: storagetest.Text("typed")}}})
		is("a draft", err, false, 0)
		st.opts.Git = savedNoteGit{git, func(args []string) bool { return slices.Contains(args, "commit") }}
		_, err = land(t, st, "# C\n")
		is("a commit refused", err, true, 0)
		st.opts.Git = savedNoteGit{git, func(args []string) bool {
			if slices.Contains(args, "commit") { // the line stands by now, and can't be closed
				if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o755)); err != nil {
					t.Error(err)
				}
			}
			return false
		}}
		_, err = land(t, st, "# D\n")
		is("a line not closed", err, false, 0)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		st.opts.Git = disturbedAtCommit{git, func() { savedNotePut(t, st, "main/a.md", "# By hand\n") }}
		_, err = land(t, st, "# Refused\n")
		is("a commit made without the text", err, true, 1)
		st.opts.Git = disturbedAtCommit{git, func() {
			savedNotePut(t, st, "main/a.md", "# By hand again\n")
			if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o755)); err != nil {
				t.Error(err)
			}
		}}
		_, err = land(t, st, "# Refused again\n")
		is("such a line not closed", err, true, 0)
		if !errors.Is(err, errMadeWithout) || strings.Contains(err.Error(), "cut back") {
			t.Errorf("%s: %v", door, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		st.opts.Git, st.opts.Sync = git, false
		_, err = land(t, st, "# E\n")
		is("no note", err, false, 0)
	}
}
