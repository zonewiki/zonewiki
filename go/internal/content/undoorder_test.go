package content

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// An edit made while an undo runs is never written over: each file's stamp
// is taken before the undo asks whether it holds what isn't committed, and
// its write rests on that stamp (UndoPlan.Files).

// undoOrderEdit: what the edit made meanwhile writes.
const undoOrderEdit = "Edited meanwhile.\n"

// undoOrderCase: an undo of a change of n pages (n00.md …) and one file
// more, rel, that is edited while it runs.
type undoOrderCase struct {
	n           int
	name, rel   string
	was, change *string // rel before the change and after it; nil: not there
}

// undoOrderCases: each kind of file an undo writes, among fewer pages than
// it asks the history of at once and among more.
func undoOrderCases() []undoOrderCase {
	one, two := "one\n", "two\n"
	var cases []undoOrderCase
	for _, n := range []int{3, pages.UndoBatch + 1} {
		cases = append(cases, undoOrderCase{n, "a page put back", "main/n01x.md", &one, &two},
			undoOrderCase{n, "a page taken away", "main/n01x.md", nil, &two},
			undoOrderCase{n, "a page made again", "main/n01x.md", &one, nil},
			undoOrderCase{n, "an upload put back", layouttest.Uploads(layouttest.Main, "x.bin"), &one, &two},
			undoOrderCase{n, "an upload taken away", layouttest.Uploads(layouttest.Main, "x.bin"), nil, &two},
			undoOrderCase{n, "an upload made again", layouttest.Uploads(layouttest.Main, "x.bin"), &one, nil})
	}
	return cases
}

// undoOrderWiki: a wiki with c's change; the change and the n pages' rels.
func undoOrderWiki(t *testing.T, c undoOrderCase) (*Content, string, []string) {
	t.Helper()
	cn := importOpContent(t)
	was, now := map[string]string{"main/other.md": "# Other\n"}, map[string]string{}
	var rels []string
	for i := range c.n {
		rel := fmt.Sprintf("main/n%02d.md", i)
		rels = append(rels, rel)
		was[rel], now[rel] = undoTextsWas(i), "# N\n\nChanged.\n"
	}
	texts := func(m map[string]string, extra *string, there bool) map[string]*string {
		out := map[string]*string{}
		for rel, text := range m {
			out[rel] = &text
		}
		if extra != nil || there {
			out[c.rel] = extra
		}
		return out
	}
	accesstest.Land(t, cn.Access, "alice", "Create", texts(was, c.was, false))
	return cn, accesstest.Land(t, cn.Access, "alice", "Change", texts(now, c.change, true)), rels
}

// undoOrderAsked: the undo of c's change, edit made in it by whoever set
// it up (at check, where given): true where it was refused, and the edit
// must stand in any case; a refused undo wrote none of the pages, but for one
// whose files were placed when the edit came (storage.ErrPutBack): it says so,
// and what it left, also a commit of the other files, is taken back here.
func undoOrderAsked(t *testing.T, ph shared.PagesHeld, cn *Content, c undoOrderCase, sha string, rels []string, when string, edited func() bool, check func([]string) error) (refused bool) {
	t.Helper()
	var done *history.Undone
	done, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, sha), "", check)
	if !edited() {
		t.Fatalf("edited %s: no edit was made (undone %+v, %v)", when, done, err)
	}
	if got, _ := accesstest.Read(cn.Access, c.rel); got != undoOrderEdit {
		t.Errorf("edited %s: the edit is lost, %s holds %q (undone %+v, %v)", when, c.rel, got, done, err)
	}
	if errors.Is(err, storage.ErrPutBack) && pagefiles.WrittenAnyway(err) {
		r5GitOut(t, cn, "reset", "-q", "--hard", sha)
	} else if err != nil {
		undoLandHolds(t, cn, "# N\n\nChanged.\n", rels...)
	}
	return err != nil
}

