package store

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// On git a rel's Draft is its note's writer and time, read at once, the
// zero Unversioned where none is noted; once the file holds what the
// noted write didn't leave (a hand edit after it), the note is no one's
// draft (Draft, Writer and Drafts say none), left out by them and
// forgotten by ForgettingDraft alone. Not parallel: it sets the opener to git's (the process's).
func TestAGitDraftIsItsNoteWhileTheFileBearsItOut(t *testing.T) {
	setAlone(t, &openStore, nil)
	st := startedStore(t, map[string]string{"main/p": "# P\n"})
	st.Cfg.Caps.History = true
	path := filepath.Join(st.Cfg.Data, "main", "p.md")
	st.NoteDraft(path, "alice")
	if d, err := st.Draft("main/p.md"); err != nil || d.Rel != "main/p.md" || d.Writer() != "alice" || d.Since.IsZero() {
		t.Errorf("p's draft: %+v, %v; want alice's, with its time", d, err)
	}
	if d, err := st.Draft("main/q.md"); err != nil || !reflect.DeepEqual(d, storage.Unversioned{}) {
		t.Errorf("a draft none noted: %+v, %v; want the zero one", d, err)
	}
	if err := os.WriteFile(path, []byte("# P\n\nby hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ds, err := st.Drafts(); err != nil || len(ds) != 0 {
		t.Errorf("drafts after a hand edit: %v, %v; want none", ds, err)
	}
	if w, err := st.Writer("main/p.md"); w != "" || err != nil {
		t.Errorf("p's writer after a hand edit: %q, %v; want none", w, err)
	}
	put := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("# P\n")
	if w, err := st.Writer("main/p.md"); w != "alice" || err != nil {
		t.Errorf("p's writer, its text put back after a Writer: %q, %v; want alice, the note left out, not forgotten", w, err)
	}
	put("# P\n\nby hand\n")
	if d, err := st.ForgettingDraft("main/p.md"); !reflect.DeepEqual(d, storage.Unversioned{}) || err != nil {
		t.Errorf("p's forgetting draft after a hand edit: %+v, %v; want none", d, err)
	}
	put("# P\n")
	if w, err := st.Writer("main/p.md"); w != "" || err != nil {
		t.Errorf("p's writer, its text put back after ForgettingDraft: %q, %v; want none, the note forgotten", w, err)
	}
}

// A Land committing alice's draft along (Also) while the file no longer
// bears her note out, then its failed commit (KeepDraft, which reads
// the map then): Draft and Writer, as a reader without the pages lock
// reads them (the page view, the editor's poll) between the two, forget
// no note, so KeepDraft keeps alice's and notes no bob; her text put
// back is hers again. Without that read too.
// Not parallel: it sets the opener to git's.
func TestAnUnlockedDraftReadLeavesTheNoteForKeepDraft(t *testing.T) {
	setAlone(t, &openStore, nil)
	for _, read := range []bool{false, true} {
		st := startedStore(t, map[string]string{"main/p": "# P\n"})
		st.Cfg.Caps.History = true
		path := filepath.Join(st.Cfg.Data, "main", "p.md")
		put := func(text string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		put("# P\n\nalice typed\n")
		st.NoteDraft(path, "alice")
		put("# P\n\nalice typed\n\nby hand\n")
		if read {
			if w, err := st.Writer("main/p.md"); w != "" || err != nil {
				t.Fatalf("writer mid-Land: %q, %v; want none told", w, err)
			}
			if d, err := st.Draft("main/p.md"); !reflect.DeepEqual(d, storage.Unversioned{}) || err != nil {
				t.Fatalf("draft mid-Land: %+v, %v; want none told", d, err)
			}
		}
		gitStoreMain(st).drafts.KeepDraft(gitStoreMain(st).dir(), "p.md", "bob") // bob's failed commit's keepDrafts
		put("# P\n\nalice typed\n")
		if d, err := st.Draft("main/p.md"); err != nil || !slices.Equal(d.Writers, []string{"alice"}) {
			t.Errorf("read mid-Land %v: writers after bob's failed Land, alice's text put back: %q, %v; want alice alone", read, d.Writers, err)
		}
	}
}
