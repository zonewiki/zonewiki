package pages

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// A refused operation commits nothing: not the text a page held
// uncommitted (keepPending), nor another user's draft (CommitOthersDrafts),
// which an operation commits first only once it may be made. The owner
// keeps a draft of a page; dana's appends to a page that isn't there and
// under a heading the page has, and her moves into a space she isn't in,
// leave the history as it was.
func TestARefusedOperationCommitsNothing(t *testing.T) {
	t.Parallel()
	dana := access.AsUser("dana")
	for name, write := range map[string]func(ph shared.PagesHeld, cn *Pages, note string) error{
		"an append to no page": func(ph shared.PagesHeld, cn *Pages, note string) error {
			_, _, _, err := cn.AppendQuicknote(ph, dana, note, layouttest.Space("ops", "none"), "Idea", "", "")
			return err
		},
		"an append under a heading the page has": func(ph shared.PagesHeld, cn *Pages, note string) error {
			_, _, _, err := cn.AppendQuicknote(ph, dana, note, layouttest.Space("ops", "p"), "Idea", "", "")
			return err
		},
		"a rename into a space not hers": func(ph shared.PagesHeld, cn *Pages, _ string) error {
			_, _, err := cn.RenamePageOp(ph, dana, layouttest.Space("ops", "q"), "main/notes/x", "", "")
			return err
		},
		"a folder's move into a space not hers": func(ph shared.PagesHeld, cn *Pages, _ string) error {
			_, _, _, err := cn.MoveFolderOp(ph, dana, layouttest.Space("ops", "f"), "main/notes/f", "", "")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			cn := opsWiki(t, true, map[string]string{
				"main/notes/a.md":               "# A\n",
				layouttest.Space("ops", "p.md"): "# P\n\n## Idea\n", layouttest.Space("ops", "q.md"): "# Q\n",
				layouttest.Space("ops", "f/r.md"): "# R\n",
			})
			ph := sharedtest.HoldPages(t, cn)
			text := "An idea.\n"
			note, err := cn.CreateQuicknote(ph, dana, "idea", &text, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := cn.WriteDraft(ph, access.AsUser("owner"), draftSaveRead(cn, "main/notes/a"), "# A\n\nThe owner's draft.\n", false); err != nil {
				t.Fatal(err)
			}
			x3Draft(t, cn, layouttest.Space("ops", "q.md"), "# Q\n\nNot in git yet.\n")
			x3Draft(t, cn, layouttest.Space("ops", "f/r.md"), "# R\n\nNot in git yet.\n")
			head, said := accesstest.Head(t, cn.Access), len(x3Subjects(t, cn))
			err = write(ph, cn, note)
			if _, asked := moveAsked(err); err == nil || asked {
				t.Fatalf("not refused: %v", err)
			}
			if now := accesstest.Head(t, cn.Access); now != head {
				t.Errorf("committed: %q", x3Subjects(t, cn)[:len(x3Subjects(t, cn))-said])
			}
		})
	}
}
