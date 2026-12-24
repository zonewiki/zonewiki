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
	st.opts.Sync = true
	return st, drafts, filepath.Join(st.root, ".git", savedNoteName)
}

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
			return LandPaths(&st.opts, st.root, storage.Landing{Message: "p"}, []string{"main/p.md", "main"}) // a folder is left out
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
		if line.Head != head || line.Made != string(d.Version) || time.Since(time.Unix(line.At, 0)).Abs() > time.Hour {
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

// A landing with nothing to commit leaves its line without a commit made;
// the next commit is its own line's.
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
	if lines := savedNoteLines(t, st); len(lines) != 2 || lines[0].Made != "" || lines[1].Made != string(d.Version) || lines[0].Head != lines[1].Head {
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
		{"outside refs", put("HEAD", "ref: refs/../../x\n"), ""},
		{"no HEAD", func() { os.Remove(filepath.Join(gitDir, "HEAD")) }, ""},
	} {
		c.make()
		if got := headID(gitDir); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A branch's id that can't be read as the line is written is left out of
// it, and the page is saved all the same.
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
	if lines := savedNoteLines(t, st); err != nil || len(lines) != 1 || lines[0].Head != "" || lines[0].Made != string(d.Version) {
		t.Errorf("%+v, %v; lines %+v", d, err, lines)
	}
}

// The note is synced once a save, before git commits; .git with it only
// where the note is new.
func TestSavedNoteIsSyncedBeforeTheCommit(t *testing.T) {
	st, _, path := savedNoteStore(t)
	gitDir := filepath.Dir(path)
	for i, want := range [][]string{{".", savedNoteName}, {savedNoteName}} {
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

// A save that fails after its line was written takes the line out again:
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
		d, err := syncNamesLand(st, "# B\n")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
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
	made := func(c string) string { return `{"made":"` + id(c) + `"}` + "\n" }
	for _, c := range []struct {
		name, old, note string
		want            string // each line's head and made, by their first letter
	}{
		{"both files", line("a") + made("b"), line("b") + made("c"), "ab bc"},
		{"a half line at the end", "", line("a") + made("b") + line("b")[:30], "ab"},
		{"a half line, then another landing's", "", line("a") + line("b")[:30] + "\n" + made("c") + line("c") + made("d"), "a- cd"},
		{"zeros", "", line("a") + strings.Repeat("\x00", 60) + "\n" + made("c") + line("c"), "a- c-"},
		{"a half made", "", line("a") + made("b")[:20] + "\n" + line("b") + made("c"), "a- bc"},
		{"a made that is no id", "", line("a") + `{"made":"b"}` + "\n", "a-"},
		{"two made", "", line("a") + made("b") + made("c"), "ab"},
		{"a made in the other file", line("a"), made("b") + line("b"), "a- b-"},
		{"empty", "", "", ""},
	} {
		st, _, path := savedNoteStore(t)
		if err := errors.Join(os.WriteFile(path+".old", []byte(c.old), 0o600), os.WriteFile(path, []byte(c.note), 0o600)); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range savedNoteLines(t, st) {
			got = append(got, l.Head[:1]+(l.Made + "-")[:1])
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
