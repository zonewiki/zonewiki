package gitstore

import (
	"errors"
	"fmt"
	"reflect"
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
	got, err := grepPathspecs(storage.Under("a[1]*?", "notes").And(storage.In("").But("private", "x*")).And(storage.In("notes/n")).And(storage.Whole()))
	want := []string{":(exclude,glob)**/_*/**", ":(exclude,glob)**/.*/**", `:(glob)a\[1]\*\?/**/*.md`, ":(glob)notes/**/*.md",
		":(glob)*.md", ":(exclude,glob)private.md", `:(exclude,glob)x\*.md`, ":(glob)notes/n/*.md", ":(glob)**/*.md"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%q, %v; want %q", got, err, want)
	}
	for _, in := range []storage.Scope{storage.Under("notes").But("notes/x"), storage.Whole().But("spaces")} {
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
	in := storage.In("notes").And(storage.In("").But("spaces"))
	rows := [][3]string{{"notes/b.md", "2", "find"}, {"notes/deep/c.md", "1", "find"}, {"_x/a.md", "1", "find"}, {"notes/a.md", "3", "find"},
		{"spaces.md", "1", "find"}, {"notes/a.txt", "1", "find"}, {"a.md", "1", "find"}, {"notes/a.md", "1", "find"}}
	want := "[{a 1 find} {notes/a 1 find} {notes/a 3 find} {notes/b 2 find}]"
	if hits, err := st.grepRead(grepGitAnswer(0, "", rows...), in); err != nil || fmt.Sprint(hits) != want {
		t.Errorf("%v, %v; want %s", hits, err, want)
	}
	warned := "warning: could not open directory 'other/locked/': Permission denied\nwarning: could not open directory 'notes/locked/': Permission denied\n" +
		"warning: could not open directory 'notes/long/ddd\n" // cut short: too long a path to say whole
	hits, err := st.grepRead(grepGitAnswer(0, warned, rows...), storage.Under("notes"))
	var sk *storage.Skipped
	if !errors.As(err, &sk) || !reflect.DeepEqual(sk.Folders, []string{"notes/locked", "notes/long/ddd"}) || len(hits) != 4 {
		t.Errorf("a folder it couldn't open: %v, %v", hits, err)
	}
	if hits, err := st.grepRead(grepGitAnswer(1, warned), storage.Under("spaces")); hits != nil || err != nil {
		t.Errorf("folders outside the scope: %v, %v", hits, err)
	}
	for name, r := range map[string]gitrepo.Result{
		"a page it couldn't read": grepGitAnswer(0, "error: failed to stat 'notes/b.md': Permission denied\n", rows...),
		"a warning and more":      grepGitAnswer(1, warned+"fatal: out of memory\n"),
		"git didn't start":        grepGitAnswer(1, `exec: "git": executable file not found in $PATH`),
		"git failed":              grepGitAnswer(128, "fatal: not a git repository", rows...),
		"git failed silently":     grepGitAnswer(2, "", rows...),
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
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"a.md": "find me\n", "notes/a.md": "find me\n"})
	gitstoreUnlistable(t, st, "notes/long")
	hits, err := st.Grep(t.Context(), storage.GrepAsk{Pattern: "find", In: storage.Under("notes")})
	var sk *storage.Skipped
	if !errors.As(err, &sk) || len(sk.Folders) != 1 || !strings.HasPrefix(sk.Folders[0], "notes/long/") || fmt.Sprint(hits) != "[{notes/a 1 find me}]" {
		t.Errorf("%v, %v; want notes/a's hit and a Skipped of notes/long/…", hits, err)
	}
	if hits, err := st.Grep(t.Context(), storage.GrepAsk{Pattern: "find", In: storage.In("")}); err != nil || fmt.Sprint(hits) != "[{a 1 find me}]" {
		t.Errorf("the top: %v, %v", hits, err)
	}
}

// A page's words are found whatever a .gitattributes committed in the
// wiki says ("*.md binary" made git grep -I skip every page).
func TestGitstoreGrepIgnoresACommittedGitattributes(t *testing.T) {
	t.Parallel()
	dir, _ := historyMovedRepo(t, "alice")
	historyGitWrite(t, dir, ".gitattributes", "*.md binary\n")
	historyGitWrite(t, dir, "a.md", "needle\n")
	historyGitRun(t, dir, "alice", time.Now(), "add", "-A")
	historyGitRun(t, dir, "alice", time.Now(), "commit", "-q", "-m", "Attributes")
	st, err := Open(dir, storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if hits, err := st.Grep(t.Context(), storage.GrepAsk{Pattern: "needle", In: storage.In("")}); err != nil || fmt.Sprint(hits) != "[{a 1 needle}]" {
		t.Errorf("%v, %v", hits, err)
	}
}

// A git that can't start is a GrepError, never "nothing matched". Not
// parallel: it sets PATH.
func TestGitstoreGrepWithoutGitIsAnError(t *testing.T) {
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"a.md": "find me\n"})
	t.Setenv("PATH", t.TempDir())
	hits, err := st.Grep(t.Context(), storage.GrepAsk{Pattern: "find", In: storage.In("")})
	if ge := (*storage.GrepError)(nil); hits != nil || !errors.As(err, &ge) || ge.TimedOut || ge.Pattern != "" {
		t.Errorf("%v, %v; want a GrepError", hits, err)
	}
}
