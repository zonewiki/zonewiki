package pages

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
	cn := testPages(t, nil)
	cn.Cfg.Caps.History = true
	cn.PageStore() // opened before the drafts are noted, as the wiki does
	for rel, user := range map[string]string{"b.md": "bob", "a.md": "bob", "own.md": "alice", "out.md": "carol"} {
		x1Draft(t, cn, rel, user)
	}
	got, err := cn.OthersDrafts(access.Asker{Name: "alice"}, func(rel string) bool { return rel != "out.md" })
	if want := []string{"a.md", "b.md"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("others' drafts: %q, %v; want %q", got, err, want)
	}
	drafts, err := cn.Writers()
	if err != nil {
		t.Fatal(err)
	}
	drafts["a.md"] = "alice"
	delete(drafts, "b.md")
	if a, b := draftWriterOf(cn, filepath.Join(cn.Cfg.Data, "a.md")), draftWriterOf(cn, filepath.Join(cn.Cfg.Data, "b.md")); a != "bob" || b != "bob" {
		t.Errorf("a change to the copy changed the drafts: a.md %q, b.md %q", a, b)
	}
}
