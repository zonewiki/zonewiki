package pages

import (
	"context"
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
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// A note's append whose page is edited by hand after the append read it
// (here: while what it held uncommitted is committed first) is refused
// as a change meanwhile, nothing written: the hand edit kept, the note
// still there.
func TestAnAppendPastAHandEditOfItsPageIsRefused(t *testing.T) {
	t.Parallel()
	anAppendPastAHandEditOfItsPageIsRefused(t)
}

// TestAnAppendPastAHandEditOfItsPageIsRefused on SQLite.
func TestOnSQLiteAnAppendPastAHandEditOfItsPageIsRefused(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAnAppendPastAHandEditOfItsPageIsRefused")
	anAppendPastAHandEditOfItsPageIsRefused(t)
}

// anAppendPastAHandEditOfItsPageIsRefused: TestAnAppendPastAHandEditOfItsPageIsRefused, on the store in use.
func anAppendPastAHandEditOfItsPageIsRefused(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	note, err := cn.CreateQuicknote(ph, alice, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	y := filepath.Join(cn.Cfg.Data, "main", "y.md")
	if storetest.KeptWhole() { // no text uncommitted: the edit comes at the append's own commit step
		accesstest.Land(t, cn.Access, "bob", "Edit y", map[string]string{"main/y.md": "# Y\n\nnot committed\n"})
		x5EditAtCommit(t, cn, "main/y.md", "by hand\n")
	} else {
		if err := os.WriteFile(y, []byte("# Y\n\nnot committed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		accesstest.EditOnNextCommit(t, cn.Access, y, "by hand\n")
	}
	_, _, _, err = cn.AppendQuicknote(ph, alice, note, "main/y", "Idea", "", noteAcrossAppendYes(cn, alice, note, "main/y", "Idea"))
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict {
		t.Errorf("appended past a hand edit: %v", err)
	}
	if got := accesstest.File(t, cn.Access, y); got != "by hand\n" || !(accesstest.Text(cn.Access, note+".md") != "") {
		t.Errorf("the page %q, the note there %v", got, (accesstest.Text(cn.Access, note+".md") != ""))
	}
}

// A note's append whose note is edited by hand after the append read it
// (while what the page held uncommitted is committed first) is refused
// as a change meanwhile, nothing written: the note's edit kept, the page
// as it was.
func TestAnAppendPastAHandEditOfItsNoteIsRefused(t *testing.T) {
	t.Parallel()
	anAppendPastAHandEditOfItsNoteIsRefused(t)
}

// TestAnAppendPastAHandEditOfItsNoteIsRefused on SQLite.
func TestOnSQLiteAnAppendPastAHandEditOfItsNoteIsRefused(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAnAppendPastAHandEditOfItsNoteIsRefused")
	anAppendPastAHandEditOfItsNoteIsRefused(t)
}

// anAppendPastAHandEditOfItsNoteIsRefused: TestAnAppendPastAHandEditOfItsNoteIsRefused, on the store in use.
func anAppendPastAHandEditOfItsNoteIsRefused(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	note, err := cn.CreateQuicknote(ph, alice, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	y := filepath.Join(cn.Cfg.Data, "main", "y.md")
	if storetest.KeptWhole() { // no text uncommitted: the edit comes at the append's own commit step
		accesstest.Land(t, cn.Access, "bob", "Edit y", map[string]string{"main/y.md": "# Y\n\nnot committed\n"})
		x5EditAtCommit(t, cn, note+".md", "# Idea\n\nby hand\n")
	} else {
		if err := os.WriteFile(y, []byte("# Y\n\nnot committed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		accesstest.EditOnNextCommit(t, cn.Access, filepath.Join(cn.Cfg.Data, note+".md"), "# Idea\n\nby hand\n")
	}
	_, _, _, err = cn.AppendQuicknote(ph, alice, note, "main/y", "Idea", "", noteAcrossAppendYes(cn, alice, note, "main/y", "Idea"))
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict {
		t.Errorf("appended past a hand edit of the note: %v", err)
	}
	if got := accesstest.File(t, cn.Access, y); got != "# Y\n\nnot committed\n" || accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, note+".md")) != "# Idea\n\nby hand\n" {
		t.Errorf("the page %q, the note %q", got, accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, note+".md")))
	}
}

// A note appended to a page named by a path that goes up and back down
// ("~/alice/home/old/../x", in the note's own space: filing a note into
// another space is refused, spaces.md) is appended to the page it names, as any other
// name of it: the page read under its clean name, never an error.
func TestAnAppendToAPageNamedThroughDotDotLands(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	note, err := cn.CreateQuicknote(ph, alice, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := cn.AppendQuicknote(ph, alice, note, layouttest.Own("alice", "old/../x"), "Idea", "", noteAcrossAppendYes(cn, alice, note, layouttest.Own("alice", "old/../x"), "Idea")); err != nil {
		t.Fatalf("append through ..: %v", err)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Own("alice", "x.md")))); !strings.Contains(got, "## Idea") || (accesstest.Text(cn.Access, note+".md") != "") {
		t.Errorf("the page %q, the note there %v", got, (accesstest.Text(cn.Access, note+".md") != ""))
	}
}

// appendNamesWiki: gitMoveWiki with alice's note and a link to it in
// her folder, in dev and in far (bob's place, which alice doesn't see),
// all committed; returns the note's slug.
func appendNamesWiki(t *testing.T) (*Pages, string) {
	t.Helper()
	cn, _ := gitMoveWiki(t)
	var note string
	var err error
	cn.WithPagesLocked(func(ph shared.PagesHeld) { note, err = cn.CreateQuicknote(ph, access.AsUser("alice"), "idea", nil, "") })
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range []string{layouttest.Own("alice", "l.md"), layouttest.Space("dev", "l.md"), layouttest.Space("far", "l.md")} {
		link := "/" + note // from another space, by its space
		if strings.HasPrefix(f, layouttest.Own("alice")+"/") {
			link = path.Base(note) // inside her space, as the space writes it
		}
		accesstest.PutFile(t, cn.Access, f, []byte("# L\n\nsee [["+link+"]]\n"))
		paths = append(paths, filepath.Join(cn.Cfg.Data, filepath.FromSlash(f)))
	}
	storeCommitByStore(t, cn, "alice", "The links", paths...)
	return cn, note
}

// A note appended to itself under another name of it ("./<note>",
// "<note>/") is refused as the note itself, by the check and the append
// alike, under a heading the note doesn't have too: the note kept as it
// was, never an error of the store's.
func TestAnAppendOfANoteToItselfUnderADirtyNameIsRefused(t *testing.T) {
	t.Parallel()
	for _, dirty := range []func(string) string{
		func(n string) string { return "./" + n },
		func(n string) string { return n + "/" },
		func(n string) string { return strings.Replace(n, "/", "//", 1) },
	} {
		cn, note := appendNamesWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		alice := access.AsUser("alice")
		target, before := dirty(note), accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, note+".md"))
		if _, ok := refusal.RefusalOf(cn.CheckAppend(alice, note, target, "Elsewhere", "")); !ok {
			t.Errorf("%q: the check didn't refuse", target)
		}
		_, _, _, err := cn.AppendQuicknote(ph, alice, note, target, "Elsewhere", "", "")
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%q: not refused: %v", target, err)
		}
		if after := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, note+".md")); after != before {
			t.Errorf("%q: the note %q, was %q", target, after, before)
		}
	}
}

