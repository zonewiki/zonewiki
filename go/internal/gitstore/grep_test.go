package gitstore

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// The git store holds the grep's contract (with git grep, PCRE or
// extended regexes).
func TestGitstoreHoldsTheGrepContract(t *testing.T) {
	t.Parallel()
	storagetest.RunGrep(t, func(t *testing.T, rules storage.NameRules, files map[string]string) storage.Pages {
		return gitstoreWith(t, rules, files)
	}, func(t *testing.T, st storage.Pages, rel string) { gitstoreUnlistable(t, st.(*Store), rel) })
}

// The pathspecs git grep is told: a deep part's .md files at every
// depth, a flat part's directly in its folder, each rel an In part leaves
// out excluded as its page's file, a wildcard in a name itself, never
// what is below Zonewiki's own folders; a deep part that leaves something
// out ErrBadScope.
func TestGitstoreGrepPathspecs(t *testing.T) {
	t.Parallel()
	got, err := grepPathspecs(storage.Under("main/a[1]*?", "main/notes").And(storage.In("main").But("main/private", "main/x*")).And(storage.In("main/notes/n")).And(storage.Whole()))
	want := []string{":(exclude,glob)**/_*/**", ":(exclude,glob)**/.*/**", `:(glob)main/a\[1]\*\?/**/*.md`, ":(glob)main/notes/**/*.md",
		":(glob)main/*.md", ":(exclude,glob)main/private.md", `:(exclude,glob)main/x\*.md`, ":(glob)main/notes/n/*.md", ":(glob)**/*.md"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%q, %v; want %q", got, err, want)
	}
	for _, in := range []storage.Scope{storage.Under("main/notes").But("main/notes/x"), storage.Whole().But("dev")} {
		if got, err := grepPathspecs(in); got != nil || !errors.Is(err, storage.ErrBadScope) {
			t.Errorf("%q, %v; want ErrBadScope", got, err)
		}
	}
}

// grepGitAnswer: a git grep -n -z answer of the rows (path, number, line
// each), as grepRead reads it.
func grepGitAnswer(code int, stderr string, rows ...[3]string) gitrepo.Result {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(r[0] + "\x00" + r[1] + "\x00" + r[2] + "\n")
	}
	return gitrepo.Result{Code: code, Stdout: b.String(), Stderr: stderr}
}

