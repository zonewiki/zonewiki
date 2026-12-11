package history

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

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
// lock); a list past PathArgsCount paths or PathArgsBytes bytes goes on
// its standard input, NUL-separated.
func TestGitPathsCallArgsUpToTheBound(t *testing.T) {
	t.Parallel()
	byCount := PathArgsBytes / PathArgsCount / 2 // paths of this size reach the count first
	byBytes := PathArgsBytes / 8                 // and of this one the bytes
	for _, c := range []struct {
		name  string
		paths []string
		args  bool
	}{
		{"one path", []string{"-a b.md"}, true},
		{"as many paths as the bound", gitPathsCallNames(PathArgsCount, byCount), true},
		{"one path more", gitPathsCallNames(PathArgsCount+1, byCount), false},
		{"as many bytes as the bound", gitPathsCallNames(8, byBytes), true},
		{"one byte more", append(gitPathsCallNames(7, byBytes), strings.Repeat("y", byBytes)), false},
	} {
		argv, input := GitPathsCall(c.paths, "--literal-pathspecs", "add", "-A")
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
