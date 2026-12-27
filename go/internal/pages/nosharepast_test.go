package pages

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/shared/sharedtest"
)

// nosharePastLogs: alice's log of the page rel without sharing mode and
// in it, the settings hiding the folders.
func nosharePastLogs(t *testing.T, cn *Pages, rel string, folders ...string) (open, sharing []history.GitEntry) {
	t.Helper()
	cn.Current.Store(noshareSwapTo(cn, folders))
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	return must(cn.PageLog(access.AsUser("alice"), false, path)), must(cn.PageLog(access.AsUser("alice"), true, path))
}

// nosharePastSaid: what the entry e tells its reader: its label, words
// and mark.
func nosharePastSaid(e history.GitEntry, log []history.GitEntry) string {
	return fmt.Sprintf("%s|%s|%s|%s|%v", history.VersionLabel(e, log), e.Msg, e.Source, e.Assistant, e.Across)
}

// The history of a page shown now reads in sharing mode as out of it, the
// names and messages of where it wasn't shared included, on every store: of
// a page moved out of a folder not for sharing, within its store and from
// another space, and at the old name of one renamed to a page not for
// sharing.
func TestAPagesHistoryReadsTheSameWhileSharingOnEveryStore(t *testing.T) {
	const byHand = "Weigh the merger in main/secret/plan"
	const summary = ": as main/secret/says"
	alice := access.AsUser("alice")
	cases := map[string]struct {
		rename [2]string
		at     string   // whose history is read
		msgs   []string // of the versions before the rename
		want   []string // what the versions say, newest first: a part of the message
	}{
		"within the store": {[2]string{"main/secret/plan", "main/plan"}, "main/plan.md",
			[]string{"Create main/secret/plan", byHand + "\n\nAssistant: Claude\nSource: main/secret/source"},
			[]string{"Rename main/secret/plan to main/plan" + summary, byHand, "Create main/secret/plan"}},
		"from another space": {[2]string{"dev/secret/z", "main/z"}, "main/z.md",
			[]string{"Create dev/secret/z"}, []string{"dev/secret/z"}},
		"renamed to a hidden page": {[2]string{"main/a", "main/secret/b"}, "main/a.md",
			[]string{"Create main/a"}, []string{"Rename main/a to main/secret/b" + summary, "Create main/a"}},
	}
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				cn := wiki(t, map[string]string{moveTopFrom + "/j": "# J\n"})
				for i, msg := range c.msgs {
					accesstest.Land(t, cn.Access, "alice", msg, map[string]string{c.rename[0] + ".md": fmt.Sprintf("# X\n\nThe text number %d of it.\n", i)})
				}
				if _, _, err := cn.RenamePageOp(sharedtest.HoldPages(t, cn), alice, c.rename[0], c.rename[1], summary, yesTo(cn, alice, c.rename[0], c.rename[1])); err != nil {
					t.Fatal(err)
				}
				open, sharing := nosharePastLogs(t, cn, c.at, "main/secret/", "dev/secret/")
				if len(open) != len(c.want) || len(sharing) != len(open) {
					t.Fatalf("%d versions, %d in sharing mode; want %d", len(open), len(sharing), len(c.want))
				}
				for i, want := range c.want {
					o, s := open[i], sharing[i]
					o.Rel, s.Rel = "", "" // how long ago, as of each reading
					if !strings.Contains(o.Msg, want) || !reflect.DeepEqual(s, o) {
						t.Errorf("version %d reads %+v, in sharing mode %+v; want %q in both", i, o, s, want)
					}
				}
			})
		}
	})
}

// A later commit carrying the id of the move that brought the page from
// where it wasn't shared, which edits the page, is no part of the move
// though the pairing names no version of dev's: it reads as written, the
// move as a move.
func TestALaterCommitWithAHiddenMovesIDReadsAsWritten(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n"})
	id := moveRowsMoveA(t, pg)
	if err := moveRowsPairingEdit(pg.StatePath("moves", id+".json"), "to", ""); err != nil {
		t.Fatal(err)
	}
	accesstest.Land(t, pg.Access, "alice", "Say more\n\nZone-Move: "+id, map[string]string{"dev/a.md": "# A\n\nmore\n"})
	_, sharing := nosharePastLogs(t, pg, "dev/a.md", "main/")
	if len(sharing) != 2 || sharing[0].Move != id {
		t.Fatalf("the log: %+v", sharing)
	}
	for i, want := range []string{"Say more", "Moved from “main/a”"} {
		if label := history.VersionLabel(sharing[i], sharing); label != want {
			t.Errorf("version %d reads %q, want %q", i, label, want)
		}
	}
}
