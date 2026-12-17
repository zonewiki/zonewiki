package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A draft's Land notes its writer only for what it put in place: one
// refused (an Expect that moved) or taken back notes nothing; one whose
// folders' sync stops after placing is in place, uncommitted, and the
// writer's (the sync step reached as a version's is); a draft that lands
// takes the rel from the writer noted before.
func TestGitstoreDraftNotesOnlyWhatItPlaced(t *testing.T) {
	t.Parallel()
	stop := false
	hooks := storage.Hooks{Step: func(step storage.Step, _ storage.Landing) error {
		if step == storage.StepSync && stop {
			return errors.New("stopped at sync")
		}
		return nil
	}}
	st, drafts := gitLandStore(t, storagetest.Rules(), hooks, map[string]string{"a.md": "# A\n"})
	ctx := context.Background()
	draft := func(user, text string, at storage.Stamp) error {
		_, err := st.Land(ctx, storage.Landing{User: user, Draft: true, Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text(text)}},
			Expect: []storage.Expect{{Rel: "a.md", At: at}}})
		return err
	}
	_, at, err := st.Read(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if err := draft("bob", "# B\n", storage.Stamp{}); !errors.Is(err, storage.ErrChanged) || gitstoreDraftWriter(drafts, st.root, "a.md") != "" {
		t.Errorf("refused: %v, drafts %v; want ErrChanged, nothing noted", err, drafts.All(st.root))
	}
	st.failAt = func(what, _ string) error { return errors.New("the disk refused " + what) }
	if err := draft("bob", "# B\n", at); err == nil || pagefiles.WrittenAnyway(err) || gitstoreDraftWriter(drafts, st.root, "a.md") != "" {
		t.Errorf("not placed: %v, drafts %v; want the write's error, nothing noted", err, drafts.All(st.root))
	}
	st.failAt, stop = nil, true
	if err := draft("bob", "# B\n", at); !errors.Is(err, storage.ErrNotCommitted) || gitstoreDraftWriter(drafts, st.root, "a.md") != "bob" {
		t.Errorf("stopped at sync: %v, drafts %v; want not committed, bob's", err, drafts.All(st.root))
	}
	stop = false
	_, at, _ = st.Read(ctx, "a")
	if err := draft("carol", "# C\n", at); err != nil || gitstoreDraftWriter(drafts, st.root, "a.md") != "carol" {
		t.Errorf("a draft over bob's: %v, drafts %v; want carol's", err, drafts.All(st.root))
	}
}

// Also commits what is in place as the Landing's user and forgets its
// drafts; one whose commit fails keeps the writer noted, and notes the
// Landing's user where nobody was, since the failed commit; a draft
// noted keeps its time (a failed commit is no typing).
func TestGitstoreAlsoCommitsWhatIsThere(t *testing.T) {
	t.Parallel()
	stop := false
	hooks := storage.Hooks{Step: func(step storage.Step, _ storage.Landing) error {
		if step == storage.StepCommit && stop {
			return errors.New("stopped at commit")
		}
		return nil
	}}
	st, drafts := gitLandStore(t, storagetest.Rules(), hooks, map[string]string{"a.md": "# A\n", "b.md": "# B\n"})
	ctx := context.Background()
	for _, rel := range []string{"a.md", "b.md"} {
		_, at, _ := st.Read(ctx, rel[:1])
		if _, err := st.Land(ctx, storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: rel, Text: storagetest.Text("# bob's\n")}},
			Expect: []storage.Expect{{Rel: rel, At: at}}}); err != nil {
			t.Fatal(err)
		}
	}
	drafts.ForgetDrafts("b.md") // written by hand, as far as anyone knows
	bobs := drafts.All(st.root)["a.md"].Since
	stop = true
	if _, err := st.Land(ctx, storage.Landing{User: "carol", Message: "Save", Also: []string{"a.md", "b.md"}}); err == nil ||
		gitstoreDraftWriter(drafts, st.root, "a.md") != "bob" || gitstoreDraftWriter(drafts, st.root, "b.md") != "carol" ||
		!drafts.All(st.root)["a.md"].Since.Equal(bobs) || drafts.All(st.root)["b.md"].Since.Before(bobs) {
		t.Errorf("a commit stopped: %v, drafts %v; want a.md still bob's since his draft, b.md carol's since the failed commit", err, drafts.All(st.root))
	}
	stop = false
	d, err := st.Land(ctx, storage.Landing{User: "bob", Message: "Save a", Also: []string{"a.md"}})
	if err != nil || len(d.Changed) != 1 || d.Changed[0] != "a.md" || gitstoreDraftWriter(drafts, st.root, "a.md") != "" || gitstoreDraftWriter(drafts, st.root, "b.md") != "carol" {
		t.Errorf("%+v, %v, drafts %v: want a.md alone committed, its draft forgotten", d, err, drafts.All(st.root))
	}
	if r := st.opts.Git.RunGit("log", "-1", "--format=%an", "--", "a.md"); r.Stdout != "bob\n" {
		t.Errorf("a.md's commit by %q, want bob", r.Stdout)
	}
}

