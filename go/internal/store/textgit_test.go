package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// textGitRepo: a store with git on, its wiki a repository with its first
// commit, for the tests of textgit.go.
func textGitRepo(t *testing.T) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.GitEnabled = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return st
}

// textGitWrite writes text to the file rel in st's wiki.
func textGitWrite(t *testing.T, st *Store, rel, text string) {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// textGitSlugs: the slugs of GrepText's hits for pattern, sorted.
func textGitSlugs(t *testing.T, st *Store, pattern string, folders, leftOut []string) []string {
	t.Helper()
	hits, err := st.GrepText(pattern, false, folders, leftOut)
	if err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, h := range hits {
		slugs = append(slugs, h.Slug)
	}
	slices.Sort(slugs)
	return slugs
}

// The pathspecs GrepText gives git: the folders' pages, the top's but
// those left out, never what is below Zonewiki's own folders, each name
// escaped (a wildcard in it is itself).
func TestGrepSpecsOfFoldersAndNames(t *testing.T) {
	t.Parallel()
	got := grepSpecs([]string{"", "a[1]*?", "notes"}, []string{"private.md"})
	want := []string{":(exclude,glob)**/_*/**", ":(exclude,glob)**/.*/**", ":(glob)*.md", ":(exclude,glob)private.md",
		`:(glob)a\[1\]\*\?/**/*.md`, ":(glob)notes/**/*.md"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	if got := grepSpecs([]string{"notes"}, []string{"private.md"}); slices.Contains(got, ":(exclude,glob)private.md") {
		t.Errorf("names left out without the top: %q", got)
	}
}

// GrepText reads only the folders given and the top's pages not left
// out, pages only, never Zonewiki's own folders.
func TestGrepTextReadsWhatItIsGiven(t *testing.T) {
	t.Parallel()
	st := textGitRepo(t)
	for _, rel := range []string{"top.md", "private.md", "notes/n.md", "notes/_drafts/d.md", "notes/.old/o.md", "notes/n.txt", "other/x.md"} {
		textGitWrite(t, st, rel, "needle\n")
	}
	if got := strings.Join(textGitSlugs(t, st, "needle", []string{"", "notes"}, []string{"private.md"}), " "); got != "notes/n top" {
		t.Errorf("got %q", got)
	}
}

// A pattern git refuses is a *GrepError saying what is wrong with it.
func TestGrepTextSaysWhatIsWrongWithAPattern(t *testing.T) {
	t.Parallel()
	st := textGitRepo(t)
	textGitWrite(t, st, "a.md", "x\n")
	_, err := st.GrepText("(", false, []string{""}, nil)
	if e, ok := err.(*GrepError); !ok || e.Pattern == "" || e.TimedOut {
		t.Errorf("%#v", err)
	}
}

// GitMerge merges line by line; where both changed a line, with markers.
func TestGitMergeCleanAndNot(t *testing.T) {
	t.Parallel()
	st := textGitRepo(t)
	if got, clean, err := st.GitMerge("A\nb\nc\nd\n", "a\nb\nc\nd\n", "a\nb\nc\nD\n", "bob"); err != nil || !clean || got != "A\nb\nc\nD\n" {
		t.Errorf("%q %v %v", got, clean, err)
	}
	got, clean, err := st.GitMerge("x\n", "a\n", "y\n", "bob")
	if err != nil || clean || !strings.Contains(got, "<<<<<<< yours") || !strings.Contains(got, ">>>>>>> bob") {
		t.Errorf("%q %v %v", got, clean, err)
	}
}

// TrackedFiles: those of the files git tracks; an error where git fails.
func TestTrackedFilesOfSome(t *testing.T) {
	st := textGitRepo(t)
	textGitWrite(t, st, "a.md", "a\n")
	textGitWrite(t, st, "b.md", "b\n")
	if err := st.GitCommit("", "A", filepath.Join(st.Cfg.Data, "a.md")); err != nil {
		t.Fatal(err)
	}
	if got, err := st.TrackedFiles([]string{"a.md", "b.md", "c.md"}); err != nil || !reflect.DeepEqual(got, map[string]bool{"a.md": true}) {
		t.Errorf("%v %v", got, err)
	}
	deletedHistoryFailingGit(t, "ls-files")
	if got, err := st.TrackedFiles([]string{"a.md"}); err == nil {
		t.Errorf("git failed: %v, no error", got)
	}
}

// Search finds a page's words whatever a .gitattributes committed in the
// wiki says ("*.md binary" made git grep -I skip every page).
func TestGrepTextIgnoresACommittedGitattributes(t *testing.T) {
	t.Parallel()
	st := textGitRepo(t)
	textGitWrite(t, st, ".gitattributes", "*.md binary\n")
	textGitWrite(t, st, "a.md", "needle\n")
	if err := st.GitCommit("", "Attributes", filepath.Join(st.Cfg.Data, ".gitattributes"), filepath.Join(st.Cfg.Data, "a.md")); err != nil {
		t.Fatal(err)
	}
	if got := textGitSlugs(t, st, "needle", []string{""}, nil); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("got %q", got)
	}
}

// Search in a wiki with git but no repository (no .git) finds the pages:
// git refuses an attribute source without one.
func TestGrepTextWithoutARepository(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.GitEnabled = true
	textGitWrite(t, st, "a.md", "needle\n")
	if got := textGitSlugs(t, st, "needle", []string{""}, nil); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("got %q", got)
	}
}

// GrepText given no folder reads nothing, git not asked: excludes alone
// are every file to git, so a search by who sees no folder read every
// page, and whether it failed told of words in pages not theirs.
func TestGrepTextOfNoFolderAsksNoGit(t *testing.T) {
	st := textGitRepo(t)
	textGitWrite(t, st, "spaces/~/alice/a.md", "needle\n")
	deletedHistoryFailingGit(t, "grep")
	if hits, err := st.GrepText("needle", false, nil, nil); err != nil || len(hits) != 0 {
		t.Errorf("%v %v", hits, err)
	}
}
