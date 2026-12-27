package pages

// The history rows of a move across stores, per reader (docs/spec/
// rendering.md, What a commit says to whom): who sees both sides reads a
// rename, from the old name to the new, in each store's row; who sees
// one side reads that side's words alone, no name of the other.

import (
	"encoding/json"
	"os"
	"os/exec"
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
	log, err := pg.PageLog(access.AsUser(user), false, filepath.Join(pg.Cfg.Data, filepath.FromSlash(path)))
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
		{"alice", "main/a.md", "Moved to “dev/a”", ""},
		{"alice", "dev/a.md", "Moved from “main/a”", ""},
		{"bob", "main/a.md", "Moved to another space", "dev/"},
		{"bob", "dev/a.md", "", ""},
		{"alice", "main/p.md", "Moved from “~/alice/home/p”", ""},
		{"alice", "~/alice/home/p.md", "Moved to “main/p”", ""},
		{"bob", "main/p.md", commitwords.MovedInMessage, "alice/home"},
	} {
		msg, label := moveRowsNewest(t, pg, c.user, c.path)
		if label != c.label || c.hidden != "" && strings.Contains(msg, c.hidden) {
			t.Errorf("%s reads %s's newest row %q (%q), want %q without %q", c.user, c.path, label, msg, c.label, c.hidden)
		}
	}
	// main's part, told to one who doesn't see a file beside it.
	mainLog, err := pg.PageLog(access.AsUser("alice"), false, filepath.Join(pg.Cfg.Data, "main", "a.md"))
	if err != nil || len(mainLog) == 0 {
		t.Fatal(err)
	}
	e := mainLog[0]
	split := history.CommitSplit{Seen: []history.FileChange{{Path: "main/a.md", Kind: 'D'}}, Hidden: []history.FileChange{{Path: "main/hidden.md", Kind: 'M'}}}
	for user, want := range map[string]string{
		"alice": commitwords.PageMovedTo.Words("dev/a"),
		"bob":   commitwords.PageMovedOut.Words("main/a"),
	} {
		m := history.CommitMarkOfMessage(movedAcrossHeadOf(t, pg, "main", e.Sha))
		if got := pg.CommitSaid(access.AsUser(user), pg.ShownAt(pg.PastSeer(access.AsUser(user)), false), e.Sha, e.Msg, &m, split, nil, &Renames{}, pg.ListsUnsaid(access.AsUser(user), false)); !strings.HasPrefix(got, want) || m.Move == "" {
			t.Errorf("%s told main's part %q, mark %+v; want %q, the move's id kept", user, got, m, want)
		}
	}
}

// The summary of a move whose both sides its reader sees goes with it
// where it names a page sharing mode hides, and stays otherwise.
func TestMoveRowSummaryInSharingMode(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n"})
	moveRowsMoveA(t, pg)
	pg.Settings().NoshareFolder = []string{"main/secret/"}
	alice := access.AsUser("alice")
	log, err := pg.PageLog(alice, true, filepath.Join(pg.Cfg.Data, "dev", "a.md"))
	if err != nil || len(log) == 0 {
		t.Fatalf("dev/a's history: %v, %v", log, err)
	}
	e, moved := log[0], commitwords.PageMovedFrom.Words("main/a")
	split := history.CommitSplit{Seen: []history.FileChange{{Path: "dev/a.md", Kind: 'A'}}}
	for _, c := range []struct {
		summary, want string
		sharing       bool
	}{
		{": from main/secret/plan", moved + ": from main/secret/plan", false},
		{": from main/secret/plan", moved, true},
		{": for the team", moved + ": for the team", true},
	} {
		m := history.CommitMarkOfMessage(movedAcrossHeadOf(t, pg, "dev", e.Sha))
		msg := commitwords.PageMovedHere.Words("dev/a") + c.summary
		if got := pg.CommitSaid(alice, pg.ShownAt(pg.PastSeer(alice), c.sharing), e.Sha, msg, &m, split, nil, &Renames{}, pg.ListsUnsaid(alice, c.sharing)); got != c.want {
			t.Errorf("sharing %v: %q reads %q, want %q", c.sharing, msg, got, c.want)
		}
	}
}

// The row of each side links to the other where its reader sees both:
// main's to the new page, dev's to the old name; bob, who
// sees main alone, gets no link.
func TestMoveRowLinksTheOtherSide(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n"})
	moveRowsMoveA(t, pg)
	for _, c := range []struct {
		user, path string
		want       history.MovedAcross
	}{
		{"alice", "main/a.md", history.MovedAcross{Slug: "dev/a", Away: true}},
		{"alice", "dev/a.md", history.MovedAcross{Slug: "main/a"}},
		{"bob", "main/a.md", history.MovedAcross{}},
	} {
		log, err := pg.PageLog(access.AsUser(c.user), false, filepath.Join(pg.Cfg.Data, filepath.FromSlash(c.path)))
		if err != nil || len(log) == 0 {
			t.Fatalf("PageLog(%s, %s): %v", c.user, c.path, err)
		}
		if got := log[0].Across; got != c.want {
			t.Errorf("%s's newest row of %s links %+v, want %+v", c.user, c.path, got, c.want)
		}
	}
}

// moveRowsMoveA: alice moves main/a to dev/a; the move's id.
func moveRowsMoveA(t *testing.T, pg *Pages) string {
	t.Helper()
	alice := access.AsUser("alice")
	if _, _, err := pg.RenamePageOp(sharedtest.HoldPages(t, pg), alice, "main/a", "dev/a", "", yesTo(pg, alice, "main/a", "dev/a")); err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(movedAcrossTrailer(movedAcrossHead(t, pg, "dev")), "Zone-Move: ")
}

