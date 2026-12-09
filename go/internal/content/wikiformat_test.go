package wiki

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/store"
)

// A start of a wiki without .zone-format (a new one) writes the file, in a
// commit of its own (without users the first format: TestMoveToSpacesFormats),
// and takes nothing over: a page's list= and pin= of before lists were
// places, its view=focus and a registry's version stay as written. A start
// that finds the file changes nothing.
func TestWikiFormatNoted(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	page := "# Shop\n\n[[tasks: list=shop view=focus pin=1]]\n"
	wk := testWiki(t, map[string]string{"shop": page})
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	reg := `{"version": 1, "lists": [{"name": "work", "view": "plan"}]}`
	writeRegistry(t, wk, "", reg)
	wk.RunGit("add", "-A")
	wk.RunGit("commit", "-q", "-m", "A wiki")
	start := func() {
		t.Helper()
		format, err := wk.CheckWikiFormat()
		if err != nil {
			t.Fatal(err)
		}
		wk.SetUpTasks()
		wk.NoteWikiFormat(format)
	}
	start()
	if got := fileText(t, wk.FormatPath()); got != strconv.Itoa(store.FirstFormat)+"\n" { // no users: the first format
		t.Errorf(".zone-format says %q", got)
	}
	if got := strings.TrimSpace(wk.RunGit("log", "--format=%s", "--", FormatFileName).Stdout); got != "Note the format of the wiki's files" {
		t.Errorf("its commits: %q", got)
	}
	if got := wk.RunGit("status", "--porcelain", "--untracked-files=all").Stdout; got != "" {
		t.Errorf("not committed: %q", got)
	}
	if fileText(t, wk.SafePath("shop")) != page || fileText(t, wk.TaskFiles.ListsPath("")) != reg {
		t.Errorf("taken over: page %q, registry %q", fileText(t, wk.SafePath("shop")), fileText(t, wk.TaskFiles.ListsPath("")))
	}
	head := wk.RunGit("rev-parse", "HEAD").Stdout
	start()
	if wk.RunGit("rev-parse", "HEAD").Stdout != head {
		t.Errorf("a start that found the file committed: %s", wk.RunGit("log", "--format=%s", "-3").Stdout)
	}
}
