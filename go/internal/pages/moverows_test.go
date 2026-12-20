package pages

// The history rows of a move across stores, per reader (docs/spec/
// rendering.md, What a commit says to whom): who sees both sides reads a
// rename, from the old name to the new, in each store's row; who sees
// one side reads that side's words alone, no name of the other.

import (
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// moveRowsNewest: the newest row of the page path's history as user
// reads it, and its label; "" where they read none.
func moveRowsNewest(t *testing.T, pg *Pages, user, path string) (msg, label string) {
	t.Helper()
	log, err := pg.PageLog(access.AsUser(user), filepath.Join(pg.Cfg.Data, filepath.FromSlash(path)))
	if err != nil {
		t.Fatalf("PageLog(%s, %s): %v", user, path, err)
	}
	if len(log) == 0 {
		return "", ""
	}
	return log[0].Msg, history.VersionLabel(log[0], log)
}

// A page moved from main to dev by alice: alice, who reads both, reads
// a rename at the old name and at the new; bob, who reads main alone,
// reads at the old name that it moved to another space, and no word of
// dev. A page moved from alice's home into main: bob reads at the new
// name that it moved in, no word of alice's home. A commit's part told
// to a reader who doesn't see all of it says the same per reader.
func TestMoveRowPerReader(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n", "~/alice/home/p": "# P\n"})
	ph, alice := sharedtest.HoldPages(t, pg), access.AsUser("alice")
	for _, r := range [][2]string{{"main/a", "dev/a"}, {"~/alice/home/p", "main/p"}} {
		if _, _, err := pg.RenamePageOp(ph, alice, r[0], r[1], "", yesTo(pg, alice, r[0], r[1])); err != nil {
			t.Fatalf("rename %s: %v", r[0], err)
		}
	}
	for _, c := range []struct {
		user, path, label string
		hidden            string // a name the row must not hold
	}{
		{"alice", "main/a.md", "Renamed to “dev/a”", ""},
		{"alice", "dev/a.md", "Renamed from “main/a”", ""},
		{"bob", "main/a.md", "Moved to another space", "dev/"},
		{"bob", "dev/a.md", "", ""},
		{"alice", "main/p.md", "Renamed from “~/alice/home/p”", ""},
		{"alice", "~/alice/home/p.md", "Renamed to “main/p”", ""},
		{"bob", "main/p.md", commitwords.MovedInMessage, "alice/home"},
	} {
		msg, label := moveRowsNewest(t, pg, c.user, c.path)
		if label != c.label || c.hidden != "" && strings.Contains(msg, c.hidden) {
			t.Errorf("%s reads %s's newest row %q (%q), want %q without %q", c.user, c.path, label, msg, c.label, c.hidden)
		}
	}
	// main's part, told to one who doesn't see a file beside it.
	mainLog, err := pg.PageLog(access.AsUser("alice"), filepath.Join(pg.Cfg.Data, "main", "a.md"))
	if err != nil || len(mainLog) == 0 {
		t.Fatal(err)
	}
	e := mainLog[0]
	split := history.CommitSplit{Seen: []history.FileChange{{Path: "main/a.md", Kind: 'D'}}, Hidden: []history.FileChange{{Path: "main/hidden.md", Kind: 'M'}}}
	for user, want := range map[string]string{
		"alice": commitwords.PageRenamed.Say("main/a", "dev/a"),
		"bob":   commitwords.PageMovedOut.Say("main/a"),
	} {
		m := history.CommitMarkOfMessage(movedAcrossHeadOf(t, pg, "main", e.Sha))
		if got := pg.CommitSaid(access.AsUser(user), e.Sha, e.Msg, &m, split, nil, &Renames{}); !strings.HasPrefix(got, want) || m.Move == "" {
			t.Errorf("%s told main's part %q, mark %+v; want %q, the move's id kept", user, got, m, want)
		}
	}
}

// movedAcrossHeadOf: the whole message of the version v of the store key.
func movedAcrossHeadOf(t *testing.T, pg *Pages, key storage.StoreKey, v storage.VersionAt) string {
	t.Helper()
	h, err := pg.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	var msg string
	if err := h.Changes(t.Context(), []storage.Version{v.ID}, storage.ChangesAsk{}, func(c storage.Change) bool {
		msg = c.Message
		return false
	}); err != nil {
		t.Fatal(err)
	}
	return msg
}