// git's answer read back: a hit kept only where the rules and the scope
// take its page, by slug then line; a warning of a folder the scope goes
// into a Skipped with the hits (its path as far as git says it), one of
// a folder it doesn't nothing; any
// other word of git's, a git that didn't start (exit 1 with its words)
// and an exit but 0 and 1 a GrepError with no hits, the pattern's words
// where git says what is wrong with it.
func TestGitstoreGrepReadsGitsAnswer(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), nil)
	in := storage.In("main/notes").And(storage.In("main").But("main/spaces"))
	rows := [][3]string{{"main/notes/b.md", "2", "find"}, {"main/notes/deep/c.md", "1", "find"}, {"main/_x/a.md", "1", "find"}, {"main/notes/a.md", "3", "find"},
		{"main/spaces.md", "1", "find"}, {"main/notes/a.txt", "1", "find"}, {"main/a.md", "1", "find"}, {"main/notes/a.md", "1", "find"}}
	want := "[{main/a 1 find} {main/notes/a 1 find} {main/notes/a 3 find} {main/notes/b 2 find}]"
	if hits, err := st.grepRead(grepGitAnswer(0, "", rows...), in); err != nil || fmt.Sprint(hits) != want {
		t.Errorf("%v, %v; want %s", hits, err, want)
	}
	warned := "warning: could not open directory 'main/other/locked/': Permission denied\nwarning: could not open directory 'main/notes/locked/': Permission denied\n" +
		"warning: could not open directory 'main/notes/long/ddd\n" // cut short: too long a path to say whole
	hits, err := st.grepRead(grepGitAnswer(0, warned, rows...), storage.Under("main/notes"))
	var sk *storage.Skipped
	if !errors.As(err, &sk) || !reflect.DeepEqual(sk.Folders, []string{"main/notes/locked", "main/notes/long/ddd"}) || len(hits) != 4 {
		t.Errorf("a folder it couldn't open: %v, %v", hits, err)
	}
	if hits, err := st.grepRead(grepGitAnswer(1, warned), storage.Under("main/spaces")); hits != nil || err != nil {
		t.Errorf("folders outside the scope: %v, %v", hits, err)
	}
	unread := "error: failed to stat 'main/notes/b.md': Permission denied\n" // git says it twice
	hits, err = st.grepRead(grepGitAnswer(0, unread+unread+"error: 'main/other.md': short read\nerror: failed to stat 'main/spaces.md': Permission denied\n", rows...), in)
	if !errors.As(err, &sk) || !storage.UnreadPages(err) || !storage.OnlyPagesSkipped(err) || !slices.Equal(sk.Unread, []string{"main/notes/b", "main/other"}) || fmt.Sprint(hits) != want {
		t.Errorf("pages it couldn't read: %v, %v", hits, err)
	}
	for name, r := range map[string]gitrepo.Result{
		"a warning and more":  grepGitAnswer(1, warned+"fatal: out of memory\n"),
		"git didn't start":    grepGitAnswer(1, `exec: "git": executable file not found in $PATH`),
		"git failed":          grepGitAnswer(128, "fatal: not a git repository", rows...),
		"git failed silently": grepGitAnswer(2, "", rows...),
	} {
		var ge *storage.GrepError
		if hits, err := st.grepRead(r, in); hits != nil || !errors.As(err, &ge) || ge.Pattern != "" || ge.TimedOut {
			t.Errorf("%s: %v, %v; want a GrepError, no hits", name, hits, err)
		}
	}
	var ge *storage.GrepError
	if hits, err := st.grepRead(grepGitAnswer(128, "fatal: -e option, '(': missing closing parenthesis\n"), in); hits != nil || !errors.As(err, &ge) || ge.Pattern != "'(': missing closing parenthesis" {
		t.Errorf("a refused pattern: %v, %v", hits, err)
	}
}

// git grep doesn't stop at a folder it can't open (here one past the
// system's longest path): its warning is a Skipped, the other hits kept;
// a grep that doesn't go into the folder hears nothing of it.
func TestGitstoreGrepSkipsAFolderItCantOpen(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"main/a.md": "find me\n", "main/notes/a.md": "find me\n"})
	gitstoreUnlistable(t, st, "main/notes/long")
	hits, err := st.Grep(t.Context(), storage.GrepAsk{Pattern: "find", In: storage.Under("main/notes")})
	var sk *storage.Skipped
	if !errors.As(err, &sk) || len(sk.Folders) != 1 || !strings.HasPrefix(sk.Folders[0], "main/notes/long/") || fmt.Sprint(hits) != "[{main/notes/a 1 find me}]" {
		t.Errorf("%v, %v; want main/notes/a's hit and a Skipped of main/notes/long/…", hits, err)
	}
	if hits, err := st.Grep(t.Context(), storage.GrepAsk{Pattern: "find", In: storage.In("main")}); err != nil || fmt.Sprint(hits) != "[{main/a 1 find me}]" {
		t.Errorf("the top: %v, %v", hits, err)
	}
}

