package pages

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

const unseenWriteRel, unseenWriteMine = "main/d/notes.md", "# Notes\n\nMine.\n"

// unseenWriteGit: git run in the main space's folder.
func unseenWriteGit(t *testing.T, cn *Pages, args ...string) string {
	t.Helper()
	r := storetest.GitIn(t, cn.Store, "main", args...)
	if r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return r.Stdout
}

// unseenWriteStates: the main space's file rel holding meanwhileHand, by what
// git has of it, and the words of the refusal of a write over it unseen ("": it goes on).
func unseenWriteStates(rel string) map[string]struct {
	make func(t *testing.T, cn *Pages)
	says string
} {
	dir := path.Base(path.Dir(rel))
	first := func(t *testing.T, cn *Pages, text string) {
		moveCommitText(t, cn, "alice", rel, text, "Create notes")
	}
	hand := func(t *testing.T, cn *Pages) {
		accesstest.ByHand(t, cn.Access, rel, storeText(meanwhileHand))
	}
	ignore := func(t *testing.T, cn *Pages) {
		accesstest.ByHand(t, cn.Access, "main/.gitignore", storeText(dir+"/\n"))
	}
	marked, nothing := "git was told not to look at “"+rel+"”", "git keeps nothing of “"+rel+"”"
	return map[string]struct {
		make func(t *testing.T, cn *Pages)
		says string
	}{
		"as in its last version": {func(t *testing.T, cn *Pages) { first(t, cn, meanwhileHand) }, ""},
		"changed by hand":        {func(t *testing.T, cn *Pages) { first(t, cn, "# Notes\n\nOne.\n"); hand(t, cn) }, ""},
		"new, in no version":     {hand, ""},
		"no version of anything": {func(t *testing.T, cn *Pages) {
			hand(t, cn)
			unseenWriteGit(t, cn, "update-ref", "-d", "HEAD")
			unseenWriteGit(t, cn, "rm", "-r", "-q", "--cached", "--ignore-unmatch", ".")
		}, ""},
		"ignored, but tracked": {func(t *testing.T, cn *Pages) { first(t, cn, "# Notes\n\nOne.\n"); ignore(t, cn); hand(t, cn) }, ""},
		"ignored":              {func(t *testing.T, cn *Pages) { ignore(t, cn); hand(t, cn) }, nothing},
		"in a repository of its own": {func(t *testing.T, cn *Pages) {
			hand(t, cn)
			accesstest.ByHand(t, cn.Access, path.Dir(rel)+"/x.txt", storeText("x"))
			for _, args := range [][]string{{"init", "-q"}, {"add", "x.txt"}, {"-c", "user.name=a", "-c", "user.email=a@example.org", "commit", "-q", "-m", "x"}} {
				unseenWriteGit(t, cn, append([]string{"-C", dir, "--git-dir=.git", "--work-tree=."}, args...)...)
			}
		}, nothing},
		"marked, changed": {func(t *testing.T, cn *Pages) {
			first(t, cn, "# Notes\n\nOne.\n")
			markedFile(t, cn, "main", rel)
			hand(t, cn)
		}, marked},
		"marked, as in git": {func(t *testing.T, cn *Pages) { first(t, cn, meanwhileHand); markedFile(t, cn, "main", rel) }, marked},
	}
}

