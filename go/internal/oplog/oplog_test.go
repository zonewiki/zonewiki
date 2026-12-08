package oplog

import (
	"io"
	"os"
	"testing"
)

// A name read from a file reaches the log escaped: an escape that clears
// the screen, a C1 CSI, a mark that turns the text's direction and a byte
// that is no UTF-8 can't act on the operator's terminal; a line break and a
// tab the line's format holds stay as they are.
func TestLogfShowsControlCharactersEscaped(t *testing.T) {
	got := oplogStderrOf(t, func() {
		Logf("skipped %q:\n\t%s", "x", "a\x1b[2Jb\u009bc\u202ed\xff")
	})
	want := "Zonewiki: skipped \"x\":\n\ta\\x1b[2Jb\\u009bc\\u202ed\\xff\n"
	if got != want {
		t.Fatalf("log line %q, want %q", got, want)
	}
}

// oplogStderrOf: what f writes on standard error. It swaps os.Stderr, the
// process's: never from a test that runs in parallel.
func oplogStderrOf(t *testing.T, f func()) string {
	t.Helper()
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
