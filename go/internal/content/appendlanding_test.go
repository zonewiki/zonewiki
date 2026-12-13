package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
)

// A note's append whose page is edited by hand after the append read it
// (here: while what it held uncommitted is committed first) is refused
// as a change meanwhile, nothing written: the hand edit kept, the note
// still there.
func TestAnAppendPastAHandEditOfItsPageIsRefused(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t)
	alice := access.AsUser("alice")
	note, err := cn.CreateQuicknote(alice, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	y := filepath.Join(cn.Cfg.Data, "y.md")
	if err := os.WriteFile(y, []byte("# Y\n\nnot committed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	moveLandingEditOnCommit(t, cn, y, "by hand\n")
	_, _, _, err = cn.AppendQuicknote(alice, note, "y", "Idea", "")
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict {
		t.Errorf("appended past a hand edit: %v", err)
	}
	if got := fileText(t, y); got != "by hand\n" || !pagefiles.Exists(cn.SafePath(note)) {
		t.Errorf("the page %q, the note there %v", got, pagefiles.Exists(cn.SafePath(note)))
	}
}

// A note's append whose note is edited by hand after the append read it
// (while what the page held uncommitted is committed first) is refused
// as a change meanwhile, nothing written: the note's edit kept, the page
// as it was.
func TestAnAppendPastAHandEditOfItsNoteIsRefused(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t)
	alice := access.AsUser("alice")
	note, err := cn.CreateQuicknote(alice, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	y := filepath.Join(cn.Cfg.Data, "y.md")
	if err := os.WriteFile(y, []byte("# Y\n\nnot committed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	moveLandingEditOnCommit(t, cn, cn.SafePath(note), "# Idea\n\nby hand\n")
	_, _, _, err = cn.AppendQuicknote(alice, note, "y", "Idea", "")
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict {
		t.Errorf("appended past a hand edit of the note: %v", err)
	}
	if got := fileText(t, y); got != "# Y\n\nnot committed\n" || fileText(t, cn.SafePath(note)) != "# Idea\n\nby hand\n" {
		t.Errorf("the page %q, the note %q", got, fileText(t, cn.SafePath(note)))
	}
}

// A note appended to a page named by a path that goes up and back down
// ("spaces/ops/../dev/x") is appended to the page it names, as any other
// name of it: the page read under its clean name, never an error.
func TestAnAppendToAPageNamedThroughDotDotLands(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t)
	alice := access.AsUser("alice")
	note, err := cn.CreateQuicknote(alice, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := cn.AppendQuicknote(alice, note, "spaces/ops/../dev/x", "Idea", ""); err != nil {
		t.Fatalf("append through ..: %v", err)
	}
	if got := fileText(t, filepath.Join(cn.Cfg.Data, "spaces/dev/x.md")); !strings.Contains(got, "## Idea") || pagefiles.Exists(cn.SafePath(note)) {
		t.Errorf("the page %q, the note there %v", got, pagefiles.Exists(cn.SafePath(note)))
	}
}
