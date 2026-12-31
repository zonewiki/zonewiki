package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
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
// joins the writer noted before, the last last.
func TestGitstoreDraftNotesOnlyWhatItPlaced(t *testing.T) {
	t.Parallel()
	stop := false
	hooks := storage.Hooks{Step: func(step storage.Step, _ storage.Landing) error {
		if step == storage.StepSync && stop {
			return errors.New("stopped at sync")
		}
		return nil
	}}
	st, drafts := gitLandStore(t, storagetest.Rules(), hooks, map[string]string{"main/a.md": "# A\n"})
	ctx := context.Background()
	draft := func(user, text string, at storage.Stamp) error {
		_, err := st.Land(ctx, storage.Landing{User: user, Draft: true, Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text(text)}},
			Expect: []storage.Expect{{Rel: "main/a.md", At: at}}})
		return err
	}
	_, at, err := st.Read(ctx, "main/a")
	if err != nil {
		t.Fatal(err)
	}
	if err := draft("bob", "# B\n", storage.Stamp{}); !errors.Is(err, storage.ErrChanged) || gitstoreDraftWriter(drafts, st.root, "main/a.md") != "" {
		t.Errorf("refused: %v, drafts %v; want ErrChanged, nothing noted", err, drafts.All(st.root))
	}
	st.failAt = func(what, _ string) error { return errors.New("the disk refused " + what) }
	if err := draft("bob", "# B\n", at); err == nil || pagefiles.WrittenAnyway(err) || gitstoreDraftWriter(drafts, st.root, "main/a.md") != "" {
		t.Errorf("not placed: %v, drafts %v; want the write's error, nothing noted", err, drafts.All(st.root))
	}
	st.failAt, stop = nil, true
	if err := draft("bob", "# B\n", at); !errors.Is(err, storage.ErrNotCommitted) || gitstoreDraftWriter(drafts, st.root, "main/a.md") != "bob" {
		t.Errorf("stopped at sync: %v, drafts %v; want not committed, bob's", err, drafts.All(st.root))
	}
	stop = false
	_, at, _ = st.Read(ctx, "main/a")
	if err := draft("carol", "# C\n", at); err != nil || gitstoreDraftWriter(drafts, st.root, "main/a.md") != "bob,carol" {
		t.Errorf("a draft over bob's: %v, drafts %v; want bob's and carol's", err, drafts.All(st.root))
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
	st, drafts := gitLandStore(t, storagetest.Rules(), hooks, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
	ctx := context.Background()
	for _, rel := range []string{"main/a.md", "main/b.md"} {
		_, at, _ := st.Read(ctx, strings.TrimSuffix(rel, ".md"))
		if _, err := st.Land(ctx, storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: rel, Text: storagetest.Text("# bob's\n")}},
			Expect: []storage.Expect{{Rel: rel, At: at}}}); err != nil {
			t.Fatal(err)
		}
	}
	drafts.ForgetDrafts("main/b.md") // written by hand, as far as anyone knows
	bobs := drafts.All(st.root)["main/a.md"].Since
	stop = true
	if _, err := st.Land(ctx, storage.Landing{User: "carol", Message: "Save", Also: []string{"main/a.md", "main/b.md"}}); err == nil ||
		gitstoreDraftWriter(drafts, st.root, "main/a.md") != "bob" || gitstoreDraftWriter(drafts, st.root, "main/b.md") != "carol" ||
		!drafts.All(st.root)["main/a.md"].Since.Equal(bobs) || drafts.All(st.root)["main/b.md"].Since.Before(bobs) {
		t.Errorf("a commit stopped: %v, drafts %v; want a.md still bob's since his draft, b.md carol's since the failed commit", err, drafts.All(st.root))
	}
	stop = false
	d, err := st.Land(ctx, storage.Landing{User: "bob", Message: "Save a", Also: []string{"main/a.md"}})
	if err != nil || len(d.Changed) != 1 || d.Changed[0] != "main/a.md" || gitstoreDraftWriter(drafts, st.root, "main/a.md") != "" || gitstoreDraftWriter(drafts, st.root, "main/b.md") != "carol" {
		t.Errorf("%+v, %v, drafts %v: want a.md alone committed, its draft forgotten", d, err, drafts.All(st.root))
	}
	if r := st.opts.Git.RunGit("log", "-1", "--format=%an", "--", "main/a.md"); r.Stdout != "bob\n" {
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
	st, drafts := gitLandStore(t, storagetest.Rules(), hooks, map[string]string{"main/a.md": "# A\n"})
	ctx := context.Background()
	var since []time.Time
	for _, user := range []string{"", "alice"} {
		if _, err := st.Land(ctx, storage.Landing{User: user, Message: "m", Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# " + user + "\n")}}}); !errors.Is(err, storage.ErrNotCommitted) {
			t.Fatalf("%q: %v, want not committed", user, err)
		}
		since = append(since, drafts.All(st.root)["main/a.md"].Since)
	}
	if by, ok := drafts.All(st.root)["main/a.md"]; !ok || by.Writer() != "" || !since[1].After(since[0]) {
		t.Errorf("a.md noted %q (%v) since %v, want Zonewiki's, since alice's write", by.Writer(), ok, since)
	}
}

// The zero DraftMap notes, copies and forgets, each draft with the time
// it was noted at; a synced store's draft is noted as an unsynced one's.
func TestGitstoreDraftMapFromZero(t *testing.T) {
	t.Parallel()
	var d DraftMap
	root := gitstoreMainRoot(t)
	before := time.Now()
	d.NoteDraft(root, "main/a.md", "alice", nil) // no file: a removal's note, borne out while none is there
	all := d.All(root)
	all["main/b.md"] = storage.Unversioned{Rel: "main/b.md", Writers: []string{"bob"}}
	if a := all["main/a.md"]; gitstoreDraftWriter(&d, root, "main/a.md") != "alice" || gitstoreDraftWriter(&d, root, "main/b.md") != "" || a.Rel != "main/a.md" || a.Writer() != "alice" ||
		a.Since.Before(before) || a.Since.After(time.Now()) {
		t.Errorf("drafts %v: want a.md alice's alone, since it was noted, All a copy", d.All(root))
	}
	d.ForgetDrafts("main/a.md")
	if len(d.All(root)) != 0 {
		t.Errorf("drafts %v after forgetting", d.All(root))
	}
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	synced := st.With(Options{Git: st.opts.Git, Drafts: &d, Sync: true})
	if _, err := synced.Land(context.Background(), storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "main/n/b.md", Text: storagetest.Text("# B\n")}},
		Expect: []storage.Expect{{Rel: "main/n/b.md"}}}); err != nil || gitstoreDraftWriter(&d, st.root, "main/n/b.md") != "bob" {
		t.Errorf("a synced draft: %v, drafts %v", err, d.All(root))
	}
}

