package store

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
)

// On git a rel's Draft is its note's writer and time, read at once, the
// zero Unversioned where none is noted; once the file holds what the
// noted write didn't leave (a hand edit after it), the note is no one's
// draft (Draft, Writer and Drafts say none) and is forgotten. Not
// parallel: it sets the opener to git's (the process's).
func TestAGitDraftIsItsNoteWhileTheFileBearsItOut(t *testing.T) {
	set(t, &openStore, nil)
	st := testStore(t, map[string]string{"p": "# P\n"})
	st.Cfg.Caps.History = true
	path := filepath.Join(st.Cfg.Data, "p.md")
	st.NoteDraft(path, "alice")
	if d, err := st.Draft("p.md"); err != nil || d.Rel != "p.md" || d.Writer != "alice" || d.Since.IsZero() {
		t.Errorf("p's draft: %+v, %v; want alice's, with its time", d, err)
	}
	if d, err := st.Draft("q.md"); err != nil || d != (storage.Unversioned{}) {
		t.Errorf("a draft none noted: %+v, %v; want the zero one", d, err)
	}
	if err := os.WriteFile(path, []byte("# P\n\nby hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ds, err := st.Drafts(); err != nil || len(ds) != 0 {
		t.Errorf("drafts after a hand edit: %v, %v; want none", ds, err)
	}
	if w, err := st.Writer("p.md"); w != "" || err != nil {
		t.Errorf("p's writer after a hand edit: %q, %v; want none", w, err)
	}
	if err := os.WriteFile(path, []byte("# P\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w, err := st.Writer("p.md"); w != "" || err != nil {
		t.Errorf("p's writer, its text put back: %q, %v; want none, the note forgotten", w, err)
	}
}
