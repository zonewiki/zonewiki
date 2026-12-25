package content

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// The texts an undo of many pages puts back are asked of the history at
// once (UndoPlan.Files, History.TextsAt): the gits it runs, and that a
// text not read refuses it, by the page it is of.

// undoTextsWas: page i's text before the change: each its own (page 3's
// empty), and what it holds reads as git's answers about other files.
func undoTextsWas(i int) string {
	if i == 3 {
		return "" // an empty page's text is put back, not taken for one unread
	}
	return fmt.Sprintf("# N%02d\n\n%040d blob 3\n%040d missing\n", i, i, i)
}

// undoTextsMany: a wiki whose last commit changed n pages (n00.md …) from
// undoTextsWas and made new.md; it and the n pages' rels.
func undoTextsMany(t *testing.T, n int) (cn *Content, sha string, rels []string) {
	t.Helper()
	cn = importOpContent(t)
	first, second := map[string]string{}, map[string]string{"main/new.md": "# New\n"}
	for i := range n {
		rel := fmt.Sprintf("main/n%02d.md", i)
		rels = append(rels, rel)
		first[rel], second[rel] = undoTextsWas(i), "# N\n\nChanged.\n"
	}
	undoHistoryCommit(t, cn, "Create many", first)
	return cn, undoHistoryCommit(t, cn, "Change many", second), rels
}

// undoTextsGit: a git first on PATH that writes each run's arguments, a
// line each, to a file, and for a cat-file --batch runs the shell's words
// instead, GIT in them the real git; runs: the runs so far. It changes
// PATH: no t.Parallel().
func undoTextsGit(t *testing.T, words string) (runs func() []string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "runs")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\ncase \"$*\" in *'cat-file --batch') " + strings.ReplaceAll(words, "GIT", real) + "; exit $?;; esac\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() []string {
		b, err := os.ReadFile(log)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return strings.FieldsFunc(string(b), func(r rune) bool { return r == '\n' })
	}
}

// An undo of many pages runs the same gits however many they are, puts
// each page's own text back and takes the page the change made away.
func TestUndoOfManyPagesReadsTheirTextsInOneGit(t *testing.T) {
	storeOnDiskOnly(t, "it counts the gits run")
	gits := func(n int) int {
		cn, sha, rels := undoTextsMany(t, n)
		runs := undoTextsGit(t, `GIT "$@"`)
		ph := sharedtest.HoldPages(t, cn)
		if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, sha), "", nil); err != nil {
			t.Fatal(err)
		}
		ran := runs()
		for i, rel := range rels {
			undoLandHolds(t, cn, undoTextsWas(i), rel)
		}
		if text, there := accesstest.Read(cn.Access, "main/new.md"); there {
			t.Errorf("the page the change made is still there: %q", text)
		}
		return len(ran)
	}
	few, many := gits(pages.UndoBatch+1), gits(2*(pages.UndoBatch+1))
	t.Logf("%d gits", few)
	if few != many {
		t.Errorf("an undo of %d pages ran %d gits, one of twice as many %d", pages.UndoBatch+1, few, many)
	}
}

// Where a page's text can't be read, by a git that dies, one that ends
// early, or an object lost, the undo is refused in the words an undo of
// one page says it in, by the first page not read, and nothing is written.
func TestUndoOfManyPagesWithATextUnreadIsRefused(t *testing.T) {
	storeOnDiskOnly(t, "git's reads failing (a failing git on PATH); SQLite's case: TestOnSQLiteUndoOfManyPagesWithATextUnreadIsRefused")
	// git's answers up to within page 5's text
	cut := 70
	for i := range 5 {
		cut += len(fmt.Sprintf("%040d blob %d\n%s\n", 0, len(undoTextsWas(i)), undoTextsWas(i)))
	}
	for name, c := range map[string]struct {
		words, lost string
		first       string
	}{
		"git fails at once":    {words: `echo 'fatal: on purpose' >&2; exit 128`, first: "main/n00"},
		"git says nothing":     {words: `cat > /dev/null`, first: "main/n00"},
		"git dies midway":      {words: fmt.Sprintf(`GIT "$@" | head -c %d; exit 128`, cut), first: "main/n05"},
		"git is killed":        {words: fmt.Sprintf(`GIT "$@" | head -c %d; kill -9 $$`, cut), first: "main/n05"},
		"git ends early":       {words: fmt.Sprintf(`GIT "$@" | head -c %d`, cut), first: "main/n05"},
		"git skips an answer":  {words: `sed 8d | GIT "$@"`, first: "main/n20"},
		"git fails after all":  {words: `GIT "$@"; exit 1`, first: "main/n20"},
		"a text's object lost": {words: `GIT "$@"`, lost: "n07.md", first: "main/n07"},
	} {
		t.Run(name, func(t *testing.T) {
			cn, sha, rels := undoTextsMany(t, pages.UndoBatch+1)
			if c.lost != "" {
				id := r5GitOut(t, cn, "rev-parse", sha+"^:"+c.lost)
				dir := r5GitOut(t, cn, "rev-parse", "--absolute-git-dir")
				if err := os.Remove(filepath.Join(dir, "objects", id[:2], id[2:])); err != nil {
					t.Fatal(err)
				}
			}
			undoTextsGit(t, c.words)
			ph := sharedtest.HoldPages(t, cn)
			err := undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, append(rels, "main/new.md")...)
			if err != nil && err.Error() != c.first+": its text before the change can't be read." {
				t.Errorf("refused with %q, want %s named", err, c.first)
			}
		})
	}
}

// The same on SQLite, one text failing: refused by its page, nothing
// written; and with none failing each page's own text is put back.
func TestOnSQLiteUndoOfManyPagesWithATextUnreadIsRefused(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestUndoOfManyPagesWithATextUnreadIsRefused")
	cn, sha, rels := undoTextsMany(t, pages.UndoBatch+1)
	*fault = storetest.FailAtRel("main/n07.md")
	ph := sharedtest.HoldPages(t, cn)
	err := undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, append(rels, "main/new.md")...)
	if err != nil && err.Error() != "main/n07: its text before the change can't be read." {
		t.Errorf("refused with %q, want main/n07 named", err)
	}
	*fault = nil
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, sha), "", nil); err != nil {
		t.Fatal(err)
	}
	for i, rel := range rels {
		undoLandHolds(t, cn, undoTextsWas(i), rel)
	}
}

// An undo of many pages, one changed since, is refused by that, however
// unreadable the texts are: the checks come first.
func TestUndoOfManyPagesChecksBeforeItsTexts(t *testing.T) {
	storeOnDiskOnly(t, "git's reads failing (a failing git on PATH)")
	cn, sha, rels := undoTextsMany(t, pages.UndoBatch+1)
	undoHistoryCommit(t, cn, "Later", map[string]string{rels[0]: "# N\n\nLater.\n"})
	undoTextsGit(t, `exit 128`)
	ph := sharedtest.HoldPages(t, cn)
	if err := undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, rels...); err != nil && err.Error() != pages.MsgUndoChangedSince.With("main/n00").String() {
		t.Errorf("%v", err)
	}
}
