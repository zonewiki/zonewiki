package wiki

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

func writeFormatFile(t *testing.T, wk *Wiki, text string) {
	t.Helper()
	if err := os.WriteFile(wk.FormatPath(), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// What .zone-format says: a number, or nothing (a new wiki). A
// file that says anything else, or a format a newer Zonewiki wrote, is refused.
func TestWikiFormatRead(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	if n, err := wk.CheckWikiFormat(); n != 0 || err != nil {
		t.Errorf("without the file: %d, %v", n, err)
	}
	for text, want := range map[string]int{"1\n": 1, " 1 \r\n": 1, "0\n": 0, strconv.Itoa(WikiFormat): WikiFormat} {
		writeFormatFile(t, wk, text)
		if n, err := wk.CheckWikiFormat(); n != want || err != nil {
			t.Errorf("%q: %d, %v", text, n, err)
		}
	}
	for _, text := range []string{"", "x", "1 2", "1\n2\n", "-1", "+1", "1.0", "format = 1", "9999999999"} {
		writeFormatFile(t, wk, text)
		if _, err := wk.CheckWikiFormat(); err == nil || !strings.Contains(err.Error(), "can't be read") {
			t.Errorf("%q: %v", text, err)
		}
	}
	writeFormatFile(t, wk, strconv.Itoa(WikiFormat+1)+"\n")
	_, err := wk.CheckWikiFormat()
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("format %d (.zone-format), which a newer Zonewiki wrote", WikiFormat+1)) {
		t.Errorf("a newer format: %v", err)
	}
}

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
	if got := fileText(t, wk.FormatPath()); got != strconv.Itoa(firstFormat)+"\n" { // no users: the first format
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