// A user's failed write of a rel noted as Zonewiki's draft (a Landing
// of Zonewiki's that failed with it in place) leaves it Zonewiki's: the
// first writer noted stays, as another user's does, so the exit's
// CommitDrafts doesn't commit Zonewiki's change under the user's name;
// its time is the user's write's.
func TestGitstoreAFailedWriteLeavesZonewikisDraftItsOwn(t *testing.T) {
	t.Parallel()
	hooks := storage.Hooks{Step: func(step storage.Step, _ storage.Landing) error {
		if step == storage.StepCommit {
			return errors.New("stopped at commit")
		}
		return nil
	}}
	st, drafts := gitLandStore(t, storagetest.Rules(), hooks, map[string]string{"a.md": "# A\n"})
	ctx := context.Background()
	var since []time.Time
	for _, user := range []string{"", "alice"} {
		if _, err := st.Land(ctx, storage.Landing{User: user, Message: "m", Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text("# " + user + "\n")}}}); !errors.Is(err, storage.ErrNotCommitted) {
			t.Fatalf("%q: %v, want not committed", user, err)
		}
		since = append(since, drafts.All(st.root)["a.md"].Since)
	}
	if by, ok := drafts.All(st.root)["a.md"]; !ok || by.Writer != "" || !since[1].After(since[0]) {
		t.Errorf("a.md noted %q (%v) since %v, want Zonewiki's, since alice's write", by.Writer, ok, since)
	}
}

// The zero DraftMap notes, copies and forgets, each draft with the time
// it was noted at; a synced store's draft is noted as an unsynced one's.
func TestGitstoreDraftMapFromZero(t *testing.T) {
	t.Parallel()
	var d DraftMap
	root := t.TempDir()
	before := time.Now()
	d.NoteDraft(root, "a.md", "alice") // no file: a removal's note, borne out while none is there
	all := d.All(root)
	all["b.md"] = storage.Unversioned{Rel: "b.md", Writer: "bob"}
	if a := all["a.md"]; gitstoreDraftWriter(&d, root, "a.md") != "alice" || gitstoreDraftWriter(&d, root, "b.md") != "" || a.Rel != "a.md" || a.Writer != "alice" ||
		a.Since.Before(before) || a.Since.After(time.Now()) {
		t.Errorf("drafts %v: want a.md alice's alone, since it was noted, All a copy", d.All(root))
	}
	d.ForgetDrafts("a.md")
	if len(d.All(root)) != 0 {
		t.Errorf("drafts %v after forgetting", d.All(root))
	}
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"a.md": "# A\n"})
	synced := st.With(Options{Git: st.opts.Git, Drafts: &d, Sync: true})
	if _, err := synced.Land(context.Background(), storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "n/b.md", Text: storagetest.Text("# B\n")}},
		Expect: []storage.Expect{{Rel: "n/b.md"}}}); err != nil || gitstoreDraftWriter(&d, st.root, "n/b.md") != "bob" {
		t.Errorf("a synced draft: %v, drafts %v", err, d.All(root))
	}
}

