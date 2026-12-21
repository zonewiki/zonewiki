//go:build unix

package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/store"
)

// No one is asked --init's question where stdin is no terminal: a pipe,
// or the null device a service is given.
func TestInitAskNoTerminalAsksNoOne(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	for _, in := range []*os.File{r, null} {
		var out strings.Builder
		if yes, asked := initAsk(in, &out)("Move them? [y/N] "); yes || asked || out.Len() > 0 {
			t.Errorf("%s: yes %v, asked %v, said %q", in.Name(), yes, asked, out.String())
		}
	}
}

// A start with --init (ZONE_INIT) and no terminal refuses a folder with
// files at its top, naming them, and leaves it as it was; on one whose
// files are all in main/, it makes main/ the main space's repository and
// the folder a wiki in format 4.
func TestInitStartWithoutTerminal(t *testing.T) {
	startFlipSkipNoGit(t)
	t.Setenv("ZONE_INIT", "1")
	dir := startFlipFolder(t, map[string]string{"x.md": "# x\n", "notes/y.md": "# y\n"})
	out, err := startKindChildRun(dir)
	if err == nil || !strings.Contains(out, "no one can be asked") || !strings.Contains(out, "notes/, x.md") {
		t.Errorf("start with files at the top: %v\n%s", err, out)
	}
	es, _ := os.ReadDir(dir)
	var top []string
	for _, e := range es {
		if e.Name() != ".zone" {
			top = append(top, e.Name())
		}
	}
	if !slices.Equal(top, []string{"notes", "x.md"}) {
		t.Errorf("the top after the refusal: %v", top)
	}
	dir = startFlipFolder(t, map[string]string{"main/x.md": "# x\n"})
	if out, err := startKindChildRun(dir); err != nil {
		t.Fatalf("start with main/ of files: %v\n%s", err, out)
	}
	for _, rel := range []string{store.FormatFileName, "main/.git", "main/x.md"} {
		if _, err := os.Lstat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("%s after the start: %v", rel, err)
		}
	}
}
