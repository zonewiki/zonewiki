package pages

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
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
	accesstest.Land(t, cn.Access, "alice", "Create main/secret/plan", map[string]string{"main/secret/plan.md": "# X\n\nThe first text of it.\n"})
	accesstest.Land(t, cn.Access, "bob", "Update main/secret/plan", map[string]string{"main/secret/plan.md": "# X\n\nThe second text of it.\n"})
	accesstest.Land(t, cn.Access, "alice", byHand+"\n\nAssistant: Claude\nSource: main/secret/source", map[string]string{"main/secret/plan.md": "# X\n\nThe third text of it.\n"})
	if _, _, err := cn.RenamePageOp(sharedtest.HoldPages(t, cn), alice, "main/secret/plan", "main/plan", "", yesTo(cn, alice, "main/secret/plan", "main/plan")); err != nil {
		t.Fatal(err)
	}
	accesstest.Land(t, cn.Access, "alice", "Say more", map[string]string{"main/plan.md": "# X\n\nThe fourth text of it.\n"})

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

// Every version older than a hidden one reads Edited too: a page of a
// folder since renamed (main/hidden, which no setting names now), then in
// the one not for sharing, then out. What was asked: no file of a commit
// twice, the page's own name once for the versions that keep it, and
// nothing of what is older than the first hidden version.
func TestAPagesPastBeforeItWasNotSharedReadsEditedOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		cn := wiki(t, map[string]string{moveTopFrom + "/j": "# J\n"})
		accesstest.Land(t, cn.Access, "alice", "Weigh the merger", map[string]string{"main/hidden/f.md": "# F\n\nThe first text of it.\n"})
		ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
		for _, r := range [][2]string{{"main/hidden/f", "main/hush/f"}, {"main/hush/f", "main/g"}, {"main/g", "main/f"}} {
			if _, _, err := cn.RenamePageOp(ph, alice, r[0], r[1], "", yesTo(cn, alice, r[0], r[1])); err != nil {
				t.Fatalf("rename %s: %v", r[0], err)
			}
		}
		accesstest.Land(t, cn.Access, "alice", "Say more", map[string]string{"main/f.md": "# F\n\nThe second text of it.\n"})
		cn.Current.Store(noshareSwapTo(cn, []string{"main/hush/"}))

		past, asked := cn.PastSeer(alice), map[[2]string]int{}
		shows := cn.ShownAt(past, true)
		log := must(cn.pageLogShown(past, true, cn.PagePathKey("main/f"), func(sha, path string) bool {
			asked[[2]string{sha, path}]++
			return shows(sha, path)
		}))
		if len(log) != 5 {
			t.Fatalf("%d versions, want 5: %+v", len(log), log)
		}
		for i, want := range []string{"Say more", "Renamed from “main/g”", "Edited", "Edited", "Edited"} {
			if label := history.VersionLabel(log[i], log); label != want || i > 1 && strings.Contains(nosharePastSaid(log[i], log), "hidden") {
				t.Errorf("version %d reads %s, want %q", i, nosharePastSaid(log[i], log), want)
			}
		}
		older := map[string]bool{string(log[3].Sha.ID): true, string(log[4].Sha.ID): true}
		for at, n := range asked {
			if n > 1 || older[at[0]] {
				t.Errorf("%s at %q asked %d times", at[1], at[0], n)
			}
		}
		if at := [2]string{string(log[1].Sha.ID), "main/f.md"}; asked[at] != 0 {
			t.Errorf("the page's own name asked again at %q", at[0])
		}
	})
}

// A page moved in with its folder from another space reads in sharing mode
// as without it where its own old name is for sharing, though another
// page of the folder came from where it wasn't; that one reads Edited.
func TestAMoveInBesideAPageNotSharedReadsAsMovedOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		cn := wiki(t, map[string]string{"dev/f/a": "# A\n", "dev/f/secret/b": "# B\n", moveTopFrom + "/j": "# J\n"})
		nosharePastMoveFolder(t, cn, "dev/f", "main/f")
		for page, edited := range map[string]bool{"main/f/a.md": false, "main/f/secret/b.md": true} {
			_, sharing := nosharePastLogs(t, cn, page, "dev/f/secret/")
			label, said := history.VersionLabel(sharing[0], sharing), nosharePastSaid(sharing[0], sharing)
			if (label == "Edited") != edited || strings.Contains(said, "secret") && !edited {
				t.Errorf("%s reads %s", page, said)
			}
		}
	})
}

// nosharePastMoveFolder: alice moves the folder from to to.
func nosharePastMoveFolder(t *testing.T, cn *Pages, from, to string) {
	t.Helper()
	alice := access.AsUser("alice")
	if _, _, _, err := cn.MoveFolderOp(sharedtest.HoldPages(t, cn), alice, from, to, "", folderYes(cn, alice, from, to)); err != nil {
		t.Fatal(err)
	}
}

// nosharePastPairs: a pairing file's pairs made pairs, the rest kept.
func nosharePastPairs(pairs ...[2]string) func(path string) error {
	return func(path string) error {
		var p store.MovePairing
		b, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(b, &p)
		}
		if err != nil {
			return err
		}
		p.Pairs = pairs
		return os.WriteFile(path, must(json.Marshal(p)), 0o600)
	}
}

// A move in from another repository, a page's or its folder's, whose
// pairing is missing, can't be read, or doesn't name the page counts, in
// sharing mode, as from where the page wasn't shared.
func TestAMoveInWithoutItsPairingReadsEdited(t *testing.T) {
	for name, spoil := range map[string]func(path string) error{
		"missing":        os.Remove,
		"corrupt":        func(path string) error { return os.WriteFile(path, []byte(`{"id":`), 0o600) },
		"no pairs":       nosharePastPairs(),
		"another page's": nosharePastPairs([2]string{"main/other.md", "dev/other.md"}),
	} {
		for moved, page := range map[string]string{"page": "dev/a.md", "folder": "dev/n/b.md"} {
			t.Run(name+" "+moved, func(t *testing.T) {
				pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n", "main/n/b": "# B\n"})
				if moved == "folder" {
					nosharePastMoveFolder(t, pg, "main/n", "dev/n")
				} else {
					moveRowsMoveA(t, pg)
				}
				id := strings.TrimPrefix(movedAcrossTrailer(movedAcrossHead(t, pg, "dev")), "Zone-Move: ")
				if err := spoil(pg.StatePath("moves", id+".json")); err != nil {
					t.Fatal(err)
				}
				open, sharing := nosharePastLogs(t, pg, page)
				if label := history.VersionLabel(open[0], open); !strings.Contains(label, "in from another space") {
					t.Errorf("without sharing mode it reads %q", label)
				}
				if label := history.VersionLabel(sharing[0], sharing); label != "Edited" {
					t.Errorf("in sharing mode it reads %q", label)
				}
			})
		}
	}
}

// A later commit carrying the id of the move that brought the page from
// where it wasn't shared, which edits the page, is no part of the move
// though the pairing names no version of dev's: it reads as written, the
// move Edited.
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
	for i, want := range []string{"Say more", "Edited"} {
		if label := history.VersionLabel(sharing[i], sharing); label != want {
			t.Errorf("version %d reads %q, want %q", i, label, want)
		}
	}
}