// A removal's note (no file there when noted) holds only while no file
// is there: a folder put at the rel, or a file there that can't be read,
// is no one's draft (fail closed: an error reading is never "the file
// noted").
func TestGitstoreRemovalNoteHoldsOnlyWhileNoFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	var d DraftMap
	d.NoteDraft(root, "a.md", "alice")
	if err := os.Mkdir(filepath.Join(root, "a.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if w, _ := d.DraftOf(root, "a.md"); w != "" {
		t.Errorf("a folder put at a.md by hand: still %q's draft", w)
	}
	d.NoteDraft(root, "b.md", "alice")
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte("hand"), 0o000); err != nil {
		t.Fatal(err)
	}
	if w, _ := d.DraftOf(root, "b.md"); w != "" {
		t.Errorf("an unreadable file made by hand at b.md: still %q's draft", w)
	}
}

// A note holds while the file bears out what its write left: a hand
// edit leaves it out of DraftOf and All, which forget nothing (the
// text put back is the writer's again), and DraftOfHeld forgets it (the
// text put back is no one's).
func TestGitstoreDraftNoteHoldsWhileTheFileBearsItOut(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "a.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var d DraftMap
	write("# alice's\n")
	d.NoteDraft(root, "a.md", "alice")
	if w, since := d.DraftOfHeld(root, "a.md"); w != "alice" || since.IsZero() || d.All(root)["a.md"].Writer != "alice" {
		t.Fatalf("as noted: %q since %v, all %v; want alice's", w, since, d.All(root))
	}
	write("# by hand\n")
	if w, since := d.DraftOf(root, "a.md"); w != "" || !since.IsZero() || len(d.All(root)) != 0 {
		t.Errorf("after a hand edit: %q since %v, all %v; want none", w, since, d.All(root))
	}
	write("# alice's\n")
	if gitstoreDraftWriter(&d, root, "a.md") != "alice" || d.All(root)["a.md"].Writer != "alice" {
		t.Errorf("her text put back after readers looked: all %v; want alice's still", d.All(root))
	}
	write("# by hand\n")
	if w, _ := d.DraftOfHeld(root, "a.md"); w != "" {
		t.Errorf("held, after a hand edit: %q; want none", w)
	}
	write("# alice's\n")
	if w, _ := d.DraftOfHeld(root, "a.md"); w != "" || len(d.All(root)) != 0 {
		t.Errorf("her text put back after a held look: %q, all %v; want the note forgotten", w, d.All(root))
	}
}

// gitstoreDraftWriter: the writer DraftOf reads for rel under root.
func gitstoreDraftWriter(d *DraftMap, root, rel string) string {
	w, _ := d.DraftOf(root, rel)
	return w
}

// A read of the file that fails (here a folder in its place, as EIO or
// EMFILE would) tells no writer, held or not, and forgets nothing: once
// the file reads again, the note is its writer's still.
func TestGitstoreDraftOfHeldKeepsTheNoteOnAReadError(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "a.md")
	if err := os.WriteFile(path, []byte("# alice's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var d DraftMap
	d.NoteDraft(root, "a.md", "alice")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if w, since := d.DraftOfHeld(root, "a.md"); w != "" || !since.IsZero() {
		t.Errorf("held, the file unreadable: %q since %v; want none told", w, since)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# alice's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w, _ := d.DraftOfHeld(root, "a.md"); w != "alice" {
		t.Errorf("held, the file read again: %q; want alice's (a read error is no hand edit)", w)
	}
}
