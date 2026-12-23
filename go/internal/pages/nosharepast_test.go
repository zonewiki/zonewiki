package pages

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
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
	return fmt.Sprintf("%s|%s|%s|%s|%v|%s", history.VersionLabel(e, log), e.Msg, e.Source, e.Assistant, e.Across, e.MovedFrom)
}

// The history of a page moved out of a folder not for sharing tells, in
// sharing mode, no message of the versions under its old name, nor that it
// was moved: each keeps its row, time and author and reads Edited. What
// came after the move reads as ever, and without sharing mode all does.
func TestAPagesPastWhereItWasNotSharedReadsEditedOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		nosharePastReadsEdited(t, wiki(t, map[string]string{moveTopFrom + "/j": "# J\n"}))
	})
}

func nosharePastReadsEdited(t *testing.T, cn *Pages) {
	t.Helper()
	const byHand = "Weigh the merger in main/secret/plan"
	alice := access.AsUser("alice")
	storeLand(t, cn, "alice", "Create main/secret/plan", map[string]string{"main/secret/plan.md": "# X\n\nThe first text of it.\n"})
	storeLand(t, cn, "bob", "Update main/secret/plan", map[string]string{"main/secret/plan.md": "# X\n\nThe second text of it.\n"})
	storeLand(t, cn, "alice", byHand+"\n\nAssistant: Claude\nSource: main/secret/source", map[string]string{"main/secret/plan.md": "# X\n\nThe third text of it.\n"})
	if _, _, err := cn.RenamePageOp(sharedtest.HoldPages(t, cn), alice, "main/secret/plan", "main/plan", "", yesTo(cn, alice, "main/secret/plan", "main/plan")); err != nil {
		t.Fatal(err)
	}
	storeLand(t, cn, "alice", "Say more", map[string]string{"main/plan.md": "# X\n\nThe fourth text of it.\n"})

	open, sharing := nosharePastLogs(t, cn, "main/plan.md", "main/secret/")
	if len(open) != 5 || len(sharing) != 5 {
		t.Fatalf("%d versions, %d in sharing mode; want 5 each", len(open), len(sharing))
	}
	for i, want := range []string{"Say more", "Rename main/secret/plan to main/plan", byHand, "Update main/secret/plan", "Create main/secret/plan"} {
		o, s := open[i], sharing[i]
		if o.Msg != want {
			t.Errorf("without sharing mode version %d reads %q, want %q", i, o.Msg, want)
		}
		if s.Sha != o.Sha || s.Time != o.Time || s.Author != o.Author || s.Added != o.Added || s.Deleted != o.Deleted {
			t.Errorf("version %d in sharing mode is %+v, want the row of %+v", i, s, o)
		}
		label, said := history.VersionLabel(s, sharing), nosharePastSaid(s, sharing)
		if i == 0 && label != want || i > 0 && label != "Edited" {
			t.Errorf("in sharing mode version %d (%q) is called %q", i, want, label)
		}
		for _, told := range []string{"secret", "merger", "Moved", "another space", "Create", "don't see", "Claude"} {
			if strings.Contains(said, told) {
				t.Errorf("in sharing mode version %d (%q) tells %q: %s", i, want, told, said)
			}
		}
	}

	_, sharing = nosharePastLogs(t, cn, "main/plan.md") // nothing hidden: the mode alone changes no row
	if sharing[1].Msg != open[1].Msg || sharing[2].Msg != open[2].Msg {
		t.Errorf("sharing mode with nothing hidden reads %q, %q", sharing[1].Msg, sharing[2].Msg)
	}
}

// A page moved in from another space's folder not for sharing reads
// Edited in sharing mode, from a repository of its own (git) as within one
// store (SQLite); from a folder for sharing it names the move.
func TestAMoveInFromWhereItWasNotSharedReadsEditedOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		cn, alice := wiki(t, map[string]string{"dev/secret/z": "# Z\n", moveTopFrom + "/j": "# J\n"}), access.AsUser("alice")
		if _, _, err := cn.RenamePageOp(sharedtest.HoldPages(t, cn), alice, "dev/secret/z", "main/z", "", yesTo(cn, alice, "dev/secret/z", "main/z")); err != nil {
			t.Fatal(err)
		}
		for folder, edited := range map[string]bool{"dev/secret/": true, "dev/other/": false} {
			open, sharing := nosharePastLogs(t, cn, "main/z.md", folder)
			if len(open) != 1 || len(sharing) != 1 {
				t.Fatalf("%d versions, %d in sharing mode; want 1 each", len(open), len(sharing))
			}
			label, said := history.VersionLabel(sharing[0], sharing), nosharePastSaid(sharing[0], sharing)
			if (label == "Edited") != edited || edited && (strings.Contains(said, "secret") || strings.Contains(said, "Move")) {
				t.Errorf("%s hidden: %s", folder, said)
			}
			if label := history.VersionLabel(open[0], open); label == "Edited" || !strings.Contains(label, "dev/secret/z") {
				t.Errorf("without sharing mode the move reads %q", label)
			}
		}
	})
}
