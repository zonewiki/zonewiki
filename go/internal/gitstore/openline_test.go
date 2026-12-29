package gitstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
)

// openLineStore: savedNoteStore's store after a save killed between its
// commit and the line that closes it, and that open line.
func openLineStore(t *testing.T) (st *Store, drafts *gitLandDrafts, open string) {
	t.Helper()
	st, drafts, path := savedNoteStore(t)
	if _, err := syncNamesLand(st, "# Killed\n"); err != nil {
		t.Fatal(err)
	}
	open, _, _ = strings.Cut(savedNoteBytes(t, path), "\n")
	open += "\n"
	openLineNote(t, st, open)
	return st, drafts, open
}

// openLineNote: st's saved note, holding text.
func openLineNote(t *testing.T, st *Store, text string) {
	t.Helper()
	if err := os.WriteFile(savedNotePath(st), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// openLineCut: a power cut that takes what of st's .git isn't in disk, a copy
// made as it was last synced: an object or a branch's file is empty, a log
// ends where it did. The note stays, as each landing syncs it.
func openLineCut(t *testing.T, st *Store, disk string) {
	t.Helper()
	git := filepath.Join(st.root, ".git")
	for _, under := range []string{"objects", "refs/heads", "logs"} {
		if err := filepath.WalkDir(filepath.Join(git, under), func(path string, f os.DirEntry, err error) error {
			if err != nil || f.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(git, path)
			is, err := os.ReadFile(path)
			was, gone := os.ReadFile(filepath.Join(disk, rel))
			info, statErr := f.Info()
			if err = errors.Join(err, statErr); err != nil || gone == nil && bytes.Equal(is, was) {
				return err
			}
			left := int64(0)
			if under == "logs" {
				left = int64(len(was))
			}
			return errors.Join(os.Chmod(path, 0o600), os.Truncate(path, left), os.Chtimes(path, info.ModTime(), info.ModTime()))
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// openLineBack: a start's repair by the saved note takes st's history, broken
// by a cut, back to the commit on.
func openLineBack(t *testing.T, st *Store, on string) {
	t.Helper()
	var landings []gitrepo.SavedLanding
	for _, l := range savedNoteLines(t, st) {
		landings = append(landings, gitrepo.SavedLanding{At: l.At, Head: l.Head, Closed: l.Closed, Made: l.Made, Files: l.Files})
	}
	state, _, said := gitrepo.Repo{Dir: st.root}.MendHistory(context.Background(), time.Minute, landings)
	if at := headID(filepath.Join(st.root, ".git")); state != gitrepo.HistoryBack || at != on {
		t.Errorf("state %d, at %q, want back at %s: %s", state, at, on, said)
	}
}

// Nothing says later whose a commit is that a killed save's open line may
// have made, once another line follows. So the next landing has all of .git on
// disk before its own line, and a power cut that takes its commit goes
// back to the one it was made on, a person's too.
func TestOpenLineCommitOutlivesACut(t *testing.T) {
	t.Parallel()
	save := func(_ *testing.T, st *Store) (storage.Landed, error) { return syncNamesLand(st, "# Next\n") }
	for _, c := range []struct {
		name   string
		person bool // commits by hand after the kill
		land   func(t *testing.T, st *Store) (storage.Landed, error)
	}{
		{"a save", false, save},
		{"what lay there", false, func(t *testing.T, st *Store) (storage.Landed, error) {
			savedNotePut(t, st, "main/a.md", "# By hand\n")
			return LandPaths(&st.opts, st.root, storage.Landing{Message: "Save"}, []string{"main/a.md"})
		}},
		{"a save after a person's commit", true, save},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st, _, _ := openLineStore(t)
			if c.person {
				syncNamesGit(t, st, "commit", "--allow-empty", "-m", "By hand")
			}
			git := filepath.Join(st.root, ".git")
			disk := t.TempDir() // nothing on it yet
			st.opts.SyncWhole = func() error {
				disk = filepath.Join(t.TempDir(), "disk")
				return os.CopyFS(disk, os.DirFS(git))
			}
			on := headID(git)
			if d, err := c.land(t, st); err != nil || string(d.Parent) != on {
				t.Fatalf("%+v, %v, want a commit on %s", d, err, on)
			}
			openLineCut(t, st, disk)
			openLineBack(t, st, on)
		})
	}
}

// The landing's line is made once that sync is done, which may take long: a
// person's commit made meanwhile is the one it says the branch was at.
func TestOpenLineSyncBesideAPersonsCommit(t *testing.T) {
	t.Parallel()
	st, _, open := openLineStore(t)
	st.opts.SyncWhole = func() error {
		syncNamesGit(t, st, "commit", "--allow-empty", "-m", "By hand")
		return nil
	}
	d, err := syncNamesLand(st, "# Next\n")
	if err != nil {
		t.Fatal(err)
	}
	// As written: SavedLines has the parent git named for it.
	line, _, _ := strings.Cut(strings.TrimPrefix(savedNoteBytes(t, savedNotePath(st)), open), "\n")
	if by := syncNamesGit(t, st, "log", "-1", "--format=%s", string(d.Parent)); by != "By hand" || !strings.Contains(line, `"head":"`+string(d.Parent)+`"`) {
		t.Errorf("made on %s (%s), the line %s", d.Parent, by, line)
	}
}

// The repository is synced before a landing's line where the note doesn't end
// with a closing line, and only there, once: the landing after it finds its
// line closed. Not where no line is written: without ZONE_SYNC or a history.
func TestOpenLineIsSyncedOnce(t *testing.T) {
	t.Parallel()
	st, _, open := openLineStore(t)
	made := `{"made":"` + strings.Repeat("a", 64) + `","parent":"` + strings.Repeat("b", 64) + `"}`
	opts := st.opts
	for i, c := range []struct {
		name, note string
		set        func(o *Options)
		want       int
	}{
		{"open", open, nil, 1},
		{"open after a closed one", open + made + "\n" + open, nil, 1},
		{"a line cut short", open + made + "\n" + open[:len(open)/2], nil, 1},
		{"a closing line cut short", open + made[:len(made)/2], nil, 1},
		{"zeros", open + made + "\n" + strings.Repeat("\x00", 2*savedEndMax), nil, 1},
		{"closed", open + made + "\n", nil, 0},
		{"closed, without its line's end", open + made, nil, 0},
		{"closed, no commit made", open + `{"made":""}` + "\n", nil, 0},
		{"empty", "", nil, 0},
		{"not there", "none", nil, 0},
		{"open, not synced", open, func(o *Options) { o.Sync = false }, 0},
		{"open, no history kept", open, func(o *Options) { o.Git, o.NoHistory = nil, true }, 0},
	} {
		openLineNote(t, st, c.note)
		if c.note == "none" {
			if err := os.Remove(savedNotePath(st)); err != nil {
				t.Fatal(err)
			}
		}
		head, syncs := headID(filepath.Join(st.root, ".git")), 0
		st.opts = opts
		st.opts.SyncWhole = func() error {
			syncs++
			if at := headID(filepath.Join(st.root, ".git")); at != head || savedNoteBytes(t, savedNotePath(st)) != c.note {
				t.Errorf("%s: synced after the landing's line or commit", c.name)
			}
			return nil
		}
		if c.set != nil {
			c.set(&st.opts)
		}
		for n, text := range []string{"# One ", "# Two "} {
			if _, err := syncNamesLand(st, text+strings.Repeat("x", i)+"\n"); err != nil || syncs != c.want {
				t.Errorf("%s: save %d: %v, synced %d times, want %d", c.name, n+1, err, syncs, c.want)
			}
		}
	}
}

// A note that can't be looked at may end with an open line.
func TestOpenLineOfANoteNotRead(t *testing.T) {
	t.Parallel()
	if !lastLineOpen(t.TempDir()) {
		t.Error("a note that is no file is taken for closed")
	}
}

// Where that sync fails nothing is committed: the text is in place, its
// writer's draft, and the save says that a cut may take it. The line stays
// open, so the next save syncs, and is refused before it writes till one works.
func TestOpenLineNotSynced(t *testing.T) {
	t.Parallel()
	st, drafts, open := openLineStore(t)
	git, bad, due := filepath.Join(st.root, ".git"), errors.New("disk"), false
	head, file := headID(git), filepath.Join(st.root, "main/a.md")
	st.opts.KeptUnsynced = &due
	st.opts.SyncWhole = func() error { return bad }
	for _, c := range []struct {
		text   string
		unsure bool
	}{{"# Next\n", true}, {"# Refused\n", false}} {
		_, err := syncNamesLand(st, c.text)
		if !errors.Is(err, bad) || errors.Is(err, storage.ErrUnsure) != c.unsure || errors.Is(err, storage.ErrNotCommitted) != c.unsure {
			t.Errorf("%q: %v", c.text, err)
		}
		if text := savedNoteBytes(t, file); text != "# Next\n" || headID(git) != head || savedNoteBytes(t, savedNotePath(st)) != open {
			t.Errorf("%q: the page holds %q, the branch is at %s", c.text, text, headID(git))
		}
	}
	if who, _, err := drafts.DraftOf(st.root, "main/a.md"); err != nil || len(who) != 1 || who[0] != "alice" {
		t.Errorf("the draft is %q's, %v", who, err)
	}
	st.opts.SyncWhole = func() error { return nil }
	if d, err := syncNamesLand(st, "# After\n"); err != nil || string(d.Parent) != head {
		t.Errorf("%+v, %v", d, err)
	}
}
