package mcp

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// sqlMsgNewest: the short id of the newest version of the page rel in
// alice's history.
func sqlMsgNewest(t *testing.T, tl *Tools, rel string) string {
	t.Helper()
	log, err := tl.wk.Pages.PageLog(access.AsUser("alice"), false, filepath.Join(tl.wk.Store.Cfg.Data, filepath.FromSlash(rel)))
	if err != nil || len(log) == 0 {
		t.Fatalf("%s's history: %v, %d rows", rel, err, len(log))
	}
	return log[0].Sha.ID.Short()
}

// On SQLite, where a commit's words are stored as written, MCP's history
// hides per reader what they don't see, in the whole wiki's rows, a
// page's rows and a version's diff: bob, in main alone, reads no name of
// dev in the move of main/a into it, carol, in dev, no name of alice's
// home in a summary; alice, who sees all, reads each commit as written.
func TestOnSQLiteHistoryHidesWhatTheReaderDoesntSee(t *testing.T) {
	_, tl := mcpOnSQLite(t, nil)
	wikitest.WithGroups(t, tl.wk, nil, "alice:dev", "bob", "carol:dev")
	alice := access.AsUser("alice")
	for _, slug := range []string{"main/a", "dev/x"} {
		if out, err := writeHeld(tl, (*Tools).writePage, storeReadsArgs("slug", slug, "content", "# P\n"), "", alice); err != nil {
			t.Fatalf("write_page %s: %v (%s)", slug, err, out)
		}
	}
	var ask *shared.AskError
	if _, _, err := tl.wk.Pages.CheckRename(alice, "main/a", "dev/a", ""); !errors.As(err, &ask) {
		t.Fatalf("the move asks nothing: %v", err)
	}
	var err error
	tl.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, _, err = tl.wk.Pages.RenamePageOp(ph, alice, "main/a", "dev/a", "", ask.Digest()); err == nil {
			_, _, _, err = tl.wk.Pages.ChangePageOp(ph, alice, "dev/x", "Replace", ": from ~/alice/home/salary", func(string) (string, error) { return "# X\n\nTwo.\n", nil })
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	moved, summed := "Rename main/a to dev/a", "Replace dev/x: from ~/alice/home/salary"
	mv, ed := sqlMsgNewest(t, tl, "dev/a.md"), sqlMsgNewest(t, tl, "dev/x.md")
	for _, c := range []struct {
		user   string
		args   []string
		want   string // a word the answer holds ("": none asked)
		hidden string // a word it must not hold ("": none)
	}{
		{"alice", nil, moved, ""},
		{"alice", nil, summed, ""},
		{"alice", []string{"slug", "dev/a"}, moved, ""},
		{"alice", []string{"slug", "dev/x", "version", ed}, summed, ""},
		{"bob", nil, "", "dev/a"},
		{"bob", []string{"slug", "main/a"}, "", "dev/a"},
		{"bob", []string{"slug", "main/a", "version", mv}, "", "dev/a"},
		{"carol", nil, "", "~/alice"},
		{"carol", nil, "", "salary"},
		{"carol", []string{"slug", "dev/x"}, "", "salary"},
		{"carol", []string{"slug", "dev/x", "version", ed}, "", "salary"},
	} {
		out, err := tl.history(storeReadsArgs(c.args...), "", access.AsUser(c.user))
		if err != nil || !strings.Contains(out, c.want) || c.hidden != "" && strings.Contains(out, c.hidden) {
			t.Errorf("%s's history %q: %v, want %q, not %q in\n%s", c.user, c.args, err, c.want, c.hidden, out)
		}
	}
}