// A page named through ".." is written under its clean name everywhere
// the append writes it: the link re-pointed in the note's space and the
// commit messages hold no ".." and none of the words on the way; the
// links in other spaces (dev, and far, which the appender doesn't see)
// keep the old address, since their readers don't see the page appended
// to (spaces.md, What a move does to links). A ".." that climbs out
// of the note's space into another is the note's move there: asked
// without a word of the path, the note kept, and with the yes filed
// under the clean name.
func TestAnAppendThroughDotDotWritesTheCleanNameOnly(t *testing.T) {
	t.Parallel()
	cn, note := appendNamesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	_, _, _, err := cn.AppendQuicknote(ph, alice, note, "dev/bob-is-fired/../../main/y", "Idea", "", "")
	if _, asked := moveAsked(err); !asked || strings.Contains(err.Error(), "..") || strings.Contains(err.Error(), "fired") || accesstest.Text(cn.Access, note+".md") == "" {
		t.Fatalf("an append climbing into another space, unasked: %v, the note there %v", err, accesstest.Text(cn.Access, note+".md") != "")
	}
	if _, _, _, err := cn.AppendQuicknote(ph, alice, note, layouttest.Own("alice", "bob-is-fired/../x"), "Idea", "", ""); err != nil {
		t.Fatal(err)
	}
	for f, want := range map[string]string{
		layouttest.Space("far", "l.md"): "# L\n\nsee [[/" + note + "]]\n", // x is read in alice's space alone: the old address kept
		layouttest.Space("dev", "l.md"): "# L\n\nsee [[/" + note + "]]\n",
		layouttest.Own("alice", "l.md"): "# L\n\nsee [[x#Idea]]\n",
	} {
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, f)); got != want {
			t.Errorf("%s: %q, want %q", f, got, want)
		}
	}
	other, err := cn.CreateQuicknote(ph, alice, "other", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	const climbs = "dev/bob-is-fired/../../main/y"
	if _, _, _, err := cn.AppendQuicknote(ph, alice, other, climbs, "Other", "", noteAcrossAppendYes(cn, alice, other, climbs, "Other")); err != nil {
		t.Fatalf("an append climbing into another space, with its yes: %v", err)
	}
	if got := accesstest.Text(cn.Access, "main/y.md"); !strings.Contains(got, "## Other") || accesstest.Text(cn.Access, other+".md") != "" {
		t.Errorf("main/y: %q, the note there %v", got, accesstest.Text(cn.Access, other+".md") != "")
	}
	var out string
	for _, key := range []storage.StoreKey{"main", "~/alice/home", "dev", "far"} {
		h, err := cn.HistoryIn(key)
		if err != nil {
			t.Fatal(err)
		}
		v, err := h.Head(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for n := 0; v != "" && n < 3; n++ {
			c, err := h.Change(context.Background(), v)
			if err != nil {
				t.Fatal(err)
			}
			out += string(key) + ": " + c.Message + "\n"
			v = ""
			if len(c.Parents) > 0 {
				v = c.Parents[0]
			}
		}
	}
	if strings.Contains(out, "..") || strings.Contains(out, "fired") || !strings.Contains(out, "x") {
		t.Errorf("the commit messages: %s", out)
	}
}

// A note named through ".." ("<note1>/../<note2>") is appended, into a
// page of its own space, under note2's clean name: the links to note2 are re-pointed at the section,
// none left pointing at a note no longer there.
func TestAnAppendOfANoteNamedThroughDotDotRepointsItsLinks(t *testing.T) {
	t.Parallel()
	cn, note1 := appendNamesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	note2, err := cn.CreateQuicknote(ph, alice, "other", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	accesstest.PutFile(t, cn.Access, layouttest.Own("alice", "l2.md"), []byte("# L2\n\nsee [["+path.Base(note2)+"]]\n"))
	storeCommitByStore(t, cn, "alice", "The link to note2", filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Own("alice", "l2.md"))))
	_, _, _, err = cn.AppendQuicknote(ph, alice, note1+"/../"+path.Base(note2), layouttest.Own("alice", "x"), "Other", "", noteAcrossAppendYes(cn, alice, note1+"/../"+path.Base(note2), layouttest.Own("alice", "x"), "Other"))
	if err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Own("alice", "l2.md"))); got != "# L2\n\nsee [[x#Other]]\n" {
		t.Errorf("the link to note2: %q", got)
	}
	if (accesstest.Text(cn.Access, note2+".md") != "") || !(accesstest.Text(cn.Access, note1+".md") != "") {
		t.Errorf("note2 there %v, note1 there %v", (accesstest.Text(cn.Access, note2+".md") != ""), (accesstest.Text(cn.Access, note1+".md") != ""))
	}
}