// A write over a text its writer may not have seen (Keep mine, Reload theirs,
// a save with no hash, an assistant's overwrite with none), and an upload over
// a file, whose "replace?" names it alone, is refused, the file as it was,
// where git couldn't give that text back; else both texts are
// kept: the one replaced in the history, the writer's there or on the page.
func TestAWriteOverAnUnseenTextNeverLosesIt(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "what git takes nothing of")
	alice := access.AsUser("alice")
	ways := map[string]string{"keep mine": "Copy your text", "set aside": "Copy your text", "a save with no hash": "as file_hash", "an upload": "under another name"} // an assistant's is mcp's to say
	for door, write := range map[string]func(ph shared.PagesHeld, cn *Pages) error{
		"keep mine": func(ph shared.PagesHeld, cn *Pages) error {
			return cn.KeepMineOp(ph, alice, draftSaveRead(cn, "main/d/notes"), unseenWriteMine)
		},
		"set aside": func(ph shared.PagesHeld, cn *Pages) error {
			return cn.SetAsideOp(ph, alice, draftSaveRead(cn, "main/d/notes"), unseenWriteMine, meanwhileHand)
		},
		"a save with no hash": func(ph shared.PagesHeld, cn *Pages) error {
			return cn.WriteDraft(ph, alice, draftSaveRead(cn, "main/d/notes"), unseenWriteMine, false)
		},
		"an overwrite": func(ph shared.PagesHeld, cn *Pages) error {
			_, _, _, err := cn.ChangePageOp(ph, alice, "main/d/notes", "Update", "", true, func(string) (string, error) { return unseenWriteMine, nil })
			return err
		},
		"an upload": func(ph shared.PagesHeld, cn *Pages) error {
			seen, _, err := cn.SeeUpload(cn.PlaceOf("main/index"), "notes.txt")
			if err != nil {
				return err
			}
			return cn.StoreUpload(ph, alice, cn.PlaceOf("main/index"), "notes.txt", strings.NewReader(unseenWriteMine), "", seen)
		},
	} {
		rel := unseenWriteRel
		if door == "an upload" {
			rel = layouttest.Uploads(layouttest.Main, "notes.txt")
		}
		for name, state := range unseenWriteStates(rel) {
			t.Run(door+"/"+name, func(t *testing.T) {
				t.Parallel()
				cn := importOpContent(t)
				state.make(t, cn)
				err := write(sharedtest.HoldPages(t, cn), cn)
				got, _ := accesstest.DataFile(t, cn.Access, rel)
				if state.says != "" {
					re, ok := refusal.RefusalOf(err)
					if !ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "Nothing was changed: "+state.says) || got != meanwhileHand {
						t.Errorf("answers %v, the file holds %q; want it refused by name, the file as it was", err, got)
					}
					for _, way := range []string{"Copy your text", "as file_hash", "from History into the editor", "under another name"} {
						if strings.Contains(err.Error(), way) != (way == ways[door]) {
							t.Errorf("answers %v; want the way on of its door alone: %q", err, ways[door])
						}
					}
					return
				}
				log := unseenWriteGit(t, cn, "log", "-p", "--format=%s")
				if want := map[bool]string{true: meanwhileHand, false: unseenWriteMine}[door == "set aside"]; err != nil || got != want || !strings.Contains(log, "Typed by hand") {
					t.Errorf("answers %v, the file holds %q; want %q, the text replaced in the history:\n%s", err, got, want, log)
				}
				if door == "set aside" && !strings.Contains(log, "+Mine.") {
					t.Errorf("the text set aside is in no version:\n%s", log)
				}
			})
		}
	}
}

// A write that rests on the text there goes on where git keeps nothing of the
// page: the editor's save with its hash, a change made from the text, and one
// with no hash over the user's own draft alone.
func TestAWriteOverATextSeenGoesOnWhereGitKeepsNothing(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a .gitignore")
	alice := access.AsUser("alice")
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", ".gitignore"), []byte("d/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	holds := func(step string, err error, want string) {
		t.Helper()
		if got, _ := accesstest.DataFile(t, cn.Access, unseenWriteRel); err != nil || got != want {
			t.Errorf("%s: %v, the page holds %q, want %q", step, err, got, want)
		}
	}
	holds("a new page", cn.WriteDraft(ph, alice, draftSaveRead(cn, "main/d/notes"), "one\n", false), "one\n")
	holds("no hash, over one's own draft", cn.WriteDraft(ph, alice, draftSaveRead(cn, "main/d/notes"), "two\n", false), "two\n")
	accesstest.ByHand(t, cn.Access, unseenWriteRel, storeText(meanwhileHand))
	s := draftSaveRead(cn, "main/d/notes")
	s.rests = true
	holds("a save that rests on it", cn.WriteDraft(ph, alice, s, "three\n", true), "three\n")
	_, _, _, err := cn.ChangePageOp(ph, alice, "main/d/notes", "Update", "", false, func(old string) (string, error) { return old + "four\n", nil })
	holds("a change made from it", err, "three\nfour\n")
}
