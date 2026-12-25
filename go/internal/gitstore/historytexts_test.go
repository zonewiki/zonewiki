package gitstore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// Many files' texts read in one git cat-file --batch (TextsAt): each under
// its own name, and none where git's answer isn't whole.

// historyTextsRepo: a repository of the hash format whose one commit holds
// files whose texts and names read as git's own answers, a folder, a link
// and a submodule; its store, the commit, and what TextsAt is asked, with
// the texts of the files there.
func historyTextsRepo(t *testing.T, format string) (*Store, []storage.At, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) string { return historyGitRun(t, dir, "alice", time.Now(), args...) }
	git("init", "-q", "-b", "main", "--object-format="+format)
	id := strings.Repeat("0", map[string]int{"sha1": 40, "sha256": 64}[format])
	texts := map[string]string{
		"main/a.md":              id + " blob 4\nmine\n",
		"main/b.md":              "main/c.md missing\n" + id + " missing\n",
		"main/empty.md":          "",
		"main/open.md":           "no line break at its end",
		"main/line\nbreak.md":    "of a name with a line break\n",
		"main/line":              "of its first line\n",
		"main/return\r.md":       "of a name with a carriage return\n",
		"main/a.md\r":            "of a name that ends with one\n",
		"main/x blob 3":          "of a name like an answer\n",
		"main/x missing":         "of a name that is missing\n",
		"main/folder/in.md":      "in a folder\n",
		"main/z.md":              "the last\n",
		"main/\"quoted\" ü\t.md": "of a name git would quote\n",
	}
	for rel, text := range texts {
		historyGitWrite(t, dir, rel, text)
	}
	if err := os.Symlink("a.md", filepath.Join(dir, "main", "link.md")); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("1", len(id))+",main/module")
	git("commit", "-q", "-m", "all")
	v := storage.Version(git("rev-parse", "HEAD"))
	st, err := Open(dir, storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var ask []storage.At
	for _, rel := range []string{"main/a.md", "main/folder", "main/b.md", "main/module", "main/line\nbreak.md", "main/empty.md", "main/none.md",
		"main/open.md", "main/none\nat all.md", "main/x blob 3", "main/return\r.md", "main/a.md\r", "main/y blob 3", "main/x missing", "main/y missing", "main/link.md",
		"main/folder/in.md", "main/\"quoted\" ü\t.md", "main/z.md"} {
		ask = append(ask, storage.At{Version: v, Rel: rel})
	}
	texts["main/link.md"] = "a.md" // a link's text is where it leads, as TextAt gives it
	return st, ask, texts
}

// Each file's text comes under its own name, whatever texts and names
// hold and whatever git answers between them (a folder's tree, a
// submodule, a file missing), as TextAt gives it.
func TestGitstoreTextsAtKeepsEachTextUnderItsName(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			st, ask, texts := historyTextsRepo(t, format)
			n := 0
			if err := st.TextsAt(t.Context(), ask, func(i int, text string, err error) bool {
				want, there := texts[ask[i].Rel]
				if i != n || text != want || there != (err == nil) || !there && !errors.Is(err, storage.ErrNotExist) {
					t.Errorf("%d, %q: %q %v; want %q, there %v", i, ask[i].Rel, text, err, want, there)
				}
				if one, oneErr := st.TextAt(t.Context(), ask[i].Version, ask[i].Rel); one != text || errors.Is(oneErr, storage.ErrNotExist) != errors.Is(err, storage.ErrNotExist) {
					t.Errorf("%q: %q %v; TextAt says %q %v", ask[i].Rel, text, err, one, oneErr)
				}
				n++
				return true
			}); err != nil || n != len(ask) {
				t.Errorf("%d of %d handed out, %v", n, len(ask), err)
			}
		})
	}
}

