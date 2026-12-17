package tasks

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// A start of a wiki without .zone-format (a new one) writes the file, in a
// commit of its own (without users the first format),
// and takes nothing over: a page's list= and pin= of before lists were
// places, its view=focus and a registry's version stay as written. A start
// that finds the file changes nothing.
func TestWikiFormatNoted(t *testing.T) {
	storeOnDiskOnly(t, "the wiki's files committed by git commands, the format file's git log and git's status")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	page := "# Shop\n\n[[tasks: list=shop view=focus pin=1]]\n"
	cn := testTasks(t, map[string]string{"shop": page})
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	reg := `{"version": 1, "lists": [{"name": "work", "view": "plan"}]}`
	writeRegistry(t, cn, taskmodel.SharedOwner(), reg)
	cn.RunGit("add", "-A")
	cn.RunGit("commit", "-q", "-m", "A wiki")
	start := func() {
		t.Helper()
		format, err := cn.CheckWikiFormat()
		if err != nil {
			t.Fatal(err)
		}
		cn.SetUpTasks()
		if format == 0 { // as a start of a wiki without users notes it (NameAtStart)
			_ = cn.NoteFormat(store.FirstFormat)
		}
	}
	start()
	if got := fileText(t, cn.FormatPath()); got != strconv.Itoa(store.FirstFormat)+"\n" { // no users: the first format
		t.Errorf(".zone-format says %q", got)
	}
	if got := strings.TrimSpace(cn.RunGit("log", "--format=%s", "--", store.FormatFileName).Stdout); got != "Note the format of the wiki's files" {
		t.Errorf("its commits: %q", got)
	}
	if got := cn.RunGit("status", "--porcelain", "--untracked-files=all").Stdout; got != "" {
		t.Errorf("not committed: %q", got)
	}
	if fileText(t, cn.SafePath("shop")) != page || fileText(t, cn.TaskFiles.ListsPath(taskmodel.SharedOwner())) != reg {
		t.Errorf("taken over: page %q, registry %q", fileText(t, cn.SafePath("shop")), fileText(t, cn.TaskFiles.ListsPath(taskmodel.SharedOwner())))
	}
	head := cn.RunGit("rev-parse", "HEAD").Stdout
	start()
	if cn.RunGit("rev-parse", "HEAD").Stdout != head {
		t.Errorf("a start that found the file committed: %s", cn.RunGit("log", "--format=%s", "-3").Stdout)
	}
}