// A removal's note (no file there when noted) holds only while no file
// is there: a folder put at the rel, or a file there that can't be read,
// is no one's draft (fail closed: an error reading is never "the file
// noted").
func TestGitstoreRemovalNoteHoldsOnlyWhileNoFile(t *testing.T) {
	t.Parallel()
	root := gitstoreMainRoot(t)
	var d DraftMap
	d.NoteDraft(root, "main/a.md", "alice", nil)
	if err := os.Mkdir(filepath.Join(root, "main/a.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if w, _, _ := d.DraftOf(root, "main/a.md"); len(w) != 0 {
		t.Errorf("a folder put at a.md by hand: still %q's draft", w)
	}
	d.NoteDraft(root, "main/b.md", "alice", nil)
	if err := os.WriteFile(filepath.Join(root, "main/b.md"), []byte("hand"), 0o000); err != nil {
		t.Fatal(err)
	}
	if w, _, _ := d.DraftOf(root, "main/b.md"); len(w) != 0 {
		t.Errorf("an unreadable file made by hand at b.md: still %q's draft", w)
	}
}

// A note holds while the file bears out what its write left: a hand
// edit leaves it out of DraftOf and All, which forget nothing (the
// text put back is the writer's again), and DraftOfHeld forgets it (the
// text put back is no one's).
func TestGitstoreDraftNoteHoldsWhileTheFileBearsItOut(t *testing.T) {
	t.Parallel()
	root := gitstoreMainRoot(t)
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "main/a.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var d DraftMap
	write("# alice's\n")
	d.NoteDraft(root, "main/a.md", "alice", nil)
	if w, since, _ := d.DraftOfHeld(root, "main/a.md"); !slices.Equal(w, []string{"alice"}) || since.IsZero() || d.All(root)["main/a.md"].Writer() != "alice" {
		t.Fatalf("as noted: %q since %v, all %v; want alice's", w, since, d.All(root))
	}
	write("# by hand\n")
	if w, since, _ := d.DraftOf(root, "main/a.md"); len(w) != 0 || !since.IsZero() || len(d.All(root)) != 0 {
		t.Errorf("after a hand edit: %q since %v, all %v; want none", w, since, d.All(root))
	}
	write("# alice's\n")
	if gitstoreDraftWriter(&d, root, "main/a.md") != "alice" || d.All(root)["main/a.md"].Writer() != "alice" {
		t.Errorf("her text put back after readers looked: all %v; want alice's still", d.All(root))
	}
	write("# by hand\n")
	if w, _, _ := d.DraftOfHeld(root, "main/a.md"); len(w) != 0 {
		t.Errorf("held, after a hand edit: %q; want none", w)
	}
	write("# alice's\n")
	if w, _, _ := d.DraftOfHeld(root, "main/a.md"); len(w) != 0 || len(d.All(root)) != 0 {
		t.Errorf("her text put back after a held look: %q, all %v; want the note forgotten", w, d.All(root))
	}
}

// gitstoreDraftWriter: the writers DraftOf reads for rel under root,
// joined by "," (the last last).
func gitstoreDraftWriter(d *DraftMap, root, rel string) string {
	w, _, _ := d.DraftOf(root, rel)
	return strings.Join(w, ",")
}

// A read of the file that fails (here a folder in its place, as EIO or
// EMFILE would) tells no writer but an error, held or not, and forgets
// nothing: once the file reads again, the note is its writer's still.
func TestGitstoreDraftOfHeldKeepsTheNoteOnAReadError(t *testing.T) {
	t.Parallel()
	root := gitstoreMainRoot(t)
	path := filepath.Join(root, "main/a.md")
	if err := os.WriteFile(path, []byte("# alice's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var d DraftMap
	d.NoteDraft(root, "main/a.md", "alice", nil)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if w, since, err := d.DraftOfHeld(root, "main/a.md"); len(w) != 0 || !since.IsZero() || err == nil {
		t.Errorf("held, the file unreadable: %q since %v, %v; want none told and an error", w, since, err)
	}
	if w, since, err := d.DraftOf(root, "main/a.md"); len(w) != 0 || !since.IsZero() || err == nil {
		t.Errorf("the file unreadable: %q since %v, %v; want none told and an error", w, since, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# alice's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w, _, _ := d.DraftOfHeld(root, "main/a.md"); !slices.Equal(w, []string{"alice"}) {
		t.Errorf("held, the file read again: %q; want alice's (a read error is no hand edit)", w)
	}
}

// A note of a file as large as an upload may be, left by a commit that
// failed, reads it in parts, never whole. Not parallel: TotalAlloc is the
// process's.
func TestGitstoreDraftNoteOfABigFileInLittleMemory(t *testing.T) {
	root := gitstoreMainRoot(t)
	path := filepath.Join(root, "main/big.bin")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 32<<20); err != nil {
		t.Fatal(err)
	}
	var d DraftMap
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	d.NoteDraft(root, "main/big.bin", "alice", nil)
	w, _, err := d.DraftOfHeld(root, "main/big.bin")
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; err != nil || !slices.Equal(w, []string{"alice"}) || got > 4<<20 {
		t.Errorf("noted as %q, %v, with %d MiB allocated; want alice's, less than 4", w, err, got>>20)
	}
}

// A Land that fails at its commit after writing a rel of a shared draft
// keeps the set, its user joined at the end; one that only meant to
// commit the rel (Also) leaves the set as it was.
func TestGitstoreFailedCommitKeepsTheWriters(t *testing.T) {
	t.Parallel()
	hooks := storage.Hooks{Step: func(step storage.Step, l storage.Landing) error {
		if step == storage.StepCommit && !l.Draft {
			return errors.New("stopped at commit")
		}
		return nil
	}}
	st, drafts := gitLandStore(t, storagetest.Rules(), hooks, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
	ctx := context.Background()
	for _, user := range []string{"alice", "bob"} {
		for _, rel := range []string{"main/a.md", "main/b.md"} {
			if _, err := st.Land(ctx, storage.Landing{User: user, Draft: true, Writes: []storage.Write{{Rel: rel, Text: storagetest.Text("# " + user + "\n")}}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := st.Land(ctx, storage.Landing{User: "carol", Message: "m", Also: []string{"main/b.md"}, Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# carol\n")}}}); !errors.Is(err, storage.ErrNotCommitted) {
		t.Fatalf("carol's Land: %v, want not committed", err)
	}
	if a, b := gitstoreDraftWriter(drafts, st.root, "main/a.md"), gitstoreDraftWriter(drafts, st.root, "main/b.md"); a != "alice,bob,carol" || b != "alice,bob" {
		t.Errorf("after the failed commit: a.md %q, b.md %q; want alice,bob,carol and alice,bob", a, b)
	}
}

// A set handed out (DraftOf, All) is not changed by a later write that
// joins the draft, and is a copy: a caller changing it changes no note.
func TestGitstoreDraftWritersHandedOutStay(t *testing.T) {
	t.Parallel()
	root := gitstoreMainRoot(t)
	var d DraftMap
	d.NoteDraft(root, "main/a.md", "alice", nil)
	d.NoteDraft(root, "main/a.md", "bob", []string{"alice"})
	of, _, _ := d.DraftOf(root, "main/a.md")
	all := d.All(root)["main/a.md"].Writers
	d.NoteDraft(root, "main/a.md", "alice", of)
	now, _, _ := d.DraftOf(root, "main/a.md")
	d.NoteDraft(root, "main/a.md", "carol", now)
	if !slices.Equal(of, []string{"alice", "bob"}) || !slices.Equal(all, []string{"alice", "bob"}) {
		t.Errorf("handed out: %q and %q, changed by later writes; want alice,bob", of, all)
	}
	if got := gitstoreDraftWriter(&d, root, "main/a.md"); got != "bob,alice,carol" {
		t.Errorf("the set now: %q, want bob,alice,carol", got)
	}
	mine, _, _ := d.DraftOf(root, "main/a.md")
	mine[0] = "mallory"
	d.All(root)["main/a.md"].Writers[1] = "mallory"
	if got := gitstoreDraftWriter(&d, root, "main/a.md"); got != "bob,alice,carol" {
		t.Errorf("after a caller changed the sets handed out: %q, want bob,alice,carol (each a copy)", got)
	}
}

// The sets DraftOfHeld and WritersBefore hand out are copies too: a
// caller changing one changes no note.
func TestGitstoreDraftWritersHeldAndBeforeHandedOutStay(t *testing.T) {
	t.Parallel()
	root := gitstoreMainRoot(t)
	if err := os.WriteFile(filepath.Join(root, "main/a.md"), []byte("# a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var d DraftMap
	d.NoteDraft(root, "main/a.md", "alice", nil)
	d.NoteDraft(root, "main/a.md", "bob", []string{"alice"})
	held, _, _ := d.DraftOfHeld(root, "main/a.md")
	before, borne := d.WritersBefore(root, "main/a.md")
	if !slices.Equal(held, []string{"alice", "bob"}) || !borne || !slices.Equal(before, []string{"alice", "bob"}) {
		t.Fatalf("handed out: %q and %q (%v); want alice,bob both, borne out", held, before, borne)
	}
	held[0] = "mallory"
	before[1] = "mallory"
	if got := gitstoreDraftWriter(&d, root, "main/a.md"); got != "alice,bob" {
		t.Errorf("after a caller changed the sets handed out: %q, want alice,bob (each a copy)", got)
	}
}

// The writers a write joins: the note's where the file bears it out or
// can't be read (fail closed, a writer never dropped for a read error),
// none where a hand edit changed the file or nothing is noted.
func TestGitstoreWritersBeforeFailsClosed(t *testing.T) {
	t.Parallel()
	root := gitstoreMainRoot(t)
	path := filepath.Join(root, "main/a.md")
	if err := os.WriteFile(path, []byte("# alice's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var d DraftMap
	d.NoteDraft(root, "main/a.md", "alice", nil)
	if got, borne := d.WritersBefore(root, "main/a.md"); !borne || !slices.Equal(got, []string{"alice"}) {
		t.Errorf("borne out: %q, want alice", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil { // a read that fails, as EIO would
		t.Fatal(err)
	}
	if got, borne := d.WritersBefore(root, "main/a.md"); !borne || !slices.Equal(got, []string{"alice"}) {
		t.Errorf("unreadable: %q, want alice still", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# by hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, borne := d.WritersBefore(root, "main/a.md"); borne || got != nil {
		t.Errorf("after a hand edit: %q, want none", got)
	}
	if got, borne := d.WritersBefore(root, "main/b.md"); borne || got != nil {
		t.Errorf("nothing noted: %q, want none", got)
	}
}

// A Land that fails at its commit after writing a rel whose note a hand
// edit made stale leaves the rel its writer's alone: the stale note's
// writer wrote nothing of what is there.
func TestGitstoreFailedCommitOverAStaleNoteIsTheWritersAlone(t *testing.T) {
	t.Parallel()
	hooks := storage.Hooks{Step: func(step storage.Step, l storage.Landing) error {
		if step == storage.StepCommit && !l.Draft {
			return errors.New("stopped at commit")
		}
		return nil
	}}
	st, drafts := gitLandStore(t, storagetest.Rules(), hooks, map[string]string{"main/a.md": "# A\n"})
	ctx := context.Background()
	if _, err := st.Land(ctx, storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# bob\n")}}}); err != nil {
		t.Fatal(err)
	}
	historyGitWrite(t, st.root, "main/a.md", "# by hand\n")
	if _, err := st.Land(ctx, storage.Landing{User: "alice", Message: "m", Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# alice\n")}}}); !errors.Is(err, storage.ErrNotCommitted) {
		t.Fatalf("alice's Land: %v, want not committed", err)
	}
	if got := gitstoreDraftWriter(drafts, st.root, "main/a.md"); got != "alice" {
		t.Errorf("after the failed commit over a stale note: %q, want alice alone", got)
	}
}

// gitstoreMainRoot: a new folder holding the main space's folder, where a
// draft map's test puts the files it notes by hand.
func gitstoreMainRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "main"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}