// Files there cost one git, however many.
func TestGitstoreTextsAtRunsOneGit(t *testing.T) {
	st, ask, texts := historyTextsRepo(t, "sha1")
	ask = slices.DeleteFunc(ask, func(a storage.At) bool {
		_, there := texts[a.Rel]
		return !there || strings.ContainsAny(a.Rel, "\n\r")
	})
	runs := historyGitCounting(t, "")
	if err := st.TextsAt(t.Context(), ask, func(int, string, error) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if got := runs(); len(got) != 1 {
		t.Errorf("%d files ran %d gits, want 1: %q", len(ask), len(got), got)
	}
}

// Where git's answer is cut short, wherever, or isn't one, TextsAt fails:
// the files before are handed out whole, the one it was cut in and those
// after it not at all, neither empty nor as not there.
func TestGitstoreTextsAtCutShortFails(t *testing.T) {
	st, ask, texts := historyTextsRepo(t, "sha1")
	ask = []storage.At{{Version: ask[0].Version, Rel: "main/a.md"}, {Version: ask[0].Version, Rel: "main/z.md"}, {Version: ask[0].Version, Rel: "main/line\nbreak.md"}}
	first := len(fmt.Sprintf("%040d blob %d\n%s\n", 0, len(texts["main/a.md"]), texts["main/a.md"]))
	header := first + len(fmt.Sprintf("%040d blob 9\n", 0))
	for name, c := range map[string]struct {
		words string
		whole int // the files handed out
	}{
		"fails at once":            {`exit 128`, 0},
		"says nothing":             {`cat > /dev/null`, 0},
		"dies in a header":         {fmt.Sprintf(`GIT "$@" | head -c %d; exit 128`, first+20), 1},
		"dies after a header":      {fmt.Sprintf(`GIT "$@" | head -c %d; exit 128`, header), 1},
		"dies in a text":           {fmt.Sprintf(`GIT "$@" | head -c %d; exit 128`, header+4), 1},
		"is killed in a text":      {fmt.Sprintf(`GIT "$@" | head -c %d; kill -9 $$`, header+4), 1},
		"ends between two":         {fmt.Sprintf(`GIT "$@" | head -c %d`, first), 1},
		"ends in a text":           {fmt.Sprintf(`GIT "$@" | head -c %d`, header+4), 1},
		"ends before its end":      {fmt.Sprintf(`GIT "$@" | head -c %d`, header+9), 1},
		"says too small a size":    {`GIT "$@" | sed 's/ blob 9$/ blob 5/'`, 1},
		"says too large a size":    {`GIT "$@" | sed 's/ blob 9$/ blob 90/'`, 1},
		"says a size that is none": {`GIT "$@" | sed 's/ blob 9$/ blob -9/'`, 1},
		"says another is missing":  {`echo 'HEAD:main/a.md missing'; GIT "$@"`, 0},
		"says something else":      {`echo 'warning: a line'; GIT "$@"`, 0},
		"answers all, then fails":  {`GIT "$@"; exit 1`, 3},
	} {
		t.Run(name, func(t *testing.T) {
			historyCountedGit(t, "--batch", c.words)
			n := 0
			err := st.TextsAt(t.Context(), ask, func(i int, text string, err error) bool {
				if err != nil || text != texts[ask[i].Rel] {
					t.Errorf("handed out %q: %q %v", ask[i].Rel, text, err)
				}
				n++
				return true
			})
			if n != c.whole || err == nil || errors.Is(err, storage.ErrNotExist) || errors.Is(err, storage.ErrNoVersion) {
				t.Errorf("%d handed out, %v; want %d and git's failure", n, err, c.whole)
			}
		})
	}
}

// An answer that a name is ambiguous is about its file alone, and no "not
// there": the files after it are read.
func TestGitstoreTextsAtAnAmbiguousAnswerIsItsFilesAlone(t *testing.T) {
	st, ask, texts := historyTextsRepo(t, "sha1")
	ask = []storage.At{{Version: ask[0].Version, Rel: "main/a.md"}, {Version: ask[0].Version, Rel: "main/z.md"}}
	historyCountedGit(t, "--batch", `read -r asked; echo "$asked ambiguous"; GIT "$@"`)
	var got []string
	var errs []error
	if err := st.TextsAt(t.Context(), ask, func(_ int, text string, err error) bool {
		got, errs = append(got, text), append(errs, err)
		return true
	}); err != nil || !slices.Equal(got, []string{"", texts["main/z.md"]}) {
		t.Fatalf("TextsAt: %q %v, %v; want the second text alone", got, errs, err)
	}
	if errs[0] == nil || errors.Is(errs[0], storage.ErrNotExist) || errors.Is(errs[0], storage.ErrNoVersion) || errs[1] != nil {
		t.Errorf("errors %v; want the first's own, neither \"not there\" nor \"no such version\"", errs)
	}
}
