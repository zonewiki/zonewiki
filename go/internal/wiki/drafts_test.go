package wiki

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
)

// The drafts another user left are the ones committed in their name
// first: never the asker's own, only those in what the write takes, in
// order; and a copy of the drafts read is no way to change who wrote one.
func TestOthersDraftsAreOthersAndACopy(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	for rel, user := range map[string]string{"b.md": "bob", "a.md": "bob", "own.md": "alice", "out.md": "carol"} {
		wk.NoteDraft(filepath.Join(wk.Cfg.Data, rel), user)
	}
	got := wk.OthersDrafts(access.Asker{Name: "alice"}, func(rel string) bool { return rel != "out.md" })
	if want := []string{"a.md", "b.md"}; !slices.Equal(got, want) {
		t.Errorf("others' drafts: %q, want %q", got, want)
	}
	drafts := wk.Drafts()
	drafts["a.md"] = "alice"
	delete(drafts, "b.md")
	if a, b := wk.DraftAuthor(filepath.Join(wk.Cfg.Data, "a.md")), wk.DraftAuthor(filepath.Join(wk.Cfg.Data, "b.md")); a != "bob" || b != "bob" {
		t.Errorf("a change to the copy changed the drafts: a.md %q, b.md %q", a, b)
	}
}
