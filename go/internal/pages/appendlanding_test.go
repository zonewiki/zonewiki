package pages

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// A note's append whose page is edited by hand after the append read it
// (here: while what it held uncommitted is committed first) is refused
// as a change meanwhile, nothing written: the hand edit kept, the note
// still there.
func TestAnAppendPastAHandEditOfItsPageIsRefused(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	note, err := cn.CreateQuicknote(ph, alice, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	y := filepath.Join(cn.Cfg.Data, "main", "y.md")
	if store.OpenerInUse() != nil { // no text uncommitted: the edit comes at the append's own commit step
		storeLand(t, cn, "bob", "Edit y", map[string]string{"main/y.md": "# Y\n\nnot committed\n"})
		x5EditAtCommit(t, cn, "main/y.md", "by hand\n")
	} else {
		if err := os.WriteFile(y, []byte("# Y\n\nnot committed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		moveLandingEditOnCommit(t, cn, y, "by hand\n")
	}
	_, _, _, err = cn.AppendQuicknote(ph, alice, note, "main/y", "Idea", "", noteAcrossAppendYes(cn, alice, note, "main/y", "Idea"))
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict {
		t.Errorf("appended past a hand edit: %v", err)
	}
	if got := storeFile(t, cn, y); got != "by hand\n" || !(storePage(cn, note+".md") != "") {
		t.Errorf("the page %q, the note there %v", got, (storePage(cn, note+".md") != ""))
	}
}

// A note's append whose note is edited by hand after the append read it
// (while what the page held uncommitted is committed first) is refused
// as a change meanwhile, nothing written: the note's edit kept, the page
// as it was.
func TestAnAppendPastAHandEditOfItsNoteIsRefused(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	note, err := cn.CreateQuicknote(ph, alice, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	y := filepath.Join(cn.Cfg.Data, "main", "y.md")
	if store.OpenerInUse() != nil { // no text uncommitted: the edit comes at the append's own commit step
		storeLand(t, cn, "bob", "Edit y", map[string]string{"main/y.md": "# Y\n\nnot committed\n"})
		x5EditAtCommit(t, cn, note+".md", "# Idea\n\nby hand\n")
	} else {
		if err := os.WriteFile(y, []byte("# Y\n\nnot committed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		moveLandingEditOnCommit(t, cn, filepath.Join(cn.Cfg.Data, note+".md"), "# Idea\n\nby hand\n")
	}
	_, _, _, err = cn.AppendQuicknote(ph, alice, note, "main/y", "Idea", "", noteAcrossAppendYes(cn, alice, note, "main/y", "Idea"))
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict {
		t.Errorf("appended past a hand edit of the note: %v", err)
	}
	if got := storeFile(t, cn, y); got != "# Y\n\nnot committed\n" || storeFile(t, cn, filepath.Join(cn.Cfg.Data, note+".md")) != "# Idea\n\nby hand\n" {
		t.Errorf("the page %q, the note %q", got, storeFile(t, cn, filepath.Join(cn.Cfg.Data, note+".md")))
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
	if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Own("alice", "x.md")))); !strings.Contains(got, "## Idea") || (storePage(cn, note+".md") != "") {
		t.Errorf("the page %q, the note there %v", got, (storePage(cn, note+".md") != ""))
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
		putFile(t, cn, f, []byte("# L\n\nsee [["+link+"]]\n"))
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
		target, before := dirty(note), storeFile(t, cn, filepath.Join(cn.Cfg.Data, note+".md"))
		if _, ok := refusal.RefusalOf(cn.CheckAppend(alice, note, target, "Elsewhere", "")); !ok {
			t.Errorf("%q: the check didn't refuse", target)
		}
		_, _, _, err := cn.AppendQuicknote(ph, alice, note, target, "Elsewhere", "", "")
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%q: not refused: %v", target, err)
		}
		if after := storeFile(t, cn, filepath.Join(cn.Cfg.Data, note+".md")); after != before {
			t.Errorf("%q: the note %q, was %q", target, after, before)
		}
	}
}

// A page named through ".." is written under its clean name everywhere
// the append writes it: the links re-pointed in another place (far,
// which the appender doesn't see) and the commit messages hold no ".."
// and none of the words on the way.
func TestAnAppendThroughDotDotWritesTheCleanNameOnly(t *testing.T) {
	t.Parallel()
	cn, note := appendNamesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if _, _, _, err := cn.AppendQuicknote(ph, alice, note, "dev/bob-is-fired/../../main/y", "Idea", "", noteAcrossAppendYes(cn, alice, note, "dev/bob-is-fired/../../main/y", "Idea")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{layouttest.Space("far", "l.md"), layouttest.Space("dev", "l.md"), layouttest.Own("alice", "l.md")} {
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, f)); got != "# L\n\nsee [[main/y#Idea]]\n" {
			t.Errorf("%s: %q", f, got)
		}
	}
	var out string
	for v, n := storage.Version(storeHead(t, cn)), 0; v != "" && n < 3; n++ {
		c, err := storeHistory(t, cn).Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		out += c.Message + "\n"
		v = ""
		if len(c.Parents) > 0 {
			v = c.Parents[0]
		}
	}
	if strings.Contains(out, "..") || strings.Contains(out, "fired") {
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
	putFile(t, cn, layouttest.Own("alice", "l2.md"), []byte("# L2\n\nsee [["+path.Base(note2)+"]]\n"))
	storeCommitByStore(t, cn, "alice", "The link to note2", filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Own("alice", "l2.md"))))
	_, _, _, err = cn.AppendQuicknote(ph, alice, note1+"/../"+path.Base(note2), layouttest.Own("alice", "x"), "Other", "", noteAcrossAppendYes(cn, alice, note1+"/../"+path.Base(note2), layouttest.Own("alice", "x"), "Other"))
	if err != nil {
		t.Fatal(err)
	}
	if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, layouttest.Own("alice", "l2.md"))); got != "# L2\n\nsee [[x#Other]]\n" {
		t.Errorf("the link to note2: %q", got)
	}
	if (storePage(cn, note2+".md") != "") || !(storePage(cn, note1+".md") != "") {
		t.Errorf("note2 there %v, note1 there %v", (storePage(cn, note2+".md") != ""), (storePage(cn, note1+".md") != ""))
	}
}
