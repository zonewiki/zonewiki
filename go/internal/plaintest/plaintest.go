// Package plaintest: the plain test helpers several packages share. It
// imports nothing of Zonewiki, so every package's tests may import it.
package plaintest

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Alone: t changes or looks at what the whole test binary shares, so it
// can't run beside others: t.Setenv panics in a test that calls t.Parallel.
func Alone(t *testing.T) {
	t.Helper()
	t.Setenv("ZONE_TEST_ALONE", "1")
}

// StderrOf: what f writes on standard error, Zonewiki's log among it.
// It swaps os.Stderr, the process's: never from a test that runs in parallel,
// or the log of another test races with the swap.
func StderrOf(t *testing.T, f func()) string {
	t.Helper()
	Alone(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}

// FailingGit: from here to the test's end git exits 1, saying nothing on
// its standard output, when one of its arguments is sub, and is itself
// otherwise ("": it always fails). It changes PATH: no t.Parallel().
func FailingGit(t *testing.T, sub string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do [ -z '" + sub + "' ] || [ \"$a\" = '" + sub + "' ] && { echo 'fatal: failing on purpose' >&2; exit 1; }; done\n" +
		"[ -z '" + sub + "' ] && exit 1\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// CountingGit: from here to the test's end each git with sub among its
// arguments is counted; runs: how many since the last call. It changes PATH:
// no t.Parallel().
func CountingGit(t *testing.T, sub string) (runs func() int) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	asked := filepath.Join(bin, "asked")
	script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = '" + sub + "' ] && echo >> '" + asked + "'; done\nexec " + real + " \"$@\"\n"
	for name, text := range map[string]string{"git": script, "asked": ""} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	before := 0
	return func() int {
		t.Helper()
		lines, err := os.ReadFile(asked)
		if err != nil {
			t.Fatal(err)
		}
		n := len(lines) - before
		before = len(lines)
		return n
	}
}

// GitsMeet: from now on each git whose arguments hold word waits until a
// second such runs beside it; met tells, once they have run, whether one
// did. Without one the first gives up after a while, and all go on.
func GitsMeet(t *testing.T, word string) (met func() bool) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := `#!/bin/sh
dir='` + bin + `'
two() { set -- "$dir"/at-*; [ $# -ge 2 ]; }
case "$*" in *'` + word + `'*)
	: >"$dir/at-$$"
	n=0
	until two || [ -e "$dir/alone" ]; do
		n=$((n+1))
		[ $n -gt 1500 ] && : >"$dir/alone"
		sleep 0.01
	done;;
esac
exec '` + real + `' "$@"
`
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() bool {
		at, _ := filepath.Glob(filepath.Join(bin, "at-*"))
		alone, _ := filepath.Glob(filepath.Join(bin, "alone"))
		return len(at) > 1 && len(alone) == 0
	}
}

// FileText: the text of the file at path; "" where it can't be read.
func FileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// Set changes a variable for one test.
func Set[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// Must: v, where err is nil; a panic, failing the test, otherwise.
func Must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// ExpectNot: the test fails on each of unwanted that html holds.
func ExpectNot(t *testing.T, html string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(html, u) {
			t.Errorf("unexpected %q in\n%s", u, html)
		}
	}
}

// WaitFor: what ch gives within a while, or the test fails on what
// (what is waited for).
func WaitFor[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: still waiting after 10s", what)
		panic("unreached")
	}
}

// TextPtr: the address of a copy of s, a text to hand in by address.
func TextPtr(s string) *string { return &s }
