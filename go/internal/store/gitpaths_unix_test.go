//go:build unix

package store

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/history"
)

// storeCommandLineBytes: more bytes than a command line holds here: Linux gives
// a program's arguments, their ends and their pointers a quarter of the
// stack's limit, at most 6 MiB (getconf ARG_MAX).
func storeCommandLineBytes(t *testing.T) int {
	t.Helper()
	var stack syscall.Rlimit
	limit := 6 << 20
	if syscall.Getrlimit(syscall.RLIMIT_STACK, &stack) == nil && stack.Cur/4 < uint64(limit) {
		limit = int(stack.Cur / 4)
	}
	return limit + 1
}

// storeLongNamedFiles writes, in the folder rel of the wiki at root, files whose
// paths from the wiki together take more bytes than a command line holds;
// their paths. They lie a dozen long-named folders deep, so that a few
// hundred files take those bytes.
func storeLongNamedFiles(t *testing.T, root, rel string, text func(i int) string) []string {
	t.Helper()
	stem := strings.Repeat("x", 230)
	deep := rel + strings.Repeat("/"+stem, 12)
	dir := filepath.Join(root, filepath.FromSlash(deep))
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for size, i, want := 0, 0, storeCommandLineBytes(t); size < want; i++ {
		name := fmt.Sprintf("%s-%05d.md", stem, i)
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text(i)), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
		size += len(deep) + 1 + len(name) + 9 // its path from the wiki (git is handed no fewer bytes), its end and its pointer
	}
	return paths
}

// tracked: how many files git has under rel.
func tracked(st *Store, rel string) int {
	return strings.Count(st.RunGit("ls-files", "-z", "--", rel).Stdout, "\x00")
}

// A commit of more files than fit on git's command line (the upgrade's
// move, an import: tens of thousands) is made, and so is their deletion:
// git is handed the paths on its standard input or in shares that fit.
func TestACommitTakesMoreFilesThanACommandLine(t *testing.T) {
	t.Parallel()
	st := testStore(t, nil)
	st.Cfg.GitEnabled = true
	if err := st.GitSetup(); err != nil {
		t.Skip("no git")
	}
	dir := filepath.Join(st.Cfg.Data, "many")
	paths := storeLongNamedFiles(t, st.Cfg.Data, "many", func(i int) string { return fmt.Sprintf("# Page %d\n", i) })
	if err := st.GitCommit("", "Add many pages", paths...); err != nil {
		t.Fatal(err)
	}
	if n := tracked(st, "many"); n != len(paths) {
		t.Fatalf("%d of %d files committed", n, len(paths))
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := st.GitCommit("", "Remove many pages", paths...); err != nil {
		t.Fatal(err)
	}
	if n := tracked(st, "many"); n != 0 {
		t.Errorf("%d files left in git", n)
	}
}

// gitPathsCallNames: n paths of size bytes each (with their end), told
// apart by a number at their start.
func gitPathsCallNames(n, size int) []string {
	paths := make([]string, n)
	for i := range paths {
		name := fmt.Sprintf("%05d", i)
		paths[i] = name + strings.Repeat("x", size-1-len(name))
	}
	return paths
}

// A short list of paths goes to git as arguments after "--", with nothing
// on its standard input (feeding it made git wait under the commit's
// lock); a list past history.PathArgsCount paths or history.PathArgsBytes bytes goes on
// its standard input, NUL-separated.
func TestGitPathsCallArgsUpToTheBound(t *testing.T) {
	t.Parallel()
	byCount := history.PathArgsBytes / history.PathArgsCount / 2 // paths of this size reach the count first
	byBytes := history.PathArgsBytes / 8                         // and of this one the bytes
	for _, c := range []struct {
		name  string
		paths []string
		args  bool
	}{
		{"one path", []string{"-a b.md"}, true},
		{"as many paths as the bound", gitPathsCallNames(history.PathArgsCount, byCount), true},
		{"one path more", gitPathsCallNames(history.PathArgsCount+1, byCount), false},
		{"as many bytes as the bound", gitPathsCallNames(8, byBytes), true},
		{"one byte more", append(gitPathsCallNames(7, byBytes), strings.Repeat("y", byBytes)), false},
	} {
		argv, input := history.GitPathsCall(c.paths, "--literal-pathspecs", "add", "-A")
		lead := []string{"--literal-pathspecs", "add", "-A"}
		if c.args {
			if want := append(append(lead, "--"), c.paths...); input != "" || !slices.Equal(argv, want) {
				t.Errorf("%s: %d arguments, %d bytes of input; want the paths as arguments", c.name, len(argv), len(input))
			}
			continue
		}
		want := append(lead, "--pathspec-from-file=-", "--pathspec-file-nul")
		if input != strings.Join(c.paths, "\x00")+"\x00" || !slices.Equal(argv, want) {
			t.Errorf("%s: %d arguments, %d bytes of input; want the paths on stdin", c.name, len(argv), len(input))
		}
	}
}

// Paths that git could read as an option or as a pattern (a leading "-",
// glob characters), with a space or a byte past ASCII,
// are committed as named, and only they, whether they go to git as
// arguments or on its standard input.
func TestGitPathsCallOddNamesCommitBothWays(t *testing.T) {
	t.Parallel()
	odd := []string{"-dash.md", "with space.md", "nön-ascii.md", "*.md", "[ab].md"}
	for _, c := range []struct {
		name   string
		filler int // more paths in the same commit
	}{
		{"as arguments", 0},
		{"on stdin", history.PathArgsCount},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st := testStore(t, nil)
			st.Cfg.GitEnabled = true
			if err := st.GitSetup(); err != nil {
				t.Skip("no git")
			}
			names := slices.Clone(odd)
			for i := range c.filler {
				names = append(names, fmt.Sprintf("filler-%03d.md", i))
			}
			if c.filler > 0 {
				if _, in := history.GitPathsCall(names, "add"); in == "" {
					t.Fatal("the long list went as arguments")
				}
			} else if _, in := history.GitPathsCall(names, "add"); in != "" {
				t.Fatal("the short list went on stdin")
			}
			var paths []string
			for _, name := range append(slices.Clone(names), "a.md", "x.md", "-.md") {
				p := filepath.Join(st.Cfg.Data, name)
				if err := os.WriteFile(p, []byte("# "+name+"\n"), 0o666); err != nil {
					t.Fatal(err)
				}
				paths = append(paths, p)
			}
			// a.md, x.md and -.md are left out: a pattern would take them.
			if err := st.GitCommit("", "Add odd pages", paths[:len(names)]...); err != nil {
				t.Fatal(err)
			}
			out := st.RunGit("show", "-z", "--name-only", "--format=", "HEAD").Stdout
			got := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
			for _, name := range odd {
				if !slices.Contains(got, name) {
					t.Errorf("%q not committed", name)
				}
			}
			if len(got) != len(names) {
				t.Errorf("%d files committed, want %d: %.300q", len(got), len(names), got)
			}
		})
	}
}