// undoOrderGit: a git first on PATH that, before its run that is the at-th
// since set was called, runs the shell's words, GIT in them the real git;
// edited: whether it did.
func undoOrderGit(t *testing.T, words string) (set func(at int), edited func() bool) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	left := filepath.Join(bin, "left") // a byte for each run till the edit
	script := strings.NewReplacer("GIT", real, "LEFT", left).Replace(`#!/bin/sh
if [ -s LEFT ]; then
  l=$(cat LEFT); printf %s "${l#x}" > LEFT
  [ "$l" = x ] && { ` + words + `; } >&2
fi
exec GIT "$@"
`)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	set = func(at int) {
		if err := os.WriteFile(left, []byte(strings.Repeat("x", at)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return set, func() bool { b, err := os.ReadFile(left); return err == nil && len(b) == 0 }
}

// Edited by hand before any of the gits of an undo, or as it is asked
// whether to go on, a file is either refused or was written before the
// edit: the edit always stands.
func TestUndoNeverWritesOverAnEditMadeMeanwhile(t *testing.T) {
	storeOnDiskOnly(t, "a file edited on disk while git runs; SQLite's case: TestOnSQLiteUndoNeverWritesOverAnEditMadeMeanwhile")
	for _, c := range undoOrderCases() {
		t.Run(fmt.Sprintf("%s of %d", c.name, c.n), func(t *testing.T) {
			cn, sha, rels := undoOrderWiki(t, c)
			path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(c.rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { // gone with the last upload
				t.Fatal(err)
			}
			restore := func() {
				var err error
				if c.change != nil {
					err = os.WriteFile(path, []byte(*c.change), 0o644)
				} else if err = os.Remove(path); errors.Is(err, os.ErrNotExist) {
					err = nil
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			ph := sharedtest.HoldPages(t, cn)
			byCheck := false
			if !undoOrderAsked(t, ph, cn, c, sha, rels, "before the landing", func() bool { return byCheck }, func([]string) error {
				byCheck = true
				return os.WriteFile(path, []byte(undoOrderEdit), 0o644)
			}) {
				t.Fatal("edited before the landing: undone")
			}
			set, edited := undoOrderGit(t, "mkdir -p '"+filepath.Dir(path)+"' && printf %s '"+undoOrderEdit+"' > '"+path+"'")
			at := 1
			for ; ; at++ {
				restore()
				set(at)
				if !undoOrderAsked(t, ph, cn, c, sha, rels, fmt.Sprintf("before git %d", at), edited, nil) || t.Failed() {
					break
				}
			}
			if at < 6 { // the gits that ask, the texts' and the landing's first among them
				t.Errorf("undone where the file was edited before git %d", at)
			}
		})
	}
}

// An edit there before the undo, committed by hand before any of its gits,
// refuses it too: uncommitted when that is asked, or a change since.
func TestUndoSeesAnEditCommittedMeanwhile(t *testing.T) {
	storeOnDiskOnly(t, "an edit on disk committed by hand while git runs")
	for _, c := range undoOrderCases() {
		if c.name != "a page put back" {
			continue
		}
		t.Run(fmt.Sprint(c.n), func(t *testing.T) {
			cn, sha, rels := undoOrderWiki(t, c)
			if err := os.WriteFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(c.rel)), []byte(undoOrderEdit), 0o644); err != nil {
				t.Fatal(err)
			}
			ph := sharedtest.HoldPages(t, cn)
			set, committed := undoOrderGit(t, "GIT -c user.name=x -c user.email=x@x commit -q -a -m 'By hand'")
			at := 1
			for ; ; at++ {
				set(at)
				err := undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, append(rels, c.rel)...)
				if !committed() || err == nil || t.Failed() {
					break
				}
				r5GitOut(t, cn, "reset", "-q", "--soft", "HEAD^")
			}
			if at < 4 {
				t.Errorf("stopped at git %d", at)
			}
		})
	}
}

// TestUndoNeverWritesOverAnEditMadeMeanwhile on SQLite, the edit an auto-save's draft made in the store as
// the undo asks its history anything.
func TestOnSQLiteUndoNeverWritesOverAnEditMadeMeanwhile(t *testing.T) {
	fault, inner := x4OnSQLite(t, "TestUndoNeverWritesOverAnEditMadeMeanwhile")
	for _, c := range undoOrderCases() {
		if c.change == nil || filepath.Ext(c.rel) != ".md" {
			continue // a draft is a page's text, and can't be taken away again
		}
		t.Run(fmt.Sprintf("%s of %d", c.name, c.n), func(t *testing.T) {
			*fault = nil
			cn, sha, rels := undoOrderWiki(t, c)
			ph := sharedtest.HoldPages(t, cn)
			draft := func(text string) {
				if _, err := inner().Land(context.Background(), storage.Landing{User: "bob", Message: "Draft", Draft: true, Writes: []storage.Write{{Rel: c.rel, Text: &text}}}); err != nil {
					t.Fatal(err)
				}
			}
			at := 1
			for ; ; at++ {
				*fault = nil
				draft(*c.change)
				asked := 0
				*fault = storetest.Fault(func(string, string) error {
					if asked++; asked == at {
						draft(undoOrderEdit)
					}
					return nil
				})
				refused := true
				if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, sha), "", nil); err == nil {
					refused = false
				}
				*fault = nil
				if asked < at { // no ask left to edit at: undone
					break
				}
				if got, _ := accesstest.Read(cn.Access, c.rel); got != undoOrderEdit {
					t.Fatalf("edited at ask %d: the edit is lost, %s holds %q (refused %v)", at, c.rel, got, refused)
				}
				if !refused {
					break
				}
				undoLandHolds(t, cn, "# N\n\nChanged.\n", rels...)
			}
			if at < 4 {
				t.Errorf("undone where the page was edited at ask %d", at)
			}
		})
	}
}

// An upload the store can't look at as the undo begins refuses it, nothing
// written: it is never taken for one that isn't there, which an undo of
// its adding would pass over as already gone.
func TestOnSQLiteUndoOfAnUploadItCantLookAtIsRefused(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestUndoNeverWritesOverAnEditMadeMeanwhile")
	for _, c := range undoOrderCases() {
		if c.change == nil || filepath.Ext(c.rel) == ".md" {
			continue
		}
		t.Run(fmt.Sprintf("%s of %d", c.name, c.n), func(t *testing.T) {
			*fault = nil
			cn, sha, rels := undoOrderWiki(t, c)
			ph := sharedtest.HoldPages(t, cn)
			failed := false
			*fault = storetest.Fault(func(op, arg string) error {
				if op != "Files.Stat" || arg != c.rel || failed {
					return nil
				}
				failed = true // the first look alone: a later one finds it
				return errors.New("the disk fails")
			})
			err := undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, append(rels, c.rel)...)
			*fault = nil
			if want := c.rel + " can't be put back now (see Zonewiki's log)."; !failed || err != nil && err.Error() != want {
				t.Errorf("looked at: %v; refused with %v, want %q", failed, err, want)
			}
		})
	}
}
