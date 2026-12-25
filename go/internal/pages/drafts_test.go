package pages

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// The drafts another user left are the ones committed in their name
// first: never the asker's own, only those in what the write takes, in
// order; and a copy of the drafts read is no way to change who wrote one.
func TestOthersDraftsAreOthersAndACopy(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	storetest.GitOn(t, cn.Store)
	cn.PageStore() // opened before the drafts are noted, as the wiki does
	for rel, user := range map[string]string{"main/b.md": "bob", "main/a.md": "bob", "main/own.md": "alice", "main/out.md": "carol"} {
		x1Draft(t, cn, rel, user)
	}
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	got, unasked, err := cn.pendingFirst(sharedtest.HoldPages(t, cn), access.Asker{Name: "alice"}, []string{at("main/b.md"), at("main/own.md")}, []string{at("main/a.md"), at("main/b.md")})
	if want := map[string]string{"main/a.md": "bob", "main/b.md": "bob"}; err != nil || len(unasked) > 0 || !maps.Equal(got.drafts, want) || len(got.unknown) > 0 {
		t.Errorf("others' drafts: %+v, unasked %q, %v; want %q", got, unasked, err, want)
	}
	drafts, err := cn.Writers()
	if err != nil {
		t.Fatal(err)
	}
	drafts["main/a.md"] = "alice"
	delete(drafts, "main/b.md")
	if a, b := draftWriterOf(cn, filepath.Join(cn.Cfg.Data, "main/a.md")), draftWriterOf(cn, filepath.Join(cn.Cfg.Data, "main/b.md")); a != "bob" || b != "bob" {
		t.Errorf("a change to the copy changed the drafts: a.md %q, b.md %q", a, b)
	}
}

// A draft is ticks alone where it differs from the page's newest version
// by checkboxes ticked or unticked and nothing else: a word typed beside
// a tick makes it typing, the version's own text, a page never in a
// version or one taken away nothing, and a file not a page is no tick.
func TestDraftOnlyTicksAgainstTheNewestVersion(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	versionsTestWrite(t, cn, "main/a.md", "# A\n\n- [ ] one\n- [x] two <!--d:2026-12-01T10:00:00-->\n", "Create a")
	for _, c := range []struct {
		name, rel, text string
		want            bool
	}{
		{"as the version has it", "main/a.md", "# A\n\n- [ ] one\n- [x] two <!--d:2026-12-01T10:00:00-->\n", false},
		{"ticked and unticked", "main/a.md", "# A\n\n- [x] one <!--d:2026-12-17T09:00:00-->\n- [ ] two\n", true},
		{"ticked, and a word typed", "main/a.md", "# A\n\n- [x] one more <!--d:2026-12-17T09:00:00-->\n- [ ] two\n", false},
		{"never in a version", "main/new.md", "# New\n\n- [x] one\n", false},
		{"not a page (no draft written)", layouttest.Uploads(layouttest.Main, "list.txt"), "", false},
	} {
		if c.text != "" {
			accesstest.LandDraft(t, cn.Access, "alice", c.rel, c.text)
		}
		if got, err := cn.DraftOnlyTicks(c.rel); got != c.want || err != nil {
			t.Errorf("%s: %v, %v; want %v", c.name, got, err, c.want)
		}
	}
}

// Where the history or the page can't be read, whether a draft is ticks
// alone is an error, never "typing" or "ticks" in its place: a folder
// where the page's file is, a HEAD git can't follow.
func TestDraftOnlyTicksFailsWhereItCantRead(t *testing.T) {
	storeOnDiskOnly(t, "a page file and a .git/HEAD on disk made unreadable")
	t.Parallel()
	cn := importOpContent(t)
	versionsTestWrite(t, cn, "main/a.md", "# A\n\n- [ ] one\n", "Create a")
	accesstest.LandDraft(t, cn.Access, "alice", "main/a.md", "# A\n\n- [x] one <!--d:2026-12-17T09:00:00-->\n")
	page, head := filepath.Join(cn.Cfg.Data, "main/a.md"), filepath.Join(cn.Cfg.Data, "main", ".git", "HEAD")
	was, err := os.ReadFile(head)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name        string
		break_, fix func() error
	}{
		{"a folder at the page's file", func() error {
			if err := os.Rename(page, page+".kept"); err != nil {
				return err
			}
			return os.Mkdir(page, 0o755)
		}, func() error {
			if err := os.Remove(page); err != nil {
				return err
			}
			return os.Rename(page+".kept", page)
		}},
		{"HEAD broken", func() error { return os.WriteFile(head, []byte("ref: refs/heads/no such\x00\n"), 0o644) }, func() error { return os.WriteFile(head, was, 0o644) }},
	} {
		if err := c.break_(); err != nil {
			t.Fatal(err)
		}
		if got, err := cn.DraftOnlyTicks("main/a.md"); err == nil {
			t.Errorf("%s: %v and no error", c.name, got)
		}
		if err := c.fix(); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := cn.DraftOnlyTicks("main/a.md"); !got || err != nil {
		t.Errorf("read again: %v, %v; want ticks alone", got, err)
	}
}
