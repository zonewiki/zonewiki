package content

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
)

// sqlMsgWiki: SQLite on the new paths, alice and carol in dev, bob in
// main alone; alice renames main/a to dev/a and main/b to main/c, and
// changes dev/x with a summary naming a page of her home. Each commit's
// words as it was written.
func sqlMsgWiki(t *testing.T) (*Content, []string) {
	t.Helper()
	cn := writersOnSQLite(t)
	if err := cn.StartFolder(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob", "carol:dev")
	for _, rel := range []string{"main/a.md", "main/b.md", "dev/x.md"} {
		accesstest.LandEdit(t, cn.Access, "alice", rel, "# P\n", false)
	}
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	for _, r := range [][2]string{{"main/a", "dev/a"}, {"main/b", "main/c"}} {
		if _, _, err := cn.RenamePageOp(ph, alice, r[0], r[1], "", yesTo(cn, alice, r[0], r[1])); err != nil {
			t.Fatalf("rename %s: %v", r[0], err)
		}
	}
	if _, _, _, err := cn.ChangePageOp(ph, alice, "dev/x", "Replace", ": from ~/alice/home/salary", false, func(string) (string, error) { return "# X\n\nTwo.\n", nil }); err != nil {
		t.Fatal(err)
	}
	return cn, []string{"Rename main/a to dev/a", "Rename main/b to main/c", "Replace dev/x: from ~/alice/home/salary"}
}

// On SQLite, where a commit's words are stored as written, Changes (and
// MCP's history of the whole wiki, WikiChanges) hides per reader what
// they don't see: bob, in main alone, reads no name of dev in the move
// from main into it, carol, in dev, no name of alice's home in a summary;
// alice, who sees all, reads every commit as written, and so does each
// reader a commit within main.
func TestOnSQLiteChangesHideWhatTheReaderDoesntSee(t *testing.T) {
	cn, said := sqlMsgWiki(t)
	msgs := func(user string) string {
		var all []string
		for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser(user), history.ChangesOf{}, 20)) {
			all = append(all, e.Msg)
		}
		return strings.Join(all, "\n")
	}
	if got := msgs("alice"); !sqlMsgHoldsAll(got, said) {
		t.Errorf("alice reads %q, want each of %q", got, said)
	}
	for _, c := range []struct{ user, hidden string }{{"bob", "dev/"}, {"carol", "~/alice"}, {"carol", "salary"}} {
		got := msgs(c.user)
		if strings.Contains(got, c.hidden) {
			t.Errorf("%s reads %q, naming %q", c.user, got, c.hidden)
		}
		if !strings.Contains(got, said[1]) {
			t.Errorf("%s reads %q, want %q", c.user, got, said[1])
		}
	}
}

// sqlMsgHoldsAll: each of lines is a line of text.
func sqlMsgHoldsAll(text string, lines []string) bool {
	for _, l := range lines {
		if !strings.Contains("\n"+text+"\n", "\n"+l+"\n") {
			return false
		}
	}
	return true
}
