package gitstore

import (
	"context"
	"errors"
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
	if err := draft("bob", "# B\n", storage.Stamp{}); !errors.Is(err, storage.ErrChanged) || drafts.DraftAuthor("a.md") != "" {
		t.Errorf("refused: %v, drafts %v; want ErrChanged, nothing noted", err, drafts.All(st.root))
	}
	st.failAt = func(what, _ string) error { return errors.New("the disk refused " + what) }
	if err := draft("bob", "# B\n", at); err == nil || pagefiles.WrittenAnyway(err) || drafts.DraftAuthor("a.md") != "" {
		t.Errorf("not placed: %v, drafts %v; want the write's error, nothing noted", err, drafts.All(st.root))
	}
	st.failAt, stop = nil, true
	if err := draft("bob", "# B\n", at); !errors.Is(err, storage.ErrNotCommitted) || drafts.DraftAuthor("a.md") != "bob" {
		t.Errorf("stopped at sync: %v, drafts %v; want not committed, bob's", err, drafts.All(st.root))
	}
	stop = false
	_, at, _ = st.Read(ctx, "a")
	if err := draft("carol", "# C\n", at); err != nil || drafts.DraftAuthor("a.md") != "carol" {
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
		drafts.DraftAuthor("a.md") != "bob" || drafts.DraftAuthor("b.md") != "carol" ||
		!drafts.All(st.root)["a.md"].Since.Equal(bobs) || drafts.All(st.root)["b.md"].Since.Before(bobs) {
		t.Errorf("a commit stopped: %v, drafts %v; want a.md still bob's since his draft, b.md carol's since the failed commit", err, drafts.All(st.root))
	}
	stop = false
	d, err := st.Land(ctx, storage.Landing{User: "bob", Message: "Save a", Also: []string{"a.md"}})
	if err != nil || len(d.Changed) != 1 || d.Changed[0] != "a.md" || drafts.DraftAuthor("a.md") != "" || drafts.DraftAuthor("b.md") != "carol" {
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
	d.NoteDraft("a.md", "alice", "") // no file: a removal's note, borne out while none is there
	all := d.All(root)
	all["b.md"] = storage.Unversioned{Rel: "b.md", Writer: "bob"}
	if a := all["a.md"]; d.DraftAuthor("a.md") != "alice" || d.DraftAuthor("b.md") != "" || a.Rel != "a.md" || a.Writer != "alice" ||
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
		Expect: []storage.Expect{{Rel: "n/b.md"}}}); err != nil || d.DraftAuthor("n/b.md") != "bob" {
		t.Errorf("a synced draft: %v, drafts %v", err, d.All(root))
	}
}