// A pairing missing, one that doesn't parse, and one whose other side
// has no version: alice, who sees both sides, reads the side's own
// words, no name of the other and no link (fail-closed).
func TestMoveRowOneSidedWithoutPairing(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(path string) error
		sides []string // the pages whose rows read one-sided
	}{
		"missing":                  {func(path string) error { return os.Remove(path) }, []string{"main/a.md", "dev/a.md"}},
		"corrupt":                  {func(path string) error { return os.WriteFile(path, []byte("{\"id\":"), 0o600) }, []string{"main/a.md", "dev/a.md"}},
		"no version of dev's side": {func(path string) error { return moveRowsPairingEdit(path, "to", "") }, []string{"main/a.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n"})
			id := moveRowsMoveA(t, pg)
			if err := c.spoil(pg.StatePath("moves", id+".json")); err != nil {
				t.Fatal(err)
			}
			want := map[string][2]string{"main/a.md": {"Moved to another space", "dev/"}, "dev/a.md": {commitwords.MovedInMessage, "main/"}}
			for _, path := range c.sides {
				log, err := pg.PageLog(access.AsUser("alice"), false, filepath.Join(pg.Cfg.Data, filepath.FromSlash(path)))
				if err != nil || len(log) == 0 {
					t.Fatalf("PageLog(%s): %v", path, err)
				}
				label := history.VersionLabel(log[0], log)
				if label != want[path][0] || strings.Contains(log[0].Msg, want[path][1]) || log[0].Across != (history.MovedAcross{}) {
					t.Errorf("alice reads %s's newest row %q (%q, link %+v), want %q without %q", path, label, log[0].Msg, log[0].Across, want[path][0], want[path][1])
				}
			}
		})
	}
}

// A side noted without a version (dev's) matches only the move's own
// commit there: a later commit in dev carrying the move's id and words
// (a later round's part) that edits dev/a is no part of the move to
// alice: read as written, no rename from main/a, no link; the move's
// row still as the move.
func TestMoveRowLaterCommitWithTheIDIsAnEdit(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n"})
	id := moveRowsMoveA(t, pg)
	if err := moveRowsPairingEdit(pg.StatePath("moves", id+".json"), "to", ""); err != nil {
		t.Fatal(err)
	}
	dev := filepath.Join(pg.Cfg.Data, "dev")
	if err := os.WriteFile(filepath.Join(dev, "a.md"), []byte("# A\n\nmore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dev, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qam", commitwords.PageMovedHere.Words("dev/a")+"\n\nZone-Move: "+id).CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
	log, err := pg.PageLog(access.AsUser("alice"), false, filepath.Join(dev, "a.md"))
	if err != nil || len(log) < 2 {
		t.Fatalf("PageLog: %v, %d rows", err, len(log))
	}
	if got := history.VersionLabel(log[0], log); strings.Contains(got+log[0].Msg, "main/a") || log[0].Across != (history.MovedAcross{}) {
		t.Errorf("the later commit reads %q (%q, link %+v), want no word of main/a", got, log[0].Msg, log[0].Across)
	}
	if got := history.VersionLabel(log[1], log); got != "Moved from “main/a”" {
		t.Errorf("the move's row reads %q, want Moved from “main/a”", got)
	}
}

// moveRowsPairingEdit: the pairing file path with its side's version
// set to version.
func moveRowsPairingEdit(path, side, version string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var p map[string]any
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	p[side].(map[string]any)["version"] = version
	if b, err = json.Marshal(p); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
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

// A folder of two pages moved from main to dev by alice, who sees both:
// each page's row in each store says the number moved, no name of the
// other side and no link (a row links one page alone).
func TestMoveRowFolderSaysHowManyNoLink(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/notes/n": "# N\n", "main/notes/m": "# M\n"})
	alice := access.AsUser("alice")
	if _, _, _, err := pg.MoveFolderOp(sharedtest.HoldPages(t, pg), alice, "main/notes", "dev/notes", "", folderYes(pg, alice, "main/notes", "dev/notes")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"main/notes/n.md", "dev/notes/n.md", "main/notes/m.md", "dev/notes/m.md"} {
		log, err := pg.PageLog(alice, false, filepath.Join(pg.Cfg.Data, filepath.FromSlash(path)))
		if err != nil || len(log) == 0 {
			t.Fatalf("PageLog(alice, %s): %v", path, err)
		}
		if label := history.VersionLabel(log[0], log); label != "Move 2 pages" || log[0].Across != (history.MovedAcross{}) {
			t.Errorf("alice reads %s's newest row %q (%q), link %+v; want \"Move 2 pages\", no link", path, label, log[0].Msg, log[0].Across)
		}
	}
}

// In sharing mode a page's History names no page that isn't shared: alice
// renamed main/a, tagged noshare, to main/b in one store; sharing her
// screen she reads at main/a the words of one who doesn't see main/b,
// no name of it; without sharing, the rename.
func TestMoveRowSharingRenameToNosharePage(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/a": "---\ntags: [noshare]\n---\n# A\n"})
	alice := access.AsUser("alice")
	if _, _, err := pg.RenamePageOp(sharedtest.HoldPages(t, pg), alice, "main/a", "main/b", "", yesTo(pg, alice, "main/a", "main/b")); err != nil {
		t.Fatal(err)
	}
	for _, sharing := range []bool{false, true} {
		log, err := pg.PageLog(alice, sharing, filepath.Join(pg.Cfg.Data, "main", "a.md"))
		if err != nil || len(log) == 0 {
			t.Fatalf("PageLog(alice, %v, main/a.md): %v", sharing, err)
		}
		if names := strings.Contains(log[0].Msg, "main/b"); names == sharing {
			t.Errorf("alice, sharing %v, reads main/a's newest row %q (%q)", sharing, history.VersionLabel(log[0], log), log[0].Msg)
		}
	}
}