// A page's words are found whatever a .gitattributes committed in the
// wiki says ("*.md binary" made git grep -I skip every page).
func TestGitstoreGrepIgnoresACommittedGitattributes(t *testing.T) {
	t.Parallel()
	dir, _ := historyMovedRepo(t, "alice")
	historyGitWrite(t, dir, ".gitattributes", "*.md binary\n")
	historyGitWrite(t, dir, "main/a.md", "needle\n")
	historyGitRun(t, dir, "alice", time.Now(), "add", "-A")
	historyGitRun(t, dir, "alice", time.Now(), "commit", "-q", "-m", "Attributes")
	st, err := Open(dir, storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if hits, err := st.Grep(t.Context(), storage.GrepAsk{Pattern: "needle", In: storage.In("main")}); err != nil || fmt.Sprint(hits) != "[{main/a 1 needle}]" {
		t.Errorf("%v, %v", hits, err)
	}
}

// Where git can't say whether the wiki's folder is a repository (here one it
// calls another user's), the grep is refused, never run as in a folder with
// none, where a committed .gitattributes would hide pages. Not parallel: it
// sets PATH.
func TestGitstoreGrepIsRefusedWhereGitCantTellARepository(t *testing.T) {
	dir, _ := historyMovedRepo(t, "alice")
	historyGitWrite(t, dir, "main/a.md", "needle\n")
	st, err := Open(dir, storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in --git-dir) echo 'fatal: detected dubious ownership' >&2; exit 128;; esac; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	hits, err := st.Grep(t.Context(), storage.GrepAsk{Pattern: "needle", In: storage.In("main")})
	if hits != nil || err == nil || !strings.Contains(err.Error(), "dubious ownership") {
		t.Errorf("%v, %v; want no hits and git's words", hits, err)
	}
}

// A git that can't start is a GrepError, never "nothing matched". Not
// parallel: it sets PATH.
func TestGitstoreGrepWithoutGitIsAnError(t *testing.T) {
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"main/a.md": "find me\n"})
	t.Setenv("PATH", t.TempDir())
	hits, err := st.Grep(t.Context(), storage.GrepAsk{Pattern: "find", In: storage.In("")})
	if ge := (*storage.GrepError)(nil); hits != nil || !errors.As(err, &ge) || ge.TimedOut || ge.Pattern != "" {
		t.Errorf("%v, %v; want a GrepError", hits, err)
	}
}

// A file whose name holds a line end and then a page's ("x\nnotes/b.md")
// is no page: its lines are never read as hits of that page.
func TestGitstoreGrepReadsNoHitOfANameWithALineEnd(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"main/x\nmain/notes/b.md": "find me\n", "main/notes/b.md": "other\n", "main/z.md": "find me\nfind it\n"})
	hits, err := st.Grep(t.Context(), storage.GrepAsk{Pattern: "find", In: storage.Under("main")})
	if err != nil || fmt.Sprint(hits) != "[{main/z 1 find me} {main/z 2 find it}]" {
		t.Errorf("%v, %v; want main/z's hits alone", hits, err)
	}
}

// A page's file that can't be read is named as unread by git's grep and by
// the texts' walk alike, the other hits kept.
func TestGitstoreTellsAPageItCouldntRead(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"main/a.md": "find me\n", "main/shut.md": "find me\n"})
	if err := os.Chmod(filepath.Join(st.root, "main", "shut.md"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(filepath.Join(st.root, "main", "shut.md")); err == nil {
		t.Skip("a file of mode 0 is read all the same here")
	}
	ask := storage.GrepAsk{Pattern: "find", In: storage.Whole()}
	for name, grep := range map[string]func() ([]storage.GrepHit, error){
		"git's grep": func() ([]storage.GrepHit, error) { return st.Grep(t.Context(), ask) },
		"the texts":  func() ([]storage.GrepHit, error) { return storage.GrepTexts(t.Context(), st, ask) },
	} {
		hits, err := grep()
		sk, _ := storage.SkippedOf(err)
		if sk == nil || !slices.Equal(sk.Unread, []string{"main/shut"}) || !slices.Equal(sk.Pages, sk.Unread) || len(hits) != 1 || hits[0].Slug != "main/a" {
			t.Errorf("%s: %v, %v; want main/a's hit and main/shut unread", name, hits, err)
		}
	}
}
